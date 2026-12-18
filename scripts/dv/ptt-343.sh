# shellcheck shell=bash
# scripts/dv/ptt-343.sh — #343 mesh PTT suites (design review: Batman-P#38; trace rows T1, T8, T9, T16, T22, OW-4,
# IC-3, LC-7), sourced by daily-validation.sh after state-layout-255.sh (it uses sl_ssh / sl_tag). Each function prints
# PASS / FAIL lines and returns non-zero on any FAIL (or on no PASS). No VLM is needed: a bench node without one rests
# in waiting(no_openvlm), and that is what these check.
#   tier A (read-only, plus one unprivileged datagram to the voice group):
#     chk_ptt_343 <node...>   on each node:
#       T1   /etc/openmanetd/config.yml: comms on, controlSource openvlm, maxTxSeconds 120, playbackLatencyMs 20
#       T8   batman_fw_ok (fwcheck) answers rc 0 and both voice tables carry their rule
#       T16  /tmp/run/openmanetd-comms/comms-status: root's regular file, 0600 in a 0700 directory, unreadable as nobody, rewritten within 15 s, a known state and
#            reason, and NOT on #41's DB tmpfs (/tmp/run/openmanetd: a DB flood fills that mount and would hide the voice
#            status — #343 / #41 review 2026-12-17, owner); halow-status has exactly one voice line, at INFO or OK
#       T17  a plugged 0d8c:0012 (OpenVLM-class CM108) is in use: state up (firmware#55); none plugged -> one INFO line
#       T9   a datagram from `nobody` to 239.192.41.1:38801 is dropped by "batman-comms: non-root" (its counter moves);
#            sent with start-stop-daemon -c nobody (the image has no su and no UDP nc) via lua + nixio
#   tier B (changes the firewall for a moment: fw4 reload three times):
#     bchk_ptt_fw_343 <node>  T22 / OW-4 / LC-7: the rule counts of batman_comms and batman_comms_out are the same
#                             after each reload, and batman_fw_ok still answers rc 0
# A pre-#343 image (no batman-comms.nft in ruleset-post) makes each suite print ONE line
# "FAIL pre-#343 image: <node> runs <version>" and do nothing else (KNOWN #343 until it ships).
# P343_FORCE=1 skips that gate: only to record negative controls on a pre-#343 image (harness PR body).
p343_fixed() {   # $1 node
	[ "${P343_FORCE:-}" = 1 ] && return 0
	local v; v=$(sl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; [ -r /usr/share/nftables.d/ruleset-post/batman-comms.nft ] && echo FIXED')
	grep -q FIXED <<< "$v" && return 0; [ -n "$v" ] || { echo "FAIL $1: no answer over ssh (CONNECTION)"; return 1; }; echo "FAIL pre-#343 image: $1 runs $(head -1 <<< "$v") (no batman-comms.nft)"; return 1; }

chk_ptt_343() {
	local n r=0
	for n in "$@"; do
		p343_fixed "$n" || { r=1; continue; }
		sl_ssh "$n" 90 '
			# T1: the shipped defaults (key names as the patch writes them; A18)
			C=/etc/openmanetd/config.yml
			c=$(awk "/^comms:/{f=1;next} /^[^ #]/{f=0} f" "$C" 2>/dev/null)
			[ -n "$c" ] || echo "FAIL T1 no comms block in $C"
			for kv in "enable: true" "controlSource: openvlm" "maxTxSeconds: 120" "playbackLatencyMs: 20"; do
				echo "$c" | grep -Eq "^  $kv( |\$)" && echo "PASS T1 $kv" || echo "FAIL T1 $C comms has no \"$kv\""
			done
			# T8: one firewall check, the voice tables included
			if [ -r /usr/lib/batman/fwcheck.sh ]; then . /usr/lib/batman/fwcheck.sh; w=$(batman_fw_ok) && echo "PASS T8 batman_fw_ok rc 0" || echo "FAIL T8 $w"
			else echo "FAIL T8 no /usr/lib/batman/fwcheck.sh"; fi
			nft list table bridge batman_comms 2>/dev/null | grep -q "batman-comms: only bat0" && echo "PASS T8 batman_comms has its rule" || echo "FAIL T8 batman_comms not loaded or without its rule"
			nft list table inet batman_comms_out 2>/dev/null | grep -q "batman-comms: non-root" && echo "PASS T8 batman_comms_out has its rule" || echo "FAIL T8 batman_comms_out not loaded or without its rule"
			# T16: the status file and the voice line
			S=/tmp/run/openmanetd-comms/comms-status
			if [ -L "$S" ]; then echo "FAIL T16 $S is a symlink"
			elif [ ! -f "$S" ]; then echo "FAIL T16 no $S"
			else
				[ -n "$(find "$S" -maxdepth 0 -user 0 2>/dev/null)" ] && echo "PASS T16 $S is root'"'"'s" || echo "FAIL T16 $S not owned by root"
				age=$(( $(date +%s) - $(date -r "$S" +%s) ))
				[ "$age" -ge 0 ] && [ "$age" -le 15 ] && echo "PASS T16 rewritten ${age}s ago" || echo "FAIL T16 last written ${age}s ago (limit 15)"
				st=$(sed -n "s/^state=//p" "$S"); rs=$(sed -n "s/^reason=//p" "$S")
				case "$st" in up|waiting|disabled|unsupported|invalid|backoff_panic) echo "PASS T16 state=$st reason=$rs" ;; *) echo "FAIL T16 unknown state [$st]" ;; esac
				case "$rs" in none|no_iface|no_ipv4|listen|no_openvlm|hid|panic|config) ;; *) echo "FAIL T16 unknown reason [$rs]" ;; esac
				# only root reads it (owner 2026-12-18): 0600 in a 0700 directory, and a read as nobody is refused
				[ -n "$(find "$S" -maxdepth 0 -perm 600 2>/dev/null)" ] && echo "PASS T16 $S is 0600" || echo "FAIL T16 $S is not 0600 [$(ls -ln "$S" | cut -c1-10)]"
				[ -n "$(find "${S%/*}" -maxdepth 0 -perm 700 2>/dev/null)" ] && echo "PASS T16 ${S%/*} is 0700" || echo "FAIL T16 ${S%/*} is not 0700 [$(ls -lnd "${S%/*}" | cut -c1-10)]"
				P=/tmp/run/batman-dv.p343r.pid; rm -f $P
				if lua -e "require \"nixio\"" 2>/dev/null; then
					o=$(start-stop-daemon -S -p $P -c nobody -x /usr/bin/lua -- -e "print(io.open([[$S]]) and [[nobody-read]] or [[nobody-denied]])" 2>&1)
					case "$o" in *nobody-denied*) echo "PASS T16 nobody cannot read $S" ;; *nobody-read*) echo "FAIL T16 nobody can read $S" ;; *) echo "FAIL T16 harness: the read as nobody did not run [$o]" ;; esac
				else echo "FAIL T16 harness: no lua in the image (no read as nobody)"; fi
				rm -f $P
				mp=$(df -P "$S" 2>/dev/null | awk "NR==2{print \$6}")
				case "$mp" in /tmp/run/openmanetd|/tmp/run/openmanetd/*|"") echo "FAIL T16 $S is on mount [$mp] (the #41 DB tmpfs, or unknown)" ;; *) echo "PASS T16 $S is on $mp, not the #41 DB tmpfs" ;; esac
			fi
			# T17: a plugged OpenVLM-class CM108 (0d8c:0012) is used: voice up. waiting(no_openvlm) with one plugged is the
			# fault seen 2026-12-18 (sysfs discovery skipped the /sys/bus/usb/devices symlinks, firmware#55). No such device:
			# one INFO line, not a PASS. The strap itself cannot be read from a shell; openmanetd decides that.
			vlm=""
			for d in /sys/bus/usb/devices/*; do
				[ "$(cat "$d/idVendor" 2>/dev/null):$(cat "$d/idProduct" 2>/dev/null)" = "0d8c:0012" ] && vlm="$vlm ${d##*/}"
			done
			if [ -z "$vlm" ]; then echo "INFO T17 no 0d8c:0012 on USB: the VLM check is not run on this node"
			elif [ "$(sed -n "s/^state=//p" "$S" 2>/dev/null)" = up ]; then echo "PASS T17 VLM plugged at$vlm and voice is up"
			else echo "FAIL T17 VLM plugged at$vlm but voice is [$(sed -n "s/^state=//p" "$S" 2>/dev/null)/$(sed -n "s/^reason=//p" "$S" 2>/dev/null)], not up"; fi
			vl=$(halow-status 2>/dev/null | grep -E "^    \[[A-Z]+\] voice: ")
			nv=$(printf "%s\n" "$vl" | grep -c "voice: ")
			[ "$nv" = 1 ] || echo "FAIL T16 halow-status has $nv voice lines [$vl]"
			case "$vl" in *"[OK] voice: "*|*"[INFO] voice: "*) echo "PASS T16 halow-status: ${vl#    }" ;; *) [ "$nv" = 1 ] && echo "FAIL T16 voice line not OK/INFO [$vl]" ;; esac
			# T9: an unprivileged sender is dropped at output by the non-root rule
			cnt(){ nft list table inet batman_comms_out 2>/dev/null | sed -n "s/.*counter packets \([0-9]*\).*non-root.*/\1/p" | head -1; }
			a=$(cnt)
			if [ -z "$a" ]; then echo "FAIL T9 no counter on the non-root rule"
			else
				# no su and no UDP nc in the image: start-stop-daemon -c nobody runs lua + nixio bound to br-ahwlan (the node has
				# no route for 239.192.41.0/24; openmanetd picks its interface itself). An unused pidfile, so -S never matches
				# another lua process and refuses to start.
				P=/tmp/run/batman-dv.p343.pid; rm -f $P
				if [ ! -d /sys/class/net/br-ahwlan ]; then echo "FAIL T9 harness: no br-ahwlan on this node (not joined?)"
				elif ! lua -e "require \"nixio\"" 2>/dev/null; then echo "FAIL T9 harness: no lua nixio in the image (no UDP sender as nobody)"
				else
					o=$(start-stop-daemon -S -p $P -c nobody -x /usr/bin/lua -- -e "local n=require(\"nixio\"); local s=n.socket(\"inet\",\"dgram\"); s:setsockopt(\"socket\",\"bindtodevice\",\"br-ahwlan\"); print(\"sendto\", s:sendto(\"x\",\"239.192.41.1\",38801))" 2>&1)
					echo "$o" | grep -q "^sendto" || echo "FAIL T9 harness: the sender did not run [$o]"
				fi
				rm -f $P
				b=$(cnt)
				[ "${b:-0}" -gt "$a" ] && echo "PASS T9 a datagram from nobody was dropped by the non-root rule ($a -> $b)" || echo "FAIL T9 the non-root rule did not count the datagram from nobody ($a -> ${b:-?})"
			fi
			echo SLDONE' | sl_tag "$n" || r=1
	done
	return $r
}

