# shellcheck shell=bash
# scripts/dv/owner-reset-255.sh — #255 item 7, the minimal owner factory reset (docs/design/255-owner-reset.md §19,
# traceability table docs/design/255-owner-reset-trace.md), sourced by daily-validation.sh. Each function prints
# PASS / FAIL lines and returns non-zero on any FAIL (or on no PASS).
#   tier A (no state change when the node is right):
#     chk_reset_refuse_255 <node...>   a `reset` signed by a key made for this run (never the node's owner) is refused
#                                      by the helper, and 20 s later — past the 5 s reboot delay and its 10 s retry —
#                                      the node is the same: boot id, verdict, record state / generation / owners,
#                                      no "factory reset committed" line (trace row N7).
#                                      The bench tool runs on the node as uid 471 (the place of provd); the key that
#                                      signs stays in WSL. A node that ACCEPTS the request loses its owner: that is
#                                      the fault this unit exists to catch, and it says so.
#   tier B (the node loses its owner; D):
#     chk_reset_owner_255 <node>       the accepted path, end to end, with keys made for this run (trace row N1):
#                                      claim the node -> `reset` signed by that owner -> the node reboots, the finisher
#                                      runs -> unclaimed (`f1`), no owner in the record, nothing in p6 `log/` is older
#                                      than this boot (the node rewrites the same filenames within a minute, so only
#                                      age is evidence) and factory-reset.log's last line is this run's `kind=owner`
#                                      -> the same card can be claimed again -> reset again, so the node ends as it
#                                      began.
#                                      Base state: an UNCLAIMED node (`f1`) whose claim secret is on the card (a file
#                                      node; a chip node's claim code is only on its label, so it is driven by hand).
#                                      Nothing here is undone by the unit: it is destructive on purpose and the node is
#                                      left unclaimed, which is where it started.
#     The power cut, the full p6, the killed helper and the App's half are device tests N2-N11 of the trace table, run
#     by hand from the private runbook (they need the plug, a 50,000-file p6, signals and a phone).
# An image without the feature makes the suite print ONE line "FAIL pre-owner-reset image: <node> runs <version>".
# Tools: DV_PROV_TOOLS / DV_PROV_TOOLS_WSL (scripts/dv-provclient-tools.sh), a provclient that knows `reset`.
# A claim installs R's SSH host keys, so a node's host key legitimately changes in the middle of this unit. With the
# caller's own known_hosts (and accept-new) every ssh after the claim then dies on "REMOTE HOST IDENTIFICATION HAS
# CHANGED" and the unit reads a live node as gone — on 2026-12-06 that left 47ee claimed by a key the run's own
# cleanup had already deleted. The node is reached over link-local on a bench, and its host key is expected to change
# here, so this unit keeps no host-key memory at all rather than a stale one.
OR_SSHO=(-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=8)
OR_TOOLS=${DV_PROV_TOOLS:-/c/Users/yello/batman-dv-tools/prov}; OR_TOOLS_WSL=${DV_PROV_TOOLS_WSL:-/home/yello/batman-dv-tools/prov}
OR_SETTLE=${OR_SETTLE:-20}
OR_BOOTWAIT=${OR_BOOTWAIT:-180}   # a reboot and the convergence that follows it, per N1 / N4 (38-70 s measured)
# shellcheck source=scripts/dv/mac-255.sh
. "$(dirname "${BASH_SOURCE[0]}")/mac-255.sh"   # every SIGN relay also relays MAC lines (scripts/lint-mac-255.sh)
or_ssh() { local n=$1 t=$2; shift 2; timeout "$t" ssh "${OR_SSHO[@]}" "root@$n" "$@" | tr -d '\r'; }
or_wsl() { MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- "$@"; }
# or_pc <node> <provclient dir on the node> <key file in WSL> <op> [args]: provclient on the node; its SIGN lines are
# answered by the WSL signer (the loop the v1.6 prov harness used, without its claim and update parts)
or_pc() {
	local n=$1 pcd=$2 key=$3 f W line sig out="" mf; shift 3
	mf=$(mac_arg "${1:-}" "${key%/*}" "$n" "${OR_SSHO[@]}")   # empty for every op this unit sends (no claim)
	f=$(mktemp -d)/p; mkfifo "$f" || return 1
	# stderr dropped: a signer that is still starting when an unsigned op (info) has already ended is killed below and
	# may complain about the key file after it is removed; a signer that really fails gives no SIG -> "ERR" -> no RESULT
	coproc ORSIGN { or_wsl "$OR_TOOLS_WSL/provclient-amd64" sign "$key" $mf 2>/dev/null; }
	exec {W}<>"$f"
	while IFS= read -r line; do
		line=$(printf '%s' "$line" | tr -d '\r')
		case "$line" in
			SIGN\ *|MAC\ *) echo "$line" >&"${ORSIGN[1]}"; IFS= read -r -t 30 sig <&"${ORSIGN[0]}" || sig=ERR; printf '%s\n' "$sig" | tr -d '\r' >&"$W" ;;
			*) out="$out$line
