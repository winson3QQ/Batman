# shellcheck shell=bash
# scripts/dv/bench-254.sh — the ONE reader of the bench store's membership log (WSL ~/.batman-dv/bench/nodes.txt,
# written only by the v1.6 bench-S0 tool, gone with #255: no writer now, so bench_ip prints nothing; keep -> "node=<n> run=keep-<id> ... ip=<a> mac=<m> ...", restore ->
# "node=<n> restored=<run> ..."). The LAST line of a node says where it is: run=keep-... = on N0 at that address;
# restored=... = it left N0 (back to its snapshot: its old address is not known here).
#   bench_ip <04|02>   prints the address when the node's last line is a keep line; nothing otherwise (no store, no
#                      line, a restored= last line, an unreadable store). Callers decide what "nothing" means.
# Sourced by prov-254.sh (DUT / NODE / PEER defaults).
#   dut <mac|mdns|addr>  the cabled node under test, chosen by DUT (default 04; 47 = the board that took 04's place,
#                      02 still the mesh-only peer behind it): its eth0 MAC (every unit's identity check), its mDNS
#                      name, and the address its legacy A answers at when the store has no keep line for it. An
#                      unknown DUT or field prints nothing, rc 1 (callers refuse: no guess).
dut(){
	case "${DUT:-04}:$1" in
		04:mac) echo 88:a2:9e:b5:6c:89 ;; 04:mdns) echo BCM2711-6c89.local ;; 04:addr) echo 10.41.1.3 ;;
		47:mac) echo d8:3a:dd:f8:47:ee ;; 47:mdns) echo BCM2711-47ee.local ;; 47:addr) echo 10.41.167.12 ;;
		*) return 1 ;;
	esac
}
bench_ip(){
	MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- cat /home/yello/.batman-dv/bench/nodes.txt 2>/dev/null | tr -d '\r' \
		| awk -v me="node=$1" '$1 == me { last = $0 } END { if (last ~ /^node=[0-9]+ run=keep-/ && match(last, / ip=[0-9.]+ /)) print substr(last, RSTART + 4, RLENGTH - 5) }'
}
