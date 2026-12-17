#!/bin/bash
# tests/405/slot-write-405.sh <feed/batman-provision/files> <batman-provhelper binary> — #405 new boot format
# (design docs/design/405-signed-boot-design-v3.md §2.1-§2.6, §3.1, §3.2, §6a, §7; trace docs/design/405-trace.md).
# Black box: the whole `batman-slot` on a REAL new-format A/B card on a loop device. The card is built HERE from the
# design's layout (§2.1), not by build-gpt-ab-card.sh, so the test pins the layout independently of the code under
# test. Fixed paths point at a sandbox exactly as tests/sl7/slot-floor-255.sh does. Stubbed external tools in the real
# tools' output format: vcmailbox, vcgencmd (get_throttled, bootloader_version, bootloader_config — the samples are
# the third bench Pi 4's real output, 2026-12-12), reboot, and `batman-provhelper --ota-gate` (rc 0; every other
# helper call goes to the real binary). Root (losetup, sgdisk, mkfs, mount). Zero cases = FAIL.
#
# Interfaces this test fixes (the design names them; the format is decided here and recorded in the trace, row C18):
#   /rom/usr/share/batman/ab-layout   KEY=VALUE lines: guid_a guid_b gpt_boot_a gpt_boot_b fw_a fw_b boot_mib img_bytes
#   /rom/usr/share/batman/eeprom-verified   "<timestamp> <sha256>" lines; sha256 = of the `vcgencmd bootloader_config`
#                                           lines that are not empty, not a comment, not a [section], sorted (LC_ALL=C),
#                                           each ending in \n. Third bench Pi 4: 1790164934 e60abc25…f22c.
#   payload dir for `write <dir>` (rootfs on stdin, as today): SHA256SUMS (exactly boot.img, boot.sig, root.squashfs),
#                                           metadata, boot.img, boot.sig.
#   rc 21 = a refusal that lasts until a maintainer acts (§2.6, §3.1).
#
# Written BEFORE the code (global rule): on main every new-format case is expected to FAIL; the run on main is the
# negative control and its result goes into the trace's "負對照" column.
set -u
. "$(cd "$(dirname "$0")" && pwd)/lib-card.sh"

# ================= C19 fw_part from ab-layout (E5b) =================
reset
umount "$T/boot"; dd if="${LOOP}p1" of="$T/p1.sec0" bs=512 count=1 status=none; dd if=/dev/zero of="${LOOP}p1" bs=512 count=1 conv=fsync status=none
run fw-part B
expect "C19 fw-part B with p1's boot sector zeroed: 2 from ab-layout (today's FAT count says 1)" '[ "$RC" = 0 ] && [ "$(cat "$T/out")" = 2 ]'
dd if="$T/p1.sec0" of="${LOOP}p1" bs=512 count=1 conv=fsync status=none; mount -t vfat "${LOOP}p1" "$T/boot"

# ================= bootinfo (§6a: the fields stay, the meaning of bad=1 widens; nothing after --) =================
reset; run bootinfo B
expect "S1 bootinfo B on a bootable new-format slot: verified=- bad=0 bootcfg=sha256(CONFIG.TXT) -- and nothing after" \
	'[ "$RC" = 0 ] && [ "$(cat "$T/out")" = "$(printf "verified=-\nbad=0\nbootcfg=%s\n--" $KEY8)" ]'
reset; b true; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null && $FE "${LOOP}p3" drop BOOT.IMG >/dev/null; run bootinfo B
expect "S2 bootinfo B, image named BOOTOFF.IMG (no BATMAN-BAD): bad=1" '[ "$RC" = 0 ] && sed -n 2p "$T/out" | grep -qx bad=1'
reset; mount -t vfat "${LOOP}p3" "$T/p3m" && printf 'boot_ramdisk=1\n# edited\n' > "$T/p3m/CONFIG.TXT" && umount "$T/p3m"; run bootinfo B
# bad=1: a slot whose CONFIG.TXT is not the one line cannot be chosen (§2.2, state row S12); corrected 2026-12-13 to agree
# with tests/405/bootinfo-405.sh (this case named bad=0 in its title but never checked it)
expect "S12 bootinfo B with an edited CONFIG.TXT: bootcfg is its hash (not the key-8 constant), bad=1" \
	'[ "$RC" = 0 ] && sed -n 2p "$T/out" | grep -qx bad=1 && sed -n 3p "$T/out" | grep -qx "bootcfg=$(printf "boot_ramdisk=1\n# edited\n" | sha256sum | cut -d" " -f1)"'
