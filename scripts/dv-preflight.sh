#!/bin/bash
# scripts/dv-preflight.sh — checks run BEFORE any daily-validation suite (#290 rule 4, #254 PR-H1 §4.1).
# Any FAIL = the run does not start. Reads the same environment as daily-validation.sh. Read-only on the nodes,
# except P6's staging probe (a root-0700 run dir under /tmp/run/batman-dv/bt, removed again).
# Every remote command starts with ": P<n>;" so scripts/test-dv-preflight.sh can answer it with a stub ssh.
# Exit 0 = all passed. Output: "preflight ok: ..." / "PREFLIGHT FAIL: ..." lines, then PREFLIGHT PASS|FAILED.
set -u
REPO=${REPO:-$(cd "$(dirname "$0")/.." && pwd)}
AB_MODE=${AB_MODE:---inspect-only}; FEATURE_MODE=${FEATURE_MODE:---daily}
OTS_NODE=${OTS_NODE:-${MESH_NODE:-}}; DNODE=${DESTRUCTIVE_NODE:-$OTS_NODE}
BLE_PERIPH=${BLE_PERIPH:-$DNODE}; BLE_CENTRAL=${BLE_CENTRAL:-${BENCH_NODE:-}}
bad=0
f() { echo "PREFLIGHT FAIL: $*"; bad=1; }
ok() { echo "preflight ok: $*"; }
S() { timeout "${3:-30}" ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -o ConnectTimeout=8 "root@$1" "$2" 2>/dev/null | tr -d '\r'; }
isint() { case "$1" in ""|*[!0-9]*) return 1;; esac; }
uniq_nodes() { printf '%s\n' "$@" | awk 'NF && !s[$0]++'; }

# ---- P1 / P2 harness checkout
if git -c safe.directory='*' -C "$REPO" rev-parse --git-dir >/dev/null 2>&1; then ok "P1 harness is a git checkout ($(git -c safe.directory='*' -C "$REPO" log --oneline -1 2>/dev/null | cut -c1-60))"
else f "P1 $REPO is not a git checkout (a git archive copy breaks tmp-trust / ab-card, 2026-10-19)"; fi
for d in feed tests scripts/daily-validation.sh; do [ -e "$REPO/$d" ] || f "P1 $REPO/$d missing (incomplete harness copy)"; done
case "$(uname -o 2>/dev/null)" in Msys|Cygwin)
	case "$REPO" in //wsl.localhost/*) ok "P2 Git Bash harness on a //wsl.localhost path";; *) f "P2 under Git Bash REPO must be //wsl.localhost/... (tmp-trust delegates into WSL), not $REPO";; esac;;
esac

# ---- P3 nodes: reachable, committed, same version, slot; no leftover hold-commit flag
ALL=$(uniq_nodes "${BENCH_NODE:-}" "${MESH_NODE:-}" "$OTS_NODE" "$DNODE" "${IPERF_PEER:-}" "${DV_T263_NODE:-}" "$BLE_PERIPH" "$BLE_CENTRAL")
[ -n "$ALL" ] || f "P3 no node configured"
vers=""; declare -A SOC
for n in $ALL; do
	r=$(S "$n" ': P3; v=$(sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build); batman-slot is-trial >/dev/null 2>&1; t=$?; s=$(batman-slot active 2>/dev/null); c=$(cat /proc/device-tree/compatible 2>/dev/null | tr "\0" " "); h=$(cat /opt/batdata/state/autocommit-hold-commit 2>/dev/null); b=$(sed -n "s/^BATMAN_PROV_BACKEND=//p" /etc/batman-build); echo "v=$v t=$t s=$s h=[$h] b=[$b] c=$c"')
	v=$(sed -n 's/^v=\([^ ]*\) .*/\1/p' <<< "$r"); t=$(sed -n 's/.* t=\([0-9]*\) .*/\1/p' <<< "$r"); s=$(sed -n 's/.* s=\([AB]*\) .*/\1/p' <<< "$r")
	h=$(sed -n 's/.* h=\[\([^]]*\)\].*/\1/p' <<< "$r")
	case "$r" in *bcm2711*) SOC[$n]=bcm2711;; *bcm2837*) SOC[$n]=bcm2710;; *) SOC[$n]="";; esac
	if [ -z "$v" ]; then f "P3 $n not reachable or no BATMAN_VERSION ($r)"; continue; fi
	[ "$t" = 1 ] && ok "P3 $n $v slot $s committed" || f "P3 $n is an uncommitted trial (is-trial rc=$t) — a run on a trial measures the wrong slot"
	[ -n "$h" ] && f "P3 $n has a leftover autocommit-hold-commit flag [$h] (an interrupted held trial?). Safe clear: is-trial rc 1, tryboot not armed, then rm /opt/batdata/state/autocommit-hold-commit"
	# #255 H0 (255-608b-impl §4.1): the identity backend of the image (BATMAN_PROV_BACKEND; no key = file) must be the
	# one this run expects for the node. DV_CHIP_NODES names the chip nodes (default: none). A chip node in a run that
	# takes it for a file node would have its claim units fail on a secret that is not on the card, and the units that
	# rebuild the identity must never run on it; a file image on a node listed as a chip node is the wrong image.
	bk=$(sed -n 's/.* b=\[\([^]]*\)\].*/\1/p' <<< "$r"); bk=${bk:-file}; want=file
	case " ${DV_CHIP_NODES:-} " in *" $n "*) want=se;; esac
	case "$bk" in file|se) ;; *) f "P3 $n identity backend [$bk] is neither file nor se";; esac
	[ "$bk" = "$want" ] && ok "P3 $n identity backend $bk" || f "P3 $n identity backend is $bk, this run expects $want (DV_CHIP_NODES=[${DV_CHIP_NODES:-}])"
	vers="$vers $v"
