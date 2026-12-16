#!/bin/bash
# tests/sl2/autocommit-health-255.sh — batman-autocommit's trial health conditions that the retired v1.6 units
# prov-autocommit-p3-254 (AC3, AC6, AC8) and prov-ac-flap-254 (a) drove on a node (#255 batch 2, docs/design/
# 255-v16-retire.md rows V5): `health_ok` is extracted from the real file and run with its fixed paths pointed into a
# temp tree and the commands it calls stubbed. Each case states one condition; the first case is the all-good
# baseline, so a case that turns unhealthy is that condition alone. Nothing checked = FAIL.
#   - the helper enabled but not running          -> unhealthy "svc batman-provhelper down"
#   - the helper disabled                          -> healthy, one WARN (D-16)
#   - provd enabled, no provd-stable of this boot  -> unhealthy; provd-stable of another boot -> unhealthy
#   - provd disabled                               -> healthy, one WARN (B5-m8)
#   - no `inet fw4` table                          -> unhealthy "no firewall"
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
A=${AUTOCOMMIT:-$R/feed/batman-provision/files/usr/bin/batman-autocommit}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/rd" "$T/init.d" "$T/bin" "$T/apps" "$T/acd"
fn=$(sed -n '/^health_ok(){/,/^}/p' "$A")
[ -n "$fn" ] || { echo "FAIL health_ok not found in $A"; exit 1; }
fn=$(printf '%s\n' "$fn" | sed -e "s#/usr/lib/batman/fwcheck.sh#$T/fwcheck.sh#g" -e "s#/etc/init.d/batman-#$T/init.d/batman-#g" \
	-e "s#/etc/batman-build#$T/batman-build#g" -e "s#/opt/batdata/apps#$T/apps#g")
for p in "$T/init.d/batman-" /usr/lib/batman/fwcheck.sh /etc/batman-build /opt/batdata/apps; do
	case "$p" in "$T"*) continue ;; esac
	printf '%s\n' "$fn" | grep -q "$p" && { echo "FAIL $p still in the extracted health_ok"; exit 1; }
