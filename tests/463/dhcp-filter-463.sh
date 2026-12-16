#!/bin/bash
# tests/463/dhcp-filter-463.sh [repo-root] — #463 design v3 §5.3, trace P1-P3: the rom's bridge table keeps DHCP,
# DHCPv6 and IPv6 router advertisements off bat0 (the Freifunk Gluon model), on all three paths:
#   forward  mesh peer (bat0) -> AP client across the bridge, and the other way
#   input    mesh peer (bat0) -> the node's own DHCP server
#   output   the node's own DHCP server -> out through bat0
# while the same packets through eth0 (the bench) and the AP port pass, and ping through bat0 passes (dnsmasq's
# ping check needs it).
# Built for real: a "node" network namespace with a bridge br-ahwlan and three veth ports named bat0, eth0, phy1-ap0,
# each to its own peer namespace. Needs root (namespaces, nft). The table under test is
#   feed/batman-prov/files/batman-mesh-dhcp.nft
# Negative control on main 970a2e91: the file does not exist, nothing is loaded, every "dropped" case FAILS.
# Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
NFT=$R/feed/batman-prov/files/batman-mesh-dhcp.nft
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "DF-463 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root"; echo "DF-463 cases=0 fails=1"; exit 1; }
for t in nft ip python3; do command -v $t >/dev/null || { echo "FAIL $t missing"; echo "DF-463 cases=0 fails=1"; exit 1; }; done
N=df463n$$; M=df463m$$; E=df463e$$; A=df463a$$; T=$(mktemp -d)
cleanup(){ for n in $N $M $E $A; do ip netns del $n 2>/dev/null; done; rm -rf "$T"; }
trap cleanup EXIT
for n in $N $M $E $A; do ip netns add $n || { echo "FAIL cannot create namespaces"; echo "DF-463 cases=0 fails=1"; exit 1; }; ip -n $n link set lo up; done
ip -n $N link add br-ahwlan type bridge && ip -n $N link set br-ahwlan up
pn=0
port(){ # port <node-side name> <peer ns> <peer addr>; a unique temporary name per pair: udev derives a veth's MAC from
	# its name, so one name reused gives every bridge port the same MAC and the bridge forwards nothing
	pn=$((pn + 1))
	ip link add p$$x$pn type veth peer name q$$x$pn
	ip link set p$$x$pn netns $N name "$1"; ip link set q$$x$pn netns "$2" name eth0
	ip -n $N link set "$1" master br-ahwlan up; ip -n "$2" link set eth0 up; ip -n "$2" addr add "$3"/16 dev eth0
}
port bat0 $M 10.41.9.2; port eth0 $E 10.41.9.3; port phy1-ap0 $A 10.41.9.4
ip -n $N addr add 10.41.9.1/16 dev br-ahwlan
sleep 2   # IPv6 DAD on the link-local addresses
for pr in "$M 10.41.9.4" "$E 10.41.9.4" "$A 10.41.9.1"; do set -- $pr; ip netns exec $1 ping -c1 -W2 $2 >/dev/null 2>&1 || { echo "FAIL harness: no path from $1 to $2 before any table"; echo "DF-463 cases=0 fails=1"; exit 1; }; done
if [ -f "$NFT" ]; then ip netns exec $N nft -f "$NFT" || no "the table does not load"; else echo "NOTE $NFT missing: nothing loaded (the negative control)"; fi

# listen <ns> <family 4|6> <port> <out>: one UDP datagram within 3 s -> "got", else "none"
cat > "$T/listen.py" <<'EOF'
import socket, sys
fam = socket.AF_INET6 if sys.argv[1] == "6" else socket.AF_INET
s = socket.socket(fam, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
if fam == socket.AF_INET:
    s.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
    s.bind(("0.0.0.0", int(sys.argv[2])))
else:
    s.bind(("::", int(sys.argv[2])))
    if len(sys.argv) > 3:
        import struct
        mreq = socket.inet_pton(socket.AF_INET6, sys.argv[3]) + struct.pack("@I", 0)
        s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_JOIN_GROUP, mreq)
s.settimeout(3)
try:
    s.recvfrom(2048); print("got")
except Exception:
    print("none")
