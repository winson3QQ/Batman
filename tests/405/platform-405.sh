#!/bin/bash
# tests/405/platform-405.sh — #405 the payload builder and sysupgrade stage 1 (design 405-signed-boot-design-v3.md §2.3,
# §2.5, §6a; trace 405-trace.md rows P1 (platform-ab.sh), C13, C14):
#   Y1 scripts/build-ab-payload.sh with a bcm2711 boot dir of boot.img + boot.sig makes the new format: members
#      SHA256SUMS metadata boot.img boot.sig root.squashfs in that order, SHA256SUMS exactly those three, format=2
#   Y2 platform-ab.sh stage 1 (_ab_check_image, sourced with its fixed paths in a sandbox) on a pi4 node: the new
#      payload passes; an old loose-file payload and a payload with a sixth member are refused here, before the pivot
#   Y3 on a pi3 node the name rule does not apply (the loose-file path stays)
#   Y4 stage 2 gets ab-layout and eeprom-verified at their /rom paths (RAMFS_COPY_DATA lists them) — a lint: stage 2
#      itself runs only on a device (T5)
# Written before the code... (here with it: the negative control is the same test on main, in the PR report).
# Needs mksquashfs / unsquashfs / mkfs.fat. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); PA=$R/feed/batman-provision/files/usr/lib/batman/platform-ab.sh; BP=$R/scripts/build-ab-payload.sh
for t in mksquashfs unsquashfs mkfs.fat; do command -v $t >/dev/null || { echo "FAIL $t missing"; echo "405-PLATFORM cases=0 fails=1"; exit 1; }; done
T=$(mktemp -d); chmod 755 "$T"; trap 'rm -rf "$T"' EXIT
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }

# a stamped bcm2711 rootfs
mkdir -p "$T/root/etc" "$T/root/usr/share/batman"
printf 'BATMAN_VERSION=1.5.22-wsl.1+abcdef1.fw0123456\nBATMAN_BOARD=ekh-bcm2711\n' > "$T/root/etc/batman-build"
echo 1.5.20 > "$T/root/usr/share/batman/release-min-version"
echo "DISTRIB_TARGET='bcm27xx/bcm2711'" > "$T/root/etc/openwrt_release"
mksquashfs "$T/root" "$T/root.squashfs" -quiet -noappend -all-root >/dev/null
# boot dirs: the new one (make-boot-img.sh's two outputs), the old loose files
mkdir -p "$T/bnew" "$T/bold/overlays"
mkfs.fat -C -F 16 -S 512 -s 4 "$T/bnew/boot.img" $((48 * 1024)) >/dev/null 2>&1; echo "placeholder boot.sig" > "$T/bnew/boot.sig"
for f in kernel8.img start4.elf fixup4.dat bcm2711-rpi-4-b.dtb; do echo "$f" > "$T/bold/$f"; done

# ---- Y1
if bash "$BP" "$T/root.squashfs" "$T/bnew" ekh-bcm2711 "$T/new.tar.gz" > "$T/bp.log" 2>&1; then
	l=$(tar -tzf "$T/new.tar.gz" | tr '\n' ' ')
	[ "$l" = "SHA256SUMS metadata boot.img boot.sig root.squashfs " ] && ok "Y1 new payload: members in order" || no "Y1 new payload members: [$l]"
	s=$(tar -xzOf "$T/new.tar.gz" SHA256SUMS | awk '{print $2}' | tr '\n' ' ')
	[ "$s" = "boot.img boot.sig root.squashfs " ] && ok "Y1 SHA256SUMS lists exactly boot.img boot.sig root.squashfs" || no "Y1 SHA256SUMS names: [$s]"
	tar -xzOf "$T/new.tar.gz" metadata | grep -qx format=2 && ok "Y1 metadata format=2" || no "Y1 metadata has no format=2"
	mkdir "$T/x"; tar -xzf "$T/new.tar.gz" -C "$T/x"
	(cd "$T/x" && sha256sum -c --quiet SHA256SUMS) >/dev/null 2>&1 && ok "Y1 every sum matches" || no "Y1 a sum does not match"
else
	for c in members sums format match; do no "Y1 $c: build-ab-payload.sh refused the new boot dir: $(tail -2 "$T/bp.log" | tr '\n' ' ')"; done
