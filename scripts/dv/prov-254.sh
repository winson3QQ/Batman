# shellcheck shell=bash disable=SC2034  # a library: its globals are read by the unit scripts
# scripts/dv/prov-254.sh — host side of the #254 prov tier-B units (docs/design/254-h23-harness.md §4.3; p1-impl §4.2–
# §4.5). Sourced by scripts/dv/prov-<unit>-254.sh, from Git Bash on the Windows host (key auth, LAN). The caller sets
# PR_UNIT and sources this file; then
#   pr_begin <secs> [upper=<variant>] [helper=<variant>[:killpoint=<p>]]
#            P9 subset -> host lock -> stage + prov lease <secs> + deadman -> snap (dirty) -> (upper-helper, push-helper)
#   pr_ota_b <payload-version> <target-slot> [nohold]
#            payload checks on the host -> push + node sha -> hold flag (== the payload's BATMAN_VERSION, cmp) ->
#            `sysupgrade -n` -> landing assertions (target slot, DT tryboot=1, hold effective, no DISCARDED);
#            a missed landing: disarm, clear the hold, retry once, then pr_needs_person
#   pr_find  wait for the node (fixed address + eth MAC), re-stage, re-acquire the lease with the remaining budget
#   pr_lease_renew <+secs>    lease + deadman, same lock
#   pr_wait_reverted          (REVERT units) TRIAL-REVERTED of THIS trial boot within the trial's own deadline +
#                             DEFER_MAX + 120 s -> PR_REVERT_LINE; a reason naming "wbox test image" = FAIL (§19.3)
#   back_to_a                 leave a B trial / B committed for A (rollback + reboot committed)
#   pr_restore                p5 + overlay back, reboot committed, compare diffs=0
#   pr_brewrite               B back to V (sysupgrade -n V + hold -> HELD -> back_to_a)
#   pr_end [revert] [wrote-b] the four steps of §4.3 (bad-slot, restore, brewrite when needed, finish + lease release +
#                             02 still a neighbour and not rebooted)
#   pr_abort <why>            restore; when that fails too: pr_needs_person
#   pr_needs_person <step>    NEEDS-PERSON line + $DV_DIR/needs-person.txt, DNODE_BLOCKED=1, return 1
# Every judgement line is "PASS ..." / "FAIL ..." / "INVALID ..." / "NEEDS-PERSON ..."; pr_result prints the verdict.
set -u
# the bench nodes' addresses: NODE / PEER, else the bench store's membership log (bench-254.sh bench_ip: the last line
# of each node, a keep line), else the pre-conversion fleet addresses (pr_begin's MAC check refuses a wrong node)
# shellcheck source=scripts/dv/bench-254.sh
. "$(dirname "${BASH_SOURCE[0]}")/bench-254.sh"
. "$(dirname "${BASH_SOURCE[0]}")/slot-guard-254.sh"   # rb_guarded: every rollback checks boot / slot / trial on the node
# shellcheck source=scripts/dv/mac-255.sh
. "$(dirname "${BASH_SOURCE[0]}")/mac-255.sh"   # the host answers the claim challenge (#255 H0)
# DUT (bench-254.sh dut): which cabled board is "04" here — 04 (default) or 47; anything else is refused
DUT=${DUT:-04}; DUTMAC=$(dut mac) || { echo "FAIL DUT=[$DUT] is not a bench node under test (04 or 47)"; exit 2; }
[ -n "${NODE:-}" ] || NODE=$(bench_ip "$DUT"); [ -n "${PEER:-}" ] || PEER=$(bench_ip 02)
NODE=${NODE:-$(dut addr)}; PEER=${PEER:-10.41.1.1}; MAC=${MAC:-$DUTMAC}
PEERMAC=${PEERMAC:-a8:dd:9f:4d:c7:60}   # 02's mesh interface (wlh0): the neighbour must be 02, not any node (review A-m6 / B-m5); pr_begin checks it on 02
REPO=${REPO:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}
PR_OUT=${PR_OUT:-//wsl.localhost/Ubuntu-24.04/home/yello/out}; PR_OUT_WSL=${PR_OUT_WSL:-/home/yello/out}
REPO_WSL=${REPO#//wsl.localhost/Ubuntu-24.04}   # the repo as WSL sees it (scripts/dv/wsl-rootfs.sh runs there)
# a Windows checkout run from Git Bash (/c/src/...) is /mnt/c/src/... in WSL; without this every payload read failed
# ("cannot read etc/batman-build") and pr_end could not rewrite B (#329 2026-11-21)
case "$REPO_WSL" in /[a-zA-Z]/*) REPO_WSL=/mnt/$(printf %s "${REPO_WSL:1:1}" | tr 'A-Z' 'a-z')${REPO_WSL:2} ;; esac
PR_UNIT=${PR_UNIT:?PR_UNIT = the unit name (prov-<x>-254)}
case "$PR_UNIT" in prov-*-254) ;; *) echo "FAIL bad PR_UNIT $PR_UNIT"; exit 2 ;; esac
RUN=${RUN:-p$(echo "${PR_UNIT#prov-}" | tr -dc 'a-z0-9' | cut -c1-14)$(date +%m%d%H%M%S)}
SSHO="-o BatchMode=yes -o ConnectTimeout=8 -o ServerAliveInterval=5 -o ServerAliveCountMax=3 -o LogLevel=ERROR"
PRD=/tmp/run/batman-dv/bt/$RUN          # node: staged scripts (root 0700); gone with every reboot -> pr_find re-stages
PB=$REPO/scripts/node/prov-base-254.sh
HOLDF=/opt/batdata/state/autocommit-hold-commit
LOCKD=${TEMP:?TEMP unset — the host lock lives in the per-user temp dir}/batman-dv-04.lock
PR_PAY=/opt/batdata/dv-prov-ota.tar.gz   # node: the payload being installed (one at a time; removed by pr_release)
fails=0; invalid=0; notjudged=0; PR_BEGUN=0; PR_SNAPPED=0; PR_WROTE_B=0; PR_RESTORING=0; PR_DEADLINE=0; PR_WBOX_VER=""
DNODE_BLOCKED=${DNODE_BLOCKED:-0}
say(){ echo "[$(date +%H:%M:%S) $PR_UNIT $RUN] $*"; }
ok(){ echo "PASS $PR_UNIT: $*"; }; no(){ echo "FAIL $PR_UNIT: $*"; fails=$((fails + 1)); }
inv(){ echo "INVALID $PR_UNIT: $*"; invalid=$((invalid + 1)); }
# nj <row> <why>: a row this run could not judge for a reason of the image it ran on (not contention, not a fault):
# a verdict line of its own, counted in the RESULT line; it changes neither the UNIT verdict nor the exit status
nj(){ echo "NOT-JUDGED $PR_UNIT: $*"; notjudged=$((notjudged + 1)); }
mono(){ cut -d. -f1 /proc/uptime; }
# mesh key fingerprints (review 4 A m7 / B m8): salted with a per-run random value that is never printed, so a logged
# fingerprint cannot be guessed offline; "none" when uci has no key (an empty key must never pass as "a new key")
KSALT=$(head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n')
KEYH="k=\$(uci -q get wireless.default_radio1.key) && [ -n \"\$k\" ] && printf '%s%s\\n' '$KSALT' \"\$k\" | sha256sum | cut -c1-16 || echo none"
PH=$(printf '%s%s\n' "$KSALT" 'CHANGE-ME-NOW' | sha256sum | cut -c1-16)
# q: one ssh (state changes are never retried); qr: read-only, retried on connection errors (255 / timeout)
q(){ timeout "${QT:-120}" ssh $SSHO root@$NODE "$@" 2>/dev/null | tr -d '\r'; }
qr(){ local o rc i; for i in 1 2 3 4 5 6; do o=$(timeout 90 ssh $SSHO root@$NODE "$@" 2>/dev/null); rc=$?; case $rc in 255|124) sleep 10 ;; *) printf '%s' "$o" | tr -d '\r'; [ -n "$o" ] && echo; return $rc ;; esac; done; return 255; }
# qs / qrs <script>: q / qr with the script on stdin to `sh -s` (argv stays tiny: dropbear resets a command over ~8 KB);
# qrs re-sends the whole script on each retry
qs(){ printf '%s' "$1" | timeout "${QT:-120}" ssh $SSHO root@$NODE 'sh -s' 2>/dev/null | tr -d '\r'; }
qrs(){ local o rc i; for i in 1 2 3 4 5 6; do o=$(printf '%s' "$1" | timeout 90 ssh $SSHO root@$NODE 'sh -s' 2>/dev/null); rc=$?; case $rc in 255|124) sleep 10 ;; *) printf '%s' "$o" | tr -d '\r'; [ -n "$o" ] && echo; return $rc ;; esac; done; return 255; }
qp(){ timeout 60 ssh $SSHO root@$PEER "$@" 2>/dev/null | tr -d '\r'; }
nbmac(){ qr "batctl n -n 2>/dev/null | tail -n +3 | grep -qiw -- $1"; }   # <mac> is in $NODE's batman neighbour table; -n: once /etc/bat-hosts is filled after boot, plain `batctl n` prints names (BCM2711-45d7_wlh0), not MACs
nb02(){ nbmac "$PEERMAC"; }   # on 04: 02 (by its wlh0 MAC) is a neighbour — NOT for a run "as 02" (02 never lists itself): use nbmac <04's MAC> there
nb(){ timeout 900 ssh $SSHO root@$NODE "${PB_ENV:-}" sh -s -- "$@" < "$PB" 2>&1 | tr -d '\r'; }
pl(){ q "RUN_ID=$RUN sh $PRD/prov-lease-254.sh $*"; }
pw(){ QT=${QT:-180} q "RUN_ID=$RUN sh $PRD/prov-wbox-254.sh $*"; }
wsl_(){ MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- "$@"; }
# the node's state line; mac first, so a stale ARP entry can never make a step act on 02 (same version)
ST='echo "mac=$(cat /sys/class/net/eth0/address 2>/dev/null) slot=$(batman-slot active) ver=$(sed -n s/^BATMAN_VERSION=//p /etc/batman-build) trial_rc=$(batman-slot is-trial >/dev/null 2>&1; echo $?) dt_try=$(hexdump -v -e "1/1 \"%02x\"" /proc/device-tree/chosen/bootloader/tryboot 2>/dev/null) hold=[$(cat /opt/batdata/state/autocommit-hold-commit 2>/dev/null)] held=$(. /usr/lib/batman/rundir.sh; ls $RUNDIR/autocommit.ctl/hold-commit 2>/dev/null | wc -l) badslot=[$(cat /opt/batdata/state/bad-slot 2>/dev/null)] protA=[$(cat /opt/batdata/state/slot-A.protected 2>/dev/null)] protB=[$(cat /opt/batdata/state/slot-B.protected 2>/dev/null)] up=$(cut -d. -f1 /proc/uptime) boot=$(cut -c1-8 /proc/sys/kernel/random/boot_id)"'
# field <state line> <key>: the value of key=value (values never contain spaces; bracketed values keep the brackets)
field(){ printf ' %s\n' "$1" | sed -n "s/.* $2=\([^ ]*\).*/\1/p" | head -1; }

# ---- #329 N1: provd cuts a link that has no session after 30 s (docs/design/329-n1-plan.md §5.3) ---------------------
# Every arm that has 02 connect to 04 without a session (the central's read / hold) brackets itself:
#   lg_mark            a log mark on 04 before the arm
#   lg_guard <arm>     after it: a "link without session" line since the mark = provd cut the arm's link by its 30 s rule,
#                      so whatever the arm then saw was not what it meant to test -> INVALID (rc 1), never a silent
#                      pass or fail; an unreadable log is INVALID too
#   lg_age_say <arm>   prints the link's age at this moment: 04's clock now minus its last "adv withdrawn reason=connect"
#                      line since the mark (the numbers the arms' waits were sized by)
# shellcheck source=scripts/dv/link-grace-329.sh
. "$(dirname "${BASH_SOURCE[0]}")/link-grace-329.sh"
lg_mark(){ LGM="lg-$RUN-$(date +%s%N)"; q "logger -t batman-dv-p2 mark $LGM"; }
lg_log(){ qr "logread | sed -n '/batman-dv-p2: mark $LGM\$/,\$p' | grep 'batman-provd\[[0-9]*\]: provd: '; echo LG-END \$(date +%H:%M:%S)"; }
lg_guard(){
	local o n; o=$(lg_log)
	grep -q '^LG-END ' <<< "$o" || { inv "$1: 04's log could not be read after the arm — whether provd cut the link by its 30 s rule is unknown"; return 1; }
	n=$(grep -cE "$LG_LINE" <<< "$o")
	[ "$n" = 0 ] && return 0
	inv "$1: 04 logged $n 'link without session' line(s) during the arm — provd cut the arm's link by its 30 s rule, the arm did not test what it means to"; return 1
}
lg_age_say(){
	local o w e; o=$(lg_log); w=$(lg_last_w <<< "$o"); e=$(sed -n 's/^LG-END //p' <<< "$o")
	if [ -n "$w" ] && [ -n "$e" ]; then say "$1: link age $(lg_age "$w" "$e") s (04's clock: connected $w, now $e)"; else say "$1: link age unknown (connect [$w] now [$e])"; fi
}

# ---- #254 S5 slot flock (254-p3-impl §3.7.3; the node half is scripts/node/slotlock-lib-254.sh) ----------------------
# shellcheck source=scripts/lib/slotlock-254.sh
. "$(dirname "${BASH_SOURCE[0]}")/../lib/slotlock-254.sh" || { echo "FAIL $PR_UNIT: no slot-lock helper"; exit 2; }
pr_slot_ticks(){ qrs "$(slk_stdin "$SLK_LIB
slk_ticks")"; }
# pr_slot_free <what ran> <ticks before it>: after a step whose helper ran a lock-holding batman-slot verb reported done,
# the flock is free within 1 s and no process started during the step still has the lock file open (a child that kept
# fd 9: the missing `9>&-`). Held only by a legitimate process from outside the step (a batman-slot or a child of one,
# a harness holder) = contention: INVALID, not judged; held by an orphan (slk_free rc 4: no batman-slot among its
# ancestors, in two scans 1 s apart) = a leaked fd 9 from anyone, FAIL (review r3 A-MAJOR-2). A
# batman-slot started during the step by someone else (no batman-provhelper among its ancestors: autocommit,
# joinwatch, an operator) is "another writer" (slk_scan: writer) -> INVALID too, not a leak (review r2 B-m3), and so is a child of such a
# LIVE writer (review r3). Limit: a child such a writer left behind after it exited (re-parented to init) still counts as
# the step's.
pr_slot_free(){
	local o
	case "$2" in "" | *[!0-9]*) inv "lock check after $1: no start time [$2]"; return 1 ;; esac
	o=$(qrs "$(slk_stdin "$SLK_LIB
slk_free 1 - $2:\$(slk_ticks)")"); say "slot lock after $1: $o"
	case "$o" in
		"SLKFREE ok"*) ok "the slot flock is free <= 1 s after $1 (${o#SLKFREE })" ;;
		"SLKFREE leak"*) no "the slot flock is still held after $1 by what the step started: ${o#SLKFREE leak }" ;;
		"SLKFREE nofile"*) no "no slot lock file after $1 (the verbs it ran take the lock)" ;;
		"SLKFREE orphan"*) no "the slot flock is held by an orphan after $1 (no batman-slot among its ancestors, not the harness: a leaked fd 9 — every slot verb is rc 14 until it exits or the node reboots): ${o#SLKFREE orphan }" ;;
		"SLKFREE other"*":writer"*) inv "the slot flock is held by another writer after $1 (a batman-slot the helper did not start — contention, not judged): ${o#SLKFREE other }" ;;
		"SLKFREE other"*) inv "the slot flock is held by another process after $1 (contention, not judged): ${o#SLKFREE other }" ;;
		*) inv "the slot-lock check after $1 printed [$o]" ;;
	esac
}
# pr_t_fpr: the test root T's fingerprint as status key 15 shows it (release.Fingerprint: sha256 of the 65-byte point,
# first 8 bytes in hex); empty when tests/keys/T.pub is not one line of 130 hex
pr_t_fpr(){ local h; h=$(tr -d '\r\n' < "$REPO/tests/keys/T.pub" 2>/dev/null)
	[[ $h =~ ^04[0-9a-f]{128}$ ]] || return 1
	printf "$(sed 's/../\\x&/g' <<< "$h")" | sha256sum | cut -c1-16; }