bchk_ptt_fw_343() {
	local n=$1
	p343_fixed "$n" || return 1
	sl_ssh "$n" 180 '
		rc(){ echo "$(nft -a list table bridge batman_comms 2>/dev/null | grep -c "handle") $(nft -a list table inet batman_comms_out 2>/dev/null | grep -c "handle")"; }
		b=$(rc); case "$b" in "0 "*|*" 0") echo "FAIL T22 voice tables not loaded before the reloads [$b]" ;; esac
		ok=1
		for i in 1 2 3; do
			fw4 reload >/dev/null 2>&1 || { echo "FAIL T22 fw4 reload $i failed"; ok=0; fw4 reload >/dev/null 2>&1; . /usr/lib/batman/fwcheck.sh; batman_fw_ok >/dev/null && echo "FAIL T22 (a second reload brought the firewall back)" || echo "FAIL T22 the node is left WITHOUT its firewall: reboot it"; break; }
			a=$(rc); [ "$a" = "$b" ] || { echo "FAIL T22 after reload $i the rule counts are [$a], were [$b]"; ok=0; }
		done
		[ $ok = 1 ] && echo "PASS T22 three fw4 reloads, rule counts unchanged [$b]"
		. /usr/lib/batman/fwcheck.sh; w=$(batman_fw_ok) && echo "PASS T22 batman_fw_ok rc 0 after the reloads" || echo "FAIL T22 $w"
		echo SLDONE' | sl_tag "$n"
}

