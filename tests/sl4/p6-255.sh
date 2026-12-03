#!/bin/bash
# tests/sl4/p6-255.sh [repo-root] — #255 SL-4 (docs/design/255-sl4-p6-crit.md §15, T1–T19): the data partition's
# mount, repair, access limits and the "cannot be used" verdict (RUNDIR/batman-storage.crit), on real ext4
# filesystems over loop devices. Needs root (mount, losetup); without it, or with zero cases run, it FAILS.
#
# What runs is the product: the init body 95-batman-storage generates (its boot() up to "mounted", and its stop()),
# 95-batman-storage itself, and /usr/lib/batman/{p6.sh,rundir.sh}. Test-only edits of the copies: the library
# directory, the run dir, the LED node and the init's path point into the test dir.
#
# Negative control: run it on the tree before SL-4 (`bash tests/sl4/p6-255.sh <old tree>`): the init mounts without
# options, never repairs, never writes crit — see the PR for the counts.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
S=$R/feed/batman-provision/files/etc/uci-defaults/95-batman-storage
L=$R/feed/batman-provision/files/usr/lib/batman
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "P6-255 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root (mount, losetup)"; echo "P6-255 cases=0 fails=1"; exit 1; }
for t in losetup mkfs.ext4 e2fsck hexdump sgdisk setpriv; do command -v $t >/dev/null || { echo "FAIL $t missing"; echo "P6-255 cases=0 fails=1"; exit 1; }; done
[ -f "$S" ] || { echo "FAIL $S missing"; echo "P6-255 cases=0 fails=1"; exit 1; }

T=$(mktemp -d /tmp/p6t.XXXXXX); chmod 755 "$T"
LOOPS=""
cleanup(){ for m in "$T"/mnt*; do umount "$m" 2>/dev/null; done; for l in $LOOPS; do losetup -d "$l" 2>/dev/null; done; rm -rf "$T"; }
trap cleanup EXIT
mkdir -p "$T/lib" "$T/run" "$T/led" "$T/initd" "$T/mnt"
RD=$T/run/batman
sed -e "s#^RUNDIR=/tmp/run/batman#RUNDIR=$RD#" "$L/rundir.sh" > "$T/lib/rundir.sh"
HAVE_LIB=0
if [ -f "$L/p6.sh" ]; then HAVE_LIB=1; sed -e "s#/usr/lib/batman/#$T/lib/#g" -e "s#^P6_LED=.*#P6_LED=$T/led#" "$L/p6.sh" > "$T/lib/p6.sh"; fi
: > "$T/led/trigger"; : > "$T/led/delay_on"; : > "$T/led/delay_off"
# the init body, with boot() cut before its crash / log work (which would act on the host's pstore and logs)
awk "/<<'INITBODY'/{b=1;next} /^INITBODY\$/{b=0} b" "$S" | sed -e "s#/usr/lib/batman/#$T/lib/#g" > "$T/body"
awk '/^boot\(\)\{/{b=1} b&&/note "mounted /{print "\treturn 0\n}"; b=0} b' "$T/body" > "$T/boot-seg"
grep -q '^boot(){' "$T/boot-seg" || { echo "FAIL cannot find boot() in the generated init"; echo "P6-255 cases=0 fails=1"; exit 1; }

newimg(){ # <name> [size MiB] -> a fresh ext4 (4k blocks, as the card builders make p6); prints the loop device
	local f=$T/$1.img l; rm -f "$f"; truncate -s "${2:-200}M" "$f"
	mkfs.ext4 -q -F -b 4096 -L batdata -m 0 "$f" >/dev/null 2>&1
	l=$(losetup --show -f "$f"); LOOPS="$LOOPS $l"; echo "$l"; }
seed(){ mount "$1" "$T/mnt"; echo keep-me > "$T/mnt/marker"; mkdir -p "$T/mnt/state"; echo "b helper claimed valid 0 x" > "$T/mnt/state/prov-state"; umount "$T/mnt"; }
newrun(){ rm -rf "$RD"; }                       # a new boot: the run dir is a tmpfs
# run the init's boot() (to "mounted") / stop() / the whole of boot via start, as the init would
initrun(){ # <dev> <fn>
	( cd "$T" && sh -c "PART=$1; DEV=$1; DISKN=${1##*/}; LUKS=0; MAPPER=x; KEYFILE=/nonexistent; MOUNT=$T/mnt
START=11; . $T/body >/dev/null 2>&1; $(cat "$T/boot-seg")
$2" ) > "$T/out.log" 2>&1; }
mounted(){ awk -v m="$T/mnt" '$2==m{f=1} END{exit !f}' /proc/mounts; }
opts(){ awk -v m="$T/mnt" '$2==m{o=$4} END{print o}' /proc/mounts; }
has(){ case ",$(opts)," in *",$1,"*) echo yes ;; *) echo no ;; esac; }
mode(){ stat -c '%a %u' "$1" 2>/dev/null; }
critn(){ [ -e "$RD/batman-storage.crit" ] && wc -l < "$RD/batman-storage.crit" || echo none; }
crit(){ cat "$RD/batman-storage.crit" 2>/dev/null; }
um(){ umount "$T/mnt" 2>/dev/null; true; }
asnobody(){ setpriv --reuid 65534 --regid 65534 --clear-groups "$@"; }

