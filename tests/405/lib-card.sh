# shellcheck shell=bash
# tests/405/lib-card.sh — shared by the #405 slot tests (sourced; not run on its own). Builds the design's new-format
# A/B card on a loop device (§2.1), the sandbox around the real batman-slot, the stubs and the helpers. The caller
# passes its own two arguments (<feed/batman-provision/files> <batman-provhelper binary>) and sets set -u first.
# See tests/405/slot-write-405.sh for the interface formats this fixes (ab-layout, eeprom-verified, payload).
F=$(readlink -f "${1:?usage: $0 <feed/batman-provision/files> <batman-provhelper binary>}"); HB=$(readlink -f "${2:?usage}")
BS=$F/usr/sbin/batman-slot; LIBDIR=$F/usr/lib/batman
HERE=$(cd "$(dirname "$0")" && pwd); FE="python3 $HERE/fatedit.py"
[ -f "$BS" ] && [ -x "$HB" ] || { echo "FAIL missing $BS or $HB"; exit 1; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root (loop device)"; exit 1; }
for t in sgdisk mkfs.fat mcopy mksquashfs losetup partprobe python3 flock hexdump; do
	command -v $t >/dev/null || { echo "FAIL tool $t missing"; exit 1; }
done
T=$(mktemp -d); LOOP=""; cases=0; fails=0
cleanup(){ umount "$T/boot" "$T/p3m" "$T/opt" 2>/dev/null; [ -n "$LOOP" ] && losetup -d "$LOOP" 2>/dev/null; rm -rf "$T"; }
trap cleanup EXIT
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails + 1)); }
BID=$(cat /proc/sys/kernel/random/boot_id)
MIB=1048576; IMGB=$((48 * MIB))
KEY8=$(printf 'boot_ramdisk=1\n' | sha256sum | cut -d' ' -f1)   # the key-8 constant, §2.3 (computed: a literal hash trips gitleaks)
ZEROS=0000000000000000000000000000000000000000000000000000000000000000
EE_TS=1790164934; EE_CFG=$(printf 'BOOT_UART=0\nPOWER_OFF_ON_HALT=0\nWAKE_ON_GPIO=1\n' | sha256sum | cut -d' ' -f1)   # e60abc25…f22c
G=3276af79-0000-4000-8000-00000000000
CMDLINE_COMMON="console=serial0 console=ttyUSB0,115200 console=tty1 rootfstype=squashfs,ext4 rootwait=20 panic=10"

