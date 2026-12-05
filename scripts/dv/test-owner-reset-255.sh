#!/bin/bash
# scripts/dv/test-owner-reset-255.sh — offline (no node): the judge of the daily-validation unit reset-refuse-255
# (scripts/dv/owner-reset-255.sh or_judge_refuse) with good AND bad cases. The lines it is fed have the shape the real
# tool and node print (captured on 47ee, 2026-12-06: `RESULT reset code=3 ...` on a claimed node, code 22 on an
# unclaimed one). Fewer checks than expected = FAIL (a run that checks nothing never passes).
set -u
H=$(cd "$(dirname "$0")/../.." && pwd); ROOT=${ROOT:-$H}
pass=0; fail=0; EXPECT=12
ok(){ echo "ok   $*"; pass=$((pass + 1)); }; no(){ echo "FAIL $*"; fail=$((fail + 1)); }
# shellcheck source=scripts/dv/owner-reset-255.sh
. "$ROOT/scripts/dv/owner-reset-255.sh" || { echo "FAIL cannot source owner-reset-255.sh"; exit 1; }
declare -F or_judge_refuse >/dev/null || { echo "FAIL or_judge_refuse not found"; exit 1; }
B='boot=11111111-aaaa verdict=11111111-aaaa,valid commits=0 pending=0 info:[state=claimed gen=7 owners=1]'
R3='RESULT reset code=3 '
# want <name> <PASS count> <FAIL ERE or -> <reset output> <before> <after>
want(){ local name=$1 np=$2 fre=$3 o; o=$(or_judge_refuse "$4" "$5" "$6")
	local p f; p=$(grep -c '^PASS' <<< "$o"); f=$(grep -c '^FAIL' <<< "$o")
	if [ "$fre" = - ]; then [ "$f" = 0 ] && [ "$p" = "$np" ] && ok "$name: $p PASS, no FAIL" || no "$name: want $np PASS and no FAIL, got $p / $f: $(tr '\n' '|' <<< "$o")"
	else grep -qE "^FAIL .*($fre)" <<< "$o" && ok "$name: FAIL ($fre)" || no "$name: no FAIL matching ($fre): $(tr '\n' '|' <<< "$o")"; fi; }

# good: refused, nothing moved (claimed: code 3; unclaimed: code 22)
want "refused on a claimed node" 6 - "$R3" "$B" "$B"
U='boot=22222222-bbbb verdict=22222222-bbbb,f1 commits=0 pending=0 info:[state=unclaimed gen=0 owners=0]'
want "refused on an unclaimed node" 6 - 'RESULT reset code=22 ' "$U" "$U"
# bad: accepted
want "accepted" 0 'ACCEPTED' 'RESULT reset code=0 state=unclaimed' "$B" "$B"
# bad: refused, but the node moved anyway — each field alone
want "rebooted afterwards" 0 'boot changed' "$R3" "$B" "${B/boot=11111111-aaaa /boot=33333333-cccc }"
want "verdict changed" 0 'verdict changed' "$R3" "$B" "${B/,valid/,factory-pending}"
want "a commit line appeared" 0 'commits changed' "$R3" "$B" "${B/commits=0/commits=1}"
want "the pending flag appeared" 0 'pending changed' "$R3" "$B" "${B/pending=0/pending=1}"
want "the record changed" 0 'the record changed' "$R3" "$B" "${B/state=claimed gen=7 owners=1/state=unclaimed gen=8 owners=0}"
# bad: nothing to judge
want "no answer" 0 'no answer to the reset' 'CONN-CLOSED' "$B" "$B"
want "empty output" 0 'no answer to the reset' '' "$B" "$B"
want "a tool without the op" 0 'does not know reset' 'provclient: unknown op reset' "$B" "$B"
want "the state before was not read" 0 'before the request was not read' "$R3" 'boot= verdict= commits= pending= info:[none]' "$B"

echo "test-owner-reset-255: pass=$pass fail=$fail (expected $EXPECT checks)"
[ "$fail" = 0 ] && [ "$pass" = "$EXPECT" ]