# pr_trust_want <status.get RESULT line>: what UD-T1 may assert for the image's root (status key 15 "trust", printed by
# provclient as trust=): "want 24" (none: no root key), "want 11" (a root that is not T: R), "inv <why>" (T = a bench
# build; no trust in key 15 = a pre-S5 node or a provclient that does not print it; T unreadable), "fail <why>" (bad)
pr_trust_want(){ local tr t
	tr=$(field "$1" trust); t=$(pr_t_fpr) || { echo "inv T's fingerprint unreadable from $REPO/tests/keys/T.pub"; return; }
	case "$tr" in
		"") if grep -q ' f15=[^ ]*trust' <<< "$1"; then echo "inv the node reports a trust but this provclient does not print it — rebuild the tools (scripts/dv-provclient-tools.sh)"
			else echo "inv status key 15 has no trust (a pre-S5 node, or status.get failed): [$1]"; fi ;;
		"$t") echo "inv bench image (trusts T, $tr): UD-T1 needs an R image" ;;
		none) echo "want 24" ;;
		bad | "?") echo "fail the image's release key files are malformed (status trust=$tr)" ;;
		*) echo "want 11" ;;
	esac; }
# pr_precheck_ran <update.check RESULT line>: rc 0 when the helper's update.check ran precheck-node (Batman-p3
# feed/batman-prov/src/node/update.go:249-331): code 0 and ok=true, or ok=false with a reason only precheck-node or a
# later step gives — 1 / 2 / 12 / 17 / 21 (slotReason :46-66), 5 (precheck rc 15, or the target's boot config
# :335-345; release.Decide never gives 5), 8 (the upload tmpfs / RAM :347-354). rc 1 + why on stdout otherwise: code
# != 0 (E_RATE, E_BUSY — rc 14 is contention), a reason given before it (3 board, 4 / 6 Decide, 24 no root key), or 11
# (release.Verify / Decide before it, or precheck-node rc 13 after it: cannot tell).
pr_precheck_ran(){ local c k rs
	c=$(field "$1" code); k=$(field "$1" ok); rs=$(field "$1" reason)
	[ "$c" = 0 ] || { echo "update.check code [$c] (no answer to judge)"; return 1; }
	[ "$k" = true ] && return 0
	[ "$k" = false ] || { echo "update.check ok=[$k]"; return 1; }
	case "$rs" in
		1 | 2 | 5 | 8 | 12 | 17 | 21) return 0 ;;
		3 | 4 | 6 | 24) echo "update.check refused with reason $rs before precheck-node" ;;
		11) echo "update.check reason 11 (the signature / version check before precheck-node, or its rc 13: cannot tell)" ;;
		*) echo "update.check reason [$rs] (not one of update.go's)" ;;
	esac; return 1; }
# pr_cddl_nu: the node's helper reads network/update in the CDDL shape {1: [+ {1: net_config, 2: member_list, ?3:
# net_secrets}]} (Batman-p3 c15fb54, docs/design/254-net-update-members.md v4.1), the shape provclient sends since
# 789a89f. A helper before it (wsl.24 and older) refuses the new shape for another reason, so a unit sending it would
# FAIL on the image's age, not on the product: those units are INVALID there. Capability, not a version: the helper
# binary carries c15fb54's error text "update shape" (2026-11-12 on the payloads in ~/out: wsl.22 / wsl.23 / wsl.24 = 0
# hits, wsl.25 = 1; wsl.25's feed fbc01ae contains c15fb54, wsl.24's e5c89a1 does not). A bound test helper is read
# where it is bound (/usr/bin/batman-provhelper is what runs). rc 0 = CDDL shape; 1 = INVALID printed.
pr_cddl_nu(){ local o
	o=$(qr 'h=/usr/bin/batman-provhelper; [ -f $h ] || { echo NOHELPER; exit 0; }; echo "SHAPE=$(grep -c "update shape" $h)"')
	case "$o" in
		SHAPE=[1-9]*) return 0 ;;
		SHAPE=0) inv "pre-CDDL network/update helper on $(field "$(qr "$ST")" ver) (no c15fb54 'update shape' in /usr/bin/batman-provhelper): this unit sends the CDDL shape (provclient 789a89f) — not judged" ;;
		*) inv "cannot tell the node's network/update shape: [$o]" ;;
	esac
	return 1
}
# ---- host lock (one dv run against 04 at a time; the same lock as chain1) ---------------------------------------------
pr_lock(){
	if mkdir "$LOCKD" 2>/dev/null; then echo "$$ $(date +%s) $PR_UNIT $RUN" > "$LOCKD/owner"; return 0; fi
	local o p t a; o=$(cat "$LOCKD/owner" 2>/dev/null); set -- $o; p=${1:-?}; t=${2:-0}; a=$(( $(date +%s) - t ))
	if [ "$p" != "?" ] && ! kill -0 "$p" 2>/dev/null; then
		echo "FAIL another dv run holds $LOCKD [$o], age ${a}s — its pid $p is NOT alive: a stale lock (host crash / TaskStop). Check no harness runs, then: rm -rf '$LOCKD'"
	else echo "FAIL another dv run holds $LOCKD [${o:-no owner file}], age ${a}s"; fi
	exit 1
}
pr_unlock(){ rm -f "$LOCKD/owner"; rmdir "$LOCKD" 2>/dev/null; return 0; }

# ---- staging + lease ------------------------------------------------------------------------------------------------
pr_stage(){
	local f o h
	o=$( { cat "$REPO/scripts/node/ble-lib-254.sh"; echo "scratch; d=\$BT/$RUN; [ -e \"\$d\" ] && { echo \"FAIL \$d exists\"; exit 1; }; mkdir -m 700 \"\$d\" && echo STAGED-DIR"; } | timeout 30 ssh $SSHO root@$NODE sh -s 2>&1 | tr -d '\r')
	grep -q STAGED-DIR <<< "$o" || { echo "FAIL could not create $PRD: $o"; return 1; }
	scp -q $SSHO "$REPO/scripts/node/ble-lib-254.sh" "$REPO/scripts/node/prov-lease-254.sh" "$REPO/scripts/node/prov-wbox-254.sh" "$REPO/scripts/node/prov-undo-lib-254.sh" "$REPO/scripts/node/prov-ethsim-254.sh" "$REPO/scripts/node/ud9-watch-254.sh" root@$NODE:$PRD/ || { echo "FAIL scp of the node scripts"; return 1; }
	q "chmod 700 $PRD/*"; o=$(pl stage-check) || { echo "$o"; return 1; }
	for f in ble-lib-254.sh prov-lease-254.sh prov-wbox-254.sh prov-undo-lib-254.sh prov-ethsim-254.sh ud9-watch-254.sh; do
		h=$(sha256sum < "$REPO/scripts/node/$f" | cut -c1-64)
		grep -q "^$h  $f\$" <<< "$o" || { echo "FAIL $f on the node differs from the host copy"; return 1; }
	done
	return 0
}
# pr_acquire <secs>: stage (this boot) + lease; the host keeps the run's deadline (budget) across reboots
pr_acquire(){
	local o; o=$(pr_stage) || { echo "$o"; return 1; }
	o=$(pl acquire "$1"); grep -q '^LEASE ' <<< "$o" || { echo "FAIL lease: $o"; return 1; }
	say "$o"
	# what an earlier run left in its undo journal (a reboot mid-arm, the host gone): replayed in host mode under THIS
	# lease (254-h4 §5.7); anything still left after that is a FAIL of the preconditions. THIS run's own lines are not
	# an earlier run's: `undo-replay` skips RUN_ID (scripts/node/prov-lease-254.sh:107) and this run finishes them itself
	# (undo-done inline, or its pr_end / undo). A re-acquire after one of this run's own reboots (pr_find after an
	# apply, with the journalled rm-hold of prov-update-254's ud_hold still todo until ud_land) must not count them
	# (device run 2026-11-23 ud36c trial: "undo still left after the replay: UNDO-PENDING <this run> 1 todo - rm-hold").
	o=$(pr_undo_others)
	if [ -n "$o" ]; then
		say "undo left by an earlier run: $(echo $o)"; o=$(QT=1260 pl undo-replay); say "$(echo $o)"
		o=$(pr_undo_others); [ -z "$o" ] || { echo "FAIL undo still left after the replay: $(echo $o)"; return 1; }
	fi
	o=$(pl undo-pending | grep "^UNDO-PENDING $RUN "); [ -z "$o" ] || say "this run's own undo lines (finished by this run): $(echo $o)"
	return 0
}
# pr_undo_others: the pending undo lines of every run but this one ("UNDO-PENDING <run> <id> todo <bind> <action…>")
pr_undo_others(){ pl undo-pending | grep -v "^UNDO-PENDING $RUN "; }
pr_lease_renew(){	# <+secs>: lease and deadman now + secs; the run deadline moves too
	local s=${1#+} o; o=$(pl renew "$s"); grep -q '^ARMED' <<< "$o" || { no "lease renew +$s: $o"; return 1; }
	PR_DEADLINE=$(( $(mono) + s )); return 0
}

# ---- finding the node after a reboot ----------------------------------------------------------------------------------
# pr_find [<secs>] [<exclude-boot8>]: the node at $NODE with our MAC, uptime >= 60 s and steady (3 reads, same boot);
# then re-stage and re-acquire the lease with the remaining budget (>= 600 s). Sets PR_STATE.
pr_find(){
	local max=${1:-900} ex=${2:-none} t0 k=0 p="" o b u rem
	t0=$(mono); PR_STATE=""
	while [ $(( $(mono) - t0 )) -lt "$max" ]; do
		o=$(timeout 30 ssh $SSHO root@$NODE "$ST" 2>/dev/null | tr -d '\r')
		b=$(field "$o" boot); u=$(field "$o" up)
		if [ -n "$o" ] && [ "$(field "$o" mac)" = "$MAC" ] && [ "$b" != "$ex" ] && [ "${u:-0}" -ge 60 ] 2>/dev/null && { [ $k = 0 ] || [ "$b" = "$p" ]; }; then
			k=$((k + 1)); p=$b; [ $k -ge 3 ] && { PR_STATE=$o; break; }
		else k=0; fi
		sleep 5
	done
	[ -n "$PR_STATE" ] || { say "node not found steady at $NODE within ${max}s"; return 1; }
	rem=$(( PR_DEADLINE - $(mono) )); [ "$rem" -lt 600 ] && rem=600
	pr_acquire "$rem" || return 1
	PR_DEADLINE=$(( $(mono) + rem )); return 0
}

# ---- payloads -------------------------------------------------------------------------------------------------------
# pr_payload <version>: PAYF (host path), PSHA, PSTAMP (etc/batman-build read from the payload's own root.squashfs, in
# WSL: unsquashfs needs a seekable file, F44) — the payload must match its build dir's SHA256SUMS and say <version>
pr_payload(){
	local v=$1 d sums b
	d="$PR_OUT/$v/ekh-bcm2711"; sums=$d/SHA256SUMS
	PAYF=$d/batman-$v-ekh-bcm2711-ab-payload.tar.gz
	[ -f "$sums" ] && [ -f "$PAYF" ] || { echo "FAIL no payload / SHA256SUMS for $v in $d"; return 1; }
	PSHA=$(sha256sum < "$PAYF" | cut -c1-64)
	grep -q "^$PSHA  batman-$v-ekh-bcm2711-ab-payload\.tar\.gz\$" "$sums" || { echo "FAIL $PAYF does not match its SHA256SUMS"; return 1; }
	b=$PR_OUT_WSL/$v/ekh-bcm2711/batman-$v-ekh-bcm2711-ab-payload.tar.gz
	# the stamp is EXTRACTED and must be a regular file in a real etc/ (no -cat: a symlink is never followed; review r2 B-n4)
	PSTAMP=$(wsl_ bash "$REPO_WSL/scripts/dv/wsl-rootfs.sh" stamp "$b" | tr -d '\r') \
		&& [ -n "$PSTAMP" ] || { echo "FAIL cannot read etc/batman-build (a regular file) from $v's root.squashfs"; return 1; }
	[ "$(sed -n 's/^BATMAN_VERSION=//p' <<< "$PSTAMP")" = "$v" ] || { echo "FAIL $v's rootfs says BATMAN_VERSION=$(sed -n 's/^BATMAN_VERSION=//p' <<< "$PSTAMP")"; return 1; }
	return 0
}
# pr_rootfs_cat <version> <path>: one file of the payload's rootfs on stdout (WSL)
pr_rootfs_cat(){ wsl_ bash "$REPO_WSL/scripts/dv/wsl-rootfs.sh" cat "$PR_OUT_WSL/$1/ekh-bcm2711/batman-$1-ekh-bcm2711-ab-payload.tar.gz" "$2"; }
# pr_wbox_checks <version>: a -wbox payload is pushed only when it carries the product gate, its own witness, and the
# protected set (the slot decision code) byte-equal to the normal build of the same rc (254-h23 §19.3, §22.4)
PROTSET=$(grep -v '^#' "$REPO/scripts/lib/protected-set.txt" | tr '\n' ' ')   # the one list (review A-m7)
[ -n "${PROTSET// /}" ] || { echo "FAIL no protected set in $REPO/scripts/lib/protected-set.txt (the guards would check nothing)"; exit 2; }
pr_wbox_checks(){
	local v=$1 name base f a b c wit files n=0 sv
	# the product's rule (batman-slot wbox_stamp): BATMAN_WBOX=<x> OR a version naming .wbox- is a wbox image; the two
	# must agree here, or the payload is refused (review r2 A-m4 / B-n4)
	name=$(sed -n 's/^BATMAN_WBOX=//p' <<< "$PSTAMP"); sv=$(sed -n 's/^BATMAN_VERSION=//p' <<< "$PSTAMP")
	case "$sv" in *.wbox-*) [ -n "$name" ] && [ "${sv##*.wbox-}" = "$name" ] || { echo "FAIL $v: version names wbox variant ${sv##*.wbox-} but BATMAN_WBOX=[$name]"; return 1; } ;;
		*) [ -z "$name" ] || { echo "FAIL $v: BATMAN_WBOX=$name but the version does not name it"; return 1; }; return 0 ;; esac
	case "$name" in misc-*) echo "FAIL $v is a misc-* variant (dry-run only, never installed; §19.3)"; return 1 ;; esac
	pr_rootfs_cat "$v" usr/sbin/batman-slot | grep -q 'holds a -wbox test image' || { echo "FAIL pre-gate image: $v's batman-slot has no wbox gate"; return 1; }
	base=${v%.wbox-$name}; [ "$base" != "$v" ] || { echo "FAIL $v does not end in .wbox-$name"; return 1; }
	# the normal build of the same rc: the same version without the wbox suffix (with or without .dirty)
	b=""; for c in "$base" "${base%.dirty}"; do [ -f "$PR_OUT/$c/ekh-bcm2711/SHA256SUMS" ] && { b=$c; break; }; done
	[ -n "$b" ] || { echo "FAIL no normal build $base next to $v (protected-set comparison)"; return 1; }
	for f in $PROTSET; do
		# each side read in full and non-empty first: two failed reads hash equal (e3b0c442…) — never a pass (r2 A-m3)
		a=$(set -o pipefail; pr_rootfs_cat "$v" "$f" | sha256sum | cut -c1-64) && c=$(set -o pipefail; pr_rootfs_cat "$b" "$f" | sha256sum | cut -c1-64) \
			|| { echo "FAIL $v / $b: cannot read the protected $f"; return 1; }
		case "$a$c" in *e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855*) echo "FAIL $v / $b: the protected $f is empty or missing"; return 1 ;; esac
		[ "$a" = "$c" ] || { echo "FAIL $v: protected $f differs from the normal build $b"; return 1; }
	done
	if [ "$name" != test ]; then
		wit=$(sed -n 's/^# wbox-witness: //p' "$REPO/tests/wbox/$name.patch" | head -1)
		# where each patched file lands in the rootfs: batman-provision's files/ mirrors the rootfs; any other package's
		# files/X goes where the patch's own `$(INSTALL_*) ./files/X $(1)/<dest>` line puts it (helper-exit1 installs
		# files/wbox-helper-exit1.sh as /usr/bin/batman-provhelper — M6 2026-10-29 searched the wrong path); the helper's
		# Go source -> the helper binary. A patched file with no known destination = FAIL (never search the wrong place).
		files=$(sed -n 's#^+++ b/feed/batman-provision/files/##p' "$REPO/tests/wbox/$name.patch")
		for x in $(sed -n 's#^+++ b/feed/\([^/]*\)/files/\(.*\)$#\1:\2#p' "$REPO/tests/wbox/$name.patch" | grep -v '^batman-provision:'); do
			d=$(sed -n "s#^+.*\$(INSTALL_[A-Z]*) \./files/${x#*:} \$(1)/\([^ ]*\).*#\1#p" "$REPO/tests/wbox/$name.patch" | head -1)
			[ -n "$d" ] || { echo "FAIL $v: no install line in $name.patch for feed/${x%%:*}/files/${x#*:} — cannot tell where its witness lands"; return 1; }
			files="$files $d"
		done
		grep -q '^+++ b/feed/batman-prov/src/' "$REPO/tests/wbox/$name.patch" && files="$files usr/bin/batman-provhelper"
		for f in $files; do n=$(( n + $(pr_rootfs_cat "$v" "$f" 2>/dev/null | grep -ac -- "$wit") )); done
		[ "$n" -ge 1 ] || { echo "FAIL $v: witness $wit not found in its rootfs ($files)"; return 1; }
	fi
	PR_WBOX_VER=$v
	echo "wbox $name: gate present, protected set == $b, witness ok"; return 0
}

