#!/bin/bash
# tests/405/slot-interrupt-405.sh <feed/batman-provision/files> <batman-provhelper binary> — #405 interruptions
# (design 405-signed-boot-design-v3.md §3.1, §3.2, §9; trace 405-trace.md rows W1-W16, X6, X12, K9).
# Same card and sandbox as slot-write-405.sh (lib-card.sh). Every row of the design's interruption table is driven
# here in one of two ways:
#   - a fault seam: BATMAN_FAULT_INJECT=die-after-<step> makes `batman-slot write` die right after that step, as a
#     power cut or a killed process would leave it (the seam names below are an interface this test fixes; the
#     existing seams corrupt-after-write and write-hang are reused as they are);
#   - a hand-made outer (tests/405/fatedit.py) for the rename outcomes A3 found that a fault seam cannot make.
# For each: the slot's values (I = BOOT.IMG, H = squashfs at the root head, B = BATMAN-BAD) right after, what the next
# boot (boot-tidy on the committed slot) does, and that the next write completes. A slot left "can be chosen" is a
# failure in every row (K9: every interruption ends in "not bootable" or "bootable but never chosen").
# Step names (§3.1): disarm, rename-off, clear-head, write-bad, write-root, overwrite, rename-sig, rename-on, del-bad.
# Written before the code: on main every row is expected to FAIL (no new-format write at all).
set -u
. "$(cd "$(dirname "$0")" && pwd)/lib-card.sh"

I(){ bhas BOOT.IMG; }
H(){ [ "$(head -c 4 "${LOOP}p4")" = hsqs ]; }
Bm(){ bhas BATMAN-BAD; }
state(){ printf '%s%s%s' "$(I && echo I || echo -)" "$(H && echo H || echo -)" "$(Bm && echo B || echo -)"; }
tidy(){ printf 'v1 %s valid\n' "$BID" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"; run boot-tidy; }
# never chosen: bootinfo says bad=1 and rollback refuses (a slot that is I H B, or I – B, must not be selected)
notchosen(){ run bootinfo B; sed -n 2p "$T/out" | grep -qx bad=1 || return 1
	printf '[all]\ntryboot_a_b=1\nboot_partition=1\n\n[tryboot]\nboot_partition=2\n' > "$T/boot/autoboot.txt"; sync; run rollback
	[ "$RC" != 0 ] && sed -n "/^\[all\]/,/^\[/p" "$T/boot/autoboot.txt" | grep -qx boot_partition=1; }
again(){ payload "$T/pl"; runin "$T/new.sq" write "$T/pl"; [ "$RC" = 0 ] && I && H && ! Bm && [ "$(bsum BOOT.IMG)" = "$(sha256sum < "$T/pl/boot.img" | cut -d' ' -f1)" ]; }
die_after(){ reset; payload "$T/pl"; BATMAN_FAULT_INJECT=die-after-$1 runin_env "$T/new.sq" write "$T/pl"; }
runin_env(){ local i=$1; shift; env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" BATMAN_FAULT_INJECT="$BATMAN_FAULT_INJECT" sh "$T/batman-slot" "$@" < "$i" > "$T/out" 2> "$T/err"; RC=$?; }
seamhit(){ grep -q "FAULT INJECTED" "$T/err"; }   # the seam must have fired, or the row proves nothing

# ================= §9 write rows driven by a fault seam =================
# step | state right after | next boot (boot-tidy) does | then
rows='disarm:IH-:nothing
rename-off:-H-:finish
clear-head:---:finish
write-bad:--B:nothing
write-root:-?B:nothing
overwrite:-HB:nothing
rename-sig:-HB:nothing
rename-on:IHB:nothing
del-bad:IH-:nothing'
for row in $rows; do
	step=${row%%:*}; rest=${row#*:}; want=${rest%%:*}; boot=${rest#*:}
	die_after "$step"; got=$(state); fired=$(seamhit && echo y)
	case "$want" in *\?*) w="${want%%\?*}"; ok_state=$([ "${got#$w}" != "$got" ] && [ "${got%B}" != "$got" ] && echo y) ;; *) ok_state=$([ "$got" = "$want" ] && echo y) ;; esac
	expect "W after $step: write died (seam fired), slot is $want (got $got)" 'known && [ "$RC" != 0 ] && seamhit && [ "$ok_state" = y ]'
	[ "$step" = disarm ] || [ "$step" = del-bad ] || expect "W after $step: the slot is never chosen" 'notchosen'
	case "$boot" in
		finish) tidy; expect "W after $step: next boot completes the disable (no BOOT.IMG, BATMAN-BAD, root head cleared)" '! I && Bm && rootB_head_clear' ;;
		nothing) s0=$(state); tidy; expect "W after $step: next boot leaves it as it is ($s0)" '[ "$fired" = y ] && [ "$ok_state" = y ] && [ "$(state)" = "$s0" ]' ;;
	esac
	expect "W after $step: the next write starts over and completes" 'again'
done

