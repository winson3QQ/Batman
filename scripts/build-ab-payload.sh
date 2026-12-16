#!/bin/sh
# build-ab-payload.sh — assemble a batman A/B sysupgrade image (our dedicated format) from an
# OpenWrt rootfs squashfs + a boot directory. Runs in CI after the firmware build (Linux host with
# coreutils tar) or by hand on a node. The result is fed to `sysupgrade -n <out>` on an A/B card;
# /lib/upgrade/platform.sh (the A/B override) streams it onto the inactive slot and calls
# `batman-slot apply`, which verifies everything it wrote against SHA256SUMS.
# See docs/design/ab-sysupgrade-platform.md and docs/design/209-ab-on-pi3.md.
#
#   build-ab-payload.sh <root.squashfs> <bootdir> <board> <out.tar.gz>
#
# <board> must name the SoC (ekh-bcm2711 / ekh-bcm2710 ...). It is checked against the boot files
# and, when unsquashfs can read it, against the rootfs's own DISTRIB_TARGET (#209 R2): a payload for
# the wrong SoC flashed onto a Pi 3 leaves it unbootable with no fallback.
#
# <bootdir> holds the boot FAT contents. Packed: kernel8.img, *.dtb, overlays/, and every
# start*.elf / fixup*.dat present (Pi 4: start4*; Pi 3: start*, incl. start_cd/fixup_cd that
# gpu_mem=16 loads). NOT packed: bootcode.bin (Pi 3: lives on the never-OTA'd p7, #209 D3),
# autoboot.txt (the A/B control plane), cmdline.txt (per-slot, written by batman-slot), config.txt.
# bcm2710 firmware must be in the allow-list (1.20250430 cannot boot MBR partition 4, #209 D4).
#
# #405 (design v3 §2.3, §2.5): a bcm2711 <bootdir> holding boot.img + boot.sig — make-boot-img.sh's output, copied as it
# is — gives the new format: members SHA256SUMS metadata boot.img boot.sig root.squashfs, SHA256SUMS exactly those three
# files, metadata format=2 (only for messages; the names decide). boot.img must be img_bytes (ab-layout).
set -eu
SQ=${1:-}; BOOTDIR=${2:-}; BOARD=${3:-}; OUT=${4:-}
[ -f "$SQ" ] && [ -d "$BOOTDIR" ] && [ -n "$BOARD" ] && [ -n "$OUT" ] || {
	echo "usage: build-ab-payload.sh <root.squashfs> <bootdir> <board> <out.tar.gz>" >&2; exit 1; }
[ "$(hexdump -n4 -e '4/1 "%c"' "$SQ" 2>/dev/null)" = hsqs ] || { echo "$SQ is not a squashfs" >&2; exit 1; }
fail() { echo "build-ab-payload: $*" >&2; exit 1; }

case "$BOARD" in *bcm2711*) SOC=bcm2711 ;; *bcm2710*) SOC=bcm2710 ;; *) fail "board '$BOARD' names no known SoC (bcm2711/bcm2710)" ;; esac

# the boot files must belong to that SoC
if [ "$SOC" = bcm2710 ]; then
	for f in start.elf start_cd.elf fixup.dat fixup_cd.dat; do [ -f "$BOOTDIR/$f" ] || fail "bcm2710 payload needs $f in $BOOTDIR"; done
	ls "$BOOTDIR"/bcm2710-*.dtb >/dev/null 2>&1 || fail "board says bcm2710 but $BOOTDIR has no bcm2710-*.dtb"
	ALLOW=${FW_ALLOWLIST:-}
	for c in "$(dirname "$0")/../feed/batman-provision/files/usr/share/batman/firmware-allowlist-bcm2710.sha256" \
	         /usr/share/batman/firmware-allowlist-bcm2710.sha256; do
		[ -n "$ALLOW" ] || { [ -f "$c" ] && ALLOW=$c; }
	done
	[ -f "${ALLOW:-}" ] || fail "bcm2710 firmware allow-list not found"
	for f in "$BOOTDIR"/start*.elf "$BOOTDIR"/fixup*.dat; do
		[ -f "$f" ] || continue
		case "${f##*/}" in start4*|fixup4*) continue ;; esac
		grep -v '^#' "$ALLOW" | grep -qx "$(sha256sum "$f" | cut -d' ' -f1)  ${f##*/}" || fail "${f##*/} is not in the bcm2710 allow-list $ALLOW"
	done
