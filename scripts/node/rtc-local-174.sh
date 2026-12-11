#!/bin/sh
# #174 node-local checks (daily-validation suite rtc-local-174; fed with `ssh root@node sh -s`):
# T15 / X3 (a non-root process reaches no RTC, I2C, RUNDIR, p6 state, clock or helper socket), T15 / X4 (running
# containers carry no /dev/rtc0, SYS_TIME or privileged), T25 / I5 (timesrc set / ntp-off need fd 3 = RUNDIR/time.lock,
# locked by the caller), T20 / I8 (FAKETIME_* in the environment cannot move the floor back).
# One PASS / FAIL line per check; exit 0 only when every check passed. Puts back the clock (from a valid RTC, else
# from the reading before + the time that passed) and RUNDIR/time. First run: 47ee build 11, 2026-12-11 (#174).
# #280: the run dir comes from rundir.sh (checked below), never a literal; scratch from mktemp -d, never a fixed /tmp name
. /usr/lib/batman/rundir.sh 2>/dev/null; R=$RUNDIR
P=0; F=0
ok(){ echo "PASS $*"; P=$((P+1)); }
bad(){ echo "FAIL $*"; F=$((F+1)); }
asnobody(){ start-stop-daemon -S -c nobody:nogroup -x "$D/sh" -- -c "$1" >/dev/null 2>&1; }   # own exe copy named sh: s-s-d refuses an exe "already running"

echo "== rtc-local-174 $(date -u +%FT%TZ) ver=$(sed -n 's/^BATMAN_VERSION=//p' /etc/batman-build)"
# guard: the harness itself must run as root and nobody must exist, else every T15 "refused" is meaningless
[ "$(id -u)" = 0 ] || { echo "FAIL not root"; exit 1; }
for f in /usr/sbin/batman-timesrc /usr/sbin/batman-faketime /usr/lib/batman/rundir.sh; do [ -x "$f" ] || [ -f "$f" ] || { echo "FAIL $f missing: not a #174 image"; exit 1; }; done
HAVE_RTC=0; [ -e /dev/rtc0 ] && [ "$(cat /sys/class/rtc/rtc0/hctosys 2>/dev/null)" = 1 ] && HAVE_RTC=1
T_START=$(date +%s); U_START=$(cut -d. -f1 /proc/uptime)
clock_back(){ if [ $HAVE_RTC = 1 ]; then hwclock -s -u -f /dev/rtc0; else date -s @$((T_START + $(cut -d. -f1 /proc/uptime) - U_START)) >/dev/null; fi; }
[ -n "$R" ] && [ -d "$R" ] || { echo "FAIL run dir missing (rundir.sh)"; exit 1; }
# nobody must exec the copy, so the dir is 0755 (root-owned, random name); W is the one place nobody may write
D=$(mktemp -d /tmp/rtc174.XXXXXX) && chmod 755 "$D" && cp /bin/busybox "$D/sh" && chmod 755 "$D/sh" && mkdir -m 1777 "$D/w" || { echo "FAIL no scratch dir / busybox copy"; exit 1; }
W=$D/w
asnobody 'test "$(id -u)" = 65534' && ok "T15 harness: start-stop-daemon runs as nobody" || { bad "T15 harness: cannot run as nobody"; exit 1; }
# positive control: nobody CAN write a world-writable place (so a refusal below is the permission, not the harness)
asnobody "echo x > $W/ctl" && [ -s "$W/ctl" ] && ok "T15 control: nobody writes a 1777 dir" || bad "T15 control: nobody cannot write a 1777 dir"

# --- T15 / X3: non-root cannot touch the RTC, I2C, RUNDIR, p6 state, nor set the clock
t0=$(cat /sys/class/rtc/rtc0/since_epoch 2>/dev/null)
if [ -e /dev/rtc0 ]; then asnobody 'hwclock -w -u -f /dev/rtc0' && bad "T15 nobody hwclock -w /dev/rtc0 succeeded" || ok "T15 nobody hwclock -w /dev/rtc0 refused"
asnobody 'hwclock -r -u -f /dev/rtc0' && bad "T15 nobody can read /dev/rtc0" || ok "T15 nobody hwclock -r /dev/rtc0 refused"
else echo "info T15: no /dev/rtc0 on this node"; fi
asnobody 'i2ctransfer -f -y 1 w1@0x68 0x00 r1' && bad "T15 nobody can use /dev/i2c-1" || ok "T15 nobody /dev/i2c-1 refused"
asnobody "echo 'source=app rtc=ok set_uptime=1' > $R/time" && bad "T15 nobody wrote RUNDIR/time" || ok "T15 nobody write RUNDIR/time refused"
asnobody "ls $R" && bad "T15 nobody can list RUNDIR" || ok "T15 nobody list RUNDIR refused"
asnobody 'touch /opt/batdata/state/t174-nobody' && bad "T15 nobody created p6 state/ file" || ok "T15 nobody write p6 state/ refused"
rm -f /opt/batdata/state/t174-nobody
asnobody 'touch /opt/batdata/.faketime' && bad "T15 nobody touched the floor file" || ok "T15 nobody write p6 .faketime refused"
asnobody 'date -s @1800000000'; [ $(date +%s) -lt $((T_START + 600)) ] && ok "T15 nobody date -s refused (clock unchanged; busybox date returns 0 even on EPERM)" || { bad "T15 nobody set the clock"; clock_back; }
asnobody 'echo "{}" | nc -U /tmp/run/batman-prov/helper.sock' && bad "T15 nobody connected to helper.sock" || ok "T15 nobody connect helper.sock refused"   # tmp-trust: ok — only nobody opens it (a connect: the X3 test); root never touches the path
asnobody "echo '{}' | nc -U $R/helper-root.sock" && bad "T15 nobody connected to helper-root.sock" || ok "T15 nobody connect helper-root.sock refused"
# the node's own ntpd runs as? (it may step the clock: it needs CAP_SYS_TIME, which is the intended path)
echo "info ntpd: $(ps w | grep '[n]tpd' | head -1)"

