#!/bin/bash
# build-ab-image.sh — assemble a DISTRIBUTABLE GPT A/B .img (#201/#133) into a loop FILE.
#
# The sibling scripts/build-gpt-ab-card.sh partitions a REAL device and lets p6(data) run to the
# device end, so it can only be run on the physical target. That is why the historical A/B
# distributable (ab-fleet.img.gz) was hand-made and shipped a fixed tiny p6 that never grew (#201).
# This script builds a size-portable .img instead: a SMALL fixed p6, grown to fill the card on
# first boot by 95-batman-storage step 1b/3b (#201). Reproducible: same inputs -> same image.
#
# Layout matches build-gpt-ab-card.sh exactly (bootA/rootA/bootB/rootB/[300M rescue gap]/config/
# data) so a card flashed with this image is identical to one built on-device, except p6 is small
# until first boot.
#
# Inputs:
#   SRC_IMG   a DECOMPRESSED single-slot OpenMANET spi sysupgrade image (p1=boot FAT, p2=rootfs
#             squashfs). We source the boot files and the rootfs squashfs from it, so the A/B image
#             carries the exact same build (must be a build that INCLUDES the #201 fix).
#   OUT       output .img path (a matching .img.gz is written next to it)
#   P6_MB     size of the pre-made data partition (default 200; first boot grows it to fill)
#   SOC       bcm2711 (Pi 4, default) | bcm2710 (Pi 3 / 3A+). bcm2710 adds the #209 v4.3 Pi 3
#             parts on top of the SAME GPT layout: firmware partition p7 (batfw: bootcode.bin +
#             autoboot.txt + empty config.txt) in the 1-4 MiB gap, a hybrid MBR the Pi 3 ROM can
#             read (1=p7 2=bootA 3=bootB 4=ee), and the firmware allow-list check (D4).
#             See scripts/lib/pi3-fwpart.sh.
# Run as root (losetup/mount/mkfs). Designed for the WSL build host.
set -euo pipefail
# #405 the new boot format: a signed payload (PAYLOAD, MANIFEST, EEPROM) builds the §2.1 card, REPAIR_P1=1 rewrites
# p1 only — scripts/lib/card405.sh. The variables below are the old loose-file mode (Pi 3, and Pi 4 until #405 ships).
if [ -n "${PAYLOAD:-}" ] || [ "${REPAIR_P1:-}" = 1 ]; then exec bash "$(dirname "$0")/lib/card405.sh"; fi

SRC_IMG=${SRC_IMG:-}   # optional when BOTH ROOTFS and BOOTDIR are supplied
OUT=${OUT:?set OUT to the output .img path}
P6_MB=${P6_MB:-200}
SOC=${SOC:-bcm2711}
case "$SOC" in bcm2711|bcm2710) ;; *) echo "SOC must be bcm2711 or bcm2710 (got '$SOC')"; exit 1 ;; esac
# shellcheck disable=SC2034  # read by the sourced lib/pi3-fwpart.sh (already root here)
SUDO=""
# shellcheck source=lib/pi3-fwpart.sh
. "$(dirname "$0")/lib/pi3-fwpart.sh"
# shellcheck source=lib/wbox-stamp.sh
. "$(dirname "$0")/lib/wbox-stamp.sh"
# shellcheck source=lib/loop-parts.sh
. "$(dirname "$0")/lib/loop-parts.sh"
if [ -n "$SRC_IMG" ] && [ ! -f "$SRC_IMG" ]; then echo "SRC_IMG set but not found: $SRC_IMG"; exit 1; fi

# Deterministic PARTUUIDs (same scheme as build-gpt-ab-card.sh, traceable to the original card).
G1=3276af79-0000-4000-8000-000000000001   # bootA
G2=3276af79-0000-4000-8000-000000000002   # rootA
G3=3276af79-0000-4000-8000-000000000003   # bootB
G4=3276af79-0000-4000-8000-000000000004   # rootB
G5=3276af79-0000-4000-8000-000000000005   # config
G6=3276af79-0000-4000-8000-000000000006   # data

