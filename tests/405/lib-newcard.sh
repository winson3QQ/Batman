# shellcheck shell=bash
# tests/405/lib-newcard.sh — the #405 new-format card assertions N1-N6 (design 405-signed-boot-design-v3.md §2.1, §2.5;
# trace T1), sourced by tests/405/gpt-card-405.sh (a card built on a loop device) and tests/405/card-invariants-405.sh
# (an image file, what build-board.sh --card-only makes; 405-card-ots-design-v8.md §4.4, T-F2).
# The caller sets LOOP (the card's loop device, partitions as ${LOOP}p<n>), W (a scratch dir for mount points) and ABL
# (the ab-layout file), then: newcard_assert BOOT.IMG BOOT.SIG ROOTFS — prints one line per failed assertion and
# returns how many failed. Root (mount).
lv(){ sed -n "s/^$1=//p" "$ABL"; }
st(){ echo $(( $(cat "/sys/class/block/$(basename "$LOOP")p$1/start") / 2048 )); }
sz(){ echo $(( $(cat "/sys/class/block/$(basename "$LOOP")p$1/size") / 2048 )); }
fat(){ od -An -tu1 -j "$2" -N "$3" "${LOOP}p$1" | tr -s ' ' | sed 's/^ //;s/ $//'; }

# the format assertions; prints one line per failed one and returns how many failed
newcard_assert(){ local bi=$1 bs=$2 rq=$3 f=0 s; local -a fails=()
	s="$(st 1) $(st 2) $(st 3) $(st 4) $(st 5) $(st 6)"; [ "$s" = "4 132 1668 1796 3504 4016" ] || fails+=("N1 starts $s")
	[ "$(sz 1) $(sz 3)" = "$(lv boot_mib) $(lv boot_mib)" ] || fails+=("N1 outer sizes $(sz 1) $(sz 3)")
	[ "$(blkid -s PARTUUID -o value "${LOOP}p2") $(blkid -s PARTUUID -o value "${LOOP}p4")" = "$(lv guid_a) $(lv guid_b)" ] || fails+=("N2 PARTUUIDs")
	for p in 1 3; do
		[ "$(dd if="${LOOP}p$p" bs=1 skip=54 count=5 2>/dev/null)" = FAT16 ] || fails+=("N3 p$p not FAT16")
		[ "$(fat $p 11 1) $(fat $p 12 1) $(fat $p 13 1)" = "0 2 8" ] || fails+=("N3 p$p cluster: bytes/sector lo,hi + sectors/cluster = $(fat $p 11 1) $(fat $p 12 1) $(fat $p 13 1)")
		mkdir -p "$W/m$p"; mount -o ro "${LOOP}p$p" "$W/m$p" || { fails+=("N4 p$p not mountable"); continue; }
		[ "$(cat "$W/m$p/CONFIG.TXT" 2>/dev/null)" = boot_ramdisk=1 ] && [ "$(od -An -c "$W/m$p/CONFIG.TXT" | tr -d ' ')" = 'boot_ramdisk=1\n' ] || fails+=("N4 p$p CONFIG.TXT")
		cmp -s "$W/m$p/BOOT.IMG" "$bi" && cmp -s "$W/m$p/BOOT.SIG" "$bs" || fails+=("N4 p$p BOOT.IMG / BOOT.SIG are not the given ones")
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
	cmp -s -n "$(stat -c %s "$rq")" "${LOOP}p2" "${LOOP}p4" || fails+=("N6 the two roots differ")
	for x in "${fails[@]}"; do echo "     - $x"; done
	return ${#fails[@]}; }

