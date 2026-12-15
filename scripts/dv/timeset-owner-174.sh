#!/bin/bash
# scripts/dv/timeset-owner-174.sh <node> — #174 T6 / T10 / T16 on a real file node, through the helper socket with the
# bench provclient (`time-set` op), the owner key made in WSL. Base state: an UNCLAIMED file node (its claim secret on
# the card); the node is left unclaimed (factory reset by this run's owner), which is where it started.
#   T6  refusals: unclaimed; a key that is not the owner's; no owner-op at all; a time before the image's BUILD
#   T16 the same signed envelope sent twice: the second is refused (the nonce is spent)
#   T10 the node's clock is moved +1 h between op/nonce and the send: the applied time is the stated one + the real
#       wait, not + 1 h (the helper measures "since the nonce" on the monotonic clock)
# Positive control in the same run: the owner's time-set is accepted (applied=true).
# Reuses scripts/dv/owner-reset-255.sh (or_* functions) and the provclient tools in DV_PROV_TOOLS / DV_PROV_TOOLS_WSL,
# which must know `time-set` (feat/174-rtc 18c5af59 or later). Prints PASS / FAIL lines; exit 0 only when all passed.
# First run: 47ee build 11, 2026-12-11.
set -u
n=${1:?node}
# shellcheck source=scripts/dv/owner-reset-255.sh
. "$(dirname "${BASH_SOURCE[0]}")/owner-reset-255.sh"
P=0; F=0
pass(){ echo "PASS $*"; P=$((P+1)); }
fail(){ echo "FAIL $*"; F=$((F+1)); }
code_of(){ sed -n "s/^RESULT $1 code=\([0-9]*\).*/\1/p" <<< "$2" | head -1; }
nodenow(){ or_ssh "$n" 10 'date +%s'; }

s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; exit 1; }
grep -q time-set "$OR_TOOLS/provclient-arm64" || { echo "FAIL the bench provclient has no time-set op: rebuild the tools"; exit 1; }
p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; exit 1 ;; esac
OR_PCD=${p% *}; kd=${p#* }
# no `$` may reach wsl.exe (it drops one on the way in): every path is spelled out here
for k in owner enc other; do
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/$k.pem' > '$kd/$k.pub'" >/dev/null 2>&1
done
ow=$(or_wsl cat "$kd/owner.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc.pub" | tr -d '\r'); ot=$(or_wsl cat "$kd/other.pub" | tr -d '\r')
case "$ow:$en:$ot" in [0-9a-f]*:[0-9a-f]*:[0-9a-f]*) ;; *) echo "FAIL no keys for this run"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1 ;; esac

st=$(or_state "$n" "$OR_PCD" "$kd/owner.pem")
case "$st" in *"state=unclaimed"*) pass "base state: unclaimed ($st)" ;; *"state=member"*|*"state=claimed"*) echo "SKIP-REASON: needs an unclaimed file node; $n reads [$st] (claimed; its owner is not checked — not taken over)"; or_unprep "$n" "$OR_PCD" "$kd"; exit 3 ;; *) echo "FAIL needs an unclaimed node: [$st]"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1 ;; esac

# T6a unclaimed: no owner, so no owner-op can verify
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 5); c=$(code_of time.set "$o")
[ -n "$c" ] && [ "$c" != 0 ] && pass "T6 unclaimed node refuses time.set (code $c)" || fail "T6 unclaimed: [$(tr '\n' '|' <<< "$o")]"

