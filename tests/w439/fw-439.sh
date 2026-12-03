#!/bin/bash
# tests/w439/fw-439.sh [repo-root] — #439 (docs/design/439-web-services.md §4.4, §15 N1): the rom's batman-input.nft
# loaded for real in a network namespace ("node") and probed from a second one ("peer") over a veth pair.
#   N1a  the file loads; loading it three times leaves the same number of rules (delete-and-recreate)
#   N1b  from the peer: tcp 22 answers; tcp 80, 443, 7681, 8080, 8081, 8087 do not (listeners ARE there — on a node
#        without the table the same connects succeed: the control); udp 16962 and 5353 arrive, udp 6969 and 547 do not
#   N1c  the same over IPv6 link-local (the mesh side's own addressing)
#   N1d  loopback inside the node is not filtered (openmanetd's UI talks to its API on 127.0.0.1)
#   N1e  a non-root process on the node cannot send udp 16962 (multicast or unicast); root can
# Needs root (namespaces, nft). Negative control: `sudo bash tests/w439/fw-439.sh <tree without the file>` — every
# "does not answer" case fails because nothing filters. Zero cases = FAIL.
set -u
R=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
NFT=$R/feed/batman-prov/files/batman-input.nft
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
ck(){ if [ "$2" = "$3" ]; then ok "$1"; else no "$1: got [$2] want [$3]"; fi; }
fin(){ echo "FW-439 cases=$cases fails=$fails"; [ "$cases" -gt 0 ] && [ "$fails" = 0 ]; }
[ "$(id -u)" = 0 ] || { echo "FAIL needs root"; echo "FW-439 cases=0 fails=1"; exit 1; }
for t in nft ip python3; do command -v $t >/dev/null || { echo "FAIL $t missing"; echo "FW-439 cases=0 fails=1"; exit 1; }; done
A=w439n$$; B=w439p$$; T=$(mktemp -d)
cleanup(){ pkill -f "w439-listen-$$" 2>/dev/null; ip netns del $A 2>/dev/null; ip netns del $B 2>/dev/null; rm -rf "$T"; }
trap cleanup EXIT
ip netns add $A && ip netns add $B || { echo "FAIL cannot create namespaces"; echo "FW-439 cases=0 fails=1"; exit 1; }
ip link add va$$ type veth peer name vb$$ && ip link set va$$ netns $A name br-ahwlan && ip link set vb$$ netns $B name eth0
ip -n $A addr add 10.41.9.1/16 dev br-ahwlan; ip -n $B addr add 10.41.9.2/16 dev eth0
for n in $A $B; do ip -n $n link set lo up; done; ip -n $A link set br-ahwlan up; ip -n $B link set eth0 up
sleep 2   # IPv6 DAD on the link-local addresses
LLA=$(ip -n $A -6 -o addr show dev br-ahwlan scope link | awk '{print $4}' | cut -d/ -f1)
# listeners on the node: every tcp port under test, on all addresses, v4 and v6; udp sinks that record what arrives
cat > "$T/listen.py" <<'PY'
import socket, sys, select, os
tag, out, tcp, udp = sys.argv[1], sys.argv[2], sys.argv[3].split(','), sys.argv[4].split(',')
socks = {}
for p in tcp:
    s = socket.socket(socket.AF_INET6, socket.SOCK_STREAM); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0); s.bind(('::', int(p))); s.listen(8); socks[s] = ('t', p)
for p in udp:
    s = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
    s.bind(('::', int(p))); socks[s] = ('u', p)
open(out + '.ready', 'w').close()
while True:
    r, _, _ = select.select(list(socks), [], [])
    for s in r:
        k, p = socks[s]
        if k == 't':
            c, _ = s.accept(); c.close()
        else:
            s.recvfrom(100)
            with open(out, 'a') as f: f.write(p + '\n')
PY
cat > "$T/probe.py" <<'PY'
import socket, sys
kind, host, port = sys.argv[1], sys.argv[2], int(sys.argv[3])
fam = socket.AF_INET6 if ':' in host else socket.AF_INET
addr = socket.getaddrinfo(host, port, fam)[0][4]
if kind == 'tcp':
    s = socket.socket(fam, socket.SOCK_STREAM); s.settimeout(2)
    try: s.connect(addr); print('open')
    except Exception as e: print('closed')
