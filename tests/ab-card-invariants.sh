#!/bin/bash
# Invariants for the GPT A/B card produced by scripts/build-gpt-ab-card.sh.
#
# Builds a real card on a loop device from a synthetic source tree, then asserts the
# properties that #133 established on hardware. These are the ones that, when broken,
# fail *silently* — the node still boots, so no health check catches it:
#
#   * boot_partition is the firmware's index, not the GPT index (#133)
#   * cmdline uses a BOUNDED rootwait plus panic=, never a bare rootwait (#133)
#   * the data partition is identified POSITIVELY, never guessed — a guess lands on rootfs B
#     on the five-partition Pi 3 profile and mkfs.ext4's over a slot (#209 review)
#
# SOC=bcm2710 runs the same suite against the Pi 3 card (#209 v4.3): firmware partition p7,
# hybrid MBR, firmware numbering by MBR entry order, firmware allow-list. Default: bcm2711.
#
# Runs in CI; needs sudo, losetup, gdisk, dosfstools, squashfs-tools, parted, rsync, hexdump.
set -euo pipefail

SOC=${SOC:-bcm2711}
case "$SOC" in bcm2711|bcm2710) ;; *) echo "SOC must be bcm2711 or bcm2710"; exit 2 ;; esac
echo "##### ab-card invariants: SOC=$SOC #####"
REPO=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
LOOP=""
PASS=0; FAIL=0

cleanup() {
  if [ -n "${LOOP2:-}" ]; then
    sudo losetup -d "$LOOP2" 2>/dev/null || true
  fi
  if [ -n "$LOOP" ]; then
    sudo umount "${LOOP}p"* 2>/dev/null || true
    sudo losetup -d "$LOOP" 2>/dev/null || true
  fi
  sudo rm -rf "$WORK"          # must run even when LOOP is empty, or the 5 GiB image leaks
}
trap cleanup EXIT

ok()   { PASS=$((PASS+1)); echo "  ok   $*"; }
bad()  { FAIL=$((FAIL+1)); echo "  FAIL $*"; }
check(){ if [ "$2" = "$3" ]; then ok "$1 ($2)"; else bad "$1: got '$2', want '$3'"; fi; }

echo "=== build a synthetic source tree ==="
mkdir -p "$WORK/src/p1-bootA" "$WORK/src/p3-batdata" "$WORK/rootfs/etc"
echo "dummy openmanet rootfs" > "$WORK/rootfs/etc/openwrt_release"
mksquashfs "$WORK/rootfs" "$WORK/src/p2-rootfs-squashfs.img" -comp xz -b 262144 -no-xattrs -all-root -noappend -nopad -quiet
mkdir -p "$WORK/boot"
if [ "$SOC" = bcm2710 ]; then
  BOOTSET="bootcode.bin start.elf start_cd.elf fixup.dat fixup_cd.dat kernel8.img config.txt bcm2710-rpi-3-b-plus.dtb"
else
  BOOTSET="start4.elf fixup4.dat kernel8.img config.txt bcm2711-rpi-4-b.dtb"
fi
for f in $BOOTSET; do echo "$f placeholder" > "$WORK/boot/$f"; done
echo "placeholder" > "$WORK/boot/cmdline.txt"
tar -C "$WORK/boot" -cf "$WORK/src/p1-bootA/bootA.tar" .
if [ "$SOC" = bcm2710 ]; then
  # placeholders are not the real blobs: allow-list exactly these, so the gate itself is exercised
  (cd "$WORK/boot" && sha256sum bootcode.bin start*.elf fixup*.dat) > "$WORK/allowlist.sha256"
  export FW_ALLOWLIST="$WORK/allowlist.sha256"
fi
echo "payload" > "$WORK/src/p3-batdata/keepme"

echo "=== attach a 5 GiB loop device ==="
truncate -s 5G "$WORK/card.img"
LOOP=$(sudo losetup -Pf --show "$WORK/card.img")
SECTORS=$(sudo blockdev --getsz "$LOOP")
echo "loop=$LOOP sectors=$SECTORS"

