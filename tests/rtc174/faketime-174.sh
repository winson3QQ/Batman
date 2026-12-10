#!/bin/bash
# tests/rtc174/faketime-174.sh [feed/batman-provision/files] — #174 design v5 D9 / O1 / O6, trace rows I1, I2, I8, C7,
# S1-S3 (offline part), F2 (restore results). Runs the real /usr/sbin/batman-faketime under busybox sh with only the
# node's applets (lib.sh) and fakes for date / mount / logger, paths rewritten into a temp dir.
#   E1  environment FAKETIME_FLOOR / FAKETIME_CEIL / FAKETIME_INTERVAL are ignored: a small CEIL must not let a plain
#       save move the floor backwards (today: it does, batman-faketime:16-18,31)
#   E2  restore with a valid RTC (rtc0/hctosys=1, RUNDIR/rtc=present) does not advance; result "unchanged"     (O1)
#   E3  restore with RUNDIR/rtc=present-stale advances to the floor; result "advanced <from> <to>"             (O6)
#   E4  restore with rtc0/hctosys=1 but RUNDIR/rtc missing advances (fail-closed)                              (v5 rev #6)
#   E5  restore without rtc0: floor later -> advanced; floor earlier -> unchanged
#   E6  restore result nofloor: p6 not mounted / no floor file / malformed value
#   E7  restore when `date -s` fails -> unchanged
#   E8  save takes RUNDIR/faketime.lock with bounded retries: held by someone else -> --strict rc!=0 within 10 s,
#       file unchanged; without --strict rc 0
#   E9  save removes leftover "$FILE".tmp.*
#   E10 save --strict with p6 not mounted -> rc!=0; plain save rc 0
#   E11 save --force writes a value lower than the floor
# Written before the code: on main 85981b4d E1, E2, E4 (no result file), E3..E7 (no result file), E8, E9, E10 FAIL.
set -u
F=$(readlink -f "${1:-$(dirname "$0")/../../feed/batman-provision/files}")
. "$(dirname "$0")/lib.sh"
T=$(mktemp -d); trap 'pkill -P $$ 2>/dev/null; rm -rf "$T"' EXIT
mkdir -p "$T/fake" "$T/opt" "$T/rd" "$T/sys/rtc0"; chmod 700 "$T/rd"
FLOOR=1735689600; CEIL=4102444800; BUILD=1765324800   # BUILD = 2025-12-10 for the test
printf 'FLOOR=%s\nCEIL=%s\nBUILD=%s\n' $FLOOR $CEIL $BUILD > "$T/bounds"

# fakes: date reads/sets $T/clock (epoch s); mount prints $T/mounts; logger appends $T/log
cat > "$T/fake/date" <<EOF
#!$BB sh
case "\$1" in
	+%s) cat "$T/clock";;
	-s) [ -e "$T/date-fail" ] && exit 1; v=\${2#@}; echo "\$v" > "$T/clock";;
	*) echo "2026-01-01T00:00:00Z";;
esac
EOF
printf '#!%s sh\ncat "%s/mounts"\n' "$BB" "$T" > "$T/fake/mount"
printf '#!%s sh\necho "$*" >> "%s/log"\n' "$BB" "$T" > "$T/fake/logger"
chmod 755 "$T/fake/"*
sed -e "s#^RUNDIR=/tmp/run/batman#RUNDIR=$T/rd#" "$F/usr/lib/batman/rundir.sh" > "$T/rundir.sh"
prep_script "$F/usr/sbin/batman-faketime" "$T/faketime" "$T/fake" -e "s#/opt/batdata#$T/opt#g" \
    -e "s#/usr/share/batman/time-bounds#$T/bounds#g" -e "s#/sys/class/rtc/rtc0#$T/sys/rtc0#g" \
    -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g"