# ---- OTA into the other slot ----------------------------------------------------------------------------------------
# ---- §23.6 runtime tamper guard of a trial ---------------------------------------------------------------------------
# the protected set = scripts/lint-wbox.sh PROT: what decides the default slot. In a trial none of it may sit in the
# overlay upper (a uci-defaults / init mutant running as root at first boot could rewrite the gate there), and
# /boot/autoboot.txt may only change by batman-slot itself (back_to_a's rollback) — its mtime is taken at landing.
PROT_NODE=$(grep -v '^#' "$REPO/scripts/lib/protected-set.txt" | tr '\n' ' ')   # the one list (review A-m7)
PR_AB_MT=""
pr_trial_guard(){
	local o b
	o=$(qr "for x in $PROT_NODE; do [ -e /overlay/upper/\$x ] && echo UPPER \$x; done; echo MT=\$(date -r /boot/autoboot.txt +%s)")
	b=$(grep '^UPPER ' <<< "$o" | cut -d' ' -f2 | tr '\n' ' '); PR_AB_MT=$(sed -n 's/^MT=//p' <<< "$o")
	if [ -z "$b" ]; then ok "trial: no protected path in /overlay/upper"; else no "trial: protected path(s) in /overlay/upper: $b"; fi
	case "$PR_AB_MT" in ''|*[!0-9]*) no "trial: /boot/autoboot.txt mtime unreadable [$PR_AB_MT]"; PR_AB_MT="" ;; esac
}
# What it is (review A-m11 / B-m6): a guard against mistakes and simple mutants — the upper is sampled at landing and
# again here, autoboot.txt by mtime only (a deliberate `touch -d` defeats it); not a tamper-proof monitor.
# Deadline-revert trials never reach back_to_a, so pr_trial_guard_end never ran for them (§23.9 audit, item 14). The
# waiting loops call pr_trial_guard_tick <trial boot8> on every round: in ONE ssh it reads the autoboot.txt mtime and the
# protected paths in the upper FIRST, then whether this boot logged TRIAL-REVERTED. autocommit logs that line before its
# batman-slot rollback writes autoboot.txt (batman-autocommit:238-239), so a sample taken while it is absent was read
# before the revert's own write; only such samples count. pr_trial_guard_close judges the last one (none = INVALID).
pr_trial_guard_tick(){
	local o
	[ -n "$PR_AB_MT" ] || return 0
	o=$(timeout 30 ssh $SSHO root@$NODE "m=\$(date -r /boot/autoboot.txt +%s); u=\$(for x in $PROT_NODE; do [ -e /overlay/upper/\$x ] && echo \$x; done | tr '\n' ' '); r=\$(logread | grep -c 'TRIAL-REVERTED'); echo \"BOOT=\$(cut -c1-8 /proc/sys/kernel/random/boot_id) MT=\$m REV=\$r UP=\$u\"" 2>/dev/null | tr -d '\r')
	case "$o" in "BOOT=$1 "*" REV=0 "*) PR_TG_LAST=$o ;; esac
	return 0
}
pr_trial_guard_close(){
	local m u
	[ -n "$PR_AB_MT" ] || return 0
	if [ -z "${PR_TG_LAST:-}" ]; then inv "trial guard: no sample of the trial before its revert (end-of-trial check not made)"; PR_AB_MT=""; return 0; fi
	m=$(sed -n 's/.* MT=\([0-9]*\) .*/\1/p' <<< "$PR_TG_LAST"); u=${PR_TG_LAST#* UP=}
	if [ -z "$u" ]; then ok "trial: no protected path in /overlay/upper at the last sample before the revert"; else no "trial: protected path(s) in /overlay/upper before the revert: $u"; fi
	if [ "$m" = "$PR_AB_MT" ]; then ok "trial: /boot/autoboot.txt unchanged up to the last sample before the revert"; else no "trial: /boot/autoboot.txt changed during the trial ($PR_AB_MT -> $m) — not by batman-slot"; fi
	PR_AB_MT=""; PR_TG_LAST=""
}
pr_trial_guard_end(){	# in the trial, before batman-slot's own rollback writes autoboot.txt
	local m b
	b=$(qr "for x in $PROT_NODE; do [ -e /overlay/upper/\$x ] && echo \$x; done" | tr '\n' ' ')
	[ -z "$b" ] || no "trial: protected path(s) in /overlay/upper at the end of the trial: $b"
	[ -n "$PR_AB_MT" ] || return 0
	m=$(qr 'date -r /boot/autoboot.txt +%s')
	if [ "$m" = "$PR_AB_MT" ]; then ok "trial: /boot/autoboot.txt unchanged during the trial"; else no "trial: /boot/autoboot.txt changed during the trial ($PR_AB_MT -> $m) — not by batman-slot"; fi
	PR_AB_MT=""
}
pr_ota_b(){	# <payload-version> <target-slot> [nohold]
	local v=$1 tgt=$2 hold=1 try o s b0 hv
	shift 2; for o in "$@"; do case "$o" in
		nohold) [ "$PR_UNIT" = prov-wbox-nocommit-254 ] || { no "nohold is only for prov-wbox-nocommit-254"; return 1; }; hold=0 ;;
		*) no "pr_ota_b: bad option $o"; return 1 ;; esac; done
	o=$(pr_payload "$v") || { no "payload $v: $o"; return 1; }
	pr_payload "$v" >/dev/null
	o=$(pr_wbox_checks "$v") || { no "$o"; return 1; }; [ -n "$o" ] && { say "$o"; PR_WBOX_VER=$v; }
	hv=$(sed -n 's/^BATMAN_VERSION=//p' <<< "$PSTAMP")
	for try in 1 2; do
		s=$(qr "$ST"); say "before OTA ($v -> $tgt, try $try): $s"
		[ "$(field "$s" slot)" != "$tgt" ] && [ "$(field "$s" trial_rc)" = 1 ] || { no "OTA precondition: committed on the other slot ($s)"; return 1; }
		[ "$(q "df -k /opt/batdata | awk 'NR==2 {print \$4}'")" -gt 400000 ] 2>/dev/null || { no "p6 has < 400 MB free for the payload"; return 1; }
		scp -q $SSHO "$PAYF" root@$NODE:$PR_PAY.part && q "mv $PR_PAY.part $PR_PAY" || { no "payload upload"; return 1; }
		[ "$(qr "sha256sum < $PR_PAY | cut -c1-64")" = "$PSHA" ] || { no "payload sha on the node"; return 1; }
		if [ $hold = 1 ]; then
			q "printf '%s\n' '$hv' > $HOLDF; sync"
			[ "$(qr "cat $HOLDF")" = "$hv" ] || { no "hold flag read-back"; return 1; }
		fi
		PR_WROTE_B=1; b0=$(field "$s" boot)
		q "setsid sh -c 'sysupgrade -n $PR_PAY >/opt/batdata/dv-prov-sysup.log 2>&1' </dev/null >/dev/null 2>&1 &"
		say "sysupgrade -n sent ($hv, hold=$hold)"
		pr_find 900 "$b0" || { pr_needs_person "no node after the OTA reboot"; return 1; }
		pr_lease_renew +900 || return 1
		s=$PR_STATE; say "landed: $s"; PR_LAND_BOOT=$(field "$s" boot)   # the trial a later guarded release is bound to
		if [ "$(field "$s" slot)" = "$tgt" ] && [ "$(field "$s" ver)" = "$hv" ] && [ "$(field "$s" trial_rc)" = 0 ] && [ "$(field "$s" dt_try)" = 00000001 ]; then
			[ $hold = 0 ] && { ok "landed in the $tgt trial of $hv (no hold: prov-wbox-nocommit-254)"; pr_trial_guard; return 0; }
			o=$(qr '. /usr/lib/batman/rundir.sh; echo "disc=$([ -e $RUNDIR/autocommit.hold-discarded ] && echo 1 || echo 0) dlog=$(grep -c "HOLD-COMMIT-DISCARDED boot=$(cut -c1-8 /proc/sys/kernel/random/boot_id)" /opt/batdata/log/autocommit.log 2>/dev/null)"')
			if [ "$o" = "disc=0 dlog=0" ]; then
				[ "$(field "$s" held)" = 1 ] && [ "$(field "$s" hold)" = "[]" ] || { no "hold not effective in the trial ($s)"; back_to_a; return 1; }
				ok "landed in the $tgt trial of $hv, hold effective"; pr_trial_guard; return 0
			fi
			no "HOLD-COMMIT-DISCARDED ($o)"
			if [ "$(qr 'batman-slot is-trial >/dev/null 2>&1; echo $?')" = 0 ]; then back_to_a; else pr_needs_person "the $tgt slot was committed after a discarded hold — run: batman-slot rollback; batman-slot reboot committed"; fi
			return 1
		fi
		say "missed landing (want slot=$tgt ver=$hv trial) — disarm, clear the hold"
		q "$DISARM; rm -f $HOLDF; sync" | sed 's/^/    /'
		[ "$(field "$s" trial_rc)" = 0 ] && back_to_a
	done
	pr_needs_person "OTA to $tgt missed its landing twice"; return 1
}
# back_to_a: from a B trial (or B committed) to A committed
back_to_a(){
	local s b0 o; s=$(qr "$ST"); b0=$(field "$s" boot)
	case "$(field "$s" slot)" in B) ;; A) say "back_to_a: already on A"; PR_STATE=$s; PR_AB_MT=""; return 0 ;;
		*) say "back_to_a: state unreadable [$s]"; return 1 ;; esac   # round 6 A-MINOR-4: no answer is not "on A"
	pr_trial_guard_end
	o=$(q "$(rb_guarded "$b0" B any prov-dv-254)")   # guarded on the node: this boot, still on B
	say "back_to_a: ${o:-no answer}"; [ "$o" = SENT ] || return 1
	pr_find 900 "$b0" || return 1
	[ "$(field "$PR_STATE" slot)" = A ] && [ "$(field "$PR_STATE" trial_rc)" = 1 ] || { say "back_to_a: not A committed: $PR_STATE"; return 1; }
	return 0
}
# pr_wait_held [max-uptime]: the trial reports HELD (healthy, held for operator acceptance)
pr_wait_held(){ local max=${1:-480} u t0; t0=$(mono)
	while :; do
		qr 'logread | grep -q "is healthy and HELD"' && return 0
		u=$(qr 'cut -d. -f1 /proc/uptime'); [ "${u:-0}" -ge "$max" ] 2>/dev/null && return 1
		# review A-M5: an unreachable node never reports an uptime — bound by the host clock as well
		[ $(( $(mono) - t0 )) -gt $(( max + 600 )) ] && { echo "pr_wait_held: no HELD and no node answer within $(( max + 600 ))s (host clock)" >&2; return 1; }
		sleep 10
	done; }