say(){ echo; echo "=== $* ==="; }
cleanup(){
  set +e
  [ -n "${MB:-}" ] && mountpoint -q "$MB" && umount "$MB"
  [ -n "${MSA:-}" ] && mountpoint -q "$MSA" && umount "$MSA"
  [ -n "${MSB:-}" ] && mountpoint -q "$MSB" && umount "$MSB"
  [ -n "${SLO:-}" ] && losetup -d "$SLO" 2>/dev/null
  [ -n "${OLO:-}" ] && losetup -d "$OLO" 2>/dev/null
  [ -n "${TMP:-}" ] && rm -rf "$TMP"
}
trap cleanup EXIT

TMP=$(mktemp -d)

# --- 1. boot files: from BOOTDIR if given, else harvest from the source image's p1 ------------
mkdir -p "$TMP/boot"
if [ -n "${BOOTDIR:-}" ]; then
	[ -d "$BOOTDIR" ] || { echo "BOOTDIR not found: $BOOTDIR"; exit 1; }
	cp -a "$BOOTDIR"/. "$TMP/boot/"
	echo "boot files from BOOTDIR $BOOTDIR"
else
	say "loop-mount source image ${SRC_IMG:-<unset>} for boot files"
	[ -f "${SRC_IMG:-}" ] || { echo "need BOOTDIR or a valid SRC_IMG for boot files"; exit 1; }
	SLO=$(losetup --show -fP "$SRC_IMG"); partprobe "$SLO" 2>/dev/null; loop_parts_wait "$SLO" 1 || true
	echo "src loop=$SLO"
	[ -b "${SLO}p1" ] || { echo "source image has no p1"; exit 1; }
	MSA=$(mktemp -d)
	mount -o ro "${SLO}p1" "$MSA"
	cp -a "$MSA"/. "$TMP/boot/"
	umount "$MSA"; rmdir "$MSA"; MSA=""
fi
# cmdline.txt/autoboot.txt are regenerated for A/B; drop any single-slot ones we copied.
rm -f "$TMP/boot/cmdline.txt" "$TMP/boot/autoboot.txt"
echo "boot files: $(ls "$TMP/boot" | tr '\n' ' ')"

# The boot files must match SOC: a Pi 4 image passed with SOC=bcm2710 (or the reverse) would build
# a card that the board cannot start, with no fallback on a Pi 3.
if [ "$SOC" = bcm2710 ]; then
	pi3_check_firmware "$TMP/boot" || { echo "refusing: bcm2710 firmware check failed (see above)"; exit 1; }
	ls "$TMP/boot"/bcm2710-*.dtb >/dev/null 2>&1 || { echo "refusing: SOC=bcm2710 but no bcm2710-*.dtb in the boot files"; exit 1; }
	# bootcode.bin moves to p7; the boot slots must not carry it (OTA never rewrites p7, D3)
	mv "$TMP/boot/bootcode.bin" "$TMP/bootcode.bin"
else
	[ -f "$TMP/boot/start4.elf" ] || { echo "refusing: SOC=bcm2711 but no start4.elf in the boot files"; exit 1; }
fi

# rootfs squashfs: PREFER a pristine ROOTFS file (build_dir/.../root.squashfs) over extracting
# from the source image's p2 — a gzip'd release .img can be a few hundred bytes short of 512
# alignment ("trailing garbage"), which truncates the squashfs tail and makes root unmountable
# (kernel panic: "No filesystem could mount root"). The pristine build_dir squashfs is always
# complete (size == superblock bytes_used). Fall back to p2 extraction only when ROOTFS is unset.
if [ -n "${ROOTFS:-}" ]; then
	[ -f "$ROOTFS" ] || { echo "ROOTFS not found: $ROOTFS"; exit 1; }
	m=$(od -An -tx4 -N4 "$ROOTFS" | tr -d ' \n')
	[ "$m" = 73717368 ] || { echo "ROOTFS is not squashfs (magic=$m)"; exit 1; }
	bu=$(od -An -tu8 -j40 -N8 "$ROOTFS" | tr -d ' \n')
	fs=$(stat -c %s "$ROOTFS")
	[ "$bu" = "$fs" ] || { echo "ROOTFS incomplete: bytes_used=$bu != file size=$fs"; exit 1; }
	cp "$ROOTFS" "$TMP/root.squashfs"
	SQUASH_BYTES=$fs
	echo "using pristine ROOTFS $ROOTFS ($SQUASH_BYTES bytes, complete)"
