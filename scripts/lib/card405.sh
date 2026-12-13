#!/bin/bash
# scripts/lib/card405.sh — the new-format mode of scripts/build-ab-image.sh (Batman #405, design
# docs/design/405-signed-boot-design-v3.md §2.1, §2.6, §2.8, §6a "燒卡工具的輸入"). Run through build-ab-image.sh:
#
#   build:  PAYLOAD=<payload .tar.gz> MANIFEST=<update-manifest.cbor> EEPROM="<timestamp> <config sha256>" OUT=<image>
#           [P6_MB=n] [RELVERIFY=<batman-relverify>] build-ab-image.sh
#   repair: REPAIR_P1=1 DEV=<block device> PAYLOAD=… MANIFEST=… EEPROM=… [RELVERIFY=…] build-ab-image.sh
#
# Before anything is written (a card is made only from what the node would accept):
#   - the payload is exactly SHA256SUMS metadata boot.img boot.sig root.squashfs, every listed sha256 matches,
#     boot.img is img_bytes (ab-layout), boot.sig 1..4096 bytes, the rootfs is not a -wbox test image;
#   - which root S must verify under comes from the payload's own stamp (/etc/batman-build in root.squashfs):
#       rel   -> its /usr/share/batman/release-root.pub must be the pinned scripts/release-root.fpr (no switch skips it)
#       bench -> (BATMAN_BENCH_TRUST=T) its root must be the test root tests/keys/T.pub
#       other -> with a root in the image: S must verify under it; without one: not verified, and it says UNVERIFIED
#     S is checked by batman-relverify (the node's own release.Verify, feed/batman-prov/src/cmd/batman-relverify):
#     RELVERIFY, else built from this checkout with `go`;
#   - EEPROM (the board's bootloader, read with vcgencmd on it) must be a line of the payload's own
#     /usr/share/batman/eeprom-verified — the list the node will enforce (§2.6).
# The card (§2.1): p1 4 MiB +128, p2 132 +1536, p3 1668 +128, p4 1796 +1536, p5 3504 +512, p6 4016 (+P6_MB here, grown
# on first boot); the outers FAT16 with 4 KiB clusters holding CONFIG.TXT (boot_ramdisk=1), BOOT.IMG, BOOT.SIG (and
# autoboot.txt + ab.good on p1). Repair (§2.8) rewrites p1 only: slot B the default, slot A off (BOOTOFF.IMG,
# BATMAN-BAD "repaired"), p2's head cleared; p3–p6 (identity and data) are not touched.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); REPO=$(cd "$HERE/../.." && pwd)
ABL=$REPO/feed/batman-provision/files/usr/share/batman/ab-layout
PINNED=$REPO/scripts/release-root.fpr
TROOT=$REPO/tests/keys/T.pub
MIB=1048576
say(){ echo "card405: $*"; }
die(){ echo "card405: REFUSED: $*" >&2; exit 1; }
lv(){ v=$(sed -n "s/^$1=//p" "$ABL" | head -n 1); [ -n "$v" ] || die "ab-layout has no $1"; printf '%s' "$v"; }
GA=$(lv guid_a); GB=$(lv guid_b); IMGB=$(lv img_bytes); FA=$(lv fw_a); FB=$(lv fw_b)
G=3276af79-0000-4000-8000-00000000000   # bootA 1, rootA 2, bootB 3, rootB 4, config 5, data 6 (as build-gpt-ab-card.sh)
[ "$GA" = "${G}2" ] && [ "$GB" = "${G}4" ] || die "ab-layout GUIDs are not this card's"
for t in sgdisk mkfs.fat tar sha256sum losetup; do command -v $t >/dev/null || die "tool $t missing"; done

