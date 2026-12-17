#!/bin/sh
# tests/343/airtime/capture.sh — #343 design v3 §12 (D11): capture what the voice stream costs on ONE node.
# Runs on the node (busybox ash, tcpdump, batctl, ping; no python, no `timeout` — checked on 節點 C 2026-12-15). Read-only apart from files in $OUT (tmpfs).
#
#   capture.sh <label> <seconds> [peer-ip] [halow-if]
#     label     free text, e.g. m1-idle, m2-one-talker, m4b-two-groups
#     seconds   capture length (M1: 600, the others: 60)
#     peer-ip   optional: ping it every second during the capture (M4; busybox ping takes whole seconds only)
#     halow-if  HaLow mesh netdev batman uses as hard interface (default: first hardif in `batctl if`)
#
# Writes $OUT/<label>/ : bat0.pcap (voice packets as batman delivers/sends them), radio.pcap (batman broadcast
# frames carrying voice on the radio interface, incl. every re-send), orig-*.txt (batctl o every 5 s), ping.txt,
# meta.txt. Copy the directory to the PC and run analyze.py on it. A capture that saw no packet at all on an
# interface says so in meta.txt and analyze.py FAILS it (an empty capture is not a pass).
set -u
LABEL=${1:?label}; SECS=${2:?seconds}; PEER=${3:-}; HIF=${4:-}
OUT=/tmp/run/batman/343-airtime/$LABEL
[ -n "$HIF" ] || HIF=$(batctl if 2>/dev/null | awk -F: 'NR==1{print $1}')
[ -n "$HIF" ] || { echo "capture: no batman hard interface (not joined?)" >&2; exit 2; }
mkdir -p "$OUT" && chmod 700 "$(dirname "$OUT")" "$OUT"

# Voice = IPv4 to 239.192.41.0/24 (design §3.3). On the radio interface it rides inside a batman-adv broadcast
# packet: outer ethertype 0x4305, batadv_bcast_packet is 14 bytes (type 0x01 at ether[14], seqno at ether[18:4]),
# then the inner Ethernet header (14) and IPv4: inner IP dst at ether[14+14+14+16] = ether[58:4].
VOICE_RADIO='ether proto 0x4305 and ether[14]=0x01 and ether[58:4] & 0xffffff00 = 0xefc02900'
VOICE_BAT0='dst net 239.192.41.0/24'

{
	echo "label=$LABEL secs=$SECS peer=$PEER hif=$HIF host=$(cat /proc/sys/kernel/hostname)"
	echo "start_uptime=$(cut -d' ' -f1 /proc/uptime)"
	echo "build=$(grep BATMAN_VERSION /etc/batman-build 2>/dev/null)"
	echo "hif_mac=$(cat /sys/class/net/$HIF/address 2>/dev/null)"
	echo "neighbours:"; batctl n 2>/dev/null
	echo "comms-status:"; cat /tmp/run/openmanetd-comms/comms-status 2>/dev/null || echo "(none)"
} > "$OUT/meta.txt"

tcpdump -ni bat0 -s 200 -w "$OUT/bat0.pcap" "$VOICE_BAT0" 2>"$OUT/tcpdump-bat0.err" &
P1=$!
tcpdump -ni "$HIF" -s 200 -w "$OUT/radio.pcap" "$VOICE_RADIO" 2>"$OUT/tcpdump-radio.err" &
P2=$!
P3=""
if [ -n "$PEER" ]; then
	ping -i 1 -w "$SECS" "$PEER" > "$OUT/ping.txt" 2>&1 &
	P3=$!
fi
i=0
while [ "$i" -lt "$SECS" ]; do
	batctl o > "$OUT/orig-$(printf %04d "$i").txt" 2>&1
	sleep 5; i=$((i + 5))
done
# the image has no `timeout`: stop the captures gently (INT lets tcpdump flush the pcap)
kill -INT $P1 $P2 2>/dev/null
wait $P1 $P2 ${P3:+$P3}
echo "end_uptime=$(cut -d' ' -f1 /proc/uptime)" >> "$OUT/meta.txt"
cat "$OUT"/tcpdump-*.err >> "$OUT/meta.txt"
echo "$OUT"