if [ "$SOC" = bcm2710 ]; then
  echo "=== negative: a firmware blob outside the allow-list must be refused BEFORE the card is touched ==="
  sudo sgdisk -o -n 1:2048:+8M -c 1:sentinel "$LOOP" >/dev/null
  cp -r "$WORK/src" "$WORK/srcbad"; mkdir -p "$WORK/bootbad"; tar -C "$WORK/bootbad" -xf "$WORK/src/p1-bootA/bootA.tar"
  echo "tampered" > "$WORK/bootbad/start_cd.elf"; tar -C "$WORK/bootbad" -cf "$WORK/srcbad/p1-bootA/bootA.tar" .
  if DEV="$LOOP" SRC="$WORK/srcbad" EXPECT_SECTORS="$SECTORS" SOC=bcm2710 bash "$REPO/scripts/build-gpt-ab-card.sh" >"$WORK/bad.log" 2>&1; then
    bad "build accepted a start_cd.elf that is not in the allow-list"
  else
    grep -q "not in the bcm2710 allow-list" "$WORK/bad.log" && ok "non-allow-listed start_cd.elf refused" || bad "build failed, but not on the allow-list check: $(tail -1 "$WORK/bad.log")"
  fi
  [ "$(sudo sgdisk -i 1 "$LOOP" | awk -F"'" '/Partition name/{print $2}')" = sentinel ] \
    && ok "card untouched after the refusal (sentinel partition still there)" || bad "the refused build modified the card"
fi

echo "=== run the real build script ==="
DEV="$LOOP" SRC="$WORK/src" EXPECT_SECTORS="$SECTORS" SOC="$SOC" bash "$REPO/scripts/build-gpt-ab-card.sh" >"$WORK/build.log" 2>&1 \
  || { echo "build script FAILED:"; tail -30 "$WORK/build.log"; exit 1; }
grep -q "BUILD DONE" "$WORK/build.log" || { echo "build did not complete"; tail -30 "$WORK/build.log"; exit 1; }
echo "build ok"

sudo mkdir -p "$WORK/a" "$WORK/b"
sudo mount -o ro "${LOOP}p1" "$WORK/a"
sudo mount -o ro "${LOOP}p3" "$WORK/b"

if [ "$SOC" = bcm2710 ]; then
echo
echo "=== A(pi3). firmware partition p7: bootcode.bin + autoboot.txt + EMPTY config.txt; slots carry neither ==="
sudo mkdir -p "$WORK/f"; sudo mount -o ro "${LOOP}p7" "$WORK/f"
[ "$(sudo sgdisk -i 7 "$LOOP" | awk -F"'" '/Partition name/{print $2}')" = batfw ] && ok "GPT p7 is named batfw" || bad "GPT p7 is not named batfw"
for f in bootcode.bin autoboot.txt config.txt; do [ -f "$WORK/f/$f" ] && ok "p7 has $f" || bad "p7 lacks $f"; done
[ -f "$WORK/f/config.txt" ] && [ ! -s "$WORK/f/config.txt" ] && ok "p7 config.txt is empty" || bad "p7 config.txt missing or not empty (#209 E0g: required, empty)"
ls "$WORK/f"/start*.elf >/dev/null 2>&1 && bad "p7 must not carry start*.elf" || ok "p7 carries no start*.elf"
for s in a b; do
  [ -f "$WORK/$s/autoboot.txt" ] && bad "boot slot $s carries autoboot.txt (must be p7 only)" || ok "boot slot $s has no autoboot.txt"
  [ -f "$WORK/$s/bootcode.bin" ] && bad "boot slot $s carries bootcode.bin (must be p7 only)" || ok "boot slot $s has no bootcode.bin"
done
cmp -s "$WORK/f/bootcode.bin" "$WORK/boot/bootcode.bin" && ok "p7 bootcode.bin is the source one" || bad "p7 bootcode.bin differs from the source"
# FAT16 with >= 4085 clusters (a 3 MiB volume would default to FAT12 — never tested on a Pi 3)
FT=$(sudo dd if="${LOOP}p7" bs=1 skip=54 count=8 2>/dev/null)
case "$FT" in FAT16*) ok "p7 is FAT16" ;; *) bad "p7 filesystem type '$FT' is not FAT16" ;; esac

