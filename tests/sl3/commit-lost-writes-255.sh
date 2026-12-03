#!/bin/bash
# SL-3 S9 (#255): R's commit on a device that loses every write from one step on (dm-flakey drop_writes on a real
# ext4) — what a power cut does to data that was written but not yet synced. Runs rstore's TestCommitLostWrites.
# Needs root, a loop device and the dm-flakey target; without them this FAILS (a test that cannot run is not a pass).
#   usage: sudo bash tests/sl3/commit-lost-writes-255.sh [<feed/batman-prov/src>]
set -u
SRC=${1:-$(cd "$(dirname "$0")/../../feed/batman-prov/src" && pwd)}
fail(){ echo "FAIL commit-lost-writes-255: $*"; exit 1; }
[ "$(id -u)" = 0 ] || fail "needs root (loop device, device-mapper, mount)"
for t in losetup dmsetup mkfs.ext4 blockdev truncate go; do command -v "$t" >/dev/null || fail "$t not found"; done
modprobe dm-flakey 2>/dev/null
dmsetup targets 2>/dev/null | grep -q '^flakey' || fail "the device-mapper target dm-flakey is not available on this kernel"
cd "$SRC" || fail "no source tree at $SRC"
out=$(RSTORE_LOST_WRITES=1 GOFLAGS=-mod=vendor go test ./rstore/ -run '^TestCommitLostWrites$' -count=1 -v 2>&1); rc=$?
echo "$out" | grep -E '^(--- |    --- |ok|FAIL|PASS)|want generation'
n=$(echo "$out" | grep -c '^    --- PASS: TestCommitLostWrites/')
[ "$rc" = 0 ] || fail "go test rc=$rc"
[ "$n" = 8 ] || fail "expected 8 cut points to pass, saw $n (skipped?)"
echo "ok   commit-lost-writes-255: 8 cut points, R at the old generation before the commit point and the new one after"