reset; dd if=/dev/zero of="${LOOP}p3" bs=512 count=1 conv=fsync status=none; run bootinfo B
expect "S13 bootinfo B, outer not mountable: rc 0, bad=1, bootcfg = 64 zeros" \
	'[ "$RC" = 0 ] && sed -n 2p "$T/out" | grep -qx bad=1 && sed -n 3p "$T/out" | grep -qx "bootcfg=$ZEROS"'
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; run bootinfo B
expect "S9 bootinfo B with two image names: bad=1" '[ "$RC" = 0 ] && sed -n 2p "$T/out" | grep -qx bad=1'
reset; $FE "${LOOP}p3" zerosize BOOT.IMG >/dev/null; run bootinfo B
expect "S11 bootinfo B with a zero-size BOOT.IMG: bad=1" '[ "$RC" = 0 ] && sed -n 2p "$T/out" | grep -qx bad=1'

# ================= write: the happy path (§3.1 steps 1-10) =================
reset; payload "$T/pl"; FATB=$($FE "${LOOP}p3" info BOOT.IMG)
runin "$T/new.sq" write "$T/pl"; WRC=$RC; FATA=$($FE "${LOOP}p3" info BOOT.IMG)
expect "X5 write B: rc 0; BOOT.IMG = payload boot.img, BOOT.SIG = payload boot.sig, no BATMAN-BAD / BOOTOFF.IMG / BOOTNEW.SIG, VERIFIED = sums+boot_id, root = payload" \
	'[ "$RC" = 0 ] && [ "$(bsum BOOT.IMG)" = "$(sha256sum < "$T/pl/boot.img" | cut -d" " -f1)" ] && [ "$(bsum BOOT.SIG)" = "$(sha256sum < "$T/pl/boot.sig" | cut -d" " -f1)" ] && ! bhas BATMAN-BAD && ! bhas BOOTOFF.IMG && ! bhas BOOTNEW.SIG && [ "$(bcat BATMAN-VERIFIED)" = "$(PSHA "$T/pl") $BID" ] && rootB_is "$T/new.sq" && [ "$(bcat CONFIG.TXT)" = boot_ramdisk=1 ]'
expect "W6 write B overwrites in place: write rc 0 and BOOT.IMG keeps its first cluster and size ($FATB)" '[ "$WRC" = 0 ] && [ -n "$FATB" ] && [ "$FATA" = "$FATB" ]'
expect "X5 write rc 0 does not arm (tryboot flag 0)" '[ "$WRC" = 0 ] && [ "$(cat "$T/vc.flag")" = 0 ]'
printf '%s\n' "$KEY8" > "$T/key8"; run arm "$(PSHA "$T/pl")" "$T/key8"
expect "S1 arm the slot written in this boot (key-8 list = the constant): rc 0, flag set" '[ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 1 ]'

# ================= write: refusals before anything is touched (§3.1) =================
for v in fourth small bigsig oldfmt; do
	reset; payload "$T/pl" "$v"; runin "$T/new.sq" write "$T/pl"
	expect "P1/P2 write B, payload '$v': rc 13, slot untouched (counts only if the valid write X5 succeeded)" '[ "$WRC" = 0 ] && known && [ "$RC" = 13 ] && eval "$untouched"'
done
reset; payload "$T/pl"; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; runin "$T/new.sq" write "$T/pl"
expect "S9/P5 write B with two image names: rc 21, nothing written (no BATMAN-BAD, root unchanged)" 'known && [ "$RC" = 21 ] && ! bhas BATMAN-BAD && rootB_is "$T/b.sq"'
reset; payload "$T/pl"; $FE "${LOOP}p3" zerosize BOOT.IMG >/dev/null; runin "$T/new.sq" write "$T/pl"
expect "S11/P5 write B with a zero-size BOOT.IMG: rc 21, not deleted on the node" 'known && [ "$RC" = 21 ] && bhas BOOT.IMG && rootB_is "$T/b.sq"'
reset; payload "$T/pl"; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null; runin "$T/new.sq" write "$T/pl"
expect "S10 write B with neither name (48 MiB lost, space left): creates a new image and completes, rc 0" \
	'[ "$RC" = 0 ] && [ "$(bsum BOOT.IMG)" = "$(sha256sum < "$T/pl/boot.img" | cut -d" " -f1)" ] && ! bhas BATMAN-BAD'
