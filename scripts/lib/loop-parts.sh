#!/bin/bash
# scripts/lib/loop-parts.sh — attach a partitioned image file as a loop device and wait until its partition nodes
# are there AND stable (Batman #405). Sourced by scripts/lib/card405.sh, scripts/build-ab-image.sh and the card tests.
#
#   loop_parts_attach <image> <n>   prints /dev/loopX once p1..p<n> exist; rc 1 (nothing left attached) otherwise
#   loop_parts_wait <dev> <n>       the same wait, for a device whose table was just (re)read
#
# Why the udev settle (2026-12-26; found on the #50 NUC runner, reproduced in WSL): `losetup -P` opens the loop
# device for writing. When it closes it, systemd-udevd's "watch" rule (60-block.rules: OPTIONS+="watch") sees the
# close-after-write and re-reads the whole disk's partition table, which removes p1..pN and creates them again.
# The kernel had already made the nodes, so "wait until ${LO}p1 exists" passed, and a mkfs.fat a moment later
# found /dev/loopXp1 gone ("unable to open /dev/loop0p1"): 34 of 200 attach+mkfs runs in WSL failed that way,
# 0 of 200 with `udevadm settle` after the attach. Settling waits until udev has handled that re-read.
# A host without udevadm or udevd (a container) has nothing that re-reads the table: the wait below is enough,
# so a failed settle is not an error (the wait still refuses a missing node).

loop_parts_wait(){
	local dev=$1 n=$2 i k
	udevadm settle --timeout=30 >/dev/null 2>&1 || true
	for i in $(seq 1 "$n"); do
		k=0
		while [ ! -b "${dev}p$i" ] && [ $k -lt 20 ]; do sleep 0.5; k=$((k + 1)); done
		[ -b "${dev}p$i" ] || return 1
	done
}

loop_parts_attach(){
	local img=$1 n=$2 lo
	lo=$(losetup --show -fP "$img") || return 1
	loop_parts_wait "$lo" "$n" || { losetup -d "$lo" 2>/dev/null; return 1; }
	printf '%s\n' "$lo"
}
