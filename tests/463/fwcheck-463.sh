#!/bin/bash
# tests/463/fwcheck-463.sh [repo-root] — #463 design v3 §4 / §5.3, trace P3: the one firewall check
# (/usr/lib/batman/fwcheck.sh, batman_fw_ok — halow-status and batman-autocommit both call it) also knows the bat0
# DHCP/RA table: with the repo's own batman-input.nft and batman-mesh-dhcp.nft loaded it answers rc 0; with the mesh
# table deleted it answers rc 1 and names that table (batman_mesh_dhcp).
# Real nft in a fresh network namespace; needs root.
# Negative control on main 970a2e91: batman-mesh-dhcp.nft does not exist and fwcheck does not look for it -> both
# cases FAIL. Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
IN=$R/feed/batman-prov/files/batman-input.nft
MESH=$R/feed/batman-prov/files/batman-mesh-dhcp.nft
FW=$R/feed/batman-provision/files/usr/lib/batman/fwcheck.sh
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
fin(){ echo "FWCHECK-463 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root"; echo "FWCHECK-463 cases=0 fails=1"; exit 1; }
N=fw463n$$
trap 'ip netns del $N 2>/dev/null' EXIT
ip netns add $N || { echo "FAIL cannot create a namespace"; echo "FWCHECK-463 cases=0 fails=1"; exit 1; }
ip netns exec $N nft -f "$IN" || no "batman-input.nft does not load"
if [ -f "$MESH" ]; then ip netns exec $N nft -f "$MESH" || no "batman-mesh-dhcp.nft does not load"; else no "batman-mesh-dhcp.nft does not exist"; fi
# #343: fwcheck also needs the voice tables; load them so "both tables loaded" still means everything fwcheck reads
VOICE=$R/feed/batman-prov/files/batman-comms.nft
[ -f "$VOICE" ] && { ip netns exec $N nft -f "$VOICE" || no "batman-comms.nft does not load"; }
check(){ ip netns exec $N sh -c ". '$FW'; batman_fw_ok"; }
out=$(check); rc=$?
[ $rc = 0 ] && [ -f "$MESH" ] && ok "both tables loaded -> rc 0" || no "both tables loaded: rc $rc [$out]"
fam=$(ip netns exec $N nft list tables 2>/dev/null | awk '$3 == "batman_mesh_dhcp" {print $2}')
[ -n "$fam" ] && ip netns exec $N nft delete table "$fam" batman_mesh_dhcp
out=$(check); rc=$?
case "$out" in *batman_mesh_dhcp*) named=yes ;; *) named=no ;; esac
[ $rc = 1 ] && [ $named = yes ] && ok "the mesh table missing -> rc 1, named [$out]" || no "the mesh table missing: rc $rc [$out]"
fin