PAYLOAD=${PAYLOAD:?PAYLOAD (the new-format payload .tar.gz) is required}
EEPROM=${EEPROM:-}
MANIFEST=${MANIFEST:-}
REPAIR=${REPAIR_P1:-0}
TMP=$(mktemp -d); LO=""; MP=""; RM=""
cleanup(){ set +e; [ -n "$MP" ] && mountpoint -q "$MP" && umount "$MP"; [ -n "$RM" ] && mountpoint -q "$RM" && umount "$RM"
	[ -n "$LO" ] && [ "$REPAIR" != 1 ] && losetup -d "$LO" 2>/dev/null; rm -rf "$TMP"; }
trap cleanup EXIT

# ---- 1. the payload ----------------------------------------------------------------------------
[ -f "$PAYLOAD" ] || die "PAYLOAD $PAYLOAD not found"
want="SHA256SUMS metadata boot.img boot.sig root.squashfs"
got=$(tar -tzf "$PAYLOAD" 2>/dev/null | tr '\n' ' ' | sed 's/ $//') || die "PAYLOAD is not a .tar.gz"
[ "$got" = "$want" ] || die "PAYLOAD members are [$got], not exactly [$want]"
mkdir "$TMP/p"; tar -xzf "$PAYLOAD" -C "$TMP/p" --no-same-owner
for f in boot.img boot.sig root.squashfs metadata SHA256SUMS; do [ -f "$TMP/p/$f" ] && [ ! -L "$TMP/p/$f" ] || die "$f is not a regular file"; done
n=$(awk 'END{print NR}' "$TMP/p/SHA256SUMS")
names=$(awk '{print $2}' "$TMP/p/SHA256SUMS" | LC_ALL=C sort | tr '\n' ' ')
[ "$n" = 3 ] && [ "$names" = "boot.img boot.sig root.squashfs " ] || die "SHA256SUMS does not list exactly boot.img, boot.sig, root.squashfs"
( cd "$TMP/p" && sha256sum -c --quiet --strict SHA256SUMS ) >/dev/null 2>&1 || die "a payload file does not match SHA256SUMS"
[ "$(stat -c %s "$TMP/p/boot.img")" = "$IMGB" ] || die "boot.img is not $IMGB bytes"
s=$(stat -c %s "$TMP/p/boot.sig"); [ "$s" -ge 1 ] && [ "$s" -le 4096 ] || die "boot.sig is $s bytes (1..4096)"
[ "$(head -c 4 "$TMP/p/root.squashfs")" = hsqs ] || die "root.squashfs is not a squashfs"
# shellcheck source=wbox-stamp.sh
. "$HERE/wbox-stamp.sh"
card_wbox_check "$TMP/p/root.squashfs" strict || die "a -wbox test image never goes on a card"