# pr_wait_reverted: (REVERT units) TRIAL-REVERTED; budget = the trial's deadline + DEFER_MAX 600 + 120 s (F42); HELD
# instead = the mutant had no effect; a hard reboot without TRIAL-REVERTED (trial panic) = INVALID, not "no effect"
# PR_HELD_OK=1 (prov-update-254's UD2 only: a HELD trial left to its deadline, 254-v16-ud §1.4): HELD is the expected
# state, not "no effect" — the wait is for the boot to change, then TRIAL-REVERTED of that boot on A (device run
# 2026-11-23 ud36d: the HELD line pr_wait_held had seen FAILed the first poll, 4 s after the wait began).
pr_wait_reverted(){
	local dl b0 t0 o s dfl=""
	dl=$(qr '. /usr/lib/batman/rundir.sh; cat $RUNDIR/autocommit.deadline 2>/dev/null'); b0=$(field "$(qr "$ST")" boot)
	case "$dl" in ''|*[!0-9]*) no "no autocommit deadline in the trial"; return 1 ;; esac
	t0=$(mono); say "waiting for TRIAL-REVERTED (deadline uptime ${dl}s + 600 + 120)"
	while :; do
		# logread is this boot's ring; the boot id comes with it and a line of another boot is not this trial's (§23.9)
		o=$(timeout 30 ssh $SSHO root@$NODE 'echo "BOOT=$(cut -c1-8 /proc/sys/kernel/random/boot_id)"; logread | grep -E "is healthy and HELD|revert deferred:" | tail -2' 2>/dev/null | tr -d '\r')
		case "$o" in "BOOT=$b0"*) o=$(tail -n +2 <<< "$o") ;; *) o="" ;; esac
		[ "${PR_HELD_OK:-0}" = 1 ] || { grep -q "is healthy and HELD" <<< "$o" && { no "the trial is HELD — the mutant had no effect"; back_to_a; return 1; }; }
		if grep -q "revert deferred:" <<< "$o" && [ "$o" != "${dfl:-}" ]; then dfl=$o; pr_lease_renew +600 || return 1; fi   # once per new deferred line (review A-m3)
		pr_trial_guard_tick "$b0"
		s=$(timeout 30 ssh $SSHO root@$NODE "$ST" 2>/dev/null | tr -d '\r')
		[ -n "$s" ] && [ "$(field "$s" boot)" != "$b0" ] && break
		# PR_WAIT_HOOK (prov-update-254's UD2: rolling leak steps): runs only while the trial boot is unchanged
		[ -n "${PR_WAIT_HOOK:-}" ] && [ -n "$s" ] && "$PR_WAIT_HOOK"
		[ $(( $(mono) - t0 )) -gt $(( dl + 600 + 120 + 300 )) ] && { no "no revert within the budget"; return 1; }
		sleep 10
	done
	pr_trial_guard_close
	pr_find 900 "$b0" || return 1
	# only THIS trial boot's line counts (§23.9 boot8): an older revert in the log is not this trial's
	PR_REVERT_LINE=$(qr "grep 'TRIAL-REVERTED boot=$b0 ' /opt/batdata/log/autocommit.log | tail -1")
	o=$(qr 'tail -3 /opt/batdata/log/boot-reasons.log')
	if [ -n "$PR_REVERT_LINE" ] && [ "$(field "$PR_STATE" slot)" = A ]; then
		ok "TRIAL-REVERTED of trial boot $b0, back on A: $PR_REVERT_LINE"
		# §19.3: an expected revert must not be the wbox gate's (that means the hold was not written / was DISCARDED)
		case "$PR_REVERT_LINE" in *"wbox test image"*) no "the revert reason is the wbox gate's ($PR_REVERT_LINE) — the hold was not written or was DISCARDED"; return 1 ;; esac
		return 0
	fi
	grep -qiE 'panic|watchdog' <<< "$o" && { inv "trial panic (hard reboot, no TRIAL-REVERTED of boot $b0): $o"; return 1; }
	no "no TRIAL-REVERTED of trial boot $b0 ($(qr "grep 'TRIAL-REVERTED' /opt/batdata/log/autocommit.log | tail -1"); $o)"; return 1
}

# ---- restore ----------------------------------------------------------------------------------------------------------
# pr_compare <tag>: manifest + compare against the snapshot (joinwatch stopped meanwhile: p5 is not rw-mounted under the
# manifest); PR_CMP = the compare output; rc 0 = diffs=0
pr_compare(){
	local o="" i
	q "mkdir -p -m 0700 /tmp/run/batman-dv"; scp -q $SSHO "$REPO/tests/prov-p1/overlay-allow.txt" root@$NODE:/tmp/run/batman-dv/overlay-allow.txt
	q "/etc/init.d/joinwatch stop >/dev/null 2>&1"
	for i in 1 2 3; do nb manifest "$RUN" "$1" >/dev/null; o=$(nb compare "$RUN" "$1"); grep -q "p5 unreadable" <<< "$o" || break; sleep 10; done
	q "/etc/init.d/joinwatch start >/dev/null 2>&1"; PR_CMP=$o
	grep -q "diffs=0" <<< "$o"
}
# pr_restore_cycle [skip]: p5 + overlay back (PROV_BASE_SKIP=<skip> for a negative control), reboot committed, find;
# PR_RCYCLE_OUT = the restore output. rc 1 = a step failed (not the compare: the caller judges that)
pr_restore_cycle(){
	local o s b0 skip=${1:-}
	# a trial, or B committed (#254 v1.6 g4 PR B §4.2: prov-update-254's UD1 commits B; back_to_a handles B committed)
	s=$(qr "$ST"); if [ "$(field "$s" trial_rc)" = 0 ] || [ "$(field "$s" slot)" = B ]; then back_to_a || { pr_needs_person "restore: cannot leave the trial / slot B"; return 1; }; s=$PR_STATE; fi
	[ "$(field "$s" slot)" = A ] && [ "$(field "$s" trial_rc)" = 1 ] || { pr_needs_person "restore: not on A committed ($s)"; return 1; }
	pr_lease_renew +1800 || return 1
	pl restoring set >/dev/null
	o=$(pw unbind-all); say "unbind: $(echo $o)"
	q "rm -f $HOLDF $PR_PAY; rm -rf /tmp/run/batman-prov-test"
	o=$(PB_ENV=${skip:+PROV_BASE_SKIP=$skip} nb p5-restore "$RUN"); PR_RCYCLE_OUT=$o; grep -E '^(P5-|FAIL)' <<< "$o" | while IFS= read -r l; do say "p5-restore: $l"; done; grep -qE '^(P5-|FAIL)' <<< "$o" || say "p5-restore: $(echo "$o" | tail -1)"; grep -q "^P5-RESTORED $RUN " <<< "$o" || { no "p5 restore"; return 1; }
	o=$(PB_ENV=${skip:+PROV_BASE_SKIP=$skip} nb overlay-restore "$RUN"); PR_RCYCLE_OUT="$PR_RCYCLE_OUT
$o"; echo "$o" | grep -E "EXTRA-|OVERLAY|SKIP" | tail -10 | sed 's/^/    /'
	grep -q "^OVERLAY-RESTORED $RUN" <<< "$o" || { no "overlay restore"; return 1; }
	# review A-M1: a kept directory must leave the merged view exactly as /rom has it, before the reboot (the 04 repro had
	# /usr/bin at 0 of 191 entries after the old removal)
	for d in $(sed -n 's/^EXTRA-DIR-KEPT //p' <<< "$o"); do
		v=$(qr "[ \"\$(ls -A /$d)\" = \"\$(ls -A /rom/$d)\" ] && echo same || echo differs")
		[ "$v" = same ] && ok "restore: kept dir /$d lists as /rom (before the reboot)" || no "restore: kept dir /$d lists differently from /rom [$v] before the reboot"
	done
	# guarded (group 4 §4.2 row 4): p5 and the overlay are already restored, so a refusal is a person's (fail-closed)
	b0=$(field "$s" boot); o=$(q "$(reboot_guarded "$b0" A 1 prov-dv-254)")
	[ "$o" = SENT ] || { pr_needs_person "restore: reboot refused [${o:-no answer}] — p5 and the overlay are restored, the node is not rebooted"; return 1; }
	pr_find 900 "$b0" || { pr_needs_person "restore: no node after the reboot"; return 1; }
	return 0
}
pr_restore(){
	local d
	PR_RESTORING=1
	pr_restore_cycle || return 1
	pr_compare after; echo "$PR_CMP" | tail -20 | sed 's/^/    /'
	# a unit that wrote B: slot B still holds what the unit put there until pr_brewrite (after this restore), so the
	# protB line of the identity may differ here — only that line; pr_brewrite then asserts slot-B.protected = V
	# (prov-legacy-upgrade-254 run 1, 2026-10-28: diffs=2, both the protB line)
	d=$(grep '^DIFF ' <<< "$PR_CMP"); [ "$PR_WROTE_B" = 1 ] && d=$(grep -vE '^DIFF identity [-+] protB=' <<< "$d")
	[ -z "$d" ] || { no "S0 not restored — snapshot and dirty flag kept"; return 1; }
	[ "$PR_WROTE_B" = 1 ] && grep -q '^DIFF identity' <<< "$PR_CMP" && say "only slot-B.protected differs (B is rewritten next)"
	ok "S0 restored (p5 / overlay / uci / identity / p6 state)"; PR_RESTORING=0
	# a restore in the MIDDLE of a unit (it goes on with a second claim: prov-netjoin's negative control, 2026-11-06
	# "claim.verify code=3" on the restored member): legacy again; the unit's last restore (pr_end / pr_abort) is not
	[ "${PR_FINAL:-0}" = 1 ] || [ "${PR_BASE:-legacy}" != legacy ] || pr_make_legacy || return 1
	return 0
}
pr_brewrite(){
	local s
	say "B back to V ($PR_V)"
	pr_ota_b "$PR_V" B || return 1
	if pr_wait_held 480; then ok "B trial of V HELD"; else no "B trial of V not HELD by uptime 480 s"; back_to_a; return 1; fi
	back_to_a || return 1
	s=$(qr "$ST"); [ "$(field "$s" protB)" = "[$PR_V]" ] && ok "slot-B.protected = V" || { no "slot-B.protected after the rewrite: $s"; return 1; }
	q "rm -f $PR_PAY"; return 0
}