echo
echo "=== B(pi3). hybrid MBR 1=p7 2=bootA 3=bootB 4=ee; boot_partition = MBR entry order ==="
mbr() { local o=$((446 + 16 * ($1 - 1))); echo "$(sudo od -An -tx1 -j $((o+4)) -N1 "$LOOP" | tr -d ' ') $(sudo od -An -tu4 -j $((o+8)) -N4 "$LOOP" | tr -d ' ') $(sudo od -An -tx1 -j $o -N1 "$LOOP" | tr -d ' ')"; }
st() { sudo cat "/sys/class/block/$(basename "${LOOP}p$1")/start"; }
check "MBR[1] = p7, FAT32-LBA type, active" "$(mbr 1)" "0c $(st 7) 80"
check "MBR[2] = bootA, FAT32-LBA type"       "$(mbr 2)" "0c $(st 1) 00"
check "MBR[3] = bootB, FAT32-LBA type"       "$(mbr 3)" "0c $(st 3) 00"
E4=$(mbr 4); [ "${E4%% *}" = ee ] && ok "MBR[4] is the GPT protective entry (ee, last)" || bad "MBR[4] = '$E4', want ee"
# independent derivation: the Pi 3 firmware's number for a partition is its MBR entry index
idx() { local n; for n in 1 2 3 4; do [ "$(mbr $n | cut -d' ' -f2)" = "$(st "$1")" ] && { echo $n; return; }; done; echo NONE; }
GOT_A=$(awk '/^\[all\]/{s=1;next}/^\[/{s=0}s&&/^boot_partition=/{sub(/.*=/,"");print;exit}' "$WORK/f/autoboot.txt")
GOT_B=$(awk '/^\[tryboot\]/{s=1;next}/^\[/{s=0}s&&/^boot_partition=/{sub(/.*=/,"");print;exit}' "$WORK/f/autoboot.txt")
check "[all] boot_partition == MBR index of bootA" "$GOT_A" "$(idx 1)"
check "[tryboot] boot_partition == MBR index of bootB" "$GOT_B" "$(idx 3)"
grep -q '^tryboot_a_b=1' "$WORK/f/autoboot.txt" && ok "tryboot_a_b=1 present" || bad "tryboot_a_b=1 missing"
sudo sgdisk -v "$LOOP" | grep -q "No problems found" && ok "GPT still valid next to the hybrid MBR" || bad "sgdisk -v reports problems"
grep -q 'pi3_fw_index' "$REPO/scripts/build-gpt-ab-card.sh" && ok "build script derives the Pi 3 numbering from the MBR" || bad "build script does not derive the Pi 3 numbering"
sudo umount "$WORK/f"
else
echo
echo "=== A. autoboot.txt lives on bootA only ==="
[ -f "$WORK/a/autoboot.txt" ] && ok "bootA has autoboot.txt" || bad "bootA has no autoboot.txt"
[ -f "$WORK/b/autoboot.txt" ] && bad "bootB must NOT carry autoboot.txt" || ok "bootB has no autoboot.txt"

echo
echo "=== B. boot_partition is the FIRMWARE index, not the GPT index (#133) ==="
# Recompute independently: count FAT partitions in GPT order.
fw_index() {
  local target=$1 n=0 i
  for i in $(sudo sgdisk -p "$LOOP" | awk '/^ *[0-9]+ +[0-9]+/{print $1}' | sort -n); do
    [ "$(sudo blkid -p -s TYPE -o value "${LOOP}p${i}" 2>/dev/null)" = vfat ] || continue
    n=$((n+1)); [ "$i" = "$target" ] && { echo "$n"; return; }
  done
  echo "NONE"
}
WANT_A=$(fw_index 1); WANT_B=$(fw_index 3)
GOT_A=$(awk '/^\[all\]/{s=1;next}/^\[/{s=0}s&&/^boot_partition=/{sub(/.*=/,"");print;exit}' "$WORK/a/autoboot.txt")
GOT_B=$(awk '/^\[tryboot\]/{s=1;next}/^\[/{s=0}s&&/^boot_partition=/{sub(/.*=/,"");print;exit}' "$WORK/a/autoboot.txt")
check "[all] boot_partition == firmware index of bootA" "$GOT_A" "$WANT_A"
check "[tryboot] boot_partition == firmware index of bootB" "$GOT_B" "$WANT_B"
if [ "$GOT_B" = 3 ]; then
  bad "[tryboot] boot_partition=3 is the GPT index — the firmware counts only bootable FAT partitions (#133)"
else
  ok "[tryboot] is not the GPT index"
fi
grep -q '^tryboot_a_b=1' "$WORK/a/autoboot.txt" && ok "tryboot_a_b=1 present" || bad "tryboot_a_b=1 missing — A/B switching is inert"
# The artifact checks above cannot tell a derived number from a hard-coded one that happens
# to be right for today's layout. Guard the source too: a hard-coded value survives a layout
# change silently, and the symptom is a node that boots the OLD slot and looks healthy.
if grep -q 'fw_boot_partition' "$REPO/scripts/build-gpt-ab-card.sh"; then
  ok "build script derives boot_partition from the layout"
else
  bad "build script hard-codes boot_partition — derive it from the FAT partition order (#133)"
fi
fi   # SOC

