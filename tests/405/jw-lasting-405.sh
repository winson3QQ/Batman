#!/bin/bash
# tests/405/jw-lasting-405.sh — #405 §2.8: a p1 that does not mount leaves the node in f5 internal until someone acts
# (a lasting state). What joinwatch, the one dependent that acts on it by itself, does for as long as it lasts
# (trace 405-trace.md row D12, asked for by the #255 session 2026-12-13):
#   J1  over ten boots of f5 internal joinwatch takes exactly ONE automatic reboot (boot 1), then on every later boot
#       writes NOREBOOT and stays up: no reboot loop (its existing caps: reboot_gap_boots 5, unjoined_boots_max 3);
#   J2  each boot is decided at the first check (t_short), not after t_reboot;
#   J3  how it ends: once the marker is readable (verdict valid, node joins) joinwatch writes JOINED and the count of
#       unjoined boots goes back to 0.
# The real joinwatch `run` loop, its fixed paths pointed into a temp tree; uptime, boot id, iw, batctl, uci, logger,
# sleep and reboot are stubs. Existing behaviour: expected to PASS on main (a guard of the dependent row, not a new
# property). Negative control: JOINWATCH=<a copy without the caps> must FAIL J1. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
JW=${JOINWATCH:-$R/feed/batman-provision/files/usr/bin/joinwatch}
MJ=$R/feed/batman-provision/files/usr/lib/batman/meshjoin.sh
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/opt/log" "$T/bin"; mkdir -m 700 "$T/rd"
sed -e "s#/opt/batdata#$T/opt#g" -e "s#/proc/uptime#$T/uptime#g" -e "s#/proc/sys/kernel/random/boot_id#$T/bootid#g" \
	-e "s#/proc/mounts#$T/mounts#g" -e "s#/dev/kmsg#$T/kmsg#g" -e "s#/usr/lib/batman/meshjoin.sh#$MJ#g" \
	-e "s#/usr/lib/batman/rundir.sh#$T/none#g" -e "s#/tmp/batman-autocommit.hold#$T/hold#g" "$JW" > "$T/jw"
grep -q "$T/uptime" "$T/jw" && grep -q "$T/bootid" "$T/jw" || { echo "FAIL joinwatch paths not found in $JW"; echo "405-JW cases=0 fails=1"; exit 1; }
echo "/dev/sdz6 $T/opt ext4 rw 0 0" > "$T/mounts"
# stubs: sleep advances the clock and ends the boot at 400 s; reboot records and ends the boot
cat > "$T/bin/sleep" <<EOF
#!/bin/sh
u=\$(cut -d. -f1 "$T/uptime"); u=\$((u + \${1:-1})); echo "\$u.00 0.00" > "$T/uptime"
[ "\$u" -ge 400 ] && kill -TERM \$PPID
exit 0
EOF
printf '#!/bin/sh\necho "REBOOT $(cut -c1-8 %s/bootid) at $(cut -d. -f1 %s/uptime)" >> %s/reboots\nkill -TERM $PPID\n' "$T" "$T" "$T" > "$T/bin/reboot"
printf '#!/bin/sh\necho "batman-slot $*" >> %s/calls\n' "$T" > "$T/bin/batman-slot"
printf '#!/bin/sh\n[ -f %s/joined ] && case "$*" in *"station dump"*) printf "Station 02:00:00:00:00:01 (on wlh0)\\n\\tmesh plink:\\tESTAB\\n";; esac\nexit 0\n' "$T" > "$T/bin/iw"
printf '#!/bin/sh\n[ -f %s/joined ] && printf "wlh0 02:00:00:00:00:01 0.120s ( 1) [ wlh0]\\n"\nexit 0\n' "$T" > "$T/bin/batctl"
printf '#!/bin/sh\nexit 1\n' > "$T/bin/uci"; printf '#!/bin/sh\nexit 0\n' > "$T/bin/logger"
chmod 755 "$T"/bin/*
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
# boot <n> <verdict code+reason>: a fresh boot id, its boot-reasons line, this boot's verdict, then joinwatch run
boot(){
	local id; id=$(printf '%08x' "$((0x405b0000 + $1))")
	echo "$id-0000-4000-8000-000000000405" > "$T/bootid"; echo "10.00 0.00" > "$T/uptime"
	echo "20261213-1200$(printf %02d "$1") boot_id=$id prev=UNCLEAN" >> "$T/opt/log/boot-reasons.log"
	echo "v1 $(cat "$T/bootid") $2" > "$T/rd/verdict"; rm -f "$T/rd/shutdown.reason"
	PATH="$T/bin:$PATH" RUNDIR="$T/rd" timeout 20 bash "$T/jw" run > /dev/null 2>&1
	echo "$id"
}
ids=""
for n in 1 2 3 4 5 6 7 8 9 10; do ids="$ids $(boot $n 'f5 internal' 2>/dev/null)"; done
ids=${ids# }
L=$T/opt/log/join.log
[ -s "$L" ] || { no "J1 join.log is empty (joinwatch did not run: nothing checked)"; echo "405-JW cases=$cases fails=$fails"; exit 1; }
nr=$(grep -c . "$T/reboots" 2>/dev/null); nr=${nr:-0}
first=${ids%% *}
if [ "$nr" = 1 ] && grep -q "^REBOOT $first " "$T/reboots"; then ok "J1 ten boots of f5 internal: one automatic reboot, on boot 1"
else no "J1 ten boots of f5 internal: want one reboot on boot 1, got $nr: $(tr '\n' ';' < "$T/reboots" 2>/dev/null)"; fi
miss=""; for id in ${ids#* }; do grep -q "boot=$id .*NOREBOOT" "$L" || miss="$miss $id"; done
[ -z "$miss" ] && ok "J1 boots 2–10: each decided NOREBOOT (stays up, locked)" || no "J1 boots without a NOREBOOT decision:$miss"
late=$(grep -E ' (AUTO|NO)REBOOT ' "$L" | sed -n 's/.* up=\([0-9]*\)s .*/\1/p' | awk '$1 > 120' | head -1)
[ -z "$late" ] && ok "J2 every decision at the first check (≤120 s up), not after t_reboot" || no "J2 a decision came at ${late}s"
grep -q 'AUTOREBOOT' "$L" && grep -q "boot=$first .*AUTOREBOOT" "$L" && [ -f "$T/calls" ] && grep -q 'batman-slot reboot committed' "$T/calls" \
	&& ok "J1 the one reboot is recorded in join.log and goes through batman-slot reboot committed" || no "J1 the reboot record: $(grep REBOOT "$L" | head -2 | tr '\n' ';') calls=[$(cat "$T/calls" 2>/dev/null)]"
# J3: the card is repaired, the next boot reads R (valid) and joins
: > "$T/joined"; boot 11 'valid' > /dev/null 2>&1
id11=$(cut -c1-8 "$T/bootid")
grep -q "boot=$id11 .*JOINED" "$L" && ok "J3 repaired: boot 11 writes JOINED (the episode closes)" || no "J3 no JOINED on boot 11: $(tail -2 "$L" | tr '\n' ';')"
ub=$(PATH="$T/bin:$PATH" RUNDIR="$T/rd" bash -c ". <(awk '/^case \"\\\$1\" in/{exit} {print}' '$T/jw') >/dev/null 2>&1; unjoined_boots")
[ "$ub" = 0 ] && ok "J3 unjoined boots back to 0 after JOINED" || no "J3 unjoined boots after JOINED: [$ub]"
echo "405-JW cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