reset; payload "$T/pl"; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null
mount -t vfat "${LOOP}p3" "$T/p3m" && { head -c $((60 * MIB)) /dev/zero > "$T/p3m/FILL.BIN"; umount "$T/p3m"; }
runin "$T/new.sq" write "$T/pl"
expect "S10/P5 write B with neither name and no room for 48 MiB: rc 21" 'known && [ "$RC" = 21 ] && rootB_is "$T/b.sq"'
reset; payload "$T/pl"; mount -t vfat "${LOOP}p3" "$T/p3m" && { printf 'boot_ramdisk=1\n# edited\n' > "$T/p3m/CONFIG.TXT"; umount "$T/p3m"; }
runin "$T/new.sq" write "$T/pl"
expect "P4 write B whose CONFIG.TXT is not the one line: refused (rc 13), slot not written (counts only if X5 succeeded)" '[ "$WRC" = 0 ] && known && [ "$RC" = 13 ] && rootB_is "$T/b.sq"'

# ================= EEPROM (§2.6) =================
reset; payload "$T/pl"; printf 'BOOT_ORDER=0xf41\n' > "$T/ee.extra"; runin "$T/new.sq" write "$T/pl"
expect "P7 write with an extra EEPROM setting (BOOT_ORDER): rc 21, slot untouched" 'known && [ "$RC" = 21 ] && eval "$untouched"'
reset; payload "$T/pl"; echo 1800000000 > "$T/ee.ts"; runin "$T/new.sq" write "$T/pl"
expect "P7 write with an EEPROM version not on the list: rc 21, slot untouched" 'known && [ "$RC" = 21 ] && eval "$untouched"'
# #580: the list grows (2026-09-23 and 2026-11-17, the same settings): a board on the SECOND line is accepted, a board
# on neither line is still refused. The fixture list has one line elsewhere; it is put back after these two.
EEL="$T/rom/usr/share/batman/eeprom-verified"
printf '%s %s\n%s %s\n' "$EE_TS" "$EE_CFG" 1794947999 "$EE_CFG" > "$EEL"
reset; echo 1794947999 > "$T/ee.ts"; run precheck-node
expect "P7b precheck-node, two-line list, the board on the second line: rc 0" 'known && [ "$RC" = 0 ]'
reset; echo 1800000000 > "$T/ee.ts"; run precheck-node
expect "P7b precheck-node, two-line list, the board on neither line: rc 21" 'known && [ "$RC" = 21 ]'
echo "$EE_TS $EE_CFG" > "$EEL"
reset; payload "$T/pl"; printf 'SIGNED_BOOT=1\n' > "$T/ee.extra"; run precheck-node
expect "P8 precheck-node with an EEPROM setting off the list: rc 21 (refused before the upload)" 'known && [ "$RC" = 21 ]'
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; run precheck-node
expect "P8 precheck-node with two image names on the target: rc 21" 'known && [ "$RC" = 21 ]'
reset; payload "$T/pl"; touch "$T/ee.fail"; runin "$T/new.sq" write "$T/pl"
expect "P6 write while bootloader_version fails: rc 18 (try later), slot untouched" 'known && [ "$RC" = 18 ] && eval "$untouched"'
reset; payload "$T/pl"; touch "$T/ee.hang"; s=$(date +%s); runin "$T/new.sq" write "$T/pl"; e=$(( $(date +%s) - s ))
expect "P6 write while vcgencmd hangs: rc 18 within 30 s (took ${e}s), slot untouched" 'known && [ "$RC" = 18 ] && [ "$e" -lt 30 ] && eval "$untouched"'
pkill -f "$T/bin/vcgencmd" 2>/dev/null

