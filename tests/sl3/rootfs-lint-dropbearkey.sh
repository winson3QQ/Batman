#!/bin/bash
# tests/sl3/rootfs-lint-dropbearkey.sh — S8 (docs/design/255-s8-carried.md §3, checklist D9): the claim needs the
# image's dropbearkey; an image without it could not be claimed at all, and that would only show in the field. The
# rootfs lint's L5 fails such an image. This is L5's own test, on a copy of the package tree dressed as a rootfs:
#   with usr/bin/dropbearkey -> ../sbin/dropbear (the layout of the real image, node 02 2026-12-02)  -> PASS
#   without it, with a dangling link, with a non-executable target                                   -> FAIL (L5)
# Exit 0 = L5 behaves.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
LINT=$R/tests/sl3/rootfs-lint-255.sh
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT
cp -a "$R/feed/batman-provision/files" "$W/root"
mkdir -p "$W/root/etc" "$W/root/usr/bin" "$W/root/usr/sbin"
echo 'DISTRIB_ID="OpenWrt"' > "$W/root/etc/openwrt_release"
n=0; f=0
run() { # <label> <want: pass|l5>
	n=$((n + 1))
	out=$(GOSRC=/nonexistent bash "$LINT" "$W/root" 2>&1); rc=$?
	case "$2" in
		pass) if [ "$rc" = 0 ] && ! echo "$out" | grep -q 'L5'; then echo "ok   $1"; else f=$((f + 1)); echo "FAIL $1: rc $rc"; echo "$out" | grep -E 'FAIL|L5' | head -3; fi ;;
		l5) if [ "$rc" != 0 ] && echo "$out" | grep -q 'FAIL L5'; then echo "ok   $1"; else f=$((f + 1)); echo "FAIL $1: rc $rc, no L5 failure"; fi ;;
	esac
}
printf '#!/bin/sh\nexit 0\n' > "$W/root/usr/sbin/dropbear"; chmod 755 "$W/root/usr/sbin/dropbear"
ln -s ../sbin/dropbear "$W/root/usr/bin/dropbearkey"
run "the image's layout (a link to ../sbin/dropbear) passes" pass
rm "$W/root/usr/bin/dropbearkey"
run "no usr/bin/dropbearkey fails L5" l5
ln -s ../sbin/gone "$W/root/usr/bin/dropbearkey"
run "a dangling link fails L5" l5
rm "$W/root/usr/bin/dropbearkey"; ln -s ../sbin/dropbear "$W/root/usr/bin/dropbearkey"; chmod 644 "$W/root/usr/sbin/dropbear"
run "a target that is not executable fails L5" l5
rm "$W/root/usr/bin/dropbearkey"; ln -s /usr/sbin/dropbear "$W/root/usr/bin/dropbearkey"
run "an absolute link (leaves /rom on the node) fails L5" l5
# the package tree itself (not a rootfs): L5 does not apply and must not fail it
n=$((n + 1))
if GOSRC=/nonexistent bash "$LINT" 2>&1 | grep -q 'L5'; then f=$((f + 1)); echo "FAIL L5 ran on the package tree"; else echo "ok   L5 is a rootfs check only"; fi
echo "ROOTFS-LINT-DROPBEARKEY cases=$n fails=$f"; [ "$n" -gt 0 ] && [ "$f" = 0 ]
