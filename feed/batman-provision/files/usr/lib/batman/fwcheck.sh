# shellcheck shell=sh disable=SC3043   # busybox ash has local
# /usr/lib/batman/fwcheck.sh — #439 (docs/design/439-web-services.md §4.4): is the node's own input filter loaded?
# `batman_fw_ok`: rc 0 when both tables of /usr/share/nftables.d/ruleset-post/batman-input.nft and the bridge table of
# batman-mesh-dhcp.nft (#463) and both tables of batman-comms.nft (#343) are loaded and each
# still has its rule (found by its comment); rc 1 and one line on stdout otherwise (nft missing or failing counts).
# The ONE implementation: halow-status (the owner is told) and batman-autocommit's health check (an image whose
# firewall did not load is not committed) both call it. Read-only; needs root (nft).
batman_fw_ok() {
	local o
	o=$(nft list table inet batman_input 2>/dev/null) &&
		printf '%s\n' "$o" | grep -q 'drop comment "batman-input: default-deny"' ||
		{ echo "firewall: the input filter (batman_input) is not loaded"; return 1; }
	o=$(nft list table inet batman_alfred_out 2>/dev/null) &&
		printf '%s\n' "$o" | grep -q 'drop comment "batman-alfred: non-root"' ||
		{ echo "firewall: the output filter (batman_alfred_out) is not loaded"; return 1; }
	# #463 (docs/design/463-address-plan-design-v3.md §5.3): DHCP, DHCPv6 and RA kept off bat0
	o=$(nft list table bridge batman_mesh_dhcp 2>/dev/null) &&
		printf '%s\n' "$o" | grep -q 'drop comment "batman-mesh-dhcp: no dhcp on bat0"' ||
		{ echo "firewall: the mesh DHCP filter (batman_mesh_dhcp) is not loaded"; return 1; }
	# #343 (design review: Batman-P#38): voice only over bat0, and only from root
	o=$(nft list table bridge batman_comms 2>/dev/null) &&
		printf '%s\n' "$o" | grep -q 'drop comment "batman-comms: only bat0"' ||
		{ echo "firewall: the voice filter (batman_comms) is not loaded"; return 1; }
	o=$(nft list table inet batman_comms_out 2>/dev/null) &&
		printf '%s\n' "$o" | grep -q 'drop comment "batman-comms: non-root"' ||
		{ echo "firewall: the voice output filter (batman_comms_out) is not loaded"; return 1; }
	return 0
}
