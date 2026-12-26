#!/bin/bash
# tests/405/card-ots-405.sh — #405 A group: the flashing tool's P6_IMAGES (design docs/design/405-card-ots-design-v8.md
# §4.3, §12, §15; trace docs/design/405-card-ots-trace.md rows D1-D8 = T-C1..T-C5, T-C7). Runs scripts/build-ab-image.sh
# (-> scripts/lib/card405.sh) in its new-format mode, like tests/405/card-405.sh, against bench payloads signed with the
# TEST keys whose root.squashfs carries usr/share/batman/payload-images/opentakserver/images.{sha256,size} and the golden
# ots.manifest. The image tars are small docker-archive look-alikes (manifest.json with RepoTags) — card405 checks
# hashes, tags and sizes, it never loads them.
#
# Root (loop devices, tmpfs); a real non-root account reads P6_IMAGES: SUDO_USER=nobody (T-C3). Needs python3 with
# cbor2 + ecdsa, RELVERIFY like card-405.sh.
#
# Interface this test fixes (the design leaves the words to the implementation):
#   P6_IMAGES=<dir> with <name>.tar.gz or <name>.tar.gz.partNN (NN two digits, joined in numeric order);
#   P6_READ_TIMEOUT=<s> (default 600): the per-tar read limit;
#   CARD405_TEST_P6_SHRINK_MB=<n>: bench payloads only, makes p6 n MiB smaller than the computed size AFTER the size
#     rule — the only way to drive the "df after placing" refusal (T-C5); ignored (and said so) for rel payloads;
#   refusals print "card405: REFUSED: <reason>" and leave no OUT; success prints the design's P6 line
#   ("P6: <n> images preloaded, verified against payload-images/opentakserver/images.sha256 ...").
# Written BEFORE the code (global rule): on main card405 does not know P6_IMAGES — it ignores it and builds an empty p6,
# so the positive case fails its p6 checks and every refusal case fails (a refusal counts only when the same tool built
# the valid case in this run, GOOD=1, as in card-405.sh).
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd); TOOL=$REPO/scripts/build-ab-image.sh
[ "$(id -u)" = 0 ] || { echo "FAIL needs root"; exit 1; }
id nobody >/dev/null 2>&1 || { echo "FAIL account nobody missing"; exit 1; }
python3 -c 'import cbor2, ecdsa' 2>/dev/null || { echo "FAIL python3 cbor2/ecdsa missing"; exit 1; }
for t in sgdisk mkfs.fat mcopy mksquashfs unsquashfs losetup tune2fs split mkfifo; do command -v $t >/dev/null || { echo "FAIL $t missing"; exit 1; }; done
T=$(mktemp -d); chmod 755 "$T"; LOOPS=""; cases=0; fails=0; GOOD=0
cleanup(){ for m in "$T"/m* "$T"/tmpfs; do umount "$m" 2>/dev/null; done; for l in $LOOPS; do losetup -d "$l" 2>/dev/null; done; rm -rf "$T"; }
trap cleanup EXIT
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails + 1)); }
expect(){ cases=$((cases + 1)); if eval "$2"; then ok "$1"; else no "$1 — rc=$RC out=[$(tail -3 "$T/out" | tr '\n' '|')]"; fi; }
EE_TS=1790164934; EE_CFG=$(printf 'BOOT_UART=0\nPOWER_OFF_ON_HALT=0\nWAKE_ON_GPIO=1\n' | sha256sum | cut -d' ' -f1)
TAGS="batman/ots:1.7.13-arm64-s1 imresamu/postgis:18-3.6 rabbitmq:4.3.6"
tn(){ printf '%s' "$1" | tr 'A-Z' 'a-z' | tr '/:' '__'; printf '.tar'; }

# ---- image tars (docker-archive look-alikes) and the lists the firmware would carry
mktar(){ local tag=$1 out=$2 fill=${3:-200000} d; d=$(mktemp -d); printf '[{"Config":"c.json","RepoTags":["%s"],"Layers":["l/layer.tar"]}]' "$tag" > "$d/manifest.json"
	echo '{}' > "$d/c.json"; mkdir "$d/l"; head -c "$fill" /dev/urandom > "$d/l/layer.tar"; tar -C "$d" -cf "$out" manifest.json c.json l; rm -rf "$d"; }
