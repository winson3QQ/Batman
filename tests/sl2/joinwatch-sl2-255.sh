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
	-e "s# /etc/config/wireless# $T/etc/config/wireless#g" -e "s#/tmp/.uci/wireless#$T/tmp/.uci/wireless#g" > "$T/jw.sh"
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
# #255 chip backend (docs/design/255-chip-backend.md §3.2): the live identity could not be read (a chip that did not
# answer) is a device that failed, like f5 internal: one bounded reboot can help. A different identity cannot.
ck "f5 identity-lost: yes, whatever the radio"           "$(helps "v1 $BID f5 identity-lost
" - - 1)" yes
ck "f5 identity-lost but closed: no"                     "$(helps "v1 $BID f5 identity-lost
" - "$BID silence
" 1)" no
ck "f5 identity (another chip / another card): no"       "$(helps "v1 $BID f5 identity
" - - 0 stuck)" no
ck "f5 broken: no"                                       "$(helps "v1 $BID f5 broken\n" - - 0 stuck)" no
ck "factory-pending: no"                                 "$(helps "v1 $BID factory-pending\n" - - 0 stuck)" no
ck "f1: no"                                              "$(helps "v1 $BID f1\n" - - 0 stuck)" no
# code review #1: a #255 node without this boot's verdict = S11 did not finish: one reboot can help
where etc
ck "batconverge only in /etc, no verdict: yes"           "$(helps - - - 1)" yes
where rom
ck "batconverge only in /rom, no verdict: yes"           "$(helps - - - 1)" yes
ck "another boot's verdict: yes"                         "$(helps "v1 other valid\n" - - 1)" yes
ck "no verdict but closed this boot: no"                 "$(helps - - "$BID silence\n" 1)" no
# code review #6: a staged wireless delta > 0 bytes is what the gate refuses too
mkdir -p "$T/tmp/.uci"; echo x > "$T/tmp/.uci/wireless"
ck "valid, verified, staged wireless delta: yes"         "$(helps "v1 $BID valid\n" "$OKV" - 0)" yes
rm -f "$T/tmp/.uci/wireless"
where none
ck "pre-#255 (no batconverge, no verdict): today's rule" "$(helps - - - 0 stuck)" yes
# code review #8: when the reboot decision is taken — at the first check (t_short) when S11 did not get the node up
# (f5 internal, no verdict), after t_reboot otherwise
after(){ rm -f "$T/rd/verdict"; [ "$1" = - ] || printf '%b' "$1" > "$T/rd/verdict"
	PATH="/usr/bin:/bin" bash -c ". '$T/jw.sh' >/dev/null 2>&1; RUNDIR=$T/rd; T_SHORT=60; T_REBOOT=3600; jw_reboot_after"; }
where rom
ck "decide after: f5 internal"    "$(after "v1 $BID f5 internal\n")" 60
ck "decide after: no verdict"     "$(after -)" 60
ck "decide after: valid"          "$(after "v1 $BID valid\n")" 3600
ck "decide after: f5 identity-lost" "$(after "v1 $BID f5 identity-lost
")" 60
ck "decide after: f5 identity"    "$(after "v1 $BID f5 identity
")" 3600
# security review of PR 472: the reboot is taken only when its AUTOREBOOT line is really in join.log
rec(){ PATH="/usr/bin:/bin" bash -c ". '$T/jw.sh' >/dev/null 2>&1; LOG='$1'; jw_recorded '$BID'" && echo yes || echo no; }
: > "$T/jl"
ck "recorded: empty join.log"            "$(rec "$T/jl")" no
ck "recorded: no join.log at all"        "$(rec "$T/none")" no
echo "2026-12-04T00:00:00 boot=other up=75s AUTOREBOOT | not joined for 61s" >> "$T/jl"
ck "recorded: another boot's line"       "$(rec "$T/jl")" no
echo "2026-12-04T00:00:00 boot=$BID up=75s NOREBOOT | a reboot cannot fix: f5 identity" >> "$T/jl"
ck "recorded: this boot's NOREBOOT line" "$(rec "$T/jl")" no
echo "2026-12-04T00:00:00 boot=$BID up=75s SHORT | f5 identity-lost | radio=down AUTOREBOOT" >> "$T/jl"
ck "recorded: the word in a diagnosis line's tail" "$(rec "$T/jl")" no
echo "2026-12-04T00:00:00 boot=$BID up=75s AUTOREBOOT | not joined for 61s — one controlled reboot" >> "$T/jl"
ck "recorded: this boot's AUTOREBOOT line" "$(rec "$T/jl")" yes
echo "joinwatch-sl2-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
