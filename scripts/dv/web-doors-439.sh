# shellcheck shell=bash
# scripts/dv/web-doors-439.sh — #439 suites (docs/design/439-web-services.md §15 W1, W2, W7; traceability table
# docs/design/439-web-services-trace.md rows 1, 5, 6, 13, 23, 24), sourced by daily-validation.sh after
# state-layout-255.sh (it uses sl_ssh / sl_tag). Each function prints PASS / FAIL lines and returns non-zero on any
# FAIL (or on no PASS).
#   tier A (no state change beyond one refused service start):
#     chk_web_doors_439 <node...>   on each node: the input filter's two tables are loaded; every non-loopback listener
#                                   is one the design lists; openmanetd's 8080 / 8081 / 8087 are on 127.0.0.1 only; no
#                                   uhttpd / ttyd process, and a manual `start` is refused by the gate; dropbear runs
#                                   key-only; an unprivileged process cannot send udp 16962.
#     chk_web_reach_439 <node...>   from this host and from every OTHER node given: tcp 22 answers, and tcp 80, 443,
#                                   7681, 8080, 8081, 8087 do not (22 answering in the same pass shows the node was
#                                   reachable); a password login on 22 is refused.
# A pre-#439 image (no /usr/lib/batman/fwcheck.sh) makes each suite print ONE line
# "FAIL pre-#439 image: <node> runs <version>" and do nothing else (KNOWN #439 until it ships).
# W439_FORCE=1 skips that gate: only to record negative controls on a pre-#439 image (harness PR body).
w439_fixed() {   # $1 node
	[ "${W439_FORCE:-}" = 1 ] && return 0
	local v; v=$(sl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; [ -r /usr/lib/batman/fwcheck.sh ] && echo FIXED')
	grep -q FIXED <<< "$v" && return 0; echo "FAIL pre-#439 image: $1 runs $(head -1 <<< "$v") (no fwcheck.sh)"; return 1; }

chk_web_doors_439() {
	local n r=0
	for n in "$@"; do
		w439_fixed "$n" || { r=1; continue; }
		sl_ssh "$n" 90 '
			# 1. the filter
			if [ -r /usr/lib/batman/fwcheck.sh ]; then . /usr/lib/batman/fwcheck.sh; w=$(batman_fw_ok) && echo "PASS input and output filter tables loaded" || echo "FAIL $w"
			else echo "FAIL no /usr/lib/batman/fwcheck.sh"; fi
			# 2. listeners: every non-loopback one must be on the list (proto port program)
			L=$(netstat -lntup 2>/dev/null | awk "NR>2 {print \$1, \$4, \$NF}")
			[ -n "$L" ] || echo "FAIL netstat gave no listeners (nothing to check)"
			bad=""; cnt=0
			while read -r pr la pg; do
				[ -n "$pr" ] || continue
				port=${la##*:}; addr=${la%:*}; pg=${pg#*/}; pg=${pg%:}
				case "$addr" in 127.0.0.1|::1) continue ;; esac
				cnt=$((cnt + 1))
				case "$pr:$port:$pg" in
				tcp:22:dropbear|tcp:53:dnsmasq|udp:53:dnsmasq|udp:67:dnsmasq|tcp:8095:batman-provd) ;;
				udp:*:avahi-daemon|udp:*:ntpd) ;;            # avahi: 5353 and its ephemeral query ports; ntpd: its client socket
				udp:16962:alfred|udp:6969:openmanetd) ;;     # 6969: openmanetd sends its position there; inbound is filtered
				udp:38801:openmanetd|udp:38803:openmanetd|udp:38805:openmanetd|udp:38807:openmanetd|udp:38809:openmanetd) ;;   # #343 voice (RTP); only bat0 reaches them (batman-comms.nft)
				*) bad="$bad $pr/$la($pg)" ;;
				esac
			done <<EOL