EOF
# send <ns> <family> <sport> <dst> <dport> [ifname]
cat > "$T/send.py" <<'EOF'
import socket, sys, time
fam = socket.AF_INET6 if sys.argv[1] == "6" else socket.AF_INET
s = socket.socket(fam, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
if fam == socket.AF_INET:
    s.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
if len(sys.argv) > 5:
    s.setsockopt(socket.SOL_SOCKET, socket.SO_BINDTODEVICE, sys.argv[5].encode())
s.bind(("0.0.0.0" if fam == socket.AF_INET else "::", int(sys.argv[2])))
dst = sys.argv[3]
if fam == socket.AF_INET6 and dst.startswith("ff02"):
    idx = socket.if_nametoindex(sys.argv[5])
    addr = (dst, int(sys.argv[4]), 0, idx)
else:
    addr = (dst, int(sys.argv[4]))
for _ in range(3):
    s.sendto(b"x" * 64, addr); time.sleep(0.3)
EOF
# ra <ns> <ifname>: three ICMPv6 router advertisements (type 134) to ff02::1; rarecv <ns>: one within 3 s?
cat > "$T/ra.py" <<'EOF'
import socket, sys, time
s = socket.socket(socket.AF_INET6, socket.SOCK_RAW, socket.IPPROTO_ICMPV6)
s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_MULTICAST_HOPS, 255)
idx = socket.if_nametoindex(sys.argv[1])
pkt = bytes([134, 0, 0, 0, 64, 0, 0, 30, 0, 0, 0, 0, 0, 0, 0, 0])
for _ in range(3):
    s.sendto(pkt, ("ff02::1", 0, 0, idx)); time.sleep(0.3)
EOF
cat > "$T/rarecv.py" <<'EOF'
import socket
s = socket.socket(socket.AF_INET6, socket.SOCK_RAW, socket.IPPROTO_ICMPV6)
s.settimeout(3)
try:
    while True:
        b, _ = s.recvfrom(2048)
        if b and b[0] == 134:
            print("got"); break
except Exception:
    print("none")
EOF
path(){ # path <label> <listen-ns> <family> <port> <send-ns> <sport> <dst> <want> [send-if] [mcast]
	local lbl=$1 lns=$2 fam=$3 lp=$4 sns=$5 sp=$6 dst=$7 want=$8 sif=${9:-} mc=${10:-}
	ip netns exec $lns python3 "$T/listen.py" $fam $lp $mc > "$T/out" & local pid=$!
	sleep 0.5; ip netns exec $sns python3 "$T/send.py" $fam $sp "$dst" $lp $sif || no "$lbl: the sender failed (harness)"; wait $pid
	ck "$lbl" "$(cat "$T/out")" "$want"
}
# --- DHCPv4 (server 67, client 68)
path "P1 forward: DHCP reply from the mesh to an AP client is dropped" $A 4 68 $M 67 255.255.255.255 none eth0
path "P1 forward: DHCP request from an AP client to the mesh is dropped" $M 4 67 $A 68 255.255.255.255 none eth0
path "P1 input: DHCP request from the mesh to the node is dropped" $N 4 67 $M 68 255.255.255.255 none eth0
path "P1 output: the node's DHCP reply does not leave through bat0"      $M 4 68 $N 67 255.255.255.255 none br-ahwlan
path "P1 control: DHCP request from an AP client reaches the node" $N 4 67 $A 68 255.255.255.255 got eth0
path "P1 control: DHCP through eth0 (bench) reaches the AP client" $A 4 68 $E 67 255.255.255.255 got eth0
path "P1 control: the node's DHCP reply reaches the AP client"            $A 4 68 $N 67 255.255.255.255 got br-ahwlan
# --- DHCPv6 (server 547, client 546), multicast ff02::1:2 to servers
path "P1 forward: DHCPv6 solicit from the mesh to the AP side is dropped" $A 6 547 $M 546 ff02::1:2 none eth0 ff02::1:2
path "P1 input: DHCPv6 from the mesh to the node is dropped"             $N 6 547 $M 546 ff02::1:2 none eth0 ff02::1:2
path "P1 control: DHCPv6 from an AP client reaches the node"             $N 6 547 $A 546 ff02::1:2 got eth0 ff02::1:2
# --- router advertisements
ra(){ local lbl=$1 lns=$2 sns=$3 want=$4
	ip netns exec $lns python3 "$T/rarecv.py" > "$T/out" & local pid=$!
	sleep 0.5; ip netns exec $sns python3 "$T/ra.py" eth0; wait $pid
	ck "$lbl" "$(cat "$T/out")" "$want"; }
ra "P1 forward: an RA from the mesh does not reach an AP client" $A $M none
ra "P1 control: an RA from eth0 (bench) reaches an AP client"     $A $E got
# --- ping still crosses bat0 (P2)
r=$(ip netns exec $M ping -c 2 -W 2 10.41.9.4 >/dev/null 2>&1 && echo ok || echo lost)
ck "P2 ping from the mesh to an AP client passes" "$r" ok
r=$(ip netns exec $N ping -c 2 -W 2 10.41.9.2 >/dev/null 2>&1 && echo ok || echo lost)
ck "P2 ping from the node to the mesh passes" "$r" ok
fin