run(){ env -i PATH=/usr/bin:/bin "$@" "$BB" sh "$T/faketime" "${ARGS[@]}"; }
mounted(){ echo "/dev/mmcblk0p6 $T/opt ext4 rw 0 0" > "$T/mounts"; }
unmounted(){ : > "$T/mounts"; }
reset(){ rm -rf "$T/opt"/.faketime* "$T/rd"/* "$T/sys/rtc0"/* "$T/date-fail"; mounted; }
result(){ cat "$T/rd/faketime-restore" 2>/dev/null; }

# E1
reset; echo 1800000000 > "$T/opt/.faketime"; echo 1790000000 > "$T/clock"
ARGS=(save); run FAKETIME_CEIL=1790000001 FAKETIME_FLOOR=1 FAKETIME_INTERVAL=1 >/dev/null 2>&1
ck "E1 env FAKETIME_CEIL/FLOOR ignored: floor not moved back" "$(cat "$T/opt/.faketime")" 1800000000

# E2 / E3 / E4 / E5
restore_case(){   # <hctosys: 1|0|none> <RUNDIR/rtc value or -> <floor> <clock>
	reset; [ "$1" != none ] && echo "$1" > "$T/sys/rtc0/hctosys"
	[ "$2" != - ] && echo "$2" > "$T/rd/rtc"
	echo "$3" > "$T/opt/.faketime"; echo "$4" > "$T/clock"
	ARGS=(restore); run >/dev/null 2>&1; echo "clock=$(cat "$T/clock") result=[$(result)]"; }
ck "E2 valid RTC: floor later is not applied"      "$(restore_case 1 present 1800000000 1790000000)"       "clock=1790000000 result=[unchanged]"
ck "E2 valid other RTC: floor later is not applied" "$(restore_case 1 other-rtc 1800000000 1790000000)"    "clock=1790000000 result=[unchanged]"
ck "E3 present-stale: floor applied"               "$(restore_case 1 present-stale 1800000000 1765324800)" "clock=1800000000 result=[advanced 1765324800 1800000000]"
ck "E3 other-stale: floor applied"                 "$(restore_case 1 other-stale 1800000000 1765324800)"   "clock=1800000000 result=[advanced 1765324800 1800000000]"
ck "E4 hctosys=1 but RUNDIR/rtc missing: fail-closed, floor applied" "$(restore_case 1 - 1800000000 1790000000)" "clock=1800000000 result=[advanced 1790000000 1800000000]"
ck "E4 hctosys=0 (OSF=1): floor applied"           "$(restore_case 0 present 1800000000 1790000000)"       "clock=1800000000 result=[advanced 1790000000 1800000000]"
ck "E5 no rtc0, floor later: advanced"             "$(restore_case none absent 1800000000 1790000000)"     "clock=1800000000 result=[advanced 1790000000 1800000000]"
ck "E5 no rtc0, floor earlier: unchanged"          "$(restore_case none absent 1780000000 1790000000)"     "clock=1790000000 result=[unchanged]"

# E6
reset; unmounted; echo 1790000000 > "$T/clock"; ARGS=(restore); run >/dev/null 2>&1
ck "E6 p6 not mounted: nofloor" "$(result)" nofloor
reset; echo 1790000000 > "$T/clock"; ARGS=(restore); run >/dev/null 2>&1
ck "E6 no floor file: nofloor" "$(result)" nofloor
reset; echo garbage > "$T/opt/.faketime"; echo 1790000000 > "$T/clock"; ARGS=(restore); run >/dev/null 2>&1
ck "E6 malformed floor: nofloor" "$(result)" nofloor
# E7
reset; echo 1800000000 > "$T/opt/.faketime"; echo 1790000000 > "$T/clock"; touch "$T/date-fail"
ARGS=(restore); run >/dev/null 2>&1
ck "E7 date -s fails: unchanged" "$(result) clock=$(cat "$T/clock")" "unchanged clock=1790000000"

# E8: someone else holds RUNDIR/faketime.lock
reset; echo 1700000000 > "$T/opt/.faketime"; echo 1800000000 > "$T/clock"
( exec 9>"$T/rd/faketime.lock"; flock -x 9; sleep 30 ) & holder=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do [ -e "$T/rd/faketime.lock" ] && break; sleep 0.2; done; sleep 0.3
s=$(date +%s); ARGS=(save --strict); run >/dev/null 2>&1; rc=$?; e=$(( $(date +%s) - s ))
ck "E8 lock held: save --strict fails" "$([ $rc -ne 0 ] && echo nonzero)" nonzero
ck "E8 lock held: bounded wait (<= 10 s)" "$([ $e -le 10 ] && echo bounded)" bounded
ck "E8 lock held: floor unchanged" "$(cat "$T/opt/.faketime")" 1700000000
ARGS=(save); run >/dev/null 2>&1; ck "E8 lock held: plain save rc 0" "$?" 0
kill $holder 2>/dev/null; wait $holder 2>/dev/null
# E9
reset; echo 1700000000 > "$T/opt/.faketime"; echo x > "$T/opt/.faketime.tmp.4242"; echo 1800000000 > "$T/clock"
ARGS=(save); run >/dev/null 2>&1
ck "E9 leftover tmp removed, floor saved" "$(ls -a "$T/opt" | grep -c 'tmp\.') $(cat "$T/opt/.faketime")" "0 1800000000"
# E10
reset; unmounted; echo 1800000000 > "$T/clock"
ARGS=(save --strict); run >/dev/null 2>&1; ck "E10 --strict, p6 not mounted: rc!=0" "$([ $? -ne 0 ] && echo nonzero)" nonzero
ARGS=(save); run >/dev/null 2>&1; ck "E10 plain, p6 not mounted: rc 0" "$?" 0
# E11
reset; echo 1800000000 > "$T/opt/.faketime"; echo 1790000000 > "$T/clock"
ARGS=(save --force --strict); run >/dev/null 2>&1
ck "E11 --force writes lower value" "$(cat "$T/opt/.faketime")" 1790000000

summary faketime-174
