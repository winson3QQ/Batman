#!/bin/bash
# tests/rtc174/batclock-174.sh [feed/batman-provision/files] — #174 design v5 D1 / O6, trace rows F1, S3 (offline),
# I1 (writer side). Runs the real /usr/sbin/batclock under busybox sh with only the node's applets (lib.sh) and fakes:
#   i2ctransfer  answers from a script of replies ($T/replies: one line per call, "err" or the 19 register bytes)
#   sleep        plays the kernel: after `new_device` it creates rtc0 (hctosys, since_epoch) when the case says the
#                driver binds; after `delete_device` it removes rtc0
#   date         logs `date -s`
#   B1  rtc0 already there, valid -> other-rtc, no I2C traffic
#   B2  rtc0 already there, since_epoch < BUILD -> other-stale, clock set to BUILD                      (O6)
#   B3  no /dev/i2c-1 -> absent
#   B4  read fails twice -> absent (NACK and other errors share one errno on bcm2835), exactly 2 reads
#   B5  read fails once, then a valid DS3231 image, driver binds -> present
#   B6  register image invalid twice (month 0x13) -> probe-failed, no new_device
#   B7  valid image, driver never binds -> probe-failed after 2 new_device, delete_device written
#   B8  binds, hctosys=1, since_epoch < BUILD -> present-stale, clock set to BUILD (not compared via `date`) (O6)
#   B9  rebind when RUNDIR/rtc=present -> exit 2, nothing done
#   B10 rebind when RUNDIR/rtc=probe-failed and the driver binds -> exit 0, RUNDIR/rtc=present
#   B11 init script: START=11, boot() runs `batclock boot`
#   B12 boot twice in one boot (first-boot path: 95-batman-storage runs it in S10, then S11 again): the second run
#       keeps the first result (present, not other-rtc) and touches no I2C; same for absent and present-stale
#   B13 95-batman-storage (both copies): step 5 runs `batclock boot` before batdata-mount's boot, so the first boot's
#       records are stamped after the RTC set the clock (found on 47ee 2026-12-11: boot-reasons 20261211-000010)
#   B14 #532: with logger failing (no logd yet: S10 / S11), the line still reaches the kernel log (/dev/kmsg); rc and
#       RUNDIR/rtc as without it
#   B15 #532: with logger working, both copies; the second run of a boot writes "already ran" to the kernel log too
#   B16 #532: /dev/kmsg cannot be opened: boot as without it, the logger copy is there, stderr stays empty
# Written before the code: on main 85981b4d there is no batclock -> every row FAILs.
set -u
F=$(readlink -f "${1:-$(dirname "$0")/../../feed/batman-provision/files}")
. "$(dirname "$0")/lib.sh"
SRC=$F/usr/sbin/batclock; INIT=$F/etc/init.d/batclock
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/fake" "$T/rd" "$T/i2c" "$T/rtc"; chmod 700 "$T/rd"
BUILD=1765324800
printf 'FLOOR=1735689600\nCEIL=4102444800\nBUILD=%s\n' $BUILD > "$T/bounds"
GOOD="0x00 0x30 0x10 0x03 0x10 0x12 0x26 0x00 0x00 0x00 0x00 0x00 0x00 0x00 0x1c 0x00 0x00 0x19 0x40"
BADM="0x00 0x30 0x10 0x03 0x10 0x13 0x26 0x00 0x00 0x00 0x00 0x00 0x00 0x00 0x1c 0x00 0x00 0x19 0x40"
cat > "$T/fake/i2ctransfer" <<EOF
#!$BB sh
echo "i2ctransfer \$*" >> "$T/i2c.log"
n=\$(grep -c . "$T/i2c.log"); r=\$(sed -n "\${n}p" "$T/replies")
[ -z "\$r" ] && r=err
[ "\$r" = err ] && { echo "Error: Sending messages failed: Remote I/O error" >&2; exit 1; }
echo "\$r"
EOF
cat > "$T/fake/sleep" <<EOF
#!$BB sh
if [ -s "$T/i2c/new_device" ] && [ -e "$T/binds" ] && [ ! -e "$T/rtc/rtc0" ]; then
	mkdir -p "$T/rtc/rtc0"; cat "$T/hctosys" > "$T/rtc/rtc0/hctosys"; cat "$T/since" > "$T/rtc/rtc0/since_epoch"
