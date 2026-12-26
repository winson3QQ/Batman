#!/bin/bash
# scripts/lib/card405.sh — the new-format mode of scripts/build-ab-image.sh (Batman #405, design
# docs/design/405-signed-boot-design-v3.md §2.1, §2.6, §2.8, §6a "燒卡工具的輸入"). Run through build-ab-image.sh:
#
#   build:  PAYLOAD=<payload .tar.gz> MANIFEST=<update-manifest.cbor> EEPROM="<timestamp> <config sha256>" OUT=<image>
#           [P6_MB=n] [RELVERIFY=<batman-relverify>] build-ab-image.sh
#   repair: REPAIR_P1=1 DEV=<block device> PAYLOAD=… MANIFEST=… EEPROM=… [RELVERIFY=…] build-ab-image.sh
#
# Before anything is written (a card is made only from what the node would accept):
#   - the payload is exactly SHA256SUMS metadata boot.img boot.sig root.squashfs, every listed sha256 matches,
#     boot.img is img_bytes (ab-layout), boot.sig 1..4096 bytes, the rootfs is not a -wbox test image;
#   - which root S must verify under comes from the payload's own stamp (/etc/batman-build in root.squashfs):
#       rel   -> its /usr/share/batman/release-root.pub must be the pinned scripts/release-root.fpr (no switch skips it)
#       bench -> (BATMAN_BENCH_TRUST=T) its root must be the test root tests/keys/T.pub
#       other -> with a root in the image: S must verify under it; without one: not verified, and it says UNVERIFIED
#     S is checked by batman-relverify (the node's own release.Verify, feed/batman-prov/src/cmd/batman-relverify):
#     RELVERIFY, else built from this checkout with `go`;
#   - EEPROM (the board's bootloader, read with vcgencmd on it) must be a line of the payload's own
#     /usr/share/batman/eeprom-verified — the list the node will enforce (§2.6).
# The card (§2.1): p1 4 MiB +128, p2 132 +1536, p3 1668 +128, p4 1796 +1536, p5 3504 +512, p6 4016 (+P6_MB here, grown
# on first boot); the outers FAT16 with 4 KiB clusters holding CONFIG.TXT (boot_ramdisk=1), BOOT.IMG, BOOT.SIG (and
# autoboot.txt + ab.good on p1). Repair (§2.8) rewrites p1 only: slot B the default, slot A off (BOOTOFF.IMG,
# BATMAN-BAD "repaired"), p2's head cleared; p3–p6 (identity and data) are not touched.
# P6_IMAGES=<dir> (#405 A group, docs/design/405-card-ots-design-v8.md §4.3): preload the OTS image tars into p6. Only
# for a payload whose S was verified (rel or bench); the tar list and size come from the verified rootfs
# (payload-images/opentakserver/), the tars are read from <dir> AS THE INVOKING USER (SUDO_USER, never root) and root only
# receives the decompressed bytes; set, hashes and RepoTags must match the signed list and the golden ots.manifest; p6 is
# sized by P6_MIN = ceil((T+I+M+2048 MiB) x 1.03 / MiB) + 128 (journal) and its free space is measured after placing.
# P6_READ_TIMEOUT (s, default 600) bounds each tar's read. CARD405_TEST_P6_SHRINK_MB: bench payloads only (test knob).
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); REPO=$(cd "$HERE/../.." && pwd)
ABL=$REPO/feed/batman-provision/files/usr/share/batman/ab-layout
PINNED=$REPO/scripts/release-root.fpr
TROOT=$REPO/tests/keys/T.pub
MIB=1048576
say(){ echo "card405: $*"; }
die(){ echo "card405: REFUSED: $*" >&2; exit 1; }
lv(){ v=$(sed -n "s/^$1=//p" "$ABL" | head -n 1); [ -n "$v" ] || die "ab-layout has no $1"; printf '%s' "$v"; }
GA=$(lv guid_a); GB=$(lv guid_b); IMGB=$(lv img_bytes); FA=$(lv fw_a); FB=$(lv fw_b)
G=3276af79-0000-4000-8000-00000000000   # bootA 1, rootA 2, bootB 3, rootB 4, config 5, data 6 (as build-gpt-ab-card.sh)
[ "$GA" = "${G}2" ] && [ "$GB" = "${G}4" ] || die "ab-layout GUIDs are not this card's"
for t in sgdisk mkfs.fat tar sha256sum losetup; do command -v $t >/dev/null || die "tool $t missing"; done

