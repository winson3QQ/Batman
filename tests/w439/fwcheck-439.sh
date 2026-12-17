#!/bin/bash
# tests/w439/fwcheck-439.sh [repo-root] — #439 (docs/design/439-web-services.md §4.4, §15 H1): who notices that the
# node's own input filter is not loaded — /usr/lib/batman/fwcheck.sh (the one implementation), halow-status (the owner
# is told, and it is the WARN the verdict line names) and batman-autocommit's health check (such an image is not
# committed). No root: `nft` is a stub that prints what the real `nft list table inet <name>` prints for the tables
# of the repo's own batman-input.nft (fw-439.sh loads that file for real), or fails like the real tool does for a
# table that does not exist.
# Negative control: the tree before #439 (`bash tests/w439/fwcheck-439.sh <old tree>`). Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
P=$R/feed/batman-provision/files
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "FWCHECK-439 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
command -v busybox >/dev/null || { echo "FAIL busybox missing"; echo "FWCHECK-439 cases=0 fails=1"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/run" "$T/bat" "$T/tables"
# the stub: one file per loaded table, holding that table's listing
cat > "$T/bin/nft" <<EOF
#!/bin/sh
[ "\$1 \$2" = "list table" ] && { [ "\$3" = inet ] || [ "\$3" = bridge ]; } || exit 1   # #463: the bridge table too
[ -f "$T/tables/\$4" ] || { echo "Error: No such file or directory" >&2; exit 1; }
cat "$T/tables/\$4"
EOF
chmod +x "$T/bin/nft"
IN='table inet batman_input {
	chain input {
		type filter hook input priority filter + 5; policy accept;
		iifname "lo" accept
		ct state established,related accept
		meta l4proto { icmp, igmp, ipv6-icmp } accept
		tcp dport { 22, 53, 8095 } accept
		udp dport { 53, 67, 68, 546, 5353, 16962 } accept
		counter packets 12 bytes 720 drop comment "batman-input: default-deny"
	}
}'
OUT='table inet batman_alfred_out {
	chain out {
		type filter hook output priority filter; policy accept;
		udp dport 16962 meta skuid != 0 counter packets 0 bytes 0 drop comment "batman-alfred: non-root"
	}
}'
# #463: the bridge table of batman-mesh-dhcp.nft, as nft lists it (the comment is what fwcheck looks for)
MESH='table bridge batman_mesh_dhcp {
	chain forward {
		type filter hook forward priority filter; policy accept;
		iifname "bat0" ether type ip udp dport { 67, 68 } counter packets 0 bytes 0 drop comment "batman-mesh-dhcp: no dhcp on bat0"
	}
}'
# #343: the two voice tables of batman-comms.nft, as nft lists them
VB='table bridge batman_comms {
	chain forward {
		type filter hook forward priority filter; policy accept;
		ip daddr 239.192.41.0/24 iifname != "bat0" counter packets 0 bytes 0 drop comment "batman-comms: only bat0"
	}
}'
VO='table inet batman_comms_out {
	chain out {
		type filter hook output priority filter; policy accept;
		ip daddr 239.192.41.0/24 meta skuid != 0 counter packets 0 bytes 0 drop comment "batman-comms: non-root"
	}
}'
both(){ printf '%s\n' "$IN" > "$T/tables/batman_input"; printf '%s\n' "$OUT" > "$T/tables/batman_alfred_out"; printf '%s\n' "$MESH" > "$T/tables/batman_mesh_dhcp"
	printf '%s\n' "$VB" > "$T/tables/batman_comms"; printf '%s\n' "$VO" > "$T/tables/batman_comms_out"; }