echo "== tree: $R (p6.sh: $([ $HAVE_LIB = 1 ] && echo yes || echo NO — the tree before SL-4))"

# T1 a healthy filesystem
D=$(newimg t1); seed "$D"; newrun; initrun "$D" boot
ck "T1 healthy: mounted" "$(mounted && echo yes || echo no)" yes
ck "T1 healthy: nodev" "$(has nodev)" yes
ck "T1 healthy: nosuid" "$(has nosuid)" yes
for d in state log crash; do ck "T1 healthy: $d is root 0700" "$(mode "$T/mnt/$d")" "700 0"; done
ck "T1 healthy: no crit" "$(critn)" none
ck "T1 healthy: batdata.dev written" "$(cat "$RD/batdata.dev" 2>/dev/null)" "$D"
ck "T1 healthy: no repaired marker" "$([ -e "$RD/batdata-mount.repaired" ] && echo yes || echo no)" no
# T10 (N-a, N-c, N-d, N-f): what a non-root user can do with it
echo secret > "$T/mnt/log/join.log"; chmod 644 "$T/mnt/log/join.log"
ck "T10 N-a: uid 65534 cannot read log/join.log" "$(asnobody cat "$T/mnt/log/join.log" 2>/dev/null || echo denied)" denied
ck "T10 N-a: uid 65534 cannot list state/" "$(asnobody ls "$T/mnt/state" >/dev/null 2>&1 && echo listed || echo denied)" denied
cp "$(command -v id)" "$T/mnt/sid"; chown 0:0 "$T/mnt/sid"; chmod 4755 "$T/mnt/sid"
ck "T10 N-c: a setuid-root file on p6 gives uid 65534 no root" "$(asnobody "$T/mnt/sid" -u 2>/dev/null)" 65534
mknod -m 666 "$T/mnt/devnode" b "$(( $(stat -c '%#Hr' "$D" 2>/dev/null || stat -c '0x%t' "$D") ))" "$(( $(stat -c '%#Lr' "$D" 2>/dev/null || stat -c '0x%T' "$D") ))" 2>/dev/null
ck "T10 N-f: a 0666 block device node on p6 cannot be opened by uid 65534" "$(asnobody head -c 16 "$T/mnt/devnode" >/dev/null 2>&1 && echo opened || echo denied)" denied
ck "T10 N-d: uid 65534 cannot create the crit file" "$(asnobody sh -c ": > $RD/batman-storage.crit" 2>/dev/null && echo created || echo denied)" denied
rm -f "$T/mnt/sid" "$T/mnt/devnode"
# T12 stop, then start
initrun "$D" stop; ck "T12 stop unmounts" "$(mounted && echo yes || echo no)" no
initrun "$D" boot
ck "T12 start again: mounted nodev,nosuid, state 0700, no crit" "$(mounted && echo m) $(has nodev) $(has nosuid) $(mode "$T/mnt/state") $(critn)" "m yes yes 700 0 none"
um
# T13 already mounted without the options (the old put-back after a failed correcting restart)
mount "$D" "$T/mnt"; newrun; initrun "$D" boot
ck "T13 mounted without options: boot adds nodev,nosuid" "$(has nodev) $(has nosuid)" "yes yes"
um
# T9 a crit left earlier in this boot is removed once the partition is usable
newrun; mkdir -p -m 700 "$RD"; echo "left by the first-boot hook" > "$RD/batman-storage.crit"; initrun "$D" boot
ck "T9 stale crit of this boot removed after a good mount" "$(mounted && echo m) $(critn)" "m none"
um