elif [ -f "$BOOTDIR/boot.img" ]; then
	NEWFMT=1
	[ -f "$BOOTDIR/boot.sig" ] || fail "$BOOTDIR has boot.img but no boot.sig"
	ABL="$(dirname "$0")/../feed/batman-provision/files/usr/share/batman/ab-layout"
	IMGB=$(sed -n 's/^img_bytes=//p' "$ABL" 2>/dev/null)
	[ -n "$IMGB" ] && [ "$(wc -c < "$BOOTDIR/boot.img" | tr -dc '0-9')" = "$IMGB" ] || fail "boot.img is not img_bytes=${IMGB:-?} (ab-layout)"
	SS=$(wc -c < "$BOOTDIR/boot.sig" | tr -dc '0-9'); [ "$SS" -ge 1 ] && [ "$SS" -le 4096 ] || fail "boot.sig is $SS bytes (1..4096)"
else
	[ -f "$BOOTDIR/start4.elf" ] || fail "board says bcm2711 but $BOOTDIR has no start4.elf"
fi
NEWFMT=${NEWFMT:-0}

# the rootfs must agree too, when it can be read here (unsquashfs is optional on the node)
if command -v unsquashfs >/dev/null 2>&1; then
	tgt=$(unsquashfs -cat "$SQ" etc/openwrt_release 2>/dev/null | sed -n "s/^DISTRIB_TARGET='*[^/]*\/\([^']*\)'*$/\1/p") || tgt=""
	if [ -n "$tgt" ]; then
		[ "$tgt" = "$SOC" ] || fail "rootfs is DISTRIB_TARGET=$tgt but board says $SOC"
		echo "rootfs DISTRIB_TARGET=$tgt matches board"
	else
		echo "WARN: could not read DISTRIB_TARGET from $SQ — board checked against the boot files only" >&2
	fi
fi

T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
cp "$SQ" "$T/root.squashfs"
if [ "$NEWFMT" = 1 ]; then
	cp "$BOOTDIR/boot.img" "$BOOTDIR/boot.sig" "$T/"