# --- T15 / X4: containers get no /dev/rtc0 and no SYS_TIME
if command -v docker >/dev/null 2>&1; then
	ids=$(docker ps -q 2>/dev/null)
	if [ -z "$ids" ]; then echo "info X4: no running container"; fi
	for c in $ids; do
		n=$(docker inspect -f '{{.Name}}' "$c")
		dev=$(docker inspect -f '{{range .HostConfig.Devices}}{{.PathOnHost}} {{end}}' "$c")
		cap=$(docker inspect -f '{{.HostConfig.CapAdd}} priv={{.HostConfig.Privileged}}' "$c")
		case "$dev $cap" in *rtc*|*SYS_TIME*|*priv=true*) bad "X4 $n: devices=[$dev] $cap";; *) ok "X4 $n: devices=[$dev] $cap";; esac
		docker exec "$c" sh -c 'ls /dev/rtc0' >/dev/null 2>&1 && bad "X4 $n sees /dev/rtc0" || ok "X4 $n no /dev/rtc0 inside"
	done
else echo "info X4: no docker"; fi

# --- T25 / I5: timesrc set|ntp-off --locked needs fd 3 = RUNDIR/time.lock, locked by the caller
before=$(cat $R/time)
batman-timesrc set app --locked --rtc ok 3>&- 2>/dev/null; rc=$?
[ $rc = 2 ] && [ "$(cat $R/time)" = "$before" ] && ok "T25 no fd 3 -> rc 2, time unchanged" || bad "T25 no fd 3 -> rc $rc time=[$(cat $R/time)]"
batman-timesrc set app --locked --rtc ok 3>"$D/other" 2>/dev/null; rc=$?
[ $rc = 2 ] && [ "$(cat $R/time)" = "$before" ] && ok "T25 fd 3 = another file -> rc 2" || bad "T25 fd 3 other file -> rc $rc"
( exec 9>$R/time.lock; flock -x 9; sleep 4 ) &
hp=$!; sleep 1
( exec 3>$R/time.lock; batman-timesrc set app --locked --rtc ok 2>/dev/null ); rc=$?
[ $rc = 2 ] && [ "$(cat $R/time)" = "$before" ] && ok "T25 fd 3 = time.lock held by someone else -> rc 2" || bad "T25 lock held elsewhere -> rc $rc"
e0=$(uci -q get system.ntp.enabled)
batman-timesrc ntp-off --locked 3>&- 2>/dev/null; rc=$?
[ $rc = 2 ] && [ "$(uci -q get system.ntp.enabled)" = "$e0" ] && ok "T25 ntp-off without fd 3 -> rc 2, system.ntp.enabled unchanged ($e0)" || bad "T25 ntp-off no fd -> rc $rc enabled $e0 -> $(uci -q get system.ntp.enabled)"
wait $hp
( exec 3>$R/time.lock; flock -n 3 && batman-timesrc set app --locked --rtc ok ); rc=$?
after=$(cat $R/time)
case "$after" in "source=app rtc=ok set_uptime="[0-9]*) [ $rc = 0 ] && ok "T25 positive: right fd + lock -> rc 0, time=[$after]" || bad "T25 positive rc $rc";;
	*) bad "T25 positive -> rc $rc time=[$after]";; esac
echo "$before" > $R/time.tmp && mv -f $R/time.tmp $R/time   # test cleanup: the boot V8 back

# --- T20 / I8: FAKETIME_* in the environment must not move the floor back (bounds come from the file only)
fl0=$(cat /opt/batdata/.faketime)
date -s @1717200000 >/dev/null   # 2024-06-01: below time-bounds FLOOR (2025-01-01)
FAKETIME_FLOOR=1 FAKETIME_CEIL=4102444800 batman-faketime save --force --strict 2>/dev/null; rc=$?
fl1=$(cat /opt/batdata/.faketime)
clock_back   # from a valid RTC, else the reading before + the time that passed
[ "$fl1" = "$fl0" ] && [ $rc != 0 ] && ok "T20 env FAKETIME_FLOOR=1 + clock 2024: save refused (rc $rc), floor stays $fl0" || bad "T20 floor $fl0 -> $fl1 rc $rc"
[ "$(date +%s)" -ge "$T_START" ] && ok "T20 cleanup: clock back $(date -u +%FT%TZ)" || bad "T20 cleanup clock $(date -u)"
if [ -n "$t0" ]; then t1=$(cat /sys/class/rtc/rtc0/since_epoch 2>/dev/null)
[ -n "$t1" ] && [ $((t1 - t0)) -ge 0 ] && [ $((t1 - t0)) -lt 120 ] && ok "RTC untouched through the run ($t0 -> $t1)" || bad "RTC moved $t0 -> $t1"; fi
rm -rf "$D"
echo "== summary PASS=$P FAIL=$F"
[ $F = 0 ]