echo
echo "=== C. cmdline: bounded rootwait + panic (#133) ==="
for slot in a b; do
  S=$([ $slot = a ] && echo A || echo B)
  CL=$(cat "$WORK/$slot/cmdline.txt")
  if grep -Eq '(^| )rootwait=[1-9][0-9]*( |$)' <<<"$CL"; then ok "slot $S has a bounded rootwait=N"
  else bad "slot $S lacks rootwait=N — a bare rootwait waits forever and a bad slot becomes a silent dead node (#133)"; fi
  if grep -Eq '(^| )rootwait( |$)' <<<"$CL"; then bad "slot $S has a BARE rootwait (#133)"; else ok "slot $S has no bare rootwait"; fi
  if grep -Eq '(^| )panic=[1-9][0-9]*( |$)' <<<"$CL"; then ok "slot $S has panic=N"
  else bad "slot $S lacks panic=N — without it a failed slot never reboots itself (#133)"; fi
  if grep -q "batman_slot=$S" <<<"$CL"; then ok "slot $S carries batman_slot=$S"; else bad "slot $S missing its batman_slot marker"; fi
done
A_ROOT=$(grep -o 'root=PARTUUID=[^ ]*' "$WORK/a/cmdline.txt")
B_ROOT=$(grep -o 'root=PARTUUID=[^ ]*' "$WORK/b/cmdline.txt")
[ "$A_ROOT" != "$B_ROOT" ] && ok "slots point at different rootfs ($A_ROOT vs $B_ROOT)" || bad "both slots point at the same rootfs"

echo
echo "=== D. FAT built with mkfs, not dd (#106) ==="
VA=$(sudo blkid -s UUID -o value "${LOOP}p1"); VB=$(sudo blkid -s UUID -o value "${LOOP}p3")
[ "$VA" != "$VB" ] && ok "boot slots have distinct volume ids ($VA / $VB)" || bad "duplicate FAT volume id — boot slots were dd-cloned (#106)"
for p in 1 3; do
  START=$(sudo cat /sys/class/block/$(basename ${LOOP}p$p)/start)
  HID=$(sudo dd if=${LOOP}p$p bs=512 count=1 2>/dev/null | od -A none -t u4 -j 28 -N 4 | tr -d ' ')
  check "p$p hidden_sectors matches its start LBA" "$HID" "$START"
done

echo
echo "=== E. both root slots hold the same image ==="
# bytes_used from the squashfs 4.0 superblock (little-endian u64 at offset 40), with
# `unsquashfs -s` as the fallback. Not `unsquashfs -s | awk '{print $3}'`: only squashfs-tools
# >= 4.6 prints "Filesystem size <N> bytes", 4.5 prints "<N.NN> Kbytes", so column 3 is a
# non-integer on an older host and this suite FAILs for a reason that has nothing to do with
# the card. Same helper as scripts/build-gpt-ab-card.sh, deliberately.
# `|| SB=""` because a bare SB=$(...) assignment under set -e + pipefail aborts the whole
# script when the pipeline fails, so the guard below would never get to run.
squashfs_bytes() {                   # $1 = file with a squashfs at offset 0
  local magic
  magic=$(od -An -tx4 -N4 "$1" 2>/dev/null | tr -d ' \n')
  [ "$magic" = 73717368 ] || return 1
  od -An -tu8 -j40 -N8 "$1" 2>/dev/null | tr -d ' \n'
}
SB=$(squashfs_bytes "$WORK/src/p2-rootfs-squashfs.img" \
     || unsquashfs -s "$WORK/src/p2-rootfs-squashfs.img" 2>/dev/null \
        | awk '/Filesystem size/{for(i=1;i<=NF;i++) if($i=="bytes") print $(i-1)}') || SB=""
if [[ $SB =~ ^[0-9]+$ ]] && [ "$SB" -gt 0 ]; then
  ok "squashfs size parsed ($SB bytes)"
  # count derived from SB, not a fixed 64 MiB: a rootfs past the cap would return short here
  # while SRC_MD5 covers all $SB bytes, so the digests could never match and the failure would
  # point at the card build instead of at this line. Real image is ~53 MB (storage-architecture).
  MB=$(( (SB + 1048575) / 1048576 ))
  # head -c closes the pipe early, so dd takes SIGPIPE; pipefail would abort the script.
  slot_md5() { ( set +o pipefail; sudo dd if="$1" bs=1M count=$MB 2>/dev/null | head -c "$SB" | md5sum | cut -d' ' -f1 ); }
  # Compare each slot against the SOURCE, not against each other: two slots that were both
  # written with dd count=0 are "identical" and would pass a slot-to-slot check.
  SRC_MD5=$( set +o pipefail; head -c "$SB" "$WORK/src/p2-rootfs-squashfs.img" | md5sum | cut -d' ' -f1 )
  check "rootA matches the source squashfs" "$(slot_md5 "${LOOP}p2")" "$SRC_MD5"
  check "rootB matches the source squashfs" "$(slot_md5 "${LOOP}p4")" "$SRC_MD5"
