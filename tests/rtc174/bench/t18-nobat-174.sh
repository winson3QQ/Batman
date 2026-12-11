#!/bin/bash
# tests/rtc174/bench/t18-nobat-174.sh <N> — #174 T18 (trace C8): the RTC battery is OUT, the node is power-cut N times
# by a Shelly plug (toggle_after, so the plug powers it back by itself); every boot must find the DS3231 reset
# (OSF=1), refuse it (hctosys=0), take the floor (V8 source=floor rtc=invalid), and boot normally.
# usage: HOST=<node ip or link-local> PLUG=<shelly ip> [OTHER_PLUG=<ip, read only>] t18-nobat-174.sh <N>
# The plug is re-identified by CPU load first (it must follow HOST's load by >= 1.5 W). Bench only.
# First run: 47ee build 11, 2026-12-11 (round 1 was an accidental cut while the battery was being removed).
set -u
N=${1:?N}; HOST=${HOST:?HOST}; PLUG=${PLUG:?PLUG}; OTHER_PLUG=${OTHER_PLUG:-}
SSHO=(-o BatchMode=yes -o LogLevel=ERROR -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5)
LOG=${LOG:-t18.log}
say(){ echo "$(date -u +%FT%TZ) $*" | tee -a "$LOG"; }
pw(){ curl -s -m 5 "http://$1/rpc/Switch.GetStatus?id=0" | python -c 'import sys,json; d=json.load(sys.stdin); print(d["apower"] if d["output"] else -1)'; }
nap(){ python -c "import time; time.sleep($1)"; }
q(){ timeout "$1" ssh "${SSHO[@]}" "root@$HOST" "$2" 2>/dev/null | tr -d '\r'; }

idle=$(pw "$PLUG"); oi=${OTHER_PLUG:+$(pw "$OTHER_PLUG")}
q 10 'for i in 1 2 3 4; do sh -c "while :; do :; done" & done' >/dev/null
nap 20
load=$(pw "$PLUG"); ol=${OTHER_PLUG:+$(pw "$OTHER_PLUG")}
q 10 'kill $(ps w | grep "[w]hile :; do :; done" | awk "{print \$1}")' >/dev/null
say "identify: $PLUG idle=$idle load=$load ; other idle=${oi:--} load=${ol:--}"
python -c "import sys; sys.exit(0 if float('$load')-float('$idle')>=1.5 else 1)" || { say "ABORT: plug did not follow the node's load"; exit 1; }
pass=0; fail=0
for c in $(seq 1 "$N"); do
	b0=$(q 10 'cut -c1-8 /proc/sys/kernel/random/boot_id')
	say "round $c: cut (boot $b0): $(curl -s -m 5 "http://$PLUG/rpc/Switch.Set?id=0&on=false&toggle_after=20")"
	nap 50
	for i in $(seq 1 40); do u=$(q 5 'cut -d. -f1 /proc/uptime'); [ -n "$u" ] && [ "$u" -gt 45 ] && break; nap 5; done
	f=$(q 20 '. /usr/lib/batman/rundir.sh; echo "boot=$(cut -c1-8 /proc/sys/kernel/random/boot_id) status=$(i2ctransfer -f -y 1 w1@0x68 0x0f r1 2>&1) regs=[$(i2ctransfer -f -y 1 w1@0x68 0x00 r7 2>&1)] hctosys=$(cat /sys/class/rtc/rtc0/hctosys 2>/dev/null) rtc=[$(cat $RUNDIR/rtc)] time=[$(cat $RUNDIR/time)] restore=[$(cat $RUNDIR/faketime-restore)] verdict=$(cut -d" " -f3 $RUNDIR/verdict) node=$(date +%s) reason=[$(tail -1 /opt/batdata/log/boot-reasons.log | sed "s/.*prev=//" | cut -c1-40)]"')
	f="$f host=$(date +%s)"
	case "$f" in
		"boot=$b0 "*|"") fail=$((fail+1)); say "round $c FAIL no new boot: [$f]";;
		*"status=0x88 "*"hctosys=0 rtc=[present] time=[source=floor rtc=invalid "*"restore=[advanced "*) pass=$((pass+1)); say "round $c PASS $f";;
		*) fail=$((fail+1)); say "round $c FAIL $f";;
	esac
done
say "=== T18 RESULT rounds=$N pass=$pass fail=$fail"
[ "$fail" = 0 ]