# ---- needs-person / abort / end -------------------------------------------------------------------------------------
pr_needs_person(){
	local m="NEEDS-PERSON $PR_UNIT ($RUN): $* — snapshot /opt/batdata/dv-prov/$RUN and the dirty flag are kept on $NODE"
	echo "$m"; [ -n "${DV_DIR:-}" ] && echo "$m" >> "$DV_DIR/needs-person.txt"
	DNODE_BLOCKED=1; fails=$((fails + 1)); PR_PERSON=1; return 1
}
# the snapshot is finished only when the prov state is the one pr_begin found: a non-final pr_restore makes the node
# legacy again, and a unit ending on one left the bench legacy for every later unit (h5-prov 2026-11-07: prov-base,
# "base state: legacy already" in all 33 units after it)
pr_meta_state(){ qr "sed -n 's/.*state=\([a-z]*\).*/\1/p' /etc/batman-prov/prov.meta"; }
pr_s0_ok(){ case "$1" in legacy|unclaimed|claimed|member) return 0 ;; esac; return 1; }
# A refused finish keeps the snapshot and the dirty flag, and every later unit FAILs P9 on them: so each failure here is
# a NEEDS-PERSON (DNODE_BLOCKED), never a bare FAIL (review 2026-11-09 A-MAJOR-1 / B-MINOR-4). A wrong end state gets
# one more final restore first. An unreadable start state cannot be checked: a person (fail-closed).
pr_finish_snap(){ local o
	pr_s0_ok "${PR_S0_STATE:-}" || { pr_needs_person "the start prov state [${PR_S0_STATE:-}] was not read: the end state cannot be checked"; return 1; }
	# read like the start state: an unreadable read (ssh dropped) is not a wrong state and gets no restore (round 5
	# B-MINOR-7). One count per end state: a FAIL when a second restore sets it right, else one NEEDS-PERSON (a restore
	# that already handed the node to a person is not counted again).
	local a o1; for a in 1 2 3; do o=$(pr_meta_state); pr_s0_ok "$o" && break; sleep 5; done
	pr_s0_ok "$o" || { pr_needs_person "the end prov state is unreadable [$o]: not checked, nothing restored"; return 1; }
	if [ "$o" != "$PR_S0_STATE" ]; then
		o1=$o; say "prov state [$o] at the end, S0 was [$PR_S0_STATE] — one more final restore"
		if ! PR_FINAL=1 pr_restore; then [ "${PR_PERSON:-0}" = 1 ] || pr_needs_person "prov state [$o1] at the end, S0 was [$PR_S0_STATE]; the second restore failed"; return 1; fi
		o=$(pr_meta_state)
		[ "$o" = "$PR_S0_STATE" ] || { pr_needs_person "prov state [$o] at the end, S0 was [$PR_S0_STATE], also after a second restore"; return 1; }
		no "prov state was [$o1] at the end (S0 [$PR_S0_STATE]); a second restore set it right"
	fi
	o=$(nb finish "$RUN"); say "$(echo "$o" | tail -1)"
	grep -q "^FINISHED $RUN" <<< "$o" || { pr_needs_person "finish refused: $(echo "$o" | tail -1)"; return 1; }
	PR_SNAPPED=0
}
pr_release(){
	local o
	# a person takes over (NEEDS-PERSON): no radio / provd / helper restore (review B-M3: a second writer on a
	# half-restored node); what is left is printed read-only, and the lease goes.
	# The harness's own binds go either way: a bind over /sbin/ujail would block every jailed daemon for the person, and no
	# restore resource is a harness bind (round-2 B m2)
	o=$(pw unbind-all 2>/dev/null); grep -q 'UNBIND-ALL ok' <<< "$o" || no "unbind-all after the run: $(echo $o)"
	if [ "${PR_PERSON:-0}" = 1 ]; then
		say "left for the person (read-only): $(pl provd-check | tr '\n' ' ') $(pl state | tr '\n' ' ')"
	else
		# the run's undo journal, host mode (254-h4 §5.7): the lease covers the worst case first; a lease that is already
		# gone leaves it to the deadman (its log: dv-undo-<run>.log)
		if o=$(pl renew "${PR_UNDO_BUDGET:-1200}") && grep -q '^ARMED' <<< "$o"; then
			o=$(QT=$(( ${PR_UNDO_BUDGET:-1200} + 60 )) pl undo); grep -qx 'UNDO undo_run host end rc=0' <<< "$o" || no "undo: $(grep -E '^UNDO (FAIL|CRIT|NEEDS|left)' <<< "$o" | tr '
' '|')"
		else no "lease gone before the undo — the deadman takes over: $(echo $o)"; fi
		q "rm -rf /tmp/run/batman-prov-test $PCD; rm -f $PR_PAY"
		# an H3 judge arm cut off before its own restore (review A-M1 / B-M1): the same restore as the deadman's, here too
		o=$(pl radio-restore); grep -q '^RESTORED' <<< "$o" && no "radio state left changed by the run, restored: $(grep '^RESTORED' <<< "$o" | tr '\n' '|')"
		grep -q '^RADIO clean' <<< "$o" || no "radio state after the restore: $(echo $o)"
		o=$(pl provd-reset); case "$o" in *"PROVD ok"*|*"PROVD absent"*) say "$(echo "$o" | tail -1)" ;; *) no "provd after the run: $(echo $o)" ;; esac
	fi
	# #254 v1.6 g4 PR B (254-v16-ud §1.5-7): the UD9 watcher's p6 log is printed (UD9-* lines only: positions, sizes,
	# uptimes, device names) with its sha256 before it is removed, and no ud9-watch may be alive after the run
	o=$(qr "f=/opt/batdata/log/dv-ud9-$RUN.log; if [ -f \$f ]; then echo \"UD9LOG sha256=\$(sha256sum < \$f | cut -c1-64)\"; tr -s ' ' < \$f | grep -v '^ *\$' | sed 's/^/UD9LOG /'; rm -f \$f; fi; echo \"UD9W \$(ps w | grep -c '[u]d9-watch')\"")
	grep '^UD9LOG ' <<< "$o" | while IFS= read -r l; do say "p6 watcher log (removed): ${l#UD9LOG }"; done
	case "$(sed -n 's/^UD9W //p' <<< "$o")" in 0) ;; *) no "a ud9-watch is still alive after the run: $(sed -n 's/^UD9W //p' <<< "$o") process(es) — the UD-RECOVER block, step 0b2" ;; esac
	# a lease that is no longer ours expired mid-run, and the deadman restored the node behind the unit (review A-M2)
	o=$(pl release); grep -q RELEASED <<< "$o" && say "lease released" || no "lease release failed — it expired during the run? ($(echo $o))"
	# PR_DM_BASE: deadman lines an arm caused on purpose (the L83 arms set it after their own); only lines beyond it count,
	# so a deadman that fires later in the run (e.g. during the restore) is still a FAIL (round-2 review A)
	o=$(qr "grep -c 'run=$RUN prov deadman' /opt/batdata/log/ble-dm-254.log 2>/dev/null")
	[ "${o:-0}" -le "${PR_DM_BASE:-0}" ] || no "the prov deadman acted during the run ($o line(s) for run $RUN in ble-dm-254.log, ${PR_DM_BASE:-0} expected)"
	PR_BEGUN=0; pr_unlock
}
# pr_undo_first: the run's undo journal, host mode, BEFORE pr_restore (#254 v1.6 g4 PR B, 254-v16-ud §4.3): a journal
# action that fails is a FAIL before any "S0 restored" line; pr_release's own `pl undo` must then find nothing
pr_undo_first(){ local o
	if o=$(pl renew "${PR_UNDO_BUDGET:-1200}") && grep -q '^ARMED' <<< "$o"; then
		o=$(QT=$(( ${PR_UNDO_BUDGET:-1200} + 60 )) pl undo); grep -qx 'UNDO undo_run host end rc=0' <<< "$o" && return 0
		# a unit that placed an upper helper (pr_upper_helper: overlay /usr/bin/batman-provhelper, removed only by
		# pr_restore) runs that mutant until the restore, so the journal's seg1 "back to the release helper" cannot hold
		# before it (2026-11-29 wsl.37, powerloss-txn2-neg-b: every product verdict PASS, then this line). Accepted ONLY
		# when that is the sole failure AND the running helper is byte-for-byte the placed mutant; anything else FAILs.
		local f h
		f=$(grep -E '^UNDO (FAIL|CRIT|NEEDS|left)' <<< "$o")
		if [ -n "${PR_UPPER_SHA:-}" ] && [ "$(grep -c . <<< "$f")" = 1 ] && grep -qE '^UNDO FAIL seg1 helper \(pid [0-9]+\) is not the release helper$' <<< "$f"; then
			h=$(qr 'p=$(pidof batman-provhelper | awk "{print \$1}"); [ -n "$p" ] && sha256sum < /proc/$p/exe | cut -c1-64')
			[ "$h" = "$PR_UPPER_SHA" ] && { say "undo before the restore: the running helper is the placed upper mutant (${h:0:16}), removed by the restore — the only journal failure"; return 0; }
		fi
		no "undo before the restore: $(tr '\n' '|' <<< "$f")"; return 1
	fi
	no "lease gone before the undo — the deadman takes over: $(echo $o)"; return 1
}
# pr_ust_end: the unit's update.status at the start (PR_UST0, set by a unit after pr_pc_place) must be the end's: phase,
# reason and sha (254-v16-ud §4.1). Runs after the restore and the B rewrite; no PR_UST0 = nothing to compare.
pr_ust_end(){ local u
	[ -n "${PR_UST0:-}" ] || return 0
	pr_pc_place || { no "update.status at the end: provclient not placed"; return 1; }
	u=$(pr_pc h0.pem -- update-status "$H0" | grep '^RESULT update.status')
	if [ "$(pr_ust_key "$u")" = "$(pr_ust_key "$PR_UST0")" ]; then ok "update.status at the end = at the start ($(pr_ust_key "$u"))"
	else no "base state not restored: update.status [$u], at the start [$PR_UST0]"; return 1; fi
}
pr_ust_key(){ local c p r s; c=$(field "$1" code); p=$(field "$1" phase); r=$(field "$1" fail_reason); s=$(field "$1" sha); echo "code=${c:-?} phase=${p:-?} reason=${r:--} sha=${s:--}"; }
pr_abort(){
	no "ABORT: $*"
	if [ "$PR_SNAPPED" = 1 ]; then
		[ "${PR_PERSON:-0}" = 1 ] || pr_undo_first
		if PR_FINAL=1 pr_restore; then
			# a failed B rewrite keeps the snapshot and the dirty flag for the person (finish only when B is V again)
			if [ "$PR_WROTE_B" = 1 ] && ! pr_brewrite; then pr_needs_person "abort ($*): B rewrite failed"; pr_release; return 1; fi
			pr_ust_end
			pr_finish_snap
		else pr_needs_person "abort ($*): restore failed"; PR_BEGUN=0; pr_unlock; return 1; fi
	fi
	pr_release; return 1
}
pr_end(){	# [revert] [wrote-b]
	local revert=0 o s b
	for o in "$@"; do case "$o" in revert) revert=1 ;; wrote-b) PR_WROTE_B=1 ;; esac; done
	if [ $revert = 1 ]; then
		b=$(qr 'cat /opt/batdata/state/bad-slot 2>/dev/null'); say "bad-slot: [$b]"
		if [ "$b" = "slot=B version=$PR_WBOX_VER" ]; then q 'rm -f /opt/batdata/state/bad-slot; sync'; ok "bad-slot = the reverted wbox trial (removed)"
		else pr_needs_person "bad-slot [$b] is not slot=B version=$PR_WBOX_VER"; return 1; fi
	fi
	pr_undo_first
	PR_FINAL=1 pr_restore || { pr_needs_person "pr_end: restore failed"; return 1; }
	s=$(qr "$ST")
	if [ "$PR_WROTE_B" = 1 ] || [ "$(field "$s" protB)" != "[$PR_V]" ]; then pr_brewrite || { pr_needs_person "pr_end: B rewrite failed"; return 1; }
	else [ "$(qr "$PROTB_LS")" = "$PR_PROTB_LS" ] && ok "slot-B.protected = V, untouched" || no "slot-B.protected changed"; fi
	pr_ust_end
	pr_finish_snap || :   # it reports every failure itself (NEEDS-PERSON)
	if [ -n "${OWNER:-}" ]; then pr_keys_drop; [ "$(wsl_ bash -c "[ -e $WSLK ] && echo left" | tr -d '\r')" = left ] && no "run keys still in $WSLK" || ok "run keys removed"; fi
	pr_release
	pr_peer_after
}
PROTB_LS='ls -ln --full-time /opt/batdata/state/slot-B.protected 2>/dev/null || ls -ln /opt/batdata/state/slot-B.protected'
pr_peer_after(){	# 02: a neighbour of 04 again (180 s window) and not rebooted (in a run over 3600 s a joinwatch reboot = WARN)
	local t0 b; t0=$(mono)
	while [ $(( $(mono) - t0 )) -lt 180 ]; do nb02 && break; sleep 10; done
	nb02 && ok "02 ($PEERMAC) is a mesh neighbour of 04" || no "02 ($PEERMAC) not a neighbour of 04 within 180 s"
	b=$(qp 'cut -c1-8 /proc/sys/kernel/random/boot_id')
	if [ "$b" = "$PR_PEER_BOOT" ]; then ok "02 not rebooted"
	elif [ $(( $(mono) - PR_T0 )) -gt 3600 ] && [ "$(qp 'echo "$(batman-slot active) $(batman-slot is-trial >/dev/null 2>&1; echo $?)"')" = "A 1" ]; then echo "WARN $PR_UNIT: 02 rebooted during a run over 3600 s (joinwatch, F33) and is back on A committed"
	else no "02 rebooted (boot $PR_PEER_BOOT -> ${b:-unreachable})"; fi
}
# pr_wait_result <result file> <pid file> <first s> <max s> <cmdline word> — wait for a detached node job's "RESULT="
# line (254-h23 §23.2, review B-m1). Prints the RESULT line (rc 0); "" when the job is gone without one (rc 1); "ALIVE"
# when after <max> s it still runs or the node does not say (rc 2). "Alive" = the pid in <pid file> exists AND its
# cmdline contains <cmdline word> (a reused pid is not the job). Never kills it: the rollback arm may be between its
# rollback and its recovery, and a kill there strands [all] — a live arm is a person's call, and nothing else may write
# the slot state beside it (two writers; slot_lock).
pr_wait_result(){
	local f=$1 pf=$2 first=$3 max=$4 w=$5 t0 o a e; t0=$(mono)
	while :; do
		o=$(qr "grep '^RESULT=' $f 2>/dev/null"); [ -n "$o" ] && { echo "$o"; return 0; }
		e=$(( $(mono) - t0 ))
		if [ "$e" -ge "$first" ]; then
			a=$(qr "p=\$(cat $pf 2>/dev/null); [ -n \"\$p\" ] && kill -0 \"\$p\" 2>/dev/null && tr '\0' ' ' 2>/dev/null < /proc/\$p/cmdline | grep -q '$w' && echo alive || echo dead")
			if [ "$a" = dead ]; then	# it may have written the line just before it ended
				o=$(qr "grep '^RESULT=' $f 2>/dev/null"); [ -n "$o" ] && { echo "$o"; return 0; }
				echo ""; return 1
			fi
			[ "$e" -ge "$max" ] && { echo ALIVE; return 2; }
		fi
		sleep 5
	done
}
pr_result(){ say "RESULT fails=$fails invalid=$invalid notjudged=$notjudged"
	if [ "$fails" = 0 ] && [ "$invalid" = 0 ]; then echo "UNIT $PR_UNIT PASS"; return 0; fi
	[ "$fails" = 0 ] && { echo "UNIT $PR_UNIT INVALID"; return 2; }; echo "UNIT $PR_UNIT FAIL"; return 1; }

