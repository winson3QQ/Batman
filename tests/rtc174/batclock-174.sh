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
printf '#!%s sh\necho "$*" >> "%s/log"\n' "$BB" "$T" > "$T/fake/logger"
chmod 755 "$T/fake/"*
sed -e "s#^RUNDIR=/tmp/run/batman#RUNDIR=$T/rd#" "$F/usr/lib/batman/rundir.sh" > "$T/rundir.sh"
if [ ! -f "$SRC" ]; then ck "batclock exists" no yes; summary batclock-174; exit 1; fi
prep_script "$SRC" "$T/batclock" "$T/fake" -e "s#/dev/i2c-1#$T/dev-i2c-1#g" \
    -e "s#/sys/bus/i2c/devices/i2c-1#$T/i2c#g" -e "s#/sys/class/rtc#$T/rtc#g" \
    -e "s#/usr/share/batman/time-bounds#$T/bounds#g" -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g"
# wrap the i2c sysfs writes: new_device / delete_device are plain files here, so log them as well
run(){ env -i PATH=/usr/bin:/bin "$BB" sh "$T/batclock" "$@"; }
reset(){ rm -rf "$T/rd"/* "$T/rtc"/* "$T/i2c"/* "$T"/*.log "$T/binds" "$T/replies"; : > "$T/dev-i2c-1"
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
summary batclock-174
