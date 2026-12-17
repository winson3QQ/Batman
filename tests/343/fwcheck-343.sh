#!/bin/bash
# tests/343/fwcheck-343.sh [repo-root] — #343 (design review: Batman-P#38) the one firewall check knows the voice tables
# (trace IC-7, IC-8, T8 part, T21, SC-5, LC-5): /usr/lib/batman/fwcheck.sh's batman_fw_ok answers rc 0 with every rom
# table loaded, and rc 1 naming the table when batman_comms or batman_comms_out is missing (halow-status warns,
# batman-autocommit does not commit). T21: every rom nft file passes `nft -c`, and a broken copy does not.
# Real nft in a fresh network namespace; needs root and the nft bridge family (CI only, not WSL).
# Negative control on main 2eab44dd: batman-comms.nft does not exist and fwcheck does not look for it -> the load case
# and both "missing" cases FAIL. Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
D=$R/feed/batman-prov/files
FW=$R/feed/batman-provision/files/usr/lib/batman/fwcheck.sh
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
fin(){ echo "FWCHECK-343 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
fin0(){ echo "FAIL $1"; echo "FWCHECK-343 cases=0 fails=1"; exit 1; }
[ "$(id -u)" = 0 ] || fin0 "needs root"
N=fw343n$$; T=$(mktemp -d)
trap 'ip netns del $N 2>/dev/null; rm -rf "$T"' EXIT
ip netns add $N || fin0 "cannot create a namespace"
{ ip netns exec $N nft add table bridge probe343 && ip netns exec $N nft delete table bridge probe343; } 2>/dev/null ||   # nft -c does not load the module
	fin0 "this kernel has no nft bridge family (WSL): run in CI"
# --- T21: every rom file checks clean; a broken copy does not (the check is not vacuous)
[ -f "$D/batman-comms.nft" ] || no "batman-comms.nft does not exist"
for f in "$D"/*.nft; do
	ip netns exec $N nft -c -f "$f" && ok "nft -c $(basename "$f")" || no "nft -c $(basename "$f") fails"
done
if [ -f "$D/batman-comms.nft" ]; then
	sed 's/counter drop/counter drup/' "$D/batman-comms.nft" > "$T/broken.nft"
	ip netns exec $N nft -c -f "$T/broken.nft" 2>/dev/null && no "a broken batman-comms.nft passes nft -c" || ok "a broken copy fails nft -c"
fi
# --- IC-7: load every rom table the node loads, then take the voice tables away one at a time
for f in batman-input.nft batman-mesh-dhcp.nft batman-comms.nft; do
	[ -f "$D/$f" ] && { ip netns exec $N nft -f "$D/$f" || no "$f does not load"; }
done
check(){ ip netns exec $N sh -c ". '$FW'; batman_fw_ok"; }
out=$(check); rc=$?
[ $rc = 0 ] && [ -f "$D/batman-comms.nft" ] && ok "all tables loaded -> rc 0" || no "all tables loaded: rc $rc [$out]"
gone(){ # gone <family> <table>: delete it, expect rc 1 naming it, put the file back
	ip netns exec $N nft delete table "$1" "$2" 2>/dev/null
	out=$(check); rc=$?
	case "$out" in *"$2"*) named=yes ;; *) named=no ;; esac
	[ $rc = 1 ] && [ $named = yes ] && ok "$2 missing -> rc 1, named [$out]" || no "$2 missing: rc $rc [$out]"
	[ -f "$D/batman-comms.nft" ] && ip netns exec $N nft -f "$D/batman-comms.nft"
}
gone bridge batman_comms
gone inet batman_comms_out
# a table present but its rule gone (an edited file) counts as missing too: flush the bridge table's chains
if ip netns exec $N nft list table bridge batman_comms >/dev/null 2>&1; then
	ip netns exec $N nft flush table bridge batman_comms
	out=$(check); rc=$?
	[ $rc = 1 ] && ok "batman_comms without its rule -> rc 1 [$out]" || no "batman_comms without its rule: rc $rc [$out]"
else no "batman_comms not loaded: cannot check the rule-gone case"; fi
fin
