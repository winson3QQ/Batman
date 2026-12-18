#!/bin/bash
# tests/405/dv-tidy-405.sh — #405 tidy-lock, the daily-validation side (docs/design/405-tidy-lock-design-v5.md §4.7;
# trace table §15 row T-D2). Runs the REAL chk_slot_floor_255 (scripts/dv/slot-floor-255.sh) against a fake node: sl_ssh
# is replaced by a local sh that runs the node-side script with its fixed paths pointed at a sandbox (/rom, /boot,
# rundir.sh) and records the time limit it was given; batman-slot, batman-provhelper, vcmailbox and halow-status are
# stubs that answer in the real tools' format. No root. Zero cases = FAIL.
#
# What the design asks of the DV (§4.7): item 3 (boot-tidy) is skipped on an f5 node (boot-tidy now tries the other
# slot and reboots there); the ssh limit of this section is 300 s (boot-tidy may wait up to 180 s for the lock); a
# boot-tidy that gives up on the lock is a FAIL that says "slot lock held"; item 4's refusal must be the verdict, not
# the lock (rc 14 is not a PASS).
# Written BEFORE the code: on main a3956c42 the limit is 120 s, item 3 runs on an f5 node, a lock-held boot-tidy FAILs
# without the words and a lock-held tryboot-other PASSes = the negative control.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
cases=0; fails=0
# shellcheck source=/dev/null
. "$R/scripts/dv/state-layout-255.sh"
# shellcheck source=/dev/null
. "$R/scripts/dv/slot-floor-255.sh"
type chk_slot_floor_255 >/dev/null 2>&1 && type sl_tag >/dev/null 2>&1 || { echo "FAIL chk_slot_floor_255 / sl_tag not found"; exit 1; }
mkdir -p "$T/bin" "$T/rom/etc" "$T/rom/usr/share/batman" "$T/boot" "$T/rd"
printf 'BATMAN_VERSION=1.5.20-wsl.1+a\nBATMAN_BOARD=ekh-bcm2711\n' > "$T/rom/etc/batman-build"
echo 1.5.20 > "$T/rom/usr/share/batman/release-min-version"
printf '[all]\ntryboot_a_b=1\nboot_partition=1\n\n[tryboot]\nboot_partition=2\n' > "$T/boot/autoboot.txt"
echo "RUNDIR=$T/rd" > "$T/rundir.sh"
BID=$(cat /proc/sys/kernel/random/boot_id)
sl_ssh(){ local n=$1 t=$2; shift 2; echo "$t" >> "$T/limits"
	printf '%s' "$1" | sed -e "s#/rom/#$T/rom/#g" -e "s#/boot/#$T/boot/#g" -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g" \
		-e "s#\([^a-z]\)/etc/batman-build#\1$T/rom/etc/batman-build#g" | PATH="$T/bin:$PATH" timeout 120 sh 2>&1; }
cat > "$T/bin/batman-provhelper" <<'EOF'
#!/bin/sh
case "$1:$2:$3" in
--version-ge:1.5.13:1.5.14) echo lt; exit 1 ;;
--version-ge:*) echo ge; exit 0 ;;
--version-cmp:*) echo "undecided: not comparable"; exit 2 ;;
esac; exit 2
EOF
# batman-slot: is-trial = committed (rc 1); boot-tidy / tryboot-other as $T/bt.mode / $T/to.mode say; every call recorded
cat > "$T/bin/batman-slot" <<EOF
#!/bin/sh
echo "\$1" >> "$T/calls"
held(){ echo "batman-slot: another batman-slot is using the slots — refusing to run concurrently" >&2; exit 14; }
case "\$1" in
is-trial) exit 1 ;;
boot-tidy) case "\$(cat "$T/bt.mode" 2>/dev/null)" in
	wait) sleep 10; echo "batman-slot: boot-tidy done"; exit 0 ;;
	held) held ;;
	*) echo "batman-slot: boot-tidy done"; exit 0 ;; esac ;;
tryboot-other) case "\$(cat "$T/to.mode" 2>/dev/null)" in
	held) held ;;
	*) echo "batman-slot: this boot's verdict is '\$(cut -d' ' -f3- "$T/rd/verdict")' — only f5 too-new / broken try the other slot" >&2; exit 1 ;; esac ;;
esac; exit 0
EOF
printf '#!/bin/sh\necho "0x0000001c 0x80000000 0x00030064 0x00000004 0x80000004 0x00000000 0x00000000"\n' > "$T/bin/vcmailbox"
printf '#!/bin/sh\necho "SLOTS A committed, B ok"\n' > "$T/bin/halow-status"
chmod 755 "$T/bin/"*
# dv <verdict> <boot-tidy mode> <tryboot-other mode>: one run of the section; OUT, DRC, LIMIT, CALLS
dv(){ printf 'v1 %s %s\n' "$BID" "$1" > "$T/rd/verdict"; echo "$2" > "$T/bt.mode"; echo "$3" > "$T/to.mode"; : > "$T/limits"; : > "$T/calls"
	OUT=$(chk_slot_floor_255 nodeX 2>&1); DRC=$?; LIMIT=$(sort -n "$T/limits" | tail -1); CALLS=$(tr '\n' ' ' < "$T/calls"); }
expect(){ cases=$((cases + 1)); if eval "$2"; then echo "ok   $1"; else echo "FAIL $1 — rc=$DRC limit=$LIMIT calls=[$CALLS] out=[$(echo "$OUT" | tr '\n' '|' | cut -c1-600)]"; fails=$((fails + 1)); fi; }

dv valid ok verdict
expect "T-D2 control: a healthy node (valid, free lock): the section passes, no FAIL line" '[ "$DRC" = 0 ] && ! grep -q "^FAIL" <<< "$OUT" && grep -q "PASS nodeX: boot-tidy rc 0" <<< "$OUT"'
expect "T-D2 the section's ssh limit is at least 300 s (boot-tidy may wait 180 s for the lock): got ${LIMIT}" '[ "${LIMIT:-0}" -ge 300 ]'
dv valid wait verdict
expect "T-D2 the lock held 10 s: boot-tidy waits, the section still passes" '[ "$DRC" = 0 ] && ! grep -q "^FAIL" <<< "$OUT"'
dv valid held verdict
expect "T-D2 boot-tidy gives up on the lock (rc 14): FAIL that says 'slot lock held'" '[ "$DRC" != 0 ] && grep -q "^FAIL nodeX: .*slot lock held" <<< "$OUT"'
dv valid ok held
expect "T-D2 item 4: tryboot-other refused by the lock (rc 14) is a FAIL, not a PASS" '[ "$DRC" != 0 ] && grep -q "^FAIL nodeX: .*tryboot-other" <<< "$OUT"'
dv valid ok verdict
expect "T-D2 item 4: tryboot-other refused on the verdict is a PASS" 'grep -q "^PASS nodeX: tryboot-other refused on verdict" <<< "$OUT"'
for v in "f5 too-new" "f5 broken"; do
	dv "$v" ok verdict
	expect "T-D2 an f5 node ($v): neither boot-tidy nor tryboot-other is run (calls: $CALLS), the section passes" \
		'[ "$DRC" = 0 ] && ! grep -qw boot-tidy "$T/calls" && ! grep -qw tryboot-other "$T/calls" && ! grep -q "^FAIL" <<< "$OUT"'
done

echo "405-DV-TIDY cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
