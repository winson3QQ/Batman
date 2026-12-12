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
partprobe "$LOOP" 2>/dev/null; losetup -d "$LOOP"; LOOP=$(losetup -Pf --show "$T/card.img")
for i in 1 2 3 4 5 6; do [ -b "${LOOP}p$i" ] || { echo "FAIL ${LOOP}p$i missing"; exit 1; }; done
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
0x00038064) echo "SET \$4" >> "$T/vc.log"; echo "\$4" > "$T/vc.flag"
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
bootloader_config) [ -f "$T/ee.hang" ] && sleep 120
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
	echo 0 > "$T/vc.flag"; : > "$T/vc.log"; : > "$T/reboot.log"; rm -f "$T/ee."*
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
expect "S12 bootinfo B with an edited CONFIG.TXT: bootcfg is its hash (not the key-8 constant), bad=0" \
	'[ "$RC" = 0 ] && sed -n 3p "$T/out" | grep -qx "bootcfg=$(printf "boot_ramdisk=1\n# edited\n" | sha256sum | cut -d" " -f1)"'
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
	expect "P1/P2 write B, payload '$v': rc 13, slot untouched" 'known && [ "$RC" = 13 ] && eval "$untouched"'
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
expect "P4 write B whose CONFIG.TXT is not the one line: refused (rc 13), slot not written" 'known && [ "$RC" = 13 ] && rootB_is "$T/b.sq"'

# ================= EEPROM (§2.6) =================
reset; payload "$T/pl"; printf 'BOOT_ORDER=0xf41\n' > "$T/ee.extra"; runin "$T/new.sq" write "$T/pl"
expect "P7 write with an extra EEPROM setting (BOOT_ORDER): rc 21, slot untouched" 'known && [ "$RC" = 21 ] && eval "$untouched"'
reset; payload "$T/pl"; echo 1800000000 > "$T/ee.ts"; runin "$T/new.sq" write "$T/pl"
expect "P7 write with an EEPROM version not on the list: rc 21, slot untouched" 'known && [ "$RC" = 21 ] && eval "$untouched"'
reset; payload "$T/pl"; printf 'SIGNED_BOOT=1\n' > "$T/ee.extra"; run precheck-node
expect "P8 precheck-node with an EEPROM setting off the list: rc 21 (refused before the upload)" 'known && [ "$RC" = 21 ]'
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; run precheck-node
expect "P8 precheck-node with two image names on the target: rc 21" 'known && [ "$RC" = 21 ]'
reset; payload "$T/pl"; touch "$T/ee.fail"; runin "$T/new.sq" write "$T/pl"
expect "P6 write while bootloader_version fails: rc 18 (try later), slot untouched" 'known && [ "$RC" = 18 ] && eval "$untouched"'
reset; payload "$T/pl"; touch "$T/ee.hang"; s=$(date +%s); runin "$T/new.sq" write "$T/pl"; e=$(( $(date +%s) - s ))
expect "P6 write while vcgencmd hangs: rc 18 within 30 s (took ${e}s), slot untouched" 'known && [ "$RC" = 18 ] && [ "$e" -lt 30 ] && eval "$untouched"'
pkill -f "$T/bin/vcgencmd" 2>/dev/null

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
reset "" "$T/old.sq"; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; R0=$($FE "${LOOP}p3" regions | cut -d' ' -f1); tidy
expect "S9/X10 boot-tidy, two names and below the floor: only ②③, the FAT area unchanged (no rename on a shared chain)" \
	'[ "$RC" = 0 ] && [ "$($FE "${LOOP}p3" regions | cut -d" " -f1)" = "$R0" ] && rootB_head_clear && bcat BATMAN-BAD | grep -q "^below-floor"'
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