# ---- 2. the image's stamp, its root, and S ------------------------------------------------------
# The image is NEVER mounted here: before S is verified it is untrusted input, and the kernel's squashfs code is not
# exposed to it (code review 2026-12-13). The few files needed are read in userspace with unsquashfs.
command -v unsquashfs >/dev/null || die "unsquashfs missing"
ucat(){ unsquashfs -cat "$TMP/p/root.squashfs" "$1" 2>/dev/null; }
stamp=$(ucat etc/batman-build) || stamp=""
ver=$(printf '%s\n' "$stamp" | sed -n 's/^BATMAN_VERSION=//p' | head -n 1)
[ -n "$ver" ] || die "root.squashfs has no /etc/batman-build version"
ch=$(printf '%s\n' "$stamp" | sed -n 's/^BATMAN_CHANNEL=//p' | head -n 1)
[ -n "$ch" ] || ch=$(printf '%s' "$ver" | sed -n 's/^[0-9.]*-\([a-z]*\)\..*/\1/p')
bench=0; printf '%s\n' "$stamp" | grep -qx 'BATMAN_BENCH_TRUST=T' && bench=1
TD=$TMP/trust; mkdir "$TD"   # the image's own trust files, copied out (release-root.pub, release-min-serial)
ucat usr/share/batman/release-root.pub > "$TD/release-root.pub" || rm -f "$TD/release-root.pub"
ucat usr/share/batman/release-min-serial > "$TD/release-min-serial" || rm -f "$TD/release-min-serial"
[ -s "$TD/release-root.pub" ] || rm -f "$TD/release-root.pub"
relverify(){
	if [ -z "${RELVERIFY:-}" ]; then
		command -v go >/dev/null || die "no verifier: set RELVERIFY to a batman-relverify binary (or put go in PATH)"
		( cd "$REPO/feed/batman-prov/src" && GOFLAGS=-mod=vendor go build -o "$TMP/relverify" ./cmd/batman-relverify ) || die "cannot build batman-relverify"
		RELVERIFY=$TMP/relverify
	fi
	[ -x "$RELVERIFY" ] || die "RELVERIFY $RELVERIFY is not executable"
	[ -n "$MANIFEST" ] && [ -f "$MANIFEST" ] || die "this payload must come with its signed manifest (MANIFEST)"
	out=$("$RELVERIFY" "$MANIFEST" "$TD" "$TMP/p/SHA256SUMS" 2>&1) || die "S: $out"
	say "S verified: $out"
	VERIFIED_FPR=$(printf '%s\n' "$out" | sed -n 's/.* root-fpr=\([0-9a-f]*\).*/\1/p')
}
if [ "$ch" = rel ]; then
	[ -s "$TD/release-root.pub" ] || die "a rel image without a release root"
	[ -f "$PINNED" ] || die "no pinned release root ($PINNED): a rel payload cannot be verified, refusing"
	relverify
	[ "$VERIFIED_FPR" = "$(tr -d ' \n' < "$PINNED")" ] || die "the rel image's root ($VERIFIED_FPR) is not the pinned release root"
	TRUST="rel root $VERIFIED_FPR"
elif [ "$bench" = 1 ]; then
	[ -s "$TD/release-root.pub" ] && cmp -s <(tr -d ' \n' < "$TD/release-root.pub") <(tr -d ' \n' < "$TROOT") \
		|| die "a bench image must trust the test root T"
	relverify
	TRUST="bench root T"
elif [ -s "$TD/release-root.pub" ]; then
	# a non-rel, non-bench image chooses its own root: an S "verified" under it would prove nothing (code review)
	die "a $ch image that carries a release root (neither rel nor bench): no trusted root to check it against"
else
	TRUST="UNVERIFIED"
	say "UNVERIFIED: the $ch image $ver trusts no release root — nothing to verify S against"
fi

# ---- 3. the board's bootloader on the payload's own list ----------------------------------------
[ -n "$EEPROM" ] || die "EEPROM \"<timestamp> <config sha256>\" (vcgencmd on that board) is required"
printf '%s\n' "$EEPROM" | grep -qx '[0-9][0-9]* [0-9a-f]\{64\}' || die "EEPROM is not \"<timestamp> <64 hex>\""
ucat usr/share/batman/eeprom-verified > "$TMP/eev" || die "the image has no eeprom-verified list"
grep -qx "$EEPROM" "$TMP/eev" || die "this board's bootloader ($EEPROM) is not on the image's verified list — update the EEPROM first"
say "payload $ver ($ch), $TRUST, bootloader on the list"

# ---- 4. outers --------------------------------------------------------------------------------
# outer <dev> <label> <id> <A|B> <imgname>: FAT16, 4 KiB clusters, CONFIG.TXT + the image + BOOT.SIG
outer(){
	mkfs.fat -F 16 -S 512 -s 8 -n "$2" -i "$3" "$1" >/dev/null || die "mkfs.fat $1"
	MP=$(mktemp -d); mount -t vfat "$1" "$MP"
	printf 'boot_ramdisk=1\n' > "$MP/CONFIG.TXT"
	cp "$TMP/p/boot.img" "$MP/$5"; cp "$TMP/p/boot.sig" "$MP/BOOT.SIG"
	sync
}
outer_close(){ sync; umount "$MP"; rmdir "$MP"; MP=""; }
autoboot(){ printf '[all]\ntryboot_a_b=1\nboot_partition=%s\n\n[tryboot]\nboot_partition=%s\n' "$1" "$2" > "$MP/autoboot.txt"; cp "$MP/autoboot.txt" "$MP/ab.good"; }

