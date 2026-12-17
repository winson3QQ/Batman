#!/bin/bash
# tests/sl2/jw-identity-lost-255.sh — #255 chip backend trace T9 (255-chip-backend.md §4 cycle 1): a chip that does
# not answer at S11 leaves the node in f5 identity-lost; joinwatch then takes ONE bounded reboot (reboot_helps = 0,
# decided at t_short) and every limit of the existing path still holds:
#   L1  UNJOINED_MAX / GAP_BOOTS: over ten boots of f5 identity-lost exactly one automatic reboot (boot 1); boots 2–10
#       each write NOREBOOT, and the reasons include "already used … boot(s) ago" and "consecutive boots without joining";
#   L2  p6 not mounted: a first boot of f5 identity-lost with /opt/batdata not mounted takes no reboot, and the
#       decision is the "batdata not mounted — cannot record the reboot" NOREBOOT line (kernel log; the rig appends to
#       it, joinwatch's note() overwrites a real /dev/kmsg write by write);
#   L3  every decision at the first check (t_short), not after t_reboot.
# The real joinwatch `run` loop, its fixed paths pointed into a temp tree; uptime, boot id, iw, batctl, uci, logger,
# sleep and reboot are stubs (the harness of tests/405/jw-lasting-405.sh, copied: that file belongs to #405).
# Negative control: JOINWATCH=<a copy whose reboot_helps returns 1 for f5 identity-lost> must FAIL L1 (no reboot at
# all). Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
JW=${JOINWATCH:-$R/feed/batman-provision/files/usr/bin/joinwatch}
MJ=$R/feed/batman-provision/files/usr/lib/batman/meshjoin.sh
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }

