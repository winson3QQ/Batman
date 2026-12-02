# shellcheck shell=bash
# scripts/dv/state-layout-255.sh — #255 state-layout suites (docs/design/255-state-layout.md §13, traceability table
# docs/design/255-state-layout-trace.md), sourced by daily-validation.sh. Each function prints PASS / FAIL lines and
# returns non-zero on any FAIL (or on no PASS).
#   tier A (read-only):
#     chk_sl_verdict_255 <node...>   RUNDIR verdict + converged exist, this boot_id, a known code; a claimed /
#                                    member node is `valid`; a claimed / member node has dropbear PasswordAuth off;
#                                    /etc/rc.common asks the gate in rc_procd before and after procd has the service
#                                    (security re-review r3 A m6: the gate is in another repo, the image must carry it)
#     chk_sl_login_255 <node...>   A5 (#439): root with an EMPTY password is refused by every login surface the node
#                                    exposes in its state (openmanetd 8087 / 8080, LuCI, rpcd /ubus, ssh); a surface that
#                                    is not listening counts as closed. Only failed logins are attempted: no state change.
#   tier B (reboots the node once; D):
#     bchk_sl_boot_nowrite_255 <node>  N14: clean reboot, p5 write counter read once the boot has settled
#     bchk_sl_drift_255 <node>         N5: plant drift in the overlay (an authorized_keys line, the AP key), reboot,
#                                      converge restores R's value and logs the key name but not the value.
#                                      The planted values are ALWAYS restored afterwards (backup taken first).
# Further #255 security suites are kept with the maintainers until the fixes ship (design §13).
# A pre-#255 image (no /etc/init.d/batconverge) makes each suite print ONE line
# "FAIL pre-state-layout image: <node> runs <version> (no batconverge)" and do nothing else (KNOWN #255 until it ships).
# SL_FORCE=1 skips that gate: only to record negative controls on a pre-#255 image (harness PR body).
SL_SSHO=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -o ConnectTimeout=8)
sl_ssh() { local n=$1 t=$2; shift 2; timeout "$t" ssh "${SL_SSHO[@]}" "root@$n" "$@" | tr -d '\r'; }
sl_fixed() {   # $1 node: rc 0 when the image carries #255 state layout, else one FAIL line
	[ "${SL_FORCE:-}" = 1 ] && return 0
	local v; v=$(sl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; [ -x /etc/init.d/batconverge ] && echo FIXED')
	grep -q FIXED <<< "$v" && return 0; echo "FAIL pre-state-layout image: $1 runs $(head -1 <<< "$v") (no batconverge)"; return 1; }
# sl_tag <node>: prefix PASS / FAIL lines with the node; rc 1 on any FAIL or no PASS.
# The node-side script must print SLDONE as its last action: a script that dies early (busybox ash syntax error,
# timeout) must not pass on the PASS lines it printed before dying.
sl_tag() { local n=$1 o; o=$(cat); grep -qx SLDONE <<< "$o" || o+=$'\nFAIL node-side script did not finish (no SLDONE)'
	echo "$o" | grep -vx SLDONE | sed -E "s/^(FAIL|PASS) /\1 $n: /"; grep -q '^FAIL' <<< "$o" && return 1; grep -q '^PASS' <<< "$o"; }

chk_sl_verdict_255() {
	local n r=0
	for n in "$@"; do
		sl_fixed "$n" || { r=1; continue; }
		sl_ssh "$n" 30 '. /usr/lib/batman/rundir.sh; b=$(cat /proc/sys/kernel/random/boot_id); R=$RUNDIR
			[ -f $R/verdict ] && [ ! -L $R/verdict ] || { echo "FAIL no regular file $R/verdict"; echo SLDONE; exit 0; }
			set -- $(cat $R/verdict)
			[ "$1" = v1 ] && echo "PASS verdict format v1" || echo "FAIL verdict format [$1]"
			[ "$2" = "$b" ] && echo "PASS verdict is this boot" || echo "FAIL verdict boot_id [$2] is not this boot"
			case "$3" in valid|factory-pending|f1|f5) echo "PASS verdict code $3${4:+ ($4)}" ;; *) echo "FAIL unknown verdict code [$3]" ;; esac
			c=$(cat $R/converged 2>/dev/null); [ "$c" = "$b" ] && echo "PASS converged this boot" || echo "FAIL converged [$c] is not this boot"
			g=$(sed -n "/^[[:space:]]*rc_procd() {/,/^[[:space:]]*}/p" /etc/rc.common)
			echo "$g" | grep -q "_batman_gate || return 1" && echo "$g" | grep -q "_batman_gate || { procd_kill" &&
				echo "PASS rc.common: the gate is asked in rc_procd, before and after procd has the service" ||
				echo "FAIL rc.common: rc_procd does not ask the gate before and after (an image built without the firmware gate)"
			# p6 prov-state: field 3 = last known state (exact word; "unclaimed" must not match "claimed")
			st=$(cut -d" " -f3 /opt/batdata/state/prov-state 2>/dev/null)
			case "$st" in
			claimed|member)
				[ "$3" = valid ] && echo "PASS $st node is valid" || echo "FAIL $st node has verdict [$3]"
				p=$(uci -q get dropbear.@dropbear[0].PasswordAuth)
				[ "$p" = off ] && echo "PASS $st: dropbear PasswordAuth off" || echo "FAIL $st node with dropbear PasswordAuth [$p]" ;;
			esac
			echo SLDONE' | sl_tag "$n" || r=1
	done; return $r; }

