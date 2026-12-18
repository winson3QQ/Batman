#!/bin/bash
# #405 tidy-lock round-4 MAJOR-1 probe: a rw mount kept alive in a private mount namespace -> does a ro mount of the same device fail?
set -u
T=$(mktemp -d); trap 'umount $T/a $T/b 2>/dev/null; [ -n "${L:-}" ] && losetup -d $L; rm -rf $T' EXIT
truncate -s 32M $T/img; mkfs.vfat $T/img >/dev/null; L=$(losetup -f --show $T/img); mkdir $T/a $T/b
uname -r
# 1. control: rw mount, umount, ro mount -> must work
mount -o rw $L $T/a && umount $T/a && mount -o ro $L $T/b && echo "control: ro after rw+umount OK" && umount $T/b
# 2. the case: rw mount in root ns; a private-ns child copies it; root ns unmounts; ro mount while the child lives
mount -o rw $L $T/a
unshare -m --propagation private sleep 6 & C=$!; sleep 1
umount $T/a; echo "root ns: rw unmounted; child $C still has its copy"
mount -o ro $L $T/b; echo "ro mount while child alive: rc=$?"; umount $T/b 2>/dev/null
mount -o rw $L $T/b; echo "rw mount while child alive: rc=$?"; umount $T/b 2>/dev/null
wait $C
mount -o ro $L $T/b; echo "ro mount after child exit: rc=$?"; umount $T/b 2>/dev/null