# rig <dir>: a temp tree with joinwatch's paths pointed into it and the stubs
rig(){
	local T=$1
	mkdir -p "$T/opt/log" "$T/bin"; mkdir -m 700 "$T/rd"
	sed -e "s#/opt/batdata#$T/opt#g" -e "s#/proc/uptime#$T/uptime#g" -e "s#/proc/sys/kernel/random/boot_id#$T/bootid#g" \
		-e "s#/proc/mounts#$T/mounts#g" -e "s#> /dev/kmsg#>> $T/kmsg#g" -e "s#/dev/kmsg#$T/kmsg#g" -e "s#/usr/lib/batman/meshjoin.sh#$MJ#g" \
		-e "s#/usr/lib/batman/rundir.sh#$T/none#g" -e "s#/tmp/batman-autocommit.hold#$T/hold#g" "$JW" > "$T/jw"
	grep -q "$T/uptime" "$T/jw" && grep -q "$T/bootid" "$T/jw" || return 1
	echo "/dev/sdz6 $T/opt ext4 rw 0 0" > "$T/mounts"
	cat > "$T/bin/sleep" <<EOF
#!/bin/sh
u=\$(cut -d. -f1 "$T/uptime"); u=\$((u + \${1:-1})); echo "\$u.00 0.00" > "$T/uptime"
[ "\$u" -ge 400 ] && kill -TERM \$PPID
exit 0
EOF
	printf '#!/bin/sh\necho "REBOOT $(cut -c1-8 %s/bootid) at $(cut -d. -f1 %s/uptime)" >> %s/reboots\nkill -TERM $PPID\n' "$T" "$T" "$T" > "$T/bin/reboot"
	printf '#!/bin/sh\necho "batman-slot $*" >> %s/calls\necho "REBOOT $(cut -c1-8 %s/bootid) at $(cut -d. -f1 %s/uptime)" >> %s/reboots\nkill -TERM $PPID\n' "$T" "$T" "$T" "$T" > "$T/bin/batman-slot"
	printf '#!/bin/sh\nexit 0\n' > "$T/bin/iw"; printf '#!/bin/sh\nexit 0\n' > "$T/bin/batctl"
	printf '#!/bin/sh\nexit 1\n' > "$T/bin/uci"; printf '#!/bin/sh\nexit 0\n' > "$T/bin/logger"
	chmod 755 "$T"/bin/*
}
# boot <dir> <n> <verdict>: a fresh boot id, its boot-reasons line, this boot's verdict, then joinwatch run
boot(){
	local T=$1 id; id=$(printf '%08x' "$((0x255b0000 + $2))")
	echo "$id-0000-4000-8000-000000000255" > "$T/bootid"; echo "10.00 0.00" > "$T/uptime"
	echo "20261217-1200$(printf %02d "$2") boot_id=$id prev=UNCLEAN" >> "$T/opt/log/boot-reasons.log"
	echo "v1 $(cat "$T/bootid") $3" > "$T/rd/verdict"
	PATH="$T/bin:$PATH" RUNDIR="$T/rd" timeout 20 bash "$T/jw" run > /dev/null 2>&1
	echo "$id"
}

T=$(mktemp -d); T2=$(mktemp -d); trap 'rm -rf "$T" "$T2"' EXIT
rig "$T" || { echo "FAIL joinwatch paths not found in $JW"; echo "255-JW-IDL cases=0 fails=1"; exit 1; }
ids=""
for n in 1 2 3 4 5 6 7 8 9 10; do ids="$ids $(boot "$T" "$n" 'f5 identity-lost' 2>/dev/null)"; done
ids=${ids# }; first=${ids%% *}
L=$T/opt/log/join.log
if [ ! -s "$L" ]; then
	no "L1 join.log is empty (joinwatch did not run: nothing checked)"
else
	nr=$(grep -c . "$T/reboots" 2>/dev/null); nr=${nr:-0}
	if [ "$nr" = 1 ] && grep -q "^REBOOT $first " "$T/reboots" && grep -q "boot=$first .*AUTOREBOOT" "$L"; then
		ok "L1 ten boots of f5 identity-lost: one automatic reboot, on boot 1, recorded in join.log"
	else
		no "L1 want one reboot on boot 1, got $nr: $(cat "$T/reboots" 2>/dev/null | tr "\n" ";")"
	fi
	miss=""; for id in ${ids#* }; do grep -q "boot=$id .*NOREBOOT" "$L" || miss="$miss $id"; done
	[ -z "$miss" ] && ok "L1 boots 2–10: each decided NOREBOOT (stays up)" || no "L1 boots without a NOREBOOT decision:$miss"
	grep -q 'NOREBOOT | automatic reboot already used' "$L" && ok "L1 GAP_BOOTS stops a second reboot" \
		|| no "L1 no 'already used … boot(s) ago' decision: $(grep NOREBOOT "$L" | head -2 | tr '\n' ';')"
	grep -q 'NOREBOOT | [0-9]* consecutive boots without joining' "$L" && ok "L1 UNJOINED_MAX stops a reboot" \
		|| no "L1 no 'consecutive boots without joining' decision: $(grep NOREBOOT "$L" | tail -2 | tr '\n' ';')"
	late=$(grep -E ' (AUTO|NO)REBOOT ' "$L" | sed -n 's/.* up=\([0-9]*\)s .*/\1/p' | awk '$1 > 120' | head -1)
	[ -z "$late" ] && ok "L3 every decision at the first check (≤120 s up), not after t_reboot" || no "L3 a decision came at ${late}s"
fi

# L2: a fresh node (no history) whose data partition is not mounted
rig "$T2" || { no "L2 rig"; }
: > "$T2/mounts"
id=$(boot "$T2" 1 'f5 identity-lost' 2>/dev/null)
nr=$(grep -c . "$T2/reboots" 2>/dev/null); nr=${nr:-0}
if [ "$nr" = 0 ] && grep -q 'NOREBOOT | batdata not mounted — cannot record the reboot' "$T2/kmsg" 2>/dev/null; then
	ok "L2 p6 not mounted: no reboot, decided by the 'cannot record the reboot' rule (kernel log)"
else
	no "L2 p6 not mounted: reboots $nr, kmsg: $(grep -E 'REBOOT|batdata' "$T2/kmsg" 2>/dev/null | tail -2 | tr '\n' ';')"
fi
echo "255-JW-IDL cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