else
  # Skipped, not run with SB=0. With SB=0 both sides are `head -c 0`, both digests are
  # d41d8cd98f00b204e9800998ecf8427e, and the two checks below printed `ok` for a comparison
  # that never happened — in a log that gets committed under docs/data/ as evidence.
  bad "could not read the squashfs size (got '$SB') — skipping the root-slot digests rather than comparing empty input"
  echo "  ---- rootA/rootB digest comparison NOT RUN ----"
fi

# ---------------------------------------------------------------------------------------------
# Data-partition identification (#209 review). 95-batman-storage used to pick the data partition
# with `[ -b p6 ] && 6 || 3`. That is a guess, and on the five-partition Pi 3 A/B profile
# (boot / rootA / rootB / config / data, docs/storage-architecture.md) it lands on p3 = ROOTFS B,
# which step 2/3 then luksFormat / mkfs.ext4 over. has_fs() cannot catch it: it matches only the
# ext4 magic, so a squashfs rootfs reads back as "empty". These assert the identification, using
# the script's BATMAN_STORAGE_PROBE seam so nothing is written and the CI host is not touched.
echo
echo "== data-partition identification =="
STORAGE=$REPO/feed/batman-provision/files/etc/uci-defaults/95-batman-storage
# #255 SL-4: 95 loads /usr/lib/batman/p6.sh (mount / repair / the "cannot be used" verdict) and refuses to run without
# it. The copy under test is pointed at the repo's libraries (test-only edit: the library directory).
SLIB=$WORK/sl4lib; mkdir -p "$SLIB"
cp "$REPO/feed/batman-provision/files/usr/lib/batman/p6.sh" "$REPO/feed/batman-provision/files/usr/lib/batman/rundir.sh" "$SLIB/"
sed -i "s#/usr/lib/batman/#$SLIB/#g" "$SLIB/p6.sh"
# #255 (2026-12-17): p6.sh refuses a repair when the kernel log has an I/O error for the card's disk (`_p6_ioerr`).
# On a node that is the card's own history; on a build host the loop devices are reused, and an old
# "I/O error, dev loop0" from an earlier job made the repair cases FAIL (36/40; clearing dmesg alone gave 40/40).
# The copy under test reads only the kernel log written after this point (test-only edit, like the path above).
# A case may add lines of its own in $SLIB/dmesg-extra (they go through the same filter) instead of writing to the
# host's kernel log, which other suites on the same host (tests/sl4/p6-255.sh) read whole.
# A kernel log without timestamps (none found): no filter, the copy reads the whole log as p6.sh does.
DMESG_T0=$(sudo dmesg 2>/dev/null | sed -n 's/^\[ *\([0-9.]*\)\].*/\1/p' | tail -n 1)
[ -n "$DMESG_T0" ] || { DMESG_T0=-1; echo "note: the host's kernel log has no timestamps — repair cases read it whole"; }
cat > "$SLIB/dmesg-since" <<EOS
#!/bin/sh
{ dmesg "\$@"; cat "$SLIB/dmesg-extra" 2>/dev/null; } | awk -v t0="$DMESG_T0" 't0 < 0 { print; next } { t = \$0; sub(/^\[ */, "", t); sub(/\].*/, "", t); if (t + 0 > t0 + 0) print }'
EOS
chmod +x "$SLIB/dmesg-since"
sed -i "s#dmesg 2>/dev/null | grep -qE \"I/O error#$SLIB/dmesg-since 2>/dev/null | grep -qE \"I/O error#" "$SLIB/p6.sh"
grep -q "$SLIB/dmesg-since" "$SLIB/p6.sh" || { echo "FAIL the p6.sh copy under test still reads the whole kernel log (_p6_ioerr changed?)"; exit 1; }
sed "s#/usr/lib/batman/#$SLIB/#g" "$STORAGE" > "$WORK/95-under-test"; STORAGE=$WORK/95-under-test
# The script logs to stdout as well, so take only a device path: a refusal then yields "".
# `|| true`: a refusal prints no device, so grep exits 1 — under `set -euo pipefail` that would
# abort the whole suite silently at the very case (b) is meant to assert.
probe() { sudo env DISK="$1" BATMAN_STORAGE_PROBE=1 sh "$STORAGE" 2>/dev/null | grep -E '^/dev/' | tail -1 || true; }