# T2 primary superblock wiped: repaired from a backup, data kept, the repair is recorded
D=$(newimg t2); seed "$D"; dd if=/dev/zero of="$D" bs=1024 seek=1 count=1 conv=notrunc 2>/dev/null; sync
newrun; initrun "$D" boot
ck "T2 superblock wiped: repaired and mounted" "$(mounted && echo yes || echo no)" yes
ck "T2 superblock wiped: data kept" "$(cat "$T/mnt/marker" 2>/dev/null)" keep-me
ck "T2 superblock wiped: no crit" "$(critn)" none
ck "T19 repaired marker: '<seconds> <what>'" "$(grep -cE '^[0-9]+ [^ ]' "$RD/batdata-mount.repaired" 2>/dev/null)" 1
ck "T19 log/storage.log has this boot's line" "$(grep -c ' repaired seconds=[0-9]' "$T/mnt/log/storage.log" 2>/dev/null)" 1
ck "T19 the red LED was set to 1 Hz while repairing" "$(cat "$T/led/trigger" 2>/dev/null) $(cat "$T/led/delay_on" 2>/dev/null)" "timer 500"
um
# T2b the same, with an I/O error of ANOTHER device in the kernel log
D=$(newimg t2b); seed "$D"; dd if=/dev/zero of="$D" bs=1024 seek=1 count=1 conv=notrunc 2>/dev/null; sync
echo "Buffer I/O error on dev zzfake9, logical block 0, async page read" > /dev/kmsg 2>/dev/null
newrun; initrun "$D" boot
ck "T2b another device's I/O error does not stop the repair" "$(mounted && echo m) $(critn)" "m none"
um

# T3 ext4 magic present but it does not mount (group descriptors wiped): one e2fsck -p, then mounted or crit
D=$(newimg t3); seed "$D"; dd if=/dev/zero of="$D" bs=4096 seek=1 count=1 conv=notrunc 2>/dev/null; sync
newrun; initrun "$D" boot
if mounted; then ck "T3 unmountable: repaired by e2fsck -p (mounted, marker, no crit)" "$([ -s "$RD/batdata-mount.repaired" ] && echo r) $(critn)" "r none"
else ck "T3 unmountable: not repairable by e2fsck -p -> crit, one line" "$(critn)" 1; echo "     crit: $(crit)"; fi
ck "T3 never formatted: the label is still batdata or the superblock untouched" "$(hexdump -s 1080 -n 2 -e '2/1 "%02x"' "$D")" 53ef
um

# T3a ext4 magic present, mount refuses (group 0's descriptor checksum is wrong), and e2fsck -p can fix it
D=$(newimg t3a); seed "$D"; debugfs -w -R "set_bg 0 checksum 0x1234" "$D" >/dev/null 2>&1; sync
if mount -t ext4 "$D" "$T/mnt" 2>/dev/null; then umount "$T/mnt"; no "T3a setup: the damaged filesystem still mounts (nothing to test)"
else
	newrun; initrun "$D" boot
	ck "T3a unmountable, fixable: mounted after e2fsck -p, data kept, no crit" "$(mounted && echo m) $(cat "$T/mnt/marker" 2>/dev/null) $(critn)" "m keep-me none"
	ck "T3a the repair is recorded" "$(grep -c 'e2fsck -p' "$RD/batdata-mount.repaired" 2>/dev/null)" 1
	um
fi

# T4 destroyed (primary and every backup superblock): not mounted, crit, nothing written to the device
D=$(newimg t4); dd if=/dev/urandom of="$D" bs=1M count=200 conv=notrunc 2>/dev/null; sync; H=$(sha256sum < "$D")
newrun; initrun "$D" boot
ck "T4 destroyed: not mounted" "$(mounted && echo yes || echo no)" no
ck "T4 destroyed: crit is exactly one line" "$(critn)" 1
ck "T4 destroyed: never formatted (device bytes unchanged)" "$(sha256sum < "$D")" "$H"
ck "T18 no batdata.dev for an unusable partition" "$([ -e "$RD/batdata.dev" ] && echo yes || echo no)" no
# T5 the second boot says so again (N-b)
newrun; initrun "$D" boot
ck "T5 second boot: crit again (N-b)" "$(critn)" 1
ck "T5 second boot: still not formatted" "$(sha256sum < "$D")" "$H"

# T6 no partition device at all
newrun; initrun "$T/no-such-device" boot
ck "T6 no data partition: crit" "$(critn)" 1

# T8 / T16 (N-e): the three directories and the root are not what they must be -> refused, unmounted, nothing changed
D=$(newimg t8); mount "$D" "$T/mnt"; mkdir -p "$T/elsewhere"; chmod 755 "$T/elsewhere"; ln -s "$T/elsewhere" "$T/mnt/state"; umount "$T/mnt"
newrun; initrun "$D" boot
ck "T8 state is a symlink: crit names the layout" "$(crit | grep -c 'p6 layout')" 1
ck "T8 state is a symlink: unmounted" "$(mounted && echo yes || echo no)" no
ck "T8 state is a symlink: the target's mode is untouched" "$(mode "$T/elsewhere")" "755 0"
ck "T8 crit carries the remedy" "$(crit | grep -c 'as root and reboot')" 1
D=$(newimg t8b); mount "$D" "$T/mnt"; mkdir "$T/mnt/log"; chown 65534 "$T/mnt/log"; chmod 755 "$T/mnt/log"; umount "$T/mnt"
newrun; initrun "$D" boot
ck "T8 log owned by uid 65534: crit, unmounted" "$(crit | grep -c 'p6 layout') $(mounted && echo yes || echo no)" "1 no"
mount "$D" "$T/mnt"; ck "T8 log owned by uid 65534: not chmod-ed, not chown-ed" "$(mode "$T/mnt/log")" "755 65534"; umount "$T/mnt"
D=$(newimg t16); mount "$D" "$T/mnt"; chmod 777 "$T/mnt"; umount "$T/mnt"
newrun; initrun "$D" boot
ck "T16 p6 root 0777: crit, unmounted" "$(crit | grep -c 'p6 layout') $(mounted && echo yes || echo no)" "1 no"

