#!/bin/bash
# gpt-card-405.sh — the #405 branch of scripts/build-gpt-ab-card.sh (NEWFMT: $SRC/boot.img + boot.sig), design §2.1 /
# §2.5, trace T1 "卡片不變式". tests/ab-card-invariants.sh covers the loose-file card; this covers the new format:
#   N1 partition starts (MiB) 4 132 1668 1796 3504 4016; the two outers boot_mib (ab-layout) each
#   N2 p2 / p4 PARTUUIDs are ab-layout's guid_a / guid_b
#   N3 the outers are FAT16 with 4 KiB clusters (512 B sectors x 8)
#   N4 each outer: CONFIG.TXT = "boot_ramdisk=1\n", BOOT.IMG / BOOT.SIG = the given ones, no loose boot file
#   N5 p1 autoboot.txt: tryboot_a_b=1, [all] boot_partition=fw_a, [tryboot] boot_partition=fw_b; p3 has none
#   N6 both roots start with the squashfs magic and carry the same image
#   N7 refusals before the card is touched: boot.img not img_bytes; a rootfs with ab-layout but no boot.img
# Negative control: the same N1-N5 assertions on a loose-file card of the same tree must FAIL (they test the format).
# Root (losetup, mount); needs gdisk, dosfstools, mtools, squashfs-tools, parted, rsync.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd); B=$REPO/scripts/build-gpt-ab-card.sh
ABL=$REPO/feed/batman-provision/files/usr/share/batman/ab-layout
[ "$(id -u)" = 0 ] || { echo "gpt-card-405: needs root"; echo "GPT-CARD-405 0 passed, 1 failed"; exit 1; }
W=$(mktemp -d); LOOP=""; pass=0; bad=0
cleanup(){ [ -n "$LOOP" ] && { umount "$W"/m* 2>/dev/null; losetup -d "$LOOP" 2>/dev/null; }; rm -rf "$W"; }
trap cleanup EXIT
ok(){ pass=$((pass+1)); echo "ok   $*"; }
no(){ bad=$((bad+1)); echo "BAD  $*"; }
lv(){ sed -n "s/^$1=//p" "$ABL"; }
IMGB=$(lv img_bytes)

# src <dir> <new|old>: rootfs (with ab-layout for new), boot.img/boot.sig (new) or the loose boot tar (old), data
src(){ local d=$1; rm -rf "$d" "$W/rootfs"; mkdir -p "$d/p1-bootA" "$d/p3-batdata" "$W/rootfs/etc" "$W/rootfs/usr/share/batman"
	echo "dummy" > "$W/rootfs/etc/openwrt_release"
	[ "$2" = new ] && cp "$ABL" "$W/rootfs/usr/share/batman/ab-layout"
	mksquashfs "$W/rootfs" "$d/p2-rootfs-squashfs.img" -comp xz -no-xattrs -all-root -noappend -nopad -quiet
	mkdir -p "$W/boot"; for f in start4.elf fixup4.dat kernel8.img config.txt bcm2711-rpi-4-b.dtb cmdline.txt; do echo "$f" > "$W/boot/$f"; done
	tar -C "$W/boot" -cf "$d/p1-bootA/bootA.tar" .
	if [ "$2" = new ]; then
		mkfs.fat -C -F 16 -S 512 -s 4 "$d/boot.img" $((IMGB / 1024)) >/dev/null 2>&1
		MTOOLS_SKIP_CHECK=1 mcopy -i "$d/boot.img" "$W/boot/kernel8.img" ::/
		printf '%064d\nts: 1\nrsa2048: %0512d\n' 0 0 > "$d/boot.sig"
	fi
	echo keep > "$d/p3-batdata/keepme"; }
build(){ DEV="$LOOP" SRC="$1" EXPECT_SECTORS="$(blockdev --getsz "$LOOP")" SOC=bcm2711 bash "$B" > "$W/build.log" 2>&1; }
st(){ echo $(( $(cat "/sys/class/block/$(basename "$LOOP")p$1/start") / 2048 )); }
sz(){ echo $(( $(cat "/sys/class/block/$(basename "$LOOP")p$1/size") / 2048 )); }
fat(){ od -An -tu1 -j "$2" -N "$3" "${LOOP}p$1" | tr -s ' ' | sed 's/^ //;s/ $//'; }

