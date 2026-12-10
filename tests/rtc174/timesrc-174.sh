#!/bin/bash
# tests/rtc174/timesrc-174.sh [feed/batman-provision/files] — #174 design v5 D4 / D7, trace rows F2 (decision table,
# T19), I5 (--locked fd 3, T25), I9 / I10 / S10 (NTP switch from the p6 marker, T27 offline, T32 reset-pending), O2, O3.
# Runs the real /usr/sbin/batman-timesrc under busybox sh with only the node's applets (lib.sh), fakes for mount /
# logger / uci, and paths rewritten into a temp dir.
#   D   boot: RUNDIR/time from RUNDIR/rtc x rtc0/hctosys x RUNDIR/faketime-restore (every row of the D4 table)
#   DL  boot with time.lock held by someone else: no V8 written, bounded (<= 10 s); the NTP switch is still applied
#   L   set app --locked --rtc X: writes "source=app rtc=X set_uptime=<n>" only when fd 3 is RUNDIR/time.lock (same
#       file, `test -ef`) and `flock -n 3` succeeds; otherwise exit 2 and V8 unchanged
#   N   boot NTP switch: marker = p6 mounted AND state/time-phone-set a regular file AND no RUNDIR/reset-pending ->
#       system.ntp.enabled=0 / RUNDIR/ntp=off; else 1 / on. uci only with -t RUNDIR/uci-time; no set when unchanged
#   NO  ntp-off --locked: enabled=0, commit, sysntpd restart, RUNDIR/ntp=off; refuses (rc!=0, nothing committed) when
#       the default staging /tmp/.uci/system holds someone else's change
#   I   the init script: boot() runs `batman-timesrc boot`; start() does nothing (restart must not overwrite "app")
# Written before the code: on main 85981b4d there is no batman-timesrc -> every row FAILs.
set -u
F=$(readlink -f "${1:-$(dirname "$0")/../../feed/batman-provision/files}")
. "$(dirname "$0")/lib.sh"
SRC=$F/usr/sbin/batman-timesrc; INIT=$F/etc/init.d/batman-timesrc
T=$(mktemp -d); trap 'pkill -P $$ 2>/dev/null; rm -rf "$T"' EXIT
mkdir -p "$T/fake" "$T/opt/state" "$T/rd" "$T/sys/rtc0" "$T/ucistage"; chmod 700 "$T/rd" "$T/ucistage"
printf '#!%s sh\ncat "%s/mounts"\n' "$BB" "$T" > "$T/fake/mount"
printf '#!%s sh\necho "$*" >> "%s/log"\n' "$BB" "$T" > "$T/fake/logger"
# uci: get prints $T/uci-enabled; set stages; commit applies; every call is logged
cat > "$T/fake/uci" <<EOF
#!$BB sh
echo "uci \$*" >> "$T/uci.log"
a=""; for x in "\$@"; do case "\$x" in get|set|commit) a=\$x;; esac; done
case "\$a" in
	get) cat "$T/uci-enabled" 2>/dev/null || exit 1;;
	set) for x in "\$@"; do case "\$x" in system.ntp.enabled=*) echo "\${x#*=}" > "$T/uci-staged";; esac; done;;
	commit) [ -e "$T/uci-staged" ] && mv "$T/uci-staged" "$T/uci-enabled";;
esac
EOF
printf '#!%s sh\necho "sysntpd $*" >> "%s/uci.log"\n' "$BB" "$T" > "$T/sysntpd"
chmod 755 "$T/fake/"* "$T/sysntpd"
echo "1234.56 999.0" > "$T/uptime"
sed -e "s#^RUNDIR=/tmp/run/batman#RUNDIR=$T/rd#" "$F/usr/lib/batman/rundir.sh" > "$T/rundir.sh"
if [ ! -f "$SRC" ]; then ck "batman-timesrc exists" no yes; summary timesrc-174; exit 1; fi
prep_script "$SRC" "$T/timesrc" "$T/fake" -e "s#/opt/batdata#$T/opt#g" -e "s#/sys/class/rtc/rtc0#$T/sys/rtc0#g" \
    -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g" -e "s#/tmp/\\.uci#$T/ucistage#g" \
    -e "s#/etc/init.d/sysntpd#$T/sysntpd#g" -e "s#/proc/uptime#$T/uptime#g"