# --- 95-batman-storage itself -------------------------------------------------------------------------------
if [ $HAVE_LIB = 1 ]; then SE="-e s#/usr/lib/batman/#$T/lib/#g"; else SE=""; fi
# shellcheck disable=SC2086
sed $SE -e "s#^INIT=/etc/init.d/batdata-mount#INIT=$T/initd/batdata-mount#" -e "s#^MOUNT=/opt/batdata#MOUNT=$T/mnt95#" \
	-e "s#^P3MARK=.*#P3MARK=$T/p3mark#" -e "s#^KEYFILE=.*#KEYFILE=$T/key#" "$S" > "$T/95"
mkdir -p "$T/mnt95"
card(){ # <name> <names...> -> a GPT card with one 8 MiB partition per name (the last one 220 MiB); prints the loop device
	local f=$T/$1.img l i=0 n; shift; rm -f "$f"; truncate -s 300M "$f"
	for n in "$@"; do i=$((i + 1)); if [ $i = $# ]; then sgdisk -n "$i:0:+220M" -c "$i:$n" "$f" >/dev/null; else sgdisk -n "$i:0:+8M" -c "$i:$n" "$f" >/dev/null; fi; done
	l=$(losetup --show -f -P "$f"); LOOPS="$LOOPS $l"; echo "$l"; }
run95(){ ( cd "$T" && DISK=$1 BATMAN_STORAGE_NO_LUKS=1 sh "$T/95" ) > "$T/95.log" 2>&1; echo $?; }

# T6b (N-g): a five-partition card with nothing named "data": refused at every boot, with a verdict, card untouched
C=$(card five a b c d e); H=$(sha256sum < "$C")
newrun; rc1=$(run95 "$C"); c1=$(critn)
newrun; rc2=$(run95 "$C"); c2=$(critn)
ck "T6b unidentifiable data partition: crit at the first boot" "$c1" 1
ck "T6b ... and at the second boot (N-g)" "$c2" 1
ck "T6b the hook is kept (non-zero exit both times)" "$([ "$rc1" != 0 ] && [ "$rc2" != 0 ] && echo kept || echo "rc $rc1 $rc2")" kept
ck "T6b the card is not written (hash unchanged after two runs)" "$(sha256sum < "$C")" "$H"

# T17 (rule R-b): the whole of 95 on a six-partition card whose init cannot run here (no /etc/rc.common on this host):
# p6 ends up not mounted -> a verdict; the init is not enabled -> non-zero exit, the hook stays
C=$(card six bootA rootA bootB rootB config data); mkfs.ext4 -q -F -b 4096 -L batdata -m 0 "${C}p6" >/dev/null 2>&1
newrun; rc=$(run95 "$C")
ck "T17 95 ends with p6 not mounted: there is a verdict" "$(critn)" 1
ck "T17 95 ends without an enabled init: non-zero exit" "$([ "$rc" != 0 ] && echo nonzero || echo zero)" nonzero
if [ -f "$T/initd/batdata-mount" ]; then ck "T17 the generated init carries DISKN and sources p6.sh" "$(grep -c '^DISKN=' "$T/initd/batdata-mount") $(grep -c 'p6.sh' "$T/initd/batdata-mount" | sed 's/[1-9][0-9]*/y/')" "1 y"
else no "T17 95 did not generate the init"; fi
umount "$T/mnt95" 2>/dev/null

# T7 "was this card ever provisioned" is read from R's head too, not from the v1 .seeded alone (the board cases are in
# tests/ab-card-invariants.sh, SOC=bcm2710)
ck "T7 95-batman-storage reads R's head for the Pi 3 grow rule" "$(grep -c 'v2/HEAD' "$S" | sed 's/[1-9][0-9]*/y/')" y
[ $HAVE_LIB = 1 ] && ck "T7 no .seeded and no mkfs in p6.sh (comments aside)" "$(grep -vE '^[[:space:]]*#' "$L/p6.sh" | grep -cE '\.seeded|mkfs')" 0
fin