$L
EOL
			[ "$cnt" -gt 0 ] && [ -z "$bad" ] && echo "PASS $cnt non-loopback listeners, all on the list" || echo "FAIL listeners not on the list:${bad:- (none counted)}"
			# 3. openmanetd: 8080 / 8081 / 8087 on loopback only
			om=$(echo "$L" | awk "\$3 ~ /openmanetd/ && \$1==\"tcp\" {print \$2}" | tr "\n" " ")
			case " $om" in *" 127.0.0.1:8080 "*) ;; *) om="MISSING-8080 $om" ;; esac
			case " $om" in *" 127.0.0.1:8087 "*) ;; *) om="MISSING-8087 $om" ;; esac
			echo "$om" | tr " " "\n" | grep -v "^127\.0\.0\.1:" | grep -q . && echo "FAIL openmanetd tcp listeners: $om" || echo "PASS openmanetd tcp listeners on loopback only ($om)"
			# 4. no web server, and the gate refuses a manual start
			for s in uhttpd ttyd; do
				pidof $s >/dev/null 2>&1 && { echo "FAIL $s is running"; continue; }
				[ -x /etc/init.d/$s ] || { echo "PASS $s not running (no init script)"; continue; }
				/etc/init.d/$s start >/dev/null 2>&1; sleep 2
				if pidof $s >/dev/null 2>&1; then echo "FAIL $s started by hand (stopping it)"; /etc/init.d/$s stop >/dev/null 2>&1
				elif logread 2>/dev/null | tail -n 60 | grep -q "batman-gate.*$s refused"; then echo "PASS $s not running; a manual start is refused by the gate"
				else echo "FAIL $s did not start but the gate logged no refusal"; fi
			done
			# 5. ssh is key-only
			c=""; for p in $(pidof dropbear); do c="$c $(tr "\0" " " < /proc/$p/cmdline)"; done
			case "$c" in *" -s "*) case "$c" in *" -g "*) echo "PASS dropbear runs with -s -g (no password login)" ;; *) echo "FAIL dropbear without -g:$c" ;; esac ;; *) echo "FAIL dropbear without -s:$c" ;; esac
			# 6. an unprivileged process cannot send udp 16962 (the rule counter moves; nothing leaves)
			cnt0=$(nft list table inet batman_alfred_out 2>/dev/null | sed -n "s/.*counter packets \([0-9]*\) .*batman-alfred: non-root.*/\1/p")
			d=$(mktemp -d /tmp/w439dv.XXXXXX) || { echo "FAIL no temp dir for the udp 16962 probe"; echo SLDONE; exit 0; }   # exclusive, unpredictable (#280)
			chmod 755 "$d" && cp /bin/busybox "$d/nslookup" && chmod 755 "$d/nslookup"
			start-stop-daemon -S -c nobody -x "$d/nslookup" -- -type=a w439.invalid 127.0.0.1:16962 >/dev/null 2>&1; sleep 1
			cnt1=$(nft list table inet batman_alfred_out 2>/dev/null | sed -n "s/.*counter packets \([0-9]*\) .*batman-alfred: non-root.*/\1/p")
			rm -rf "$d"
			if [ -n "$cnt0" ] && [ -n "$cnt1" ] && [ "$cnt1" -gt "$cnt0" ]; then echo "PASS udp 16962 from uid nobody was dropped (rule counter $cnt0 -> $cnt1)"
			else echo "FAIL udp 16962 from uid nobody: rule counter [$cnt0] -> [$cnt1] (no drop seen)"; fi
			echo SLDONE' | sl_tag "$n" || r=1
	done
	return $r
}

