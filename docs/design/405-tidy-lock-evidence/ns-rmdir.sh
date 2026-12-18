#!/bin/bash
# Does rmdir of a mount point in the init namespace detach the copy of that mount in a private namespace?
# (batman-slot tboot_close does umount + rmdir /mnt/slotboot.$$). Run as root in WSL.
set -u
W=$(mktemp -d); trap 'umount "$W/m" 2>/dev/null; [ -n "${L:-}" ] && losetup -d "$L"; rm -rf "$W"' EXIT
truncate -s 64M "$W/f.img"; mkfs.fat -F 16 "$W/f.img" >/dev/null; L=$(losetup -f --show "$W/f.img")
for variant in keepdir rmdir; do
	mkdir -p "$W/m"; mount -t vfat -o rw "$L" "$W/m"
	unshare -m --propagation private sh -c "sleep 1; grep -c ' $W/m ' /proc/self/mountinfo > $W/before.$variant; sleep 3; grep -c ' $W/m ' /proc/self/mountinfo > $W/after.$variant; sleep 3" &
	P=$!; sleep 2; umount "$W/m"
	[ $variant = rmdir ] && rmdir "$W/m"
	sleep 0.5
	mkdir -p "$W/r"; mount -t vfat -o ro "$L" "$W/r" 2>"$W/ro.err"; rr=$?; umount "$W/r" 2>/dev/null
	wait $P
	echo "$variant: copy sees the mount before=$(cat $W/before.$variant) after=$(cat $W/after.$variant); ro mount in init while copy lives: rc $rr $(cat $W/ro.err)"
done
uname -r