if [ "$REPAIR" = 1 ]; then
	DEV=${DEV:?DEV (the card) is required for REPAIR_P1}
	[ -b "$DEV" ] && [ -b "${DEV}p1" ] && [ -b "${DEV}p2" ] || die "DEV $DEV has no p1 / p2"
	# a partition of the card still mounted (desktop auto-mount) would write its cached FAT back over the rebuilt one
	for pd in "${DEV}"p*; do grep -q "^$pd " /proc/mounts && die "$pd is mounted — unmount every partition of $DEV first"; done
	[ "$(sgdisk -i 1 "$DEV" | sed -n 's/^Partition unique GUID: //p' | tr 'A-F' 'a-f')" = "${G}1" ] || die "$DEV p1 is not this card's bootA"
	say "repair p1 of $DEV: slot B default, slot A off; p3-p6 untouched"
	outer "${DEV}p1" BOOTA 0xBA710001 A BOOTOFF.IMG
	echo "repaired: p1 rebuilt by the flashing tool, slot A waits for an update" > "$MP/BATMAN-BAD"
	autoboot "$FB" "$FA"
	outer_close
	dd if=/dev/zero of="${DEV}p2" bs=65536 count=1 conv=fsync status=none
	say "REPAIR-P1 DONE"
	exit 0
fi

OUT=${OUT:?OUT (the image file) is required}
P6_MB=${P6_MB:-200}
rm -f "$OUT" "$OUT.gz"; truncate -s "$(( 4016 + P6_MB + 2 ))M" "$OUT"
sgdisk -a 2048 \
	-n 1:4M:+128M      -t 1:0700 -c 1:bootA  -u "1:${G}1" \
	-n 2:132M:+1536M   -t 2:8300 -c 2:rootA  -u "2:${G}2" \
	-n 3:1668M:+128M   -t 3:0700 -c 3:bootB  -u "3:${G}3" \
	-n 4:1796M:+1536M  -t 4:8300 -c 4:rootB  -u "4:${G}4" \
	-n 5:3504M:+512M   -t 5:8300 -c 5:config -u "5:${G}5" \
	-n "6:4016M:+${P6_MB}M" -t 6:8300 -c 6:data -u "6:${G}6" "$OUT" >/dev/null
sgdisk -v "$OUT" | grep -q "No problems found" || die "sgdisk -v reports GPT problems"
LO=$(losetup --show -fP "$OUT")
for i in 1 2 3 4 5 6; do k=0; while [ ! -b "${LO}p$i" ] && [ $k -lt 20 ]; do sleep 0.5; k=$((k + 1)); done; [ -b "${LO}p$i" ] || die "${LO}p$i missing"; done
outer "${LO}p1" BOOTA 0xBA710001 A BOOT.IMG; autoboot "$FA" "$FB"; outer_close
outer "${LO}p3" BOOTB 0xBA710003 B BOOT.IMG; outer_close
SQ=$(stat -c %s "$TMP/p/root.squashfs"); ZMB=$(( (SQ + MIB - 1) / MIB + 64 ))
for p in 2 4; do
	dd if=/dev/zero of="${LO}p$p" bs=1M count=$ZMB status=none conv=fsync
	dd if="$TMP/p/root.squashfs" of="${LO}p$p" bs=1M status=none conv=fsync
done
mkfs.ext4 -q -F -b 4096 -O metadata_csum -e remount-ro -L batconfig "${LO}p5"
MP=$(mktemp -d); mount "${LO}p5" "$MP"
sh "$REPO/scripts/r-factory-head.sh" "$MP" || die "R factory HEAD not written"
umount "$MP"; rmdir "$MP"; MP=""
mkfs.ext4 -q -F -b 4096 -L batdata "${LO}p6"
sync; losetup -d "$LO"; LO=""
gzip -1 -kf "$OUT"
say "image $OUT: payload $ver, $TRUST"
echo "BUILD-AB-IMAGE DONE"
