#!/bin/bash
# 99zz-witness-255.sh [product-root] — Batman #255 design §9 (security re-review r3 A MAJOR, reproduced on a Pi 4):
# p6 prov-state field 3 (last_known_state) is #255 stage 2's witness of the state BEFORE this boot. 99zz runs at S10
# from 96's restore of p5, before #255 stage 1 has a verdict, so it never owns field 3: it rewrites the line with
# field 3 kept, and with no well-formed line it writes nothing (a line it created would be a witness made from p5).
#
# The prov-state block of the real 99zz-batman-prov-state runs in sh with a temp prov-state and a stub uci; the
# /opt/batdata mount test is the only line replaced. Cases:
#   claimed line, restore says unclaimed   -> field 3 stays claimed, field 4 = unclaimed, this boot, writer 99zz
#   unclaimed line, restore says claimed   -> field 3 stays unclaimed, field 4 = claimed
#   no prov-state                          -> none created
#   a malformed line (3 fields)            -> left as it is
# Applicability (#290: the harness lands first): a product without /etc/init.d/batconverge predates #255 PR 2 — not
# applicable. Nothing checked = FAIL.
set -u
ROOT=${1:-$(cd "$(dirname "$0")/../.." && pwd)}
F=$ROOT/feed/batman-provision/files
Z=$F/etc/uci-defaults/99zz-batman-prov-state
[ -f "$Z" ] || { echo "FAIL: no $Z"; exit 1; }
if [ ! -f "$F/etc/init.d/batconverge" ]; then
	echo "product predates #255 PR 2 (no etc/init.d/batconverge): 99zz witness test not applicable"
	exit 0
fi
blk=$(sed -n "/^if grep -q ' \/opt\/batdata ' \/proc\/mounts/,/^fi\$/p" "$Z")
[ -n "$blk" ] || { echo "FAIL: the prov-state block (if grep -q ' /opt/batdata ' /proc/mounts ... fi) not found in $Z"; exit 1; }
blk=$(printf '%s\n' "$blk" | sed "1s/.*/if true; then/")
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin"
printf '#!/bin/sh\nexit 1\n' > "$T/bin/uci"; chmod +x "$T/bin/uci"
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
# run <state> <unclaimed 0|1>: the block on $T/prov-state; prints the file (or NONE)
run(){ PATH=$T/bin:$PATH sh -c "ST=$T/prov-state; PLACEHOLDER=CHANGE-ME-NOW; boot=thisboot; state=$1; unclaimed=$2
log(){ :; }
$blk" >/dev/null 2>&1; if [ -f "$T/prov-state" ]; then tr '\n' '/' < "$T/prov-state"; else echo NONE; fi; }

printf '0ld helper claimed claimed - today\n' > "$T/prov-state"
ck "claimed witness, p5 restore says unclaimed: field 3 kept" "$(run unclaimed 1)" "thisboot 99zz claimed unclaimed - 0/"
printf '0ld helper unclaimed unclaimed - 0\n' > "$T/prov-state"
ck "unclaimed witness, p5 restore says claimed: field 3 kept" "$(run claimed 0 | cut -d' ' -f1-4)" "thisboot 99zz unclaimed claimed"
rm -f "$T/prov-state"
ck "no prov-state: none created" "$(run unclaimed 1)" "NONE"
printf 'a b c\n' > "$T/prov-state"
ck "malformed line: left as it is" "$(run unclaimed 1)" "a b c/"
echo "99zz-witness-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
