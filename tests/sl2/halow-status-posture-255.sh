#!/bin/bash
# tests/sl2/halow-status-posture-255.sh <halow-status> — #255 SL-2 (#137 對照, #255 ①): on a #255 image halow-status
# reports the lock posture from converge's verdict for THIS boot and root's shadow field, not from the v1 lock-status
# marker; a pre-#255 image keeps the v1 wording. Runs the product under busybox ash, no root. Test-only edits of the
# copy: the batconverge markers, shadow, boot_id, lock-status and dev-open paths point into the test dir.
# Negative control: the halow-status before this change reads only lock-status -> the #255 cases FAIL.
# Zero cases run = FAIL.
set -u
HS=$(readlink -f "${1:?usage: $0 <halow-status>}")
command -v busybox >/dev/null || { echo "FAIL busybox missing"; echo "HALOW-STATUS-POSTURE cases=0 fails=1"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/run" "$T/st"
sed -e "s#/rom/etc/init.d/batconverge /etc/init.d/batconverge#$T/rom-bc $T/etc-bc#" \
    -e "s#^SHADOW=/etc/shadow; BOOTID_F=/proc/sys/kernel/random/boot_id#SHADOW=$T/shadow; BOOTID_F=$T/boot_id#" \
    -e "s#/opt/batdata/state/lock-status#$T/st/lock-status#g" -e "s#/etc/batman-dev-open#$T/dev-open#g" "$HS" > "$T/hs"
echo 11111111-2222-3333-4444-555555555555 > "$T/boot_id"; B=$(cat "$T/boot_id")
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
prov(){ RUNDIR="$T/run" busybox sh "$T/hs" 2>/dev/null | grep -i 'provision' | head -3; }
# want <desc> <ERE that must match the provision lines, or "" for none> [<ERE that must NOT match>]
want(){ local d=$1 w=$2 x=${3:-} got; got=$(prov)
	if [ -z "$w" ]; then [ -z "$got" ] && ok "$d -> no provision line" || no "$d: want no provision line, got [$got]"; return; fi
	if ! grep -Eq -- "$w" <<< "$got"; then no "$d: want /$w/, got [$got]"; return; fi
	if [ -n "$x" ] && grep -Eq -- "$x" <<< "$got"; then no "$d: must not match /$x/, got [$got]"; return; fi
	ok "$d"; }
sh_root(){ printf 'root:%s:20000:0:99999:7:::\nnobody:*:0:0:99999:7:::\n' "$1" > "$T/shadow"; }
verdict(){ printf 'v1 %s %s\n' "$1" "$2" > "$T/run/verdict"; }

# --- #255 image (batconverge in /rom)
: > "$T/rom-bc"; rm -f "$T/etc-bc" "$T/st/lock-status" "$T/dev-open"
sh_root '!'; verdict "$B" f1;                    want "#255 f1, root !" 'locked \(#255 f1\)' 'may get root'
verdict "$B" "f5 unreadable";                    want "#255 f5 unreadable" 'locked \(#255 f5 unreadable\)' 'may get root'
verdict "$B" factory-pending;                    want "#255 factory-pending" 'locked \(#255 factory-pending\)'
verdict "$B" valid;                              want "#255 valid" ''
sh_root ''; verdict "$B" f1;                     want "#255 root EMPTY password" 'EMPTY password'
sh_root '!'; verdict 99999999-0000-0000-0000-000000000000 f1; want "#255 verdict of another boot" 'no #255 verdict for this boot'
rm -f "$T/run/verdict";                          want "#255 no verdict file" 'no #255 verdict for this boot'
rm -f "$T/shadow"; verdict "$B" f1;              want "#255 shadow unreadable: no empty-password claim" 'locked \(#255 f1\)' 'EMPTY'
sh_root '!'; : > "$T/dev-open"; verdict "$B" f1; want "#255 + dev-open marker: still locked" 'locked \(#255 f1\)' 'DEV image'
echo LOCKED > "$T/st/lock-status"; sh_root ''; verdict "$B" f1; want "#255: v1 LOCKED marker does not hide an empty root" 'EMPTY password'
rm -f "$T/rom-bc" "$T/st/lock-status" "$T/dev-open"
: > "$T/etc-bc"; sh_root '!'; verdict "$B" f1;   want "#255 marker in /etc" 'locked \(#255 f1\)'
rm -f "$T/etc-bc"

# --- pre-#255 image: v1 wording unchanged
rm -f "$T/run/verdict"
want "pre-#255, no lock-status" 'NOT locked down'
echo LOCKED > "$T/st/lock-status";               want "pre-#255, LOCKED" ''
rm -f "$T/st/lock-status"; : > "$T/dev-open";    want "pre-#255, dev-open marker" 'DEV image'
echo "HALOW-STATUS-POSTURE cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
