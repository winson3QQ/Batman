#!/bin/bash
# tests/405/status-405.sh <halow-status> — #405 what the operator sees (design 405-signed-boot-design-v3.md §2.6, §2.8,
# §6a "halow-status 的槽狀態行", §8, §11; trace 405-trace.md rows C8, D5, D11, B5, K1, T14).
# Runs the product under busybox ash, no root, like tests/sl2/halow-status-posture-255.sh. Test-only edits of the
# copy: /boot, /opt/batdata, /proc/cmdline and the device tree point into the test dir. mount / umount / flock /
# batman-slot are stubs that log every call: halow-status must take no slot lock and mount nothing (C8).
#
# The flight-recorder event lines `batman-slot` writes (otalog_k SLOT …) and the SLOTS wording are fixed here
# (an interface between batman-slot and halow-status; recorded in the trace, row C8):
#   SLOT DISABLED slot=<X> how=full|kernel-only reason=<word>      the other slot was disabled (rule 3, verify, write)
#   SLOT DISABLE-FINISHED slot=<X>                                  boot-tidy finished a cut disable
#   SLOT WRITE-CUT slot=<X>                                         the other slot is I H B: cut after the last step
#   SLOT OUTER-UNWRITABLE slot=<X> why=two-names|size|no-space      rc 21: the slot's boot partition needs a reflash
#   SLOT EEPROM-UNVERIFIED ts=<n> cfg=<8 hex>                       rc 21: bootloader version/config not on the list
# Written before the code: on main every new case is expected to FAIL (halow-status reads none of these).
# Zero cases run = FAIL.
set -u
HS=$(readlink -f "${1:?usage: $0 <halow-status>}")
for t in busybox dash; do command -v $t >/dev/null || { echo "FAIL $t missing"; echo "405-STATUS cases=0 fails=1"; exit 1; }; done
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/run" "$T/boot" "$T/opt/log" "$T/opt/state" "$T/dt/chosen/bootloader" "$T/bin"
sed -e "s#/boot/#$T/boot/#g" -e "s#/opt/batdata#$T/opt#g" -e "s#/proc/cmdline#$T/cmdline#g" \
	-e "s#/proc/device-tree#$T/dt#g" "$HS" > "$T/hs"
for c in mount umount flock batman-slot; do
	printf '#!/bin/sh\necho "%s $*" >> "%s/calls"\n[ "%s" = batman-slot ] && exit 1\nexit 0\n' "$c" "$T" "$c" > "$T/bin/$c"; chmod 755 "$T/bin/$c"
done
echo "console=serial0 root=PARTUUID=3276af79-0000-4000-8000-000000000002 batman_slot=A" > "$T/cmdline"
printf '\000\000\000\000' > "$T/dt/chosen/bootloader/tryboot"
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
hs(){ : > "$T/calls"; PATH="$T/bin:$PATH" RUNDIR="$T/run" busybox sh "$T/hs" 2>/dev/null; }
ev(){ : > "$T/opt/log/ota-trace.log"; for l in "$@"; do echo "20261212-120000 boot=deadbeef up=30 $l" >> "$T/opt/log/ota-trace.log"; done; }
slots(){ hs | sed -n 's/^SLOTS *//p'; }
# want <desc> <ERE the SLOTS line must match> [<ERE it must not match>]
want(){ local d=$1 w=$2 x=${3:-} got; got=$(slots)
	grep -Eqi -- "$w" <<< "$got" || { no "$d: want /$w/, got [$got]"; return; }
	if [ -n "$x" ] && grep -Eqi -- "$x" <<< "$got"; then no "$d: must not match /$x/, got [$got]"; return; fi
	ok "$d"; }
# C8 runs the copy under dash as well: busybox ash runs its own mount applet before PATH, so a stub there sees nothing
nocalls(){ PATH="$T/bin:$PATH" RUNDIR="$T/run" dash "$T/hs" >/dev/null 2>&1; if [ -s "$T/calls" ]; then no "$1: halow-status called $(tr '\n' ';' < "$T/calls")"; else ok "$1"; fi; }