else
	magic=$(od -An -tx4 -N4 "${SLO}p2" | tr -d ' \n')
	[ "$magic" = 73717368 ] || { echo "p2 is not squashfs (magic=$magic)"; exit 1; }
	SQUASH_BYTES=$(od -An -tu8 -j40 -N8 "${SLO}p2" | tr -d ' \n')
	[ "$SQUASH_BYTES" -gt 0 ] 2>/dev/null || { echo "bad squashfs size"; exit 1; }
	psz=$(cat "/sys/class/block/$(basename "$(readlink -f "${SLO}p2")")/size" 2>/dev/null)
	[ -n "$psz" ] && [ "$SQUASH_BYTES" -le "$((psz * 512))" ] || { echo "p2 squashfs ($SQUASH_BYTES) exceeds partition ($((psz*512))) — source image truncated; pass ROOTFS instead"; exit 1; }
	echo "squashfs bytes = $SQUASH_BYTES (extracted from source p2)"
	dd if="${SLO}p2" of="$TMP/root.squashfs" bs=1M count="$SQUASH_BYTES" iflag=count_bytes status=none
fi
[ -n "${SLO:-}" ] && { losetup -d "$SLO"; SLO=""; } || true
# #254 (code review B-M2): never a -wbox TEST image on a card — slot A boots committed, past every node-side gate
card_wbox_check "$TMP/root.squashfs" strict || exit 1
# #405: a Pi 4 image that carries ab-layout is a new-format image; a loose-file card of it cannot be updated (batman-slot
# expects BOOT.IMG / CONFIG.TXT) — use the new mode (PAYLOAD=, scripts/lib/card405.sh). Code review 2026-12-13.
# List first, then match, with no pipe: `unsquashfs -l | grep -qx` under pipefail failed OPEN on a real rootfs (grep stops at
# the match, unsquashfs gets SIGPIPE, the pipeline is 141, the guard let it through — #405, 2026-12-18). A listing that
# fails refuses too: this guard is the only thing between a #405 image and a card batman-slot cannot update.
if [ "$SOC" = bcm2711 ]; then
	_ls=$(unsquashfs -l "$TMP/root.squashfs" 2>/dev/null) || { echo "refusing: cannot list the rootfs (unsquashfs) to tell whether it is a #405 image"; exit 1; }
	if grep -qx 'squashfs-root/usr/share/batman/ab-layout' <<<"$_ls"; then
		echo "refusing: this is a #405 image (it carries /usr/share/batman/ab-layout) — build its card with PAYLOAD=/MANIFEST=/EEPROM= (new format)"; exit 1
	fi
	unset _ls
fi

# --- 2. create the output image file and GPT (small p6) ----------------------------------------
TOTAL_MB=$(( 4016 + P6_MB + 2 ))
say "create ${TOTAL_MB} MiB image $OUT"
rm -f "$OUT"
truncate -s "${TOTAL_MB}M" "$OUT"

say "GPT (bootA/rootA/bootB/rootB/[300M rescue gap]/config/data ${P6_MB}M)"
sgdisk -a 2048 \
  -n 1:4M:+64M      -t 1:0700 -c 1:bootA  -u 1:$G1 \
  -n 2:68M:+1536M   -t 2:8300 -c 2:rootA  -u 2:$G2 \
  -n 3:1604M:+64M   -t 3:0700 -c 3:bootB  -u 3:$G3 \
  -n 4:1668M:+1536M -t 4:8300 -c 4:rootB  -u 4:$G4 \
  -n 5:3504M:+512M  -t 5:8300 -c 5:config -u 5:$G5 \
  -n "6:4016M:+${P6_MB}M" -t 6:8300 -c 6:data -u 6:$G6 \
  "$OUT"

