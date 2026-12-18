#!/bin/bash
# tests/sl7/slot-floor-255.sh <feed/batman-provision/files> <batman-provhelper binary> — #255 SL-7
# (docs/design/255-sl7-slots.md §4.1, §4.2; trace docs/design/255-sl7-trace.md rows T1-T6, F1-F3, C1, V1):
# `batman-slot tryboot-other`, `batman-slot boot-tidy` and the version-floor rules of `rollback` / `commit`, black box on
# a REAL A/B card (scripts/build-gpt-ab-card.sh on a loop device) with real squashfs slot images. The whole batman-slot
# runs; only its fixed paths point at a sandbox (DISK -> the loop device, /boot -> the card's p1, /proc/cmdline and
# /proc/device-tree -> files, /rom -> the running image's stamp, /opt/batdata -> a tmpfs, the run dir -> the sandbox).
# Stubbed external tools, in the real tools' output format: vcmailbox (the one-shot tryboot flag: SET / GET words as the
# firmware answers them), vcgencmd (get_throttled), reboot (recorded). The version comparisons are the real helper's.
# Root (losetup, mkfs, mount). Zero cases = FAIL. Written before the code: on main 89466d1 every subcommand case FAILs
# (unknown subcommand) and the floor cases of rollback / commit FAIL (no floor rule) = the negative control.
set -u
F=$(readlink -f "${1:?usage: $0 <feed/batman-provision/files> <batman-provhelper binary>}"); HB=$(readlink -f "${2:?usage}")
BS=$F/usr/sbin/batman-slot; LIBDIR=$F/usr/lib/batman
[ -f "$BS" ] && [ -x "$HB" ] || { echo "FAIL missing $BS or $HB"; exit 1; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root (loop device)"; exit 1; }
REPO=$(cd "$(dirname "$0")/../.." && pwd)
T=$(mktemp -d); LOOP=""; cases=0; fails=0
cleanup(){ umount "$T/boot" "$T/p3m" "$T/opt" 2>/dev/null; [ -n "$LOOP" ] && losetup -d "$LOOP" 2>/dev/null; rm -rf "$T"; }
trap cleanup EXIT
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails + 1)); }
BID=$(cat /proc/sys/kernel/random/boot_id); BID8=$(echo "$BID" | cut -c1-8)
# (NONE: the no-rootfs PARTUUID of the loose-file format; #405 cards switch a slot off by its image name instead)

# ---- the helper's comparisons (S7-V1): the real binary, rc 0 / 1 / 2
# the helper answers with an rc AND one word on stdout (ge / lt / undecided: <why>): an unknown flag on an older helper
# also exits non-zero (main 89466d1: rc 2, no output), so the word is what proves the subcommand ran
vcase(){ cases=$((cases + 1)); o=$("$HB" "$1" "$2" "$3" 2>/dev/null); r=$?; case $4 in 0) w=ge ;; 1) w=lt ;; *) w=undecided ;; esac
	case "$o" in "$w"|"$w:"*) [ "$r" = "$4" ] ;; *) false ;; esac && ok "helper $1 $2 $3 -> $r $o" || no "helper $1 $2 $3 -> rc $r [$o] (want $4 $w)"; }
vcase --version-ge 1.5.14-wsl.42+076f3e4.fw5135c92.bench 1.5.14 0
vcase --version-ge 1.5.13-wsl.9 1.5.14 1
vcase --version-ge garbage 1.5.0 2
vcase --version-ge 1.5.14 1.5.14-rel.1 2
vcase --version-cmp 1.5.21-wsl.1 1.5.20-wsl.9 0
vcase --version-cmp 1.5.20-wsl.1 1.5.20-wsl.1+other 0
vcase --version-cmp 1.5.20-wsl.0 1.5.20-wsl.1 1
vcase --version-cmp 1.5.20-rel.1 1.5.20-wsl.1 2
vcase --version-cmp garbage 1.5.20 2

