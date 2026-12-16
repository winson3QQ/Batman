# shellcheck shell=bash disable=SC2034  # a library: its globals are read by the unit scripts
# scripts/dv/prov-254.sh — host side of the #254 prov units that are still run (docs/design/254-h23-harness.md §4.5,
# §6.3): prov-sock-254, prov-sec-254, prov-provd-254 (and the hand-run tools test-h4-undo.sh, eh12 / eh15). From Git
# Bash on the Windows host (key auth, LAN). The caller sets PR_UNIT (and NODE / PEER) and sources this file; then
#   pr_lock / pr_unlock        the host lock (one run against the node under test at a time)
#   pr_acquire <secs>          stage the node scripts (this boot) + the prov lease <secs> + its deadman
#   pr_lease_renew <+secs>     lease + deadman, same lock
#   pr_release                 the run's undo journal, radio / provd restore, lease release
#   pr_on_exit                 the EXIT trap of a unit that took the lease
#   pr_pc_place                provclient-arm64 into the root-only per-run dir $PCD on the node
#   pr_p9                      (hand-run tools) the node A committed, nothing left of an earlier run, 02 a neighbour
#   pr_result                  the verdict line "UNIT <PR_UNIT> PASS|FAIL|INVALID"
# The v1.6 tier-B machinery (snapshots, OTA into B, restores, killpoints, member / claim helpers) went with the
# v1.6 units that used it (#255): those units cannot run on a v2.0 node (no /etc/batman-prov/prov.meta).
# Every judgement line is "PASS ..." / "FAIL ..." / "INVALID ..." / "NEEDS-PERSON ..."; pr_result prints the verdict.
set -u
# the bench nodes' addresses: NODE / PEER, else the bench store's membership log (bench-254.sh bench_ip: the last line
# of each node, a keep line), else the pre-conversion fleet addresses (pr_p9's MAC check refuses a wrong node)
# shellcheck source=scripts/dv/bench-254.sh
. "$(dirname "${BASH_SOURCE[0]}")/bench-254.sh"
# DUT (bench-254.sh dut): which cabled board is "04" here — 04 (default) or 47; anything else is refused
DUT=${DUT:-04}; DUTMAC=$(dut mac) || { echo "FAIL DUT=[$DUT] is not a bench node under test (04 or 47)"; exit 2; }
[ -n "${NODE:-}" ] || NODE=$(bench_ip "$DUT"); [ -n "${PEER:-}" ] || PEER=$(bench_ip 02)
NODE=${NODE:-$(dut addr)}; PEER=${PEER:-10.41.1.1}; MAC=${MAC:-$DUTMAC}
PEERMAC=${PEERMAC:-a8:dd:9f:4d:c7:60}   # 02's mesh interface (wlh0): pr_p9's neighbour must be 02, not any node (review A-m6 / B-m5)
REPO=${REPO:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}
PR_OUT=${PR_OUT:-//wsl.localhost/Ubuntu-24.04/home/yello/out}; PR_OUT_WSL=${PR_OUT_WSL:-/home/yello/out}
REPO_WSL=${REPO#//wsl.localhost/Ubuntu-24.04}   # the repo as WSL sees it (scripts/dv/wsl-rootfs.sh runs there)
# a Windows checkout run from Git Bash (/c/src/...) is /mnt/c/src/... in WSL; without this every payload read failed
# ("cannot read etc/batman-build", #329 2026-11-21)
case "$REPO_WSL" in /[a-zA-Z]/*) REPO_WSL=/mnt/$(printf %s "${REPO_WSL:1:1}" | tr 'A-Z' 'a-z')${REPO_WSL:2} ;; esac
PR_UNIT=${PR_UNIT:?PR_UNIT = the unit name (prov-<x>-254)}
case "$PR_UNIT" in prov-*-254) ;; *) echo "FAIL bad PR_UNIT $PR_UNIT"; exit 2 ;; esac
RUN=${RUN:-p$(echo "${PR_UNIT#prov-}" | tr -dc 'a-z0-9' | cut -c1-14)$(date +%m%d%H%M%S)}
SSHO="-o BatchMode=yes -o ConnectTimeout=8 -o ServerAliveInterval=5 -o ServerAliveCountMax=3 -o LogLevel=ERROR"
PRD=/tmp/run/batman-dv/bt/$RUN          # node: staged scripts (root 0700); gone with every reboot -> pr_acquire stages again
LOCKD=${TEMP:?TEMP unset — the host lock lives in the per-user temp dir}/batman-dv-04.lock
fails=0; invalid=0; notjudged=0; PR_BEGUN=0; PR_DEADLINE=0
DNODE_BLOCKED=${DNODE_BLOCKED:-0}
say(){ echo "[$(date +%H:%M:%S) $PR_UNIT $RUN] $*"; }
ok(){ echo "PASS $PR_UNIT: $*"; }; no(){ echo "FAIL $PR_UNIT: $*"; fails=$((fails + 1)); }
inv(){ echo "INVALID $PR_UNIT: $*"; invalid=$((invalid + 1)); }
mono(){ cut -d. -f1 /proc/uptime; }
# q: one ssh (state changes are never retried); qr: read-only, retried on connection errors (255 / timeout)
q(){ timeout "${QT:-120}" ssh $SSHO root@$NODE "$@" 2>/dev/null | tr -d '\r'; }
qr(){ local o rc i; for i in 1 2 3 4 5 6; do o=$(timeout 90 ssh $SSHO root@$NODE "$@" 2>/dev/null); rc=$?; case $rc in 255|124) sleep 10 ;; *) printf '%s' "$o" | tr -d '\r'; [ -n "$o" ] && echo; return $rc ;; esac; done; return 255; }
nbmac(){ qr "batctl n -n 2>/dev/null | tail -n +3 | grep -qiw -- $1"; }   # <mac> is in $NODE's batman neighbour table; -n: once /etc/bat-hosts is filled after boot, plain `batctl n` prints names (BCM2711-45d7_wlh0), not MACs
nb02(){ nbmac "$PEERMAC"; }   # on 04: 02 (by its wlh0 MAC) is a neighbour — NOT for a run "as 02" (02 never lists itself): use nbmac <04's MAC> there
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
	scp -q $SSHO "$REPO/scripts/node/ble-lib-254.sh" "$REPO/scripts/node/prov-lease-254.sh" "$REPO/scripts/node/prov-wbox-254.sh" "$REPO/scripts/node/prov-undo-lib-254.sh" "$REPO/scripts/node/prov-ethsim-254.sh" root@$NODE:$PRD/ || { echo "FAIL scp of the node scripts"; return 1; }
	q "chmod 700 $PRD/*"; o=$(pl stage-check) || { echo "$o"; return 1; }
	for f in ble-lib-254.sh prov-lease-254.sh prov-wbox-254.sh prov-undo-lib-254.sh prov-ethsim-254.sh; do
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
	# (undo-done inline, or pr_release's undo); a re-acquire after one of this run's own reboots must not count them
	# (device run 2026-11-23: "undo still left after the replay: UNDO-PENDING <this run> 1 todo - rm-hold").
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

# pr_rootfs_cat <version> <path>: one file of the payload's rootfs on stdout (WSL; eh12-push-provd-254.sh)
pr_rootfs_cat(){ wsl_ bash "$REPO_WSL/scripts/dv/wsl-rootfs.sh" cat "$PR_OUT_WSL/$1/ekh-bcm2711/batman-$1-ekh-bcm2711-ab-payload.tar.gz" "$2"; }

# ---- needs-person / release / result ----------------------------------------------------------------------------------
pr_needs_person(){
	local m="NEEDS-PERSON $PR_UNIT ($RUN): $* — $NODE is left as it is for a person"
	echo "$m"; [ -n "${DV_DIR:-}" ] && echo "$m" >> "$DV_DIR/needs-person.txt"
	DNODE_BLOCKED=1; fails=$((fails + 1)); PR_PERSON=1; return 1
}
pr_release(){
	local o
	# a person takes over (NEEDS-PERSON): no radio / provd / helper restore (review B-M3: a second writer on a
	# half-restored node); what is left is printed read-only, and the lease goes.
	# The harness's own binds go either way: a bind over /sbin/ujail would block every jailed daemon for the person, and no
	# restore resource is a harness bind (round-2 B m2)
	local unb=0; o=$(pw unbind-all 2>/dev/null); grep -q 'UNBIND-ALL ok' <<< "$o" && unb=1 || no "unbind-all after the run: $(echo $o)"
	if [ "${PR_PERSON:-0}" = 1 ]; then
		say "left for the person (read-only): $(pl provd-check | tr '\n' ' ') $(pl state | tr '\n' ' ')"
	else
		# the run's undo journal, host mode (254-h4 §5.7): the lease covers the worst case first; a lease that is already
		# gone leaves it to the deadman (its log: dv-undo-<run>.log)
		if o=$(pl renew "${PR_UNDO_BUDGET:-1200}") && grep -q '^ARMED' <<< "$o"; then
			o=$(QT=$(( ${PR_UNDO_BUDGET:-1200} + 60 )) pl undo); grep -qx 'UNDO undo_run host end rc=0' <<< "$o" || no "undo: $(grep -E '^UNDO (FAIL|CRIT|NEEDS|left)' <<< "$o" | tr '
' '|')"
		else no "lease gone before the undo — the deadman takes over: $(echo $o)"; fi
		# #255 batch 4: also this run's wbox dir (dummy.key, helper variants; only when unbind-all above succeeded) and a
		# provclient upload a refused placement left behind — tmpfs, so each run used to keep ~4 MB of RAM until a reboot
		# the wbox dir only once its binds are gone: a bind left behind keeps its source as evidence for pr_p9 and a person
		q "rm -rf /tmp/run/batman-prov-test $PCD /tmp/run/batman-dv/pc.$RUN.upload"
		if [ "$unb" = 1 ]; then q "rm -rf /tmp/run/batman-dv/wbox/$RUN"; fi
		# an H3 judge arm cut off before its own restore (review A-M1 / B-M1): the same restore as the deadman's, here too
		o=$(pl radio-restore); grep -q '^RESTORED' <<< "$o" && no "radio state left changed by the run, restored: $(grep '^RESTORED' <<< "$o" | tr '\n' '|')"
		grep -q '^RADIO clean' <<< "$o" || no "radio state after the restore: $(echo $o)"
		o=$(pl provd-reset); case "$o" in *"PROVD ok"*|*"PROVD absent"*) say "$(echo "$o" | tail -1)" ;; *) no "provd after the run: $(echo $o)" ;; esac
	fi
	# a lease that is no longer ours expired mid-run, and the deadman restored the node behind the unit (review A-M2)
	o=$(pl release); grep -q RELEASED <<< "$o" && say "lease released" || no "lease release failed — it expired during the run? ($(echo $o))"
	# PR_DM_BASE: deadman lines an arm caused on purpose (the L83 arms set it after their own); only lines beyond it count,
	# so a deadman that fires later in the run (e.g. during the restore) is still a FAIL (round-2 review A)
	o=$(qr "grep -c 'run=$RUN prov deadman' /opt/batdata/log/ble-dm-254.log 2>/dev/null")
	[ "${o:-0}" -le "${PR_DM_BASE:-0}" ] || no "the prov deadman acted during the run ($o line(s) for run $RUN in ble-dm-254.log, ${PR_DM_BASE:-0} expected)"
	PR_BEGUN=0; pr_unlock
}
pr_result(){ say "RESULT fails=$fails invalid=$invalid notjudged=$notjudged"
	if [ "$fails" = 0 ] && [ "$invalid" = 0 ]; then echo "UNIT $PR_UNIT PASS"; return 0; fi
	[ "$fails" = 0 ] && { echo "UNIT $PR_UNIT INVALID"; return 2; }; echo "UNIT $PR_UNIT FAIL"; return 1; }

# ---- hand-run tools -------------------------------------------------------------------------------------------------------
pr_p9(){	# (hand-run tools on 04) slot condition, nothing left of an earlier run, 02 a neighbour
	local s o r=0
	s=$(qr "$ST"); say "04: $s"
	[ "$(field "$s" mac)" = "$MAC" ] || { echo "FAIL 04 not at $NODE (mac [$(field "$s" mac)])"; return 1; }
	[ "$(field "$s" slot)" = A ] && [ "$(field "$s" trial_rc)" = 1 ] || { echo "FAIL 04 not A committed"; r=1; }
	[ "$(field "$s" hold)" = "[]" ] && [ "$(field "$s" badslot)" = "[]" ] || { echo "FAIL hold flag / bad-slot present"; r=1; }
	case "$(field "$s" ver)$(field "$s" protA)" in *wbox*) echo "FAIL the committed slot carries a wbox image"; r=1 ;; esac
	case "$(field "$s" protB)" in *wbox*) echo "FAIL slot B carries a wbox image — rewrite it with a release image first"; r=1 ;; esac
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
	return $r
}
pr_on_exit(){
	# a person takes over (NEEDS-PERSON) or not: the binds and the lease go either way (pr_release says which)
	[ "$PR_BEGUN" = 1 ] && pr_release
	pr_unlock; }

# ---- provclient on the node -------------------------------------------------------------------------------------------
TOOLS=${DV_PROV_TOOLS:-/c/Users/yello/batman-dv-tools/prov}
PCD=/tmp/run/batman-dvpc.$RUN                    # node: provclient (root 0711; it drops to uid 471)
# pr_pc_place: provclient-arm64 into $PCD (root 0711, made without -p: a pre-existing dir is refused), sha checked
# against the tools' SHA256SUMS. tmpfs: again after every reboot.
pr_pc_place(){
	local s
	(cd "$TOOLS" && sha256sum -c --quiet SHA256SUMS) || { no "$TOOLS/SHA256SUMS does not verify"; return 1; }
	s=$(sha256sum < "$TOOLS/provclient-arm64" | cut -c1-64)
	q "mkdir -p -m 0700 /tmp/run/batman-dv"
	scp -q $SSHO "$TOOLS/provclient-arm64" root@$NODE:/tmp/run/batman-dv/pc.$RUN.upload || { no "provclient upload"; return 1; }
	[ "$(q "set -e; mkdir -m 0711 $PCD; mv /tmp/run/batman-dv/pc.$RUN.upload $PCD/provclient; chown root:root $PCD $PCD/provclient; chmod 0755 $PCD/provclient; [ \"\$(sha256sum < $PCD/provclient | cut -c1-64)\" = $s ] && echo PCOK")" = PCOK ] \
		|| { q "rm -f /tmp/run/batman-dv/pc.$RUN.upload"; no "provclient placement in $PCD (pre-existing dir / sha)"; return 1; }
}
