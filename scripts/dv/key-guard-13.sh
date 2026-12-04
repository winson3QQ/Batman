# shellcheck shell=bash
# scripts/dv/key-guard-13.sh — #13: the default-key guard on a running node (security-architecture.md §5 I-12; trace
# docs/design/13-regression-trace.md), sourced by daily-validation.sh after state-layout-255.sh (it uses sl_ssh /
# sl_tag). Prints PASS / FAIL lines and returns non-zero on any FAIL (or on no PASS).
#   tier A (no state change):
#     chk_key_guard_13 <node...>   on each node, whatever its state: the public placeholder key is never on the air.
#                                  - no running hostapd / wpa_supplicant config contains it;
#                                  - a wireless interface that is up means /etc/config/wireless does not contain it;
#                                  - a node whose verdict is not valid has no wireless interface up at all.
# The key itself is never printed: every line carries counts only. Never `uci show wireless`.
# Control (shows the check can fail): DV_KG_WORD=ssid makes the unit look for a word that every node with a radio up
# has in its wireless config and in its running configs, so both checks must print FAIL there.
chk_key_guard_13() {
	local n r=0 w=${DV_KG_WORD:-CHANGE-ME-NOW}
	case "$w" in *[!A-Za-z0-9_-]*|'') echo "FAIL key-guard: bad DV_KG_WORD"; return 1 ;; esac
	for n in "$@"; do
		sl_ssh "$n" 60 '
			W='"$w"'
			. /usr/lib/batman/rundir.sh; R=$RUNDIR; vd=""; [ -f $R/verdict ] && [ ! -L $R/verdict ] && vd=$(head -n 1 $R/verdict | cut -d" " -f3)
			cfg=/etc/config/wireless
			if [ ! -f "$cfg" ] || [ -L "$cfg" ]; then echo "FAIL $cfg is not a regular file: nothing to check"
			elif [ -z "$vd" ]; then echo "FAIL no verdict for this boot: nothing to check"
			else
				up=0; for i in /sys/class/net/*; do [ -e "$i/phy80211" ] || continue; [ "$(cat "$i/operstate" 2>/dev/null)" = down ] || up=$((up + 1)); done
				run=0; nf=0; for f in /var/run/hostapd*.conf /var/run/wpa_supplicant*.conf; do [ -f "$f" ] && [ ! -L "$f" ] || continue
					grep -qE "^[[:space:]]*(sae_password|psk|wpa_passphrase)=" "$f" 2>/dev/null && nf=$((nf + 1)); grep -qF "$W" "$f" 2>/dev/null && run=$((run + 1)); done
				daemons=$(pgrep -f "hostapd|wpa_supplicant" | wc -l)
				c=$(grep -cF "$W" "$cfg")
				if [ "$run" != 0 ]; then echo "FAIL $run running config file(s) hold the word (verdict $vd)"
				elif [ "$up" -gt 0 ] && [ "$nf" = 0 ]; then echo "FAIL $up wireless interface(s) up but no running config with a key line was found: nothing checked"
				else echo "PASS none of the $nf running hostapd / wpa_supplicant config(s) with a key line holds the word ($daemons daemon(s), verdict $vd)"; fi
				if [ "$up" -gt 0 ]; then
					[ "$c" = 0 ] && echo "PASS $up wireless interface(s) up and $cfg does not hold the word" || echo "FAIL $up wireless interface(s) up while $cfg holds the word $c time(s)"
				else echo "PASS no wireless interface is up ($cfg holds the word $c time(s))"; fi
				case "$vd" in valid) ;; *) [ "$up" = 0 ] && echo "PASS verdict $vd: no wireless interface up" || echo "FAIL verdict $vd but $up wireless interface(s) up" ;; esac
			fi
			echo SLDONE' | sl_tag "$n" || r=1
	done
	return $r
}