# ---- the card
mkdir -p "$T/src/p1-bootA" "$T/src/p3-batdata" "$T/r0/etc" "$T/bootsrc"
echo "dummy rootfs" > "$T/r0/etc/openwrt_release"
mksquashfs "$T/r0" "$T/src/p2-rootfs-squashfs.img" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1
for f in start4.elf fixup4.dat kernel8.img config.txt bcm2711-rpi-4-b.dtb cmdline.txt; do echo "$f placeholder" > "$T/bootsrc/$f"; done
# #405: a new-format card — boot.img (48 MiB FAT16, as make-boot-img.sh makes) + boot.sig, copied by the card builder
mkfs.fat -C -F 16 -S 512 -s 4 "$T/src/boot.img" $((48 * 1024)) >/dev/null 2>&1 && MTOOLS_SKIP_CHECK=1 mcopy -i "$T/src/boot.img" "$T/bootsrc/kernel8.img" ::/ \
	|| { echo "FAIL boot.img"; exit 1; }
echo "placeholder boot.sig" > "$T/src/boot.sig"
echo payload > "$T/src/p3-batdata/keepme"
truncate -s 5G "$T/card.img"; LOOP=$(losetup -Pf --show "$T/card.img") || { echo "FAIL losetup"; exit 1; }
DEV="$LOOP" SRC="$T/src" EXPECT_SECTORS="$(blockdev --getsz "$LOOP")" SOC=bcm2711 bash "$REPO/scripts/build-gpt-ab-card.sh" > "$T/build.log" 2>&1 \
	&& grep -q "BUILD DONE" "$T/build.log" || { echo "FAIL card build: $(tail -3 "$T/build.log" | tr '\n' ' ')"; exit 1; }
FW_A=$(sed -n 's/.*bootA[^=]*=\([0-9]\).*/\1/p' "$T/build.log" | tail -1); FW_B=$(sed -n 's/.*bootB[^=]*=\([0-9]\).*/\1/p' "$T/build.log" | tail -1)
[ -n "$FW_A" ] && [ -n "$FW_B" ] || { echo "FAIL firmware numbering not in the build log"; exit 1; }
mkdir -p "$T/boot" "$T/p3m" "$T/opt"; mount "${LOOP}p1" "$T/boot" || { echo "FAIL mount p1"; exit 1; }
[ -f "$T/boot/BOOT.IMG" ] || { echo "FAIL the card is not new-format (no BOOT.IMG on p1)"; exit 1; }

# ---- the sandbox
mkdir -p "$T/dt/chosen/bootloader" "$T/lib" "$T/rom/etc/init.d" "$T/rom/usr/share/batman" "$T/bin"; mkdir -m 755 "$T/run"
printf 'raspberrypi,4-model-b\0brcm,bcm2711\0' > "$T/dt/compatible"
rw(){ sed -e "s#^DISK=/dev/mmcblk0\$#DISK=$LOOP#" -e "s#^BOOTMNT=/boot #BOOTMNT=$T/boot #" -e "s#/proc/cmdline#$T/cmdline#g" \
	-e "s#/proc/device-tree#$T/dt#g" -e "s#/usr/lib/batman/#$T/lib/#g" -e "s#/opt/batdata#$T/opt#g" -e "s#/tmp/run/batman#$T/run/batman#g" \
	-e "s#/rom/#$T/rom/#g" "$1"; }
for l in "$LIBDIR"/*.sh; do rw "$l" > "$T/lib/${l##*/}"; done
# #405: the rom files batman-slot reads (the layout, the verified bootloader list)
cp "$REPO/feed/batman-provision/files/usr/share/batman/ab-layout" "$REPO/feed/batman-provision/files/usr/share/batman/eeprom-verified" "$T/rom/usr/share/batman/"
rw "$BS" > "$T/batman-slot"; chmod 755 "$T/batman-slot"
grep -q "^DISK=$LOOP\$" "$T/batman-slot" && grep -q "^BOOTMNT=$T/boot " "$T/batman-slot" || { echo "FAIL path rewrite did not apply (batman-slot layout changed?)"; exit 1; }
cp "$HB" "$T/bin/batman-provhelper"
cat > "$T/bin/vcmailbox" <<EOF
#!/bin/sh
# the firmware's answer words: size code tag len reqresp value end (bootfacts.sh bf_vc_ack)
case "\$1" in
0x00038064) echo "SET \$4" >> "$T/vc.log"; [ -f "$T/vc.ignore" ] || echo "\$4" > "$T/vc.flag"
	echo "0x0000001c 0x80000000 0x00038064 0x00000004 0x80000004 0x0000000\$4 0x00000000" ;;
