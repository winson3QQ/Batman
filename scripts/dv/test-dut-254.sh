#!/bin/bash
# scripts/dv/test-dut-254.sh — offline (no node, no plug): the cabled node under test can be 04 or 47 (the board that
# took 04's place), and each resolves to its OWN identity; a board with another MAC is still refused.
#   dut (bench-254.sh), the DUT lines + pr_p9's MAC check (prov-254.sh). (The bench-S0 tool, the v1.6 units and their
#   04-only checks that this also covered went with #255.)
# Every piece is extracted from the files under test (ROOT=<tree> tests another checkout): a piece not found = FAIL, and
# fewer checks than expected = FAIL (a run that checks nothing never passes).
set -u
unset DUT NODE PEER MAC   # the caller's environment must not steer the defaults under test
H=$(cd "$(dirname "$0")/../.." && pwd); ROOT=${ROOT:-$H}; D=$ROOT/scripts/dv
pass=0; fail=0; EXPECT=17
ok(){ echo "ok   $*"; pass=$((pass + 1)); }; no(){ echo "FAIL $*"; fail=$((fail + 1)); }
say(){ echo "say: $*"; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
M04=88:a2:9e:b5:6c:89; M47=d8:3a:dd:f8:47:ee; M02=d8:3a:dd:f8:45:d7
# the store: wsl.exe prints $T/nodes.txt (bench_ip reads the store through `wsl.exe ... cat <file>`)
wsl.exe(){ cat "$T/nodes.txt" 2>/dev/null; }
printf '%s\n' 'node=04 run=keep-a date=d ip=10.0.0.4 mac=m sn=s version=v' 'node=02 run=keep-b date=d ip=10.0.0.2 mac=m sn=s version=v' > "$T/nodes.txt"

# ---- dut (bench-254.sh)
if grep -q '^dut(){' "$D/bench-254.sh" 2>/dev/null; then
	. "$D/bench-254.sh"
	[ "$(DUT=47 dut mac) $(DUT=47 dut mdns) $(DUT=47 dut addr)" = "$M47 BCM2711-47ee.local 10.41.167.12" ] && ok "dut: 47 -> its own MAC / mDNS / address" || no "dut 47: [$(DUT=47 dut mac) $(DUT=47 dut mdns) $(DUT=47 dut addr)]"
	[ "$(unset DUT; dut mac) $(unset DUT; dut addr)" = "$M04 10.41.1.3" ] && ok "dut: unset -> 04 (unchanged default)" || no "dut default: [$(unset DUT; dut mac)]"
	for b in 02 48 '47;x' '47 ' x; do o=$(DUT=$b dut mac); r=$?; [ $r = 1 ] && [ -z "$o" ] && ok "dut: DUT=[$b] refused (rc 1, nothing printed)" || no "dut DUT=[$b]: rc $r [$o]"; done
	o=$(DUT=47 dut serial); [ $? = 1 ] && [ -z "$o" ] && ok "dut: unknown field refused" || no "dut unknown field: [$o]"
else no "dut not found in $D/bench-254.sh"; fi

# ---- prov-254.sh: DUT picks the node's MAC and address (store keep line first, then dut addr); anything else refused
dl=$(sed -n '/^DUT=\${DUT:-04}; DUTMAC=\$(dut mac)/,/^NODE=\${NODE:-\$(dut addr)}/p' "$D/prov-254.sh")
if [ "$(printf '%s\n' "$dl" | grep -c .)" = 3 ]; then
	p(){ (unset NODE PEER MAC; eval "$@"; eval "$dl"; echo "$NODE $MAC $PEER"); }
	r=$(p DUT=47); [ "$r" = "10.41.167.12 $M47 10.0.0.2" ] && ok "prov-254: DUT=47, no keep line for 47 -> 47's legacy address and MAC, 02 from the store" || no "prov-254 DUT=47 no line: [$r]"
	printf '%s\n' 'node=47 run=keep-c date=d ip=10.0.0.47 mac=m sn=s version=v' >> "$T/nodes.txt"
	r=$(p DUT=47); [ "$r" = "10.0.0.47 $M47 10.0.0.2" ] && ok "prov-254: DUT=47 -> its keep line's address, its MAC" || no "prov-254 DUT=47: [$r]"
	r=$(p); [ "$r" = "10.0.0.4 $M04 10.0.0.2" ] && ok "prov-254: no DUT -> 04's keep line and 04's MAC (unchanged)" || no "prov-254 default: [$r]"
	r=$(p DUT=47 MAC=$M04); [ "$r" = "10.0.0.47 $M04 10.0.0.2" ] && ok "prov-254: MAC= given still wins (the old override)" || no "prov-254 MAC override: [$r]"
	for b in 48 02 '47;x'; do r=$(p "DUT='$b'"); rc=$?; [ $rc = 2 ] && [[ "$r" == "FAIL DUT="* ]] && ok "prov-254: DUT=[$b] refused, exit 2" || no "prov-254 DUT=[$b]: rc $rc [$r]"; done
	unset -f p
else no "the DUT lines not found in $D/prov-254.sh"; fi

# ---- pr_p9 (the hand-run tools' precondition): a board with another MAC at NODE stops before anything else
eval "$(sed -n '/^field(){/p' "$D/prov-254.sh")"; eval "$(sed -n '/^pr_p9(){/,/^}/p' "$D/prov-254.sh")"
if type pr_p9 >/dev/null 2>&1 && type field >/dev/null 2>&1; then
	ST=x; NODE=10.0.0.47; REPO=$T; SSHO=""; PEERMAC=a8:dd:9f:4d:c7:60; : > "$T/q"; mkdir -p "$T/scripts/node"; : > "$T/scripts/node/ble-lib-254.sh"
	qr(){ echo "qr" >> "$T/q"; [ "$(wc -l < "$T/q")" = 1 ] && printf '%s\n' "$PST"; }; timeout(){ :; }; nb02(){ :; }
	MAC=$M47; PST="mac=$M04 slot=A ver=v trial_rc=1 hold=[] badslot=[] protA=[v] protB=[v]"; : > "$T/q"
	r=$(pr_p9); rc=$?; [ $rc = 1 ] && [[ "$r" == *"FAIL 04 not at 10.0.0.47 (mac [$M04])"* ]] && [ "$(wc -l < "$T/q")" = 1 ] && ok "pr_p9: DUT 47, 04 answers at NODE -> FAIL, nothing else read" || no "pr_p9 wrong MAC: rc $rc [$r] reads $(wc -l < "$T/q")"
	PST="mac=$M47 slot=A ver=v trial_rc=1 hold=[] badslot=[] protA=[v] protB=[v]"; : > "$T/q"
	r=$(pr_p9); [[ "$r" != *"not at"* ]] && [ "$(wc -l < "$T/q")" -ge 2 ] && ok "pr_p9: 47's MAC -> past the identity check" || no "pr_p9 right MAC: [$r]"
	unset -f qr timeout nb02 pr_p9
else no "pr_p9 / field not found in $D/prov-254.sh"; fi

[ $((pass + fail)) -ge "$EXPECT" ] || no "only $((pass + fail)) checks ran, $EXPECT expected"
echo "================ test-dut: $pass passed, $fail failed ================"
[ "$fail" = 0 ]