" ;;
		esac
	done < <(timeout 90 ssh "${OR_SSHO[@]}" "root@$n" "PROVCLIENT_TIMEOUT_S=40 $pcd/provclient node $*" < "$f" 2>&1)
	exec {W}>&-; kill "${ORSIGN_PID:-}" 2>/dev/null; rm -rf "${f%/p}"
	mac_done "$mf"
	printf '%s' "$out"
}
# or_snap <node> <provclient dir> <key>: one line of what a refused request must leave alone
or_snap() {
	local n=$1 i s
	i=$(or_pc "$n" "$2" "$3" info | sed -n 's/^RESULT info.state code=0 state=\([a-z]*\) gen=\([0-9]*\) owners=\([0-9]*\).*/state=\1 gen=\2 owners=\3/p')
	s=$(or_ssh "$n" 20 '. /usr/lib/batman/rundir.sh; echo "boot=$(cat /proc/sys/kernel/random/boot_id) verdict=$(cut -d" " -f2- $RUNDIR/verdict | tr " " ,) commits=$(logread | grep -c "factory reset committed")"')
	echo "$s info:[${i:-none}]"
}
# or_judge_refuse <provclient output of the reset> <snap before> <snap after>: the PASS / FAIL lines (no node access:
# scripts/dv/test-owner-reset-255.sh drives it with good and bad cases)
or_judge_refuse() {
	local r=$1 b=$2 a=$3 code k
	code=$(sed -n 's/^RESULT reset code=\([0-9]*\).*/\1/p' <<< "$r" | head -1)
	if [ -z "$code" ]; then
		if grep -qiE 'unknown op|usage' <<< "$r"; then echo "FAIL the bench tool does not know reset: rebuild the tools (scripts/dv-provclient-tools.sh)"
		else echo "FAIL no answer to the reset: [$(tr '\n' '|' <<< "$r" | cut -c1-160)]"; fi
	elif [ "$code" = 0 ]; then echo "FAIL a reset signed by a key that is not the owner's was ACCEPTED (code 0): this node has lost its owner"
	else echo "PASS a reset signed by a key that is not the owner's is refused (code $code)"; fi
	case "$b" in *"boot="*"verdict="*"commits="*"info:[state="*) ;; *) echo "FAIL the state before the request was not read: [$b]"; return 0 ;; esac
	for k in boot verdict commits; do
		[ "$(sed -n "s/.*\b$k=\([^ ]*\).*/\1/p" <<< "$b")" = "$(sed -n "s/.*\b$k=\([^ ]*\).*/\1/p" <<< "$a")" ] &&
			echo "PASS $k unchanged $OR_SETTLE s after the request" || echo "FAIL $k changed: [$(sed -n "s/.*\b$k=\([^ ]*\).*/\1/p" <<< "$b")] -> [$(sed -n "s/.*\b$k=\([^ ]*\).*/\1/p" <<< "$a")]"
	done
	[ "${b#*info:}" = "${a#*info:}" ] && echo "PASS the record is unchanged: ${b#*info:}" || echo "FAIL the record changed: ${b#*info:} -> ${a#*info:}"
}
# or_tools_ok: the tool directory verifies against its own SHA256SUMS; prints the arm64 binary's hash
or_tools_ok() {
	(cd "$OR_TOOLS" && sha256sum -c --quiet SHA256SUMS) >/dev/null 2>&1 || return 1
	sha256sum < "$OR_TOOLS/provclient-arm64" | cut -c1-64
}
# or_image_ok <node>: the node runs an image that has the feature; prints nothing, or the FAIL line
or_image_ok() {
	local v; v=$(or_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; grep -c "factory reset committed" /usr/bin/batman-provhelper')
	[ -n "$v" ] || { echo "FAIL $1: not reachable"; return 1; }
	[ "$(sed -n 2p <<< "$v")" -ge 1 ] 2>/dev/null || { echo "FAIL pre-owner-reset image: $1 runs $(head -1 <<< "$v")"; return 1; }
}
# or_prep_node <node> <arm64 hash>: the tool on the node, in a directory of its own made by mktemp (#280), root 0711,
# its hash checked ON the node. Prints the directory, or a FAIL line and nothing else.
or_prep_node() {
	local n=$1 s=$2 pcd
	pcd=$(or_ssh "$n" 20 'mkdir -p -m 0700 /tmp/run/batman-dv && d=$(mktemp -d /tmp/run/batman-dv/orpc.XXXXXX) && chmod 0711 $d && echo $d')
	case "$pcd" in /tmp/run/batman-dv/orpc.??????) ;; *) echo "FAIL $n: no directory for the bench tool [$pcd]"; return 1 ;; esac
	timeout 120 ssh "${OR_SSHO[@]}" "root@$n" "cat > $pcd/provclient && chmod 0755 $pcd/provclient" < "$OR_TOOLS/provclient-arm64"
	[ "$(or_ssh "$n" 20 "sha256sum < $pcd/provclient | cut -c1-64")" = "$s" ] || {
		echo "FAIL $n: the bench tool did not arrive whole"; or_ssh "$n" 20 "rm -rf $pcd"; return 1; }
	echo "$pcd"
}
# or_prep <node> <arm64 hash>: or_prep_node plus a key directory in WSL (0600 keys in a 0700 directory of its own),
# printing "<node dir> <WSL dir>". Prints a FAIL line and nothing else when a step fails.
or_prep() {
	local n=$1 s=$2 pcd kd
	pcd=$(or_prep_node "$n" "$s"); case "$pcd" in /tmp/run/batman-dv/orpc.??????) ;; *) echo "$pcd"; return 1 ;; esac
	kd=$(or_wsl sh -c 'umask 077; mkdir -p ~/.batman-dv && mktemp -d ~/.batman-dv/or.XXXXXX' | tr -d '\r')
	case "$kd" in /home/*/.batman-dv/or.??????) ;; *) echo "FAIL $n: no key directory in WSL [$kd]"; or_ssh "$n" 20 "rm -rf $pcd"; return 1 ;; esac
	echo "$pcd $kd"
}
# or_unprep <node> <node dir> <WSL dir>: removes both and says so if the node's one survives
or_unprep() {
	or_wsl rm -rf "$3"; or_ssh "$1" 20 "rm -rf $2"
	[ -z "$(or_ssh "$1" 20 "ls -d $2 2>/dev/null")" ] || echo "FAIL the bench tool's directory is still on the node"
}
chk_reset_refuse_255() {
	local n r=0 s pcd kd p b a o out
	[ $# -gt 0 ] || { echo "FAIL no node given"; return 1; }
	s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; return 1; }
	for n in "$@"; do
		out=$(or_image_ok "$n") || { echo "$out"; r=1; continue; }
		p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; r=1; continue ;; esac
		pcd=${p% *}; kd=${p#* }
		if or_wsl "$OR_TOOLS_WSL/provclient-amd64" keygen "$kd/k.pem" | tr -d '\r' | grep -qE '^[0-9a-f]{130}$'; then
			b=$(or_snap "$n" "$pcd" "$kd/k.pem")
			o=$(or_pc "$n" "$pcd" "$kd/k.pem" reset)
			sleep "$OR_SETTLE"
			a=$(or_snap "$n" "$pcd" "$kd/k.pem")
			out=$(or_judge_refuse "$o" "$b" "$a")
		else out="FAIL no key for this run (provclient keygen)"; fi
		out="$out
$(or_unprep "$n" "$pcd" "$kd")"
		out=$(grep -v '^$' <<< "$out")
		echo "$out" | sed -E "s/^(FAIL|PASS) /\1 $n: /"
		grep -q '^FAIL' <<< "$out" && r=1; grep -q '^PASS' <<< "$out" || r=1
	done
	return $r
}

# --- tier B: the accepted path (trace row N1) -------------------------------------------------------------------
# or_wait <node> <verdict word> <seconds>: waits for the node to answer with that verdict (it reboots in between, so
# "not reachable" is expected for a while). Prints the verdict it ended on and how long it took; the PASS / FAIL word
# is or_judge_wait's, not this function's. RUNDIR/verdict is "<format> <boot id> <word>", so the word is field 3.
or_wait() {
	local n=$1 want=$2 t=$3 i=0 v=
	while [ "$i" -lt "$t" ]; do
		# 25 s, not 10: after a reboot the node takes a new address and resolving <host>.local can itself eat the
		# whole budget — on 2026-12-06 every poll timed out for 180 s while an or_pc call (90 s) answered at once.
		v=$(or_ssh "$n" 25 '. /usr/lib/batman/rundir.sh; cut -d" " -f3 $RUNDIR/verdict 2>/dev/null' 2>/dev/null)
		[ "$v" = "$want" ] && { echo "$want after ${i}s"; return 0; }
		sleep 5; i=$((i+5))
	done
	echo "${v:-no answer} after ${i}s (wanted $want)"; return 1
}
# or_node_tool <node> <arm64 hash>: the tool again after a reboot. The node's own directory is under /tmp, which is a
# tmpfs: every reboot in this unit takes the tool with it, and a missing tool must never read as a refused request.
or_node_tool() {
	local p; p=$(or_prep_node "$1" "$2"); case "$p" in /tmp/run/batman-dv/orpc.??????) printf '%s' "$p"; return 0 ;; esac
	echo "FAIL the bench tool could not be put back after the reboot: $p" >&2; return 1
}
# or_state <node> <node dir> <key>: "state=<s> gen=<g> owners=<n>" from the record, or "none"
or_state() {
	or_pc "$1" "$2" "$3" info | sed -n 's/^RESULT info.state code=0 state=\([a-z]*\) gen=\([0-9]*\) owners=\([0-9]*\).*/state=\1 gen=\2 owners=\3/p' | head -1
}
# or_ak <node>: /etc/dropbear/authorized_keys as evidence without key material — one line per key, "<type> <first 12
# hex of the blob's sha256> <comment>". Trace row N10 (FR-N10): the owner's own SSH key must not survive the reset.
# At a `valid` verdict that file is R's list exactly; the bench rom's lab keys are carried only while the verdict is
# NOT valid (feed/batman-prov/src/ckeys/desired.go labKeys, rstore/authcfg.go), so an owner key is distinguishable
# on a bench card too.
or_ak() { or_ssh "$1" 20 'for f in /etc/dropbear/authorized_keys; do [ -e "$f" ] || { echo "(no authorized_keys)"; continue; }; while read -r t b c; do [ -n "$t" ] || continue; printf "%s %s %s\n" "$t" "$(printf "%s" "$b" | sha256sum | cut -c1-12)" "${c:-(no comment)}"; done < "$f"; done'; }

