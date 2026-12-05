#!/bin/bash
# scripts/dv/test-owner-reset-255.sh — offline (no node): the judge of the daily-validation unit reset-refuse-255
# (scripts/dv/owner-reset-255.sh or_judge_refuse) with good AND bad cases. The lines it is fed have the shape the real
# tool and node print (captured on 47ee, 2026-12-06: `RESULT reset code=3 ...` on a claimed node, code 22 on an
# unclaimed one). Fewer checks than expected = FAIL (a run that checks nothing never passes).
set -u
H=$(cd "$(dirname "$0")/../.." && pwd); ROOT=${ROOT:-$H}
pass=0; fail=0; EXPECT=21
ok(){ echo "ok   $*"; pass=$((pass + 1)); }; no(){ echo "FAIL $*"; fail=$((fail + 1)); }
# shellcheck source=scripts/dv/owner-reset-255.sh
. "$ROOT/scripts/dv/owner-reset-255.sh" || { echo "FAIL cannot source owner-reset-255.sh"; exit 1; }
declare -F or_judge_refuse >/dev/null || { echo "FAIL or_judge_refuse not found"; exit 1; }
B='boot=11111111-aaaa verdict=11111111-aaaa,valid commits=0 info:[state=claimed gen=7 owners=1]'
R3='RESULT reset code=3 '
# want <name> <PASS count> <FAIL ERE or -> <reset output> <before> <after>
want(){ local name=$1 np=$2 fre=$3 o; o=$(or_judge_refuse "$4" "$5" "$6")
	local p f; p=$(grep -c '^PASS' <<< "$o"); f=$(grep -c '^FAIL' <<< "$o")
	if [ "$fre" = - ]; then [ "$f" = 0 ] && [ "$p" = "$np" ] && ok "$name: $p PASS, no FAIL" || no "$name: want $np PASS and no FAIL, got $p / $f: $(tr '\n' '|' <<< "$o")"
	else grep -qE "^FAIL .*($fre)" <<< "$o" && ok "$name: FAIL ($fre)" || no "$name: no FAIL matching ($fre): $(tr '\n' '|' <<< "$o")"; fi; }

# good: refused, nothing moved (claimed: code 3; unclaimed: code 22)
want "refused on a claimed node" 5 - "$R3" "$B" "$B"
U='boot=22222222-bbbb verdict=22222222-bbbb,f1 commits=0 info:[state=unclaimed gen=0 owners=0]'
want "refused on an unclaimed node" 5 - 'RESULT reset code=22 ' "$U" "$U"
# bad: accepted
want "accepted" 0 'ACCEPTED' 'RESULT reset code=0 state=unclaimed' "$B" "$B"
# bad: refused, but the node moved anyway — each field alone
want "rebooted afterwards" 0 'boot changed' "$R3" "$B" "${B/boot=11111111-aaaa /boot=33333333-cccc }"
want "verdict changed" 0 'verdict changed' "$R3" "$B" "${B/,valid/,factory-pending}"
want "a commit line appeared" 0 'commits changed' "$R3" "$B" "${B/commits=0/commits=1}"
want "the record changed" 0 'the record changed' "$R3" "$B" "${B/state=claimed gen=7 owners=1/state=unclaimed gen=8 owners=0}"
# bad: nothing to judge
want "no answer" 0 'no answer to the reset' 'CONN-CLOSED' "$B" "$B"
want "empty output" 0 'no answer to the reset' '' "$B" "$B"
want "a tool without the op" 0 'does not know reset' 'provclient: unknown op reset' "$B" "$B"
want "the state before was not read" 0 'before the request was not read' "$R3" 'boot= verdict= commits= info:[none]' "$B"

# --- tier B's judges (chk_reset_owner_255): or_judge_code and or_judge_r3 ---------------------------------------
declare -F or_judge_code >/dev/null && declare -F or_judge_r3 >/dev/null || { echo "FAIL the tier-B judges are not found"; exit 1; }
# wantl <name> <PASS count> <FAIL ERE or -> <the judge's output>
wantl(){ local name=$1 np=$2 fre=$3 o=$4 p f; p=$(grep -c '^PASS' <<< "$o"); f=$(grep -c '^FAIL' <<< "$o")
	if [ "$fre" = - ]; then [ "$f" = 0 ] && [ "$p" = "$np" ] && ok "$name: $p PASS, no FAIL" || no "$name: want $np PASS and no FAIL, got $p / $f: $(tr '\n' '|' <<< "$o")"
	else grep -qE "^FAIL .*($fre)" <<< "$o" && ok "$name: FAIL ($fre)" || no "$name: no FAIL matching ($fre): $(tr '\n' '|' <<< "$o")"; fi; }
wantl "an accepted owner reset" 1 - "$(or_judge_code reset "the owner's reset" 'RESULT reset code=0')"
wantl "a refused owner reset" 0 'was refused \(code 11\)' "$(or_judge_code reset "the owner's reset" 'RESULT reset code=11 reason=4')"
wantl "an accepted claim" 1 - "$(or_judge_code claim.verify "the claim" 'RESULT claim.verify code=0 tag=ab adv=cd pw=ef')"
wantl "an unanswered claim" 0 'no answer to claim.verify' "$(or_judge_code claim.verify "the claim" 'CONN-CLOSED')"
# or_judge_r3: the good case, then one bad case per assertion
V='f1 after 65s'; ST='state=unclaimed gen=0 owners=0'; L='factory-reset.log'
FR='2026-12-06T07:11:56Z 4d7bfbed factory-reset kind=owner'
LG='factory reset committed: the node has no owner
factory reset finished: the node has no owner'
wantl "the finisher's result" 5 - "$(or_judge_r3 "$V" "$ST" "$L" "$FR" "$LG")"
wantl "never reached f1" 0 'did not reach f1' "$(or_judge_r3 'factory-pending after 180s (wanted f1)' "$ST" "$L" "$FR" "$LG")"
wantl "an owner left in the record" 0 'still has an owner' "$(or_judge_r3 "$V" 'state=claimed gen=8 owners=1' "$L" "$FR" "$LG")"
wantl "p6 log/ not emptied" 0 'p6 log/ holds' "$(or_judge_r3 "$V" "$ST" 'factory-reset.log join.log' "$FR" "$LG")"
wantl "factory-reset.log not written" 0 "factory-reset.log's last line" "$(or_judge_r3 "$V" "$ST" "$L" '' "$LG")"
wantl "the finish was never logged" 0 "the helper's lines are" "$(or_judge_r3 "$V" "$ST" "$L" "$FR" 'factory reset committed: the node has no owner')"

echo "test-owner-reset-255: pass=$pass fail=$fail (expected $EXPECT checks)"
[ "$fail" = 0 ] && [ "$pass" = "$EXPECT" ]
