# shellcheck shell=bash
# scripts/dv/prov-dv-254.sh — sourced by scripts/daily-validation.sh: the #254 H2 prov units as suites
# (docs/design/254-h23-harness.md §4.4 order, §6.2). Each unit is its own script (scripts/dv/prov-<x>-254.sh) that ends
# with "UNIT <name> PASS|FAIL|INVALID"; the suite passes only on PASS with no FAIL line (cl_judge).
# Specific to the cabled node under test (DUT=04 default, or DUT=47: its MAC from bench-254.sh dut) with peer 02, like chain1-254.
# 04's address: the bench store's membership log (bench-254.sh bench_ip: the last line of 04, a keep line), else the
# pre-conversion fleet address (the units' MAC check refuses a wrong node). Read once per run.
# shellcheck source=scripts/dv/bench-254.sh
. "$(dirname "${BASH_SOURCE[0]}")/bench-254.sh"   # not $REPO: tests/dnode-block.sh sources this without it
# "04" = the cabled node under test: DUT=47 is the board in its place (bench-254.sh dut); an unknown DUT gives no address
node04_ip(){ local d; [ -n "${NODE04_IP:-}" ] || { d=$(dut addr) || return 1; NODE04_IP=$(bench_ip "${DUT:-04}"); NODE04_IP=${NODE04_IP:-$d}; }; echo "$NODE04_IP"; }
is_node04(){ local a; a=$(node04_ip) && [ -n "$a" ] && [ "$1" = "$a" ]; }
# A unit that hands 04 to a person (NEEDS-PERSON, $DIR/needs-person.txt) blocks every later prov unit of the run:
# "FAIL blocked: DNODE …" (never a known failure, NEVER_KNOWN).
PV_TOOLS=${DV_PROV_TEST:-$HOME/batman-dv-tools/prov-test}
pv_ver() { cl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build'; }
# dnode_blocked <kind> <cmd> <run dir> <dnode>: a D suite aimed at DNODE after a NEEDS-PERSON earlier in the run
# ($DIR/needs-person.txt) must not run — it would wipe / reboot the state the person is to recover (254-h23 §3 row
# NEEDS-PERSON; review B-M1: only the prov units checked it). Prints the FAIL line, rc 0 = blocked. The IP must be a
# whole address in the command (10.41.1.30 is not 10.41.1.3).
dnode_blocked() {
	[ "$1" = D ] && [ -n "$4" ] && [ -s "$3/needs-person.txt" ] || return 1
	case " $2 " in *[!0-9.]"$4"[!0-9.]*) ;; *) return 1 ;; esac
	echo "FAIL blocked: DNODE $4 was handed to a person earlier in this run — $(tail -1 "$3/needs-person.txt")"
}
# pv_pre <dnode>: the prov units' common preconditions
pv_pre() {
	local v
	is_node04 "$1" || { echo "FAIL the prov units are 04-specific (MAC / peer 02 hard-coded in scripts/dv/prov-254.sh) and DNODE is $1 (04 is at $(node04_ip))"; return 1; }
	[ -s "$DIR/needs-person.txt" ] && { echo "FAIL blocked: DNODE — NEEDS-PERSON earlier in this run: $(tail -1 "$DIR/needs-person.txt")"; return 1; }
	v=$(pv_ver "$1"); case "$v" in *.wbox-*) v=${v%%.dirty.wbox-*}; v=${v%%.wbox-*} ;; esac   # a bare .wbox- too (review B-m8)
	[ -n "$v" ] || { echo "FAIL $1 unreachable (no BATMAN_VERSION)"; return 1; }
	[ -f "$PV_TOOLS/$v/test/batman-provhelper" ] || { echo "FAIL no prov test tools for $v in $PV_TOOLS — run: bash scripts/dv-prov-tools.sh $v"; return 1; }
	return 0
}
# bchk_prov_254 <dnode> <unit script name> [args...]
bchk_prov_254() {
	local n=$1 u=$2; shift 2
	pv_pre "$n" || return 1
	NODE=$n DV_DIR=$DIR bash "$REPO/scripts/dv/$u.sh" "$@" 2>&1 | cl_judge '^UNIT prov-[a-z0-9-]+-254 PASS$'
}
# bchk_prov_normalise_254 <dnode>: the head of the block — 04 committed on A with its running version
bchk_prov_normalise_254() {
	local v
	pv_pre "$1" || return 1
	v=$(pv_ver "$1")
	NODE=$1 DV_DIR=$DIR bash "$REPO/scripts/dv/prov-normalise-254.sh" "$v" 2>&1 | cl_judge '^UNIT prov-normalise-254 PASS$'
}
# the block, in order: name | script | args (§4.4: normalise -> base -> revert type -> hold type -> killpoint type ->
# chain 0 -> netjoin-fleet -> (7) -> legacy-upgrade -> the P3 units, #254 H4 appendix A: on a pre-P3 image their W lines
# FAIL by design, prov-p3-verbs-254 names the image; they need a provclient with the P3 ops in DV_PROV_TOOLS)
# shellcheck disable=SC2034  # read by scripts/daily-validation.sh (section 2f2)
PROV_B_UNITS="prov-base-254|prov-base-254|
prov-ac-radio1off-254|prov-ac-radio1off-254|
prov-wbox-nocommit-254|prov-wbox-nocommit-254|
prov-ota-254|prov-ota-254|
prov-ac-noarm-254|prov-ac-noarm-254|
prov-ac-forge-254|prov-ac-forge-254|
prov-ac-ble-254|prov-ac-ble-254|
prov-ac-flap-254|prov-ac-flap-254|
prov-trial-busy-254|prov-trial-busy-254|
prov-downgrade-254|prov-downgrade-254|
prov-downgrade-left-254|prov-downgrade-left-254|
prov-leave-ota-254|prov-leave-ota-254|
prov-forget-orphan-254|prov-forget-orphan-254|
prov-forget-orphan-noforget-254|prov-forget-orphan-254|noforget
prov-leave-after-join-254|prov-leave-after-join-254|
prov-overlay-corrupt-254|prov-overlay-corrupt-254|
prov-overlay-wipe-254|prov-overlay-wipe-254|
prov-netjoin-254|prov-netjoin-254|
prov-gatt-254|prov-gatt-254|
prov-provd-wbox-254|prov-provd-wbox-254|
prov-rpa-254|prov-provd-254|rpa
prov-netupdate-254|prov-netupdate-254|
prov-misc-254|prov-misc-254|
prov-powerloss-txn1-254|prov-powerloss-254|1
prov-powerloss-txn2-254|prov-powerloss-254|2
prov-powerloss-txn2-neg-skip-254|prov-powerloss-254|2 neg-skip
prov-powerloss-txn2-neg-b-254|prov-powerloss-254|2 neg-b
prov-powerloss-txn3-254|prov-powerloss-254|3
prov-powerloss-txn3-neg-254|prov-powerloss-254|3 neg
prov-powerloss-txn4-254|prov-powerloss-254|4
prov-powerloss-txn5-254|prov-powerloss-254|5
prov-powerloss-legacyjoin-254|prov-powerloss-legacyjoin-254|
prov-powerloss-legacyjoin-neg-254|prov-powerloss-legacyjoin-254|neg
prov-powerloss-rejoin-254|prov-powerloss-rejoin-254|
prov-powerloss-rejoin-neg-254|prov-powerloss-rejoin-254|neg
prov-lock-failsecure-254|prov-lock-failsecure-254|
prov-claim-kp-254|prov-claim-kp-254|
prov-chain0-254|prov-chain0-254|
prov-netjoin-fleet-254|prov-netjoin-fleet-254|
prov-ac-fleetchan-254|prov-ac-fleetchan-254|
prov-legacy-upgrade-254|prov-legacy-upgrade-254|
prov-p3-verbs-254|prov-p3-verbs-254|
prov-settings-254|prov-settings-254|
prov-status-diag-254|prov-status-diag-254|
prov-owner-254|prov-owner-254|
prov-update-254|prov-update-254|
prov-bundle-gate-254|prov-bundle-gate-254|
prov-autocommit-p3-254|prov-autocommit-p3-254|
prov-country-join-254|prov-country-join-254|
prov-http-254|prov-http-254|
prov-sshkeys-post-254|prov-sshkeys-cut-254|POST
prov-sshkeys-failpost-254|prov-sshkeys-cut-254|FAILPOST
prov-sshkeys-cut1-254|prov-sshkeys-cut-254|CUT1
prov-sshkeys-fail1-254|prov-sshkeys-cut-254|FAIL1
prov-sshkeys-rc6-254|prov-sshkeys-cut-254|RC6
prov-bootfinish-retry-254|prov-bootfinish-retry-254|"