# (a) the real six-partition A/B card built above must still resolve to p6 (no regression)
check "six-partition A/B card -> p6" "$(probe "$LOOP")" "${LOOP}p6"

# (b) a five-partition layout with NOTHING named data must be REFUSED, not guessed at p3
IMG2=$WORK/five.img
truncate -s 320M "$IMG2"
sudo sgdisk -a 2048 \
  -n 1:4M:+32M -t 1:0700 -c 1:boot \
  -n 2:36M:+64M -t 2:8300 -c 2:rootA \
  -n 3:100M:+64M -t 3:8300 -c 3:rootB \
  -n 4:164M:+32M -t 4:8300 -c 4:config \
  -n 5:196M:0    -t 5:8300 -c 5:spare \
  "$IMG2" >/dev/null
LOOP2=$(sudo losetup --show -fP "$IMG2")
# squashfs magic 'hsqs' at the head of both rootfs slots, exactly as a real slot carries it
for pn in 2 3; do printf 'hsqs' | sudo dd of="${LOOP2}p$pn" bs=4 count=1 conv=notrunc status=none; done
sudo partprobe "$LOOP2" 2>/dev/null || true
got=$(probe "$LOOP2")
if [ -z "$got" ]; then ok "five-partition, no 'data' name -> refused (did not guess p3 = rootfs B)"
else bad "five-partition: selected '$got' instead of refusing (p3 is rootfs B — this wipes a slot)"; fi

# (c) name p5 'data' and it must resolve to p5, never p3
sudo sgdisk -c 5:data "$LOOP2" >/dev/null
check "five-partition, p5 named data -> p5" "$(probe "$LOOP2")" "${LOOP2}p5"

# (d) rootfs B must still carry its squashfs magic after all of the above
magic=$(sudo od -An -tx1 -N4 "${LOOP2}p3" | tr -d ' \n')
check "rootfs B squashfs magic intact" "$magic" "68737173"

echo
echo "== #201 first-boot grow on the real card (+ Pi 3 MBR guard, #209 v4.3 D2) =="
# Runs the real 95-batman-storage against the card built above, stopping right after step 1b
# (BATMAN_STORAGE_STOP_AFTER_GROW). p6 is first shrunk to 200 MiB, as the distributable .img ships it.
sudo umount "$WORK/a" "$WORK/b" 2>/dev/null || true
psize() { sudo cat "/sys/class/block/$(basename "${LOOP}p6")/size"; }
P6S=$(sudo cat "/sys/class/block/$(basename "${LOOP}p6")/start")
G6=$(sudo sgdisk -i 6 "$LOOP" | sed -n 's/^Partition unique GUID: //p')
shrink_p6() {
  sudo sgdisk -a 1 -d 6 -n "6:${P6S}:+200M" -t 6:8300 -u "6:$G6" -c 6:data "$LOOP" >/dev/null
  sudo partx -u "$LOOP" 2>/dev/null; sudo partprobe "$LOOP" 2>/dev/null; sleep 1
}
seed_p5() {   # $1 = yes|no
  sudo mkdir -p "$WORK/p5"; sudo mount "${LOOP}p5" "$WORK/p5"
  if [ "$1" = yes ]; then sudo touch "$WORK/p5/.seeded"; else sudo rm -f "$WORK/p5/.seeded"; fi
  sudo umount "$WORK/p5"
}
# #255 SL-4: a #255 card says "provisioned" in R's head (line 2 of /v2/HEAD: "factory <n>" before the first claim,
# "gen <N> <sha>" after it), not in the v1 .seeded file. $1 = factory | gen | none | broken
head_p5() {
  sudo mkdir -p "$WORK/p5"; sudo mount "${LOOP}p5" "$WORK/p5"; sudo rm -f "$WORK/p5/.seeded"; sudo mkdir -p "$WORK/p5/v2"
  case "$1" in
    factory) printf 'v2\nfactory 0\n' | sudo tee "$WORK/p5/v2/HEAD" >/dev/null ;;
    gen)     printf 'v2\ngen 3 0123456789abcdef\n' | sudo tee "$WORK/p5/v2/HEAD" >/dev/null ;;
    broken)  printf 'garbage\n' | sudo tee "$WORK/p5/v2/HEAD" >/dev/null ;;
    none)    sudo rm -f "$WORK/p5/v2/HEAD" ;;
  esac
  sudo umount "$WORK/p5"
}
run95() { sudo env DISK="$LOOP" BATMAN_STORAGE_STOP_AFTER_GROW=1 "$@" sh "$STORAGE" 2>&1 | tail -6 > "$WORK/95.log" || true; }
SMALL=$((200 * 2048))