NPART=6
if [ "$SOC" = bcm2710 ]; then
	say "Pi 3: firmware partition p7 (batfw) + hybrid MBR 1=p7 2=bootA 3=bootB 4=ee"
	pi3_add_p7 "$OUT"
	gpt_start() { sgdisk -i "$1" "$OUT" | awk '/^First sector:/{print $3}'; }
	S7=$(gpt_start 7); SA=$(gpt_start 1); SB=$(gpt_start 3)
	pi3_hybrid_mbr "$OUT" "$S7" "$SA" "$SB" || { echo "refusing: hybrid MBR did not read back as expected"; exit 1; }
	FW_A=$(pi3_fw_index "$OUT" "$SA"); FW_B=$(pi3_fw_index "$OUT" "$SB")
	echo "firmware numbering (MBR entry order): bootA=$FW_A bootB=$FW_B"
	NPART=7
fi
sgdisk -v "$OUT" | grep -q "No problems found" || { echo "refusing: sgdisk -v reports GPT problems"; sgdisk -v "$OUT"; exit 1; }

OLO=$(losetup --show -fP "$OUT")
echo "out loop=$OLO"
# The partition nodes appear asynchronously, and udev re-reads the table once losetup closes the device: settle,
# then wait up to 10 s before calling one missing (#209 S5: a Pi 3 card build failed once on "missing
# /dev/loop0p3", then passed; the #405 card405.sh race of 2026-12-26 is the same cause, lib/loop-parts.sh).
loop_parts_wait "$OLO" "$NPART" || { echo "missing a partition of $OLO after 10 s"; exit 1; }

# --- 3. boot slots: mkfs.vfat + populate -------------------------------------------------------
say "mkfs.vfat boot slots + populate"
mkfs.vfat -F 16 -n BOOTA -i 0xBA710001 "${OLO}p1" >/dev/null
mkfs.vfat -F 16 -n BOOTB -i 0xBA710003 "${OLO}p3" >/dev/null
MB=$(mktemp -d)
for slot in A B; do
  if [ "$slot" = A ]; then dev="${OLO}p1"; g=$G2; else dev="${OLO}p3"; g=$G4; fi
  mount "$dev" "$MB"
  # FAT has no owners: copy mode + times only (cp -a fails when the boot files are not root-owned)
  cp -r --preserve=mode,timestamps "$TMP/boot/." "$MB/"
  # rootwait=20 panic=10 (bounded wait + auto-return to the other slot on a dead slot — see
  # build-gpt-ab-card.sh). PARTUUID-rooted so it survives partition-table rewrites.
  echo "console=serial0 console=ttyUSB0,115200 console=tty1 rootfstype=squashfs,ext4 rootwait=20 panic=10 root=PARTUUID=$g batman_slot=$slot" > "$MB/cmdline.txt"
  sync; umount "$MB"
done
if [ "$SOC" = bcm2710 ]; then
	rmdir "$MB"; MB=""
	# Pi 3: autoboot.txt + bootcode.bin + empty config.txt live on p7 only (#209 v4.3 D3); the
	# numbers are the MBR entry order derived above, not hard-coded.
	say "populate p7 (bootcode.bin, autoboot.txt [all]=$FW_A [tryboot]=$FW_B, empty config.txt)"
	pi3_fill_p7 "${OLO}p7" "$TMP/bootcode.bin" "$FW_A" "$FW_B"
else
	# autoboot.txt on bootA (first FAT partition): firmware boot_partition is the FAT-only index, so
	# bootA(gpt1)=1, bootB(gpt3)=2 (NOT 3) — bench-verified in #133.
	mount "${OLO}p1" "$MB"
	printf '%s\n' '[all]' 'tryboot_a_b=1' 'boot_partition=1' '' '[tryboot]' 'boot_partition=2' > "$MB/autoboot.txt"
	sync; umount "$MB"; rmdir "$MB"; MB=""
