#!/bin/bash
# scripts/dv/test-owner-reset-255.sh — offline (no node): the judge of the daily-validation unit reset-refuse-255
# (scripts/dv/owner-reset-255.sh or_judge_refuse) with good AND bad cases. The lines it is fed have the shape the real
# tool and node print (captured on 47ee, 2026-12-06: `RESULT reset code=3 ...` on a claimed node, code 22 on an
# unclaimed one). Fewer checks than expected = FAIL (a run that checks nothing never passes).
set -u
H=$(cd "$(dirname "$0")/../.." && pwd); ROOT=${ROOT:-$H}
pass=0; fail=0; EXPECT=25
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

# --- tier B's judges (chk_reset_owner_255): or_judge_code, or_judge_wait, or_judge_r3 --------------------------
declare -F or_judge_code >/dev/null && declare -F or_judge_wait >/dev/null && declare -F or_judge_r3 >/dev/null ||
	{ echo "FAIL the tier-B judges are not found"; exit 1; }
# wantl <name> <PASS count> <FAIL ERE or -> <the judge's output>
wantl(){ local name=$1 np=$2 fre=$3 o=$4 p f; p=$(grep -c '^PASS' <<< "$o"); f=$(grep -c '^FAIL' <<< "$o")
	if [ "$fre" = - ]; then [ "$f" = 0 ] && [ "$p" = "$np" ] && ok "$name: $p PASS, no FAIL" || no "$name: want $np PASS and no FAIL, got $p / $f: $(tr '\n' '|' <<< "$o")"
	else grep -qE "^FAIL .*($fre)" <<< "$o" && ok "$name: FAIL ($fre)" || no "$name: no FAIL matching ($fre): $(tr '\n' '|' <<< "$o")"; fi; }
wantl "an accepted owner reset" 1 - "$(or_judge_code reset "the owner's reset" 'RESULT reset code=0')"
wantl "a refused owner reset" 0 'was refused \(code 11\)' "$(or_judge_code reset "the owner's reset" 'RESULT reset code=11 reason=4')"
wantl "an accepted claim" 1 - "$(or_judge_code claim.verify "the claim" 'RESULT claim.verify code=0 tag=ab adv=cd pw=ef')"
wantl "an unanswered claim" 0 'no answer to claim.verify' "$(or_judge_code claim.verify "the claim" 'CONN-CLOSED')"
wantl "a wait that ended where it should" 1 - "$(or_judge_wait "the node comes back valid" 'valid after 65s' 0)"
wantl "a wait that timed out" 0 'the node comes back valid' "$(or_judge_wait "the node comes back valid" 'factory-pending after 180s (wanted valid)' 1)"
# or_judge_r3 <verdict> <state> <log/ ages> <how many before> <factory-reset.log before> <... after> <this boot's
# lines>. The ages are what the node prints: "uptime=<s>" and one "age=<s> <name>" per file. A name that is back is
# no evidence (the node rewrites boot-reasons.log under the same name within a minute), so the judge reads age:
# nothing in log/ may be older than this boot. These numbers are 47ee's own from 2026-12-05.
V='f1 after 65s'; ST='state=unclaimed gen=0 owners=0'
AG='uptime=96
age=76 boot-reasons.log
age=69 factory-reset.log
age=41 ota-trace.log'
AGOLD="$AG
age=1104 join.log"
FRB='2026-12-05T21:11:56Z 4d7bfbed factory-reset kind=owner'
FRA='2026-12-05T21:28:27Z 30fabfe2 factory-reset kind=owner'
LG='factory reset finished: the node has no owner and can be claimed once stage 2 opens it'
wantl "the finisher's result" 5 - "$(or_judge_r3 "$V" "$ST" "$AG" 5 "$FRB" "$FRA" "$LG")"
wantl "never reached f1" 0 'did not reach f1' "$(or_judge_r3 'factory-pending after 180s (wanted f1)' "$ST" "$AG" 5 "$FRB" "$FRA" "$LG")"
wantl "an owner left in the record" 0 'still has an owner' "$(or_judge_r3 "$V" 'state=claimed gen=8 owners=1' "$AG" 5 "$FRB" "$FRA" "$LG")"
wantl "a file older than this boot is still in log/" 0 'from before the reset' "$(or_judge_r3 "$V" "$ST" "$AGOLD" 5 "$FRB" "$FRA" "$LG")"
wantl "log/ could not be read at all" 0 'could not be read' "$(or_judge_r3 "$V" "$ST" '' 5 "$FRB" "$FRA" "$LG")"
wantl "factory-reset.log not written" 0 "factory-reset.log's last line is" "$(or_judge_r3 "$V" "$ST" "$AG" 5 "$FRB" '' "$LG")"
wantl "factory-reset.log's line is the old one" 0 'did not change' "$(or_judge_r3 "$V" "$ST" "$AG" 5 "$FRB" "$FRB" "$LG")"
wantl "the finish was never logged" 0 "the helper's lines of this boot" "$(or_judge_r3 "$V" "$ST" "$AG" 5 "$FRB" "$FRA" '')"

echo "test-owner-reset-255: pass=$pass fail=$fail (expected $EXPECT checks)"
[ "$fail" = 0 ] && [ "$pass" = "$EXPECT" ]