mkdir -p "$T/tars"; for t in $TAGS; do mktar "$t" "$T/tars/$(tn "$t")"; done
sums(){ ( cd "$1" && sha256sum *.tar | sed 's/ \*/  /' | LC_ALL=C sort -k2 ); }
manifest(){ echo "TENANT opentakserver"; for t in "$@"; do printf '\nCONTAINER c\nIMAGE %s\nENDCONTAINER\n' "$t"; done; }
ISIZE=$(( 3 * 400000 ))

# ---- payloads: bench (S under T) with payload-images; helpers as in card-405.sh
mkbootimg(){ local d=$T/bi; rm -rf "$d" "$1"; mkdir -p "$d/overlays"
	printf '# %s\n[boot_partition=1]\ncmdline=cmdline-a.txt\n[boot_partition=2]\ncmdline=cmdline-b.txt\n[all]\n' "$2" > "$d/config.txt"
	for f in distroconfig.txt cmdline-a.txt cmdline-b.txt kernel8.img start4.elf fixup4.dat bcm2711-rpi-4-b.dtb; do echo "$f $2" > "$d/$f"; done
	mkfs.fat -C -F 16 -S 512 -s 4 "$1" $((48 * 1024)) >/dev/null 2>&1 && MTOOLS_SKIP_CHECK=1 mcopy -s -i "$1" "$d"/* ::/; }
# mkpayload <dir> <version> <bench|wsl> <sha256 list file|-> <size|-> <manifest file>
mkpayload(){ local d=$1 r=$T/root.$$; rm -rf "$d" "$r"; mkdir -p "$d" "$r/etc" "$r/usr/share/batman/payload-images/opentakserver" "$r/usr/share/batman/payload-golden/opentakserver"
	printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$2" > "$r/etc/batman-build"
	[ "$3" = bench ] && { echo BATMAN_BENCH_TRUST=T >> "$r/etc/batman-build"; cp "$REPO/tests/keys/T.pub" "$r/usr/share/batman/release-root.pub"; echo 1 > "$r/usr/share/batman/release-min-serial"; }
	echo "$EE_TS $EE_CFG" > "$r/usr/share/batman/eeprom-verified"; echo 1.5.20 > "$r/usr/share/batman/release-min-version"
	[ "$4" != - ] && cp "$4" "$r/usr/share/batman/payload-images/opentakserver/images.sha256"
	[ "$5" != - ] && printf '%s\n' "$5" > "$r/usr/share/batman/payload-images/opentakserver/images.size"
	cp "$6" "$r/usr/share/batman/payload-golden/opentakserver/ots.manifest"
	mksquashfs "$r" "$d/root.squashfs" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1
	mkbootimg "$d/boot.img" "$2"; echo "placeholder boot.sig $2" > "$d/boot.sig"
	( cd "$d" && sha256sum boot.img boot.sig root.squashfs | sed 's/ \*/  /' > SHA256SUMS )
	printf 'board=ekh-bcm2711\nrelease=%s\nsize=%s\nformat=2\n' "$2" "$(stat -c %s "$d/root.squashfs")" > "$d/metadata"
	tar -C "$d" -czf "$d.tar.gz" SHA256SUMS metadata boot.img boot.sig root.squashfs; rm -rf "$r"; }
sign(){ local p=$1 o=$2; shift 2; ( cd "$REPO/tests/tools/peer" && python3 signrel.py "$p" --board ekh-bcm2711 --out "$o" "$@" ) >/dev/null 2>&1; }
sums "$T/tars" > "$T/list.good"; manifest $TAGS > "$T/man.good"
mkpb(){ mkpayload "$T/$1" 1.5.22-wsl.1+n bench "$2" "$3" "$4" && sign "$T/$1.tar.gz" "$T/s$1"; }
mkpb pg "$T/list.good" "$ISIZE" "$T/man.good" || { echo "FAIL signrel"; exit 1; }