fi

# --- 4. rootfs slots: zero then write the squashfs to each ------------------------------------
SQUASH_MB=$(( (SQUASH_BYTES + 1048575) / 1048576 ))
ZERO_MB=$(( SQUASH_MB + 64 ))
say "rootfs slots: zero ${ZERO_MB}M then write ${SQUASH_BYTES}-byte squashfs to p2 & p4"
for p in 2 4; do
  dd if=/dev/zero of="${OLO}p${p}" bs=1M count=$ZERO_MB status=none conv=fsync
  dd if="$TMP/root.squashfs" of="${OLO}p${p}" bs=1M count="$SQUASH_BYTES" iflag=count_bytes status=none conv=fsync
done

# --- 5. config + data: ext4 (data stays small; grown on first boot by #201) --------------------
say "mkfs.ext4 config + data (data ${P6_MB}M, first-boot grows to fill — #201)"
# #255 §3: the authoritative partition never keeps writing on broken metadata; R starts at factory (T1):
# a new card's first boot reads factory-pending, never "missing" (F5) — scripts/r-factory-head.sh
mkfs.ext4 -q -F -b 4096 -O metadata_csum -e remount-ro -L batconfig "${OLO}p5"
MP5=$(mktemp -d); mount "${OLO}p5" "$MP5"
sh "$(dirname "$0")/r-factory-head.sh" "$MP5" || { umount "$MP5"; rmdir "$MP5"; echo "refusing: R factory HEAD not written"; exit 1; }
echo "p5: R factory HEAD written ($(head -2 "$MP5/v2/HEAD" | tr '\n' ' '))"
umount "$MP5"; rmdir "$MP5"
mkfs.ext4 -q -F -b 4096 -L batdata   "${OLO}p6"
if [ -n "${P6_PAYLOAD:-}" ]; then
  [ -d "$P6_PAYLOAD" ] || { echo "P6_PAYLOAD not found: $P6_PAYLOAD"; exit 1; }
  # #216 M9: fail loudly BEFORE mount/cp if the payload cannot fit p6 (else a late ENOSPC under set -e).
  # Layout convention (#216 G3): P6_PAYLOAD mirrors p6 — baked docker image tars live at
  # apps/<tenant>/images/*.tar with an images/manifest.sha256 (sha256sum format) beside them;
  # batman-ots-firstload loads them first-boot. (build stays layout-agnostic; the caller stages this.)
  need_kb=$(du -sk "$P6_PAYLOAD" | cut -f1)
  cap_kb=$(( P6_MB * 1024 * 92 / 100 ))   # ~8% ext4 metadata/reserve margin
  [ "$need_kb" -le "$cap_kb" ] || { echo "P6_PAYLOAD ${need_kb}KB exceeds p6 usable ~${cap_kb}KB (P6_MB=${P6_MB}); raise P6_MB"; exit 1; }
  say "populate p6 from P6_PAYLOAD $P6_PAYLOAD (${need_kb}KB into ${P6_MB}M)"
  MP6=$(mktemp -d); mount "${OLO}p6" "$MP6"; cp -a "$P6_PAYLOAD"/. "$MP6"/; sync
  echo "p6 populated ($(du -sh "$MP6" | cut -f1))"
  umount "$MP6"; rmdir "$MP6"
fi

sync
say "final layout"
sgdisk -p "$OUT"
losetup -d "$OLO"; OLO=""
if [ "$SOC" = bcm2710 ]; then
	pi3_assert_mbr "$OUT" "$S7" "$SA" "$SB" || { echo "refusing: hybrid MBR changed during the build"; exit 1; }
	echo "hybrid MBR re-verified: 1=p7@$S7 2=bootA@$SA 3=bootB@$SB 4=ee"
fi

say "gzip -> ${OUT}.gz"
gzip -1 -kf "$OUT"
ls -la "$OUT" "${OUT}.gz"
echo
echo "BUILD-AB-IMAGE DONE"
