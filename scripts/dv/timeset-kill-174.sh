#!/bin/bash
# scripts/dv/timeset-kill-174.sh <node> — #174 T7 (trace L4): time.set interrupted right after the RTC write.
# The helper's order (node/timeset.go): RTC ioctl -> settimeofday -> `batman-faketime save --force` -> marker -> NTP off
# -> V8 -> log. A watcher on the node SIGKILLs the helper the moment that faketime child appears, i.e. after the RTC
# write and before everything the helper does after it. The time sent is the node's clock + 300 s, so the next boot
# tells which time the RTC holds: the design says the new one (+300 s, V8 source=rtc rtc=ok), with p6 log showing a
# `requested` line and no `result` line, and NTP still on (no marker) so the App sends again at the next login.
# Base state: an UNCLAIMED file node; left unclaimed, its clock put back to the host's within a few seconds of the
# start. Reuses owner-reset-255.sh (or_*) and a provclient with time-set (DV_PROV_TOOLS). PASS / FAIL lines.
# First run: 47ee build 11, 2026-12-11.
set -u
n=${1:?node}
# shellcheck source=scripts/dv/owner-reset-255.sh
. "$(dirname "${BASH_SOURCE[0]}")/owner-reset-255.sh"
. "$(dirname "${BASH_SOURCE[0]}")/slot-guard-254.sh"   # reboot_guarded: boot / slot / committed / tryboot checked on the node
P=0; F=0
pass(){ echo "PASS $*"; P=$((P+1)); }
fail(){ echo "FAIL $*"; F=$((F+1)); }
offset(){ echo $(( $(or_ssh "$n" 10 'date +%s') - $(date +%s) )); }

s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; exit 1; }
grep -q time-set "$OR_TOOLS/provclient-arm64" || { echo "FAIL the bench provclient has no time-set op"; exit 1; }
p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; exit 1 ;; esac
OR_PCD=${p% *}; kd=${p#* }
# no `$` may reach wsl.exe (it drops one on the way in): every path is spelled out here
for k in owner enc; do
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/$k.pem' > '$kd/$k.pub'" >/dev/null 2>&1
done
ow=$(or_wsl cat "$kd/owner.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc.pub" | tr -d '\r')
case "$ow:$en" in [0-9a-f]*:[0-9a-f]*) ;; *) echo "FAIL no keys for this run"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1 ;; esac
st=$(or_state "$n" "$OR_PCD" "$kd/owner.pem")
case "$st" in *"state=unclaimed"*) pass "base state: unclaimed" ;; *"state=member"*|*"state=claimed"*) echo "SKIP-REASON: needs an unclaimed file node; $n reads [$st] (claimed; its owner is not checked — not taken over)"; or_unprep "$n" "$OR_PCD" "$kd"; exit 3 ;; *) echo "FAIL needs an unclaimed node: [$st]"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1 ;; esac
off0=$(offset); echo "node - host before: ${off0}s"

