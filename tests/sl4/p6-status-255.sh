#!/bin/bash
# tests/sl4/p6-status-255.sh [repo-root] — #255 SL-4 (docs/design/255-sl4-p6-crit.md §4.4, §15 T14 T15 T20 T21): who is
# told that the data partition cannot be used (RUNDIR/batman-storage.crit) or was repaired this boot
# (RUNDIR/batdata-mount.repaired): halow-status (web status, bundle, the level in status.get), meshled's red LED,
# batman-autocommit's health check; and provd's jail still has neither the data partition nor the run dir.
# No root. The product files run under busybox ash; test-only edits of the copies point fixed paths into the test dir.
# Negative control: the tree before SL-4 (`bash tests/sl4/p6-status-255.sh <old tree>`). Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
P=$R/feed/batman-provision/files
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "P6-STATUS-255 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
command -v busybox >/dev/null || { echo "FAIL busybox missing"; echo "P6-STATUS-255 cases=0 fails=1"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/run" "$T/bat"
CRIT=$T/run/batman-storage.crit; REP=$T/run/batdata-mount.repaired
reset(){ rm -f "$CRIT" "$REP"; : > "$T/mounts"; }
mnt(){ echo "/dev/mmcblk0p6 $T/bat ext4 rw,nosuid,nodev,relatime 0 0" > "$T/mounts"; }

# --- halow-status (T20) ---
sed -e "s#^BAT=/opt/batdata#BAT=$T/bat#" -e "s#/proc/mounts#$T/mounts#g" "$P/usr/bin/halow-status" > "$T/hs"
st(){ RUNDIR="$T/run" busybox sh "$T/hs" 2>/dev/null | grep -E '^ *\[[A-Z]+\] storage:' | sed 's/^ *//'; }
js(){ RUNDIR="$T/run" busybox sh "$T/hs" json 2>/dev/null; }
reset; mnt
ck "T20 mounted, no marker: no storage line" "$(st)" ""
reset; mnt; echo "p6 layout: /opt/batdata/log is not owned by root" > "$CRIT"
ck "T20 crit: the owner is told, with the reason" "$(st | grep -c 'WARN.*data partition unavailable: p6 layout: /opt/batdata/log is not owned by root')" 1
ck "T20 crit: the JSON carries the storage check (status.get passes its line on)" "$(js | python3 -c 'import json,sys; print(sum(1 for c in json.load(sys.stdin)["health"]["checks"] if c["id"]=="storage" and c["level"]=="WARN" and "data partition unavailable: p6 layout" in c["msg"]))' 2>/dev/null)" 1
ck "T20 crit: the JSON is still one well-formed object" "$(js | python3 -c 'import json,sys; json.load(sys.stdin); print("ok")' 2>/dev/null)" ok
reset; mnt; printf 'bad "quote" | pipe \\ backslash\n' > "$CRIT"
ck "T20 crit with quote / pipe / backslash: JSON still parses" "$(js | python3 -c 'import json,sys; json.load(sys.stdin); print("ok")' 2>/dev/null)" ok
reset; mnt; : > "$CRIT"
ck "T20 empty crit file still counts" "$(st | grep -c 'data partition unavailable')" 1
reset
ck "T20 not mounted, no crit: told, and no 'full' line from the wrong filesystem" "$(st | grep -c 'not mounted') $(st | grep -c '% full')" "1 0"
reset; mnt; echo "12 e2fsck -fy (superblock)" > "$REP"
ck "T20 repaired this boot: told, with the seconds" "$(st | grep -c 'WARN.*repaired at this boot (12 s)')" 1
reset; mnt; echo "garbage" > "$REP"
ck "T20 repaired marker without a number: told, without seconds" "$(st | grep -c 'repaired at this boot:') $(st | grep -c ' s)')" "1 0"

# --- meshled (T21) ---
M=$P/usr/bin/meshled
fn=$(sed -n '/^check_system()/,/^}/p' "$M")
[ -n "$fn" ] || no "T21 check_system not found in $M"
led(){ MLDIR="$T/run" busybox sh -c "OVERLAY_FULL_PCT=90; FAILED=''; fail(){ FAILED=\"\$FAILED \$1\"; }; $fn
check_system >/dev/null 2>&1; echo \"\$FAILED\"" 2>/dev/null | tr ' ' '\n' | grep -c '^storage$'; }
reset; ck "T21 no crit: the red LED's system check has no storage fault" "$(led)" 0
echo x > "$CRIT"; ck "T21 crit: system fault 'storage' (red LED FAULT)" "$(led)" 1

# --- batman-autocommit health_ok (T14) ---
A=$P/usr/bin/batman-autocommit
hf=$(sed -n '/^health_ok(){/,/^}/p' "$A")
[ -n "$hf" ] || no "T14 health_ok not found in $A"
health(){ # <p6 mounted: 0|1>
	RUNDIR="$T/run" busybox sh -c "p6(){ return $1; }; running(){ return 0; }; vcgencmd(){ :; }; $hf
health_ok 2>/dev/null | head -n 1" 2>/dev/null; }
reset; echo "p6 layout: x" > "$CRIT"
ck "T14 crit and p6 mounted: not healthy (the helper's rule)" "$(health 0 | grep -c 'data partition unusable: p6 layout: x')" 1
ck "T14 crit and p6 not mounted: not healthy, with the reason" "$(health 1 | grep -c 'data partition unusable: p6 layout: x')" 1
reset
ck "T14 no crit, p6 not mounted: not healthy" "$(health 1 | grep -c 'not mounted')" 1
ck "T14 no crit, p6 mounted: the data partition is not the reason" "$(health 0 | grep -c 'data partition')" 0

# --- provd's jail (T15) ---
J=$R/feed/batman-prov/files/batman-provd.init
jm=$(grep -E 'procd_add_jail_mount(_rw)? ' "$J" 2>/dev/null)
[ -n "$jm" ] || no "T15 no jail mounts found in $J"
ck "T15 provd's jail has no /opt/batdata" "$(echo "$jm" | grep -c '/opt/batdata')" 0
ck "T15 provd's jail has no run dir (/tmp/run/batman itself)" "$(echo "$jm" | tr ' \t' '\n\n' | grep -cE '^"?/tmp/run/batman/?"?$')" 0
ck "T15 provd is jailed (requirejail)" "$(grep -c 'procd_add_jail batman-provd .*requirejail' "$J")" 1
fin