# the judges are pure (no node): scripts/dv/test-owner-reset-255.sh drives each with a good and a bad case
# or_judge_code <verb> <what> <provclient output>: the verb was answered with code 0
or_judge_code() {
	local v=$1 w=$2 code; code=$(sed -n "s/^RESULT $v code=\([0-9]*\).*/\1/p" <<< "$3" | head -1)
	if [ -z "$code" ]; then echo "FAIL $w: no answer to $v: [$(tr '\n' '|' <<< "$3" | cut -c1-160)]"
	elif [ "$code" = 0 ]; then echo "PASS $w: $v code 0"
	else echo "FAIL $w: $v was refused (code $code)"; fi
}
# or_judge_sshkey <ssh_keys.set output> <the key's digest> <or_ak before the set> <after the set> <after the reset>:
# FR-N10's claim that the owner's own SSH key does not survive the factory reset. Four checks, in this order, because
# the last one only means something if the ones before it held:
#   1. negative control: the key is NOT in authorized_keys before ssh_keys.set (otherwise the run proves nothing);
#   2. the verb was accepted;
#   3. it really reached authorized_keys;
#   4. it is gone after the reset — and when 3 did not hold this says "no evidence", never PASS. (A judge that
#      passed on an absent key is exactly the fault found on 2026-12-06: ssh_keys.set had been refused with code 20
#      because the key line reached the node as three arguments, and the run still read as a pass.)
or_judge_sshkey() {
	local o=$1 d=$2 b=$3 a=$4 r=$5 code
	if [ -z "$d" ]; then echo "FAIL the owner's ssh key: no key was made for this run"; return; fi
	grep -q "$d" <<< "$b" && echo "FAIL the owner's ssh key: it is in authorized_keys BEFORE ssh_keys.set, so this run proves nothing" ||
		echo "PASS the owner's ssh key is not in authorized_keys before ssh_keys.set (negative control)"
	code=$(sed -n 's/^RESULT ssh_keys.set code=\([0-9]*\).*/\1/p' <<< "$o" | head -1)
	if [ -z "$code" ]; then echo "FAIL the owner's ssh key: no answer to ssh_keys.set: [$(tr '\n' '|' <<< "$o" | cut -c1-160)]"
	elif [ "$code" = 0 ]; then echo "PASS ssh_keys.set code 0"
	else echo "FAIL the owner's ssh key: ssh_keys.set was refused (code $code)"; fi
	grep -q "$d" <<< "$a" && echo "PASS the owner's ssh key reached authorized_keys" ||
		echo "FAIL the owner's ssh key did not reach authorized_keys: [$(tr '\n' '|' <<< "$a" | cut -c1-160)]"
	if ! grep -q "$d" <<< "$a"; then echo "FAIL no evidence either way: the key was never in authorized_keys, so its absence after the reset proves nothing"
	elif grep -q "$d" <<< "$r"; then echo "FAIL THE OWNER'S SSH KEY SURVIVED THE FACTORY RESET: [$(tr '\n' '|' <<< "$r" | cut -c1-160)]"
	else echo "PASS the owner's ssh key was in authorized_keys and is gone after the factory reset"; fi
}
# or_judge_wait <what> <or_wait's line> <its rc>: a wait that ended on the wanted verdict
or_judge_wait() {
	[ "$3" = 0 ] && echo "PASS $1 ($2)" || echo "FAIL $1: $2"
}
# or_judge_r3 <verdict line> <state line> <p6 log/ ages> <how many files before> <factory-reset.log before>
# <... after> <this boot's helper lines>: the node after the finisher.
# p6 `log/` is NOT bare by the time this runs — within a minute of the reboot the node writes boot-reasons.log and the
# rest again, under the same names — so a name that is back proves nothing. What is judged is AGE: the finisher ran in
# this boot, so nothing in log/ may be older than this boot. The ages come from the node as "uptime=<s>" and one
# "age=<s> <name>" per file (OR_AGE_SLACK seconds of slack for the clock the node sets while booting).
or_judge_r3() {
	local v=$1 s=$2 ag=$3 nb=$4 frb=$5 fra=$6 lg=$7 up old= a f
	case "$v" in "f1 after"*) echo "PASS the node is unclaimed after the reboot ($v)" ;; *) echo "FAIL the node did not reach f1: $v" ;; esac
	case "$s" in *"state=unclaimed"*"owners=0"*) echo "PASS the record has no owner ($s)" ;; *) echo "FAIL the record still has an owner: [${s:-none}]" ;; esac
	up=$(sed -n 's/^uptime=\([0-9]*\).*/\1/p' <<< "$ag" | head -1)
	if [ -z "$up" ] || ! grep -q '^age=' <<< "$ag"; then echo "FAIL p6 log/ could not be read: [$(tr '\n' '|' <<< "$ag" | cut -c1-120)]"
	else
		while read -r a f; do a=${a#age=}; [ -n "$f" ] || continue
			[ "$a" -gt $((up + ${OR_AGE_SLACK:-20})) ] 2>/dev/null && old="$old $f(${a}s)"
		done < <(grep '^age=' <<< "$ag")
		[ -z "$old" ] && echo "PASS p6 log/ was emptied: $nb file(s) before, nothing in it now is older than this boot (${up}s)" ||
			echo "FAIL p6 log/ still holds a file from before the reset (this boot is ${up}s old):$old"
	fi
	case "$fra" in *"factory-reset kind=owner"*)
		[ "$fra" != "$frb" ] && echo "PASS factory-reset.log records THIS reset (kind=owner, a new line)" ||
			echo "FAIL factory-reset.log's last line did not change: [$fra]" ;;
	*) echo "FAIL factory-reset.log's last line is [${fra:-empty}]" ;; esac
	grep -q "factory reset finished" <<< "$lg" && echo "PASS the helper logged the finish in this boot" ||
		echo "FAIL the helper's lines of this boot are [$(tr '\n' '|' <<< "$lg" | cut -c1-160)]"
}
# chk_reset_owner_255 <node>: tier B. Base state = an unclaimed file node; the node is left unclaimed.
# OR_KD is where the keys of the run are: if the run ends with the node still claimed, the directory is KEPT and said
# out loud, because the key in it is the only thing that can reset that node — without it the card has to be reflashed.
chk_reset_owner_255() {
	local n=$1 s p out=""
	[ $# = 1 ] || { echo "FAIL chk_reset_owner_255 takes one node"; return 1; }
	s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; return 1; }
	out=$(or_image_ok "$n") || { echo "$out"; return 1; }
	p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; return 1 ;; esac
	OR_PCD=${p% *}; OR_KD=${p#* }
	out=$(or_run_owner_255 "$n" "$OR_PCD" "$OR_KD" "$s")
	# the runner puts the tool back after every reboot (/tmp is a tmpfs), so the directory to remove is its last one
	case "$(sed -n 's/^OR-PCD //p' <<< "$out" | tail -1)" in /tmp/run/batman-dv/orpc.??????) OR_PCD=$(sed -n 's/^OR-PCD //p' <<< "$out" | tail -1) ;; esac
	out=$(grep -v '^OR-PCD ' <<< "$out")
	if grep -q 'OR-STILL-CLAIMED' <<< "$out"; then
		out="${out//OR-STILL-CLAIMED/}
FAIL the node is left CLAIMED: its only owner key is $OR_KD/*.pem in WSL — reset the node with it (or the card has to be reflashed), then remove the directory"
		or_ssh "$n" 20 "rm -rf $OR_PCD"
	else
		out="$out
$(or_unprep "$n" "$OR_PCD" "$OR_KD")"
	fi
	out=$(grep -v '^$' <<< "$out")
	echo "$out" | sed -E "s/^(FAIL|PASS) /\1 $n: /"
	grep -q '^FAIL' <<< "$out" && return 1
	grep -q '^SKIP-REASON:' <<< "$out" && return 3
	grep -q '^PASS' <<< "$out" || return 1
	return 0
}
# or_run_owner_255 <node> <node dir> <WSL key dir> <arm64 hash>: the steps, with the tool already in place.
# Every reboot empties /tmp, so the tool is put back after each one (or_node_tool). A step that leaves the node claimed
# prints OR-STILL-CLAIMED, which is what keeps the key directory alive.
or_run_owner_255() {
	local n=$1 kd=$3 s=$4 ow en st v rc g1 g2 o osk lb frb akb aka pub pubd
	OR_PCD=$2   # a global: every reboot makes a new one and the caller removes the last
	# 1. the keys of this run: made in WSL, used for the claim and for the owner-op that follows it
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/owner.pem' > '$kd/owner.pub' && '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/enc.pem' > '$kd/enc.pub'" >/dev/null 2>&1
	ow=$(or_wsl cat "$kd/owner.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc.pub" | tr -d '\r')
	case "$ow$en" in [0-9a-f]*) ;; *) echo "FAIL no keys for this run (provclient keygen)"; return 0 ;; esac
	# the base state: unclaimed. A claimed node would lose its owner's claim without being asked.
	st=$(or_state "$n" "$OR_PCD" "$kd/owner.pem")
	case "$st" in *"state=unclaimed"*) echo "PASS the base state is an unclaimed node ($st)" ;;
		# #255 batch 3: a node someone else claimed (the phone, in a fleet run) is not ours to take: the unit did not
		# test, which is a SKIP with its reason, not a product FAIL; an unreadable state stays a FAIL
		*"state=member"*|*"state=claimed"*) echo "SKIP-REASON: needs an unclaimed file node; $n reads [${st}] (claimed; its owner is not checked — not taken over)"; return 0 ;;
		*) echo "FAIL chk_reset_owner_255 needs an unclaimed node: this one reads [${st:-none}]"; return 0 ;; esac
	# 2. claim it (the node's own claim secret answers the challenge; a chip node has none, so it is driven by hand)
	o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" claim "$ow" "$en")
	or_judge_code claim.verify "the claim with this run's key" "$o"
	grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the node was not claimed: nothing to reset"; return 0; }
	v=$(or_wait "$n" valid "$OR_BOOTWAIT"); rc=$?
	or_judge_wait "the claim reboots the node and it comes back valid" "$v" $rc
	OR_PCD=$(or_node_tool "$n" "$s") || { echo "OR-STILL-CLAIMED"; return 0; }
	echo "OR-PCD $OR_PCD"
	g1=$(or_state "$n" "$OR_PCD" "$kd/owner.pem")
	case "$g1" in *"state=claimed"*"owners=1"*) echo "PASS the node is claimed by this run's owner ($g1)" ;;
		*) echo "FAIL after the claim the record reads [${g1:-none}]"; echo "OR-STILL-CLAIMED"; return 0 ;; esac
	# 2b. the owner's own SSH key (trace row N10): install one, then the reset below has to take it away again.
	# or_pc puts its arguments into the remote shell unquoted (`provclient node $*`), so the key line — which has
	# spaces — is passed pre-quoted; unquoted it arrives as three arguments and the node answers ESchema (20).
	akb=$(or_ak "$n")
	or_wsl bash -c "umask 077; ssh-keygen -q -t ed25519 -N '' -C 'dv-reset-owner-255' -f '$kd/ssh' </dev/null" >/dev/null 2>&1
	pub=$(or_wsl cat "$kd/ssh.pub" 2>/dev/null | tr -d '\r')
	case "$pub" in ssh-ed25519\ *) pubd=$(printf '%s' "$pub" | awk '{printf "%s", $2}' | sha256sum | cut -c1-12) ;; *) pub=""; pubd="" ;; esac
	# its own variable: `o` is reused by the reset below, and on 2026-12-06 the judge was handed the reset's answer
	[ -n "$pubd" ] && osk=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" ssh-keys "'$pub'") || osk=""
	aka=$(or_ak "$n")
	# what the finisher will have to delete, read before the reset
	lb=$(or_ssh "$n" 20 'ls /opt/batdata/log/ 2>/dev/null'); frb=$(or_ssh "$n" 20 'tail -1 /opt/batdata/log/factory-reset.log 2>/dev/null')
	# 3. the owner's reset
	o=$(or_pc "$n" "$OR_PCD" "$kd/owner.pem" reset)
	or_judge_code reset "the owner's reset" "$o"
	grep -q '^RESULT reset code=0' <<< "$o" || { echo "OR-STILL-CLAIMED"; return 0; }
	grep -q "factory reset committed" <<< "$(or_ssh "$n" 20 'logread | grep "factory reset" | tail -3')" &&
		echo "PASS the helper logged the commit before the reboot" || echo "FAIL the commit was not logged before the reboot"
	# 4. the reboot and the finisher
	v=$(or_wait "$n" f1 "$OR_BOOTWAIT"); rc=$?
	OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back: the record cannot be read"; return 0; }
	echo "OR-PCD $OR_PCD"
	st=$(or_state "$n" "$OR_PCD" "$kd/owner.pem")
	# the ages come from `date -r <file>`, NOT `stat`: the node's BusyBox ash has no stat applet (2026-12-06 on 47ee,
	# "ash: stat: not found" left the whole probe silent and the judge read it as "log/ could not be read")
	or_judge_r3 "$v" "$st" \
		"$(or_ssh "$n" 25 'u=$(cut -d" " -f1 /proc/uptime | cut -d. -f1); t=$(date +%s); echo "uptime=$u"; for f in /opt/batdata/log/*; do [ -e "$f" ] && echo "age=$((t - $(date -r "$f" +%s))) ${f##*/}"; done')" \
		"$(grep -c . <<< "$lb")" "$frb" "$(or_ssh "$n" 20 'tail -1 /opt/batdata/log/factory-reset.log 2>/dev/null')" \
		"$(or_ssh "$n" 20 'logread | grep "factory reset" | tail -4')"
	or_judge_sshkey "$osk" "$pubd" "$akb" "$aka" "$(or_ak "$n")"
	[ "$rc" = 0 ] || return 0
	# 5. the same card can be claimed again, by another owner — and reset again, so the node ends where it began
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/owner2.pem' > '$kd/owner2.pub' && '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/enc2.pem' > '$kd/enc2.pub'" >/dev/null 2>&1
	ow=$(or_wsl cat "$kd/owner2.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc2.pub" | tr -d '\r')
	o=$(or_pc "$n" "$OR_PCD" "$kd/owner2.pem" claim "$ow" "$en")
	or_judge_code claim.verify "the second claim, by another owner" "$o"
	grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the card cannot be claimed again; the node is left unclaimed"; return 0; }
	v=$(or_wait "$n" valid "$OR_BOOTWAIT"); rc=$?
	or_judge_wait "the second claim reboots the node and it comes back valid" "$v" $rc
	OR_PCD=$(or_node_tool "$n" "$s") || { echo "OR-STILL-CLAIMED"; return 0; }
	echo "OR-PCD $OR_PCD"
	g2=$(or_state "$n" "$OR_PCD" "$kd/owner2.pem")
	# NOT judged: a bump of info.state's gen. That field is provstore.Record.Generation (node/readonly.go info.state,
	# key 2) and no writer ever sets it — the claim builds its record without it (node/sl3.go, provstore.Record{State:
	# Claimed, RadioManaged, ClaimedCounter, Owners, AdvOwnerKey}) — so it reads 0 on every claim. What does count the
	# claims is Record.ClaimedCounter, served by `info.counter`, which the bench provclient has no op for. The claim
	# generation in the helper's own log line ("claim committed to R generation N") is rstore's, not this field.
	# What IS judged here: the card takes a second, different owner, and that owner's key alone can reset it below.
	case "$g2" in *"state=claimed"*"owners=1"*) echo "PASS the card is claimed again, by this run's second owner ($g1 -> $g2)" ;;
		*) echo "FAIL after the second claim the record reads [${g2:-none}] (it was $g1)" ;; esac
	o=$(or_pc "$n" "$OR_PCD" "$kd/owner2.pem" reset)
	or_judge_code reset "the second owner's reset" "$o"
	grep -q '^RESULT reset code=0' <<< "$o" || { echo "OR-STILL-CLAIMED"; return 0; }
	v=$(or_wait "$n" f1 "$OR_BOOTWAIT"); rc=$?
	OR_PCD=$(or_node_tool "$n" "$s") || { echo "FAIL the tool could not be put back: the record cannot be read"; return 0; }
	echo "OR-PCD $OR_PCD"
	st=$(or_state "$n" "$OR_PCD" "$kd/owner2.pem")
	case "$rc:$st" in 0:*"state=unclaimed"*) echo "PASS the node is left as it was found: unclaimed ($v)" ;;
		*) echo "FAIL the node is not left unclaimed: $v [${st:-none}]"; echo "OR-STILL-CLAIMED" ;; esac
}