# ---- D5: the other slot is I H B (cut after step 8): content complete, update again
ev "SLOT WRITE-CUT slot=B"
want "D5 WRITE-CUT: the other slot's last update stopped at the last step, content complete, update again" 'last step.*complete.*update again' 'signed|verified boot'
nocalls "C8 WRITE-CUT: no mount, no flock, no batman-slot call"
# ---- D11: rc 21, the outer cannot be written
for why in two-names size no-space; do
	ev "SLOT OUTER-UNWRITABLE slot=B why=$why"
	want "D11 OUTER-UNWRITABLE ($why): slot B's boot partition needs a reflash" 'slot B.*reflash'
done
# ---- E (§2.6): bootloader not on the verified list
ev "SLOT EEPROM-UNVERIFIED ts=1800000000 cfg=0123abcd"
want "EEPROM-UNVERIFIED: bootloader version not verified, updates refused" 'bootloader.*not verified'
# ---- disable events
ev "SLOT DISABLED slot=B how=full reason=below-floor"
want "DISABLED full below-floor: the other slot is disabled, the next update rewrites it" 'slot B.*disabled.*next update'
ev "SLOT DISABLED slot=B how=kernel-only reason=below-floor"
want "DISABLED kernel-only (EEPROM off the list): says only the kernel layer was disabled" 'slot B.*disabled.*kernel'
ev "SLOT DISABLE-FINISHED slot=B"
want "DISABLE-FINISHED: a cut disable was finished this boot" 'slot B.*disabl.*finish'
nocalls "C8 every event: no mount, no flock, no batman-slot call"
# ---- the last event wins (halow-status reads the last slot line, as today)
ev "SLOT OUTER-UNWRITABLE slot=B why=size" "SLOT DISABLED slot=B how=full reason=verify-failed"
want "last event wins: DISABLED after OUTER-UNWRITABLE" 'disabled' 'reflash'

# ---- B5 / §2.8: the bypass marker, its content printable ASCII only, at most 120 bytes
ev; printf 'lab repair \033[31mRED\033[0m by tech\001\002' > "$T/boot/BATMAN-BYPASS"; head -c 300 /dev/zero | tr '\0' x >> "$T/boot/BATMAN-BYPASS"
out=$(hs)
if grep -qi 'bypass' <<< "$out"; then ok "B5 the bypass marker on /boot is reported"; else no "B5 the bypass marker on /boot is reported: no 'bypass' in the output"; fi
line=$(grep -i 'bypass' <<< "$out" | head -1)
if printf '%s' "$line" | LC_ALL=C grep -q '[^[:print:]]'; then no "B5 the bypass line carries only printable ASCII: [$(printf '%s' "$line" | od -c | head -2 | tr '\n' ' ')]"; else
	[ -n "$line" ] && ok "B5 the bypass line carries only printable ASCII" || no "B5 the bypass line carries only printable ASCII: no line"; fi
n=$(printf '%s' "$line" | tr -cd x | wc -c)
if [ -n "$line" ] && [ "$n" -le 120 ]; then ok "B5 at most 120 bytes of the marker are shown ($n x)"; else no "B5 at most 120 bytes of the marker are shown (got $n x, line [${line:0:60}…])"; fi
rm -f "$T/boot/BATMAN-BYPASS"

# ---- K1: nowhere "signed boot" / "verified boot" (level 2 enforces nothing), for every event above and the JSON
for l in "SLOT WRITE-CUT slot=B" "SLOT DISABLED slot=B how=full reason=below-floor" "SLOT EEPROM-UNVERIFIED ts=1 cfg=00000000" "SLOT OUTER-UNWRITABLE slot=B why=size"; do
	ev "$l"; js=$(PATH="$T/bin:$PATH" RUNDIR="$T/run" busybox sh "$T/hs" json 2>/dev/null); o=$(hs; echo "$js")
	if ! grep -q '"health"' <<< "$js"; then no "K1 [$l]: the json output is missing (nothing checked)"
	elif grep -Eqi 'signed[ -]boot|verified[ -]boot|secure[ -]boot' <<< "$o"; then no "K1 [$l]: output claims signed/verified/secure boot"; else ok "K1 [$l]: no signed/verified/secure boot claim"; fi
done

echo "405-STATUS cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