# ================= E8 (#254 check-pvs-shim, owner 2026-12-13): the EEPROM settings text never lands outside RUNDIR =====
# The settings can carry Morse's persistent secrets. With the run dir's tmpfs out of inodes (mktemp fails there, the lock
# file already exists), batman-slot must refuse (rc 18) rather than read them into /tmp.
reset; : > "$T/vc-out.log"; run precheck-node
okrun=$(grep -c . "$T/vc-out.log"); inside=$(grep -c "^$T/run/batman/" "$T/vc-out.log")
expect "E8 precheck-node reads the settings only into the run dir (counts only if read at all: $inside of $okrun: $(head -1 "$T/vc-out.log"))" '[ "$RC" = 0 ] && [ "$okrun" -gt 0 ] && [ "$inside" = "$okrun" ]'
reset; touch "$T/run/batman/batman-slot.flock"
mkdir -p "$T/rdsave"; cp -a "$T/run/batman/." "$T/rdsave/"
mount -t tmpfs -o size=1m,nr_inodes=8,mode=700 tmpfs "$T/run/batman" && cp -a "$T/rdsave/." "$T/run/batman/"
k=0; while touch "$T/run/batman/fill.$k" 2>/dev/null; do k=$((k + 1)); [ $k -gt 50 ] && break; done
: > "$T/vc-out.log"; run precheck-node
outside=$(grep -vc "^$T/run/batman/" "$T/vc-out.log")
umount "$T/run/batman"; rm -rf "$T/rdsave"
expect "E8 run dir cannot hold a temp dir: rc 18, the settings never read outside it (outside reads: $outside)" 'known && [ "$RC" = 18 ] && [ "$outside" = 0 ]'

# ================= boot-tidy (§3.2) on the committed slot A =================
tidy(){ printf 'v1 %s valid\n' "$BID" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"; run boot-tidy; }
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null; tidy
expect "S5 boot-tidy, other slot only renamed (– H –): clears root head, writes BATMAN-BAD disable-finished" \
	'[ "$RC" = 0 ] && rootB_head_clear && bcat BATMAN-BAD | grep -q "^disable-finished"'
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null
dd if=/dev/zero of="${LOOP}p4" bs=64K count=1 conv=fsync status=none; tidy
expect "S6 boot-tidy, renamed and root cleared (– – –): writes BATMAN-BAD disable-finished" \
	'[ "$RC" = 0 ] && bcat BATMAN-BAD | grep -q "^disable-finished" && ! bhas BOOT.IMG'
reset; dd if=/dev/zero of="${LOOP}p4" bs=4 count=1 conv=fsync,notrunc status=none; tidy
expect "S7 boot-tidy, BOOT.IMG present, root magic wrong, no mark: BATMAN-BAD root-unusable, BOOT.IMG kept" \
	'[ "$RC" = 0 ] && bcat BATMAN-BAD | grep -q "^root-unusable" && bhas BOOT.IMG'
reset; dd if=/dev/zero of="${LOOP}p4" bs=64K count=1 conv=fsync status=none
mount -t vfat "${LOOP}p3" "$T/p3m" && { echo "below-floor: 1.5.19 < 1.5.20" > "$T/p3m/BATMAN-BAD"; umount "$T/p3m"; }; tidy
expect "S8 boot-tidy, I – B below-floor and EEPROM on the list: BOOT.IMG renamed to BOOTOFF.IMG" \
	'[ "$RC" = 0 ] && ! bhas BOOT.IMG && bhas BOOTOFF.IMG && bhas BATMAN-BAD'
reset "" "$T/old.sq"; tidy
expect "X3 boot-tidy, other slot below the floor, EEPROM on the list: BOOTOFF.IMG, root head cleared (64 KiB), BATMAN-BAD below-floor" \
	'[ "$RC" = 0 ] && ! bhas BOOT.IMG && bhas BOOTOFF.IMG && rootB_head_clear && bcat BATMAN-BAD | grep -q "^below-floor"'
reset "" "$T/old.sq"; printf 'BOOT_ORDER=0xf41\n' > "$T/ee.extra"; tidy
expect "X4 boot-tidy, below the floor, EEPROM read and off the list: only ②③ (BOOT.IMG kept, root cleared, below-floor)" \
	'[ "$RC" = 0 ] && bhas BOOT.IMG && rootB_head_clear && bcat BATMAN-BAD | grep -q "^below-floor"'
reset "" "$T/old.sq"; touch "$T/ee.fail"; tidy
expect "X4 boot-tidy, below the floor, EEPROM unreadable: nothing this boot" '[ "$RC" = 0 ] && eval "bhas BOOT.IMG && ! bhas BATMAN-BAD && rootB_is \"$T/old.sq\""'
# The two image entries are compared (first cluster and size of each), not the whole FAT area: ③ writes BATMAN-BAD, which
# must allocate a cluster, so a FAT-area hash changes in a correct run too (corrected 2026-12-13, trace §19i).
reset "" "$T/old.sq"; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; R0="$($FE "${LOOP}p3" info BOOT.IMG) / $($FE "${LOOP}p3" info BOOTOFF.IMG)"; tidy
expect "S9/X10 boot-tidy, two names and below the floor: only ②③, both image entries unchanged (no rename on a shared chain: $R0)" \
	'[ "$RC" = 0 ] && [ "$($FE "${LOOP}p3" info BOOT.IMG) / $($FE "${LOOP}p3" info BOOTOFF.IMG)" = "$R0" ] && rootB_head_clear && bcat BATMAN-BAD | grep -q "^below-floor"'
reset; dd if=/dev/zero of="${LOOP}p3" bs=512 count=1 conv=fsync status=none; tidy
expect "S13/X11 boot-tidy, other outer not mountable: nothing done (root intact)" 'rootB_is "$T/b.sq"'

# ================= selecting a slot (§2.2: I, no B, CONFIG.TXT, one name, 48 MiB) =================
sel(){ printf '[all]\ntryboot_a_b=1\nboot_partition=1\n\n[tryboot]\nboot_partition=2\n' > "$T/boot/autoboot.txt"; sync; run rollback; }
reset; sel
expect "S1 rollback to a bootable B (new format): allowed, [all]=2" '[ "$RC" = 0 ] && sed -n "/^\[all\]/,/^\[/p" "$T/boot/autoboot.txt" | grep -qx boot_partition=2'
for st in renamed twonames zerosize config; do
	reset
	case $st in
		renamed) $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null ;;
		twonames) $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null ;;
		zerosize) $FE "${LOOP}p3" zerosize BOOT.IMG >/dev/null ;;
		config) mount -t vfat "${LOOP}p3" "$T/p3m" && { printf 'x\n' > "$T/p3m/CONFIG.TXT"; umount "$T/p3m"; } ;;
	esac
	sel
	expect "S2/S9/S11/S12 rollback to B ($st): refused, [all] stays 1" 'known && [ "$RC" != 0 ] && sed -n "/^\[all\]/,/^\[/p" "$T/boot/autoboot.txt" | grep -qx boot_partition=1'
