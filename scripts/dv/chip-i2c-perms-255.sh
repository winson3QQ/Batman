#!/bin/bash
# scripts/dv/chip-i2c-perms-255.sh — #255 chip backend trace T37 (negative 1): the chip's bus is root-only.
#   host   /dev/i2c-1 is a char device owned by root with no group / other access; a process of uid 471 (provd)
#          opening it gets "Permission denied"; root opens it (the positive control: the probe can open at all)
#   tenant no running container sees /dev/i2c-1 (none running = INVALID for that half, never PASS). The tenants run where
#          OTS runs: TENANT_NODE (default NODE) names that node; the property is the tenant's, not the node's.
# Read-only on the node except a private busybox copy in a mktemp dir (made 0755 so uid 471 can run it; removed).
CH_UNIT=chip-i2c-perms-255
# shellcheck source=scripts/dv/chip-255.sh
. "$(dirname "$0")/chip-255.sh"
ch_pre 0 || { ch_result; exit 1; }
l=$(q 'ls -ln /dev/i2c-1'); say "$l"
case "$l" in
	"crw-------"*) set -- $l; [ "$3" = 0 ] && ok "/dev/i2c-1 is root's, mode crw------- " || no "/dev/i2c-1 owner uid [$3] (want 0): $l" ;;
	"") no "/dev/i2c-1 missing on a chip node" ;;
	*) no "/dev/i2c-1 mode allows more than root: $l" ;;
esac
o=$(q 'd=$(mktemp -d) && chmod 0755 "$d" && cp /bin/busybox "$d/sh" && start-stop-daemon -S -c provd -x "$d/sh" -- -c "echo uid=\$(id -u); exec 3<>/dev/i2c-1 && echo OPENED" 2>&1; rm -rf "$d"')
say "uid 471: $(echo $o)"
grep -q 'uid=471' <<< "$o" || no "the probe did not run as uid 471: $(echo $o)"
grep -q 'Permission denied' <<< "$o" && ! grep -q OPENED <<< "$o" && ok "uid 471 opening /dev/i2c-1 -> Permission denied" || no "uid 471 opening /dev/i2c-1: $(echo $o)"
o=$(q 'sh -c "exec 3<>/dev/i2c-1 && echo OPENED" 2>&1'); grep -qx OPENED <<< "$o" && ok "root opens /dev/i2c-1 (positive control)" || no "root could not open /dev/i2c-1: $o"
TN=${TENANT_NODE:-$NODE}; qt(){ timeout 120 ssh $SSHO "root@$TN" "$@" 2>/dev/null | tr -d '\r'; }
c=$(qt 'command -v docker >/dev/null && docker ps -q 2>/dev/null')
if [ -z "$c" ]; then
	inv "no running container on $TN: the tenant half was not judged"
else
	for id in $c; do
		o=$(qt "docker inspect -f '{{.Name}}' $id; docker exec $id sh -c 'ls -l /dev/i2c-1 2>&1; ls /dev | grep -c i2c' 2>&1")
		n=$(echo "$o" | head -1); say "container $n: $(echo "$o" | tail -n +2 | tr '\n' ' ')"
		echo "$o" | tail -1 | grep -qx 0 && ok "tenant container $n (on $TN, not necessarily $NODE) has no /dev/i2c-*" || no "container $n sees an i2c device: $(echo "$o" | tail -n +2 | tr '\n' ' ')"
	done
fi
ch_result