# ---- begin ------------------------------------------------------------------------------------------------------------
pr_p9(){	# the P9 subset of pr_begin: S0 slot condition, nothing left of an earlier run, 02 a neighbour
	local s o r=0
	s=$(qr "$ST"); say "04: $s"
	[ "$(field "$s" mac)" = "$MAC" ] || { echo "FAIL 04 not at $NODE (mac [$(field "$s" mac)])"; return 1; }
	[ "$(field "$s" slot)" = A ] && [ "$(field "$s" trial_rc)" = 1 ] || { echo "FAIL 04 not A committed"; r=1; }
	[ "$(field "$s" hold)" = "[]" ] && [ "$(field "$s" badslot)" = "[]" ] || { echo "FAIL hold flag / bad-slot present"; r=1; }
	case "$(field "$s" ver)$(field "$s" protA)" in *wbox*) echo "FAIL the committed slot carries a wbox image"; r=1 ;; esac
	case "$(field "$s" protB)" in *wbox*) echo "FAIL slot B carries a wbox image — restore it with pr_brewrite"; r=1 ;; esac
	o=$(qr 'echo "dirty=[$(cat /opt/batdata/state/dv-prov-dirty 2>/dev/null)] norm=[$(cat /opt/batdata/state/dv-prov-normalising 2>/dev/null)] binds=$(awk "index(\$4, \"/batman-dv/wbox/\")" /proc/self/mountinfo | wc -l) kpdir=$([ -e /tmp/run/batman-prov-test ] && echo 1 || echo 0) marker=$(/usr/bin/batman-provhelper --version 2>/dev/null | grep -c BATMAN_PROV_TEST_BUILD_7f3a) helper=$(pidof batman-provhelper >/dev/null && echo up || echo down) leases=[$(cat /tmp/run/batman-dv/bt/lease-prov /tmp/run/batman-dv/bt/lease 2>/dev/null | tr "\n" " ")] peers=$(batctl n 2>/dev/null | tail -n +3 | grep -c .) undo=$(cat /tmp/run/batman-dv/undo/*/journal /opt/batdata/state/dv-undo/*/journal 2>/dev/null | grep -c "^[0-9]* todo ")"')
	say "04: $o"
	# undo left by an earlier run (254-h4 §5.7): read-only here; pr_acquire replays it under the new lease and FAILs if
	# anything is still left after that
	case "$o" in *" undo=0"*) ;; *) say "NOTE undo actions left by an earlier run ($(field "$o" undo)): replayed after the lease is taken" ;; esac
	case "$o" in *"dirty=[] norm=[] binds=0 kpdir=0 marker=0 helper=up "*) ;; *) echo "FAIL leftovers of an earlier run / helper not up: $o"; r=1 ;; esac
	# an H3 judge arm cut off before its restore (review B-M1): SIGSTOPped helper, hci0 off, bondable on
	o=$( { cat "$REPO/scripts/node/ble-lib-254.sh"; echo 'radio_clean && echo RADIO-CLEAN'; } | timeout 60 ssh $SSHO root@$NODE sh -s 2>&1 | tr -d '\r')
	grep -qx RADIO-CLEAN <<< "$o" || { echo "FAIL radio / helper left changed by an earlier run (radio-restore needs a lease: RUN_ID=x sh <staged>/prov-lease-254.sh acquire 300, then radio-restore, then release): $(grep '^FAIL' <<< "$o" | tr '\n' '|')"; r=1; }
	nb02 || { echo "FAIL 02 ($PEERMAC) is not a mesh neighbour of 04 (neighbours: $(field "$o" peers))"; r=1; }
	# #254 v1.6 g4 PR B (254-v16-ud §1.5-7, §7.1): no UD9 watcher may be alive; a prov-update-254 run left mid-arm gets
	# the node P9's manual recovery block printed here, with @NODE@ = this unit's node
	o=$(qr 'ps w | grep -c "[u]d9-watch"'); [ "${o:-0}" = 0 ] || { echo "FAIL a ud9-watch is alive on 04 ($o): the UD-RECOVER block, step 0b2"; r=1; }
	case "$(qr 'cut -d" " -f1 /opt/batdata/state/dv-prov-dirty 2>/dev/null')" in pupdate254*)
		o=$( { echo ': P9;'; cat "$REPO/scripts/node/prov-p9-254.sh"; } | timeout 90 ssh $SSHO root@$NODE sh -s 2>&1 | tr -d '\r')
		case "$NODE" in *[!A-Za-z0-9.-]*) echo "NOTE UD-RECOVER block not printed: NODE [$NODE] is not a plain address" ;;
			*) sed -n '/^UD-RECOVER-BEGIN /,/^UD-RECOVER-END /p' <<< "$o" | sed "s/@NODE@/$NODE/g" ;; esac ;;
	esac
	return $r
}
# The 02 slot contract (254-v16-group4 §3.1 / §13.3 / §15). A unit that changes or needs 02's slot sets PR_USES_02=1
# BEFORE pr_begin; pr_begin then requires 02 A committed on V and FAILs before the lease otherwise. Any other unit gets
# a NOTE, except a 02 in a trial: that FAILs every unit (a later "02 rebooted" would be blamed on the unit).
# PR_02_ENFORCED=1 records that the contract held; as02 / restore02 / fleetchan part 1 refuse without it (pr_need_02).
pr_02_check(){
	local s sl tr v m="" u=${PR_USES_02:-0}
	PR_02_ENFORCED=0
	s=$(qp "$ST"); sl=$(field "$s" slot); tr=$(field "$s" trial_rc); v=$(field "$s" ver)
	say "02: ${s:-no answer}"
	[ "$tr" = 0 ] && { no "02 not settled (in a trial, slot ${sl:-?}): wait or check it by hand"; return 1; }
	case "$sl/$tr" in
	A/1|B/1)
		if [ "$v" != "$PR_V" ]; then m="02 runs ${v:-?}, not V ($PR_V): upgrade 02 to V: twice if it is on A now, once if it is on B, then it is on A"
		elif [ "$sl" = B ]; then m="02 on B committed on V: one more OTA of V to 02 lands it on A (the owner approves each OTA; procedure as Desktop/Batman/v16/g4/ota36.log)"; fi ;;
	*) m="02 not settled (unreachable or unreadable: slot=[$sl] trial_rc=[$tr]): wait or check it by hand" ;;
	esac
	if [ -z "$m" ]; then [ "$u" = 1 ] && PR_02_ENFORCED=1; say "02: A committed on V"; return 0; fi
	[ "$u" = 1 ] && { no "$m"; return 1; }
	echo "NOTE 02: $m (not enforced: this unit does not set PR_USES_02=1)"; return 0
}
pr_need_02(){	# <step>: a step on 02's slot runs only when pr_begin enforced the 02 contract
	[ "${PR_02_ENFORCED:-0}" = 1 ] && return 0
	no "$1 acts on 02's slot, but pr_begin did not enforce the 02 contract (set PR_USES_02=1 before pr_begin)"; return 1
}
# pr_begin <secs> [upper=<variant-file>:<sha>] [helper=<variant-file>:<sha>[:killpoint=<p>]]
pr_begin(){
	local secs=$1 o a; shift
	pr_lock; PR_T0=$(mono); PR_BEGUN=1
	trap 'pr_on_exit' EXIT; trap 'say "host interrupted"; exit 130' INT TERM
	o=$(pr_p9); echo "$o"; grep -q '^FAIL' <<< "$o" && { PR_BEGUN=0; pr_unlock; no "preconditions"; return 1; }
	PR_V=$(field "$(qr "$ST")" ver)
	# 02 is reached through 04: right after the previous unit's restore rebooted 04 the route can lag (2026-10-28 23:43:
	# 04 up 111 s, 02 up but unreachable for ~16 s, reachable a minute later) — up to 120 s before calling 02 unreachable
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12; do PR_PEER_BOOT=$(qp 'cut -c1-8 /proc/sys/kernel/random/boot_id'); [ -n "$PR_PEER_BOOT" ] && break; sleep 10; done
	PR_PROTB_LS=$(qr "$PROTB_LS")
	[ -n "$PR_PEER_BOOT" ] || { PR_BEGUN=0; pr_unlock; no "02 unreachable at $PEER"; return 1; }
	o=$(qp "cat /sys/class/net/wlh0/address"); [ "$o" = "$PEERMAC" ] || { PR_BEGUN=0; pr_unlock; no "02 wlh0 is [$o], not PEERMAC $PEERMAC: the neighbour checks would test the wrong node"; return 1; }
	pr_02_check || { PR_BEGUN=0; pr_unlock; return 1; }
	PR_DEADLINE=$(( $(mono) + secs )); o=$(pr_acquire "$secs") || { echo "$o"; PR_BEGUN=0; pr_unlock; no "lease"; return 1; }; echo "$o"
	q "mkdir -p -m 0700 /tmp/run/batman-dv"; scp -q $SSHO "$REPO/tests/prov-p1/overlay-allow.txt" root@$NODE:/tmp/run/batman-dv/overlay-allow.txt
	# the start state, read BEFORE the snapshot until it is one of the four: a failed read must not switch the end check
	# off (review 2026-11-09 B-MINOR-4 / A-MINOR-3), and it stops the unit before anything on the node changed (round 5
	# A-MINOR-5: read after the snapshot, it cost a full restore + reboot of an untouched node)
	PR_S0_STATE=""; for a in 1 2 3; do PR_S0_STATE=$(pr_meta_state); pr_s0_ok "$PR_S0_STATE" && break; sleep 5; done
	pr_s0_ok "$PR_S0_STATE" || { pr_release; no "start prov state unreadable [$PR_S0_STATE] — no snapshot taken, nothing changed"; return 1; }
	o=$(nb snap "$RUN"); say "$(echo "$o" | tail -1)"; grep -q "^SNAP $RUN" <<< "$o" || { pr_release; no "snap"; return 1; }
	PR_SNAPPED=1
	# The bench base state is a claimed N0 MEMBER now (254-h4 §3.1, prov-bench-s0-254.sh); these units were written for
	# a LEGACY start (they claim first). L vehicle (254-h4 §2): inside the snapshot the node is made legacy, the restore
	# brings the member back. PR_BASE=member: the unit wants the base state as it is.
	if [ "${PR_BASE:-legacy}" = legacy ]; then pr_make_legacy || { pr_abort "make-legacy"; return 1; }; fi
	for a in "$@"; do case "$a" in
		upper=*) pr_upper_helper "${a#upper=}" || { pr_abort "upper-helper"; return 1; } ;;
		helper=*) pr_push_helper "${a#helper=}" || { pr_abort "push-helper"; return 1; } ;;
		*) pr_abort "pr_begin: bad argument $a"; return 1 ;;
	esac; done
	return 0
}
# pr_make_legacy (only inside a snapshotted unit): p5's prov record stripped with the helper stopped (prov-base
# strip-p5-prov; a running helper would write the overlay's record back), the overlay's record removed, the identity
# kept -> the helper's boot takes boot.go case 9 (seeded, no prov, overlay identity): a legacy record, generation 1.
pr_make_legacy(){
	local st o i
	st=$(qr "sed -n 's/.*state=\([a-z]*\).*/\1/p' /etc/batman-prov/prov.meta")
	case "$st" in legacy) say "base state: legacy already"; return 0 ;; member|claimed) ;; *) no "make-legacy: base state unreadable / unexpected [$st]"; return 1 ;; esac
	o=$(PB_ENV=KEEP_HELPER_STOPPED=1 nb strip-p5-prov "$RUN"); grep -q "^STRIPPED $RUN" <<< "$o" || { no "make-legacy: strip-p5-prov: $(tail -1 <<< "$o")"; return 1; }
	o=$(q "rm -f /etc/batman-prov/prov.cbor /etc/batman-prov/prov.meta; sync; ls /etc/batman-prov/prov.* 2>/dev/null | wc -l; for s in batman-provhelper joinwatch batman-provd; do [ -x /etc/init.d/\$s ] && /etc/init.d/\$s start >/dev/null 2>&1; done; echo started")
	case "$(echo $o)" in "0 started") ;; *) no "make-legacy: overlay record not removed / services not started: [$(echo $o)]"; return 1 ;; esac
	st=""; for i in 1 2 3 4 5 6 7 8 9 10 11 12; do st=$(qr "sed -n 's/.*state=\([a-z]*\).*/\1/p' /etc/batman-prov/prov.meta 2>/dev/null"); [ "$st" = legacy ] && break; sleep 5; done
	[ "$st" = legacy ] || { no "make-legacy: the helper did not come up legacy [$st]: $(qr "logread | grep batman-provhelper | tail -2" | tr '\n' '|')"; return 1; }
	say "base state: member -> legacy for this unit ($(qr "logread | grep 'batman-provhelper.*boot rc=.*verdict=legacy' | tail -1 | sed 's/.*boot //'" | cut -c1-120)); the restore brings the member back"
}
pr_on_exit(){ local rc=$?
	# review B-M5: an exit DURING a restore leaves a half-restored node — that is a person's job, said so
	[ "$PR_BEGUN" = 1 ] && [ "${PR_RESTORING:-0}" = 1 ] && [ "${PR_PERSON:-0}" != 1 ] && pr_needs_person "harness exited (rc $rc) during the restore of $NODE (run $RUN)"
	if [ "$PR_BEGUN" = 1 ] && [ "${PR_PERSON:-0}" = 1 ]; then pr_release   # a person takes over: no second restore
	elif [ "$PR_BEGUN" = 1 ]; then
		if [ "$PR_SNAPPED" = 1 ] && [ "$PR_RESTORING" = 0 ]; then no "unexpected exit (rc $rc) — restoring"; pr_abort "unexpected exit"; else pr_release; fi
	fi
	pr_unlock; }