PAYLOAD=${PAYLOAD:?PAYLOAD (the new-format payload .tar.gz) is required}
EEPROM=${EEPROM:-}
MANIFEST=${MANIFEST:-}
REPAIR=${REPAIR_P1:-0}
P6I=${P6_IMAGES:-}
TMP=$(mktemp -d); LO=""; MP=""; RM=""; RP=""; OUTP=""
cleanup(){ set +e; [ -n "$RP" ] && { kill -TERM -- "-$RP" 2>/dev/null; kill -TERM "$RP" 2>/dev/null; wait "$RP" 2>/dev/null; }
	[ -n "$MP" ] && mountpoint -q "$MP" && umount "$MP"; [ -n "$RM" ] && mountpoint -q "$RM" && umount "$RM"
	[ -n "$LO" ] && [ "$REPAIR" != 1 ] && losetup -d "$LO" 2>/dev/null; [ -n "$OUTP" ] && rm -f "$OUTP"; rm -rf "$TMP"; }
trap cleanup EXIT
trap 'exit 143' TERM; trap 'exit 130' INT; trap 'exit 129' HUP
if [ -n "$P6I" ]; then
	[ "$REPAIR" = 1 ] && die "P6_IMAGES cannot be used with REPAIR_P1 (repair never touches p6)"
	[ -n "${P6_PAYLOAD:-}" ] && die "P6_IMAGES cannot be used with P6_PAYLOAD"
fi

# ---- 1. the payload ----------------------------------------------------------------------------
[ -f "$PAYLOAD" ] || die "PAYLOAD $PAYLOAD not found"
want="SHA256SUMS metadata boot.img boot.sig root.squashfs"
got=$(tar -tzf "$PAYLOAD" 2>/dev/null | tr '\n' ' ' | sed 's/ $//') || die "PAYLOAD is not a .tar.gz"
[ "$got" = "$want" ] || die "PAYLOAD members are [$got], not exactly [$want]"
mkdir "$TMP/p"; tar -xzf "$PAYLOAD" -C "$TMP/p" --no-same-owner
for f in boot.img boot.sig root.squashfs metadata SHA256SUMS; do [ -f "$TMP/p/$f" ] && [ ! -L "$TMP/p/$f" ] || die "$f is not a regular file"; done
n=$(awk 'END{print NR}' "$TMP/p/SHA256SUMS")
names=$(awk '{print $2}' "$TMP/p/SHA256SUMS" | LC_ALL=C sort | tr '\n' ' ')
[ "$n" = 3 ] && [ "$names" = "boot.img boot.sig root.squashfs " ] || die "SHA256SUMS does not list exactly boot.img, boot.sig, root.squashfs"
( cd "$TMP/p" && sha256sum -c --quiet --strict SHA256SUMS ) >/dev/null 2>&1 || die "a payload file does not match SHA256SUMS"
[ "$(stat -c %s "$TMP/p/boot.img")" = "$IMGB" ] || die "boot.img is not $IMGB bytes"
s=$(stat -c %s "$TMP/p/boot.sig"); [ "$s" -ge 1 ] && [ "$s" -le 4096 ] || die "boot.sig is $s bytes (1..4096)"
[ "$(head -c 4 "$TMP/p/root.squashfs")" = hsqs ] || die "root.squashfs is not a squashfs"
# shellcheck source=wbox-stamp.sh
. "$HERE/wbox-stamp.sh"
# shellcheck source=loop-parts.sh
. "$HERE/loop-parts.sh"
card_wbox_check "$TMP/p/root.squashfs" strict || die "a -wbox test image never goes on a card"