# P6_IMAGES dirs, owned by nobody (the operator), read through sudo -u nobody
imgdir(){ local d=$T/$1; rm -rf "$d"; mkdir -p "$d"; for f in "$T"/tars/*.tar; do gzip -n -c "$f" > "$d/$(basename "$f").gz"; done; chown -R nobody "$d"; chmod 755 "$d"; printf '%s' "$d"; }
RV=${RELVERIFY:-}
build(){ rm -f "$T/out.img"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" RELVERIFY="$RV" SUDO_USER=nobody "$@" bash "$TOOL" > "$T/out" 2>&1; RC=$?; }
noimg='[ "$GOOD" = 1 ] && [ "$RC" != 0 ] && [ ! -s "$T/out.img" ] && grep -q "card405: REFUSED" "$T/out"'
PB="PAYLOAD=$T/pg.tar.gz MANIFEST=$T/spg/manifest.cbor"
. "$REPO/scripts/lib/loop-parts.sh"
p6mnt(){ local L; L=$(loop_parts_attach "$T/out.img" 6) || return 1; LOOPS="$LOOPS $L"; mkdir -p "$T/m6"; mount -o ro "${L}p6" "$T/m6" && echo "$L"; }

# ================= D3 / D6 / T-C1 / T-C2: the valid case =================
G1=$(imgdir good)
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D3 bench payload, P6_IMAGES matching the signed list: image built, P6 line printed" '[ "$RC" = 0 ] && [ -s "$T/out.img" ] && grep -q "P6: 3 images preloaded, verified against payload-images/opentakserver/images.sha256" "$T/out"'
if [ "$RC" = 0 ] && [ -s "$T/out.img" ] && L=$(p6mnt); then
	GOOD=1; A=$T/m6/apps/opentakserver
	expect "D6 p6 holds the three tars, byte-identical to the operator's (decompressed)" '( for f in "$T"/tars/*.tar; do cmp -s "$f" "$A/images/$(basename "$f")" || exit 1; done )'
	expect "D6 images/manifest.sha256 = the signed list" 'cmp -s "$A/images/manifest.sha256" "$T/list.good"'
	expect "D6 ots.manifest = the signed golden file, 0644 root" 'cmp -s "$A/ots.manifest" "$T/man.good" && [ "$(stat -c "%a %u" "$A/ots.manifest")" = "644 0" ]'
	expect "D6 images/ 0755 root, tars 0644 root" '[ "$(stat -c "%a %u" "$A/images")" = "755 0" ] && [ "$(stat -c "%a %u" "$A/images/$(tn rabbitmq:4.3.6)")" = "644 0" ]'
	expect "D6 nothing else in apps/opentakserver (refresh fills the rest)" '[ "$(ls "$A" | tr "\n" " ")" = "images ots.manifest " ]'
	expect "D6 p6 is ext4 with no reserved blocks (-m 0)" '[ "$(tune2fs -l ${L}p6 | sed -n "s/^Reserved block count: *//p")" = 0 ]'
	umount "$T/m6"
else
	for d in tars list golden modes nothing-else m0; do cases=$((cases + 1)); no "D6 $d: no image to check"; done
fi

