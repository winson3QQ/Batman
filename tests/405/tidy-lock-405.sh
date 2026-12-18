#!/bin/bash
# tests/405/tidy-lock-405.sh <feed/batman-provision/files> <batman-provhelper binary> — #405 boot-tidy takes the slot lock
# once (design docs/design/405-tidy-lock-design-v5.md §4.1, §4.4, §4.6, §11; trace table §15 rows T-L1–T-L5, T-L7,
# T-L8 (the rows on a Pi 4 card), T-L9, T-L11, T-L12, T-S1). Black box: the whole `batman-slot` on the design's
# new-format A/B card on a loop device (tests/405/lib-card.sh, the same sandbox as slot-write-405.sh). A second process
# holds the slot lock with util-linux flock on the same lock file, the way the helper's `bootinfo` holds it at boot
# (405-tidy-lock-evidence/tr0.txt). Root (losetup, mount, unshare). Zero cases = FAIL.
#
# Interfaces this test fixes (the design leaves the words to the implementation, §14; they are decided here):
#   trace (p6 ota-trace.log), one line each:
#     SLOT TIDY result=<acted|nothing|deferred> rule=<word> why=<word> verdict=<code|none> waited=<s>
#     SLOT LOCK-WAITED cmd=boot-tidy s=<n>            the lock took more than the 4 tries of the other verbs
#     SLOT LOCK-KNOB s=<n>                            the bench test knob is in force (n = the bound used)
#     SLOT TRYOTHER-REFUSED why=<word>                words used here: already-tried, outer-unmountable
#   test knob (bench rom only, §4.6): env BATMAN_FAULT_LOCKWAIT=<s> or the root-owned flag /tmp/batman-fault.lockwait
#     holding <s>; decimal 1..180, anything else (garbage, empty, > 180) = 180; ignored on a production rom.
#
# Written BEFORE the code (global rule): on main a3956c42 boot-tidy tries 4 times (rc 14 after ~3 s), never tries the
# other slot and writes none of these lines; that run is the negative control and goes into the trace's 負對照 column.
set -u
. "$(cd "$(dirname "$0")" && pwd)/lib-card.sh"
command -v unshare >/dev/null || { echo "FAIL tool unshare missing"; exit 1; }
KNOBF=/tmp/batman-fault.lockwait
cleanup2(){ rm -f "$KNOBF"; [ -n "${HP:-}" ] && kill "$HP" 2>/dev/null; pkill -f "unshare -m sleep" 2>/dev/null; cleanup; }
trap cleanup2 EXIT
LK=$T/run/batman/batman-slot.flock
TR=$T/opt/log/ota-trace.log
BS2=(env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin")

# the verdict this boot settled on, as converge writes it
verdict(){ printf 'v1 %s %s\n' "$BID" "$*" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"; }
# hold <seconds>: another process holds the slot lock (returns once it is held)
hold(){ rm -f "$T/held"; ( exec 9>>"$LK"; flock -x 9; : > "$T/held"; sleep "$1" ) & HP=$!
	local i=0; while [ ! -f "$T/held" ] && [ $i -lt 50 ]; do sleep 0.1; i=$((i + 1)); done; }
unhold(){ [ -n "${HP:-}" ] && { kill "$HP" 2>/dev/null; wait "$HP" 2>/dev/null; }; HP=""; }
# bt [env...]: boot-tidy with extra environment; sets RC and SECS
bt(){ local s; s=$(date +%s); "${BS2[@]}" "$@" sh "$T/batman-slot" boot-tidy > "$T/out" 2> "$T/err"; RC=$?; SECS=$(( $(date +%s) - s )); }
cmdt(){ local s; s=$(date +%s); "${BS2[@]}" sh "$T/batman-slot" "$@" > "$T/out" 2> "$T/err"; RC=$?; SECS=$(( $(date +%s) - s )); }
tline(){ grep " SLOT $1" "$TR" 2>/dev/null | tail -1; }
tried='[ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 1 ] && grep -q "^A too-new $BID\$" "$T/boot/BATMAN-TRYOTHER" && grep -q REBOOT "$T/reboot.log"'
untried='! grep -q "SET 1" "$T/vc.log" && [ ! -s "$T/reboot.log" ]'
# a healthy, newer slot B (lib-card's b.sq: 1.5.21, floor 1.5.20) on top of the committed A (1.5.20)

# ================= T-L1: the lock is held 5 s; boot-tidy waits and does its work =================
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null
verdict valid; hold 5; bt; unhold
expect "T-L1 lock held 5 s, other slot half-disabled (– H –): rc 0 after waiting (${SECS}s), BATMAN-BAD disable-finished written" \
	'[ "$RC" = 0 ] && [ "$SECS" -ge 4 ] && bcat BATMAN-BAD | grep -q "^disable-finished"'
expect "T-L5 the wait is traced: SLOT LOCK-WAITED cmd=boot-tidy s=<n>, n >= 4" \
	'tline LOCK-WAITED | grep -Eq "cmd=boot-tidy s=([4-9]|[1-9][0-9]+)( |\$)"'
expect "T-L5 the work is traced: SLOT TIDY result=acted verdict=valid" 'tline "TIDY " | grep -q "result=acted .*verdict=valid"'

# ================= T-L2: the lock is held for good; the bound; the test knob (§4.6) =================
reset bench; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null
verdict valid; hold 40; bt BATMAN_FAULT_LOCKWAIT=5; unhold
expect "T-L2 knob 5 s (bench rom), lock held for good: rc 14 after ~5 s (${SECS}s), nothing changed (no BATMAN-BAD)" \
	'[ "$RC" = 14 ] && [ "$SECS" -ge 4 ] && [ "$SECS" -le 12 ] && ! bhas BATMAN-BAD'
expect "T-L2 the knob in force is traced: SLOT LOCK-KNOB s=5" 'tline LOCK-KNOB | grep -q "s=5\( \|\$\)"'
expect "T-L2 a lock that never frees writes no SLOT TIDY (only SLOT DIE rc=14)" '! tline "TIDY " | grep -q . && grep -q "SLOT DIE cmd=boot-tidy rc=14" "$TR"'
for k in 999 garbage 0x10 -3; do
	reset bench; verdict valid; hold 2; bt BATMAN_FAULT_LOCKWAIT="$k"; unhold
	expect "T-L2 knob '$k' is not a bound in 1..180: the bound used is 180 (SLOT LOCK-KNOB s=180), rc 0" '[ "$RC" = 0 ] && tline LOCK-KNOB | grep -q "s=180\( \|\$\)"'
done
reset bench; verdict valid; : > "$KNOBF"; hold 2; bt; unhold; rm -f "$KNOBF"
expect "T-L2 knob flag file empty: bound 180 (SLOT LOCK-KNOB s=180), rc 0" '[ "$RC" = 0 ] && tline LOCK-KNOB | grep -q "s=180\( \|\$\)"'
reset bench; verdict valid; echo 5 > "$KNOBF"; hold 40; bt; unhold; rm -f "$KNOBF"
expect "T-L2 knob flag file '5' (root-owned): rc 14 after ~5 s (${SECS}s)" '[ "$RC" = 14 ] && [ "$SECS" -le 12 ] && tline LOCK-KNOB | grep -q "s=5\( \|\$\)"'
reset; verdict valid; hold 9; bt BATMAN_FAULT_LOCKWAIT=5; unhold
expect "T-L2 production rom ignores the knob: waits past 5 s for a 9 s holder (${SECS}s), rc 0, no SLOT LOCK-KNOB" \
	'[ "$RC" = 0 ] && [ "$SECS" -ge 8 ] && ! tline LOCK-KNOB | grep -q .'

# ================= T-L3 / T-L4: every other verb keeps its 4 tries =================
reset; verdict f5 too-new; hold 10; cmdt tryboot-other; unhold
expect "T-L3 tryboot-other with the lock held 10 s: rc 14 within 6 s (${SECS}s), not tried" '[ "$RC" = 14 ] && [ "$SECS" -le 6 ] && '"$untried"
reset; hold 10; cmdt bootinfo B; unhold
expect "T-L4 bootinfo B with the lock held 10 s: rc 14 within 6 s (${SECS}s)" '[ "$RC" = 14 ] && [ "$SECS" -le 6 ]'

# ================= T-L5: one SLOT TIDY line on each kind of result; the refusal line =================
reset; verdict valid; bt
expect "T-L5 healthy other slot: SLOT TIDY result=nothing verdict=valid, no LOCK-WAITED (free lock)" \
	'[ "$RC" = 0 ] && tline "TIDY " | grep -q "result=nothing .*verdict=valid" && ! tline LOCK-WAITED | grep -q .'
reset "" "$T/old.sq"; verdict valid; touch "$T/ee.fail"; bt
expect "T-L5 below the floor, EEPROM unreadable (nothing this boot): SLOT TIDY result=deferred" '[ "$RC" = 0 ] && tline "TIDY " | grep -q "result=deferred"'
reset; verdict f5 too-new; echo "A too-new 00000000-0000-0000-0000-000000000000" > "$T/boot/BATMAN-TRYOTHER"; bt
expect "T-L5 f5 with a marker from an earlier boot: rc 0, SLOT TRYOTHER-REFUSED why=already-tried, not tried" \
	'[ "$RC" = 0 ] && tline TRYOTHER-REFUSED | grep -q "why=already-tried" && '"$untried"
reset; bt
expect "T-L5 no settled verdict: SLOT TIDY verdict=none" '[ "$RC" = 0 ] && tline "TIDY " | grep -q "verdict=none"'
reset; printf '[all]\ntryboot_a_b=1\nboot_partition=2\n\n[tryboot]\nboot_partition=1\n' > "$T/boot/autoboot.txt"; sync; verdict valid; bt
expect "T-L5 not on the committed default slot: SLOT TIDY result=nothing why=not-committed" '[ "$RC" = 0 ] && tline "TIDY " | grep -q "result=nothing .*why=not-committed"'

# ================= T-L7: boot-tidy between an app write and its arm (§10) =================
reset; payload "$T/pl"; runin "$T/new.sq" write "$T/pl"; WRC=$RC
verdict valid; bt; TRC=$RC; TL=$(tline "TIDY ")
printf '%s\n' "$KEY8" > "$T/key8"; run arm "$(PSHA "$T/pl")" "$T/key8"
expect "T-L7 write, boot-tidy, arm: write rc 0, tidy rc 0 result=nothing, arm rc 0 (flag 1), no try, no reboot" \
	'[ "$WRC" = 0 ] && [ "$TRC" = 0 ] && echo "$TL" | grep -q "result=nothing" && [ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 1 ] && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'

# ================= T-L8 (Pi 4 rows): only f5 tries; the same lock hold; rc of the failures =================
reset; verdict f5 too-new; bt
expect "T-L8 f5 too-new, healthy other slot, no namespace copy: boot-tidy rc 0 and tried (flag, marker, reboot)" "$tried"
expect "T-L8 the order in the trace: SLOT TIDY before SLOT TRYOTHER" \
	'grep -n " SLOT TIDY \| SLOT TRYOTHER " "$TR" | head -2 | tr "\n" " " | grep -q "SLOT TIDY .*SLOT TRYOTHER "'
reset; verdict f5 broken; bt
expect "T-L8 f5 broken: rc 0 and tried (marker 'A broken')" '[ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 1 ] && grep -q "^A broken $BID\$" "$T/boot/BATMAN-TRYOTHER"'
for v in valid f1 factory-pending "f5 unreadable" "f5 internal"; do
	reset; verdict $v; bt
	expect "T-L8 verdict [$v]: rc 0, arm never called (no SET 1), no marker, no reboot" '[ "$RC" = 0 ] && '"$untried"' && [ ! -e "$T/boot/BATMAN-TRYOTHER" ]'
done
# a competitor polls the lock all the time boot-tidy runs (the helper's bootinfo B at boot): the try still completes
reset; verdict f5 too-new; rm -f "$T/got"
( i=0; while [ $i -lt 300 ]; do if flock -n "$LK" -c "grep -q ' SLOT TIDY ' '$TR' 2>/dev/null && ! grep -q 'SET 1' '$T/vc.log' && echo early >> '$T/got'"; then :; fi; sleep 0.02; i=$((i + 1)); done ) & CP=$!
sleep 0.2; bt; kill $CP 2>/dev/null; wait $CP 2>/dev/null
expect "T-L8 a competitor polling the lock the whole time: tried in the same hold (competitor never got it between tidy and the try)" \
	"$tried"' && ! grep -q early "$T/got" 2>/dev/null'
# the failures inside the try keep their rc (§6): arm not taken (rc 1), marker not writable (rc 1, flag cleared)
reset; verdict f5 too-new; touch "$T/vc.ignore"; bt
expect "T-L8 the firmware ignores the SET: rc 1, no marker, no reboot" '[ "$RC" = 1 ] && grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset; verdict f5 too-new; mount -o remount,ro "$T/boot"; bt; mount -o remount,rw "$T/boot"
expect "T-L8 the marker cannot be written: rc 1, flag set then cleared (SET 1 SET 0), no reboot" \
	'[ "$RC" = 1 ] && [ "$(grep SET "$T/vc.log" | tr "\n" " ")" = "SET 1 SET 0 " ] && [ "$(cat "$T/vc.flag")" = 0 ] && [ ! -s "$T/reboot.log" ]'
reset; verdict f5 too-new; ABL0=$(cat "$T/rom/usr/share/batman/ab-layout"); sed -i 's/^img_bytes=.*/img_bytes=x/' "$T/rom/usr/share/batman/ab-layout"; bt
echo "$ABL0" > "$T/rom/usr/share/batman/ab-layout"
expect "T-L8 img_bytes unreadable: rc 18, not tried" '[ "$RC" = 18 ] && '"$untried"

# ================= T-L9: a helper command in a private mount namespace holds a copy of the outer (§4.1, §8) =================
# Kernel fact (WSL 6.6.114, 405-tidy-lock-evidence/ns-rmdir.txt, 2026-12-18): removing a mount point detaches the mount in
# EVERY namespace. batman-slot's tboot_close unmounts AND removes /mnt/slotboot.<pid>, so a copy made while boot-tidy had
# the outer mounted is gone when boot-tidy closes it (②). A copy outlives that only when its mount point stays (a mount
# made by someone else, or a batman-slot killed between umount and rmdir): ① and ③ make such copies on purpose.
# catch(): copy the mounts into a new namespace the moment boot-tidy has slot B's outer mounted at /mnt/slotboot.<pid>
catch(){ # $1 = what runs in the copy
	rm -f "$T/caught"; ( i=0; while [ $i -lt 30000 ]; do
		if grep -q " /mnt/slotboot\.[0-9]* " /proc/self/mountinfo; then : > "$T/caught"; exec unshare -m sh -c "$1"; fi
		i=$((i + 1)); done ) & CATCH=$!; }
# ① an rw copy whose mount point stays: a ro mount of the outer fails, rw works -> try_other must use rw (v4's ro-only
#    look would refuse here)
reset; verdict f5 too-new; mount -o rw -t vfat "${LOOP}p3" "$T/p3m"; unshare -m sleep 8 & RWC=$!; sleep 0.5; umount "$T/p3m"
mkdir -p "$T/rocheck"; mount -o ro -t vfat "${LOOP}p3" "$T/rocheck" 2>/dev/null && { umount "$T/rocheck"; ROOK=yes; } || ROOK=no
bt
expect "T-L9 ① rw copy alive (control: a ro mount of the outer now fails: $([ $ROOK = no ] && echo yes || echo NO)): try_other mounts rw, tried" \
	'[ "$ROOK" = no ] && '"$tried"
kill $RWC 2>/dev/null; wait $RWC 2>/dev/null
# ② the copy made while boot-tidy had the outer mounted is detached when boot-tidy removes its mount point
reset; verdict valid; catch "sleep 2; env -i PATH='$T/bin:/usr/sbin:/usr/bin:/sbin:/bin' sh '$T/batman-slot' bootinfo B > '$T/ns.out' 2>&1; echo \$? > '$T/ns.rc'"; bt
i=0; while [ ! -f "$T/ns.rc" ] && [ $i -lt 100 ]; do sleep 0.1; i=$((i + 1)); done; wait $CATCH 2>/dev/null
expect "T-L9 ② a copy made during the tidy (caught: $([ -f "$T/caught" ] && echo yes || echo NO)) is gone after boot-tidy's umount + rmdir: bootinfo B inside it rc 0" \
	'[ -f "$T/caught" ] && [ "$(cat "$T/ns.rc" 2>/dev/null)" = 0 ] && ! grep -q "mounted at" "$T/ns.out"'
# ③ a read-only copy whose mount point stays: rw fails, ro works -> try_other falls back to ro
reset; verdict f5 too-new; mount -o ro -t vfat "${LOOP}p3" "$T/p3m"; unshare -m sleep 8 & ROC=$!; sleep 0.5; umount "$T/p3m"; bt
expect "T-L9 ③ a read-only copy alive: try_other's rw mount fails, falls back to ro, tried" "$tried"
kill $ROC 2>/dev/null; wait $ROC 2>/dev/null
# ③ neither: the outer keeps its FAT signature (the card check counts it) but does not mount at all
reset; verdict f5 too-new; head -c 510 /dev/zero | dd of="${LOOP}p3" bs=510 count=1 conv=notrunc,fsync status=none; bt
expect "T-L9 ③ the outer mounts neither rw nor ro: rc 0, SLOT TRYOTHER-REFUSED why=outer-unmountable, not tried" \
	'[ "$RC" = 0 ] && tline TRYOTHER-REFUSED | grep -q "why=outer-unmountable" && '"$untried"

# ================= T-L11: after the reboot call it ends; a second boot-tidy that waited does nothing =================
reset; verdict f5 too-new; bt
expect "T-L11 after the try: boot-tidy rc 0 and no trace line after SLOT TRYOTHER" \
	"$tried"' && [ "$(grep -c . "$TR")" = "$(grep -n " SLOT TRYOTHER " "$TR" | tail -1 | cut -d: -f1)" ]'
# the first instance holds the lock in its (slowed) reboot; the second has been waiting on the lock
reset; verdict f5 too-new; printf '#!/bin/sh\necho "REBOOT $*" >> "%s/reboot.log"\nsleep 3\nexit 0\n' "$T" > "$T/bin/reboot"
bt & B1=$!
i=0; while [ ! -s "$T/reboot.log" ] && [ $i -lt 200 ]; do sleep 0.1; i=$((i + 1)); done
rm -f "$T/mnt2"; ( k=0; while [ $k -lt 100000 ]; do grep -q " /mnt/slotboot\." /proc/self/mountinfo && { : > "$T/mnt2"; break; }; k=$((k + 1)); done ) & MW=$!
"${BS2[@]}" sh "$T/batman-slot" boot-tidy > "$T/out2" 2>&1; RC2=$?; wait $B1; kill $MW 2>/dev/null; wait $MW 2>/dev/null
printf '#!/bin/sh\necho "REBOOT $*" >> "%s/reboot.log"\nexit 0\n' "$T" > "$T/bin/reboot"
expect "T-L11 second boot-tidy that waited on the lock: rc 0, SLOT TIDY result=nothing why=try-armed, never mounted the outer, one reboot only" \
	'[ "$RC2" = 0 ] && tline "TIDY " | grep -q "result=nothing .*why=try-armed" && [ ! -f "$T/mnt2" ] && [ "$(grep -c REBOOT "$T/reboot.log")" = 1 ]'
reset; verdict f5 too-new; mkdir "$T/boot/BATMAN-TRYOTHER"; bt; rmdir "$T/boot/BATMAN-TRYOTHER" 2>/dev/null
expect "T-L11 a marker that cannot be read: taken as not this boot, then refused as already tried (rc 0, no SET 1)" \
	'[ "$RC" = 0 ] && tline TRYOTHER-REFUSED | grep -q "why=already-tried" && '"$untried"

# ================= T-L12: arm .. reboot is not cut by a signal =================
# vcmailbox wrapper: on the SET 1, signal the batman-slot under test (pid in $T/bt.pid), then answer as the stub does
mv "$T/bin/vcmailbox" "$T/bin/vcmailbox.real"
cat > "$T/bin/vcmailbox" <<EOF
#!/bin/sh
[ "\$1" = 0x00038064 ] && [ "\$4" = 1 ] && [ -f "$T/sig" ] && { kill -\$(cat "$T/sig") \$(cat "$T/bt.pid") 2>/dev/null; : > "$T/closepipe"; sleep 0.5; }
exec "$T/bin/vcmailbox.real" "\$@"
EOF
chmod 755 "$T/bin/vcmailbox"
sigrun(){ # $1 signal, $2 verb
	echo "$1" > "$T/sig"; "${BS2[@]}" sh "$T/batman-slot" "$2" > "$T/out" 2> "$T/err" & echo $! > "$T/bt.pid"; wait $!; RC=$?; rm -f "$T/sig"; }
for verb in boot-tidy tryboot-other; do
	reset; verdict f5 too-new; sigrun TERM "$verb"
	expect "T-L12 TERM during the arm ($verb): the try completes (flag, marker, reboot called)" \
		'[ "$(cat "$T/vc.flag")" = 1 ] && grep -q "^A too-new $BID\$" "$T/boot/BATMAN-TRYOTHER" && grep -q REBOOT "$T/reboot.log"'
	# INT is not tested here: a background job of a non-interactive shell starts with INT ignored (as on the node, §4.3)
	for s in HUP; do
		reset; verdict f5 too-new; sigrun $s "$verb"
		expect "T-L12 $s during the arm ($verb): the try completes" '[ "$(cat "$T/vc.flag")" = 1 ] && [ -e "$T/boot/BATMAN-TRYOTHER" ] && grep -q REBOOT "$T/reboot.log"'
	done
	# the reader of its output goes away while it arms (an operator's ssh drops): the next write would raise SIGPIPE
	reset; verdict f5 too-new; rm -f "$T/closepipe"; echo 0 > "$T/sig"
	# the reader stops reading when the arm starts (bounded: 20 s, then it gives up and the row fails)
	( "${BS2[@]}" sh "$T/batman-slot" "$verb" 2>&1 & echo $! > "$T/bt.pid"; wait ) | { k=0; while [ ! -f "$T/closepipe" ] && [ $k -lt 200 ]; do read -r -t 0.1 _ || :; k=$((k + 1)); done; }
	rm -f "$T/sig"; sleep 1
	expect "T-L12 the output pipe closes during the arm ($verb): marker written, reboot called" \
		'[ "$(cat "$T/vc.flag")" = 1 ] && grep -q "^A too-new $BID\$" "$T/boot/BATMAN-TRYOTHER" && grep -q REBOOT "$T/reboot.log"'
done
mv "$T/bin/vcmailbox.real" "$T/bin/vcmailbox"

# ================= T-S1: a process that is not root cannot open the lock (it cannot hold up boot-tidy) =================
reset; verdict valid; bt
chmod 711 "$T"; : > "$T/run/probe"; chmod 666 "$T/run/probe"
NB=$(su nobody -s /bin/sh -c "exec 9>>'$T/run/probe' && echo opened" 2>/dev/null)
NL=$(su nobody -s /bin/sh -c "exec 9>>'$LK' && flock -n 9 && echo held" 2>/dev/null)
chmod 700 "$T"
expect "T-S1 nobody cannot open the lock file in the root 0700 run dir (control: nobody opens a 0666 file next to it: '$NB')" \
	'[ "$NB" = opened ] && [ -z "$NL" ] && [ -e "$LK" ]'

echo "405-TIDY-LOCK cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