done
nv=$(tr ' ' '\n' <<< "$vers" | awk 'NF' | sort -u | wc -l)
[ "$nv" -le 1 ] && ok "P3 fleet runs one version" || f "P3 fleet versions differ:$vers (#290)"
if [ "$AB_MODE" = --destructive ] && [ -n "${BENCH_NODE:-}" ]; then
	s=$(S "$BENCH_NODE" ': P3b; batman-slot active')
	[ "$s" = A ] && ok "P3 BENCH_NODE on slot A (ab-selftest --destructive precondition)" || f "P3 BENCH_NODE $BENCH_NODE is on slot [$s], ab-selftest --destructive needs slot A (#290)"
fi

# ---- P4 roles
b4=$bad; bad=0
[ -n "${BENCH_NODE:-}" ] && [ "$BENCH_NODE" = "${MESH_NODE:-}" ] && f "P4 BENCH_NODE == MESH_NODE ($BENCH_NODE): soak-http-mesh has no second web tenant"
[ -n "${IPERF_PEER:-}" ] && [ "$IPERF_PEER" = "${MESH_NODE:-}" ] && f "P4 IPERF_PEER == MESH_NODE: iperf needs the OTHER node"
[ -n "${BENCH_NODE:-}" ] && [ "$BENCH_NODE" = "$OTS_NODE" ] && [ "$AB_MODE" = --destructive ] && f "P4 BENCH_NODE == OTS_NODE: the load soak needs the CoT generator on a different node"
# #255 batch 2: the prov-provd arms (boot-provd, respawn, sec-dbus) run every run now, not only on node 04: they use
# BLE_CENTRAL as the central against DNODE, so it must be another node in any mode (review 2026-12-14 MINOR 3)
[ -n "$BLE_CENTRAL" ] && [ "$BLE_CENTRAL" != "$DNODE" ] || f "P4 BLE_CENTRAL [$BLE_CENTRAL] must be a node other than DNODE ($DNODE): the prov-provd arms use it as the BLE central"
if [ "$FEATURE_MODE" = --destructive ]; then
	[ -n "$BLE_PERIPH" ] && [ -n "$BLE_CENTRAL" ] || f "P4 BLE_PERIPH / BLE_CENTRAL unset (tier-B BLE suites)"
	[ "$BLE_PERIPH" != "$BLE_CENTRAL" ] || f "P4 BLE_PERIPH == BLE_CENTRAL"
	[ "$BLE_PERIPH" = "$DNODE" ] || f "P4 BLE_PERIPH ($BLE_PERIPH) must be DNODE ($DNODE): the BLE suites reboot it and need its ethernet for recovery"
fi
[ $bad = 0 ] && ok "P4 roles"; [ $b4 = 1 ] && bad=1