# ---- boot.img (§2.1): a 48 MiB FAT16 with the files make-boot-img.sh will put there; the content is placeholder text
mkbootimg(){ # $1 out, $2 tag (makes two images differ), $3 bytes (default 48 MiB)
	local d=$T/bi.$$; rm -rf "$d" "$1"; mkdir -p "$d/overlays"
	printf '%s\n[boot_partition=1]\ncmdline=cmdline-a.txt\n[boot_partition=2]\ncmdline=cmdline-b.txt\n[all]\n' "# $2" > "$d/config.txt"
	echo "[pi4]" > "$d/distroconfig.txt"
	echo "$CMDLINE_COMMON root=PARTUUID=${G}2 batman_slot=A" > "$d/cmdline-a.txt"
	echo "$CMDLINE_COMMON root=PARTUUID=${G}4 batman_slot=B" > "$d/cmdline-b.txt"
	for f in kernel8.img start4.elf fixup4.dat bcm2711-rpi-4-b.dtb overlays/disable-bt.dtbo; do echo "$f $2" > "$d/$f"; done
	mkfs.fat -C -F 16 -S 512 -s 4 -n BOOTIMG "$1" $(( ${3:-$IMGB} / 1024 )) >/dev/null 2>&1 || return 1
	MTOOLS_SKIP_CHECK=1 mcopy -s -i "$1" "$d"/* ::/ || return 1
	rm -rf "$d"; }
mkbootimg "$T/img.card" card || { echo "FAIL cannot make boot.img"; exit 1; }
[ "$(stat -c %s "$T/img.card")" = $IMGB ] || { echo "FAIL boot.img is not 48 MiB"; exit 1; }
echo "placeholder boot.sig card" > "$T/sig.card"

# ---- slot rootfs images with a build stamp and a floor (as tests/sl7)
img(){ local d=$T/r.$$; rm -rf "$d"; mkdir -p "$d/etc" "$d/usr/share/batman"
	printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$2" > "$d/etc/batman-build"
	echo "$3" > "$d/usr/share/batman/release-min-version"
	mksquashfs "$d" "$1" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1; rm -rf "$d"; }
A=1.5.20-wsl.1+a; FA=1.5.20
img "$T/a.sq" "$A" "$FA"; img "$T/b.sq" 1.5.21-wsl.1+b 1.5.20; img "$T/old.sq" 1.5.19-wsl.1+o 1.5.0

# ---- the card, §2.1: p1 4 MiB +128, p2 132 +1536, p3 1668 +128, p4 1796 +1536, p5 3504 +512, p6 4016 rest
truncate -s 5G "$T/card.img"; LOOP=$(losetup -Pf --show "$T/card.img") || { echo "FAIL losetup"; exit 1; }
sgdisk -a 2048 -n 1:4M:+128M -t 1:0700 -c 1:bootA -u 1:${G}1 -n 2:132M:+1536M -t 2:8300 -c 2:rootA -u 2:${G}2 \
	-n 3:1668M:+128M -t 3:0700 -c 3:bootB -u 3:${G}3 -n 4:1796M:+1536M -t 4:8300 -c 4:rootB -u 4:${G}4 \
	-n 5:3504M:+512M -t 5:8300 -c 5:config -u 5:${G}5 -n 6:4016M:0 -t 6:8300 -c 6:data -u 6:${G}6 "$LOOP" >/dev/null \
	|| { echo "FAIL sgdisk"; exit 1; }
partprobe "$LOOP" 2>/dev/null; losetup -d "$LOOP"
. "$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)/scripts/lib/loop-parts.sh"
LOOP=$(loop_parts_attach "$T/card.img" 6) || { echo "FAIL $T/card.img: a partition node is missing"; exit 1; }
mkdir -p "$T/boot" "$T/p3m" "$T/opt"
# outer(p, slot): a fresh FAT16 outer, 4 KiB clusters (§2.1), with CONFIG.TXT, BOOT.IMG, BOOT.SIG (+ p1's autoboot)
outer(){ local p=$1 m
	mkfs.fat -F 16 -S 512 -s 8 -n "BOOT$2" -i "BA71000$p" "${LOOP}p$p" >/dev/null 2>&1 || return 1
	if [ "$p" = 1 ]; then m=$T/boot; else m=$T/p3m; fi
	mount -t vfat "${LOOP}p$p" "$m" || return 1
	printf 'boot_ramdisk=1\n' > "$m/CONFIG.TXT"; cp "$T/img.card" "$m/BOOT.IMG"; cp "$T/sig.card" "$m/BOOT.SIG"
	[ "$p" = 1 ] && { printf '[all]\ntryboot_a_b=1\nboot_partition=1\n\n[tryboot]\nboot_partition=2\n' > "$m/autoboot.txt"; echo ok > "$m/ab.good"; }
	sync; [ "$p" = 1 ] || umount "$m"; }
roots(){ dd if="$T/a.sq" of="${LOOP}p2" bs=1M conv=fsync status=none; dd if=/dev/zero of="${LOOP}p4" bs=1M count=80 conv=fsync status=none
	dd if="${1:-$T/b.sq}" of="${LOOP}p4" bs=1M conv=fsync status=none; blockdev --flushbufs "${LOOP}p2" "${LOOP}p4"; }
mkfs.ext4 -q -F "${LOOP}p5"; mkfs.ext4 -q -F "${LOOP}p6"
outer 1 A || { echo "FAIL outer p1"; exit 1; }; outer 3 B || { echo "FAIL outer p3"; exit 1; }; roots

# ---- the sandbox (as tests/sl7)
mkdir -p "$T/dt/chosen/bootloader" "$T/lib" "$T/rom/etc/init.d" "$T/rom/usr/share/batman" "$T/bin"; mkdir -m 755 "$T/run"
printf 'raspberrypi,4-model-b\0brcm,bcm2711\0' > "$T/dt/compatible"
rw(){ sed -e "s#^DISK=/dev/mmcblk0\$#DISK=$LOOP#" -e "s#^BOOTMNT=/boot #BOOTMNT=$T/boot #" -e "s#/proc/cmdline#$T/cmdline#g" \
	-e "s#/proc/device-tree#$T/dt#g" -e "s#/usr/lib/batman/#$T/lib/#g" -e "s#/opt/batdata#$T/opt#g" -e "s#/tmp/run/batman#$T/run/batman#g" \
	-e "s#/rom/#$T/rom/#g" "$1"; }
for l in "$LIBDIR"/*.sh; do rw "$l" > "$T/lib/${l##*/}"; done
rw "$BS" > "$T/batman-slot"; chmod 755 "$T/batman-slot"
grep -q "^DISK=$LOOP\$" "$T/batman-slot" && grep -q "^BOOTMNT=$T/boot " "$T/batman-slot" || { echo "FAIL path rewrite did not apply (batman-slot layout changed?)"; exit 1; }
cat > "$T/bin/batman-provhelper" <<EOF
#!/bin/sh
[ "\$1" = --ota-gate ] && { echo "ota-gate: ok"; exit 0; }
exec "$HB" "\$@"
EOF
cat > "$T/bin/vcmailbox" <<EOF
#!/bin/sh
case "\$1" in
0x00038064) echo "SET \$4" >> "$T/vc.log"; [ -f "$T/vc.ignore" ] || echo "\$4" > "$T/vc.flag"
	echo "0x0000001c 0x80000000 0x00038064 0x00000004 0x80000004 0x0000000\$4 0x00000000" ;;
