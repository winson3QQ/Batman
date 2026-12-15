# shellcheck shell=bash
# scripts/dv/claim-lock-254.sh — the #254 claim-lock fix suites (docs/design/254-claim-lock-fix.md §11), sourced by
# daily-validation.sh. Each tier-B function runs one standalone script (they also run by hand) and judges its
# PASS / FAIL lines + final RESULT; the script's whole output is the suite log.
#   tier A : chk_prov_lock_rest_254 <node...>     read-only: batman-prov-lock installed + enabled (S13), lock-status
#                                                 consistent with the provisioning state, rollback gate present
#   tier B : bchk_setsid_race_254 <node>          scripts/dv/setsid-race-254.sh (no reboot; CPU load ~12 min)
#            bchk_adr_reconcile_254 <node>        scripts/dv/addr-defer-reconcile-254.sh (2 reboots)
#   (the v1.6 claim, PTY-commit and chain-1 suites went with #255: they cannot run on a v2.0 node)
# A pre-fix image (no /etc/init.d/batman-prov-lock) makes the fix's own suites print ONE line
# "FAIL pre-claim-lock image: <version>" and do nothing else (KNOWN #254 until the fix ships).
CL_SSHO=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -o ConnectTimeout=8)
cl_ssh() { local n=$1 t=$2; shift 2; timeout "$t" ssh "${CL_SSHO[@]}" "root@$n" "$@" | tr -d '\r'; }
cl_fixed() {   # $1 node: rc 0 when the image carries the claim-lock fix, else one FAIL line
	local v; v=$(cl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; { [ -x /etc/init.d/batman-prov-lock ] || [ -x /etc/init.d/batconverge ]; } && echo FIXED')	# #255 batch 3: a #255 image replaces batman-prov-lock with batconverge (as tier A above); the commit construct the tier-B suites test is still in its batman-slot
	grep -q FIXED <<< "$v" && return 0; echo "FAIL pre-claim-lock image: $1 runs $(head -1 <<< "$v") (neither batman-prov-lock nor batconverge)"; return 1; }
# cl_judge <want-final-line-ERE>: stdin = the script's output; PASS when the final line matches and no FAIL line exists
cl_judge() { local o; o=$(cat); echo "$o"; grep -qE "$1" <<< "$o" || { echo "FAIL no final verdict line matching /$1/"; return 1; }; ! grep -q '^FAIL' <<< "$o"; }

chk_prov_lock_rest_254() {
	local n r=0 o
	for n in "$@"; do
		o=$(cl_ssh "$n" 30 'v=$(sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build)
			# #255 replaces batman-prov-lock with converge + the service gate (sl-verdict-255 checks it instead)
			[ -x /etc/init.d/batconverge ] && { echo "PASS #255 image $v: batman-prov-lock replaced by batconverge; verdict, lock and PasswordAuth are checked by sl-verdict-255"; exit 0; }
			[ -x /etc/init.d/batman-prov-lock ] || { echo "FAIL pre-claim-lock image: $v (no batman-prov-lock)"; exit 1; }
			[ -e /etc/rc.d/S13batman-prov-lock ] && echo "PASS S13batman-prov-lock enabled" || echo "FAIL batman-prov-lock not enabled (no /etc/rc.d/S13batman-prov-lock)"
			grep -q "^rollback_lock_gate()" /usr/sbin/batman-slot && echo "PASS rollback lock gate present" || echo "FAIL batman-slot has no rollback_lock_gate"
			s=$(sed -n "s/.*state=\([a-z]*\).*/\1/p" /etc/batman-prov/prov.meta 2>/dev/null); l=$(cat /opt/batdata/state/lock-status 2>/dev/null)
			case "$s:$l" in claimed:LOCKED|member:LOCKED|legacy:UNPROVISIONED|unclaimed:*) echo "PASS state $s, lock-status $l" ;;
				*) echo "FAIL state [$s] with lock-status [$l]" ;; esac
			case "$s" in claimed|member) p=$(uci -q get dropbear.@dropbear[0].PasswordAuth); [ "$p" = off ] && echo "PASS claimed: PasswordAuth off" || echo "FAIL claimed node with PasswordAuth [$p]" ;; esac')
		# "FAIL <node>: …": the known-failures matcher only reads lines that start with FAIL
		echo "$o" | sed -E "s/^(FAIL|PASS) /\1 $n: /"; grep -q '^FAIL' <<< "$o" && r=1; grep -q '^PASS' <<< "$o" || r=1
	done; return $r; }
bchk_setsid_race_254() { cl_fixed "$1" || return 1; bash "$REPO/scripts/dv/setsid-race-254.sh" "$1" 2>&1 | cl_judge '^RESULT setsid-race-254 PASS$'; }
bchk_adr_reconcile_254() { bash "$REPO/scripts/dv/addr-defer-reconcile-254.sh" "$1" 2>&1 | cl_judge '^RESULT addr-defer-reconcile-254 PASS$'; }
