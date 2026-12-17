#!/bin/bash
# tests/343/comms-filter-343.sh [repo-root] — #343 (design review: Batman-P#38) voice only over the mesh (D19): the rom's
# batman-comms.nft and the voice line of batman-input.nft, loaded for real (trace T7, T9, SC-1, SC-2, SC-4, DP-8, IC-8).
#   input    voice from the mesh (bat0) reaches the node; from eth0 or the phone AP it does not
#   forward  voice never crosses the bridge between bat0 and eth0 / the AP, either way
#   output   the node's voice leaves through bat0 only, and only from root
#   size     a voice datagram longer than 480 bytes (IP) is dropped; 400 bytes of payload pass
#   rate     a burst of 300 from one source is cut by the meter (120/s, burst 60)
# Built like tests/463/dhcp-filter-463.sh: a "node" namespace with bridge br-ahwlan and three veth ports named bat0,
# eth0, phy1-ap0, each to its own peer namespace. Needs root and the nft bridge family (not in WSL: CI only).
# Files under test: feed/batman-prov/files/batman-comms.nft (new), feed/batman-prov/files/batman-input.nft
# Negative control on main 2eab44dd: batman-comms.nft does not exist and batman_input drops the voice ports, so the
# mesh -> node case and every "dropped" case FAIL. Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
COMMS=$R/feed/batman-prov/files/batman-comms.nft
IN=$R/feed/batman-prov/files/batman-input.nft
G=239.192.41.1; P=38801
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "COMMS-343 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
fin0(){ echo "FAIL $1"; echo "COMMS-343 cases=0 fails=1"; exit 1; }
[ "$(id -u)" = 0 ] || fin0 "needs root"
for t in nft ip python3 setpriv; do command -v $t >/dev/null || fin0 "$t missing"; done
N=cm343n$$; M=cm343m$$; E=cm343e$$; A=cm343a$$; T=$(mktemp -d); chmod 755 "$T"
cleanup(){ for n in $N $M $E $A; do ip netns del $n 2>/dev/null; done; rm -rf "$T"; }
trap cleanup EXIT
for n in $N $M $E $A; do ip netns add $n || fin0 "cannot create namespaces"; ip -n $n link set lo up; done
ip -n $N link add br-ahwlan type bridge mcast_snooping 0 && ip -n $N link set br-ahwlan up
pn=0
port(){ # port <node-side name> <peer ns> <peer addr> (unique temporary names: see dhcp-filter-463.sh)
	pn=$((pn + 1))
	ip link add p$$x$pn type veth peer name q$$x$pn
	ip link set p$$x$pn netns $N name "$1"; ip link set q$$x$pn netns "$2" name eth0
	ip -n $N link set "$1" master br-ahwlan up; ip -n "$2" link set eth0 up; ip -n "$2" addr add "$3"/16 dev eth0
	ip -n "$2" route add 239.192.41.0/24 dev eth0
}
port bat0 $M 10.41.9.2; port eth0 $E 10.41.9.3; port phy1-ap0 $A 10.41.9.4
ip -n $N addr add 10.41.9.1/16 dev br-ahwlan; ip -n $N route add 239.192.41.0/24 dev br-ahwlan
{ ip netns exec $N nft add table bridge probe343 && ip netns exec $N nft delete table bridge probe343; } 2>/dev/null ||   # nft -c does not load the module
	fin0 "this kernel has no nft bridge family (WSL): run in CI"
sleep 2
ip netns exec $M ping -c1 -W2 10.41.9.4 >/dev/null 2>&1 || fin0 "harness: no path across the bridge before any table"
ip netns exec $N nft -f "$IN" || no "batman-input.nft does not load"
if [ -f "$COMMS" ]; then ip netns exec $N nft -f "$COMMS" || no "batman-comms.nft does not load"
else no "batman-comms.nft does not exist (the negative control)"; fi

# listen <ns> <out> [count-window-s]: joins $G on eth0 / br-ahwlan, prints how many datagrams arrived (0 = none)
cat > "$T/listen.py" <<'EOF'
import socket, struct, sys, time
g, port, ifn, win = sys.argv[1], int(sys.argv[2]), sys.argv[3], float(sys.argv[4])
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("0.0.0.0", port))
ip = socket.inet_aton(g)
idx = socket.if_nametoindex(ifn)
s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, struct.pack("4s4si", ip, socket.inet_aton("0.0.0.0"), idx))  # ip_mreqn
s.settimeout(0.2)
n, end = 0, time.time() + win
while time.time() < end:
    try:
        s.recvfrom(4096); n += 1
    except Exception:
        pass
print(n)
EOF
# send <count> <payload bytes> <ifname>: count datagrams to $G:$P out of ifname, as fast as the socket takes them
cat > "$T/send.py" <<'EOF'
import socket, sys
g, port, n, size, ifn = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4]), sys.argv[5]
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_BINDTODEVICE, ifn.encode())
s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 1)
s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_LOOP, 0)
pkt = bytes([0x80, 111]) + bytes(size - 2)
# a datagram nft drops on this host's output path fails sendto with EPERM: that is the drop, not a sender fault
eperm = 0
for _ in range(n):
    try:
        s.sendto(pkt, (g, port))
    except PermissionError:
        eperm += 1
if eperm:
    print("eperm", eperm, file=sys.stderr)