fi
bash "$BP" "$T/root.squashfs" "$T/bold" ekh-bcm2711 "$T/old.tar.gz" > /dev/null 2>&1 || { no "setup: old payload"; }
# a new payload with a sixth member
if [ -f "$T/new.tar.gz" ]; then mkdir -p "$T/six"; tar -xzf "$T/new.tar.gz" -C "$T/six"; echo x > "$T/six/extra.txt"
	tar -C "$T/six" -czf "$T/six.tar.gz" SHA256SUMS metadata boot.img boot.sig extra.txt root.squashfs; fi

# ---- the stage-1 sandbox: platform-ab.sh's fixed paths pointed here, batman-slot a stub (layout, precheck-node)
mkdir -p "$T/bin" "$T/opt/state" "$T/lib"; mkdir -m 700 "$T/run"
echo "DISTRIB_TARGET='bcm27xx/bcm2711'" > "$T/osr"
sed -e "s#/usr/lib/batman/#$T/lib/#g" -e "s#/etc/openwrt_release#$T/osr#g" -e "s#/opt/batdata#$T/opt#g" "$PA" > "$T/pa.sh"
stage1(){ # <layout> <image>: rc of _ab_check_image, output in $T/s1.out
	printf '#!/bin/sh\ncase "$1" in layout) echo %s ;; precheck-node) echo "batman-slot: node ready" ;; target) echo B ;; *) exit 0 ;; esac\n' "$1" > "$T/bin/batman-slot"; chmod 755 "$T/bin/batman-slot"
	cp "$2" "$T/img.tar.gz"
	( set +u; PATH="$T/bin:$PATH" RUNDIR="$T/run"; get_image(){ zcat "$1"; }; . "$T/pa.sh" >/dev/null 2>&1; _ab_check_image "$T/img.tar.gz" ) > "$T/s1.out" 2>&1
}
# ---- Y2 / Y3
if [ -f "$T/new.tar.gz" ]; then
	stage1 pi4 "$T/new.tar.gz"; r=$?
	[ $r = 0 ] && ok "Y2 pi4 node, new payload: stage 1 passes" || no "Y2 pi4 node, new payload: rc $r [$(grep . "$T/s1.out" | tail -2 | tr "\n" " ")]"
	NEWOK=$r
else NEWOK=1; no "Y2 pi4 node, new payload: no payload to check"; fi
stage1 pi4 "$T/old.tar.gz"; r=$?
[ "$NEWOK" = 0 ] && [ $r != 0 ] && grep -q '#405 payload' "$T/s1.out" && ok "Y2 pi4 node, old loose-file payload: refused in stage 1" || no "Y2 pi4 node, old payload: rc $r [$(grep . "$T/s1.out" | tail -2 | tr "\n" " ")] (counts only if the new payload passed)"
if [ -f "$T/six.tar.gz" ]; then stage1 pi4 "$T/six.tar.gz"; r=$?
	[ "$NEWOK" = 0 ] && [ $r != 0 ] && grep -q '#405 payload' "$T/s1.out" && ok "Y2 pi4 node, a sixth member: refused in stage 1" || no "Y2 pi4 node, sixth member: rc $r [$(grep . "$T/s1.out" | tail -2 | tr "\n" " ")]"
else no "Y2 sixth member: no payload to check"; fi
stage1 pi3 "$T/old.tar.gz"; r=$?
! grep -q '#405 payload' "$T/s1.out" && [ $r = 0 ] && ok "Y3 pi3 node, old payload: the name rule does not apply (rc 0)" || no "Y3 pi3 node, old payload: rc $r [$(grep . "$T/s1.out" | tail -2 | tr "\n" " ")]"

# ---- Y4 (lint)
cd_=$(sed -n "s/^RAMFS_COPY_DATA='\(.*\)'/\1/p" "$PA")
case " $cd_ " in *" /rom/usr/share/batman/ab-layout "*) y4a=1 ;; *) y4a=0 ;; esac
case " $cd_ " in *" /rom/usr/share/batman/eeprom-verified "*) y4b=1 ;; *) y4b=0 ;; esac
# a presence check is not a test (global rule): info only, not counted; stage 2 itself is checked on a device (T5)
[ "$y4a$y4b" = 11 ] && echo "info Y4 RAMFS_COPY_DATA lists /rom ab-layout and eeprom-verified (lint, not counted; T5 on a device)" \
	|| echo "info Y4 RAMFS_COPY_DATA lacks the /rom files: [$cd_] (lint, not counted)"

echo "405-PLATFORM cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