done

# ================= test-invalidate (§6, O5) =================
reset; run test-invalidate B
expect "O5 test-invalidate on a production rom: refused, B untouched" 'known && [ "$RC" != 0 ] && eval "$untouched"'
reset bench; run test-invalidate A
expect "O5 test-invalidate of the running slot: refused" 'known && [ "$RC" != 0 ]'
reset bench; printf '[all]\ntryboot_a_b=1\nboot_partition=2\n\n[tryboot]\nboot_partition=2\n' > "$T/boot/autoboot.txt"; sync; run test-invalidate B
expect "O5 test-invalidate of the committed default slot: refused" 'known && [ "$RC" != 0 ] && bhas BOOT.IMG'
reset bench; run test-invalidate B
expect "O5 test-invalidate B on a bench rom: BOOTOFF.IMG, root head cleared, BATMAN-BAD" \
	'[ "$RC" = 0 ] && ! bhas BOOT.IMG && bhas BOOTOFF.IMG && rootB_head_clear && bhas BATMAN-BAD'

# ================= the existing guard this design leans on (S15): no write while the running slot is not committed
reset; payload "$T/pl"; echo "$CMDLINE_COMMON root=PARTUUID=${G}4 batman_slot=B" > "$T/cmdline"
printf '\000\000\000\002' > "$T/dt/chosen/bootloader/partition"; printf '\000\000\000\001' > "$T/dt/chosen/bootloader/tryboot"
runin "$T/new.sq" write "$T/pl"
expect "S15 write while running an uncommitted trial of B: rc 10 (existing, batman-slot:575), slot A untouched" '[ "$RC" = 10 ] && [ -f "$T/boot/BOOT.IMG" ]'

echo "405-SLOT-WRITE cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