EOF
chmod 644 "$T/listen.py" "$T/send.py"
# flow <label> <listen-ns> <listen-if> <send-ns> <send-if> <want 0|got> [count] [size] [as-user]
flow(){ local lbl=$1 lns=$2 lif=$3 sns=$4 sif=$5 want=$6 cnt=${7:-3} sz=${8:-100} usr=${9:-} n run=()
	[ -n "$usr" ] && run=(setpriv --reuid="$usr" --regid="$usr" --clear-groups)
	ip netns exec $lns python3 "$T/listen.py" $G $P $lif 2 > "$T/out" & local pid=$!
	sleep 0.5
	ip netns exec $sns "${run[@]}" python3 "$T/send.py" $G $P $cnt $sz $sif || no "$lbl: the sender failed (harness)"
	wait $pid; n=$(cat "$T/out")
	case "$want" in 0) ck "$lbl" "$n" 0 ;; got) [ "${n:-0}" -gt 0 ] && ok "$lbl ($n)" || no "$lbl: nothing arrived" ;; esac
}
# --- input: only from the mesh
flow "input: mesh (bat0) -> node arrives"                      $N br-ahwlan $M eth0 got
flow "input: eth0 -> node is dropped"                          $N br-ahwlan $E eth0 0
flow "input: phone AP -> node is dropped"                      $N br-ahwlan $A eth0 0
# --- forward: never across the bridge. This proves the rule text on the CI kernel only: on the node kernel the bridge
# forward hook does not see this multicast, and the node relies on the input and output chains (#343, owner decision D22).
flow "forward: mesh -> phone AP is dropped"                    $A eth0 $M eth0 0
flow "forward: mesh -> eth0 is dropped"                        $E eth0 $M eth0 0
flow "forward: eth0 -> mesh is dropped"                        $M eth0 $E eth0 0
flow "forward: phone AP -> mesh is dropped"                    $M eth0 $A eth0 0
# --- output: through bat0 only, and only from root
flow "output: node -> mesh arrives (root)"                     $M eth0 $N br-ahwlan got
flow "output: node -> eth0 is dropped"                         $E eth0 $N br-ahwlan 0
flow "output: node -> phone AP is dropped"                     $A eth0 $N br-ahwlan 0
flow "output: a non-root sender reaches nobody on the mesh"    $M eth0 $N br-ahwlan 0 3 100 65534
# --- local unicast (security review of #572): a non-root process on the node, bound to one of its other addresses,
# sends RTP to 127.0.0.1 on a voice port. It arrives over lo, which no bridge rule sees and batman_input accepts, and
# openmanetd's loopback check drops only 127/8 sources and its own address. batman_comms_out must drop it by port.
cat > "$T/ucast.py" <<'PYEOF'
import socket, sys
src, port, n = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind((src, 0))
eperm = 0
for _ in range(n):
    try:
        s.sendto(bytes([0x80, 111]) + bytes(98), ("127.0.0.1", port))
    except PermissionError:
        eperm += 1
if eperm:
    print("eperm", eperm, file=sys.stderr)
PYEOF
chmod 644 "$T/ucast.py"
lflow(){ local lbl=$1 want=$2 usr=${3:-} n run=()
	[ -n "$usr" ] && run=(setpriv --reuid="$usr" --regid="$usr" --clear-groups)
	ip netns exec $N python3 "$T/listen.py" $G $P br-ahwlan 2 > "$T/out" & local pid=$!
	sleep 0.5
	ip netns exec $N "${run[@]}" python3 "$T/ucast.py" 10.41.9.1 $P 3 || no "$lbl: the sender failed (harness)"
	wait $pid; n=$(cat "$T/out")
	case "$want" in 0) ck "$lbl" "$n" 0 ;; got) [ "${n:-0}" -gt 0 ] && ok "$lbl ($n)" || no "$lbl: nothing arrived" ;; esac
}
lflow "local: root unicast to 127.0.0.1 voice port arrives (control)" got
lflow "local: non-root unicast to 127.0.0.1 voice port is dropped"    0 65534
# --- size: 400 bytes of payload pass, 500 do not
flow "size: 400-byte payload from the mesh arrives"            $N br-ahwlan $M eth0 got 3 400
flow "size: 500-byte payload from the mesh is dropped"         $N br-ahwlan $M eth0 0 3 500
# --- rate: 300 back to back from one source; the meter lets about the burst through
ip netns exec $N python3 "$T/listen.py" $G $P br-ahwlan 3 > "$T/out" & pid=$!
sleep 0.5; ip netns exec $M python3 "$T/send.py" $G $P 300 100 eth0; wait $pid; n=$(cat "$T/out")
if [ "${n:-0}" -ge 30 ] && [ "${n:-0}" -le 200 ]; then ok "rate: 300 sent back to back, $n arrived (meter 120/s burst 60)"
else no "rate: 300 sent back to back, ${n:-?} arrived (want 30..200)"; fi
# --- other traffic is untouched: ping across the bridge both ways
r=$(ip netns exec $M ping -c 2 -W 2 10.41.9.4 >/dev/null 2>&1 && echo ok || echo lost); ck "control: ping mesh -> AP client passes" "$r" ok
r=$(ip netns exec $E ping -c 2 -W 2 10.41.9.1 >/dev/null 2>&1 && echo ok || echo lost); ck "control: ping eth0 -> node passes" "$r" ok
fin