o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" claim "$ow" "$en")
grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the claim: [$(tr '\n' '|' <<< "$o" | cut -c1-200)]"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1; }
v=$(or_wait "$n" valid "$OR_BOOTWAIT") || { echo "FAIL the node did not come back valid after the claim: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back after the claim"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
pass "claimed by this run's owner ($v)"

# positive control: the owner, 5 s ahead -> applied
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 5); c=$(code_of time.set "$o")
case "$c:$o" in 0:*"applied=true"*) pass "owner's time.set accepted: $(grep '^RESULT time.set' <<< "$o")" ;; *) fail "owner's time.set: [$(tr '\n' '|' <<< "$o")]" ;; esac
# T6b a key that is not the owner's (the signer signs with other.pem; the request names the owner's pub)
o=$(or_pc "$n" "$OR_PCD" "$kd/other.pem" time-set "$ow" 5); c=$(code_of time.set "$o")
[ -n "$c" ] && [ "$c" != 0 ] && pass "T6 a key that is not the owner's is refused (code $c)" || fail "T6 other key: [$(tr '\n' '|' <<< "$o")]"
# T6c no owner-op at all (the bare verb)
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" verb time.set); c=$(code_of time.set "$o")
[ -n "$c" ] && [ "$c" != 0 ] && pass "T6 time.set without an owner-op is refused (code $c)" || fail "T6 bare verb: [$(tr '\n' '|' <<< "$o")]"
# T6d a time before the image's build day (10 years back)
b0=$(nodenow)
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" -315360000); c=$(code_of time.set "$o"); b1=$(nodenow)
{ [ -n "$c" ] && [ "$c" != 0 ] && [ $((b1 - b0)) -ge 0 ] && [ $((b1 - b0)) -lt 120 ]; } && pass "T6 a time before BUILD is refused (code $c), clock unchanged" || fail "T6 before BUILD: code [$c] clock $b0 -> $b1"
# T16 replay of the same signed envelope
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 3 replay)
c1=$(code_of time.set "$o"); c2=$(code_of 'time.set(replay)' "$o")
[ "$c1" = 0 ] && [ -n "$c2" ] && [ "$c2" != 0 ] && pass "T16 first send accepted, the replay refused (code $c2)" || fail "T16: first [$c1] replay [$c2]: [$(tr '\n' '|' <<< "$o")]"
# T10 the clock jumps +1 h between op/nonce and the send. provclient stamps the NODE's clock (stated = node now), so
# the judge is relative to the node: the helper adds the time since the nonce. Measured on the monotonic clock that is
# ~15 s, so applied = the pre-jump time + 15 s: delta_ms ~ -3600000 and the node's offset to this host is what it was
# before. Measured on the wall clock it would be ~3615 s: applied = the jumped clock, delta ~ 0, the node stays +1 h.
off0=$(( $(nodenow) - $(date +%s) ))
jf=$(mktemp)   # a host file (not $kd: that is a WSL path)
( sleep 6; or_ssh "$n" 10 'date -s @$(( $(date +%s) + 3600 )) >/dev/null; echo jumped' ) > "$jf" 2>&1 &
jp=$!
# or_pc pastes its directory argument into the remote command line, so the pause rides in front of it
o=$(or_pc "$n" "PROVCLIENT_TS_PAUSE=15 $OR_PCD" "$kd/owner.pem" time-set "$ow" 0)
wait $jp; j=$(cat "$jf" 2>/dev/null); rm -f "$jf"
off1=$(( $(nodenow) - $(date +%s) )); c=$(code_of time.set "$o")
dm=$(sed -n 's/.* delta_ms=\(-\{0,1\}[0-9]*\).*/\1/p' <<< "$o" | head -1)
dd=$((off1 - off0)); [ "$dd" -lt 0 ] && dd=$((-dd))
{ [ "$c" = 0 ] && [ "$j" = jumped ] && [ -n "$dm" ] && [ "$dm" -le -3595000 ] && [ "$dm" -ge -3605000 ] && [ "$dd" -le 3 ]; } \
	&& pass "T10 a +1 h jump between nonce and send: delta_ms=$dm, the node's offset to the host ${off0}s -> ${off1}s (monotonic)" \
	|| fail "T10: code [$c] jump [$j] delta_ms [$dm] offset ${off0}s -> ${off1}s: [$(tr '\n' '|' <<< "$o")]"
[ "$dd" -gt 3 ] && or_ssh "$n" 10 "date -s @\$(( \$(date +%s) - $off1 + $off0 )) >/dev/null"   # a failed T10 leaves the clock +1 h

# put it back: the owner resets the node -> unclaimed
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" reset)
grep -q '^RESULT reset code=0' <<< "$o" || { echo "FAIL the reset: [$(tr '\n' '|' <<< "$o")]"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
v=$(or_wait "$n" f1 "$OR_BOOTWAIT") && pass "left unclaimed ($v)" || { fail "not back to f1: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
OR_PCD=$(or_node_tool "$n" "$s") && or_unprep "$n" "$OR_PCD" "$kd"
echo "== timeset-owner-174 PASS=$P FAIL=$F"
[ "$F" = 0 ]
