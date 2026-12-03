#!/bin/bash
# tests/sl2/dpp-off-255.sh — dpp-handler never starts on a #255 image (SL-2 §6.1, r10 §3; trace §8): its wizard writes
# the wireless (sta ssid / key) at runtime, which the SL-2 structure forbids; the service gate refuses it in every
# verdict, valid included (bench rom too). Same harness as tests/prov-p2/gate-255.sh. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
G=${GATE:-$R/feed/batman-provision/files/usr/lib/batman/gate.sh}
RD=$R/feed/batman-provision/files/usr/lib/batman/rundir.sh
[ -f "$G" ] || { echo "FAIL no $G"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/lib" "$T/run" "$T/rom/etc" "$T/bin"; chmod 0755 "$T/run"
BID=0b2c3d4e-1111-2222-3333-444455556666
echo "$BID" > "$T/boot_id"
sed "s#^RUNDIR=.*#RUNDIR=$T/run/batman#" "$RD" > "$T/lib/rundir.sh"
sed -e "s#/usr/lib/batman/rundir.sh#$T/lib/rundir.sh#g" -e "s#/proc/sys/kernel/random/boot_id#$T/boot_id#g" \
	-e "s#/rom/etc/batman-build#$T/rom/etc/batman-build#g" -e "s#/proc/mounts#$T/mounts#g" "$G" > "$T/lib/gate.sh"
echo "/dev/mmcblk0p6 /opt/batdata ext4 rw,nosuid,nodev,relatime 0 0" > "$T/mounts"   # #255 SL-4: the data partition is mounted
printf '#!/bin/sh\n:\n' > "$T/bin/logger"; chmod +x "$T/bin/logger"
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
gate(){ PATH="$T/bin:/usr/bin:/bin" sh -c ". '$T/lib/gate.sh'; batman_gate '$1'" >/dev/null 2>&1 && echo allow || echo deny; }
for bench in prod bench; do
	if [ $bench = bench ]; then printf 'BATMAN_BENCH_TRUST=T\n' > "$T/rom/etc/batman-build"; else : > "$T/rom/etc/batman-build"; fi
	for code in valid factory-pending f1 "f5 broken"; do
		rm -rf "$T/run/batman"; mkdir -m 700 "$T/run/batman"
		printf 'v1 %s %s\n' "$BID" "$code" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"
		ck "$bench $code: dpp-handler" "$(gate dpp-handler)" deny
	done
done
# the other web services still follow the table (valid only)
rm -rf "$T/run/batman"; mkdir -m 700 "$T/run/batman"; : > "$T/rom/etc/batman-build"
printf 'v1 %s valid\n' "$BID" > "$T/run/batman/verdict"; printf '%s\n' "$BID" > "$T/run/batman/converged"
ck "prod valid: uhttpd still allowed" "$(gate uhttpd)" allow
echo "dpp-off-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