# ---- P5 destructive payloads: fault-injection's own precheck (one judge), DV_T263_KO vs the running kernel
if [ "$AB_MODE" = --destructive ]; then
	for n in $(uniq_nodes "$OTS_NODE" "${MESH_NODE:-}"); do
		[ "${SOC[$n]:-}" = bcm2710 ] && continue
		o=$( ( FI_SOURCE_ONLY=1 . "$REPO/scripts/fault-injection.sh" "$n" --case r1 >/dev/null 2>&1 || exit 9
		       trap - EXIT          # never run fault-injection's restore_node from a preflight
		       precheck; r=$?; rm -rf "$FI_TMP"; exit $r ) 2>&1 ); r=$?
		[ $r = 0 ] && ok "P5 FI payload ${FI_PAYLOAD:-/opt/batdata/ota.tar.gz} == the build $n runs" || f "P5 FI payload on $n: $(grep -E 'ERR|FAIL' <<< "$o" | head -1)"
	done
	# a DV_ONLY run that does not select halow-fi-263 needs no module (the suite is SKIP "not selected" anyway, and
	# such a run cannot exit 0 without ALLOW_SKIP=1); every other run still FAILs here without one
	if [ -n "${DV_ONLY:-}" ] && ! printf '%s\n' halow-fi-263 | grep -Eqx "$DV_ONLY"; then ok "P5 DV_T263_KO not needed: halow-fi-263 not selected (DV_ONLY)"
	elif [ -z "${DV_T263_KO:-}" ]; then f "P5 DV_T263_KO unset — halow-fi-263 would SKIP"
	elif [ ! -f "$DV_T263_KO" ]; then f "P5 DV_T263_KO $DV_T263_KO missing"
	else
		tn=${DV_T263_NODE:-${BENCH_NODE:-}}
		kv=$(grep -a -o -m1 'vermagic=[^ ]*' "$DV_T263_KO" | cut -d= -f2); nk=$(S "$tn" ': P5k; uname -r')
		bv=$(S "$tn" ': P5v; sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build')
		[ -n "$kv" ] && [ "$kv" = "$nk" ] || f "P5 DV_T263_KO vermagic [$kv] != $tn kernel [$nk]"
		case "$DV_T263_KO" in *"$bv"*) ok "P5 DV_T263_KO is from $bv";; *) f "P5 DV_T263_KO path does not name the build $tn runs ($bv)";; esac
	fi
	# #255 batch 3: the fault-injection cases end by waiting for the OTS tenant; a tenant that is not whole before the
	# run makes every case FAIL on its restore (2026-12-15: 7 cases, ~2 h). Whole = every CONTAINER of the node's
	# manifest is running, by name (the same rule as fault-injection.sh ots_up).
	if [ -n "$OTS_NODE" ] && [ "${SOC[$OTS_NODE]:-}" != bcm2710 ]; then
		r=$(S "$OTS_NODE" ': P5o; m=$(ls /opt/batdata/apps/opentakserver/*.manifest 2>/dev/null | head -1); [ -n "$m" ] || { echo "w=0 r=0 down=[no manifest]"; exit 0; }; w=0; r=0; d=""; for c in $(awk "\$1==\"CONTAINER\"{print \$2}" "$m"); do w=$((w+1)); if [ "$(docker inspect -f "{{.State.Running}}" "$c" 2>/dev/null)" = true ]; then r=$((r+1)); else d="$d $c"; fi; done; echo "w=$w r=$r down=[${d# }]"')
		w=$(sed -n 's/^w=\([0-9]*\) .*/\1/p' <<< "$r"); rr=$(sed -n 's/.* r=\([0-9]*\) .*/\1/p' <<< "$r")
		if isint "$w" && isint "$rr" && [ "$w" -gt 0 ] && [ "$rr" = "$w" ]; then ok "P5 OTS tenant on $OTS_NODE whole ($rr/$w running)"
		else f "P5 OTS tenant on $OTS_NODE not whole before the run: [${r:-no answer}] — the fault-injection cases would all FAIL on their restore"; fi
	fi
fi

# ---- P6 BLE harness state (never product state: hci0 / batman-sc are judged by the suites)
for n in $ALL; do
	[ "${SOC[$n]:-}" = bcm2711 ] || continue
	o=$( { cat "$REPO/scripts/node/ble-lib-254.sh"; echo ': P6; ble_state'; } | timeout 60 ssh -o BatchMode=yes -o LogLevel=ERROR -o ConnectTimeout=8 "root@$n" sh -s 2>&1 | tr -d '\r')
	if grep -q '^STATE clean' <<< "$o"; then ok "P6 $n BLE harness state clean"
	elif grep -q '^FAIL' <<< "$o"; then while read -r l; do f "P6 $n ${l#FAIL }"; done < <(grep '^FAIL' <<< "$o")
	else ok "P6 $n BLE: $(grep '^STATE' <<< "$o" | head -1) (no harness leftovers)"; fi