done
echo 'batman_fw_ok(){ return 0; }' > "$T/fwcheck.sh"
echo 'BATMAN_VERSION=test' > "$T/batman-build"
printf '#!/bin/sh\necho throttled=0x0\n' > "$T/bin/vcgencmd"
printf '#!/bin/sh\nexit ${NFT_RC:-0}\n' > "$T/bin/nft"
for s in provhelper provd; do printf '#!/bin/sh\n[ "$1" = enabled ] && exit ${EN_%s:-0}\nexit 1\n' "$s" > "$T/init.d/batman-$s"; done
chmod +x "$T"/bin/* "$T"/init.d/*
BID=$(cat /proc/sys/kernel/random/boot_id)
pass=0; bad=0
ck(){ case "$2" in $3) pass=$((pass+1)); echo "ok   $1 [$2]" ;; *) bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]" ;; esac; }
# h <services running> <provd-stable content|-> ; env EN_provhelper / EN_provd (0 = enabled), NFT_RC
h(){
	rm -f "$T/rd/provd-stable" "$T"/acd/*; [ "$2" = - ] || echo "$2" > "$T/rd/provd-stable"
	out=$(PATH="$T/bin:$PATH" RUN_OK=" $1 " RUNDIR=$T/rd ACD=$T/acd bash -c "
p6(){ return 0; }; sl2_health(){ return 0; }; have_docker_tenant(){ return 1; }
running(){ case \"\$RUN_OK\" in *\" \$1 \"*) return 0 ;; esac; return 1; }
warn_once(){ echo \"WARN \$1\"; }
$fn
health_ok" 2>&1) && r=healthy || r=unhealthy
	echo "$r: $(echo "$out" | tr '\n' ' ' | sed 's/ $//')"
}
ALL="mesh11sd openmanetd wpad batman-provhelper"
ck "baseline: all good"                       "$(h "$ALL" "$BID")" "healthy: "
ck "helper enabled, not running"              "$(h "mesh11sd openmanetd wpad" "$BID")" "unhealthy: svc batman-provhelper down"
ck "helper disabled"                          "$(EN_provhelper=1 h "mesh11sd openmanetd wpad" -)" "healthy: WARN provhelper-disabled"
ck "provd enabled, no provd-stable"           "$(h "$ALL" -)" "unhealthy: batman-provd not stable*"
ck "provd enabled, provd-stable another boot" "$(h "$ALL" other-boot)" "unhealthy: batman-provd not stable*"
ck "provd disabled"                           "$(EN_provd=1 h "$ALL" -)" "healthy: WARN provd-disabled"
ck "no inet fw4 table"                        "$(NFT_RC=1 h "$ALL" "$BID")" "unhealthy: no firewall*"
# the BLE gate (prov-ac-ble-254, #254 §6.4 + P-U5): WARN-only — with ble-ok present and BLE health bad or stale it
# logs one WARN and never sets why; with good health of this boot it says nothing. The block of the poll loop is
# extracted as it is.
blk=$(sed -n '/^\tif \[ -f "\$ST\/ble-ok" \] && \[ ! -f "\$ACD\/autocommit.ble-warned" \]; then$/,/^\tfi$/p' "$A")
[ -n "$blk" ] || { echo "FAIL the BLE block not found in $A"; exit 1; }
mkdir -p "$T/st"
b(){ # <health line|-> <ble-ok 0|1>: prints "why=<why> log=<lines>"
	rm -f "$T/acd"/* "$T/rd/batman-prov.health" "$T/st/ble-ok"; [ "$2" = 1 ] && : > "$T/st/ble-ok"
	[ "$1" = - ] || echo "$1" > "$T/rd/batman-prov.health"
	RUNDIR=$T/rd ACD=$T/acd ST=$T/st bash -c "
up(){ echo 1000; }; log(){ echo \"LOG \$*\"; }; why=''
$blk
echo \"why=[\$why]\"" 2>&1 | tr '\n' ' ' | sed 's/ $//'
}
U=1000   # a fixed uptime: on a host up < 120 s a real one made the "120 s old" line negative (review round 2 MINOR 3)
GOOD="boot_id=$BID ts=$U bluetoothd=1 hci0_powered=1 adv_registered_once=1"
ck "ble-ok, good health this boot"   "$(b "$GOOD" 1)" "why=[]"
ck "ble-ok, bluetoothd down"         "$(b "boot_id=$BID ts=$U bluetoothd=0 hci0_powered=1 adv_registered_once=1" 1)" "LOG WARN ble: * why=[]"
ck "ble-ok, health of another boot"  "$(b "boot_id=other ts=$U bluetoothd=1 hci0_powered=1 adv_registered_once=1" 1)" "LOG WARN ble: *stale or another boot*why=[]"
ck "ble-ok, no health file"          "$(b - 1)" "LOG WARN ble: * why=[]"
ck "no ble-ok: not looked at"        "$(b - 0)" "why=[]"
ck "ble-ok, good line but 120 s old" "$(b "boot_id=$BID ts=$((U - 120)) bluetoothd=1 hci0_powered=1 adv_registered_once=1" 1)" "LOG WARN ble: *stale or another boot*why=[]"
# once per boot: the latch file (ACD/autocommit.ble-warned) from the first WARN keeps the second poll quiet
b2(){ RUNDIR=$T/rd ACD=$T/acd ST=$T/st bash -c "
up(){ echo 1000; }; log(){ echo \"LOG \$*\"; }; why=''
$blk
echo \"why=[\$why]\"" 2>&1 | tr '\n' ' ' | sed 's/ $//'; }
b - 1 >/dev/null   # the first poll warns and leaves the latch
ck "ble-ok, bad again in the same boot: no second WARN" "$(b2)" "why=[]"
echo "autocommit-health-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