# ---- 2. the image's stamp, its root, and S ------------------------------------------------------
# The image is NEVER mounted here: before S is verified it is untrusted input, and the kernel's squashfs code is not
# exposed to it (code review 2026-12-13). The few files needed are read in userspace with unsquashfs.
command -v unsquashfs >/dev/null || die "unsquashfs missing"
ucat(){ unsquashfs -cat "$TMP/p/root.squashfs" "$1" 2>/dev/null; }
stamp=$(ucat etc/batman-build) || stamp=""
ver=$(printf '%s\n' "$stamp" | sed -n 's/^BATMAN_VERSION=//p' | head -n 1)
[ -n "$ver" ] || die "root.squashfs has no /etc/batman-build version"
ch=$(printf '%s\n' "$stamp" | sed -n 's/^BATMAN_CHANNEL=//p' | head -n 1)
[ -n "$ch" ] || ch=$(printf '%s' "$ver" | sed -n 's/^[0-9.]*-\([a-z]*\)\..*/\1/p')
bench=0; printf '%s\n' "$stamp" | grep -qx 'BATMAN_BENCH_TRUST=T' && bench=1
TD=$TMP/trust; mkdir "$TD"   # the image's own trust files, copied out (release-root.pub, release-min-serial)
ucat usr/share/batman/release-root.pub > "$TD/release-root.pub" || rm -f "$TD/release-root.pub"
ucat usr/share/batman/release-min-serial > "$TD/release-min-serial" || rm -f "$TD/release-min-serial"
[ -s "$TD/release-root.pub" ] || rm -f "$TD/release-root.pub"
relverify(){
	if [ -z "${RELVERIFY:-}" ]; then
		command -v go >/dev/null || die "no verifier: set RELVERIFY to a batman-relverify binary (or put go in PATH)"
		( cd "$REPO/feed/batman-prov/src" && GOFLAGS=-mod=vendor go build -o "$TMP/relverify" ./cmd/batman-relverify ) || die "cannot build batman-relverify"
		RELVERIFY=$TMP/relverify
	fi
	[ -x "$RELVERIFY" ] || die "RELVERIFY $RELVERIFY is not executable"
	[ -n "$MANIFEST" ] && [ -f "$MANIFEST" ] || die "this payload must come with its signed manifest (MANIFEST)"
	out=$("$RELVERIFY" "$MANIFEST" "$TD" "$TMP/p/SHA256SUMS" 2>&1) || die "S: $out"
	say "S verified: $out"
	VERIFIED_FPR=$(printf '%s\n' "$out" | sed -n 's/.* root-fpr=\([0-9a-f]*\).*/\1/p')
}
if [ "$ch" = rel ]; then
	[ -s "$TD/release-root.pub" ] || die "a rel image without a release root"
	[ -f "$PINNED" ] || die "no pinned release root ($PINNED): a rel payload cannot be verified, refusing"
	relverify
	[ "$VERIFIED_FPR" = "$(tr -d ' \n' < "$PINNED")" ] || die "the rel image's root ($VERIFIED_FPR) is not the pinned release root"
	TRUST="rel root $VERIFIED_FPR"
elif [ "$bench" = 1 ]; then
	[ -s "$TD/release-root.pub" ] && cmp -s <(tr -d ' \n' < "$TD/release-root.pub") <(tr -d ' \n' < "$TROOT") \
		|| die "a bench image must trust the test root T"
	relverify
	TRUST="bench root T"
elif [ -s "$TD/release-root.pub" ]; then
	# a non-rel, non-bench image chooses its own root: an S "verified" under it would prove nothing (code review)
	die "a $ch image that carries a release root (neither rel nor bench): no trusted root to check it against"
else
	TRUST="UNVERIFIED"
	say "UNVERIFIED: the $ch image $ver trusts no release root — nothing to verify S against"
fi

