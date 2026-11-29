#!/bin/bash
# scripts/dv/test-dut-254.sh — offline (no node, no plug): the cabled node under test can be 04 or 47 (the board that
# took 04's place), and each resolves to its OWN identity; a board with another MAC is still refused.
#   dut (bench-254.sh), the node table + step 0's MAC precondition + the 02 gate of slota / toa (prov-bench-s0-254.sh),
#   the DUT lines + pr_p9's MAC check (prov-254.sh), node04_ip / is_node04 (prov-dv-254.sh), chain1's identity lines,
#   is_on (fresh-254.sh), the SHELLY_IP check (prov-sshkeys-cut-254.sh).
# Every piece is extracted from the files under test (ROOT=<tree> tests another checkout): a piece not found = FAIL, and
# fewer checks than expected = FAIL (a run that checks nothing never passes).
set -u
unset DUT NODE04_IP SHELLY_IP NODE PEER MAC   # the caller's environment must not steer the defaults under test
H=$(cd "$(dirname "$0")/../.." && pwd); ROOT=${ROOT:-$H}; D=$ROOT/scripts/dv
pass=0; fail=0; EXPECT=58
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

# ---- the node table of prov-bench-s0-254.sh, run for every mode
tbl=$(sed -n '/^case "\$MODE:\${2:-}" in$/,/^esac$/p' "$D/prov-bench-s0-254.sh")
if [ -n "$tbl" ]; then
	for m in fresh unclaimed restore slota toa; do
		r=$(set -- "$m" 47; MODE=$1; eval "$tbl"; echo "$NODE $MAC $MDNS")
		[ "$r" = "10.41.167.12 $M47 BCM2711-47ee.local" ] && ok "table: $m 47 -> 47's address / MAC / mDNS" || no "table $m 47: [$r]"
	done
	r=$(set -- fresh 04; MODE=$1; eval "$tbl"; echo "$NODE $MAC $MDNS"); [ "$r" = "10.41.1.3 $M04 BCM2711-6c89.local" ] && ok "table: 04 unchanged" || no "table 04: [$r]"
	r=$(set -- fresh 02; MODE=$1; eval "$tbl"; echo "$NODE $MAC $MDNS"); [ "$r" = "10.41.1.1 $M02 BCM2711-45d7.local" ] && ok "table: 02 unchanged" || no "table 02: [$r]"
	for n in 04 47; do r=$(set -- fresh $n; MODE=$1; eval "$tbl"; echo "$NODE $MAC $MDNS"); [ "$r" = "$(DUT=$n dut addr) $(DUT=$n dut mac) $(DUT=$n dut mdns)" ] && ok "table: $n's row and dut $n agree (address, MAC, mDNS)" || no "table vs dut $n: [$r]"; done
	for b in 48 470 4 '47;x'; do r=$(set -- fresh "$b"; MODE=$1; eval "$tbl"; echo went-on); rc=$?; [ $rc = 2 ] && [[ "$r" == usage:* ]] && ok "table: node [$b] -> usage, exit 2" || no "table node [$b]: rc $rc [$r]"; done
else no "the node table not found in $D/prov-bench-s0-254.sh"; fi

# ---- step 0 (prov-bench-s0): the board at NODE must report the table's MAC, else nothing is written
pre=$(grep '^case "\$s" in "mac=\$MAC slot=A ver=\$V trial_rc=1 dt_try="\*" hold=\[\] held=0 badslot=\[\]"\*) ;; \*) say "precondition' "$D/prov-bench-s0-254.sh" | head -1)
if [ -n "$pre" ]; then
	V=1.6.0; NN=47; MAC=$M47
	s47="mac=$M47 slot=A ver=$V trial_rc=1 dt_try=00000000 hold=[] held=0 badslot=[] up=40 boot=aaaaaaaa"
	r=$(s=$s47; eval "$pre"; echo went-on); [ "$r" = went-on ] && ok "step 0: 47 at NODE (its MAC) goes on" || no "step 0 with 47's MAC: [$r]"
	for wm in $M04 $M02 11:22:33:44:55:66 ''; do
		r=$(s="mac=$wm slot=A ver=$V trial_rc=1 dt_try=00000000 hold=[] held=0 badslot=[] up=40 boot=aaaaaaaa"; eval "$pre"; echo went-on); rc=$?
		case "$rc:$r" in 1:*precondition*) case "$r" in *went-on*) no "step 0 went on with MAC [$wm]";; *) ok "step 0: a board with MAC [$wm] at NODE is refused (exit 1)";; esac;; *) no "step 0 MAC [$wm]: rc $rc [$r]";; esac
	done
else no "step 0's MAC precondition not found in $D/prov-bench-s0-254.sh"; fi

