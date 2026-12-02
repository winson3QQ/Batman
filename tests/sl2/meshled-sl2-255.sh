#!/bin/bash
# tests/sl2/meshled-sl2-255.sh — meshled's #255 states (SL-2 design §6.1 "恢復" / r9 §7 燈號; trace §8): on an image with
# batconverge (/rom or /etc) the red LED tells a field operator
#   LOCKED  (p_pulse, a short wink every 2 s) — locked on purpose: factory-pending, f1, an f5 other than internal, or
#           the radio closed this boot (RUNDIR/closed): nothing to fix by hand
#   FAULT + "wireless-refused" — needs a reboot: f5 internal, no settled verdict, or a valid node whose wireless gate
#           refuses (wireless-verified missing / another boot's / hash differs) and that was not closed on purpose
#   (otherwise the old checks decide: OK / BOOTING / FAULT)
# A v1.6 image (no batconverge) is unchanged. `sl2_led` and `apply` are taken from the real file with their fixed paths
# pointed into a temp tree. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
M=${MESHLED:-$R/feed/batman-provision/files/usr/bin/meshled}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -m 700 "$T/rd"; mkdir -p "$T/rom/etc/init.d" "$T/etc/init.d" "$T/etc/config" "$T/bin"
# uci stub: `uci -q get wireless.radio1.disabled` answers from the fixture file (as meshled's other checks ask uci)
printf '#!/bin/sh\ngrep -q "option disabled 1" %s/etc/config/wireless && echo 1\n' "$T" > "$T/bin/uci"; chmod +x "$T/bin/uci"
fn=$(sed -n '/^sl2_led()/,/^}/p' "$M")
[ -n "$fn" ] || { echo "FAIL sl2_led not found in $M"; exit 1; }
ap=$(sed -n '/^apply()/,/^}/p' "$M")
fn=$(printf '%s\n' "$fn" | sed -e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" \
	-e "s# /etc/init.d/batconverge# $T/etc/init.d/batconverge#g" -e "s# /etc/config/wireless# $T/etc/config/wireless#g" \
	-e "s#/tmp/.uci/wireless#$T/tmp/.uci/wireless#g")
printf 'config wifi-device radio1\n' > "$T/etc/config/wireless"
H=$(sha256sum "$T/etc/config/wireless" | cut -d' ' -f1)
BID=$(cat /proc/sys/kernel/random/boot_id)
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
led(){ # <verdict|-> <verified|-> <closed|->
	rm -f "$T/rd/verdict" "$T/rd/wireless-verified" "$T/rd/closed"
	[ "$1" = - ] || printf '%b' "$1" > "$T/rd/verdict"
	[ "$2" = - ] || printf '%b' "$2" > "$T/rd/wireless-verified"
	[ "$3" = - ] || printf '%b' "$3" > "$T/rd/closed"
	PATH="$T/bin:$PATH" bash -c "MLDIR=$T/rd; RUNDIR=$T/rd; $fn
sl2_led"
}
where(){ rm -f "$T/rom/etc/init.d/batconverge" "$T/etc/init.d/batconverge"; case "$1" in rom) : > "$T/rom/etc/init.d/batconverge" ;; etc) : > "$T/etc/init.d/batconverge" ;; esac; }
OK="$BID $H\n"
where rom
ck "valid, verified"                       "$(led "v1 $BID valid\n" "$OK" -)" ""
mkdir -p "$T/tmp/.uci"; echo x > "$T/tmp/.uci/wireless"
ck "valid, verified, staged delta (code review #6)" "$(led "v1 $BID valid\n" "$OK" -)" refused
rm -f "$T/tmp/.uci/wireless"
# valid with the mesh radio off by design (not a member, or the operator's radio-off in R): locked, not a fault
printf 'config wifi-device radio1\n\toption disabled 1\n' > "$T/etc/config/wireless"; H1=$(sha256sum "$T/etc/config/wireless" | cut -d' ' -f1)
ck "valid, verified, mesh radio off by design" "$(led "v1 $BID valid\n" "$BID $H1\n" -)" locked
printf 'config wifi-device radio1\n' > "$T/etc/config/wireless"
ck "valid, no wireless-verified"           "$(led "v1 $BID valid\n" - -)" refused
ck "valid, hash differs"                   "$(led "v1 $BID valid\n" "$BID 00\n" -)" refused
ck "valid, closed this boot"               "$(led "v1 $BID valid\n" - "$BID revoke\n")" locked
ck "f5 internal"                           "$(led "v1 $BID f5 internal\n" "$OK" -)" refused
ck "no verdict"                            "$(led - - -)" refused
ck "verdict of another boot"               "$(led "v1 other valid\n" "$OK" -)" refused
ck "factory-pending"                       "$(led "v1 $BID factory-pending\n" "$OK" -)" locked
ck "f1"                                    "$(led "v1 $BID f1\n" "$OK" -)" locked
ck "f5 broken"                             "$(led "v1 $BID f5 broken\n" "$OK" -)" locked
where etc
ck "batconverge only in /etc: f1 locked"   "$(led "v1 $BID f1\n" "$OK" -)" locked
where none
ck "v1.6 image: no #255 state"             "$(led - - -)" ""
# the LOCKED pattern is its own (not a FAULT / BOOTING / OK one)
pat=$(bash -c "p_off(){ echo off; }; p_solid(){ echo solid; }; p_wink(){ echo wink; }; p_1hz(){ echo 1hz; }; p_2hz5(){ echo 2hz5; }; p_5hz(){ echo 5hz; }; p_pulse(){ echo pulse; }
LED_RED=r; LED_GRN=g; $ap
apply LOCKED DARK" | head -1)
ck "LOCKED red pattern is the pulse" "$pat" pulse
echo "meshled-sl2-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