# sl_login_probe <node>: one "PASS|FAIL <surface> ..." line per login surface, trying root with an EMPTY password.
# OPEN (the login worked) is a FAIL; REFUSED and CLOSED (nothing listening) pass. Run from the validation host.
sl_login_probe() {
	local n=$1 h b o r t; t=$(mktemp) || { echo "FAIL no temp file"; return; }
	for p in 8087 8080; do
		h=$(curl -s -m 8 -o "$t" -w '%{http_code}' -X POST -H 'Content-Type: application/json' \
			--data '{"username":"root","password":""}' "http://$n:$p/auth/login" 2>/dev/null)
		case $h in 200) echo "FAIL openmanetd:$p accepted root with an empty password" ;;
			401|403) echo "PASS openmanetd:$p refused root/empty (http $h)" ;; 000) echo "PASS openmanetd:$p closed" ;;
			*) echo "FAIL openmanetd:$p unexpected http $h" ;; esac
	done
	h=$(curl -s -m 8 -o "$t" -w '%{http_code}' --data 'luci_username=root&luci_password=' "http://$n/cgi-bin/luci/" 2>/dev/null)
	case $h in 302) echo "FAIL luci accepted root with an empty password" ;; 403|200) echo "PASS luci refused root/empty (http $h)" ;;
		000) echo "PASS luci closed" ;; *) echo "FAIL luci unexpected http $h" ;; esac
	h=$(curl -s -m 8 -o "$t" -w '%{http_code}' -H 'Content-Type: application/json' --data \
		'{"jsonrpc":"2.0","id":1,"method":"call","params":["00000000000000000000000000000000","session","login",{"username":"root","password":""}]}' \
		"http://$n/ubus" 2>/dev/null)
	if [ "$h" = 000 ]; then echo "PASS rpcd closed"; elif grep -q ubus_rpc_session "$t"; then echo "FAIL rpcd gave a session to root/empty"
	elif grep -q '"result":\[6\]' "$t"; then echo "PASS rpcd refused root/empty"; else echo "FAIL rpcd unexpected answer (http $h)"; fi
	: > "$t"; rm -f -- "$t"
	o=$(timeout 15 ssh -o BatchMode=yes -o PubkeyAuthentication=no -o PreferredAuthentications=none,password,keyboard-interactive \
		"${SL_SSHO[@]}" "root@$n" 'echo SL-LOGIN-IN' 2>&1)
	case $o in *SL-LOGIN-IN*) echo "FAIL ssh let root in without a key" ;; *"Permission denied"*) echo "PASS ssh refused root without a key" ;;
		*) echo "FAIL ssh: no answer to judge [$(tail -1 <<< "$o" | cut -c1-60)]" ;; esac
	echo SLDONE; }

chk_sl_login_255() {
	local n r=0
	for n in "$@"; do sl_fixed "$n" || { r=1; continue; }; sl_login_probe "$n" | sl_tag "$n" || r=1; done
	return $r; }

bchk_sl_boot_nowrite_255() {
	local n=$1 a b u
	sl_fixed "$n" || return 1
	a=$(sl_ssh "$n" 20 'sync; awk "{print \$7}" /sys/block/mmcblk0/mmcblk0p5/stat; cat /proc/sys/kernel/random/boot_id')
	sl_ssh "$n" 10 'sync; (sleep 1; reboot) >/dev/null 2>&1 &' ; sleep 60
	# wait until the node is back AND the boot has settled (uptime >= SL_SETTLE s, default 600: autocommit, joinwatch
	# and the address reservation have run), then read the counter for the whole boot so far
	local _; for _ in $(seq 1 90); do b=$(sl_ssh "$n" 15 'cut -d. -f1 /proc/uptime; awk "{print \$7}" /sys/block/mmcblk0/mmcblk0p5/stat; cat /proc/sys/kernel/random/boot_id') || b=""
		u=$(sed -n 1p <<< "$b"); [ -n "$u" ] && [ "$u" -ge "${SL_SETTLE:-600}" ] && break; sleep 10; done
	local w; w=$(sed -n 2p <<< "$b")
	{ [ "$(sed -n 2p <<< "$a")" != "$(sed -n 3p <<< "$b")" ] && echo "PASS rebooted" || echo "FAIL the node did not reboot"
	  [ "$w" = 0 ] && echo "PASS p5 sectors written this boot, read at uptime ${u}s: 0" || echo "FAIL p5 sectors written this boot, read at uptime ${u}s: [$w]"; echo SLDONE; } | sl_tag "$n"; }

