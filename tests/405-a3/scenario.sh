#!/bin/sh
# #405 A3: record the block writes of one FAT rename on a real Linux vfat, through an nbdkit journal.
# usage (root, in WSL): scenario.sh <name> <layout p3|p1> <fillers> <hole yes|no> <op off|on> <mount opts>
#   op off = BOOT.IMG -> BOOTOFF.IMG (invalidate step 1); on = BOOTOFF.IMG -> BOOT.IMG (write step 8)
# Output in $OUT/<name>/: pre.img (state when recording starts), journal, entries.txt, meta.txt
set -eu
NAME=$1 LAYOUT=$2 FILL=$3 HOLE=$4 OP=$5 MOPT=$6
HERE=$(cd "$(dirname "$0")" && pwd)
OUT=${OUT:-/root/a3}
D=$OUT/$NAME; rm -rf "$D"; mkdir -p "$D"
IMG=$D/work.img MNT=$D/mnt SOCK=$D/nbd.sock FLAG=$D/recording
mkdir -p "$MNT"

# 128 MiB FAT16, 4 KiB clusters (design §2.1)
truncate -s 128M "$IMG"
mkfs.fat -F 16 -S 512 -s 8 -n BATBOOT "$IMG" >/dev/null

nbdkit -U "$SOCK" -P "$D/nbdkit.pid" python "$HERE/journal_plugin.py" file="$IMG" journal="$D/journal" flag="$FLAG"
for i in 1 2 3 4 5 6 7 8 9 10; do [ -S "$SOCK" ] && break; sleep 0.2; done
nbd-client -unix "$SOCK" /dev/nbd0 -b 512 >/dev/null 2>&1
cleanup() {
	umount "$MNT" 2>/dev/null || true
	nbd-client -d /dev/nbd0 >/dev/null 2>&1 || true
	[ -f "$D/nbdkit.pid" ] && kill "$(cat "$D/nbdkit.pid")" 2>/dev/null || true
}
trap cleanup EXIT

mount -t vfat -o "rw,noatime" /dev/nbd0 "$MNT"
# what a slot's outer holds; p1 also has the slot-selection files and markers
if [ "$LAYOUT" = p1 ]; then
	printf '[all]\ntryboot_a_b=1\nboot_partition=2\n[tryboot]\nboot_partition=1\n' > "$MNT/autoboot.txt"
	cp "$MNT/autoboot.txt" "$MNT/ab.good"
fi
i=0
while [ "$i" -lt "$FILL" ]; do printf 'x\n' > "$MNT/filler-with-a-long-name-$i.txt"; i=$((i + 1)); done
printf 'boot_ramdisk=1\n' > "$MNT/CONFIG.TXT"
img=BOOT.IMG; [ "$OP" = on ] && img=BOOTOFF.IMG
dd if=/dev/zero of="$MNT/$img" bs=1M count=48 status=none
printf 'sig\n' > "$MNT/BOOT.SIG"
[ "$LAYOUT" = p1 ] && printf 'tryother\n' > "$MNT/BATMAN-TRYOTHER"
[ "$HOLE" = yes ] && [ "$FILL" -gt 0 ] && rm "$MNT/filler-with-a-long-name-0.txt"
umount "$MNT"

# remount the way the node does it (plus the variant under test), settle, then record only the rename
mount -t vfat -o "$MOPT" /dev/nbd0 "$MNT"
sync; blockdev --flushbufs /dev/nbd0
touch "$FLAG"
cp --sparse=always "$IMG" "$D/pre.img"
if [ "$OP" = off ]; then mv "$MNT/BOOT.IMG" "$MNT/BOOTOFF.IMG"; else mv "$MNT/BOOTOFF.IMG" "$MNT/BOOT.IMG"; fi
sync; blockdev --flushbufs /dev/nbd0
rm "$FLAG"
umount "$MNT"
printf 'name=%s layout=%s fillers=%s hole=%s op=%s mount=%s kernel=%s\n' "$NAME" "$LAYOUT" "$FILL" "$HOLE" "$OP" "$MOPT" "$(uname -r)" > "$D/meta.txt"
[ -f "$D/journal" ] || : > "$D/journal"
echo "recorded $NAME: $(wc -c < "$D/journal") journal bytes"