# parts: one tar split into 11 parts .part01..part11, joined in numeric order
G2=$(imgdir parts); f=$(tn batman/ots:1.7.13-arm64-s1).gz
( cd "$G2" && split -n 11 -d -a 2 --additional-suffix= "$f" "$f.part" && rm "$f" && for p in $(ls -r "$f".part*); do n=${p##*.part}; mv "$p" "$f.part$(printf %02d $((10#$n + 1)))"; done; chown nobody "$G2"/* )
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G2"
expect "D3 a tar in 11 parts (.part01-.part11) is joined in numeric order: built, P6 line" '[ "$RC" = 0 ] && [ -s "$T/out.img" ] && grep -q "P6: 3 images preloaded" "$T/out"'

# ================= D1: only with a verified S; not with REPAIR_P1 / P6_PAYLOAD; the lists are untrusted input =================
mkpayload "$T/pw" 1.5.22-wsl.1+n wsl "$T/list.good" "$ISIZE" "$T/man.good"
build PAYLOAD="$T/pw.tar.gz" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D1 UNVERIFIED (wsl, no root) + P6_IMAGES: refused" "$noimg"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" P6_PAYLOAD="$T/tars"
expect "D1 P6_IMAGES together with P6_PAYLOAD: refused" "$noimg"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" REPAIR_P1=1 DEV=/dev/null
expect "D1 P6_IMAGES with REPAIR_P1: refused because of P6_IMAGES" '[ "$GOOD" = 1 ] && [ "$RC" != 0 ] && grep -q "card405: REFUSED.*P6_IMAGES" "$T/out"'
mkpb pn - - "$T/man.good"
build PAYLOAD="$T/pn.tar.gz" MANIFEST="$T/spn/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D1 the firmware carries no images list: refused" "$noimg"
printf '%s\n' "$(head -c 64 "$T/list.good")" > "$T/list.onefield"; mkpb p1f "$T/list.onefield" "$ISIZE" "$T/man.good"
build PAYLOAD="$T/p1f.tar.gz" MANIFEST="$T/sp1f/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D1 images.sha256 with one field: refused" "$noimg"
sed 's/rabbitmq_4.3.6.tar/..\/rabbit.tar/' "$T/list.good" > "$T/list.badname"; mkpb pbn "$T/list.badname" "$ISIZE" "$T/man.good"
build PAYLOAD="$T/pbn.tar.gz" MANIFEST="$T/spbn/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D1 a file name outside the contract (../): refused" "$noimg"
mkpb pbs "$T/list.good" 4.5G "$T/man.good"
build PAYLOAD="$T/pbs.tar.gz" MANIFEST="$T/spbs/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D1 images.size not an integer: refused" "$noimg"
head -c 70000 /dev/zero | tr '\0' 'a' > "$T/list.huge"; mkpb phg "$T/list.huge" "$ISIZE" "$T/man.good"
build PAYLOAD="$T/phg.tar.gz" MANIFEST="$T/sphg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D8 images.sha256 over 64 KiB (bench, untrusted): refused, nothing written" "$noimg"

# ================= D3: the operator's set must be exactly the signed one =================
B=$(imgdir changed); mktar rabbitmq:4.3.6 "$T/rx.tar" 200000; gzip -n -c "$T/rx.tar" > "$B/$(tn rabbitmq:4.3.6).gz"; chown nobody "$B"/*
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D3 one tar with other bytes: refused" "$noimg"
B=$(imgdir missing); rm "$B/$(tn rabbitmq:4.3.6).gz"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D3 one tar missing: refused" "$noimg"
B=$(imgdir extra); mktar extra/x:1 "$T/ex.tar"; gzip -n -c "$T/ex.tar" > "$B/extra_x_1.tar.gz"; chown nobody "$B"/*
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D3 an extra tar: refused" "$noimg"
B=$(imgdir trunc); f=$B/$(tn rabbitmq:4.3.6).gz; head -c $(( $(stat -c %s "$f") / 2 )) "$f" > "$f.t" && mv "$f.t" "$f"; chown nobody "$f"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D3 a truncated .gz: refused" "$noimg"
# tags: a list whose hashes match tars carrying another tag than the golden manifest names
mkdir -p "$T/tars2"; mktar batman/ots:9.9.9-arm64-s1 "$T/tars2/$(tn batman/ots:1.7.13-arm64-s1)"; cp "$T"/tars/imresamu* "$T"/tars/rabbitmq* "$T/tars2/"
sums "$T/tars2" > "$T/list.tag"; mkpb ptg "$T/list.tag" "$ISIZE" "$T/man.good"
B=$T/tagdir; rm -rf "$B"; mkdir -p "$B"; for f in "$T"/tars2/*.tar; do gzip -n -c "$f" > "$B/$(basename "$f").gz"; done; chown -R nobody "$B"
build PAYLOAD="$T/ptg.tar.gz" MANIFEST="$T/sptg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D3 hashes match but RepoTags != the golden IMAGE set: refused" "$noimg"

# ================= D2 / T-C3: the operator's files are read as the operator =================
B=$(imgdir hard); f=$B/$(tn rabbitmq:4.3.6).gz; rm "$f"; printf 'root only\n' > "$T/rootonly"; chmod 600 "$T/rootonly"; ln "$T/rootonly" "$f" 2>/dev/null || cp "$T/rootonly" "$f"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D2 a hard link to a root-only file: read as nobody fails -> refused" "$noimg"
B=$(imgdir fifo); f=$B/$(tn rabbitmq:4.3.6).gz; rm "$f"; mkfifo "$f"; chown nobody "$f"
s=$(date +%s); build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B" P6_READ_TIMEOUT=5; took=$(( $(date +%s) - s ))
expect "D2 a FIFO that never ends: refused by the read timeout (5 s), within 60 s" "$noimg"' && [ "$took" -lt 60 ]'
rm -f "$T/out.img"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" RELVERIFY="$RV" SUDO_USER=root PAYLOAD="$T/pg.tar.gz" MANIFEST="$T/spg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" bash "$TOOL" > "$T/out" 2>&1; RC=$?
expect "D2 SUDO_USER=root: refused" "$noimg"
rm -f "$T/out.img"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" RELVERIFY="$RV" PAYLOAD="$T/pg.tar.gz" MANIFEST="$T/spg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" bash "$TOOL" > "$T/out" 2>&1; RC=$?
expect "D2 no SUDO_USER (wsl -u root): refused" "$noimg"
B=$(imgdir bomb); f=$B/$(tn rabbitmq:4.3.6).gz; head -c $(( 8 * ISIZE )) /dev/zero | gzip -n -9 > "$f"; chown nobody "$f"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D2 a gzip bomb (decompresses past 2 x images.size): refused" "$noimg"
B="$T/-dir with space"; rm -rf "$B"; cp -a "$G1" "$B"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B"
expect "D2 P6_IMAGES path with a space and a leading '-' component: built, P6 line" '[ "$RC" = 0 ] && [ -s "$T/out.img" ] && grep -q "P6: 3 images preloaded" "$T/out"'

# ================= D4 / T-C5: the p6 size rule =================
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" P6_MB=1
expect "D4 P6_MB below P6_MIN: refused" "$noimg"
build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" CARD405_TEST_P6_SHRINK_MB=2047
expect "D4 p6 too small after placing (df < I + M + 2048 MiB): refused" "$noimg"
mkpb pbig "$T/list.good" 30000000000 "$T/man.good"
build PAYLOAD="$T/pbig.tar.gz" MANIFEST="$T/spbig/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"
expect "D4 a card image over 28672 MiB: refused before writing" "$noimg"
expect "D4 P6_MB not given -> the P6 line names the computed size" 'build $PB EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1"; [ "$RC" = 0 ] && grep -qE "P6_MIN|p6 [0-9]+ MiB" "$T/out"'

# ================= D5 / T-C4: TMP space and interruptions =================
mkdir -p "$T/tmpfs"; mount -t tmpfs -o size=64m tmpfs "$T/tmpfs"
rm -f "$T/out.img"; env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin TMPDIR="$T/tmpfs" OUT="$T/out.img" RELVERIFY="$RV" SUDO_USER=nobody PAYLOAD="$T/pg.tar.gz" MANIFEST="$T/spg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$G1" bash "$TOOL" > "$T/out" 2>&1; RC=$?
expect "D5 TMP with less than images.size + 2 GiB free: refused" "$noimg"
umount "$T/tmpfs"
B=$(imgdir term); f=$B/$(tn rabbitmq:4.3.6).gz; rm "$f"; mkfifo "$f"; chown nobody "$f"
before=$(losetup -a | wc -l)
env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin OUT="$T/out.img" RELVERIFY="$RV" SUDO_USER=nobody PAYLOAD="$T/pg.tar.gz" MANIFEST="$T/spg/manifest.cbor" EEPROM="$EE_TS $EE_CFG" P6_IMAGES="$B" bash "$TOOL" > "$T/out" 2>&1 & BP=$!
sleep 8; kill -TERM $BP 2>/dev/null; wait $BP; RC=$?; sleep 1
expect "D7 TERM while reading: rc != 0, no OUT, no OUT.part, no reader child of nobody, loop devices as before" \
	'[ "$RC" != 0 ] && [ ! -e "$T/out.img" ] && [ ! -e "$T/out.img.part" ] && ! pgrep -u nobody -f "gunzip|cat --" >/dev/null && [ "$(losetup -a | wc -l)" = "$before" ]'

echo "405-CARD-OTS cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
