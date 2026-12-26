#!/bin/bash
# tests/405/loop-parts-405.sh — #405 scripts/lib/loop-parts.sh: attaching a partitioned image must give partition
# nodes that stay usable (trace 405-trace.md row LP1). Root, with systemd-udevd running (the race needs it).
#
#   bash tests/405/loop-parts-405.sh [path/to/loop-parts.sh]      default: this checkout's scripts/lib/loop-parts.sh
#
# LP1  N attach + mkfs.fat p1 + detach cycles through loop_parts_attach. A cycle fails when udev still has events
#      queued the moment the attach returns (`udevadm settle --timeout=0` refuses: the re-read that removes p1..pN
#      may not have happened yet) or when mkfs.fat then fails ("unable to open /dev/loopXp1": it did, mid-use).
#      Both depend on timing, and which one shows depends on the host (WSL: mkfs.fat in 5-17 % of cycles, a busy udev
#      in ~10 %; the #50 NUC VM: card405's own flow failed in 5 of 9 runs but 450 bare mkfs cycles never did), so
#      the case counts either. Negative control (the helper without the settle): tests/405/loop-parts-405.pre-settle.txt.
# LP2  an image with fewer partitions than asked: rc 1 and no loop device left attached to it.
# LP3  the helper keeps its contract: prints exactly one /dev/loopN and p1..p6 are block devices.
# Prints "LOOP-PARTS-405 <n> passed, <m> failed"; rc 0 only when m = 0 and every case ran.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd)
LIB=${1:-$REPO/scripts/lib/loop-parts.sh}
N=${LOOP_PARTS_N:-150}
pass=0; failn=0
ok(){ pass=$((pass + 1)); echo "ok   $1"; }
bad(){ failn=$((failn + 1)); echo "FAIL $1"; }
end(){ echo "LOOP-PARTS-405 $pass passed, $failn failed"; [ "$failn" = 0 ] && [ "$pass" = 3 ]; exit $?; }
[ "$(id -u)" = 0 ] || { bad "needs root"; end; }
for t in losetup sgdisk mkfs.fat udevadm; do command -v $t >/dev/null || { bad "no $t"; end; }; done
# the race exists only with udevd: a host without it has nothing to check, and that must not pass
udevadm control --ping >/dev/null 2>&1 || { bad "systemd-udevd is not running: nothing to check here"; end; }
[ -f "$LIB" ] || { bad "no $LIB"; end; }
# shellcheck source=../../scripts/lib/loop-parts.sh
. "$LIB"
W=$(mktemp -d)
cleanup(){ for l in $(losetup -j "$W/c.img" -O NAME -n 2>/dev/null) $(losetup -j "$W/two.img" -O NAME -n 2>/dev/null); do losetup -d "$l" 2>/dev/null; done; rm -rf "$W"; }
trap cleanup EXIT

# the card's layout shape (six partitions, p1 FAT16 like card405.sh outer()), smaller
truncate -s 600M "$W/c.img"
sgdisk -o -n 1:4M:+128M -t 1:0700 -n 2:132M:+128M -t 2:8300 -n 3:260M:+128M -t 3:0700 -n 4:388M:+64M -t 4:8300 \
	-n 5:452M:+64M -t 5:8300 -n 6:516M:+64M -t 6:8300 "$W/c.img" >/dev/null || { bad "sgdisk"; end; }

# LP3 contract
LO=$(loop_parts_attach "$W/c.img" 6); rc=$?
n6=0; for i in 1 2 3 4 5 6; do [ -b "${LO}p$i" ] && n6=$((n6 + 1)); done
if [ $rc = 0 ] && [[ $LO =~ ^/dev/loop[0-9]+$ ]] && [ $n6 = 6 ]; then ok "LP3 prints one /dev/loopN, p1..p6 are block devices"
else bad "LP3 rc=$rc out=[$LO] nodes=$n6"; fi
[ -n "$LO" ] && losetup -d "$LO" 2>/dev/null

# LP1 the race
fails=0; busy=0; first=
for i in $(seq 1 "$N"); do
	LO=$(loop_parts_attach "$W/c.img" 6) || { fails=$((fails + 1)); [ -n "$first" ] || first="attach failed"; continue; }
	udevadm settle --timeout=0 >/dev/null 2>&1 || { busy=$((busy + 1)); [ -n "$first" ] || first="udev still busy when the attach returned"; }
	if ! mkfs.fat -F 16 -S 512 -s 8 -n BOOTA "${LO}p1" >/dev/null 2>"$W/err"; then
		fails=$((fails + 1)); [ -n "$first" ] || first=$(head -1 "$W/err")
	fi
	udevadm settle --timeout=30 >/dev/null 2>&1; losetup -d "$LO"
done
if [ "$fails" = 0 ] && [ "$busy" = 0 ]; then ok "LP1 $N attach + mkfs.fat p1 cycles: udev idle at every return, no mkfs.fat failed"
else bad "LP1 of $N cycles: udev busy at return $busy, mkfs.fat failed $fails (first: $first)"; fi

# LP2 fewer partitions than asked
truncate -s 64M "$W/two.img"; sgdisk -o -n 1:1M:+8M -n 2:9M:+8M "$W/two.img" >/dev/null
before=$(losetup -j "$W/two.img" | wc -l)
out=$(loop_parts_attach "$W/two.img" 6); rc=$?
after=$(losetup -j "$W/two.img" | wc -l)
if [ $rc != 0 ] && [ -z "$out" ] && [ "$before" = 0 ] && [ "$after" = 0 ]; then ok "LP2 two partitions, six asked: rc 1, nothing left attached"
else bad "LP2 rc=$rc out=[$out] attached before=$before after=$after"; fi
end