fi
if [ -s "$T/i2c/delete_device" ]; then rm -rf "$T/rtc/rtc0"; : > "$T/i2c/delete_device"; : > "$T/i2c/new_device"; fi
EOF
printf '#!%s sh\necho "date $*" >> "%s/date.log"\n' "$BB" "$T" > "$T/fake/date"
printf '#!%s sh\n[ -e "%s/logger-fail" ] && exit 1\necho "$*" >> "%s/log"\n' "$BB" "$T" "$T" > "$T/fake/logger"
chmod 755 "$T/fake/"*
sed -e "s#^RUNDIR=/tmp/run/batman#RUNDIR=$T/rd#" "$F/usr/lib/batman/rundir.sh" > "$T/rundir.sh"
if [ ! -f "$SRC" ]; then ck "batclock exists" no yes; summary batclock-174; exit 1; fi
prep_script "$SRC" "$T/batclock" "$T/fake" -e "s#/dev/i2c-1#$T/dev-i2c-1#g" \
    -e "s#/sys/bus/i2c/devices/i2c-1#$T/i2c#g" -e "s#/sys/class/rtc#$T/rtc#g" \
    -e "s#/usr/share/batman/time-bounds#$T/bounds#g" -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g" \
    -e "s#> /dev/kmsg#>> $T/kmsg#g"  # /dev/kmsg is a device (one write = one record); a file here, so append