# ---- test helpers (scripts/dv-prov-tools.sh puts them in $PR_TOOLS/<V>/<variant>/batman-provhelper + SHA256SUMS) ------
PR_TOOLS=${DV_PROV_TEST:-$HOME/batman-dv-tools/prov-test}
# pr_helper_push <variant>: the variant's helper into the node's W dir (sha checked on both ends); sets HF_SHA
pr_helper_push(){
	local v=$1 d o
	d=$PR_TOOLS/$PR_V/$v
	[ -f "$d/batman-provhelper" ] && [ -f "$d/SHA256SUMS" ] || { no "no test helper $v for $PR_V in $d (scripts/dv-prov-tools.sh)"; return 1; }
	(cd "$d" && sha256sum -c --quiet SHA256SUMS) >/dev/null 2>&1 || { no "$d/SHA256SUMS does not match"; return 1; }
	HF_SHA=$(sha256sum < "$d/batman-provhelper" | cut -c1-64)
	o=$(pw prep) || { no "W dir: $o"; return 1; }
	scp -q $SSHO "$d/batman-provhelper" root@$NODE:/tmp/run/batman-dv/wbox/$RUN/$v || { no "scp of helper $v"; return 1; }
	q "chmod 700 /tmp/run/batman-dv/wbox/$RUN/$v"
	return 0
}
pr_upper_helper(){	# <variant>
	local o; pr_helper_push "$1" || return 1
	o=$(pw upper-helper "$1" "$HF_SHA"); say "$o"; grep -q '^UPPER-HELPER' <<< "$o" || { no "upper-helper $1: $o"; return 1; }
	PR_UPPER_SHA=$HF_SHA	# pr_undo_first: this mutant is the running helper until pr_restore removes the upper file
	ok "upper helper $1 placed"; return 0
}
pr_push_helper(){	# <variant>[:killpoint=<p>]
	local v=${1%%:*} kp="" o
	case "$1" in *:killpoint=*) kp=killpoint=${1#*:killpoint=} ;; esac
	pr_helper_push "$v" || return 1
	o=$(pw push-helper "$v" "$HF_SHA" $kp); say "$o"
	grep -q '^PUSHED' <<< "$o" || { no "push-helper $1: $o"; return 1; }
	ok "helper $v bound and running${kp:+ ($kp armed)}"; return 0
}

# ---- owner keys, provclient on the node, claim (254-p1-impl §4.2; the claim-lock unit's prov-lib-254.sh, per run) ------
TOOLS=${DV_PROV_TOOLS:-/c/Users/yello/batman-dv-tools/prov}; TOOLS_WSL=${DV_PROV_TOOLS_WSL:-/home/yello/batman-dv-tools/prov}
LABKEY=${LABKEY:-$HOME/.ssh/id_ed25519}
WSLK=/home/yello/.batman-dv/prov-keys/$RUN      # per-run owner keys (WSL ext4, 0600); pr_release removes them
PCD=/tmp/run/batman-dvpc.$RUN                    # node: provclient (root 0711; it drops to uid 471)
# pr_keys: owner / enc / attacker keys for this run in WSL; OWNER / ENC / ATK = their public keys (hex)
# pr_keys: this run's owner / enc / attacker keys in WSL (made once per run; a second pr_member in the same run — the
# units with two halves — reuses them: keygen refuses an existing file, netupdate run 1 2026-10-28 "file exists")
pr_keys(){
	wsl_ bash -c "umask 077; [ -s $WSLK/owner.pub ] && [ -s $WSLK/enc.pub ] && [ -s $WSLK/attacker.pub ] && exit 0; mkdir -p $WSLK && $TOOLS_WSL/provclient-amd64 keygen $WSLK/owner.pem > $WSLK/owner.pub && $TOOLS_WSL/provclient-amd64 keygen $WSLK/enc.pem > $WSLK/enc.pub && $TOOLS_WSL/provclient-amd64 keygen $WSLK/attacker.pem > $WSLK/attacker.pub" \
		|| { no "owner key generation"; return 1; }
	OWNER=$(wsl_ cat $WSLK/owner.pub | tr -d '\r'); ENC=$(wsl_ cat $WSLK/enc.pub | tr -d '\r'); ATK=$(wsl_ cat $WSLK/attacker.pub | tr -d '\r')
	[ ${#OWNER} = 130 ] && [ ${#ENC} = 130 ] && [ ${#ATK} = 130 ] || { no "owner keys"; return 1; }
}
# pr_h0: the BENCH owner's key (prov-bench-s0-254.sh, ~/.batman-dv/bench/h0) for a unit that drives the node as its
# real owner from the member base state: a 0600 COPY of owner.pem in this run's key dir (pr_keys_drop removes the
# run dir, never the bench store), H0 = its public key. Use `pr_pc h0.pem ...` and "$H0" where a run-key unit uses
# `pr_pc owner.pem ...` and "$OWNER".
pr_h0(){
	wsl_ bash -c "umask 077; mkdir -p $WSLK && cp /home/yello/.batman-dv/bench/h0/owner.pem $WSLK/h0.pem && chmod 600 $WSLK/h0.pem" || { no "bench owner key H0 not copied"; return 1; }
	H0=$(wsl_ cat /home/yello/.batman-dv/bench/h0/owner.pub | tr -d '
'); [ ${#H0} = 130 ] || { no "bench owner key H0 unreadable"; return 1; }
	OWNER=${OWNER:-$H0}   # pr_end's key cleanup looks at OWNER
}
# pr_pc_place: provclient-arm64 into $PCD (root 0711, made without -p: a pre-existing dir is refused), sha checked
# against the tools' SHA256SUMS. tmpfs: again after every reboot.
pr_pc_place(){
	local s
	(cd "$TOOLS" && sha256sum -c --quiet SHA256SUMS) || { no "$TOOLS/SHA256SUMS does not verify"; return 1; }
	s=$(sha256sum < "$TOOLS/provclient-arm64" | cut -c1-64)
	q "mkdir -p -m 0700 /tmp/run/batman-dv"
	scp -q $SSHO "$TOOLS/provclient-arm64" root@$NODE:/tmp/run/batman-dv/pc.$RUN.upload || { no "provclient upload"; return 1; }
	[ "$(q "set -e; mkdir -m 0711 $PCD; mv /tmp/run/batman-dv/pc.$RUN.upload $PCD/provclient; chown root:root $PCD $PCD/provclient; chmod 0755 $PCD/provclient; [ \"\$(sha256sum < $PCD/provclient | cut -c1-64)\" = $s ] && echo PCOK")" = PCOK ] \
		|| { no "provclient placement in $PCD (pre-existing dir / sha)"; return 1; }
	# the pre-UD provclient (254-v16-ud §1.1 tool pins): $PCD/provclient.old when the tools carry it (its SHA256SUMS line
	# was checked above); `pr_pc PCBIN=old` selects it
	if [ -f "$TOOLS/provclient-arm64.pre-ud" ]; then
		s=$(sha256sum < "$TOOLS/provclient-arm64.pre-ud" | cut -c1-64)
		scp -q $SSHO "$TOOLS/provclient-arm64.pre-ud" root@$NODE:/tmp/run/batman-dv/pco.$RUN.upload || { no "pre-UD provclient upload"; return 1; }
		[ "$(q "set -e; mv /tmp/run/batman-dv/pco.$RUN.upload $PCD/provclient.old; chown root:root $PCD/provclient.old; chmod 0755 $PCD/provclient.old; [ \"\$(sha256sum < $PCD/provclient.old | cut -c1-64)\" = $s ] && echo PCOK")" = PCOK ] \
			|| { no "pre-UD provclient placement in $PCD (sha)"; return 1; }
	fi
}
# pr_pc <key> [FD3=<node-side sh producing the fd-3 lines>] [PRE=<sh>] [POST=<sh>] [GUARD=<prepare|apply>:<boot8>]
#       [PCBIN=old] [ENV=v ...] -- <op> [args]:
# GUARD (#254 v1.6 g4 PR B, 254-v16-ud §2): an update-prepare / update-apply runs only inside prepare_guarded /
# apply_guarded (slot-guard-254.sh) — whatever way the op name was built, pr_pc refuses one without a matching GUARD=,
# prints `no "unguarded <op>"` and sends nothing. PCBIN=old runs $PCD/provclient.old (the pre-UD binary, step 0).
# provclient on the node; its SIGN lines go to the WSL signer; the fd-3 producer runs ON the node (a mesh key never
# crosses to the host). PRE / POST run in the SAME ssh session around it (a bind that must not outlive the op even if
# the op locks new logins out: prov-claim-kp-254's empty authorized_keys).
pr_pc(){
	local key=$1 fd3="" pre="" post="" envs="" guard="" pcbin=provclient gb f W SIGNP line sig out=""; shift
	while [ "$1" != -- ]; do case "$1" in FD3=*) fd3=${1#FD3=} ;; PRE=*) pre=${1#PRE=} ;; POST=*) post=${1#POST=} ;; GUARD=*) guard=${1#GUARD=} ;;
		PCBIN=old) pcbin=provclient.old ;; PCBIN=*) no "pr_pc: $1 (only PCBIN=old)"; return 1 ;; *) envs="$envs $1" ;; esac; shift; done; shift
	case "${1:-}" in
		update-prepare|update-apply)
			[ -n "$guard" ] || { no "unguarded $1: refused, nothing sent"; return 1; }
			gb=${guard#*:}
			[ "${guard%%:*}" = "${1#update-}" ] || { no "pr_pc: GUARD=$guard does not match $1: refused, nothing sent"; return 1; }
			case "$gb" in [0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]) ;; *) no "pr_pc: GUARD boot [$gb] is not a boot8: refused, nothing sent"; return 1 ;; esac
			[ -z "$fd3$pre$post" ] || { no "pr_pc: FD3 / PRE / POST with a guarded $1: refused"; return 1; } ;;
		*) [ -z "$guard" ] || { no "pr_pc: GUARD= on $1 (only update-prepare / update-apply)"; return 1; } ;;
	esac
	# #254 wireless-txn §19.4: a verb may run a Finish (setkey <= 180 s + a save) and then its own setkey (<= 180 s);
	# provclient's 30 s default would time out on a slow node while the helper completes the change -> 240 s unless
	# the unit says otherwise (a timeout means "outcome unknown", never a verdict on the node)
	case " $envs " in *" PROVCLIENT_TIMEOUT_S="*) ;; *) envs="$envs PROVCLIENT_TIMEOUT_S=240" ;; esac
	f=$(mktemp -d)/p; mkfifo "$f"
	local mf; mf=$(mac_arg "${1:-}" "$WSLK" "$NODE" $SSHO)
	coproc SIGNP { wsl_ "$TOOLS_WSL/provclient-amd64" sign "$WSLK/$key" $mf; }
	exec {W}<>"$f"
	local cmd="$envs $PCD/$pcbin node $*"
	case "${guard%%:*}" in prepare) cmd=$(prepare_guarded "$gb" "$cmd") ;; apply) cmd=$(apply_guarded "$gb" "$cmd") ;; esac
	[ -n "$fd3" ] && cmd="exec 4<&0; { $fd3; } | $envs $PCD/provclient node $* 3<&0 0<&4"
	[ -n "$pre$post" ] && cmd="${pre:+$pre >&2; }$cmd; ${post:+$post >&2}"
	while IFS= read -r line; do
		line=$(printf '%s' "$line" | tr -d '\r')
		case "$line" in
			SIGN\ *|MAC\ *) echo "$line" >&"${SIGNP[1]}"; IFS= read -r -t 30 sig <&"${SIGNP[0]}" || sig=ERR; printf '%s\n' "$sig" | tr -d '\r' >&"$W" ;;
			*) out="$out$line
" ;;
		esac
	done < <(ssh $SSHO root@$NODE "$cmd" < "$f" 2>&1)
	exec {W}>&-; kill "${SIGNP_PID:-}" 2>/dev/null; rm -rf "${f%/p}"   # unset when the signer already exited (a WSL failure): no set -u abort
	mac_done "$mf"
	printf '%s' "$out"
}
# pk_proof: the lab key authenticates by PUBLICKEY (a claim turns password / none off): proven on a temporary
# publickey-only listener of the same dropbear (port 2222, a tagged nft rule), removed again and asserted
PKO="-o BatchMode=yes -o ConnectTimeout=6 -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no -o PreferredAuthentications=publickey -o PubkeyAuthentication=yes -o IdentitiesOnly=yes -i $LABKEY -o LogLevel=VERBOSE"
NONEO="-o BatchMode=yes -o ConnectTimeout=6 -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no -o PreferredAuthentications=none -o PubkeyAuthentication=no -o LogLevel=ERROR"
pk_proof(){ local r=1 o
	q 'mkdir -p -m 0700 /tmp/run/batman-dv; pid=/tmp/run/batman-dv/dv-pk.pid; [ -s $pid ] && kill $(cat $pid) 2>/dev/null; nft -a list chain inet fw4 input 2>/dev/null | grep -q dv-pk-proof || nft insert rule inet fw4 input tcp dport 2222 accept comment "dv-pk-proof" 2>/dev/null; dropbear -s -g -p 2222 -P $pid && sleep 1 && [ -s $pid ] && echo LISTEN' | grep -q LISTEN || { echo "    pk_proof: listener did not start"; return 1; }
	o=$(timeout 30 ssh -p 2222 $PKO root@$NODE 'echo PKOK' 2>&1 | tr -d '\r')
	if grep -qE 'Authenticated to .* using "publickey"' <<< "$o" && grep -q PKOK <<< "$o"; then
		timeout 30 ssh -p 2222 $NONEO root@$NODE 'echo NONEOK' 2>&1 | grep -q "Permission denied" && r=0 || echo "    pk_proof: 'none' not denied on the publickey-only listener (probe invalid)"
	else echo "    pk_proof: no publickey authentication on the listener"; fi
	o=$(q 'pid=/tmp/run/batman-dv/dv-pk.pid; kill $(cat $pid) 2>/dev/null; rm -f $pid; for h in $(nft -a list chain inet fw4 input 2>/dev/null | sed -n "s/.*dv-pk-proof.*# handle \([0-9]*\).*/\1/p"); do nft delete rule inet fw4 input handle $h; done; sleep 1; echo "left=$(nft -a list chain inet fw4 input 2>/dev/null | grep -c dv-pk-proof) listen=$(netstat -ltn 2>/dev/null | grep -c ":2222 ")"')
	[ "$o" = "left=0 listen=0" ] || { echo "    pk_proof: cleanup incomplete ($o)"; r=1; }
	return $r; }
