#!/bin/sh
# #174 T24 (design v5 §12, "I2C-1 held by DS3231 SDA", ⚠️ inference): cut 47ee's power while the DS3231
# is being read in a tight loop, N times; after each boot check that I2C-1 still works for both chips:
# batclock RUNDIR/rtc=present + hctosys=1, and the 608B answers its wake (04 11 33 43).
# The Shelly plug PLUG is re-identified by CPU load at the start (it must follow HOST's load by >= 1.5 W); every
# cut uses toggle_after so the plug powers the node back on by itself. OTHER_PLUG (optional) is only read, never switched.
# usage: HOST=<ip> PLUG=<shelly ip> [OTHER_PLUG=<ip>] [KH=<known_hosts>] t24-cut.sh <N>   (bench only; Git Bash + python)
# First run: 47ee build 11, 2026-12-11, 10/10 (#174 comment 7608107310).
N=${1:?N}
HOST=${HOST:?HOST=<node ip>}; PLUG=${PLUG:?PLUG=<Shelly ip powering HOST>}; OTHER_PLUG=${OTHER_PLUG:-}
SSHO="-o BatchMode=yes -o LogLevel=ERROR -o ConnectTimeout=5${KH:+ -o UserKnownHostsFile=$KH}"
LOG=${LOG:-t24.log}
say(){ echo "$(date -u +%FT%TZ) $*" | tee -a "$LOG"; }
pw(){ curl -s -m 5 "http://$1/rpc/Switch.GetStatus?id=0" | python -c 'import sys,json; d=json.load(sys.stdin); print(d["apower"] if d["output"] else -1)'; }
nap(){ python -c "import time; time.sleep($1)"; }
up(){ nap 20; for i in $(seq 1 50); do nap 5; ssh $SSHO -o ConnectTimeout=3 root@$HOST true 2>/dev/null && return 0; done; return 1; }

say "=== T24 start N=$N"
idle=$(pw $PLUG); oi=${OTHER_PLUG:+$(pw $OTHER_PLUG)}
ssh $SSHO root@$HOST 'for i in 1 2 3 4; do sh -c "while :; do :; done" & done'
nap 20
load=$(pw $PLUG); ol=${OTHER_PLUG:+$(pw $OTHER_PLUG)}
ssh $SSHO root@$HOST 'kill $(ps w | grep "[w]hile :; do :; done" | awk "{print \$1}")'
say "identify: $PLUG idle=$idle load=$load ; other idle=${oi:--} load=${ol:--}"
python -c "import sys; sys.exit(0 if float('$load')-float('$idle')>=1.5 else 1)" || { say "ABORT: plug did not follow 47ee load"; exit 1; }

pass=0; fail=0
c=0
while [ $c -lt "$N" ]; do
	c=$((c+1))
	# start the DS3231 read loop on the node (detached), then cut 2..8 s later at a random moment
	ssh $SSHO root@$HOST 'sync; ( while :; do i2ctransfer -f -y 1 w1@0x68 0x00 r19 >/dev/null 2>&1; done ) </dev/null >/dev/null 2>&1 & echo loop=$!' >/dev/null 2>&1
	d=$(python -c "import random; print(round(random.uniform(2,8),2))")
	nap "$d"
	p=$(pw $PLUG)
	python -c "import sys; sys.exit(0 if float('$p')>1.0 else 1)" || { say "cycle $c ABORT: plug power $p W before cut (not the node?)"; exit 1; }
	r=$(curl -s -m 5 "http://$PLUG/rpc/Switch.Set?id=0&on=false&toggle_after=10")
	say "cycle $c cut after ${d}s of DS3231 reads: $r"
	if ! up; then say "cycle $c FAIL node not back (plug: $(pw $PLUG) W)"; fail=$((fail+1)); exit 1; fi
	nap 15
	res=$(ssh $SSHO root@$HOST '
		i2ctransfer -y -a 1 w1@0x00 0x00 2>/dev/null; se=$(i2ctransfer -y 1 r4@0x60 2>&1)
		echo "rtc=$(cat /tmp/run/batman/rtc) hctosys=$(cat /sys/class/rtc/rtc0/hctosys 2>/dev/null) time=[$(cat /tmp/run/batman/time)] se608=[$se] status=$(i2ctransfer -f -y 1 w1@0x68 0x0f r1 2>&1) sys=$(date -u +%FT%TZ) boot=$(cut -c1-8 /proc/sys/kernel/random/boot_id) verdict=[$(cat /tmp/run/batman/verdict)]"')
	case "$res" in
		*"rtc=present hctosys=1 "*"se608=[0x04 0x11 0x33 0x43]"*) pass=$((pass+1)); say "cycle $c PASS $res";;
		*) fail=$((fail+1)); say "cycle $c FAIL $res";;
	esac
done
say "=== T24 RESULT cycles=$N pass=$pass fail=$fail"
[ $fail = 0 ]