# T4 / daily (#343 checklist "multicast send and receive"): a voice-group datagram sent by root on one node arrives on the
# other node's bat0, both ways. Catches what made two joined nodes deaf on the bench (2026-12-18): both eth0 on one wired
# network (D21/F23, BLA drops the mesh copy), a lost mesh, a bridge filter that eats the group. Port 38811 is in the
# voice range but no talkgroup uses it, so openmanetd never sees the probe. Nodes' BusyBox has no `timeout`: tcpdump runs
# in the background and is checked with kill -0 (a capture that never started must FAIL, not count as "0 packets").
p343_mcast_one() {   # $1 sender  $2 receiver
	local s=$1 d=$2 tag o got
	tag=dv343-$RANDOM$RANDOM
	o=$(sl_ssh "$d" 30 'rm -f /tmp/run/batman-dv.p343m.*; tcpdump -i bat0 -n -l -A "udp and dst host 239.192.41.1 and dst port 38811" > /tmp/run/batman-dv.p343m.cap 2>/dev/null & echo $! > /tmp/run/batman-dv.p343m.pid; sleep 2; kill -0 $(cat /tmp/run/batman-dv.p343m.pid) 2>/dev/null && echo CAPTURING || echo NOCAPTURE')
	case "$o" in *CAPTURING*) ;; *) echo "FAIL T4 harness: no capture on $d's bat0 [$o]"; sl_ssh "$d" 10 'kill $(cat /tmp/run/batman-dv.p343m.pid) 2>/dev/null; rm -f /tmp/run/batman-dv.p343m.*'; return 1 ;; esac
	o=$(sl_ssh "$s" 30 'lua -e "local n=require(\"nixio\"); local s=n.socket(\"inet\",\"dgram\"); s:setsockopt(\"socket\",\"bindtodevice\",\"br-ahwlan\"); local k=0; for i=1,5 do if s:sendto(\"'"$tag"'\",\"239.192.41.1\",38811) then k=k+1 end; n.nanosleep(0,200000000) end; print(\"sent\", k)"' 2>&1)
	got=$(sl_ssh "$d" 30 'sleep 2; kill -INT $(cat /tmp/run/batman-dv.p343m.pid) 2>/dev/null; sleep 1; grep -c "'"$tag"'" /tmp/run/batman-dv.p343m.cap; rm -f /tmp/run/batman-dv.p343m.*')
	case "$o" in "sent	5"*) ;; *) echo "FAIL T4 harness: the sender on $s did not send 5 [$o]"; return 1 ;; esac
	if [ "${got:-0}" -ge 1 ] 2>/dev/null; then echo "PASS T4 $s -> $d: $got of 5 voice-group datagrams arrived on bat0"
	else echo "FAIL T4 $s -> $d: 0 of 5 voice-group datagrams arrived on bat0 [${got:-no answer}] (both eth0 on one wired network? see docs/343-ptt-operations.md §1)"; return 1; fi
}

chk_ptt_mcast_343() {   # $1 $2: two joined nodes of one network
	local r=0
	[ -n "${1:-}" ] && [ -n "${2:-}" ] && [ "$1" != "$2" ] || { echo "FAIL T4 harness: needs two different nodes [${1:-} ${2:-}]"; return 1; }
	p343_fixed "$1" && p343_fixed "$2" || return 1
	p343_mcast_one "$1" "$2" || r=1
	p343_mcast_one "$2" "$1" || r=1
	return $r
}