done
if [ "$FEATURE_MODE" = --destructive ]; then
	. "$REPO/scripts/lib/ble-254.sh"
	for n in "$BLE_PERIPH" "$BLE_CENTRAL"; do [ -n "$n" ] && [ "${SOC[$n]:-}" = bcm2711 ] || f "P6 BLE node $n is not a bcm2711 (a Pi 3 carries no BLE build)"; done
	o=$(ble_tools_check) && ok "P6 ${o#ok   }" || f "P6 $(sed 's/^FAIL //' <<< "$o")"
	o=$(MSYS_NO_PATHCONV=1 $(ble_py_cmd) "$(ble_ah_path)" --selftest 2>&1) && ok "P6 ble-ah.py selftest (DV_PY)" || f "P6 ble-ah.py --selftest failed: $(tail -1 <<< "$o")"
	if [ -n "$BLE_PERIPH" ]; then
		BLE_RUN_ID=preflight$$; BLE_DIR=/tmp/run/batman-dv/bt/$BLE_RUN_ID
		o=$(ble_stage "$BLE_PERIPH" periph 2>&1) && ok "P6 tools staged + run on $BLE_PERIPH (btmgmt / btmon 5.72, libraries present)" || f "P6 staging probe on $BLE_PERIPH: $(grep FAIL <<< "$o" | head -1)"
		S "$BLE_PERIPH" ": P6c; d=$BLE_DIR; [ -d \"\$d\" ] && ls \"\$d\" | tr '\n' ' ' && rm -rf \"\$d\"" >/dev/null
	fi
	# #255 batch 3: the #305 tier-B suites insmod test modules built for the node's own firmware commit
	# (scripts/dv-bt305-tools.sh); without them bt-uart-close-305 FAILs on insmod (2026-12-15). Not needed when DV_ONLY
	# selects none of them.
	if [ -n "${DV_ONLY:-}" ] && ! printf '%s\n' bt-uart-load-305 bt-uart-close-305 bt-uart-boot-305 | grep -Eqx "$DV_ONLY"; then ok "P6 #305 tools not needed: no bt-uart-*-305 suite selected (DV_ONLY)"
	else
		for n in $(uniq_nodes "$BLE_PERIPH" "$BLE_CENTRAL"); do
			fw=$(S "$n" ': P6f; sed -n "s/^BATMAN_FW_COMMIT=//p" /etc/batman-build')
			d=${DV_BT305_TOOLS_ROOT:-$HOME/batman-dv-tools}/bt305-$fw
			if [ -z "$fw" ]; then f "P6 $n BATMAN_FW_COMMIT unreadable (the #305 tools are matched by it)"
			elif [ -f "$d/SHA256SUMS" ] && [ "$(tr -d '\r\n' < "$d/FWCOMMIT" 2>/dev/null)" = "$fw" ]; then ok "P6 #305 tools for $n's firmware $fw present"
			else f "P6 #305 tools for $n's firmware $fw missing or another commit's ($d) — build them: scripts/dv-bt305-tools.sh <firmware tree at $fw> $d"; fi
		done
	fi
fi
# #255 batch 3: the prov-provd arms aim at a CLAIMED node with no last4 (a claimed node's STATUS carries none), so the
# central must see exactly one provd advertiser — the node under test. A third Batman node near the bench made 4 units
# INVALID "AMBIGUOUS 2 advertisers" (2026-12-15, 47ee + 6c89 both saw 71:DC:95:85:EC:8E). Counted from BLE_CENTRAL
# the way scripts/node/prov-p2-central-254.sh scan_all counts (provd service UUID, LE, 12 s).
PROVD_AIM="prov-boot-provd-254 prov-dep-restart-254 prov-respawn-254 prov-sec-dbus-254 prov-rpa-254"
if [ -n "${DV_ONLY:-}" ] && ! printf '%s\n' $PROVD_AIM | grep -Eqx "$DV_ONLY"; then ok "P6 provd advertiser count not needed: no prov-provd arm selected (DV_ONLY)"
elif [ -n "$BLE_CENTRAL" ] && [ "${SOC[$BLE_CENTRAL]:-}" = bcm2711 ]; then
	o=$(S "$BLE_CENTRAL" ': P6a; U=540aa38c-0086-4d58-a9c0-c7c9d1e1bd42; c(){ sed "s/\x1b\[[0-9;]*m//g; s/\r//g"; }; t=$(mktemp) || exit 1; { echo "menu scan"; echo "uuids $U"; echo "transport le"; echo back; echo "scan on"; sleep 12; echo "scan off"; sleep 1; echo devices; sleep 1; } | bluetoothctl 2>&1 | c > $t; for a in $(grep -o "Device [0-9A-F:]\{17\}" $t | awk "{print \$2}" | sort -u); do : | bluetoothctl info $a 2>/dev/null | grep -qi $U && echo "ADV $a"; done; rm -f $t; echo SCANNED' 60)
	na=$(grep -c '^ADV ' <<< "$o"); al=$(grep '^ADV ' <<< "$o" | awk '{print $2}' | tr '\n' ' ')
	if ! grep -q '^SCANNED$' <<< "$o"; then f "P6 provd advertiser scan from $BLE_CENTRAL gave no answer"
	elif [ "$na" = 1 ]; then ok "P6 $BLE_CENTRAL sees exactly one provd advertiser ($al) — a count only: which node it is, the arms judge"
	else f "P6 $BLE_CENTRAL sees $na provd advertisers [${al% }], want exactly 1: power off or move any other Batman node, or the prov-provd arms are INVALID 'AMBIGUOUS'"; fi