# sl_drift_restore <node>: put back the backed-up authorized_keys and wireless; prints PASS / FAIL for the restore
sl_drift_restore() {
	sl_ssh "$1" 40 'B=/root/.sl-drift-255; [ -d $B ] || { echo "FAIL no backup to restore"; exit 0; }
		cp -p $B/authorized_keys /etc/dropbear/authorized_keys && cat $B/wireless > /etc/config/wireless
		[ "$(md5sum < /etc/dropbear/authorized_keys)" = "$(cat $B/ak.md5)" ] && [ "$(md5sum < /etc/config/wireless)" = "$(cat $B/wl.md5)" ] \
			&& { echo "PASS node restored (authorized_keys, wireless)"; rm -rf $B; wifi reload >/dev/null 2>&1; } \
			|| echo "FAIL restore did not match the backup (backup kept in $B)"'; }

bchk_sl_drift_255() {
	local n=$1 b0 p o
	sl_fixed "$n" || return 1
	b0=$(sl_ssh "$n" 15 'cat /proc/sys/kernel/random/boot_id')
	# back up root-only, then plant: one extra authorized_keys line (a throwaway public key, no private half kept) and
	# a changed AP key; read both back so an empty plant (no AP interface, failed commit) cannot pass later
	p=$(sl_ssh "$n" 30 'umask 077; B=/root/.sl-drift-255; rm -rf $B; mkdir -p $B
		cp -p /etc/dropbear/authorized_keys $B/authorized_keys && cp -p /etc/config/wireless $B/wireless || { echo "BACKUP-FAILED"; exit 0; }
		md5sum < /etc/dropbear/authorized_keys > $B/ak.md5; md5sum < /etc/config/wireless > $B/wl.md5
		echo "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDriftDriftDriftDriftDriftDriftDriftDriftDrift sl-drift-255" >> /etc/dropbear/authorized_keys
		i=0; while uci -q get "wireless.@wifi-iface[$i]" >/dev/null; do [ "$(uci -q get "wireless.@wifi-iface[$i].mode")" = ap ] && { uci set "wireless.@wifi-iface[$i].key=sl-drift-255-x"; uci commit wireless; break; }; i=$((i+1)); done
		echo "PLANTED ak=$(grep -c sl-drift-255 /etc/dropbear/authorized_keys) wl=$(grep -c sl-drift-255-x /etc/config/wireless)"')
	case "$p" in
	*"PLANTED ak=1 wl=1"*) ;;
	*) { echo "FAIL plant did not take: [$p] (needs an AP wifi-iface and a writable overlay)"; sl_drift_restore "$n"; echo SLDONE; } | sl_tag "$n"; return 1 ;;
	esac
	sl_ssh "$n" 10 'sync; (sleep 1; reboot) >/dev/null 2>&1 &'; sleep 60
	local _; for _ in $(seq 1 30); do o=$(sl_ssh "$n" 30 '. /usr/lib/batman/rundir.sh
		grep -c sl-drift-255 /etc/dropbear/authorized_keys; grep -c sl-drift-255 /etc/config/wireless; cat /proc/sys/kernel/random/boot_id
		grep -c "drift" $RUNDIR/converge.log 2>/dev/null || echo 0; grep -c "sl-drift-255" $RUNDIR/converge.log 2>/dev/null || echo 0') && [ -n "$o" ] && break; sleep 10; done
	{ [ "$(sed -n 1p <<< "$o")" = 0 ] && echo "PASS planted authorized_keys line removed" || echo "FAIL planted authorized_keys line survived the reboot"
	  [ "$(sed -n 2p <<< "$o")" = 0 ] && echo "PASS planted AP key replaced by R's value" || echo "FAIL planted AP key survived the reboot"
	  [ -n "$b0" ] && [ "$(sed -n 3p <<< "$o")" != "$b0" ] && echo "PASS rebooted" || echo "FAIL the node did not reboot"
	  [ "$(sed -n 4p <<< "$o")" -ge 1 ] 2>/dev/null && echo "PASS drift logged" || echo "FAIL no drift line in converge.log"
	  [ "$(sed -n 5p <<< "$o")" = 0 ] && echo "PASS converge.log carries no planted value" || echo "FAIL converge.log contains a planted value"
	  # always put the node back, whatever the result (on a #255 image converge already did; the backup still matches)
	  sl_drift_restore "$n"; echo SLDONE; } | sl_tag "$n"; }
