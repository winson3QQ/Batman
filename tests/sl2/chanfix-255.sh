#!/bin/bash
# tests/sl2/chanfix-255.sh — 99-batman-chanfix on a #255 image (SL-2 §6.1, r10 §5; trace §8 N42): the channel is a
# carried key that S11 writes from R before netifd starts, and 99_morse_radio_defaults no longer overwrites it, so
# chanfix must do NOTHING on an image with batconverge (/rom or /etc): no p5 mount, no uci write, no wifi reload, no
# background job. On a v1.6 image (no batconverge) it keeps today's behaviour (it mounts p5 read-only).
# The real script with its fixed paths pointed into a temp tree; mount / uci / wifi stubbed; any block device stands
# in for p5 so that the v1.6 path really reaches the mount (otherwise "touches nothing" would hold either way).
# Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
C=${CHANFIX:-$R/feed/batman-provision/files/etc/uci-defaults/99-batman-chanfix}
[ -f "$C" ] || { echo "FAIL no $C"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/rom/etc/init.d" "$T/etc/init.d" "$T/bin"
for c in mount umount uci wifi iw logger; do printf '#!/bin/sh\necho "%s $*" >> %s/calls\n' "$c" "$T" > "$T/bin/$c"; chmod +x "$T/bin/$c"; done
BLK=$(for d in /dev/loop0 /dev/loop1 /dev/sda /dev/vda /dev/nvme0n1; do [ -b "$d" ] && { echo "$d"; break; }; done)
[ -n "$BLK" ] || { echo "FAIL no block device to stand in for p5"; exit 1; }
sed -e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" \
	-e "s# /etc/init.d/batconverge# $T/etc/init.d/batconverge#g" -e "s#^DEV=/dev/mmcblk0p5#DEV=$BLK#" "$C" > "$T/chanfix"
grep -q "^DEV=$BLK" "$T/chanfix" || { echo "FAIL chanfix's DEV line changed: cannot stand in for p5"; exit 1; }
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
where(){ rm -f "$T/rom/etc/init.d/batconverge" "$T/etc/init.d/batconverge"; case "$1" in rom) : > "$T/rom/etc/init.d/batconverge" ;; etc) : > "$T/etc/init.d/batconverge" ;; esac; }
# run: rc, then whether p5 was mounted (the background job is given a moment)
run(){
	rm -f "$T/calls"
	(cd "$T" && PATH="$T/bin:/usr/bin:/bin" sh "$T/chanfix" >/dev/null 2>&1); r=$?
	sleep 1
	if grep -q "^mount -t ext4 -o ro,noload $BLK " "$T/calls" 2>/dev/null; then m=mounted; else m=untouched; fi
	echo "rc=$r $m"
}
where rom;  ck "batconverge in /rom: exits 0, p5 untouched" "$(run)" "rc=0 untouched"
where etc;  ck "batconverge in /etc: exits 0, p5 untouched" "$(run)" "rc=0 untouched"
where none; ck "v1.6 image: mounts p5 read-only as today"   "$(run)" "rc=0 mounted"
echo "chanfix-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