L=$P/usr/lib/batman/fwcheck.sh
if [ -f "$L" ]; then
	fw(){ PATH="$T/bin:$PATH" busybox sh -c ". '$L'; batman_fw_ok; echo rc=\$?" 2>/dev/null | tr '\n' ' ' | sed 's/ $//'; }
	both; ck "H1 both tables loaded: ok, nothing said" "$(fw)" "rc=0"
	both; rm "$T/tables/batman_input"; ck "H1 no input table" "$(fw)" "firewall: the input filter (batman_input) is not loaded rc=1"
	both; rm "$T/tables/batman_mesh_dhcp"; ck "463 no mesh DHCP table" "$(fw)" "firewall: the mesh DHCP filter (batman_mesh_dhcp) is not loaded rc=1"
	both; rm "$T/tables/batman_comms"; ck "343 no voice table" "$(fw)" "firewall: the voice filter (batman_comms) is not loaded rc=1"
	both; rm "$T/tables/batman_comms_out"; ck "343 no voice output table" "$(fw)" "firewall: the voice output filter (batman_comms_out) is not loaded rc=1"
	both; rm "$T/tables/batman_alfred_out"; ck "H1 no output table" "$(fw)" "firewall: the output filter (batman_alfred_out) is not loaded rc=1"
	both; grep -v default-deny "$T/tables/batman_input" > "$T/x"; mv "$T/x" "$T/tables/batman_input"
	ck "H1 the input table without its drop rule is not loaded" "$(fw | grep -c 'batman_input) is not loaded rc=1')" 1
	both; sed -i 's/ drop comment "batman-input: default-deny"/ accept comment "batman-input: default-deny"/' "$T/tables/batman_input"
	ck "H1 the rule turned into an accept does not count" "$(fw | grep -c 'rc=1')" 1
	both; chmod -x "$T/bin/nft"; ck "H1 nft cannot run: not ok" "$(fw | grep -c 'rc=1')" 1; chmod +x "$T/bin/nft"
else
	no "H1 $L does not exist"
fi

# --- halow-status ---
sed -e "s#^BAT=/opt/batdata#BAT=$T/bat#" -e "s#/proc/mounts#$T/mounts#g" -e "s#/usr/lib/batman/fwcheck.sh#$L#g" "$P/usr/bin/halow-status" > "$T/hs"
echo "/dev/mmcblk0p6 $T/bat ext4 rw,nosuid,nodev,relatime 0 0" > "$T/mounts"
hs(){ PATH="$T/bin:$PATH" RUNDIR="$T/run" busybox sh "$T/hs" 2>/dev/null; }
both; ck "H1 halow-status, tables loaded: no firewall line" "$(hs | grep -c '\] firewall:')" 0
rm "$T/tables/batman_input"
ck "H1 halow-status, input table missing: the owner is told" "$(hs | grep -c 'WARN\] firewall: the input filter (batman_input) is not loaded')" 1
echo "p6 layout: x" > "$T/run/batman-storage.crit"
ck "H1 with another WARN present, the firewall is the WARN that comes first" "$(hs | grep -E '^ *\[WARN\]' | head -n 1 | grep -c 'firewall')" 1
rm -f "$T/run/batman-storage.crit"
ck "H1 halow-status json still parses with the firewall check in it" "$(PATH="$T/bin:$PATH" RUNDIR="$T/run" busybox sh "$T/hs" json 2>/dev/null | python3 -c 'import json,sys; d=json.load(sys.stdin); print(sum(1 for c in d["health"]["checks"] if c["id"]=="firewall"))' 2>/dev/null)" 1

# --- batman-autocommit health_ok ---
A=$P/usr/bin/batman-autocommit
hf=$(sed -n '/^health_ok(){/,/^}/p' "$A" | sed "s#/usr/lib/batman/fwcheck.sh#$L#g")
[ -n "$hf" ] || no "H1 health_ok not found in $A"
health(){ PATH="$T/bin:$PATH" RUNDIR="$T/run" busybox sh -c "p6(){ return 0; }; running(){ return 0; }; vcgencmd(){ :; }; sl2_health(){ return 0; }; $hf
health_ok 2>/dev/null | head -n 1" 2>/dev/null; }
both; ck "H1 autocommit, tables loaded: the firewall is not a reason" "$(health | grep -c firewall)" 0
rm "$T/tables/batman_alfred_out"; ck "H1 autocommit, a table missing: not healthy, with the reason" "$(health)" "firewall: the output filter (batman_alfred_out) is not loaded"
both; rm "$T/tables/batman_input"; ck "H1 autocommit, the input table missing: not healthy" "$(health)" "firewall: the input filter (batman_input) is not loaded"
both; hf=$(sed -n '/^health_ok(){/,/^}/p' "$A" | sed "s#/usr/lib/batman/fwcheck.sh#$T/nonexistent.sh#g")
ck "H1 autocommit, the check library missing from the image: not healthy" "$(health | grep -c '^firewall: .* is missing')" 1
fin