else:
    s = socket.socket(fam, socket.SOCK_DGRAM)
    try: s.sendto(b'x', addr); print('sent')
    except Exception as e: print('refused:' + type(e).__name__)
PY
TCP=22,53,80,443,7681,8080,8081,8087,8095; UDP=53,67,547,5353,6969,16962
ip netns exec $A python3 "$T/listen.py" "w439-listen-$$" "$T/udp" $TCP $UDP &
for i in 1 2 3 4 5 6 7 8 9 10; do [ -e "$T/udp.ready" ] && break; sleep 0.5; done
[ -e "$T/udp.ready" ] || { no "listeners did not start"; fin; exit 1; }
tcp(){ ip netns exec $B python3 "$T/probe.py" tcp "$1" "$2"; }
udp_in(){ : > "$T/udp"; ip netns exec $B python3 "$T/probe.py" udp "$1" "$2" >/dev/null; sleep 0.5; grep -cx "$2" "$T/udp"; }
# control: before the table, everything answers (the listeners are real)
ck "control: without the table tcp 8080 answers" "$(tcp 10.41.9.1 8080)" open
ck "control: without the table udp 6969 arrives" "$(udp_in 10.41.9.1 6969)" 1
if [ -f "$NFT" ]; then
	ip netns exec $A nft -f "$NFT" 2>"$T/err"; ck "N1a the file loads" "$? $(head -c 200 "$T/err")" "0 "
	n1=$(ip netns exec $A nft list ruleset | grep -c .); ip netns exec $A nft -f "$NFT"; ip netns exec $A nft -f "$NFT"
	ck "N1a three loads leave the same ruleset size" "$(ip netns exec $A nft list ruleset | grep -c .)" "$n1"
else
	no "N1a $NFT does not exist (nothing filters: the cases below show it)"
fi
for h in 10.41.9.1 "$LLA%eth0"; do
	fam=v4; case "$h" in *:*) fam=v6-link-local ;; esac
	ck "N1b/c $fam tcp 22 answers" "$(tcp "$h" 22)" open
	ck "N1b/c $fam tcp 8095 passes this table (batman_http_in filters it on a node)" "$(tcp "$h" 8095)" open
	for p in 80 443 7681 8080 8081 8087; do ck "N1b/c $fam tcp $p does not answer" "$(tcp "$h" $p)" closed; done
	for p in 53 67 5353 16962; do ck "N1b/c $fam udp $p arrives" "$(udp_in "$h" $p)" 1; done
	for p in 547 6969; do ck "N1b/c $fam udp $p does not arrive" "$(udp_in "$h" $p)" 0; done
done
ck "N1b ping still answers" "$(ip netns exec $B ping -c 1 -W 2 10.41.9.1 >/dev/null 2>&1 && echo yes || echo no)" yes
ck "N1d loopback on the node is not filtered (8087)" "$(ip netns exec $A python3 "$T/probe.py" tcp 127.0.0.1 8087)" open
# N1e: who may send alfred's port from the node
snd(){ ip netns exec $A setpriv --reuid "$1" --regid "$1" --clear-groups python3 "$T/probe.py" udp "$2" 16962 2>/dev/null; }
chmod 755 "$T"; chmod 644 "$T/probe.py"
ck "N1e root sends udp 16962" "$(snd 0 10.41.9.2)" sent
ck "N1e uid 65534 cannot send udp 16962 (unicast)" "$(snd 65534 10.41.9.2 | cut -d: -f1)" refused
ck "N1e uid 65534 cannot send udp 16962 (ff02::1 on the bridge)" "$(snd 65534 ff02::1%br-ahwlan | cut -d: -f1)" refused
ck "N1e uid 65534 may still send other udp (53)" "$(ip netns exec $A setpriv --reuid 65534 --regid 65534 --clear-groups python3 "$T/probe.py" udp 10.41.9.2 53)" sent
fin
