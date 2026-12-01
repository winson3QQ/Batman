#!/bin/bash
# tests/sl2/joinwatch-sl2-255.sh — joinwatch's automatic-reboot rule after the SL-2 re-freeze (design §6.1 "恢復",
# r10 §3; trace §8). A node that cannot come up because of the S11 wireless step is brought back by ONE bounded
# automatic reboot (the existing AUTOREBOOT ledger and its caps are unchanged):
#   - RUNDIR/closed for this boot (a deliberate close: revoke / radio silence) -> never a reboot
#   - f5 internal (S11 failed) -> a reboot can help, whatever the radio looks like, decided at the first check
#   - valid, radio enabled (RDIS=0), and wireless-verified missing / another boot's / its hash != /etc/config/wireless
#     (the gate refused the radio) -> a reboot can help (S11 rewrites from R)
#   - any other locked verdict (pending, f1, f5 other) -> no (locked on purpose)
#   - batconverge in /rom or /etc marks a #255 image (an overlay deletion does not turn the rule off)
# The real joinwatch functions with their fixed paths pointed into a temp tree. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
JW=${JOINWATCH:-$R/feed/batman-provision/files/usr/bin/joinwatch}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -m 700 "$T/rd"; mkdir -p "$T/rom/etc/init.d" "$T/etc/init.d" "$T/etc/config"
BID=$(cat /proc/sys/kernel/random/boot_id)
awk '/^case "\$1" in/{exit} {print}' "$JW" | sed -e "s#^RUNDIR=.*#RUNDIR=$T/rd#" \
	-e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" \
	-e "s# /etc/init.d/batconverge# $T/etc/init.d/batconverge#g" \
	-e "s# /etc/config/wireless# $T/etc/config/wireless#g" > "$T/jw.sh"
grep -q '^reboot_helps()' "$T/jw.sh" || { echo "FAIL reboot_helps not found in $JW"; exit 1; }
if ! grep -q "$T/rom/etc/init.d/batconverge" "$T/jw.sh"; then echo "FAIL joinwatch does not look at /rom for batconverge"; exit 1; fi
printf 'config wifi-device radio1\n' > "$T/etc/config/wireless"
H=$(sha256sum "$T/etc/config/wireless" | cut -d' ' -f1)
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
# helps <verdict line|-> <verified line|-> <closed|-> <RDIS> [radio state: lone|stuck]
helps(){
	rm -f "$T/rd/verdict" "$T/rd/wireless-verified" "$T/rd/closed"
	[ "$1" = - ] || printf '%b' "$1" > "$T/rd/verdict"
	[ "$2" = - ] || printf '%b' "$2" > "$T/rd/wireless-verified"
	[ "$3" = - ] || printf '%b' "$3" > "$T/rd/closed"
	local st="GUARD=none KEY=SET M11=1 PLINK=0 STA=0 RUP=up RTYPE='mesh point'"   # a lone node: today, no reboot
	[ "${5:-lone}" = stuck ] && st="GUARD=none KEY=SET M11=1 PLINK=0 STA=0 RUP=down RTYPE=none"
	PATH="/usr/bin:/bin" bash -c ". '$T/jw.sh' >/dev/null 2>&1; RUNDIR=$T/rd; $st RDIS=$4; reboot_helps" && echo yes || echo no
}
OKV="$BID $H\n"
where(){ rm -f "$T/rom/etc/init.d/batconverge" "$T/etc/init.d/batconverge"; case "$1" in rom) : > "$T/rom/etc/init.d/batconverge" ;; etc) : > "$T/etc/init.d/batconverge" ;; esac; }
where rom
ck "valid, verified, lone node: no (today's rule)"      "$(helps "v1 $BID valid\n" "$OKV" - 0)" no
ck "valid, verified, radio stuck down: yes (today's rule)" "$(helps "v1 $BID valid\n" "$OKV" - 0 stuck)" yes
ck "valid, no wireless-verified, RDIS=0: yes"            "$(helps "v1 $BID valid\n" - - 0)" yes
ck "valid, verified for another boot: yes"               "$(helps "v1 $BID valid\n" "other $H\n" - 0)" yes
ck "valid, wireless changed since verify: yes"           "$(helps "v1 $BID valid\n" "$BID 0000\n" - 0)" yes
ck "valid, no wireless-verified, RDIS=1 (EMCON in R): no" "$(helps "v1 $BID valid\n" - - 1)" no
ck "valid, closed this boot: no"                         "$(helps "v1 $BID valid\n" - "$BID revoke\n" 0 stuck)" no
ck "f5 internal: yes, whatever the radio"                "$(helps "v1 $BID f5 internal\n" - - 1)" yes
ck "f5 internal but closed: no"                          "$(helps "v1 $BID f5 internal\n" - "$BID silence\n" 1)" no
ck "f5 broken: no"                                       "$(helps "v1 $BID f5 broken\n" - - 0 stuck)" no
ck "factory-pending: no"                                 "$(helps "v1 $BID factory-pending\n" - - 0 stuck)" no
ck "f1: no"                                              "$(helps "v1 $BID f1\n" - - 0 stuck)" no
where etc
ck "batconverge only in /etc, no verdict: locked (no)"   "$(helps - - - 0 stuck)" no
where rom
ck "batconverge only in /rom, no verdict: locked (no)"   "$(helps - - - 0 stuck)" no
where none
ck "pre-#255 (no batconverge, no verdict): today's rule" "$(helps - - - 0 stuck)" yes
# f5 internal is decided at the first check, not after t_reboot
if grep -q 'f5 internal' "$T/jw.sh"; then pass=$((pass+1)); else bad=$((bad+1)); echo "BAD  no early decision for f5 internal"; fi
echo "joinwatch-sl2-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
