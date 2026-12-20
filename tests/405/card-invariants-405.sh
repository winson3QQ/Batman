#!/bin/bash
# card-invariants-405.sh IMAGE BOOT.IMG BOOT.SIG ROOTFS — the #405 new-format card invariants N1-N6 on an IMAGE FILE
# (what firmware build-board.sh --card-only makes with scripts/build-ab-image.sh -> lib/card405.sh; Batman
# 405-card-ots-design-v8.md §4.4, trace T-F2). BOOT.IMG / BOOT.SIG / ROOTFS are the payload's: the outers must hold
# exactly them, both roots that rootfs. Prints "CARD-INVARIANTS-405 <n> passed, <m> failed"; rc 0 only when m = 0.
# Attaches the image read-only (losetup -r -P) and detaches it on every exit. Root. Tested in tests/405/gpt-card-405.sh.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd)
ABL=$REPO/feed/batman-provision/files/usr/share/batman/ab-layout
fail(){ echo "card-invariants-405: $*" >&2; echo "CARD-INVARIANTS-405 0 passed, 1 failed"; exit 1; }
[ $# = 4 ] || fail "usage: card-invariants-405.sh IMAGE BOOT.IMG BOOT.SIG ROOTFS"
[ "$(id -u)" = 0 ] || fail "needs root (losetup)"
for f in "$@"; do [ -f "$f" ] || fail "$f is not a file"; done
[ -f "$ABL" ] || fail "no $ABL"
W=$(mktemp -d); LOOP=""
cleanup(){ for m in "$W"/m*; do mountpoint -q "$m" 2>/dev/null && umount "$m"; done
	[ -n "$LOOP" ] && losetup -d "$LOOP" 2>/dev/null; rm -rf "$W"; }
trap cleanup EXIT; trap 'exit 143' TERM INT HUP
LOOP=$(losetup -r -Pf --show "$1") || fail "losetup $1 failed"
for i in $(seq 50); do [ -e "${LOOP}p6" ] && break; sleep 0.1; done
[ -e "${LOOP}p6" ] || { partprobe "$LOOP" 2>/dev/null; sleep 1; }
# shellcheck source=lib-newcard.sh
. "$REPO/tests/405/lib-newcard.sh"
out=$(newcard_assert "$2" "$3" "$4"); n=$?
[ -n "$out" ] && echo "$out"
if [ $n = 0 ]; then echo "ok   N1-N6 $1"; echo "CARD-INVARIANTS-405 1 passed, 0 failed"; exit 0; fi
echo "CARD-INVARIANTS-405 0 passed, $n failed"; exit 1
