#!/bin/bash
# tests/rtc174/bench/t22-ota-174.sh <node> <payload.tar.gz of the #174 image> <its BATMAN_VERSION>
# #174 T22 (trace L2): an OLD card (an image without #174, committed, claimed) is upgraded to the #174 image, and
# T6's trial row: time.set during the uncommitted trial is refused. Bench only (sysupgrade with the bench
# allow-no-maint flag, a bench rom). Base state: the node runs the OLD image committed and is UNCLAIMED; it is
# claimed here with a key made for the run, and reset (unclaimed) at the end. Uses scripts/dv/owner-reset-255.sh (or_*)
# and a provclient with time-set (DV_PROV_TOOLS). The node is reached over link-local (its address changes per slot).
# First run: 47ee, build 9 -> build 11, 2026-12-11.
set -u
n=${1:?node (link-local is fine)}; pay=${2:?payload}; ver=${3:?version of the payload}
R=$(cd "$(dirname "$0")/../../.." && pwd)
# shellcheck source=scripts/dv/owner-reset-255.sh
. "$R/scripts/dv/owner-reset-255.sh"
P=0; F=0
pass(){ echo "PASS $*"; P=$((P+1)); }
fail(){ echo "FAIL $*"; F=$((F+1)); }
facts(){ or_ssh "$n" 20 'echo "ver=$(sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build) slot=$(batman-slot active) trial=$(batman-slot is-trial >/dev/null; echo $?) verdict=$(cut -d" " -f3 /tmp/run/batman/verdict) rtc=[$(cat /tmp/run/batman/rtc 2>/dev/null)] hctosys=$(cat /sys/class/rtc/rtc0/hctosys 2>/dev/null) time=[$(cat /tmp/run/batman/time 2>/dev/null)] restore=[$(cat /tmp/run/batman/faketime-restore 2>/dev/null)] ntp=$(uci -q get system.ntp.enabled)/$(cat /tmp/run/batman/ntp 2>/dev/null) ntpd=$(pgrep -x ntpd >/dev/null && echo run || echo stop) marker=$([ -f /opt/batdata/state/time-phone-set ] && echo yes || echo no) floor=$(cat /opt/batdata/.faketime) sys=$(date +%s)"'; }

s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; exit 1; }
p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; exit 1 ;; esac
OR_PCD=${p% *}; kd=${p#* }
for k in owner enc; do
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/$k.pem' > '$kd/$k.pub'" >/dev/null 2>&1
done
ow=$(or_wsl cat "$kd/owner.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc.pub" | tr -d '\r')
f0=$(facts); echo "old card: $f0 host=$(date +%s)"
case "$f0" in *"verdict=f1 "*) ;; *) echo "FAIL needs the old image, unclaimed"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1 ;; esac
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" claim "$ow" "$en")
grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the claim on the old image: [$(tr '\n' '|' <<< "$o" | cut -c1-200)]"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1; }
v=$(or_wait "$n" valid "$OR_BOOTWAIT") || { echo "FAIL not valid after the claim: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
pass "old image claimed ($v)"
# upgrade: the trial is held (no commit) so T6's trial row can be sent; the deadline revert stays armed
timeout 300 ssh "${OR_SSHO[@]}" "root@$n" 'cat > /tmp/t22.tar.gz' < "$pay" || { echo "FAIL could not copy the payload"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
or_ssh "$n" 30 "echo '$ver' > /opt/batdata/state/autocommit-hold-commit; echo 1800 > /opt/batdata/state/autocommit.timeout; touch /tmp/batman-slot.allow-no-maint; chmod 600 /tmp/batman-slot.allow-no-maint; sync; (sysupgrade -n /tmp/t22.tar.gz > /opt/batdata/sysup-t22.log 2>&1 &) ; sleep 2; echo started" >/dev/null
sleep 90
for i in $(seq 1 60); do f1=$(facts 2>/dev/null); case "$f1" in *"ver=$ver "*) break ;; esac; sleep 10; done
echo "new image, trial boot: $f1 host=$(date +%s)"
case "$f1" in *"ver=$ver "*"trial=0 "*) pass "booted the new image as an uncommitted trial" ;; *) fail "not on the new image's trial: $f1" ;; esac
case "$f1" in *"rtc=[present] hctosys=1 time=[source=rtc rtc=ok"*) pass "first boot of #174 on the old card: the DS3231 is bound and used (V8 source=rtc rtc=ok)" ;; *) fail "first boot RTC facts: $f1" ;; esac
case "$f1" in *"restore=[unchanged]"*) pass "the old image's floor file is read, and a valid RTC wins (unchanged)" ;; *) fail "faketime restore on the first boot: $f1" ;; esac
case "$f1" in *"ntp=1/on ntpd=run marker=no"*) pass "NTP on, no marker (never set by a phone)" ;; *) fail "NTP / marker on the first boot: $f1" ;; esac
OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 5); c=$(sed -n 's/^RESULT time.set code=\([0-9]*\).*/\1/p' <<< "$o" | head -1)
# the helper answers EBusy (7, node.go dispatch "trial slot (updating)"); provd passes 7 on as protocol E_BUSY (mapHelper)
[ "$c" = 7 ] && pass "T6 time.set in the uncommitted trial is refused (helper EBusy 7 -> protocol E_BUSY)" || fail "T6 trial: code [$c] [$(tr '\n' '|' <<< "$o")]"
# commit, then the same facts on the committed new image
r=$(or_ssh "$n" 200 'batman-autocommit release --wait 2>&1 | tail -2')
echo "release: $(tr '\n' '|' <<< "$r")"
for i in $(seq 1 30); do f2=$(facts 2>/dev/null); case "$f2" in *"trial=1 "*) break ;; esac; sleep 10; done
echo "committed: $f2"
case "$f2" in *"ver=$ver "*"trial=1 "*) pass "the new image is committed" ;; *) fail "not committed: $f2" ;; esac
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 0); c=$(sed -n 's/^RESULT time.set code=\([0-9]*\).*/\1/p' <<< "$o" | head -1)
[ "$c" = 0 ] && pass "time.set accepted once committed: $(grep '^RESULT time.set' <<< "$o")" || fail "time.set after commit: code [$c]"
or_ssh "$n" 10 'rm -f /opt/batdata/state/autocommit.timeout /tmp/t22.tar.gz' >/dev/null
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" reset)
grep -q '^RESULT reset code=0' <<< "$o" || { echo "FAIL the reset: [$(tr '\n' '|' <<< "$o")]"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
v=$(or_wait "$n" f1 "$OR_BOOTWAIT") && pass "left unclaimed ($v)" || { fail "not back to f1: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
OR_PCD=$(or_node_tool "$n" "$s") && or_unprep "$n" "$OR_PCD" "$kd"
echo "after the reset: $(facts)"
echo "== t22-ota-174 PASS=$P FAIL=$F"
[ "$F" = 0 ]