o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" claim "$ow" "$en")
grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the claim: [$(tr '\n' '|' <<< "$o" | cut -c1-200)]"; or_unprep "$n" "$OR_PCD" "$kd"; exit 1; }
v=$(or_wait "$n" valid "$OR_BOOTWAIT") || { echo "FAIL not valid after the claim: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
pass "claimed ($v)"
pre=$(or_ssh "$n" 10 '. /usr/lib/batman/rundir.sh; echo "ntp=$(cat $RUNDIR/ntp) marker=$([ -f /opt/batdata/state/time-phone-set ] && echo yes || echo no) log=$(wc -l < /opt/batdata/log/time.log 2>/dev/null || echo 0)"')
echo "before: $pre"

# the watcher: the regex's [ ] keeps it from matching its own command line
# pidof, not `pgrep -x batman-provhelper`: the kernel keeps 15 bytes of comm ("batman-provhelp"), so -x never matches
or_ssh "$n" 10 'mkdir -p -m 0700 /tmp/run/batman-dv; rm -f /tmp/run/batman-dv/t7.kill; ( i=0; while ! pgrep -f "batman-faketime[ ]save" >/dev/null; do i=$((i+1)); [ $i -gt 20000 ] && { echo timeout; exit; }; done; h=$(pidof batman-provhelper); kill -9 $h && echo "killed $h" ) > /tmp/run/batman-dv/t7.kill 2>&1 < /dev/null & echo armed' >/dev/null
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" 300)
k=$(or_ssh "$n" 10 'cat /tmp/run/batman-dv/t7.kill')
echo "provclient: $(tr '\n' '|' <<< "$o" | cut -c1-200)"; echo "watcher: $k"
case "$k" in killed*) pass "the helper was killed right after the RTC write ($k)" ;; *) fail "the watcher did not fire: [$k]" ;; esac
mid=$(or_ssh "$n" 10 'echo "rtc_minus_now=$(( $(cat /sys/class/rtc/rtc0/since_epoch) - $(date +%s) )) helper=[$(pidof batman-provhelper)] log_tail=[$(tail -1 /opt/batdata/log/time.log 2>/dev/null)]"')
echo "after the kill: $mid"
b0=$(or_ssh "$n" 10 'cat /proc/sys/kernel/random/boot_id'); sl=$(or_ssh "$n" 10 'batman-slot active')
r=$(or_ssh "$n" 30 "$(reboot_guarded "${b0:0:8}" "$sl" 1 dv-174-t7)")
[ "$r" = SENT ] || { echo "FAIL reboot refused [${r:-no answer}] — not rebooted; the node is still claimed"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
sleep 20
v=$(or_wait "$n" valid "$OR_BOOTWAIT") || { fail "not valid after the guarded restart: $v"; }
OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
boot=$(or_ssh "$n" 10 '. /usr/lib/batman/rundir.sh; echo "time=[$(cat $RUNDIR/time)] hctosys=$(cat /sys/class/rtc/rtc0/hctosys) ntp=$(cat $RUNDIR/ntp) marker=$([ -f /opt/batdata/state/time-phone-set ] && echo yes || echo no)"; grep -c " result " /opt/batdata/log/time.log 2>/dev/null; tail -2 /opt/batdata/log/time.log 2>/dev/null')
off1=$(offset); echo "next boot: $(tr '\n' '|' <<< "$boot")  node - host: ${off1}s"
gain=$((off1 - off0))
{ [ "$gain" -ge 290 ] && [ "$gain" -le 310 ]; } && pass "the next boot uses the new time from the RTC (+${gain}s)" || fail "the next boot is at +${gain}s, not the +300 s that was written"
case "$boot" in *"time=[source=rtc rtc=ok "*"hctosys=1 "*) pass "V8 source=rtc rtc=ok, hctosys=1" ;; *) fail "boot facts: $(head -1 <<< "$boot")" ;; esac
case "$(head -1 <<< "$boot")" in *"ntp=on marker=no"*) pass "NTP still on, no marker: the App sends again at the next login" ;; *) fail "NTP / marker after the kill: $(head -1 <<< "$boot")" ;; esac
[ "$(sed -n 2p <<< "$boot")" = 0 ] && pass "p6 log has the request and no result line" || fail "p6 log result lines: $(sed -n 2p <<< "$boot")"

# put the clock back (the node's +300 s, by the owner), then reset -> unclaimed
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" time-set "$ow" -$gain)
grep -q '^RESULT time.set code=0' <<< "$o" || fail "could not put the clock back: [$(tr '\n' '|' <<< "$o")]"
o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" reset)
grep -q '^RESULT reset code=0' <<< "$o" || { echo "FAIL the reset: [$(tr '\n' '|' <<< "$o")]"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
v=$(or_wait "$n" f1 "$OR_BOOTWAIT") && pass "left unclaimed ($v), node - host $(offset)s" || { fail "not back to f1: $v"; echo "OR-STILL-CLAIMED keys in $kd"; exit 1; }
OR_PCD=$(or_node_tool "$n" "$s") && or_unprep "$n" "$OR_PCD" "$kd"
echo "== timeset-kill-174 PASS=$P FAIL=$F"
[ "$F" = 0 ]
