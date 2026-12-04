#!/bin/bash
# tests/prov-p2/joinwatch-verdict-255.sh — N37 (trace §3 S-joinwatch; design-v7 §14 "joinwatch：F1、F5 時不重開"): a
# node whose #255 verdict is factory-pending, f1 or f5 is locked on purpose (no mesh secret, radio down); a reboot
# cannot fix that, so joinwatch's reboot_helps must say no whatever the radio looks like. valid / f7 (the trial's
# last way back) and a pre-#255 node (no verdict) keep today's rule. The real joinwatch functions, sourced with
# RUNDIR moved into a temp dir. Written before the code. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
JW=${JOINWATCH:-$R/feed/batman-provision/files/usr/bin/joinwatch}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -m 700 "$T/rd"
# the function definitions only (everything before the main loop), RUNDIR forced into $T
awk '/^case "\$1" in/{exit} {print}' "$JW" | sed "s#^RUNDIR=.*#RUNDIR=$T/rd#" > "$T/jw.sh"
grep -q '^reboot_helps()' "$T/jw.sh" || { echo "FAIL reboot_helps not found in $JW"; exit 1; }
BID=$(cat /proc/sys/kernel/random/boot_id)
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
# radio state that today counts as "a reboot can help" (stuck stack): key set, radio enabled, no guard, mesh11sd up
helps(){ # $1 = verdict file content or -
	rm -f "$T/rd/verdict"; [ "$1" = - ] || printf '%b' "$1" > "$T/rd/verdict"
	PATH="/usr/bin:/bin" bash -c ". '$T/jw.sh' >/dev/null 2>&1; RUNDIR=$T/rd; GUARD=none KEY=SET RDIS=0 M11=1 PLINK=1 STA=0 RUP=up RTYPE='mesh point'; reboot_helps" && echo yes || echo no
}
ck "pre-#255 (no verdict): today's rule" "$(helps -)" yes
ck "valid" "$(helps "v1 $BID valid\n")" yes
ck "f7 (dropped with the v1.6 conversion, SL-2 2026-12-01): locked" "$(helps "v1 $BID f7\n")" no
ck "factory-pending" "$(helps "v1 $BID factory-pending\n")" no
ck "f1" "$(helps "v1 $BID f1\n")" no
ck "f5" "$(helps "v1 $BID f5 broken\n")" no
ck "f5 identity" "$(helps "v1 $BID f5 identity
")" no
# #255 chip backend §3.2: the one f5 a reboot can fix besides internal — the live identity was not readable
ck "f5 identity-lost: one bounded reboot can help" "$(helps "v1 $BID f5 identity-lost
")" yes
# SL-2 code review #1: no settled verdict on a #255 node = S11 did not finish: one reboot can help
ck "another boot's f1 (stale): S11 did not finish this boot -> yes" "$(helps "v1 other f1\n")" yes
ck "malformed verdict: yes" "$(helps "garbage\n")" yes
echo "joinwatch-verdict-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
