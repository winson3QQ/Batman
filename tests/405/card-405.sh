#!/bin/bash
# tests/405/card-405.sh — #405 the flashing tool (design 405-signed-boot-design-v3.md §2.1, §2.6, §2.8, §6a "燒卡工具的輸入";
# trace 405-trace.md rows X1, L1, C11, E6, L15, B4 card half, T1). Runs scripts/build-ab-image.sh (the distributable
# image builder) in its new-format mode against payloads signed by tests/tools/peer/signrel.py with the TEST keys.
# Root (loop devices). Needs python3 with cbor2 + ecdsa (tests/vectors/219-protocol/requirements.txt).
#
# Interface this test fixes (the design names the inputs; the variable names are decided here, trace row C11):
#   build:  PAYLOAD=<new-format payload .tar.gz> MANIFEST=<update-manifest.cbor> EEPROM="<timestamp> <config sha256>"
#           OUT=<image> [P6_MB=n] scripts/build-ab-image.sh
#   repair: REPAIR_P1=1 DEV=<block device> PAYLOAD=… MANIFEST=… EEPROM=… scripts/build-ab-image.sh
#   Which root S must verify under comes from the payload's own stamp (/etc/batman-build in root.squashfs): a rel
#   image → its /usr/share/batman/release-root.pub must match the pinned scripts/release-root.fpr (no skip switch);
#   a bench image (BATMAN_BENCH_TRUST=T) → the root must be the test root T; a wsl / ci image without a root → not
#   verified, and the tool says UNVERIFIED. The EEPROM list is the payload's own /usr/share/batman/eeprom-verified.
# Written before the code: on main build-ab-image.sh has no PAYLOAD mode, so every case is expected to FAIL.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd); TOOL=$REPO/scripts/build-ab-image.sh; SIGN=$REPO/tests/tools/peer/signrel.py
[ "$(id -u)" = 0 ] || { echo "FAIL needs root"; exit 1; }
python3 -c 'import cbor2, ecdsa' 2>/dev/null || { echo "FAIL python3 cbor2/ecdsa missing (tests/vectors/219-protocol/requirements.txt)"; exit 1; }
for t in sgdisk mkfs.fat mcopy mksquashfs unsquashfs losetup; do command -v $t >/dev/null || { echo "FAIL $t missing"; exit 1; }; done
T=$(mktemp -d); LOOPS=""; cases=0; fails=0
cleanup(){ for m in "$T"/m*; do umount "$m" 2>/dev/null; done; for l in $LOOPS; do losetup -d "$l" 2>/dev/null; done; rm -rf "$T"; }
trap cleanup EXIT
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails + 1)); }
expect(){ cases=$((cases + 1)); if eval "$2"; then ok "$1"; else no "$1 — rc=$RC out=[$(tail -3 "$T/out" | tr '\n' '|')]"; fi; }
MIB=1048576; G=3276af79-0000-4000-8000-00000000000
EE_TS=1790164934; EE_CFG=$(printf 'BOOT_UART=0\nPOWER_OFF_ON_HALT=0\nWAKE_ON_GPIO=1\n' | sha256sum | cut -d' ' -f1)

# ---- payloads: new format (§2.3) with a stamped rootfs
mkbootimg(){ local d=$T/bi; rm -rf "$d" "$1"; mkdir -p "$d/overlays"
	printf '# %s\n[boot_partition=1]\ncmdline=cmdline-a.txt\n[boot_partition=2]\ncmdline=cmdline-b.txt\n[all]\n' "$2" > "$d/config.txt"
	for f in distroconfig.txt cmdline-a.txt cmdline-b.txt kernel8.img start4.elf fixup4.dat bcm2711-rpi-4-b.dtb; do echo "$f $2" > "$d/$f"; done
	mkfs.fat -C -F 16 -S 512 -s 4 "$1" $((48 * 1024)) >/dev/null 2>&1 && MTOOLS_SKIP_CHECK=1 mcopy -s -i "$1" "$d"/* ::/; }
# mkpayload <dir> <version> <bench|rel|wsl>: root.squashfs with stamp, keys, EEPROM list; tar.gz at <dir>.tar.gz
mkpayload(){ local d=$1 r=$T/root.$$; rm -rf "$d" "$r"; mkdir -p "$d" "$r/etc" "$r/usr/share/batman"
	printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$2" > "$r/etc/batman-build"
	[ "$3" = bench ] && echo BATMAN_BENCH_TRUST=T >> "$r/etc/batman-build"
	case $3 in bench|rel) cp "$REPO/tests/keys/T.pub" "$r/usr/share/batman/release-root.pub"; echo 1 > "$r/usr/share/batman/release-min-serial" ;; esac
	echo "$EE_TS $EE_CFG" > "$r/usr/share/batman/eeprom-verified"; echo 1.5.20 > "$r/usr/share/batman/release-min-version"
	mksquashfs "$r" "$d/root.squashfs" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1
	mkbootimg "$d/boot.img" "$2"; echo "placeholder boot.sig $2" > "$d/boot.sig"
	( cd "$d" && sha256sum boot.img boot.sig root.squashfs | sed 's/ \*/  /' > SHA256SUMS )
	printf 'board=ekh-bcm2711\nrelease=%s\nsize=%s\nformat=2\n' "$2" "$(stat -c %s "$d/root.squashfs")" > "$d/metadata"
	tar -C "$d" -czf "$d.tar.gz" SHA256SUMS metadata boot.img boot.sig root.squashfs; rm -rf "$r"; }
