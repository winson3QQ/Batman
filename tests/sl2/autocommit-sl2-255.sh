#!/bin/bash
# tests/sl2/autocommit-sl2-255.sh — batman-autocommit's #255 health rule (SL-2 §6.1; r9 A m9 / B 7; trace §8): on an
# image with batconverge (/rom or /etc) a trial is healthy only when S11 verified this boot's wireless
# (RUNDIR/wireless-verified "<this boot_id> ...") and the settled verdict is not f5 — whatever NEED_MESH says (a node
# that needs no mesh must still not commit an image whose S11 failed: the trial reverts at the deadline). A v1.6
# image (no batconverge) is not affected. `sl2_health` is extracted from the real file and run with its fixed paths
# pointed into a temp tree. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
A=${AUTOCOMMIT:-$R/feed/batman-provision/files/usr/bin/batman-autocommit}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -m 700 "$T/rd"; mkdir -p "$T/rom/etc/init.d" "$T/etc/init.d"
fn=$(sed -n '/^sl2_health(){/,/^}/p' "$A")
[ -n "$fn" ] || { echo "FAIL sl2_health not found in $A"; exit 1; }
fn=$(printf '%s\n' "$fn" | sed -e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" -e "s# /etc/init.d/batconverge# $T/etc/init.d/batconverge#g")
BID=$(cat /proc/sys/kernel/random/boot_id)
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
h(){ # <verdict|-> <verified|->
	rm -f "$T/rd/verdict" "$T/rd/wireless-verified"
	[ "$1" = - ] || printf '%b' "$1" > "$T/rd/verdict"
	[ "$2" = - ] || printf '%b' "$2" > "$T/rd/wireless-verified"
	RUNDIR=$T/rd bash -c "RUNDIR=$T/rd; $fn
sl2_health >/dev/null" && echo healthy || echo unhealthy
}
where(){ rm -f "$T/rom/etc/init.d/batconverge" "$T/etc/init.d/batconverge"; case "$1" in rom) : > "$T/rom/etc/init.d/batconverge" ;; etc) : > "$T/etc/init.d/batconverge" ;; esac; }
where rom
ck "valid + verified"                  "$(h "v1 $BID valid\n" "$BID aa\n")" healthy
ck "factory-pending + verified"        "$(h "v1 $BID factory-pending\n" "$BID aa\n")" healthy
ck "valid, no wireless-verified"       "$(h "v1 $BID valid\n" -)" unhealthy
ck "valid, verified another boot"      "$(h "v1 $BID valid\n" "other aa\n")" unhealthy
ck "f5 internal + verified (locked plan)" "$(h "v1 $BID f5 internal\n" "$BID aa\n")" unhealthy
ck "no verdict"                        "$(h - "$BID aa\n")" unhealthy
ck "verdict another boot"              "$(h "v1 other valid\n" "$BID aa\n")" unhealthy
where etc
ck "batconverge only in /etc: rule applies" "$(h "v1 $BID valid\n" -)" unhealthy
where none
ck "v1.6 image (no batconverge): not affected" "$(h - -)" healthy
echo "autocommit-sl2-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