0x00030064) v=\$(cat "$T/vc.flag" 2>/dev/null || echo 0)
	echo "0x0000001c 0x80000000 0x00030064 0x00000004 0x80000004 0x0000000\$v 0x00000000" ;;
*) exit 1 ;;
esac
EOF
cat > "$T/bin/vcgencmd" <<EOF
#!/bin/sh
# #405 §2.6: the bootloader version and settings of the third bench Pi 4 (2026-12-12), on eeprom-verified
case "\$1" in get_throttled) echo "throttled=0x\$(cat "$T/throttled" 2>/dev/null || echo 0)" ;;
bootloader_version) printf '2026/09/23 12:02:14\nversion 456428dcbedc313131e5dc8be59a80f1f55cd9ba (release)\ntimestamp 1790164934\n' ;;
bootloader_config) printf '[all]\nBOOT_UART=0\nWAKE_ON_GPIO=1\nPOWER_OFF_ON_HALT=0\n' ;;
*) exit 1 ;; esac
EOF
printf '#!/bin/sh\necho "REBOOT $*" >> "%s/reboot.log"\nexit 0\n' "$T" > "$T/bin/reboot"
chmod 755 "$T/bin/vcmailbox" "$T/bin/vcgencmd" "$T/bin/reboot"

# img <out> <version|-none-> <floor|-> [wbox]: a slot rootfs with its build stamp and floor
img(){ local d=$T/img.$$; rm -rf "$d"; mkdir -p "$d/etc" "$d/usr/share/batman"
	[ "$2" = -none- ] || { printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$2"; [ "${4:-}" = wbox ] && echo "BATMAN_WBOX=helper"; } > "$d/etc/batman-build"
	[ "$2" = -none- ] && rm -f "$d/etc/batman-build"
	[ "$3" = - ] || echo "$3" > "$d/usr/share/batman/release-min-version"
	mksquashfs "$d" "$1" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1; rm -rf "$d"; }
# slots <A version> <A floor> <B version|-none-|zeros> <B floor> [Bwbox]: A = the running image (also the sandbox /rom)
slots(){
	img "$T/a.sq" "$1" "$2"; dd if="$T/a.sq" of="${LOOP}p2" bs=1M conv=fsync status=none
	printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$1" > "$T/rom/etc/batman-build"
	if [ "$2" = - ]; then rm -f "$T/rom/usr/share/batman/release-min-version"; else echo "$2" > "$T/rom/usr/share/batman/release-min-version"; fi
	if [ "$3" = zeros ]; then dd if=/dev/zero of="${LOOP}p4" bs=1M count=8 conv=fsync status=none
	else img "$T/b.sq" "$3" "$4" "${5:-}"; dd if="$T/b.sq" of="${LOOP}p4" bs=1M conv=fsync status=none; fi
	blockdev --flushbufs "${LOOP}p2" "${LOOP}p4" 2>/dev/null; }
ab(){ printf '[all]\ntryboot_a_b=1\nboot_partition=%s\n\n[tryboot]\nboot_partition=%s\n' "$1" "$2" > "$T/boot/autoboot.txt"; sync; }
all_is(){ sed -n '/^\[all\]/,/^\[/s/^boot_partition=//p' "$T/boot/autoboot.txt" | head -1; }
verdict(){ printf 'v1 %s %s\n' "$BID" "$*" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"; }
# reset <active A|B> <dt tryboot 0|1>: a clean committed (or trial) boot of slot A, nothing armed, p6 mounted rw
reset(){
	umount "$T/opt" 2>/dev/null; mount -t tmpfs -o size=8m,mode=755 tmpfs "$T/opt" && mkdir -p -m 700 "$T/opt/state" && mkdir -p "$T/opt/log"
	mount -o remount,rw "$T/boot"; rm -f "$T/boot/BATMAN-TRYOTHER" "$T/boot/BATMAN-BAD"
	# #405: slot B switched back on (a disable renamed its image); the root is rewritten by slots()
	mount "${LOOP}p3" "$T/p3m" && { rm -f "$T/p3m/BATMAN-BAD"; [ -f "$T/p3m/BOOTOFF.IMG" ] && mv "$T/p3m/BOOTOFF.IMG" "$T/p3m/BOOT.IMG"; umount "$T/p3m"; }
	ab "$FW_A" "$FW_B"
	echo "console=serial0 root=PARTUUID=3276af79-0000-4000-8000-000000000002 batman_slot=${1:-A}" > "$T/cmdline"
	printf "\\000\\000\\000\\00${2:-0}" > "$T/dt/chosen/bootloader/tryboot"
	rm -rf "$T/run/batman"; mkdir -m 700 "$T/run/batman"
	echo 0 > "$T/vc.flag"; : > "$T/vc.log"; : > "$T/reboot.log"; rm -f "$T/vc.ignore" "$T/throttled"
	touch "$T/rom/etc/init.d/batconverge"; }
run(){ env -i PATH="$T/bin:/usr/sbin:/usr/bin:/sbin:/bin" sh "$T/batman-slot" "$@" > "$T/out" 2> "$T/err"; RC=$?; }
p3(){ mount -o ro "${LOOP}p3" "$T/p3m" || return 1; "$@"; r=$?; umount "$T/p3m"; return $r; }
# #405 §2.2: disabled = the image renamed off (BOOTOFF.IMG, no BOOT.IMG) and BATMAN-BAD; clean = BOOT.IMG, no BATMAN-BAD
b_bad(){ p3 sh -c "[ -f '$T/p3m/BATMAN-BAD' ] && [ ! -e '$T/p3m/BOOT.IMG' ] && [ -f '$T/p3m/BOOTOFF.IMG' ]"; }
b_reason(){ p3 cat "$T/p3m/BATMAN-BAD" 2>/dev/null; }
b_clean(){ p3 sh -c "[ ! -f '$T/p3m/BATMAN-BAD' ] && [ -f '$T/p3m/BOOT.IMG' ] && [ ! -e '$T/p3m/BOOTOFF.IMG' ]"; }
expect(){ cases=$((cases + 1)); if eval "$2"; then ok "$1"; else no "$1 — rc=$RC out=[$(tail -2 "$T/out" | tr '\n' '|')] err=[$(tail -3 "$T/err" | tr '\n' '|')]"; fi; }
# a refusal counts only when the subcommand exists and refused on purpose (not "usage" / unknown command): otherwise
# every "nothing happened" case would pass on a batman-slot without the subcommand
known(){ ! grep -qi "usage" "$T/err" "$T/out"; }
nothing='known && [ "$RC" != 0 ] && [ "$(cat "$T/vc.flag")" = 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ] && [ ! -e "$T/opt/state/ota-armed.mesh" ] && [ "$(all_is)" = "$FW_A" ]'
tried='[ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 1 ] && grep -q "^A $WHY " "$T/boot/BATMAN-TRYOTHER" && [ "$(cat "$T/opt/state/ota-armed.mesh")" = "$BID8 B radio" ] && grep -q REBOOT "$T/reboot.log" && [ "$(all_is)" = "$FW_A" ]'

A=1.5.20-wsl.1+a; FA=1.5.20
# ================= tryboot-other (§4.1) =================
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20
for why in too-new broken; do
	reset A 0; verdict f5 "$why"; run tryboot-other
	WHY=$why; expect "T1 f5 $why: flag set and read back, marker on p1, ota-armed.mesh radio, reboot; [all] untouched" "$tried"
done
for v in "f5 unreadable" "f5 missing" "f5 identity-lost" "f5 identity" "f5 p6-broken" "f5 internal" "f5 not-converged" "f5 untrusted" valid f1 factory-pending; do
	reset A 0; verdict $v; run tryboot-other
	expect "T1 verdict [$v]: not tried (only too-new / broken)" "$nothing"
done
reset A 0; printf 'v1 %s f5 too-new\n' 00000000-dead-beef-0000-000000000000 > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"; run tryboot-other
expect "T1 another boot's verdict: not tried" "$nothing"
reset A 0; printf 'v1 %s f5 too-new\n' "$BID" > "$T/run/batman/verdict"; run tryboot-other
expect "T1 verdict without converged (not settled): not tried" "$nothing"
reset A 0; run tryboot-other
expect "T1 no verdict at all: not tried" "$nothing"
reset A 1; verdict f5 too-new; run tryboot-other
expect "T2 this boot is a tryboot (DT tryboot=1): not tried" "$nothing"
reset A 0; verdict f5 too-new; echo "booted p3, [all]=1" > "$T/run/batman/batman-fw-override"; run tryboot-other
expect "T2 the firmware booted the wrong slot: not tried" "$nothing"
reset B 0; verdict f5 too-new; run tryboot-other
expect "T2 running slot is not [all] (a #133 fallback): not tried" 'known && [ "$RC" != 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; ab "$FW_A" "$FW_A"; run tryboot-other
expect "T2 [tryboot] does not aim at the other slot: not tried" 'known && [ "$RC" != 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; mount "${LOOP}p3" "$T/p3m" && echo "test" > "$T/p3m/BATMAN-BAD" && umount "$T/p3m"; run tryboot-other
expect "T3 the other slot carries BATMAN-BAD: not tried" "$nothing"
for b in "1.5.19-wsl.9+b 1.5.19 below the running floor" "1.5.20-wsl.0+b 1.5.20 lower than the running version" "1.5.20-rel.1 1.5.20 not ordered with the running version (another channel)" "garbage 1.5.20 unparsable" "-none- - no build stamp" "zeros - not a squashfs"; do
	set -- $b; v=$1; f=$2; shift 2
	slots "$A" "$FA" "$v" "$f"; reset A 0; verdict f5 too-new; run tryboot-other
	expect "T3 other slot $v ($*): not tried" "$nothing"
done
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20 wbox; reset A 0; verdict f5 too-new; run tryboot-other
expect "T3 other slot is a -wbox test image: not tried" "$nothing"
slots "$A" - 1.5.21-wsl.1+b 1.5.20; reset A 0; verdict f5 too-new; run tryboot-other
expect "T3 the running image has no floor file: not tried (fail-closed)" "$nothing"
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20
reset A 0; verdict f5 too-new; echo "A too-new $BID" > "$T/boot/BATMAN-TRYOTHER"; run tryboot-other
expect "T4 marker already present: not tried again" 'known && [ "$RC" != 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; echo 50001 > "$T/throttled"; run tryboot-other
expect "T3 under-voltage now: not tried" "$nothing"
reset A 0; verdict f5 too-new; umount "$T/opt"; run tryboot-other
expect "T3 p6 not mounted: not tried" 'known && [ "$RC" != 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; mount -o remount,ro "$T/opt"; run tryboot-other
expect "T6 p6 read-only (ota-armed.mesh cannot be written): not tried, flag never set" 'known && [ "$RC" != 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; touch "$T/vc.ignore"; run tryboot-other
expect "T6 the firmware ignores the SET (GET reads 0): no marker, no reboot" 'known && [ "$RC" != 0 ] && grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; mount -o remount,ro "$T/boot"; run tryboot-other; mount -o remount,rw "$T/boot"
expect "T6 marker cannot be written after the flag was set: flag disarmed (SET 1 then SET 0, reads 0), no marker, no reboot" \
	'[ "$RC" != 0 ] && [ "$(grep SET "$T/vc.log" | tr "\n" " ")" = "SET 1 SET 0 " ] && [ "$(cat "$T/vc.flag")" = 0 ] && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'

# ================= boot-tidy (§4.2 rule 3) =================
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19
reset A 0; verdict valid; run boot-tidy
expect "F3 committed slot, other release below the floor: other slot disabled (BOOTOFF.IMG + BATMAN-BAD below-floor); [all] and p1 untouched" \
	'[ "$RC" = 0 ] && b_bad && b_reason | grep -q below-floor && [ "$(all_is)" = "$FW_A" ] && [ -f "$T/boot/BOOT.IMG" ] && [ ! -e "$T/boot/BATMAN-BAD" ]'
run boot-tidy
expect "F3 again: idempotent (rc 0, still disabled)" '[ "$RC" = 0 ] && b_bad'
for b in "1.5.20-wsl.0+b 1.5.20 same release as the floor" "1.5.21-wsl.1+b 1.5.20 above" "garbage 1.5.20 unparsable (cannot tell)" "-none- - no stamp"; do
	set -- $b; v=$1; f=$2; shift 2
	slots "$A" "$FA" "$v" "$f"; reset A 0; verdict valid; run boot-tidy
	expect "F3 other slot $v ($*): left alone (rc 0)" '[ "$RC" = 0 ] && b_clean && [ "$(all_is)" = "$FW_A" ]'
done
# #405 §3.2 rule 4 (a stated exception to SL-7's "cannot read -> do not mark", design v3 §12): a root head READ and not a
# squashfs, with BOOT.IMG and no BATMAN-BAD, is marked root-unusable; the image name stays (changed 2026-12-13)
slots "$A" "$FA" zeros -; reset A 0; verdict valid; run boot-tidy
expect "F3 other slot zeros (root head read, not a squashfs): marked BATMAN-BAD root-unusable, BOOT.IMG kept (#405 rule 4)" \
	'[ "$RC" = 0 ] && b_reason | grep -q "^root-unusable" && p3 test -f "$T/p3m/BOOT.IMG" && [ "$(all_is)" = "$FW_A" ]'
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19
reset A 1; ab "$FW_B" "$FW_A"; verdict valid; run boot-tidy
expect "F3 a trial boot (DT tryboot=1, running is not [all]): nothing (rc 0)" '[ "$RC" = 0 ] && b_clean'
reset A 0; verdict valid; echo "booted p3" > "$T/run/batman/batman-fw-override"; run boot-tidy
expect "F3 the firmware booted the wrong slot: nothing (rc 0)" '[ "$RC" = 0 ] && b_clean'
reset A 0; verdict valid; ab "$FW_B" "$FW_A"; run boot-tidy
expect "F3 running slot A is not [all] (never disables the slot [all] aims at; rc 0)" '[ "$RC" = 0 ] && b_clean && [ "$(all_is)" = "$FW_B" ]'
reset A 0; verdict valid; echo 50001 > "$T/throttled"; run boot-tidy
expect "F3 under-voltage now: nothing this boot (rc 0)" '[ "$RC" = 0 ] && b_clean'
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20
for v in valid f1; do
	reset A 0; verdict $v; echo "A too-new x" > "$T/boot/BATMAN-TRYOTHER"; run boot-tidy
	expect "F3 verdict $v: the try-other marker is cleared" '[ "$RC" = 0 ] && [ ! -e "$T/boot/BATMAN-TRYOTHER" ]'
done
for v in "f5 too-new" factory-pending; do
	reset A 0; verdict $v; echo "A too-new x" > "$T/boot/BATMAN-TRYOTHER"; run boot-tidy
	expect "F3 verdict [$v]: the try-other marker is kept (rc 0)" '[ "$RC" = 0 ] && [ -e "$T/boot/BATMAN-TRYOTHER" ]'
done

# ================= rollback (§4.2 rule 1) =================
for b in "1.5.19-wsl.9+b 1.5.19 below the floor" "garbage 1.5.20 unparsable" "-none- - no stamp"; do
	set -- $b; v=$1; f=$2; shift 2
	slots "$A" "$FA" "$v" "$f"; reset A 0; verdict valid; run rollback
	expect "F1 rollback to a slot $v ($*): refused, [all] unchanged" '[ "$RC" != 0 ] && [ "$(all_is)" = "$FW_A" ]'
done
slots "$A" "$FA" 1.5.20-wsl.0+b 1.5.20; reset A 0; verdict valid; run rollback
expect "F1 rollback to a slot at the floor (same release, older build): allowed, [all] = B" '[ "$RC" = 0 ] && [ "$(all_is)" = "$FW_B" ]'

# ================= commit (§4.2 rule 2, §1 item 3) =================
# a trial of A: running A, [all] = B, DT tryboot = 1
trialA(){ reset A 1; ab "$FW_B" "$FW_A"; }
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19
trialA; verdict f5 too-new; run commit
expect "C1 commit of a slot whose verdict is f5: refused, [all] unchanged" '[ "$RC" != 0 ] && [ "$(all_is)" = "$FW_B" ]'
trialA; run commit
expect "C1 commit on a #255 image without a settled verdict: refused" '[ "$RC" != 0 ] && [ "$(all_is)" = "$FW_B" ]'
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.21
trialA; verdict valid; run commit
expect "F2 commit while the other slot's floor (1.5.21) is above this release (1.5.20): refused" '[ "$RC" != 0 ] && [ "$(all_is)" = "$FW_B" ]'
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19
trialA; verdict valid; echo "A too-new x" > "$T/boot/BATMAN-TRYOTHER"; run commit
expect "F2 commit, other slot's floor at or below this release: committed ([all] = A), try-other marker cleared" '[ "$RC" = 0 ] && [ "$(all_is)" = "$FW_A" ] && [ ! -e "$T/boot/BATMAN-TRYOTHER" ]'
slots "$A" "$FA" zeros -
trialA; verdict valid; run commit
expect "F2 commit, other slot unreadable (no floor to honour): committed" '[ "$RC" = 0 ] && [ "$(all_is)" = "$FW_A" ]'
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19
trialA; rm -f "$T/rom/etc/init.d/batconverge"; run commit
expect "C1 commit on a pre-#255 image (no batconverge) without a verdict: committed as before" '[ "$RC" = 0 ] && [ "$(all_is)" = "$FW_A" ]'

# ================= #405 tidy-lock (405-tidy-lock-design-v5.md §4.1, trace row T-L8): the same try-other cases via boot-tidy =====
# boot-tidy is now the one call autocommit makes: on f5 too-new / broken it runs the same checks in the same lock hold.
# A refusal is not a failure of boot-tidy (rc 0, SLOT TRYOTHER-REFUSED); the failures after the arm keep their rc (1).
# On main a3956c42 boot-tidy never tries: the "tried" rows FAIL (negative control); the "not tried" rows pass there too.
TRL=$T/opt/log/ota-trace.log
bnothing='[ "$RC" = 0 ] && [ "$(cat "$T/vc.flag")" = 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -s "$T/reboot.log" ] && [ "$(all_is)" = "$FW_A" ]'
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20
for why in too-new broken; do
	reset A 0; verdict f5 "$why"; run boot-tidy
	WHY=$why; expect "T-L8 via boot-tidy, f5 $why: tried (flag, marker, ota-armed.mesh radio, reboot); [all] untouched" "$tried"
done
for v in "f5 unreadable" "f5 missing" "f5 identity-lost" "f5 identity" "f5 p6-broken" "f5 internal" "f5 not-converged" "f5 untrusted" valid f1 factory-pending; do
	reset A 0; verdict $v; run boot-tidy
	expect "T-L8 via boot-tidy, verdict [$v]: rc 0, not tried, no SLOT TRYOTHER-REFUSED (never asked)" "$bnothing"' && ! grep -q "TRYOTHER-REFUSED" "$TRL" 2>/dev/null'
done
reset A 0; run boot-tidy
expect "T-L8 via boot-tidy, no verdict: rc 0, not tried" "$bnothing"
reset A 1; verdict f5 too-new; run boot-tidy
expect "T-L8 via boot-tidy, a tryboot boot: rc 0, not tried" "$bnothing"
reset A 0; verdict f5 too-new; echo "booted p3, [all]=1" > "$T/run/batman/batman-fw-override"; run boot-tidy
expect "T-L8 via boot-tidy, the firmware booted the wrong slot: rc 0, not tried" "$bnothing"
reset A 0; verdict f5 too-new; ab "$FW_A" "$FW_A"; run boot-tidy
expect "T-L8 via boot-tidy, [tryboot] not aimed at the other slot: rc 0, refused (SLOT TRYOTHER-REFUSED)" \
	'[ "$RC" = 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -s "$T/reboot.log" ] && grep -q "SLOT TRYOTHER-REFUSED" "$TRL"'
reset A 0; verdict f5 too-new; mount "${LOOP}p3" "$T/p3m" && echo "test" > "$T/p3m/BATMAN-BAD" && umount "$T/p3m"; run boot-tidy
expect "T-L8 via boot-tidy, the other slot carries BATMAN-BAD: rc 0, refused" "$bnothing"' && grep -q "SLOT TRYOTHER-REFUSED" "$TRL"'
for b in "1.5.20-wsl.0+b 1.5.20 lower than the running version" "1.5.20-rel.1 1.5.20 not ordered with the running version" "garbage 1.5.20 unparsable" "-none- - no build stamp"; do
	set -- $b; v=$1; f=$2; shift 2
	slots "$A" "$FA" "$v" "$f"; reset A 0; verdict f5 too-new; run boot-tidy
	expect "T-L8 via boot-tidy, other slot $v ($*): rc 0, refused" "$bnothing"' && grep -q "SLOT TRYOTHER-REFUSED" "$TRL"'
done
# below the floor: the tidy disables it first, then the try is refused (tidy before try, §4.1)
slots "$A" "$FA" 1.5.19-wsl.9+b 1.5.19; reset A 0; verdict f5 too-new; run boot-tidy
expect "T-L8 via boot-tidy, other slot below the floor: disabled by the tidy, then the try refused (rc 0)" "$bnothing"' && b_bad && grep -q "SLOT TRYOTHER-REFUSED" "$TRL"'
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20 wbox; reset A 0; verdict f5 too-new; run boot-tidy
expect "T-L8 via boot-tidy, other slot is a -wbox test image: rc 0, refused" "$bnothing"
slots "$A" "$FA" 1.5.21-wsl.1+b 1.5.20
reset A 0; verdict f5 too-new; echo "A too-new 00000000-0000-0000-0000-000000000000" > "$T/boot/BATMAN-TRYOTHER"; run boot-tidy
expect "T-L8 via boot-tidy, marker from an earlier boot present: rc 0, refused, marker kept" "$bnothing"' && [ -e "$T/boot/BATMAN-TRYOTHER" ]'
reset A 0; verdict f5 too-new; echo 50001 > "$T/throttled"; run boot-tidy
expect "T-L8 via boot-tidy, under-voltage now: rc 0, refused" "$bnothing"
reset A 0; verdict f5 too-new; umount "$T/opt"; run boot-tidy
expect "T-L8 via boot-tidy, p6 not mounted: rc 0, not tried" '[ "$RC" = 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; mount -o remount,ro "$T/opt"; run boot-tidy
expect "T-L8 via boot-tidy, p6 read-only (ota-armed.mesh cannot be written): rc 0, flag never set" '[ "$RC" = 0 ] && ! grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; touch "$T/vc.ignore"; run boot-tidy
expect "T-L8 via boot-tidy, the firmware ignores the SET: rc 1 (die kept), no marker, no reboot" '[ "$RC" = 1 ] && grep -q "SET 1" "$T/vc.log" && [ ! -e "$T/boot/BATMAN-TRYOTHER" ] && [ ! -s "$T/reboot.log" ]'
reset A 0; verdict f5 too-new; mount -o remount,ro "$T/boot"; run boot-tidy; mount -o remount,rw "$T/boot"
expect "T-L8 via boot-tidy, marker cannot be written: rc 1, SET 1 then SET 0, no reboot" \
	'[ "$RC" = 1 ] && [ "$(grep SET "$T/vc.log" | tr "\n" " ")" = "SET 1 SET 0 " ] && [ "$(cat "$T/vc.flag")" = 0 ] && [ ! -s "$T/reboot.log" ]'
# tryboot-other (the operator / DV verb) keeps dying on a refusal (§4.1): checked by the T1-T6 rows above, unchanged

echo "SL7-SLOT-FLOOR cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]