# w439_tcp <host> <port>: "open" / "closed" from this host (bash /dev/tcp, 4 s)
# #255 batch 3: one retry after 1 s. In full runs the FIRST connect from this host failed while the same probe 97 ms later
# answered and ssh worked (w439_why: "rc=0 97ms ssh22=ok", 2026-12-16). Why the first try fails is NOT known (❓ in #255):
# the second success only shows the port answers. A port that is really closed or filtered fails both tries, so a door
# that must stay shut still reads "closed"; an open port that answers only on the retry is reported on stderr (counted).
w439_tcp() { timeout 4 bash -c "exec 3<>/dev/tcp/$1/$2" 2>/dev/null && { echo open; return; }
  sleep 1; if timeout 4 bash -c "exec 3<>/dev/tcp/$1/$2" 2>/dev/null; then echo "info: $1:$2 answered only on the retry" >&2; echo open; else echo closed; fi; }
# #255 batch 3: "tcp 22 does not answer from this host" FAILed 2/2 inside full runs while the same host's ssh to the
# same node worked before and after, and 0/2 when called by hand. w439_why prints what the probe saw (rc, ms, error)
# so the next FAIL carries its own reason instead of a guess.
w439_why() { local s e r o; s=$(date +%s%N); o=$(timeout 4 bash -c "exec 3<>/dev/tcp/$1/$2" 2>&1); r=$?; e=$(( ($(date +%s%N) - s) / 1000000 ))
  echo "rc=$r ${e}ms err=[$(printf '%s' "$o" | tr '\n' ' ' | cut -c1-160)] ssh22=$(timeout 15 ssh -o BatchMode=yes -o ConnectTimeout=8 -o LogLevel=ERROR "root@$1" true >/dev/null 2>&1 && echo ok || echo no)"; }

chk_web_reach_439() {
	local n m p r=0 o bad
	for n in "$@"; do
		w439_fixed "$n" || { r=1; continue; }
		# from this host
		if [ "$(w439_tcp "$n" 22)" != open ]; then echo "FAIL $n: tcp 22 does not answer from this host (cannot tell closed from unreachable) [$(w439_why "$n" 22)]"; r=1
		else
			bad=""; for p in 80 443 7681 8080 8081 8087; do [ "$(w439_tcp "$n" $p)" = closed ] || bad="$bad $p"; done
			[ -z "$bad" ] && echo "PASS $n: from this host tcp 22 answers; 80 443 7681 8080 8081 8087 do not" || { echo "FAIL $n: from this host these answer:$bad"; r=1; }
			o=$(timeout 20 ssh -o BatchMode=yes -o PreferredAuthentications=password,keyboard-interactive -o PubkeyAuthentication=no -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=8 "root@$n" true 2>&1)
			grep -q "Permission denied (publickey)" <<< "$o" && echo "PASS $n: ssh offers no password login" || { echo "FAIL $n: password-login probe got: $(head -c 120 <<< "$o")"; r=1; }
		fi
		# from every other node given (their path to $n is the bridge: mesh or wire)
		for m in "$@"; do
			[ "$m" = "$n" ] && continue
			o=$(sl_ssh "$m" 60 "t(){ echo x | nc $n \$1 >/dev/null 2>&1 & k=\$!; sleep 3; if kill -0 \$k 2>/dev/null; then kill \$k 2>/dev/null; echo hang; else wait \$k && echo open || echo closed; fi; }
				b=\$(nc $n 22 </dev/null 2>/dev/null | head -c 4); echo \"ssh=\$b\"; for p in 80 443 7681 8080 8081 8087; do echo \"\$p=\$(t \$p)\"; done")
			if ! grep -q '^ssh=SSH-' <<< "$o"; then echo "FAIL $n: tcp 22 does not answer from $m (cannot tell closed from unreachable)"; r=1; continue; fi
			bad=$(grep -E '^[0-9]+=open' <<< "$o" | tr '\n' ' ')
			[ -z "$bad" ] && echo "PASS $n: from $m tcp 22 answers; 80 443 7681 8080 8081 8087 do not" || { echo "FAIL $n: from $m these answer: $bad"; r=1; }
		done
	done
	return $r
}