# sign <payload.tar.gz> <outdir> [signrel options]
sign(){ local p=$1 o=$2; shift 2; ( cd "$REPO/tests/tools/peer" && python3 signrel.py "$p" --board ekh-bcm2711 --out "$o" "$@" ) >/dev/null 2>&1; }
mkpayload "$T/pb" 1.5.22-wsl.1+n bench; sign "$T/pb.tar.gz" "$T/sb" || { echo "FAIL signrel"; exit 1; }
mkpayload "$T/pr" 1.5.22-rel.1+n rel;   sign "$T/pr.tar.gz" "$T/sr" || { echo "FAIL signrel rel"; exit 1; }
mkpayload "$T/pw" 1.5.22-wsl.1+n wsl
sign "$T/pb.tar.gz" "$T/so" --key other; sign "$T/pb.tar.gz" "$T/sx" --bad-sig
mkpayload "$T/pb2" 1.5.23-wsl.1+m bench; sign "$T/pb2.tar.gz" "$T/s2"   # S for ANOTHER payload

# RELVERIFY: the verifier the tool runs (feed/batman-prov/src/cmd/batman-relverify, the node's release.Verify); the
# runner builds it. Added 2026-12-13 with the implementation (trace C11): env -i leaves the tool no go to build it.
RV=${RELVERIFY:-}
build(){ rm -f "$T/out.img" "$T/out.img.gz"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" P6_MB=64 RELVERIFY="$RV" "$@" bash "$TOOL" > "$T/out" 2>&1; RC=$?; }
# a refusal counts only when the same tool, in this run, did build from the valid inputs (GOOD=1): a tool that refuses
# everything (or has no new-format mode at all, as on main) must not pass the refusal cases
GOOD=0
noimg='[ "$GOOD" = 1 ] && [ "$RC" != 0 ] && [ ! -s "$T/out.img" ]'
# img checks
# att runs in $(...): it cannot add to LOOPS itself, so every caller does (a loop left attached broke later tests)
# attach + udev settle + wait for p1..p6 (scripts/lib/loop-parts.sh): without the settle a check or a mount right
# after losetup could meet the partition nodes while udev re-creates them (T1, R3 failed that way, 2026-12-26)
. "$REPO/scripts/lib/loop-parts.sh"
att(){ loop_parts_attach "$1" 6; }
fat16_4k(){ [ "$(dd if="$1" bs=1 skip=13 count=1 status=none | od -An -tu1 | tr -d ' ')" = 8 ] && [ "$(dd if="$1" bs=1 skip=54 count=5 status=none)" = FAT16 ]; }
names(){ local m=$T/m$$; mkdir -p "$m"; mount -o ro -t vfat "$1" "$m" || return 1; ls "$m" | LC_ALL=C sort | tr '\n' ' '; umount "$m"; }
fsum(){ local m=$T/m$$; mkdir -p "$m"; mount -o ro -t vfat "$1" "$m" || return 1; sha256sum < "$m/$2" | cut -d' ' -f1; umount "$m"; }
fcat(){ local m=$T/m$$; mkdir -p "$m"; mount -o ro -t vfat "$1" "$m" || return 1; cat "$m/$2"; umount "$m"; }
start_mib(){ echo $(( $(cat "/sys/class/block/${1##*/}/start") * 512 / MIB )); }
size_mib(){ echo $(( $(cat "/sys/class/block/${1##*/}/size") * 512 / MIB )); }
PB_IMG=$(sha256sum < "$T/pb/boot.img" | cut -d' ' -f1)

# ================= X1 / T1: a bench payload with a valid S and a listed EEPROM → the card of §2.1 =================
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "X1 bench payload, S under T, EEPROM listed: image built" '[ "$RC" = 0 ] && [ -s "$T/out.img" ]'
if [ "$RC" = 0 ] && [ -s "$T/out.img" ] && L=$(att "$T/out.img"); then
	LOOPS="$LOOPS $L"
	GOOD=1
	expect "T1 six partitions, starts 4/132/1668/1796/3504/4016 MiB, boot partitions 128 MiB" \
		'[ -b ${L}p6 ] && [ ! -b ${L}p7 ] && [ "$(start_mib ${L}p1) $(start_mib ${L}p2) $(start_mib ${L}p3) $(start_mib ${L}p4) $(start_mib ${L}p5) $(start_mib ${L}p6)" = "4 132 1668 1796 3504 4016" ] && [ "$(size_mib ${L}p1) $(size_mib ${L}p3)" = "128 128" ]'
	expect "T1 GPT names and PARTUUIDs as today" \
		'[ "$(sgdisk -i 1 $L | sed -n "s/^Partition unique GUID: //p" | tr A-F a-f)" = "${G}1" ] && [ "$(sgdisk -i 4 $L | sed -n "s/^Partition unique GUID: //p" | tr A-F a-f)" = "${G}4" ] && sgdisk -i 3 $L | grep -q "Partition name: .bootB."'
	expect "T1 both outers FAT16 with 4 KiB clusters" 'fat16_4k ${L}p1 && fat16_4k ${L}p3'
	expect "T1 p1 holds exactly autoboot.txt ab.good BOOT.IMG BOOT.SIG CONFIG.TXT" '[ "$(names ${L}p1)" = "BOOT.IMG BOOT.SIG CONFIG.TXT ab.good autoboot.txt " ]'
	expect "T1 p3 holds exactly BOOT.IMG BOOT.SIG CONFIG.TXT" '[ "$(names ${L}p3)" = "BOOT.IMG BOOT.SIG CONFIG.TXT " ]'
	expect "T1 BOOT.IMG on both = the payload boot.img (48 MiB); CONFIG.TXT = boot_ramdisk=1" \
		'[ "$(fsum ${L}p1 BOOT.IMG)" = "$PB_IMG" ] && [ "$(fsum ${L}p3 BOOT.IMG)" = "$PB_IMG" ] && [ "$(fcat ${L}p1 CONFIG.TXT)" = boot_ramdisk=1 ]'
	expect "T1 autoboot.txt: [all] 1, [tryboot] 2, tryboot_a_b=1" \
		'fcat ${L}p1 autoboot.txt | tr -d "\r" | awk "/^\[all\]/{s=1} /^\[tryboot\]/{s=2} s==1&&/^boot_partition=1$/{a=1} s==1&&/^tryboot_a_b=1$/{t=1} s==2&&/^boot_partition=2$/{b=1} END{exit !(a&&b&&t)}"'
	expect "T1 both roots start with the payload root.squashfs" \
		'cmp -s -n $(stat -c %s "$T/pb/root.squashfs") "$T/pb/root.squashfs" ${L}p2 && cmp -s -n $(stat -c %s "$T/pb/root.squashfs") "$T/pb/root.squashfs" ${L}p4'
	cp "$T/out.img" "$T/good.img"
	# T-F2 (405-card-ots-design-v8.md §4.4): the checker build-board.sh --card-only runs on the image this tool made
	RC=0; bash "$REPO/tests/405/card-invariants-405.sh" "$T/good.img" "$T/pb/boot.img" "$T/pb/boot.sig" "$T/pb/root.squashfs" > "$T/out" 2>&1 || RC=$?
	expect "T-F2 card-invariants-405.sh passes on the image card405 built" '[ "$RC" = 0 ] && grep -q " 1 passed, 0 failed" "$T/out"'
else
	for d in layout names fat16 p1 p3 bootimg autoboot roots card-invariants; do cases=$((cases + 1)); no "T1 $d: no image to check"; done
fi

# ================= C11: which S counts =================
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/so/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "C11 bench payload, S signed by a key T did not endorse: refused, no image" "$noimg"
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sx/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "C11 bench payload, S with a broken signature: refused" "$noimg"
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/s2/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "C11 bench payload, a valid S of ANOTHER payload (SHA256SUMS differs): refused" "$noimg"
build PAYLOAD="$T/pb.tar.gz" EEPROM="$EE_TS $EE_CFG"
expect "C11 bench payload without S: refused" "$noimg"
build PAYLOAD="$T/pr.tar.gz" MANIFEST="$T/sr/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "C11 rel payload whose root is not the pinned release root (T here): refused, no skip" "$noimg"
build PAYLOAD="$T/pr.tar.gz" MANIFEST="$T/sr/manifest.cbor" EEPROM="$EE_TS $EE_CFG" SKIP_VERIFY=1 NO_VERIFY=1 BATMAN_ALLOW_UNSIGNED=1
expect "C11 rel payload: no environment switch skips the check" "$noimg"
build PAYLOAD="$T/pw.tar.gz" EEPROM="$EE_TS $EE_CFG"
expect "C11 wsl payload without a root: built, and the tool says UNVERIFIED" '[ "$RC" = 0 ] && [ -s "$T/out.img" ] && grep -q UNVERIFIED "$T/out"'

# ================= E6: the board's EEPROM must be on the payload's list =================
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor"
expect "E6 no EEPROM given: refused" "$noimg"
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="1800000000 $EE_CFG"
expect "E6 EEPROM version not on the payload's list: refused" "$noimg"
build PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="$EE_TS $(printf 'BOOT_ORDER=0xf41\n' | sha256sum | cut -d' ' -f1)"
expect "E6 EEPROM config not the listed one: refused" "$noimg"

# ================= L15 / §2.8: repair p1 only =================
if [ -s "$T/good.img" ]; then
	cp "$T/good.img" "$T/card.img"; L=$(att "$T/card.img"); LOOPS="$LOOPS $L"
	mkdir -p "$T/m5"; mkfs.ext4 -q -F ${L}p5; mount ${L}p5 "$T/m5" && { echo identity > "$T/m5/R-marker"; umount "$T/m5"; }
	sums(){ for p in 3 4 5 6; do sha256sum < ${L}p$p | cut -d' ' -f1; done | tr '\n' ' '; }
	before=$(sums); dd if=/dev/zero of=${L}p1 bs=512 count=1 conv=fsync status=none
	env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin RELVERIFY="$RV" REPAIR_P1=1 DEV="$L" PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="$EE_TS $EE_CFG" bash "$TOOL" > "$T/out" 2>&1; RC=$?
	expect "L15 repair p1: rc 0, p1 is FAT16 again" '[ "$RC" = 0 ] && fat16_4k ${L}p1'
	expect "L15 repair p1: p3, p4, p5, p6 byte-identical (identity and data kept)" '[ "$(sums)" = "$before" ]'
	expect "L15 repair p1: BOOTOFF.IMG (= payload boot.img), BOOT.SIG, CONFIG.TXT, BATMAN-BAD repaired, no BOOT.IMG" \
		'[ "$(names ${L}p1)" = "BATMAN-BAD BOOT.SIG BOOTOFF.IMG CONFIG.TXT ab.good autoboot.txt " ] && [ "$(fsum ${L}p1 BOOTOFF.IMG)" = "$PB_IMG" ] && fcat ${L}p1 BATMAN-BAD | grep -q "^repaired"'
	expect "L15 repair p1: autoboot.txt [all] = 2 (slot B is the default)" 'fcat ${L}p1 autoboot.txt | tr -d "\r" | sed -n "/^\[all\]/,/^\[/p" | grep -qx boot_partition=2'
	expect "L15 repair p1: p2's head is cleared (64 KiB)" '[ "$(head -c 65536 ${L}p2 | tr -d "\000" | wc -c)" = 0 ]'
	dd if=/dev/zero of=${L}p1 bs=512 count=1 conv=fsync status=none
	env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin RELVERIFY="$RV" REPAIR_P1=1 DEV="$L" PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/so/manifest.cbor" EEPROM="$EE_TS $EE_CFG" bash "$TOOL" > "$T/out" 2>&1; RC=$?
	expect "L15 repair p1 with an S from an unendorsed key: refused, p1 left as it was" '[ "$RC" != 0 ] && [ "$(head -c 512 ${L}p1 | tr -d "\000" | wc -c)" = 0 ]'
else
	for d in fat16 kept files autoboot p2 refused; do cases=$((cases + 1)); no "L15 $d: no good image to repair"; done
fi

# ================= code review 2026-12-13: the fixes, each with its negative control =================
# R1 the payload's squashfs is never mounted: a mount that refuses squashfs must not stop the build
mkdir -p "$T/nomount"; printf '#!/bin/sh\ncase " $* " in *" squashfs "*|*"-t squashfs"*) echo "mount: squashfs refused (test)" >&2; exit 32 ;; esac\nexec /usr/bin/mount "$@"\n' > "$T/nomount/mount"
chmod 755 "$T/nomount/mount"
rm -f "$T/out.img"; env -i PATH="$T/nomount:/usr/sbin:/usr/bin:/sbin:/bin" OUT="$T/out.img" P6_MB=64 RELVERIFY="$RV" PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="$EE_TS $EE_CFG" bash "$TOOL" > "$T/out" 2>&1; RC=$?
expect "R1 the payload squashfs is never mounted (a mount that refuses squashfs does not stop the build)" '[ "$RC" = 0 ] && [ -s "$T/out.img" ]'
# R2 a non-rel, non-bench image that carries its own root: refused (it chooses its own root)
mkpayload "$T/pwr" 1.5.22-wsl.1+n wsl
r=$T/root.wr; mkdir -p "$r"; unsquashfs -q -f -d "$r" "$T/pwr/root.squashfs" >/dev/null 2>&1; cp "$REPO/tests/keys/T.pub" "$r/usr/share/batman/release-root.pub"; echo 1 > "$r/usr/share/batman/release-min-serial"
mksquashfs "$r" "$T/pwr/root.squashfs" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1; rm -rf "$r"
( cd "$T/pwr" && sha256sum boot.img boot.sig root.squashfs | sed 's/ \*/  /' > SHA256SUMS && printf 'board=ekh-bcm2711\nrelease=1.5.22-wsl.1+n\nsize=%s\nformat=2\n' "$(stat -c %s root.squashfs)" > metadata && tar -czf "$T/pwr.tar.gz" SHA256SUMS metadata boot.img boot.sig root.squashfs )
sign "$T/pwr.tar.gz" "$T/swr"
build PAYLOAD="$T/pwr.tar.gz" MANIFEST="$T/swr/manifest.cbor" EEPROM="$EE_TS $EE_CFG"
expect "R2 a wsl image that carries a release root (signed by it): refused, no image" "$noimg"
# R3 repair refuses while a partition of the card is mounted
if [ -s "$T/good.img" ]; then
	cp "$T/good.img" "$T/card3.img"; L3=$(att "$T/card3.img"); LOOPS="$LOOPS $L3"; mkdir -p "$T/m3"; mount ${L3}p3 "$T/m3"
	s1=$(sha256sum < ${L3}p1 | cut -d' ' -f1)
	env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin RELVERIFY="$RV" REPAIR_P1=1 DEV="$L3" PAYLOAD="$T/pb.tar.gz" MANIFEST="$T/sb/manifest.cbor" EEPROM="$EE_TS $EE_CFG" bash "$TOOL" > "$T/out" 2>&1; RC=$?
	umount "$T/m3"
	expect "R3 repair with p3 mounted: refused, p1 untouched" '[ "$RC" != 0 ] && grep -q mounted "$T/out" && [ "$(sha256sum < ${L3}p1 | cut -d" " -f1)" = "$s1" ]'
else cases=$((cases + 1)); no "R3: no good image"; fi
# R4 the old loose-file mode refuses a #405 Pi 4 rootfs (it would make a card the new batman-slot cannot update)
mkdir -p "$T/oldboot"; for f in start4.elf fixup4.dat kernel8.img bcm2711-rpi-4-b.dtb config.txt; do echo "$f" > "$T/oldboot/$f"; done
r=$T/root.r4; mkdir -p "$r/usr/share/batman" "$r/etc"; printf 'BATMAN_VERSION=1.5.22-wsl.1+n\n' > "$r/etc/batman-build"; echo x > "$r/usr/share/batman/ab-layout"
# a real rootfs lists ~5700 entries, many AFTER ab-layout: `unsquashfs -l | grep -qx` under pipefail then failed OPEN
# (grep stopped at the match, unsquashfs got SIGPIPE, the pipeline said 141, the guard let it through — #405 2026-12-18).
# 6000 names that sort after usr/ give the same long tail here.
mkdir -p "$r/zz"; ( cd "$r/zz" && seq -w 1 6000 | xargs touch )
mksquashfs "$r" "$T/r4.sq" -comp xz -no-xattrs -all-root -noappend -nopad -quiet -no-progress >/dev/null 2>&1; rm -rf "$r"
rm -f "$T/out.img"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" P6_MB=64 ROOTFS="$T/r4.sq" BOOTDIR="$T/oldboot" SOC=bcm2711 bash "$TOOL" > "$T/out" 2>&1; RC=$?
expect "R4 old mode, a #405 rootfs on bcm2711: refused before any card is made" '[ "$RC" != 0 ] && grep -q "#405 image" "$T/out" && [ ! -s "$T/out.img" ]'

echo "405-CARD cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