shrink_p6; seed_p5 no; run95
[ "$(psize)" -gt "$SMALL" ] && ok "never-seeded card: p6 grown ($SMALL -> $(psize) sectors)" || { bad "never-seeded card: p6 not grown ($(psize))"; cat "$WORK/95.log"; }
if [ "$SOC" = bcm2710 ]; then
  pi3ok() { [ "$(mbr 1)" = "0c $(st 7) 80" ] && [ "$(mbr 2)" = "0c $(st 1) 00" ] && [ "$(mbr 3)" = "0c $(st 3) 00" ] && [ "$(mbr 4 | cut -d' ' -f1)" = ee ]; }
  pi3ok && ok "hybrid MBR intact after the grow" || bad "hybrid MBR wrong after the grow: 1='$(mbr 1)' 4='$(mbr 4)'"
  grep -q "hybrid MBR intact after the table rewrite" "$WORK/95.log" && ok "95 verified the MBR itself" || bad "95 did not report its MBR check: $(tail -2 "$WORK/95.log")"

  shrink_p6; seed_p5 no; run95 BATMAN_FAULT_INJECT=mbr-after-grow
  grep -q "sector 0 restored and verified" "$WORK/95.log" && ok "torn MBR after the grow -> restored from the backup" || { bad "fault-injected MBR not restored"; cat "$WORK/95.log"; }
  pi3ok && ok "hybrid MBR correct after the restore" || bad "hybrid MBR still wrong after the restore: 1='$(mbr 1)'"

  shrink_p6; seed_p5 yes; before=$(sudo dd if="$LOOP" bs=512 count=1 2>/dev/null | md5sum); run95
  check "SEEDED Pi 3 card: p6 left alone (no MBR rewrite after provisioning)" "$(psize)" "$SMALL"
  [ "$(sudo dd if="$LOOP" bs=512 count=1 2>/dev/null | md5sum)" = "$before" ] && ok "sector 0 untouched on the seeded card" || bad "sector 0 changed on a seeded Pi 3 card"
  grep -q "NOT rewriting the boot-critical MBR" "$WORK/95.log" && ok "95 logged why it skipped the grow" || bad "no skip reason logged: $(tail -1 "$WORK/95.log")"

  # #255 SL-4: the same rule read from R's head
  shrink_p6; head_p5 factory; run95
  [ "$(psize)" -gt "$SMALL" ] && ok "#255 card, factory HEAD (never claimed): p6 grown" || { bad "#255 factory card: p6 not grown ($(psize))"; cat "$WORK/95.log"; }
  for h in gen broken; do
    shrink_p6; head_p5 $h; before=$(sudo dd if="$LOOP" bs=512 count=1 2>/dev/null | md5sum); run95
    check "#255 card, HEAD $h: p6 left alone (no MBR rewrite after provisioning)" "$(psize)" "$SMALL"
    [ "$(sudo dd if="$LOOP" bs=512 count=1 2>/dev/null | md5sum)" = "$before" ] && ok "#255 card, HEAD $h: sector 0 untouched" || bad "#255 card, HEAD $h: sector 0 changed"
  done
  head_p5 none
else
  shrink_p6; seed_p5 yes; run95
  [ "$(psize)" -gt "$SMALL" ] && ok "Pi 4: seeded card still grows (behaviour unchanged)" || bad "Pi 4: seeded card no longer grows ($(psize))"
fi

echo
echo "== data-partition safety (#209 S5 review W1/W4): a pre-made p6 is repaired, never formatted =="
# 95 re-runs on the first boot of every OTA slot with p6 still unmounted. It used to mkfs any p6
# whose ext4 magic it could not read — one torn superblock and the next OTA wiped the data partition.
P6=${LOOP}p6
check "p6 ext4 block size = 4096 (backup superblock at 32768)" "$(sudo hexdump -s 1048 -n 4 -e '1/4 "%u"' "$P6")" "2"
runfs() { sudo env DISK="$LOOP" BATMAN_STORAGE_NO_LUKS=1 BATMAN_STORAGE_STOP_AFTER_FS=1 "$@" sh "$STORAGE" > "$WORK/95fs.log" 2>&1 || true; }
fs_out() { grep -E '^fs=' "$WORK/95fs.log" | tail -1; }
formatted() { grep -q 'mkfs.ext4 .*created by this script' "$WORK/95fs.log"; }
mark_p6() { sudo mkdir -p "$WORK/p6"; sudo mount "$P6" "$WORK/p6"; echo keep-me | sudo tee "$WORK/p6/marker" >/dev/null; sudo umount "$WORK/p6"; }
marker_ok() { sudo mkdir -p "$WORK/p6"; sudo mount -o ro "$P6" "$WORK/p6" 2>/dev/null || return 1
  r=1; [ "$(sudo cat "$WORK/p6/marker" 2>/dev/null)" = keep-me ] && r=0; sudo umount "$WORK/p6"; return $r; }