# ---- 3. the board's bootloader on the payload's own list ----------------------------------------
[ -n "$EEPROM" ] || die "EEPROM \"<timestamp> <config sha256>\" (vcgencmd on that board) is required"
printf '%s\n' "$EEPROM" | grep -qx '[0-9][0-9]* [0-9a-f]\{64\}' || die "EEPROM is not \"<timestamp> <64 hex>\""
ucat usr/share/batman/eeprom-verified > "$TMP/eev" || die "the image has no eeprom-verified list"
grep -qx "$EEPROM" "$TMP/eev" || die "this board's bootloader ($EEPROM) is not on the image's verified list — update the EEPROM first"
say "payload $ver ($ch), $TRUST, bootloader on the list"

# ---- 3b. P6_IMAGES: the OTS image set, checked against the signed list (#405 A, design v8 §4.3) ---------------------
if [ -n "$P6I" ]; then
	[ "$TRUST" != UNVERIFIED ] || die "P6_IMAGES needs a payload whose S was verified (rel or bench); this one is UNVERIFIED"
	IP=usr/share/batman/payload-images/opentakserver
	cap(){ ucat "$1" | head -c 65537 > "$2" || true; [ -s "$2" ] || die "P6_IMAGES: the image carries no /$1"
		[ "$(wc -c < "$2")" -le 65536 ] || die "P6_IMAGES: /$1 is over 64 KiB"; }
	cap "$IP/images.sha256" "$TMP/list"; cap "$IP/images.size" "$TMP/isize"
	cap usr/share/batman/payload-golden/opentakserver/ots.manifest "$TMP/golden"
	grep -Evq '^[0-9a-f]{64}  [a-z0-9][a-z0-9._-]*\.tar$' "$TMP/list" && die "P6_IMAGES: images.sha256 has a malformed line"
	[ "$(awk '{print $2}' "$TMP/list" | LC_ALL=C sort -u | wc -l)" = "$(wc -l < "$TMP/list")" ] || die "P6_IMAGES: images.sha256 lists a name twice"
	[ "$(wc -l < "$TMP/isize")" = 1 ] && grep -Eq '^[0-9]{1,15}$' "$TMP/isize" || die "P6_IMAGES: images.size is not one integer"
	I=$(cat "$TMP/isize")
	sed -n 's/^IMAGE[[:space:]][[:space:]]*\([^[:space:]]*\)[[:space:]]*$/\1/p' "$TMP/golden" | LC_ALL=C sort -u > "$TMP/want-tags"
	[ -s "$TMP/want-tags" ] || die "P6_IMAGES: the golden ots.manifest names no IMAGE"
	# the earliest bound (before reading anything): the image cannot fit a 32 GB card
	pre=$(( ( (I + 2048 * MIB) * 103 / 100 + MIB - 1 ) / MIB + 128 ))
	[ $(( 4016 + pre + 2 )) -le 28672 ] || die "P6_IMAGES: images.size $I needs a card image over 28672 MiB (32 GB card)"
	U=${SUDO_USER:-}
	[ -n "$U" ] || die "P6_IMAGES: run through sudo from your own account (SUDO_USER is empty; wsl -u root is refused)"
	uid=$(id -u -- "$U" 2>/dev/null) || die "P6_IMAGES: SUDO_USER $U unknown"
	[ "$uid" != 0 ] || die "P6_IMAGES: SUDO_USER is root; the image files are read as the invoking non-root user"
	avail=$(df -Pk "$TMP" | awk 'NR==2{print $4}')
	[ $(( avail * 1024 )) -ge $(( I + 2048 * MIB )) ] || die "P6_IMAGES: $TMP has $((avail / 1024)) MiB free, needs images.size + 2 GiB"
	RT=${P6_READ_TIMEOUT:-600}; printf '%s' "$RT" | grep -Eq '^[1-9][0-9]{0,4}$' || die "P6_READ_TIMEOUT is not 1..99999 seconds"
	# the operator's directory, listed as the operator
	sudo -n -u "$U" -- ls -1A -- "$P6I" > "$TMP/ls" 2> "$TMP/lserr" || die "P6_IMAGES: cannot list $P6I as $U: $(head -c 200 "$TMP/lserr")"
	: > "$TMP/expect"
	mkdir -m 700 "$TMP/img"
	while read -r sum name; do
		if grep -qx "$name.gz" "$TMP/ls"; then parts="$name.gz"; echo "$name.gz" >> "$TMP/expect"
		else
			parts=""; k=1
			while :; do nn=$(printf '%02d' "$k"); grep -qx "$name.gz.part$nn" "$TMP/ls" || break
				parts="$parts $name.gz.part$nn"; echo "$name.gz.part$nn" >> "$TMP/expect"; k=$((k + 1)); [ "$k" -le 99 ] || break; done
			[ -n "$parts" ] || die "P6_IMAGES: $name.gz (or $name.gz.part01..) missing in $P6I"
		fi
		# read as the operator; root gets only the decompressed stream; bounded in time and size
		set -- ; for f in $parts; do set -- "$@" "$P6I/$f"; done
		setsid -w bash -c 'set -o pipefail; sudo -n -u "$1" -- timeout -k 5 "$2" sh -c '"'"'cat -- "$@" | gunzip -c'"'"' sh "${@:4}" | head -c "$3"' \
			rd "$U" "$RT" $(( 2 * I + 1 )) "$@" > "$TMP/img/$name" 2> "$TMP/rerr" & RP=$!
		rc=0; wait "$RP" || rc=$?; RP=""
		got=$(stat -c %s "$TMP/img/$name")
		[ "$got" -le $(( 2 * I )) ] || die "P6_IMAGES: $name decompresses past 2 x images.size (gzip bomb?)"
		[ "$rc" = 0 ] || die "P6_IMAGES: reading $name as $U failed or timed out (rc $rc): $(head -c 200 "$TMP/rerr" | tr '\n' ' ')"
		[ "$(sha256sum < "$TMP/img/$name" | cut -d' ' -f1)" = "$sum" ] || die "P6_IMAGES: $name is not the tar the signed list names"
	done < "$TMP/list"
	LC_ALL=C sort "$TMP/expect" > "$TMP/expect.s"; LC_ALL=C sort "$TMP/ls" > "$TMP/ls.s"
	cmp -s "$TMP/expect.s" "$TMP/ls.s" || die "P6_IMAGES: $P6I holds files the signed list does not name: $(comm -13 "$TMP/expect.s" "$TMP/ls.s" | head -n 3 | tr '\n' ' ')"
	# RepoTags (manifest.json, size-capped, parsed by python3 -I) == the golden IMAGE set; every tar carries one
	command -v python3 >/dev/null || die "P6_IMAGES: python3 missing"
	: > "$TMP/tags"
	for f in "$TMP"/img/*.tar; do
		tar -xOf "$f" manifest.json 2>/dev/null | head -c 1048577 > "$TMP/mj" || true
		[ "$(wc -c < "$TMP/mj")" -le 1048576 ] || die "P6_IMAGES: $(basename "$f") manifest.json over 1 MiB"
		python3 -I -c 'import json,sys
m=json.load(open(sys.argv[1]))
t=[x for e in m for x in (e.get("RepoTags") or [])]
assert t and all(isinstance(x,str) and len(x)<256 for x in t)
print("\n".join(t))' "$TMP/mj" >> "$TMP/tags" 2>/dev/null || die "P6_IMAGES: $(basename "$f") has no readable RepoTags"
	done
	LC_ALL=C sort -u "$TMP/tags" > "$TMP/tags.s"
	cmp -s "$TMP/tags.s" "$TMP/want-tags" || die "P6_IMAGES: the tars' RepoTags [$(tr '\n' ' ' < "$TMP/tags.s")] are not the golden IMAGE set [$(tr '\n' ' ' < "$TMP/want-tags")]"
	# the p6 size rule
	T=0; M=0; NIMG=0; for f in "$TMP"/img/*.tar; do s2=$(stat -c %s "$f"); T=$((T + s2)); [ "$s2" -gt "$M" ] && M=$s2; NIMG=$((NIMG + 1)); done
	# the overhead (inode tables, journal) is on the whole file system, the 2048 MiB reserve included: x 1.03 on all of it
	# plus the journal (128 MiB); the df measured after placing decides (design v8 §4.3 step 5)
	P6_MIN=$(( ( (T + I + M + 2048 * MIB) * 103 / 100 + MIB - 1 ) / MIB + 128 ))
	if [ -n "${P6_MB:-}" ]; then [ "$P6_MB" -ge "$P6_MIN" ] || die "P6_IMAGES: P6_MB $P6_MB is below P6_MIN $P6_MIN MiB"; else P6_MB=$P6_MIN; fi
	if [ -n "${CARD405_TEST_P6_SHRINK_MB:-}" ]; then
		if [ "$bench" = 1 ]; then P6_MB=$(( P6_MB - CARD405_TEST_P6_SHRINK_MB )); say "TEST KNOB: p6 shrunk by $CARD405_TEST_P6_SHRINK_MB MiB (bench payload)"
		else say "CARD405_TEST_P6_SHRINK_MB ignored: not a bench payload"; fi
	fi
	[ $(( 4016 + P6_MB + 2 )) -le 28672 ] || die "P6_IMAGES: the card image ($(( 4016 + P6_MB + 2 )) MiB) is over 28672 MiB (32 GB card)"
	say "p6 $P6_MB MiB (P6_MIN $P6_MIN MiB: tars $T, images.size $I, largest tar $M bytes)"
fi

# ---- 4. outers --------------------------------------------------------------------------------
# outer <dev> <label> <id> <A|B> <imgname>: FAT16, 4 KiB clusters, CONFIG.TXT + the image + BOOT.SIG
outer(){
	mkfs.fat -F 16 -S 512 -s 8 -n "$2" -i "$3" "$1" >/dev/null || die "mkfs.fat $1"
	MP=$(mktemp -d); mount -t vfat "$1" "$MP"
	printf 'boot_ramdisk=1\n' > "$MP/CONFIG.TXT"
	cp "$TMP/p/boot.img" "$MP/$5"; cp "$TMP/p/boot.sig" "$MP/BOOT.SIG"
	sync
}
outer_close(){ sync; umount "$MP"; rmdir "$MP"; MP=""; }
autoboot(){ printf '[all]\ntryboot_a_b=1\nboot_partition=%s\n\n[tryboot]\nboot_partition=%s\n' "$1" "$2" > "$MP/autoboot.txt"; cp "$MP/autoboot.txt" "$MP/ab.good"; }

if [ "$REPAIR" = 1 ]; then
	DEV=${DEV:?DEV (the card) is required for REPAIR_P1}
	[ -b "$DEV" ] && [ -b "${DEV}p1" ] && [ -b "${DEV}p2" ] || die "DEV $DEV has no p1 / p2"
	# a partition of the card still mounted (desktop auto-mount) would write its cached FAT back over the rebuilt one
	for pd in "${DEV}"p*; do grep -q "^$pd " /proc/mounts && die "$pd is mounted — unmount every partition of $DEV first"; done
	[ "$(sgdisk -i 1 "$DEV" | sed -n 's/^Partition unique GUID: //p' | tr 'A-F' 'a-f')" = "${G}1" ] || die "$DEV p1 is not this card's bootA"
	say "repair p1 of $DEV: slot B default, slot A off; p3-p6 untouched"
	outer "${DEV}p1" BOOTA 0xBA710001 A BOOTOFF.IMG
	echo "repaired: p1 rebuilt by the flashing tool, slot A waits for an update" > "$MP/BATMAN-BAD"
	autoboot "$FB" "$FA"
	outer_close
	dd if=/dev/zero of="${DEV}p2" bs=65536 count=1 conv=fsync status=none
	say "REPAIR-P1 DONE"
	exit 0
fi

OUT=${OUT:?OUT (the image file) is required}
P6_MB=${P6_MB:-200}
rm -f "$OUT" "$OUT.gz"; OUTP=$OUT.part; rm -f "$OUTP"; truncate -s "$(( 4016 + P6_MB + 2 ))M" "$OUTP"
sgdisk -a 2048 \
	-n 1:4M:+128M      -t 1:0700 -c 1:bootA  -u "1:${G}1" \
	-n 2:132M:+1536M   -t 2:8300 -c 2:rootA  -u "2:${G}2" \
	-n 3:1668M:+128M   -t 3:0700 -c 3:bootB  -u "3:${G}3" \
	-n 4:1796M:+1536M  -t 4:8300 -c 4:rootB  -u "4:${G}4" \
	-n 5:3504M:+512M   -t 5:8300 -c 5:config -u "5:${G}5" \
	-n "6:4016M:+${P6_MB}M" -t 6:8300 -c 6:data -u "6:${G}6" "$OUTP" >/dev/null
sgdisk -v "$OUTP" | grep -q "No problems found" || die "sgdisk -v reports GPT problems"
# attach and wait for p1..p6 after udev settled: udev re-reads the table once losetup closes the device (loop-parts.sh)
LO=$(loop_parts_attach "$OUTP" 6) || die "$OUTP: the loop device or one of p1..p6 is missing"
outer "${LO}p1" BOOTA 0xBA710001 A BOOT.IMG; autoboot "$FA" "$FB"; outer_close
outer "${LO}p3" BOOTB 0xBA710003 B BOOT.IMG; outer_close
SQ=$(stat -c %s "$TMP/p/root.squashfs"); ZMB=$(( (SQ + MIB - 1) / MIB + 64 ))
for p in 2 4; do
	dd if=/dev/zero of="${LO}p$p" bs=1M count=$ZMB status=none conv=fsync
	dd if="$TMP/p/root.squashfs" of="${LO}p$p" bs=1M status=none conv=fsync
done
mkfs.ext4 -q -F -b 4096 -O metadata_csum -e remount-ro -L batconfig "${LO}p5"
MP=$(mktemp -d); mount "${LO}p5" "$MP"
sh "$REPO/scripts/r-factory-head.sh" "$MP" || die "R factory HEAD not written"
umount "$MP"; rmdir "$MP"; MP=""
if [ -n "$P6I" ]; then
	mkfs.ext4 -q -F -b 4096 -m 0 -L batdata "${LO}p6"
	MP=$(mktemp -d); mount "${LO}p6" "$MP"
	A=$MP/apps/opentakserver; mkdir -p "$A/images"; chmod 0755 "$MP/apps" "$A" "$A/images"
	for f in "$TMP"/img/*.tar; do install -m 0644 -o 0 -g 0 "$f" "$A/images/$(basename "$f")"; done
	install -m 0644 -o 0 -g 0 "$TMP/list" "$A/images/manifest.sha256"
	install -m 0644 -o 0 -g 0 "$TMP/golden" "$A/ots.manifest"
	sync
	free=$(df -Pk "$MP" | awk 'NR==2{print $4}')
	[ $(( free * 1024 )) -ge $(( I + M + 2048 * MIB )) ] || die "P6_IMAGES: p6 has $((free / 1024)) MiB free after placing, needs images.size + largest tar + 2048 MiB"
	umount "$MP"; rmdir "$MP"; MP=""
else
	mkfs.ext4 -q -F -b 4096 -L batdata "${LO}p6"
fi
sync; losetup -d "$LO"; LO=""
mv -f "$OUTP" "$OUT"; OUTP=""
gzip -1 -kf "$OUT"
say "image $OUT: payload $ver, $TRUST"
if [ -n "$P6I" ]; then
	if [ "$bench" = 1 ]; then echo "P6: $NIMG images preloaded, verified against payload-images/opentakserver/images.sha256 (bench: test root T, public — not an authenticity check)"
	else echo "P6: $NIMG images preloaded, verified against payload-images/opentakserver/images.sha256 (signed with the image); OTS needs a Pi 4 with 8 GB and a card >= 32 GB"; fi
fi
echo "BUILD-AB-IMAGE DONE"