fi

# ---- P9 prov leftovers / -wbox slots (#254, docs/design/254-h23-harness.md §4.7, §23.4): every bcm2711 node, before
#      ANY suite — a prov_test helper or a dirty flag left by an interrupted prov run must stop the whole run (review B n3)
for n in $ALL; do
	[ "${SOC[$n]:-}" = bcm2711 ] || continue
	o=$( { echo ': P9;'; cat "$REPO/scripts/node/prov-p9-254.sh"; } | timeout 90 ssh -o BatchMode=yes -o LogLevel=ERROR -o ConnectTimeout=8 "root@$n" sh -s 2>&1 | tr -d '\r')
	if grep -q '^FAIL' <<< "$o"; then while read -r l; do f "P9 $n ${l#FAIL }"; done < <(grep '^FAIL' <<< "$o")
	elif grep -q '^P9 clean$' <<< "$o"; then ok "P9 $n prov / wbox state clean"
	else f "P9 $n judge gave no verdict ($(tail -1 <<< "$o"))"; fi
	grep '^WARN ' <<< "$o" | sed "s/^WARN /preflight warn: P9 $n /"
	grep -E '^INFO (pre-|p6 autocommit|running a -wbox|trial in progress)' <<< "$o" | sed "s/^INFO /preflight ok: P9 $n note: /"
done

# ---- P7 logread flood: 200 lines in < 60 s by the node's own clock; nodes up < 600 s are waited for (max 10 min)
for n in $ALL; do
	w=0
	while :; do
		r=$(S "$n" ': P7; u=$(cut -d. -f1 /proc/uptime); t=$(logread -l 200 | head -1 | cut -c1-24); echo "$u|$t|$(date "+%a %b %e %H:%M:%S %Y")"')
		u=${r%%|*}; isint "$u" || { f "P7 $n uptime unreadable"; break; }
		[ "$u" -ge 600 ] && break
		[ $w -ge 600 ] && { f "P7 $n still up < 600 s after a 10-min wait"; break; }
		sleep 30; w=$((w + 30))
	done
	isint "$u" && [ "$u" -ge 600 ] || continue
	t=$(cut -d'|' -f2 <<< "$r"); now=$(cut -d'|' -f3 <<< "$r")
	ts=$(date -d "$t" +%s 2>/dev/null); tn=$(date -d "$now" +%s 2>/dev/null)
	if ! isint "$ts" || ! isint "$tn"; then f "P7 $n logread timestamps unreadable ([$t] / [$now])"; continue; fi
	d=$((tn - ts))
	if [ $d -lt 0 ]; then f "P7 $n clock went backwards (oldest of the last 200 log lines is in the future: $t > $now)"
	elif [ $d -lt 60 ]; then f "P7 $n logread flood: 200 lines in ${d}s (#286)"
	else ok "P7 $n log rate: 200 lines in ${d}s"; fi
done

# ---- P8 (#290 'node clock near midnight') deliberately not checked: node clocks are not trustworthy (04 2025-07,
#      02 2026-10) and the fixed-path log reader it protected (#264 overlay) is gone — reason recorded in #290.
[ $bad = 0 ] && { echo "PREFLIGHT PASS"; exit 0; }
echo "PREFLIGHT FAILED — not starting"; exit 1