run(){ env -i PATH=/usr/bin:/bin "$BB" sh "$T/timesrc" "$@"; }
mounted(){ echo "/dev/mmcblk0p6 $T/opt ext4 rw 0 0" > "$T/mounts"; }
reset(){ rm -rf "$T/rd"/* "$T/sys/rtc0"/* "$T/opt/state"/* "$T/ucistage"/* "$T/uci.log" "$T/uci-staged"; echo 1 > "$T/uci-enabled"; mounted; }
v8(){ cat "$T/rd/time" 2>/dev/null; }

# ---- D: decision table
dt(){   # <RUNDIR/rtc or -> <hctosys 1|0|none> <faketime-restore or ->
	reset; [ "$1" != - ] && echo "$1" > "$T/rd/rtc"; [ "$2" != none ] && echo "$2" > "$T/sys/rtc0/hctosys"
	[ "$3" != - ] && echo "$3" > "$T/rd/faketime-restore"; run boot >/dev/null 2>&1; v8; }
ck "D present/1/unchanged -> rtc ok"            "$(dt present 1 unchanged)"            "source=rtc rtc=ok set_uptime=-"
ck "D present/1/nofloor -> rtc ok"              "$(dt present 1 nofloor)"              "source=rtc rtc=ok set_uptime=-"
ck "D present/1/missing restore file -> rtc ok" "$(dt present 1 -)"                    "source=rtc rtc=ok set_uptime=-"
ck "D present-stale/1/advanced -> floor invalid" "$(dt present-stale 1 'advanced 1 2')" "source=floor rtc=invalid set_uptime=-"
ck "D present-stale/1/unchanged -> build invalid" "$(dt present-stale 1 unchanged)"    "source=build rtc=invalid set_uptime=-"
ck "D present/0/advanced -> floor invalid"      "$(dt present 0 'advanced 1 2')"       "source=floor rtc=invalid set_uptime=-"
ck "D present/0/nofloor -> build invalid"       "$(dt present 0 nofloor)"              "source=build rtc=invalid set_uptime=-"
ck "D present/no hctosys file -> build invalid" "$(dt present none unchanged)"         "source=build rtc=invalid set_uptime=-"
ck "D probe-failed/advanced -> floor probe-failed" "$(dt probe-failed none 'advanced 1 2')" "source=floor rtc=probe-failed set_uptime=-"
ck "D absent/nofloor -> build none"             "$(dt absent none nofloor)"            "source=build rtc=none set_uptime=-"
ck "D absent/garbage restore -> build none"     "$(dt absent none garbage)"            "source=build rtc=none set_uptime=-"
ck "D other-rtc/1/unchanged -> rtc ok"          "$(dt other-rtc 1 unchanged)"          "source=rtc rtc=ok set_uptime=-"
ck "D other-rtc/0/advanced -> floor invalid"    "$(dt other-rtc 0 'advanced 1 2')"     "source=floor rtc=invalid set_uptime=-"
ck "D other-stale/1/advanced -> floor invalid"  "$(dt other-stale 1 'advanced 1 2')"   "source=floor rtc=invalid set_uptime=-"
ck "D missing RUNDIR/rtc -> unknown"            "$(dt - 1 unchanged)"                  "source=unknown rtc=unknown set_uptime=-"
ck "D unknown RUNDIR/rtc value -> unknown"      "$(dt bogus 1 unchanged)"              "source=unknown rtc=unknown set_uptime=-"

# ---- DL: boot with the lock held
reset; echo present > "$T/rd/rtc"; echo 1 > "$T/sys/rtc0/hctosys"; touch "$T/opt/state/time-phone-set"
( exec 3>"$T/rd/time.lock"; flock -x 3; sleep 30 ) & h=$!
for _ in $(seq 20); do [ -e "$T/rd/time.lock" ] && break; sleep 0.1; done; sleep 0.3
s=$(date +%s); run boot >/dev/null 2>&1; e=$(( $(date +%s) - s )); kill $h 2>/dev/null; wait $h 2>/dev/null
ck "DL lock held: no V8 written"          "$(v8)" ""
ck "DL lock held: bounded (<= 10 s)"      "$([ $e -le 10 ] && echo yes)" yes
ck "DL lock held: NTP switch still applied" "$(cat "$T/uci-enabled") $(cat "$T/rd/ntp" 2>/dev/null)" "0 off"

# ---- L: set --locked
lset(){   # <how: right|nofd|other|busy>
	reset; echo "source=rtc rtc=ok set_uptime=-" > "$T/rd/time"; : > "$T/rd/time.lock"; : > "$T/other"
	case "$1" in
		right) ( exec 3>"$T/rd/time.lock"; flock -x 3; run set app --locked --rtc ok >/dev/null 2>&1; echo "rc=$?" );;
		nofd)  ( run set app --locked --rtc ok >/dev/null 2>&1; echo "rc=$?" );;
		other) ( exec 3>"$T/other"; flock -x 3; run set app --locked --rtc ok >/dev/null 2>&1; echo "rc=$?" );;
		busy)  ( exec 4>"$T/rd/time.lock"; flock -x 4; exec 3>"$T/rd/time.lock"; run set app --locked --rtc ok >/dev/null 2>&1; echo "rc=$?" );;
	esac; echo "v8=[$(v8)]"; }
ck "L right fd 3: written"                "$(lset right | tr '\n' ' ')" "rc=0 v8=[source=app rtc=ok set_uptime=1234] "
ck "L no fd 3: exit 2, unchanged"         "$(lset nofd | tr '\n' ' ')"  "rc=2 v8=[source=rtc rtc=ok set_uptime=-] "
ck "L fd 3 is another file: exit 2"       "$(lset other | tr '\n' ' ')" "rc=2 v8=[source=rtc rtc=ok set_uptime=-] "
ck "L fd 3 time.lock but not ours: exit 2" "$(lset busy | tr '\n' ' ')" "rc=2 v8=[source=rtc rtc=ok set_uptime=-] "
reset; : > "$T/rd/time.lock"; ( exec 3>"$T/rd/time.lock"; flock -x 3; run set app --locked --rtc failed >/dev/null 2>&1 )
ck "L rtc result carried" "$(v8)" "source=app rtc=failed set_uptime=1234"
reset; : > "$T/rd/time.lock"; ( exec 3>"$T/rd/time.lock"; flock -x 3; run set app --locked --rtc bogus >/dev/null 2>&1; echo "rc=$?" ) > "$T/o"
ck "L unknown rtc value refused" "$(cat "$T/o") v8=[$(v8)]" "rc=2 v8=[]"

# ---- N: NTP switch at boot
nb(){   # <marker: file|none|symlink|dir> <p6: mounted|no> <reset-pending: yes|no> <current enabled 0|1>
	reset; echo absent > "$T/rd/rtc"; echo "$4" > "$T/uci-enabled"
	case "$1" in file) : > "$T/opt/state/time-phone-set";; symlink) ln -s /etc/passwd "$T/opt/state/time-phone-set";;
		dir) mkdir "$T/opt/state/time-phone-set";; esac
	[ "$2" = no ] && : > "$T/mounts"; [ "$3" = yes ] && : > "$T/rd/reset-pending"
	run boot >/dev/null 2>&1
	echo "enabled=$(cat "$T/uci-enabled") ntp=$(cat "$T/rd/ntp" 2>/dev/null) sets=$(grep -c ' set ' "$T/uci.log" 2>/dev/null)"; }
ck "N marker file -> off"                    "$(nb file mounted no 1)"   "enabled=0 ntp=off sets=1"
ck "N no marker -> on"                       "$(nb none mounted no 0)"   "enabled=1 ntp=on sets=1"
ck "N marker symlink -> on"                  "$(nb symlink mounted no 0)" "enabled=1 ntp=on sets=1"
ck "N marker directory -> on"                "$(nb dir mounted no 0)"    "enabled=1 ntp=on sets=1"
ck "N p6 not mounted -> on"                  "$(nb file no no 0)"        "enabled=1 ntp=on sets=1"
ck "N reset-pending -> on (T32)"             "$(nb file mounted yes 0)"  "enabled=1 ntp=on sets=1"
ck "N already right -> no uci set"           "$(nb file mounted no 0)"   "enabled=0 ntp=off sets=0"
reset; : > "$T/opt/state/time-phone-set"; echo absent > "$T/rd/rtc"; run boot >/dev/null 2>&1
ck "N every uci set/commit uses -t RUNDIR/uci-time" \
   "$(grep -E ' (set|commit) ' "$T/uci.log" | grep -vc -- "-t $T/rd/uci-time")" 0

# ---- NO: ntp-off --locked
reset; : > "$T/rd/time.lock"; ( exec 3>"$T/rd/time.lock"; flock -x 3; run ntp-off --locked >/dev/null 2>&1; echo "rc=$?" ) > "$T/o"
ck "NO ntp-off: enabled 0, restart, RUNDIR/ntp off" \
   "$(cat "$T/o") enabled=$(cat "$T/uci-enabled") ntp=$(cat "$T/rd/ntp" 2>/dev/null) restart=$(grep -c 'sysntpd restart' "$T/uci.log")" \
   "rc=0 enabled=0 ntp=off restart=1"
reset; : > "$T/rd/time.lock"; echo "system.foo=bar" > "$T/ucistage/system"
( exec 3>"$T/rd/time.lock"; flock -x 3; run ntp-off --locked >/dev/null 2>&1; echo "rc=$?" ) > "$T/o"
ck "NO someone else's staged system change -> refused, nothing committed" \
   "$([ "$(cat "$T/o")" != rc=0 ] && echo refused) enabled=$(cat "$T/uci-enabled") commits=$(grep -c ' commit' "$T/uci.log" 2>/dev/null)" \
   "refused enabled=1 commits=0"
reset; ( run ntp-off --locked >/dev/null 2>&1; echo "rc=$?" ) > "$T/o"
ck "NO without fd 3 -> exit 2" "$(cat "$T/o") enabled=$(cat "$T/uci-enabled")" "rc=2 enabled=1"
# the default staging is trusted only as uci's own root 0700 directory (as halow-setkey / the helper do): a symlink or a
# group/other-readable dir counts as staged -> refused (at most a DoS: NTP stays as it is)
for kind in symlink mode755; do
	reset; : > "$T/rd/time.lock"; rm -rf "$T/ucistage"
	if [ $kind = symlink ]; then mkdir -p "$T/elsewhere"; chmod 700 "$T/elsewhere"; ln -s "$T/elsewhere" "$T/ucistage"
	else mkdir -m 755 "$T/ucistage"; fi
	( exec 3>"$T/rd/time.lock"; flock -x 3; run ntp-off --locked >/dev/null 2>&1; echo "rc=$?" ) > "$T/o"
	ck "NO staging dir is a $kind -> refused" "$([ "$(cat "$T/o")" != rc=0 ] && echo refused) enabled=$(cat "$T/uci-enabled")" "refused enabled=1"
	rm -rf "$T/ucistage"; mkdir -m 700 "$T/ucistage"
done

# ---- I: init script
if [ -f "$INIT" ]; then
	printf '#!%s sh\necho "called $*" >> "%s/init.log"\n' "$BB" "$T" > "$T/fake/batman-timesrc"; chmod 755 "$T/fake/batman-timesrc"
	sed -e "s#/usr/sbin/batman-timesrc#$T/fake/batman-timesrc#g" "$INIT" | sed '1d' > "$T/init"
	"$BB" sh -c ". $T/init; start" >/dev/null 2>&1; ck "I start() does nothing" "$(cat "$T/init.log" 2>/dev/null)" ""
	"$BB" sh -c ". $T/init; boot" >/dev/null 2>&1;  ck "I boot() runs 'boot'"   "$(cat "$T/init.log" 2>/dev/null)" "called boot"
	ck "I START=13" "$(grep -c '^START=13$' "$INIT")" 1
else
	ck "I init script exists" no yes
fi
summary timesrc-174