# pk_refused <private key>: on the same publickey-only listener as pk_proof (`none` is refused there, so an OPEN
# node cannot let any key in by `none`), that key is refused — prov-misc L27's negative control (run 1: against the
# main dropbear a throwaway key "logged in" by `none`, OpenSSH tries `none` first whatever PreferredAuthentications says)
pk_refused(){ local r=1 o
	q 'mkdir -p -m 0700 /tmp/run/batman-dv; pid=/tmp/run/batman-dv/dv-pk.pid; [ -s $pid ] && kill $(cat $pid) 2>/dev/null; nft -a list chain inet fw4 input 2>/dev/null | grep -q dv-pk-proof || nft insert rule inet fw4 input tcp dport 2222 accept comment "dv-pk-proof" 2>/dev/null; dropbear -s -g -p 2222 -P $pid && sleep 1 && [ -s $pid ] && echo LISTEN' | grep -q LISTEN || { echo "    pk_refused: listener did not start"; return 1; }
	o=$(timeout 30 ssh -p 2222 -o BatchMode=yes -o ConnectTimeout=6 -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no -o PreferredAuthentications=publickey -o PubkeyAuthentication=yes -o IdentitiesOnly=yes -i "$1" -o LogLevel=VERBOSE root@$NODE 'echo PKOK' 2>&1 | tr -d '\r')
	if grep -q 'Permission denied' <<< "$o" && ! grep -q PKOK <<< "$o"; then r=0; else echo "    pk_refused: [$(grep -E 'Authenticated|denied' <<< "$o" | head -2 | tr '\n' ' ')]"; fi
	o=$(q 'pid=/tmp/run/batman-dv/dv-pk.pid; kill $(cat $pid) 2>/dev/null; rm -f $pid; for h in $(nft -a list chain inet fw4 input 2>/dev/null | sed -n "s/.*dv-pk-proof.*# handle \([0-9]*\).*/\1/p"); do nft delete rule inet fw4 input handle $h; done; sleep 1; echo "left=$(nft -a list chain inet fw4 input 2>/dev/null | grep -c dv-pk-proof) listen=$(netstat -ltn 2>/dev/null | grep -c ":2222 ")"')
	[ "$o" = "left=0 listen=0" ] || { echo "    pk_refused: cleanup incomplete ($o)"; r=1; }
	return $r; }
# pr_claim: legacy -> claimed with this run's owner key (publickey proven first: the claim turns password login off)
pr_claim(){
	local r
	pk_proof || { no "publickey not proven — not claiming"; return 1; }
	r=$(pr_pc owner.pem -- claim "$OWNER" "$ENC"); echo "$r" | sed 's/^/    /'
	grep -q "RESULT claim.verify code=0 " <<< "$r" || { no "claim: $r"; return 1; }
	ok "claimed with this run's owner key"
}
# pr_info: "state=<s> gen=<g> owners=<n> rm=<r>"
pr_info(){ pr_pc owner.pem -- info | sed -n 's/^RESULT info.state code=0 state=\([a-z]*\) gen=\([0-9]*\) owners=\([0-9]*\) rm=\([a-z0-9]*\).*/state=\1 gen=\2 owners=\3 rm=\4/p'; }
pr_keys_drop(){ wsl_ rm -rf "$WSLK"; q "rm -rf $PCD"; }
# ud_owner_scan (#254 v1.6 g4 PR B, 254-v16-ud §4.4 item 1, §7.1 step 3): read-only, who owns the node's record.
# One line: "UDSCAN v=<v> state=<s> gen=<g> rm=<r> sha=<sha256 of prov.cbor> keys=<fp,…> H0-IN-RECORD=yes|no", where each
# fp is sha256[:16 hex] of the hex of a 65-byte public point in the record (owner, enc, admin keys: public values only)
# and H0 = the bench owner key (pr_h0; "no" when H0 is unset or not a 65-byte point). Nothing secret is read or printed.
ud_owner_scan(){ local o h=${H0:-} m
	[[ $h =~ ^04[0-9a-f]{128}$ ]] || h=none
	o=$(qr "x=\$(hexdump -v -e '1/1 \"%02x\"' /etc/batman-prov/prov.cbor 2>/dev/null); echo \"META \$(head -1 /etc/batman-prov/prov.meta 2>/dev/null)\"
		echo \"SHA \$(sha256sum < /etc/batman-prov/prov.cbor 2>/dev/null | cut -c1-64)\"
		echo \"KEYS \$(printf '%s' \"\$x\" | grep -o '584104[0-9a-f]\{128\}' | cut -c5- | while read -r k; do printf '%s' \"\$k\" | sha256sum | cut -c1-16; done | tr '\n' ',')\"
		case \"\$x\" in *$h*) echo H0IN=yes ;; *) echo H0IN=no ;; esac")
	m=$(sed -n 's/^META //p' <<< "$o")
	k=$(sed -n 's/^KEYS //p' <<< "$o"); k=${k%,}
	echo "UDSCAN v=$(field "$m" v) state=$(field "$m" state) gen=$(field "$m" gen) rm=$(field "$m" rm) sha=$(sed -n 's/^SHA //p' <<< "$o") keys=${k:-none} H0-IN-RECORD=$(sed -n 's/^H0IN=//p' <<< "$o")"
}

# ---- member on a random test mesh (254-p1-impl §4.4 single node: 04 alone, channel unchanged, never JOINED) ----------
# pr_member: claim + net-apply --first (key made on the node) -> member; then, as every member -> OTA (§4.3 F33),
# batman-slot reboot committed. Sets PR_MEMBER_GEN (the generation after the join).
pr_member(){
	local mesh r i s b0 o
	mesh="dvm-$(head -c 4 /dev/urandom | od -An -tx1 | tr -d ' \n')"
	# net_config key 5 = radio1.country: P3's join refuses any other (254-p3 D9); unread -> provclient's default
	PR_FD3="umask 077; s=\$(head -c 16 /dev/urandom | hexdump -v -e '1/1 \"%02x\"'); printf 'mesh_id=%s\nchannel=%s\nbw=2\nsae=%s\n' '$mesh' \"\$(uci -q get wireless.radio1.channel)\" \"\$s\"; c=\$(uci -q get wireless.radio1.country); [ -n \"\$c\" ] && printf 'country=%s\n' \"\$c\""
	pr_keys && pr_pc_place && pr_claim || return 1
	r=$(pr_pc owner.pem FD3="$PR_FD3" -- net-apply --first "$OWNER"); grep -q "RESULT net.apply code=0 " <<< "$r" || { no "join: $r"; return 1; }
	i=$(pr_info); case " $i " in *" state=member "*) ;; *) no "not member after the join: $i"; return 1 ;; esac
	PR_MEMBER_GEN=$(sed -n 's/.*gen=\([0-9]*\).*/\1/p' <<< "$i"); PR_MESH=$mesh
	PR_NETCFG=$(sed -n 's/^NETCFG //p' <<< "$r")   # the signed v1 net_config: the prev of a later network/update
	ok "member of the test mesh $mesh (gen $PR_MEMBER_GEN)"
	s=$(qr "$ST"); b0=$(field "$s" boot)
	o=$(q "$(reboot_guarded "$b0" A 1 prov-dv-254)"); [ "$o" = SENT ] || { no "member: reboot refused [${o:-no answer}]"; return 1; }
	pr_find 900 "$b0" || return 1
	pr_pc_place || return 1
	return 0
}
# pr_trial_line <ERE> [tries]: the first logread line of this boot matching ERE (polled; the trial's autocommit logs it
# once at its start)
pr_trial_line(){ local t=0 r; while [ $t -lt "${2:-30}" ]; do r=$(qr "logread | grep -m1 -E '$1'"); [ -n "$r" ] && { echo "$r"; return 0; }; sleep 10; t=$((t + 1)); done; return 1; }

# ---- pr_normalise (254-h23 §4.4 "pr_normalise", head of the prov block) ----------------------------------------------
# <V>: 04 committed on A with version V before the first unit. A committed on V, no wbox, no bad-slot -> no-op. B
# committed on V, no wbox, no bad-slot, 02 a neighbour (04's A trial may need the mesh, v4 A-m6) -> lease 1800 s + p6
# dv-prov-normalising -> OTA V into A (hold) -> HELD -> `batman-autocommit release --wait` -> A committed -> marker
# removed. Anything else -> NEEDS-PERSON. Interrupted: the marker stays and the next P9 FAILs with the clean-up.
# Never on a wbox build (refused above): `batman-autocommit release --wait` on a -wbox trial always times out — the
# product gate (WBOX-NOCOMMIT) never commits it (§23.9).
pr_normalise(){
	local v=$1 s o
	s=$(qr "$ST"); say "normalise: $s"
	[ -n "$s" ] || { no "normalise: $NODE unreachable"; return 1; }
	case "$(field "$s" ver)" in *.wbox-*) pr_needs_person "normalise: 04 runs a wbox build ($(field "$s" ver))"; return 1 ;; esac
	[ "$(field "$s" ver)" = "$v" ] || { no "normalise: 04 runs $(field "$s" ver), not V = $v (upgrade the fleet first)"; return 1; }
	[ "$(field "$s" badslot)" = "[]" ] || { pr_needs_person "normalise: bad-slot $(field "$s" badslot)"; return 1; }
	[ "$(field "$s" trial_rc)" = 1 ] || { pr_needs_person "normalise: 04 is in an uncommitted trial"; return 1; }
	o=$(qr 'cat /opt/batdata/state/dv-prov-normalising /opt/batdata/state/dv-prov-dirty 2>/dev/null')
	[ -z "$o" ] || { no "normalise: a marker is left on 04 [$o] (preflight P9 prints the clean-up)"; return 1; }
	case "$(field "$s" slot)" in
		A) ok "normalise: no-op (A committed on V)"; return 0 ;;
		B) ;;
		*) pr_needs_person "normalise: active slot [$(field "$s" slot)]"; return 1 ;;
	esac
	nb02 || { no "normalise: 02 is not a neighbour of 04 (the A trial could need it)"; return 1; }
	pr_lock; PR_SNAPPED=0; trap 'pr_on_exit' EXIT; trap 'say "host interrupted"; exit 130' INT TERM
	PR_V=$v; PR_DEADLINE=$(( $(mono) + 1800 ))
	# PR_BEGUN only once the lease is ours: an exit before that must not run pr_release's node writes (review A-M1)
	o=$(pr_acquire 1800) || { echo "$o"; no "normalise: lease"; return 1; }; echo "$o"; PR_BEGUN=1
	o=$(pl normalising set); grep -q 'NORMALISING set' <<< "$o" || { no "normalise: marker: $o"; return 1; }
	pr_ota_b "$v" A || { pr_needs_person "normalise: OTA V into A failed (marker dv-prov-normalising kept)"; return 1; }
	pr_lease_renew +900 || return 1
	pr_wait_held 480 || { pr_needs_person "normalise: the A trial is not HELD by uptime 480 s"; return 1; }
	rb0=$PR_LAND_BOOT; o=$(QT=900 q "$(release_guarded "$rb0" A)" | tail -1); say "release: ${o:-no answer}"
	# a commit can land after the answer (or the answer is lost): read for up to 5 min (round 8 A-m3)
	for _ in 1 2 3 4 5 6 7 8 9 10; do s=$(qr "$ST"); [ "$(field "$s" trial_rc)" = 1 ] && break; case "$o" in WRONG-STATE*) break ;; esac; sleep 30; done
	[ "$(field "$s" slot)" = A ] && [ "$(field "$s" trial_rc)" = 1 ] && [ "$(field "$s" ver)" = "$v" ] \
		|| { pr_needs_person "normalise: not A committed on V after the release ($s)"; return 1; }
	q "rm -f $HOLDF; sync"
	o=$(pl normalising clear); grep -q 'NORMALISING clear' <<< "$o" || { no "normalise: marker clear: $o"; return 1; }
	ok "normalise: 04 A committed on V ($s)"
	return 0
}

# ---- killpoints (254-h23 §4.1.1, §16.1) -------------------------------------------------------------------------------
# pr_killpoint <point> <provclient op args...>: the test helper bound with the point armed -> the op (the owner signs) ->
# the node must die mid-transaction by sysrq "b". Judged by §16.1: (a) armed + file consumed (push-helper asserts it),
# (b) no reply to the op, (c) no "killpoint <p>: fallback" in a host-side `logread -f` stream, (d) a new boot_id,
# (f) boot-reasons UNCLEAN with "hints: sysrq" (absent = INVALID: the console capture is off). (e) — the state the node
# comes back in — is the unit's own judgement.
pr_killpoint(){
	local p=$1 b0 lf lp r o; shift
	pr_push_helper "test:killpoint=$p" || return 1
	ok "(a) killpoint $p armed by the bound test helper, the file consumed"
	b0=$(field "$(qr "$ST")" boot)
	lf=$(mktemp); timeout 900 ssh $SSHO root@$NODE 'logread -f' > "$lf" 2>/dev/null & lp=$!
	sleep 2
	r=$(pr_pc owner.pem FD3="$PR_FD3" -- "$@"); say "trigger output: $(echo "$r" | grep -v '^NETCFG' | tr '\n' '|' | cut -c1-200)"
	# (b) "no reply" counts only when the op reached the node: provclient dying on the host side (signer refused, bad
	# response…) also prints no RESULT — it was judged "the node went down" (2026-11-22, txn4 on wsl.35)
	if grep -qE '^provclient: |signer refused|signer gone|CONN-CLOSED' <<< "$r"; then inv "(b) the op never reached the node: $(grep -E '^provclient: |CONN-CLOSED' <<< "$r" | head -1)"; kill "$lp" 2>/dev/null; rm -f "$lf"; return 1
	elif grep -q '^RESULT' <<< "$r"; then no "(b) the op got a reply — killpoint $p did not fire"
	else ok "(b) no reply to the op (the node went down)"; fi
	pr_find 900 "$b0" || { kill $lp 2>/dev/null; no "(d) no node after the killpoint"; return 1; }
	kill $lp 2>/dev/null; wait $lp 2>/dev/null
	ok "(d) boot_id changed ($b0 -> $(field "$PR_STATE" boot))"
	if grep -q "killpoint $p: fallback" "$lf"; then no "(c) 'killpoint $p: fallback' seen — sysrq did not work"
	elif ! grep -q "batman-provhelper" "$lf"; then inv "(c) the logread stream captured no helper line ($(wc -l < "$lf") lines) — it proves nothing (review A-m2)"
	else ok "(c) no fallback line in the logread stream ($(wc -l < "$lf") lines, helper lines present)"; fi
	rm -f "$lf"
	o=$(qr 'tail -1 /opt/batdata/log/boot-reasons.log')
	case "$o" in *UNCLEAN*"hints: sysrq"*) ok "(f) boot-reasons: UNCLEAN, hints: sysrq" ;; *) inv "(f) boot-reasons without the sysrq hint: $o" ;; esac
	pr_pc_place || return 1
	return 0
}