# the format assertions; prints one line per failed one and returns how many failed
assert(){ local f=0 s; local -a fails=()
	s="$(st 1) $(st 2) $(st 3) $(st 4) $(st 5) $(st 6)"; [ "$s" = "4 132 1668 1796 3504 4016" ] || fails+=("N1 starts $s")
	[ "$(sz 1) $(sz 3)" = "$(lv boot_mib) $(lv boot_mib)" ] || fails+=("N1 outer sizes $(sz 1) $(sz 3)")
	[ "$(blkid -s PARTUUID -o value "${LOOP}p2") $(blkid -s PARTUUID -o value "${LOOP}p4")" = "$(lv guid_a) $(lv guid_b)" ] || fails+=("N2 PARTUUIDs")
	for p in 1 3; do
		[ "$(dd if="${LOOP}p$p" bs=1 skip=54 count=5 2>/dev/null)" = FAT16 ] || fails+=("N3 p$p not FAT16")
		[ "$(fat $p 11 1) $(fat $p 12 1) $(fat $p 13 1)" = "0 2 8" ] || fails+=("N3 p$p cluster: bytes/sector lo,hi + sectors/cluster = $(fat $p 11 1) $(fat $p 12 1) $(fat $p 13 1)")
		mkdir -p "$W/m$p"; mount -o ro "${LOOP}p$p" "$W/m$p" || { fails+=("N4 p$p not mountable"); continue; }
		[ "$(cat "$W/m$p/CONFIG.TXT" 2>/dev/null)" = boot_ramdisk=1 ] && [ "$(od -An -c "$W/m$p/CONFIG.TXT" | tr -d ' ')" = 'boot_ramdisk=1\n' ] || fails+=("N4 p$p CONFIG.TXT")
		cmp -s "$W/m$p/BOOT.IMG" "$SRCD/boot.img" && cmp -s "$W/m$p/BOOT.SIG" "$SRCD/boot.sig" || fails+=("N4 p$p BOOT.IMG / BOOT.SIG are not the given ones")
		for x in kernel8.img start4.elf cmdline.txt bcm2711-rpi-4-b.dtb; do [ -e "$W/m$p/$x" ] && fails+=("N4 p$p carries loose $x"); done
		if [ $p = 1 ]; then
			a=$(tr -d '\r' < "$W/m1/autoboot.txt" 2>/dev/null | tr '\n' ' ')
			[ "$a" = "[all] tryboot_a_b=1 boot_partition=$(lv fw_a)  [tryboot] boot_partition=$(lv fw_b) " ] || fails+=("N5 autoboot.txt: $a")
		else
			[ -e "$W/m3/autoboot.txt" ] && fails+=("N5 p3 carries autoboot.txt")
		fi
		umount "$W/m$p"
	done
	for p in 2 4; do [ "$(head -c4 "${LOOP}p$p")" = hsqs ] || fails+=("N6 p$p is not a squashfs head"); done
	cmp -s -n "$(stat -c %s "$SRCD/p2-rootfs-squashfs.img")" "${LOOP}p2" "${LOOP}p4" || fails+=("N6 the two roots differ")
	for x in "${fails[@]}"; do echo "     - $x"; done
	return ${#fails[@]}; }

truncate -s 5G "$W/card.img"; LOOP=$(losetup -Pf --show "$W/card.img")
# ---- N7 refusals first (each on a sentinel card: nothing may be written)
sent(){ sgdisk -o -n 1:2048:+8M -c 1:sentinel "$LOOP" >/dev/null; }
untouched(){ [ "$(sgdisk -i 1 "$LOOP" | awk -F"'" '/Partition name/{print $2}')" = sentinel ]; }
src "$W/s7" new; truncate -s $((IMGB - 512)) "$W/s7/boot.img"; sent
if build "$W/s7"; then no "N7a a boot.img that is not img_bytes was accepted"
elif grep -q "img_bytes" "$W/build.log" && untouched; then ok "N7a boot.img not img_bytes: refused, card untouched"
else no "N7a refused but not on the size, or the card changed: $(tail -1 "$W/build.log")"; fi
src "$W/s8" new; rm "$W/s8/boot.img" "$W/s8/boot.sig"; sent
if build "$W/s8"; then no "N7b a #405 rootfs without boot.img was accepted"
elif grep -q "needs \$SRC/boot.img\|needs .SRC/boot.img" "$W/build.log" && untouched; then ok "N7b #405 rootfs without boot.img: refused, card untouched"
else no "N7b refused but not for that, or the card changed: $(tail -1 "$W/build.log")"; fi
# ---- the new-format card
SRCD=$W/snew; src "$SRCD" new
if build "$SRCD" && grep -q "BUILD DONE" "$W/build.log"; then
	partprobe "$LOOP" 2>/dev/null; sleep 1
	out=$(assert); n=$?
	[ $n = 0 ] && ok "N1-N6 the new-format card holds every invariant" || { no "N1-N6 $n invariant(s) broken:"; echo "$out"; }
else no "the new-format card did not build: $(tail -3 "$W/build.log" | tr '\n' '|')"; fi
# ---- negative control: a loose-file card of the same tree fails the same assertions
SRCD=$W/sold; src "$SRCD" old
if build "$SRCD" && grep -q "BUILD DONE" "$W/build.log"; then
	partprobe "$LOOP" 2>/dev/null; sleep 1
	cp "$W/snew/boot.img" "$W/snew/boot.sig" "$SRCD/"   # compare against the new ones: the old card has none
	out=$(assert); n=$?
	if [ $n -gt 0 ] && grep -q "N4 p1 CONFIG.TXT" <<< "$out" && grep -q "N3 p1 cluster" <<< "$out"; then ok "NC a loose-file card fails the same assertions ($n, incl. N3 cluster and N4 CONFIG.TXT)"
	else no "NC the loose-file card passed ($n failed): the assertions do not test the format"; echo "$out"; fi
else no "NC the loose-file card did not build: $(tail -3 "$W/build.log" | tr '\n' '|')"; fi
echo "GPT-CARD-405 $pass passed, $bad failed"; [ $bad = 0 ] && [ $pass -gt 0 ]