0x00030064) v=\$(cat "$T/vc.flag" 2>/dev/null || echo 0)
	echo "0x0000001c 0x80000000 0x00030064 0x00000004 0x80000004 0x0000000\$v 0x00000000" ;;
*) exit 1 ;;
esac
EOF
# vcgencmd: the third bench Pi 4's real bootloader output (2026-12-12); $T/ee.* switch it for a case
cat > "$T/bin/vcgencmd" <<EOF
#!/bin/sh
case "\$1" in
get_throttled) echo "throttled=0x0" ;;
bootloader_version) [ -f "$T/ee.hang" ] && sleep 120; [ -f "$T/ee.fail" ] && exit 1
	printf '2026/09/23 12:02:14\nversion 456428dcbedc313131e5dc8be59a80f1f55cd9ba (release)\ntimestamp %s\nupdate-time 1790950793\ncapabilities 0x0000007f\n' "\$(cat "$T/ee.ts" 2>/dev/null || echo $EE_TS)" ;;
bootloader_config) exec 3>&1; readlink "/proc/\$\$/fd/3" >> "$T/vc-out.log"   # where the settings text lands (#254 pvs)
	[ -f "$T/ee.hang" ] && sleep 120
	printf '[all]\nBOOT_UART=0\nWAKE_ON_GPIO=1\nPOWER_OFF_ON_HALT=0\n'; cat "$T/ee.extra" 2>/dev/null; echo ;;
*) exit 1 ;;
esac
EOF
printf '#!/bin/sh\necho "REBOOT $*" >> "%s/reboot.log"\nexit 0\n' "$T" > "$T/bin/reboot"
chmod 755 "$T/bin/"*
cat > "$T/rom/usr/share/batman/ab-layout" <<EOF
guid_a=${G}2
guid_b=${G}4
gpt_boot_a=1
gpt_boot_b=3
fw_a=1
fw_b=2
boot_mib=128
img_bytes=$IMGB
cmdline_common=$CMDLINE_COMMON
EOF
echo "$EE_TS $EE_CFG" > "$T/rom/usr/share/batman/eeprom-verified"

# reset [bench]: running slot A committed ([all]=1), nothing armed, p6 mounted, B's outer and root fresh
reset(){
	umount "$T/opt" 2>/dev/null; mount -t tmpfs -o size=8m,mode=755 tmpfs "$T/opt" && mkdir -p -m 700 "$T/opt/state" && mkdir -p "$T/opt/log"
	umount "$T/p3m" 2>/dev/null; outer 3 B >/dev/null || no "reset: outer p3"; roots "${2:-}"
	mount -o remount,rw "$T/boot"; rm -f "$T/boot/BATMAN-TRYOTHER" "$T/boot/BATMAN-BAD"
	printf '[all]\ntryboot_a_b=1\nboot_partition=1\n\n[tryboot]\nboot_partition=2\n' > "$T/boot/autoboot.txt"; sync
	echo "$CMDLINE_COMMON root=PARTUUID=${G}2 batman_slot=A" > "$T/cmdline"
	printf '\000\000\000\000' > "$T/dt/chosen/bootloader/tryboot"; printf '\000\000\000\001' > "$T/dt/chosen/bootloader/partition"
	rm -rf "$T/run/batman"; mkdir -m 700 "$T/run/batman"
	echo 0 > "$T/vc.flag"; : > "$T/vc.log"; : > "$T/reboot.log"; rm -f "$T/ee."* "$T/vc.ignore"
	printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$A" > "$T/rom/etc/batman-build"
	[ "${1:-}" = bench ] && echo BATMAN_BENCH_TRUST=T >> "$T/rom/etc/batman-build"
	echo "$FA" > "$T/rom/usr/share/batman/release-min-version"; touch "$T/rom/etc/init.d/batconverge"; }
