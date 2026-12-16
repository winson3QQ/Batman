#!/bin/bash
# tests/405/bootinfo-405.sh <feed/batman-provision/files> <batman-provhelper> [<go>] — #405 T15 (trace 405-trace.md rows
# C5, C6, S12, D3; design 405-signed-boot-design-v3.md §6a "batman-slot bootinfo 的 stdout"): the real batman-slot
# `bootinfo` on a new-format card, in every slot state that can be built offline, fed to the helper's parseBootinfo.
#
# The contract (§6a): field names and format unchanged — verified=, bad=, bootcfg=<64 hex>, --; bootcfg =
# sha256(outer CONFIG.TXT), 64 zeros when the outer does not mount; nothing after --; bad=1 means "this slot cannot
# be selected": a B, no BOOT.IMG, an outer that does not mount, more than one image name — and, read with the state
# rows S11 / S12 (§17 #15), an image of the wrong size or a CONFIG.TXT that is not the one line. rc 0 in every state.
#
# Shell side: rc 0, output ends with "--" and nothing after it. Go side (feed/batman-prov/src/node/bootinfo405_test.go,
# -tags test405, reads $BI_DIR): parseBootinfo accepts it, bad / bootcfg / verified as expected, Distroconfig empty.
# Written before the code: on main bootinfo needs distroconfig.txt on the outer and refuses (rc 18) on every slot.
# Zero states recorded = FAIL.
set -u
GOBIN=${3:-${GO:-go}}
. "$(dirname "$0")/lib-card.sh"
command -v "$GOBIN" >/dev/null || { echo "FAIL $GOBIN missing"; exit 1; }
D=$T/bi; mkdir -p "$D"; n=0
# rec <name> <slot> <want bad> <want bootcfg> [<want verified>]: run bootinfo, keep the output and the expectation
rec(){ run bootinfo "$2"; n=$((n + 1))
	cp "$T/out" "$D/$1.out"; echo "$RC" > "$D/$1.rc"; echo "bad=$3 bootcfg=$4 verified=${5:--}" > "$D/$1.want"
	cases=$((cases + 1))
	if [ "$RC" = 0 ] && [ "$(tail -n 1 "$T/out")" = "--" ]; then ok "$1: bootinfo $2 rc 0, nothing after --"
	else no "$1: bootinfo $2 rc=$RC, last line [$(tail -n 1 "$T/out")] err=[$(tail -2 "$T/err" | tr '\n' '|')]"; fi; }
bw(){ mount -t vfat "${LOOP}p3" "$T/p3m" && "$@"; local r=$?; sync; umount "$T/p3m"; return $r; }

reset; rec A-running A 0 "$KEY8"
reset; rec S1-usable B 0 "$KEY8"
reset; V="$(printf x | sha256sum | cut -d' ' -f1) $BID"; bw sh -c "echo '$V' > '$T/p3m/BATMAN-VERIFIED'"
rec S1-verified B 0 "$KEY8" "$V"
reset; bw sh -c "echo write > '$T/p3m/BATMAN-BAD'"; rec S4-IHB B 1 "$KEY8"
reset; bw sh -c "mv '$T/p3m/BOOT.IMG' '$T/p3m/BOOTOFF.IMG' && echo below-floor > '$T/p3m/BATMAN-BAD'"
dd if=/dev/zero of="${LOOP}p4" bs=64k count=1 conv=fsync status=none; rec S2-disabled B 1 "$KEY8"
reset; bw mv "$T/p3m/BOOT.IMG" "$T/p3m/BOOTOFF.IMG"; rec S5-renamed-only B 1 "$KEY8"
reset; dd if=/dev/zero of="${LOOP}p4" bs=64k count=1 conv=fsync status=none; rec S7-root-unusable B 0 "$KEY8"
reset; $FE "${LOOP}p3" dup BOOT.IMG BOOTOFF.IMG >/dev/null; rec S9-two-names B 1 "$KEY8"
reset; $FE "${LOOP}p3" drop BOOT.IMG >/dev/null; rec S10-no-name B 1 "$KEY8"
reset; $FE "${LOOP}p3" zerosize BOOT.IMG >/dev/null; rec S11-zero-size B 1 "$KEY8"
reset; bw sh -c "printf 'boot_ramdisk=1\n#x\n' > '$T/p3m/CONFIG.TXT'"
rec S12-config-other B 1 "$(printf 'boot_ramdisk=1\n#x\n' | sha256sum | cut -d' ' -f1)"
reset; dd if=/dev/zero of="${LOOP}p3" bs=512 count=1 conv=fsync status=none; rec S13-outer-unmountable B 1 "$ZEROS"

[ "$n" -gt 0 ] || { no "no state recorded"; }
# Go side: every recorded state through parseBootinfo
out=$(cd "$HERE/../../feed/batman-prov/src" && BI_DIR=$D "$GOBIN" test -tags test405 -count=1 -v -run '^TestBootinfoReal405$' ./node 2>&1)
for f in "$D"/*.want; do s=$(basename "$f" .want); cases=$((cases + 1))
	if grep -q -- "--- PASS: TestBootinfoReal405/$s " <<< "$out"; then ok "Go parseBootinfo $s"
	elif grep -q -- "--- FAIL: TestBootinfoReal405/$s " <<< "$out"; then no "Go parseBootinfo $s: $(awk -v r="=== RUN   TestBootinfoReal405/$s" '$0==r{f=1;next} /^=== RUN/{f=0} f && /_test.go:/' <<< "$out" | head -2 | sed 's/^ *//' | tr '\n' ' ')"
	else no "Go parseBootinfo $s did not run: $(grep -m2 -E 'undefined|cannot|FAIL|error' <<< "$out" | tr '\n' ' ')"; fi
done
echo "405-BOOTINFO cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