# ---- is_on (fresh-254.sh, find04 / a_back / restore_all): only the board with MAC counts
eval "$(sed -n '/^is_on(){/p' "$D/fresh-254.sh")"
if type is_on >/dev/null 2>&1; then
	ping(){ return 0; }; timeout(){ shift; "$@"; }; FRESHO=""; ST=x; ssh(){ echo ssh >> "$T/ssh"; printf '%s\n' "$STATE"; }
	MAC=$M47; STATE="mac=$M47 slot=B ver=1.6.0 trial_rc=1 boot=b"; is_on 10.0.0.9 "slot=B " >/dev/null && ok "is_on: 47 found by its MAC" || no "is_on missed 47"
	# the same pattern matches, only the MAC differs; the node WAS asked (else the refusal proves nothing)
	: > "$T/ssh"; STATE="mac=$M04 slot=B ver=1.6.0 trial_rc=1 boot=b"; is_on 10.0.0.9 "slot=B " >/dev/null; rc=$?
	[ $rc = 1 ] && [ -s "$T/ssh" ] && ok "is_on: another board (04's MAC) answering is not 47" || no "is_on with 04's MAC: rc $rc, asked [$(wc -l < "$T/ssh")]"
	unset -f ping timeout ssh is_on
else no "is_on not found in $D/fresh-254.sh"; fi

# ---- the 02 gate of slota / toa: 02 only after the cabled node (04, or 47 in its place) passed with V
gate=$(sed -n '/^	if \[ "\$NN" = 02 \]; then CAB=/,/; fi$/p' "$D/prov-bench-s0-254.sh")
[ "$(printf '%s\n' "$gate" | grep -c .)" = 2 ] || gate=""   # exactly the two lines of the gate, else "not found"
if [ -n "$gate" ]; then
	V=1.5.14-wsl.25+fbc01ae.fw02f0913; NN=02; MODE=slota; BENCH=$T/b; mkdir -p "$BENCH"; wsl_(){ "$@"; }
	g(){ printf '%s\n' "$@" > "$BENCH/slota.txt"; (eval "$gate"; echo went-on); }
	r=$(DUT=47; g "node=47 slota=PASS v=$V run=x date=d"); [ "${r##*$'\n'}" = went-on ] && ok "02 gate: DUT=47, 47 passed with V -> 02 may run" || no "02 gate with 47's line: [$r]"
	r=$(DUT=47; g "node=04 slota=PASS v=$V run=x date=d"); case "$r" in *went-on*) no "02 gate: DUT=47 opened by 04's old pass (review M1)";; *) ok "02 gate: DUT=47, only 04's old pass -> refused (review M1)";; esac
	r=$(DUT=04; g "node=04 slota=PASS v=$V run=x date=d"); [ "${r##*$'\n'}" = went-on ] && ok "02 gate: DUT=04 named, 04 passed with V -> 02 may run" || no "02 gate DUT=04 with 04's line: [$r]"
	r=$(DUT=04; g "node=47 slota=PASS v=$V run=x date=d"); case "$r" in *went-on*) no "02 gate: DUT=04 opened by 47's pass";; *) ok "02 gate: DUT=04, only 47's pass -> refused";; esac
	r=$(g "node=04 slota=PASS v=$V run=x date=d"); rc=$?; case "$r" in *went-on*) no "02 gate: no DUT opened by 04's old pass (round 2 N1)";; *) [ $rc = 2 ] && ok "02 gate: no DUT -> exit 2, even with 04's pass (round 2 N1)" || no "02 gate no DUT: rc $rc [$r]";; esac
	r=$(DUT=47; g "node=02 slota=PASS v=$V run=x date=d" "node=48 slota=PASS v=$V run=x date=d"); case "$r" in *went-on*) no "02 gate opened without 47: [$r]";; *) ok "02 gate: only 02 / another node passed -> refused";; esac
	r=$(DUT=47; g "node=47 slota=PASS v=1.5.14-wsl.24+e5c89a1.fw7ce6e80 run=x date=d"); case "$r" in *went-on*) no "02 gate opened on another version";; *) ok "02 gate: 47 passed another version -> refused";; esac
	r=$(DUT=47; g "node=47 toa=PASS v=$V run=x date=d"); case "$r" in *went-on*) no "02 gate (slota) opened on a toa line";; *) ok "02 gate: a toa line does not open slota";; esac
	r=$(DUT='47;x'; g "node=47 slota=PASS v=$V run=x date=d"); rc=$?; case "$r" in *went-on*) no "02 gate: a bad DUT went on";; *) [ $rc = 2 ] && ok "02 gate: bad DUT refused (exit 2)" || no "02 gate bad DUT rc $rc";; esac
	unset -f wsl_ g
else no "the slota / toa 02 gate not found in $D/prov-bench-s0-254.sh"; fi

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

# ---- pr_p9 (pr_begin's P9 subset): a board with another MAC at NODE stops before anything else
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

