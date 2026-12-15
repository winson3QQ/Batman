#!/bin/bash
# run343.sh — #343 airtime (design v3 §12) on two borrowed nodes, single hop. Runs on the PC (Git Bash).
#   run343.sh snap <tag>            read-only snapshot of both nodes into out/<tag>-<node>.txt
#   run343.sh push                  copy capture.sh + rtpsend into /tmp/343 on both
#   run343.sh run <label> <mode>    one 60 s capture on both nodes; mode: none | one | two-same | two-groups
#   run343.sh fetch                 copy every capture dir back to out/cap/<node>/
#   run343.sh clean                 rm -rf /tmp/343 and /tmp/run/batman/343-airtime on both
# Config (env): A_HOST B_HOST (ssh targets), A_KH B_KH (known_hosts files), A_IP B_IP (mesh IPv4 for ping)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)

OUT=$HERE/out; mkdir -p "$OUT/cap"
: "${A_HOST:?}" "${B_HOST:?}" "${A_KH:?}" "${B_KH:?}" "${A_IP:?}" "${B_IP:?}"
on() { # on A|B cmd...
	local h kh; if [ "$1" = A ]; then h=$A_HOST; kh=$A_KH; else h=$B_HOST; kh=$B_KH; fi; shift
	ssh -o ConnectTimeout=10 -o BatchMode=yes -o UserKnownHostsFile="$kh" "root@$h" "$@" 2>&1 | grep -v "pq.html\|post-quantum\|store now"
}
cp_to() { local h kh; if [ "$1" = A ]; then h=$A_HOST; kh=$A_KH; else h=$B_HOST; kh=$B_KH; fi
	scp -q -o ConnectTimeout=10 -o BatchMode=yes -o UserKnownHostsFile="$kh" "$2" "root@[$h]:$3" 2>&1 | grep -v "pq.html\|post-quantum\|store now"; }
SNAP='echo "## $(cat /proc/sys/kernel/hostname) up=$(cut -d" " -f1 /proc/uptime)"; grep BATMAN_VERSION /etc/batman-build
batman-slot status 2>/dev/null | head -5
md5sum /etc/openmanetd/config.yml; sed -n "/^comms:/,/^[a-z]/p" /etc/openmanetd/config.yml | grep -E "enable|controlSource"
nft list ruleset | md5sum; uci changes | md5sum; uci changes | head -5
lsusb | grep -i 0d8c || echo "no VLM"; batctl if; batctl n | head -8
ls /tmp/343 /tmp/run/batman/343-airtime 2>&1 | head -5; df /opt/batdata | tail -1'
case "${1:-}" in
snap)	for n in A B; do on $n "$SNAP" > "$OUT/${2:?tag}-$n.txt"; cat "$OUT/$2-$n.txt"; done ;;
push)	for n in A B; do on $n 'mkdir -p /tmp/343 && chmod 700 /tmp/343'
		cp_to $n "$HERE/capture.sh" /tmp/343/capture.sh
		cp_to $n "$HERE/rtpsend/rtpsend" /tmp/343/rtpsend
		on $n 'chmod 700 /tmp/343/rtpsend; sha256sum /tmp/343/rtpsend /tmp/343/capture.sh'; done ;;
run)	L=${2:?label}; M=${3:?mode}; T0=$(date +%s)
	on A "sh /tmp/343/capture.sh $L 60 $B_IP >/tmp/343/$L.log 2>&1 &" ; on B "sh /tmp/343/capture.sh $L 60 $A_IP >/tmp/343/$L.log 2>&1 &"
	sleep 4
	case $M in
	none) ;;
	one) on A "/tmp/343/rtpsend -secs 50 -port 38801 -ssrc 0x343a0001" ;;
	two-same) on A "/tmp/343/rtpsend -secs 50 -port 38801 -ssrc 0x343a0001" & on B "/tmp/343/rtpsend -secs 50 -port 38801 -ssrc 0x343b0002"; wait ;;
	two-groups) on A "/tmp/343/rtpsend -secs 50 -port 38801 -ssrc 0x343a0001" & on B "/tmp/343/rtpsend -secs 50 -port 38803 -ssrc 0x343b0002"; wait ;;
	*) echo "mode?"; exit 2 ;;
	esac
	while [ $(( $(date +%s) - T0 )) -lt 70 ]; do sleep 2; done; on A "cat /tmp/343/$L.log"; on B "cat /tmp/343/$L.log" ;;
fetch)	for n in A B; do h=$([ $n = A ] && echo "$A_HOST" || echo "$B_HOST"); kh=$([ $n = A ] && echo "$A_KH" || echo "$B_KH")
		mkdir -p "$OUT/cap/$n"; scp -q -r -o BatchMode=yes -o UserKnownHostsFile="$kh" "root@[$h]:/tmp/run/batman/343-airtime/*" "$OUT/cap/$n/" 2>&1 | grep -v "pq.html\|post-quantum\|store now"; done; ls "$OUT/cap"/* ;;
clean)	for n in A B; do on $n 'rm -rf /tmp/343 /tmp/run/batman/343-airtime; ls /tmp/343 /tmp/run/batman/343-airtime 2>&1 | head -2'; done ;;
*)	sed -n 2,9p "$0"; exit 2 ;;
esac