fresh_p6() { sudo mkfs.ext4 -q -F -b 4096 -L batdata "$P6"; mark_p6; }
zero_primary() { sudo dd if=/dev/zero of="$P6" bs=1024 seek=1 count=1 conv=notrunc,fsync status=none; }

fresh_p6; runfs
check "intact p6 -> kept" "$(fs_out)" "fs=ext4"
marker_ok && ok "intact p6: data preserved" || bad "intact p6: data lost"

fresh_p6; zero_primary; runfs
check "primary superblock destroyed -> filesystem back" "$(fs_out)" "fs=ext4"
formatted && bad "primary superblock destroyed -> p6 was FORMATTED: $(tail -3 "$WORK/95fs.log")" || ok "primary superblock destroyed -> not formatted"
marker_ok && ok "primary superblock destroyed -> data recovered (e2fsck)" || { bad "primary superblock destroyed -> data not recovered"; cat "$WORK/95fs.log"; }

fresh_p6
for b in $(sudo dumpe2fs "$P6" 2>/dev/null | sed -n 's/.*[Bb]ackup superblock at \([0-9]*\).*/\1/p'); do
  sudo dd if=/dev/zero of="$P6" bs=4096 seek="$b" count=1 conv=notrunc,fsync status=none
done
zero_primary; runfs
check "every superblock destroyed -> no filesystem invented" "$(fs_out)" "fs=none"
formatted && bad "every superblock destroyed -> p6 was FORMATTED" || ok "every superblock destroyed -> not formatted (data left for manual recovery)"
grep -q 'unrecoverable' "$WORK/95fs.log" && ok "unrecoverable p6 reported loudly" || bad "no CRIT report: $(tail -2 "$WORK/95fs.log")"

fresh_p6; zero_primary; printf 'LUKS\272\276' | sudo dd of="$P6" conv=notrunc,fsync status=none; runfs
formatted && bad "LUKS p6 on a no-dm-crypt run -> FORMATTED" || ok "LUKS p6 on a no-dm-crypt run -> not formatted"
grep -q 'LUKS header' "$WORK/95fs.log" && ok "LUKS p6 recognised, fsck not run on it" || bad "LUKS p6 not recognised: $(tail -2 "$WORK/95fs.log")"

# W4: the rootfs-GUID guard compared lower case against sgdisk's UPPER case output and never fired
fresh_p6
G2=$(sudo sgdisk -i 2 "$LOOP" | sed -n 's/^Partition unique GUID: //p')
sudo sgdisk -u 2:R -u 6:3276af79-0000-4000-8000-000000000002 "$LOOP" >/dev/null; sudo partx -u "$LOOP" 2>/dev/null || true
runfs
grep -q 'REFUSING: .* rootfs GUID' "$WORK/95fs.log" && ok "p6 carrying the rootA GUID -> refused" || bad "rootfs-GUID guard did not fire: $(tail -2 "$WORK/95fs.log")"
sudo sgdisk -u "2:$G2" -u "6:$G6" "$LOOP" >/dev/null; sudo partx -u "$LOOP" 2>/dev/null || true

# #255 (2026-12-17): the copy under test reads only this run's kernel log — an I/O error for the card's disk logged
# NOW must still stop the repair (e2fsck -y over unreliable reads destroys what is left). The line is fed through the
# shim's dmesg-extra with a time after T0 (it passes the same filter), never written to the host's kernel log.
fresh_p6; zero_primary
printf '[%s] I/O error, dev %s, sector 0 op 0x0:(READ) flags 0x0 phys_seg 1 prio class 2\n' \
  "$(awk -v t="$DMESG_T0" 'BEGIN { printf "%.6f", t + 1 }')" "${LOOP##*/}" > "$SLIB/dmesg-extra"
runfs; rm -f "$SLIB/dmesg-extra"
formatted && bad "card I/O error this run -> p6 was FORMATTED" || ok "card I/O error this run -> not formatted"
grep -q 'reported I/O errors' "$WORK/95fs.log" && ok "card I/O error this run -> repair refused" || bad "card I/O error this run -> repair not refused: $(tail -2 "$WORK/95fs.log")"

echo
echo "================ $PASS passed, $FAIL failed ================"
[ "$FAIL" -eq 0 ]