run(){ env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" sh "$T/batman-slot" "$@" > "$T/out" 2> "$T/err"; RC=$?; }
runin(){ local i=$1; shift; env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" sh "$T/batman-slot" "$@" < "$i" > "$T/out" 2> "$T/err"; RC=$?; }
expect(){ cases=$((cases + 1)); if eval "$2"; then ok "$1"; else no "$1 — rc=$RC out=[$(tail -4 "$T/out" | tr '\n' '|')] err=[$(tail -3 "$T/err" | tr '\n' '|')]"; fi; }
known(){ ! grep -qi "usage" "$T/err" "$T/out"; }
# B's outer, read-only look (unmounted afterwards); edits with fatedit need it unmounted
b(){ mount -o ro -t vfat "${LOOP}p3" "$T/p3m" 2>/dev/null || return 1; "$@"; local r=$?; umount "$T/p3m"; return $r; }
bhas(){ b test -f "$T/p3m/$1"; }
bsum(){ b sha256sum "$T/p3m/$1" | cut -d' ' -f1; }
bcat(){ b cat "$T/p3m/$1" 2>/dev/null; }
bnames(){ b ls "$T/p3m" | tr '\n' ' '; }
rootB_head_clear(){ [ "$(head -c 65536 "${LOOP}p4" | tr -d '\000' | wc -c)" = 0 ]; }
rootB_is(){ cmp -s -n "$(stat -c %s "$1")" "$1" "${LOOP}p4"; }
untouched='bhas BOOT.IMG && ! bhas BATMAN-BAD && [ "$(bsum BOOT.IMG)" = "$(sha256sum < "$T/img.card" | cut -d" " -f1)" ] && rootB_is "$T/b.sq" && [ "$(cat "$T/vc.flag")" = 0 ]'

# payload <dir> [variant]: a new-format payload (§2.3) with a fresh boot.img; variants break one rule
mkbootimg "$T/img.new" new || { echo "FAIL boot.img new"; exit 1; }
img "$T/new.sq" 1.5.22-wsl.1+n 1.5.20
payload(){ local d=$1; rm -rf "$d"; mkdir -p "$d"
	cp "$T/img.new" "$d/boot.img"; echo "placeholder boot.sig new" > "$d/boot.sig"
	case "${2:-}" in
		small) mkbootimg "$d/boot.img" small $((47 * MIB)) ;;
		bigsig) head -c 5000 /dev/zero | tr '\0' x > "$d/boot.sig" ;;
	esac
	( cd "$d" && sha256sum boot.img boot.sig | sed 's/ \*/  /'; echo "$(sha256sum < "$T/new.sq" | cut -d' ' -f1)  root.squashfs" ) > "$d/SHA256SUMS"
	[ "${2:-}" = fourth ] && { echo "x" > "$d/extra.txt"; echo "$(sha256sum < "$d/extra.txt" | cut -d' ' -f1)  extra.txt" >> "$d/SHA256SUMS"; }
	[ "${2:-}" = oldfmt ] && { mkdir -p "$d/boot"; echo k > "$d/boot/kernel8.img"; printf '%s  boot/kernel8.img\n%s  root.squashfs\n' "$(sha256sum < "$d/boot/kernel8.img" | cut -d' ' -f1)" "$(sha256sum < "$T/new.sq" | cut -d' ' -f1)" > "$d/SHA256SUMS"; }
	printf 'board=ekh-bcm2711\nrelease=1.5.22-wsl.1+n\nsize=%s\nformat=2\n' "$(stat -c %s "$T/new.sq")" > "$d/metadata"; }
PSHA(){ sha256sum < "$1/SHA256SUMS" | cut -d' ' -f1; }