# ================= W10: after step 9 there is no VERIFIED → arm refuses (a VERIFIED of this boot is required)
reset; payload "$T/pl"; runin "$T/new.sq" write "$T/pl"; WRC=$RC
mount -t vfat "${LOOP}p3" "$T/p3m" && { rm -f "$T/p3m/BATMAN-VERIFIED"; umount "$T/p3m"; }
printf '%s\n' "$KEY8" > "$T/key8"; run arm "$(PSHA "$T/pl")" "$T/key8"
expect "W10 written slot without BATMAN-VERIFIED (cut after step 9): write rc 0, then arm refuses (rc 13), flag stays 0" '[ "$WRC" = 0 ] && known && [ "$RC" = 13 ] && [ "$(cat "$T/vc.flag")" = 0 ]'

# ================= W7: verification fails (existing seam corrupt-after-write)
reset; payload "$T/pl"; BATMAN_FAULT_INJECT=corrupt-after-write runin_env "$T/new.sq" write "$T/pl"
expect "W7 write whose read-back does not match: rc 13, – – B with reason verify-failed, flag 0" \
	'known && [ "$RC" = 13 ] && [ "$(state)" = "--B" ] && bcat BATMAN-BAD | grep -q "^verify-failed" && [ "$(cat "$T/vc.flag")" = 0 ]'
expect "W7 the next write completes" 'again'

# ================= W9 / A3 outcomes at step 8 (hand-made): only the new name while B is still there = I H B
reset; payload "$T/pl"; runin "$T/new.sq" write "$T/pl"
mount -t vfat "${LOOP}p3" "$T/p3m" && { echo "writing (cut at step 9)" > "$T/p3m/BATMAN-BAD"; rm -f "$T/p3m/BATMAN-VERIFIED"; umount "$T/p3m"; }
expect "W9 step 8 done, B still there (I H B): bootinfo bad=1, rollback refuses" 'notchosen'
expect "W9 I H B: the next write completes" 'again'

# ================= W14: a KILLed write leaves no lock behind; the next write completes
reset; payload "$T/pl"
( env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" BATMAN_FAULT_INJECT=write-hang sh "$T/batman-slot" write "$T/pl" < "$T/new.sq" > "$T/out.k" 2> "$T/err.k" & echo $! > "$T/kpid"; wait ) &
for _ in $(seq 1 60); do grep -q "FAULT INJECTED" "$T/err.k" 2>/dev/null && break; sleep 1; done
grep -q "FAULT INJECTED" "$T/err.k" 2>/dev/null; hung=$?
pkill -KILL -f "$T/batman-slot write" 2>/dev/null; pkill -KILL -f "sleep 3600" 2>/dev/null; sleep 1
expect "W14 write hung at the seam (fired) and was KILLed: slot is not chosen" '[ "$hung" = 0 ] && notchosen'
run precheck-node
expect "W14 after the KILL the slot lock is free (precheck-node rc 0)" '[ "$hung" = 0 ] && [ "$RC" = 0 ]'
expect "W14 the next write completes" 'again'

# ================= W13: begin_write is idempotent (sysupgrade stage 2: stage-root, stream, apply)
reset; payload "$T/pl"; run stage-root "$T/pl"; dev=$(cat "$T/out")
if [ "$RC" = 0 ] && [ -b "$dev" ]; then dd if="$T/new.sq" of="$dev" bs=1M conv=fsync status=none; fi
run apply "$T/pl"
expect "W13 stage-root → stream → apply: apply does not clear the streamed root, rc 0, root = payload" '[ "$RC" = 0 ] && rootB_is "$T/new.sq" && I && ! Bm'

# ================= W16: the cleared root head (64 KiB) defeats squashfs AND ext4 (rootfstype=squashfs,ext4)
reset bench; mkfs.ext4 -q -F "${LOOP}p4"; run test-invalidate B
expect "W16 test-invalidate on an ext4 root: afterwards neither squashfs nor ext4 mounts it" \
	'[ "$RC" = 0 ] && ! mount -t ext4 -o ro "${LOOP}p4" "$T/p3m" 2>/dev/null && ! mount -t squashfs -o ro "${LOOP}p4" "$T/p3m" 2>/dev/null'
umount "$T/p3m" 2>/dev/null

# ================= W12: disable with the EEPROM off the list does ② ③ only; a cut after ② is I – –, rule 4 marks it
reset "" "$T/old.sq"; printf 'BOOT_ORDER=0xf41\n' > "$T/ee.extra"
printf 'v1 %s valid\n' "$BID" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"
env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" BATMAN_FAULT_INJECT=die-after-clear-head sh "$T/batman-slot" boot-tidy > "$T/out" 2> "$T/err"; RC=$?
expect "W12 boot-tidy (EEPROM off the list) cut after ②: I – – (seam fired)" 'seamhit && [ "$(state)" = "I--" ]'
rm -f "$T/ee.extra"; tidy
expect "W12 next boot: rule 4 writes BATMAN-BAD (root-unusable) on I – –" 'bcat BATMAN-BAD | grep -q "^root-unusable" && [ "$(state)" = "I-B" ]'

echo "405-SLOT-INTERRUPT cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