else
mkdir -p "$T/boot"
cp "$BOOTDIR/kernel8.img" "$T/boot/" 2>/dev/null || fail "no kernel8.img in $BOOTDIR — refusing (would write a slot with no kernel)"
for f in "$BOOTDIR"/start*.elf "$BOOTDIR"/fixup*.dat "$BOOTDIR"/*.dtb; do
	[ -f "$f" ] && cp "$f" "$T/boot/"
done
[ -d "$BOOTDIR/overlays" ] && cp -r "$BOOTDIR/overlays" "$T/boot/"
fi
SQ_BYTES=$(wc -c < "$SQ" | tr -dc '0-9')
# #254 P3 §3.7.2: release = the rootfs's own BATMAN_VERSION (the app update checks it against the signed version).
# Without it (no unsquashfs here, or a rootfs without the stamp) the payload still installs by ssh sysupgrade; the
# app path refuses it (the node's worker wants metadata release = S's version).
US=${UNSQUASHFS:-unsquashfs}
command -v "$US" >/dev/null 2>&1 || fail "no unsquashfs ($US): cannot read the rootfs's BATMAN_VERSION for metadata release= (set UNSQUASHFS=)"
lst=$("$US" -l "$SQ" 2>/dev/null) || fail "cannot list $SQ with $US"
REL=""
if printf '%s
' "$lst" | grep -qx 'squashfs-root/etc/batman-build'; then
	# the rootfs has its stamp: release= is then required (review r2 A-m3 / B-m4) — an unreadable one is an error
	REL=$("$US" -cat "$SQ" etc/batman-build 2>/dev/null | sed -n 's/^BATMAN_VERSION=//p' | head -1)
	[ -n "$REL" ] || fail "$SQ has etc/batman-build but no readable BATMAN_VERSION"
fi
case "$REL" in *[!A-Za-z0-9.+_-]*) fail "BATMAN_VERSION '$REL' in the rootfs has characters a version cannot have" ;; esac
# #255 SL-7 (docs/design/255-sl7-slots.md §4.2): a stamped rootfs carries its version floor — one line X.Y.Z, not above
# the image's own release X.Y.Z (a floor above itself would make every node refuse this image's own updates and
# rollbacks). The node treats a missing or malformed floor as "refuse"; this stops such an image here.
if [ -n "$REL" ]; then
	printf '%s\n' "$lst" | grep -qx 'squashfs-root/usr/share/batman/release-min-version' \
		|| fail "$SQ has a build stamp but no usr/share/batman/release-min-version (#255 SL-7 version floor)"
	FLOOR=$("$US" -cat "$SQ" usr/share/batman/release-min-version 2>/dev/null) || fail "cannot read the version floor from $SQ"
	[ "$(printf '%s' "$FLOOR" | wc -l)" -le 1 ] && [ "$(printf '%s\n' "$FLOOR" | grep -c .)" = 1 ] || fail "the version floor in $SQ is not one line"
	FLOOR=$(printf '%s' "$FLOOR" | head -n 1)
	printf '%s' "$FLOOR" | grep -Eqx '(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})' || fail "the version floor '$FLOOR' in $SQ is not X.Y.Z"
	RXYZ=${REL%%[-+]*}
	printf '%s' "$RXYZ" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+' || fail "BATMAN_VERSION '$REL' has no X.Y.Z release part"
	# numeric, field by field (1.5.9 < 1.5.14)
	set -- $(echo "$RXYZ" | tr . ' ') $(echo "$FLOOR" | tr . ' ')
	if [ "$1" -lt "$4" ] || { [ "$1" -eq "$4" ] && { [ "$2" -lt "$5" ] || { [ "$2" -eq "$5" ] && [ "$3" -lt "$6" ]; }; }; }; then
		fail "the version floor $FLOOR is above this image's own release $RXYZ ($REL)"
	fi
fi
[ -n "$REL" ] || echo "WARN: $SQ has no etc/batman-build — metadata has no release= (installable by ssh sysupgrade only)" >&2
{ printf 'board=%s\nversion=%s\nsize=%s\n' "$BOARD" "$(date +%Y%m%d-%H%M%S)" "$SQ_BYTES"; [ -n "$REL" ] && printf 'release=%s\n' "$REL"; [ "$NEWFMT" = 1 ] && echo format=2; } > "$T/metadata"
# SHA256SUMS: root.squashfs + every boot/ file, relative paths (batman-slot verifies before AND after writing)
if [ "$NEWFMT" = 1 ]; then
	( cd "$T" && sha256sum boot.img boot.sig root.squashfs ) | sed 's/ \*/  /' > "$T/SHA256SUMS"
	tar -C "$T" -czf "$OUT" SHA256SUMS metadata boot.img boot.sig root.squashfs
	echo "wrote $OUT ($(wc -c < "$OUT") bytes): board=$BOARD soc=$SOC squashfs=$SQ_BYTES bytes, #405 format (boot.img + boot.sig)"
	exit 0
fi
( cd "$T" && sha256sum root.squashfs && find boot -type f | sort | while read -r f; do sha256sum "$f"; done ) > "$T/SHA256SUMS"

# §3.7.2 / F27: SHA256SUMS and metadata first (the node's worker verifies them before it reads the rest), the rootfs
# last. The sysupgrade path takes every member by name (F57), so the order changes nothing there.
tar -C "$T" -czf "$OUT" SHA256SUMS metadata boot root.squashfs
echo "wrote $OUT ($(wc -c < "$OUT") bytes): board=$BOARD soc=$SOC squashfs=$SQ_BYTES bytes, $(grep -c ' boot/' "$T/SHA256SUMS") boot files"