# #532: the copy must not write the host's real kernel log (the sed above has to have matched)
if grep -q '/dev/kmsg' "$T/batclock"; then ck "test copy has no /dev/kmsg left" no yes; summary batclock-174; exit 1; fi
# wrap the i2c sysfs writes: new_device / delete_device are plain files here, so log them as well
run(){ env -i PATH=/usr/bin:/bin "$BB" sh "$T/batclock" "$@"; }
reset(){ rm -rf "$T/rd"/* "$T/rtc"/* "$T/i2c"/* "$T"/*.log "$T/binds" "$T/replies" "$T/kmsg" "$T/log" "$T/logger-fail"; : > "$T/dev-i2c-1"
	: > "$T/i2c/new_device"; : > "$T/i2c/delete_device"; echo 1 > "$T/hctosys"; echo 1790000000 > "$T/since"; }
res(){ cat "$T/rd/rtc" 2>/dev/null; }
reads(){ grep -c . "$T/i2c.log" 2>/dev/null || echo 0; }

# B1 / B2
reset; mkdir -p "$T/rtc/rtc0"; echo 1 > "$T/rtc/rtc0/hctosys"; echo 1790000000 > "$T/rtc/rtc0/since_epoch"; run boot >/dev/null 2>&1
ck "B1 rtc0 already there -> other-rtc, no I2C" "$(res) reads=$(reads)" "other-rtc reads=0"
reset; mkdir -p "$T/rtc/rtc0"; echo 1 > "$T/rtc/rtc0/hctosys"; echo 1700000000 > "$T/rtc/rtc0/since_epoch"; run boot >/dev/null 2>&1
ck "B2 rtc0 earlier than BUILD -> other-stale, clock = BUILD" "$(res) $(cat "$T/date.log" 2>/dev/null)" "other-stale date -s @$BUILD"
# B3
reset; rm -f "$T/dev-i2c-1"; run boot >/dev/null 2>&1
ck "B3 no /dev/i2c-1 -> absent" "$(res)" absent
# B4
reset; printf 'err\nerr\n' > "$T/replies"; run boot >/dev/null 2>&1
ck "B4 two read errors -> absent, 2 reads" "$(res) reads=$(reads)" "absent reads=2"
# B5
reset; printf 'err\n%s\n' "$GOOD" > "$T/replies"; touch "$T/binds"; run boot >/dev/null 2>&1
ck "B5 error then valid, binds -> present" "$(res) new=$(cat "$T/i2c/new_device")" "present new=ds3231 0x68"
# B6
reset; printf '%s\n%s\n' "$BADM" "$BADM" > "$T/replies"; run boot >/dev/null 2>&1
ck "B6 invalid image twice -> probe-failed, no new_device" "$(res) new=[$(cat "$T/i2c/new_device")]" "probe-failed new=[]"
# B7
reset; printf '%s\n' "$GOOD" > "$T/replies"; run boot >/dev/null 2>&1
ck "B7 never binds -> probe-failed, no rtc0 left" "$(res) rtc0=$([ -e "$T/rtc/rtc0" ] && echo yes || echo no)" "probe-failed rtc0=no"
# B8
reset; printf '%s\n' "$GOOD" > "$T/replies"; touch "$T/binds"; echo 1700000000 > "$T/since"; run boot >/dev/null 2>&1
ck "B8 binds, RTC earlier than BUILD -> present-stale, clock = BUILD" "$(res) $(cat "$T/date.log" 2>/dev/null)" "present-stale date -s @$BUILD"
# B9 / B10
reset; echo present > "$T/rd/rtc"; run rebind >/dev/null 2>&1; rc=$?
ck "B9 rebind when present -> exit 2, nothing" "rc=$rc reads=$(reads) $(res)" "rc=2 reads=0 present"
reset; echo probe-failed > "$T/rd/rtc"; printf '%s\n' "$GOOD" > "$T/replies"; touch "$T/binds"; run rebind >/dev/null 2>&1; rc=$?
ck "B10 rebind when probe-failed, binds -> exit 0, present" "rc=$rc $(res)" "rc=0 present"
# B11
if [ -f "$INIT" ]; then
	ck "B11 START=11" "$(grep -c '^START=11$' "$INIT")" 1
	printf '#!%s sh\necho "called $*" >> "%s/init.log"\n' "$BB" "$T" > "$T/fake/batclock"; chmod 755 "$T/fake/batclock"
	sed -e "s#/usr/sbin/batclock#$T/fake/batclock#g" "$INIT" | sed '1d' > "$T/init"
	"$BB" sh -c ". $T/init; boot" >/dev/null 2>&1; ck "B11 boot() runs 'batclock boot'" "$(cat "$T/init.log" 2>/dev/null)" "called boot"
else
	ck "B11 init script exists" no yes
fi
# B12: the same boot, twice (RUNDIR/rtc is per boot: tmpfs)
for c in present absent present-stale; do
	reset
	case $c in
		present) printf '%s\n' "$GOOD" > "$T/replies"; touch "$T/binds" ;;
		absent) printf 'err\nerr\n' > "$T/replies" ;;
		present-stale) printf '%s\n' "$GOOD" > "$T/replies"; touch "$T/binds"; echo 1700000000 > "$T/since" ;;
	esac
	run boot >/dev/null 2>&1; r1=$(res); n1=$(reads); d1=$(grep -c . "$T/date.log" 2>/dev/null || echo 0)
	run boot >/dev/null 2>&1; r2=$(res); n2=$(reads); d2=$(grep -c . "$T/date.log" 2>/dev/null || echo 0)
	ck "B12 boot twice ($c): second run keeps the result, no I2C, no clock set" "$r1 -> $r2 reads +$((n2 - n1)) date +$((d2 - d1))" "$c -> $c reads +0 date +0"
done
# B13: step 5 of the first-boot storage script (both copies) runs batclock before batdata-mount's boot
for s95 in "$F/etc/uci-defaults/95-batman-storage" "$F/../../../deploy/provisioning/uci-defaults/95-batman-storage"; do
	case $s95 in */deploy/*) nm="deploy copy";; *) nm="feed copy";; esac
	[ -f "$s95" ] || { ck "B13 $nm exists" no yes; continue; }
	lb=$(grep -n '^\[ -x /usr/sbin/batclock \] && /usr/sbin/batclock boot' "$s95" | head -1 | cut -d: -f1)
	li=$(grep -n '^"\$INIT" boot$' "$s95" | head -1 | cut -d: -f1)
	ok=no; [ -n "$lb" ] && [ -n "$li" ] && [ "$lb" -lt "$li" ] && ok=yes
	ck "B13 $nm: batclock boot (line ${lb:-none}) before \"\$INIT\" boot (line ${li:-none})" "$ok" yes
done
# B14 (#532): logd not up yet -> the kernel log still gets the line; the result and rc are unchanged
reset; printf "%s\n" "$GOOD" > "$T/replies"; touch "$T/binds"; : > "$T/logger-fail"; run boot >/dev/null 2>&1; rc=$?
k=$(grep -c '^batclock: rtc: present$' "$T/kmsg" 2>/dev/null || echo 0)
ck "B14 logger failing: kmsg has 'batclock: rtc: present', rc 0, RUNDIR/rtc=present" "kmsg=$k rc=$rc $(res)" "kmsg=1 rc=0 present"
# B15 (#532): logger working -> both copies; a second run in the same boot logs "already ran" to the kernel log as well
reset; printf "%s\n" "$GOOD" > "$T/replies"; touch "$T/binds"; run boot >/dev/null 2>&1; run boot >/dev/null 2>&1
l=$(grep -c '^-t batclock rtc: present$' "$T/log" 2>/dev/null || echo 0); k=$(grep -c '^batclock: rtc: present$' "$T/kmsg" 2>/dev/null || echo 0)
a=$(grep -c '^batclock: boot: already ran this boot (rtc: present), not again$' "$T/kmsg" 2>/dev/null || echo 0)
ck "B15 logger working: logger and kmsg both have the result; the second run's 'already ran' is in kmsg" "logger=$l kmsg=$k already=$a" "logger=1 kmsg=1 already=1"
# B16 (#532): the kernel log cannot be opened -> boot and rebind behave as before, the logger copy is there, nothing on
# stderr (the 2>/dev/null comes before the > in log(), so a failed open is silent too)
sed "s#>> $T/kmsg#> $T/nodir/kmsg#g" "$T/batclock" > "$T/batclock-nokmsg"
reset; printf "%s\n" "$GOOD" > "$T/replies"; touch "$T/binds"
e=$(env -i PATH=/usr/bin:/bin "$BB" sh "$T/batclock-nokmsg" boot 2>&1 >/dev/null); rc=$?
l=$(grep -c '^-t batclock rtc: present$' "$T/log" 2>/dev/null || echo 0)
ck "B16 kmsg unwritable: boot rc 0, RUNDIR/rtc=present, logger copy, stderr empty" "rc=$rc $(res) logger=$l stderr=[$e]" "rc=0 present logger=1 stderr=[]"
summary batclock-174