# ---- prov-dv-254.sh: node04_ip / is_node04 follow DUT (the suites' DNODE check)
if grep -q 'bench_ip "\${DUT:-04}"' "$D/prov-dv-254.sh" 2>/dev/null; then
	(	. "$D/prov-dv-254.sh"
		r=$(DUT=47 node04_ip); [ "$r" = 10.0.0.47 ] && ok "prov-dv: DUT=47 -> 47's keep address" || no "prov-dv node04_ip 47: [$r]"
		DUT=47 is_node04 10.0.0.47 && ok "prov-dv: DNODE = 47 accepted with DUT=47" || no "prov-dv: 47 refused"
		DUT=47 is_node04 10.0.0.4 && no "prov-dv: 04's address accepted as DUT 47" || ok "prov-dv: 04's address is not DUT 47"
		DUT=48 is_node04 "" && no "prov-dv: unknown DUT with an empty DNODE accepted" || ok "prov-dv: unknown DUT -> no node is DNODE"
		r=$(node04_ip); [ "$r" = 10.0.0.4 ] && ok "prov-dv: no DUT -> 04 (unchanged)" || no "prov-dv default: [$r]"
		echo "SUB $pass $fail" > "$T/sub"
	); read -r _ sp sf < "$T/sub" 2>/dev/null; pass=${sp:-$pass}; fail=${sf:-$((fail + 1))}
else no "prov-dv-254.sh does not take DUT"; fi

# ---- chain1-254.sh: its identity lines follow DUT
cl=$(sed -n '/^MAC=\$(dut mac) && MDNS=\$(dut mdns)/p; /^HOSTIP=\${HOSTIP:-10.41.240.10}; MACW=/p' "$D/chain1-254.sh")
if [ "$(printf '%s\n' "$cl" | grep -c .)" = 2 ]; then
	r=$(DUT=47; eval "$cl"; echo "$MAC $MACW $MDNS"); [ "$r" = "$M47 d8-3a-dd-f8-47-ee BCM2711-47ee.local" ] && ok "chain1: DUT=47 -> 47's MAC (both forms) and mDNS" || no "chain1 47: [$r]"
	r=$(DUT=48; eval "$cl"; echo went-on); rc=$?; [ $rc = 1 ] && [[ "$r" == *"bad DUT"* ]] && ok "chain1: unknown DUT refused" || no "chain1 DUT=48: rc $rc [$r]"
else no "chain1's DUT lines not found in $D/chain1-254.sh"; fi
# chain1's NODE default: the DUT's keep line (review m3); the store above has node=47 at 10.0.0.47
cn=$(grep '^\[ -n "\${NODE:-}" \] || NODE=\$(bench_ip ' "$D/chain1-254.sh" | head -1)
if [ -n "$cn" ]; then
	r=$(unset NODE PEER; DUT=47; eval "$cn"; echo "$NODE $PEER"); [ "$r" = "10.0.0.47 10.0.0.2" ] && ok "chain1: DUT=47 -> NODE from 47's keep line" || no "chain1 NODE with DUT=47: [$r]"
else no "chain1's NODE line not found in $D/chain1-254.sh"; fi

# ---- prov-sshkeys-cut-254.sh: ARM=SHELLY needs SHELLY_IP (no default plug)
sl=$(grep '^\[ "\$MODE" != shelly \] || ' "$D/prov-sshkeys-cut-254.sh" | head -1)
if [ -n "$sl" ]; then PR_UNIT=prov-sshkeys-cut-254
	r=$(unset SHELLY_IP; MODE=shelly; eval "$sl"; echo went-on); rc=$?; [ $rc = 2 ] && [[ "$r" == *"needs SHELLY_IP"* ]] && ok "sshkeys-cut: SHELLY without SHELLY_IP refused" || no "sshkeys-cut no plug: rc $rc [$r]"
	r=$(SHELLY_IP='10.0.0.9;x'; MODE=shelly; eval "$sl"; echo went-on); rc=$?; [ $rc = 2 ] && ok "sshkeys-cut: a malformed SHELLY_IP refused" || no "sshkeys-cut bad plug: rc $rc [$r]"
	r=$(SHELLY_IP=10.0.0.9; MODE=shelly; eval "$sl"; echo went-on); [ "$r" = went-on ] && ok "sshkeys-cut: SHELLY_IP given -> goes on" || no "sshkeys-cut plug given: [$r]"
	r=$(unset SHELLY_IP; MODE=cut; eval "$sl"; echo went-on); [ "$r" = went-on ] && ok "sshkeys-cut: other arms need no plug" || no "sshkeys-cut cut arm: [$r]"
else no "the SHELLY_IP check not found in $D/prov-sshkeys-cut-254.sh"; fi

[ $((pass + fail)) -ge "$EXPECT" ] || no "only $((pass + fail)) checks ran, $EXPECT expected"
echo "================ test-dut: $pass passed, $fail failed ================"
[ "$fail" = 0 ]
