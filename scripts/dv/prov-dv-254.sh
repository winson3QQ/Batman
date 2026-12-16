# shellcheck shell=bash
# scripts/dv/prov-dv-254.sh — sourced by scripts/daily-validation.sh: the #254 prov units that are still run, as suites
# (docs/design/254-h23-harness.md §6.2, §6.3): prov-sock-254, prov-sec-254 and the arms of prov-provd-254. Each unit is
# its own script (scripts/dv/prov-<x>-254.sh) that ends with "UNIT <name> PASS|FAIL|INVALID"; the suite passes only on
# PASS with no FAIL line (cl_judge, scripts/dv/claim-lock-254.sh).
# They run against the node the suite is given (DNODE), with the BLE central BLE_CENTRAL as "02" (prov-provd-254's
# central arms). The v1.6 tier-B units, their normalise step and the 04-only node check went with #255: those units
# cannot run on a v2.0 node (their snapshot step needs /etc/batman-prov/prov.meta, which v2.0 never writes).
# A unit that hands the node to a person (NEEDS-PERSON, $DIR/needs-person.txt) blocks every later D suite aimed at it:
# "FAIL blocked: DNODE …" (never a known failure, NEVER_KNOWN).
# dnode_blocked <kind> <cmd> <run dir> <dnode>: a D suite aimed at DNODE after a NEEDS-PERSON earlier in the run
# ($DIR/needs-person.txt) must not run — it would wipe / reboot the state the person is to recover (254-h23 §3 row
# NEEDS-PERSON; review B-M1: only the prov units checked it). Prints the FAIL line, rc 0 = blocked. The IP must be a
# whole address in the command (10.41.1.30 is not 10.41.1.3).
dnode_blocked() {
	[ "$1" = D ] && [ -n "$4" ] && [ -s "$3/needs-person.txt" ] || return 1
	case " $2 " in *[!0-9.]"$4"[!0-9.]*) ;; *) return 1 ;; esac
	echo "FAIL blocked: DNODE $4 was handed to a person earlier in this run — $(tail -1 "$3/needs-person.txt")"
}
# pv_pre <dnode>: the prov units' common preconditions — no NEEDS-PERSON earlier in the run, the node answers
pv_pre() {
	local v
	[ -s "$DIR/needs-person.txt" ] && { echo "FAIL blocked: DNODE — NEEDS-PERSON earlier in this run: $(tail -1 "$DIR/needs-person.txt")"; return 1; }
	v=$(cl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build')
	[ -n "$v" ] || { echo "FAIL $1 unreachable (no BATMAN_VERSION)"; return 1; }
	return 0
}
# bchk_prov_254 <dnode> <unit script name> [args...]: PEER = BLE_CENTRAL (empty: prov-254.sh's own default for 02)
bchk_prov_254() {
	local n=$1 u=$2; shift 2
	pv_pre "$n" || return 1
	NODE=$n PEER=${BLE_CENTRAL:-} DV_DIR=$DIR bash "$REPO/scripts/dv/$u.sh" "$@" 2>&1 | cl_judge '^UNIT prov-[a-z0-9-]+-254 PASS$'
}
