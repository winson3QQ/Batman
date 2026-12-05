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
#                                      runs -> unclaimed (`f1`), no owner in the record, p6 `log/` holds only
#                                      factory-reset.log and its last line is this run's `kind=owner` -> the same card
#                                      can be claimed again -> reset again, so the node ends as it began.
#                                      Base state: an UNCLAIMED node (`f1`) whose claim secret is on the card (a file
#                                      node; a chip node's claim code is only on its label, so it is driven by hand).
#                                      Nothing here is undone by the unit: it is destructive on purpose and the node is
#                                      left unclaimed, which is where it started.
#     The power cut, the full p6, the killed helper and the App's half are device tests N2-N11 of the trace table, run
#     by hand from the private runbook (they need the plug, a 50,000-file p6, signals and a phone).
# An image without the feature makes the suite print ONE line "FAIL pre-owner-reset image: <node> runs <version>".
# Tools: DV_PROV_TOOLS / DV_PROV_TOOLS_WSL (scripts/dv-provclient-tools.sh), a provclient that knows `reset`.
OR_SSHO=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -o ConnectTimeout=8)
OR_TOOLS=${DV_PROV_TOOLS:-/c/Users/yello/batman-dv-tools/prov}; OR_TOOLS_WSL=${DV_PROV_TOOLS_WSL:-/home/yello/batman-dv-tools/prov}
OR_SETTLE=${OR_SETTLE:-20}
OR_BOOTWAIT=${OR_BOOTWAIT:-180}   # a reboot and the convergence that follows it, per N1 / N4 (38-70 s measured)
# shellcheck source=scripts/dv/mac-255.sh
. "$(dirname "${BASH_SOURCE[0]}")/mac-255.sh"   # every SIGN relay also relays MAC lines (scripts/lint-mac-255.sh)
or_ssh() { local n=$1 t=$2; shift 2; timeout "$t" ssh "${OR_SSHO[@]}" "root@$n" "$@" | tr -d '\r'; }
or_wsl() { MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- "$@"; }
# or_pc <node> <provclient dir on the node> <key file in WSL> <op> [args]: provclient on the node; its SIGN lines are
# answered by the WSL signer (the same loop as prov-254.sh pr_pc, without its claim and update parts)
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
# or_prep <node> <arm64 hash>: the tool on the node and a key directory in WSL, printing "<node dir> <WSL dir>".
# The tool goes in a directory of its own made by mktemp (#280), root 0711, and its hash is checked ON the node; the
# keys are made in WSL, 0600 in a 0700 directory of its own. Prints a FAIL line and nothing else when a step fails.
or_prep() {
	local n=$1 s=$2 pcd kd
	pcd=$(or_ssh "$n" 20 'mkdir -p -m 0700 /tmp/run/batman-dv && d=$(mktemp -d /tmp/run/batman-dv/orpc.XXXXXX) && chmod 0711 $d && echo $d')
	case "$pcd" in /tmp/run/batman-dv/orpc.??????) ;; *) echo "FAIL $n: no directory for the bench tool [$pcd]"; return 1 ;; esac
	timeout 120 ssh "${OR_SSHO[@]}" "root@$n" "cat > $pcd/provclient && chmod 0755 $pcd/provclient" < "$OR_TOOLS/provclient-arm64"
	[ "$(or_ssh "$n" 20 "sha256sum < $pcd/provclient | cut -c1-64")" = "$s" ] || {
		echo "FAIL $n: the bench tool did not arrive whole"; or_ssh "$n" 20 "rm -rf $pcd"; return 1; }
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
# "not reachable" is expected for a while). Prints the verdict it ended on and how long it took.
or_wait() {
	local n=$1 want=$2 t=$3 i=0 v=
	while [ "$i" -lt "$t" ]; do
		v=$(or_ssh "$n" 10 '. /usr/lib/batman/rundir.sh; cut -d" " -f2- $RUNDIR/verdict 2>/dev/null' 2>/dev/null)
		[ "$v" = "$want" ] && { echo "$want after ${i}s"; return 0; }
		sleep 5; i=$((i+5))
	done
	echo "${v:-no answer} after ${i}s (wanted $want)"; return 1
}
# or_state <node> <node dir> <key>: "state=<s> gen=<g> owners=<n>" from the record, or "none"
or_state() {
	or_pc "$1" "$2" "$3" info | sed -n 's/^RESULT info.state code=0 state=\([a-z]*\) gen=\([0-9]*\) owners=\([0-9]*\).*/state=\1 gen=\2 owners=\3/p' | head -1
}
# the judges are pure (no node): scripts/dv/test-owner-reset-255.sh drives each with a good and a bad case
# or_judge_code <verb> <what> <provclient output>: the verb was answered with code 0
or_judge_code() {
	local v=$1 w=$2 code; code=$(sed -n "s/^RESULT $v code=\([0-9]*\).*/\1/p" <<< "$3" | head -1)
	if [ -z "$code" ]; then echo "FAIL $w: no answer to $v: [$(tr '\n' '|' <<< "$3" | cut -c1-160)]"
	elif [ "$code" = 0 ]; then echo "PASS $w: $v code 0"
	else echo "FAIL $w: $v was refused (code $code)"; fi
}
# or_judge_r3 <verdict line> <state line> <p6 log listing> <last line of factory-reset.log> <helper log lines>:
# the node after the finisher — unclaimed, no owner, p6 emptied, this run's reset recorded
or_judge_r3() {
	local v=$1 s=$2 l=$3 fr=$4 lg=$5
	case "$v" in "f1 after"*) echo "PASS the node is unclaimed after the reboot ($v)" ;; *) echo "FAIL the node did not reach f1: $v" ;; esac
	case "$s" in *"state=unclaimed"*"owners=0"*) echo "PASS the record has no owner ($s)" ;; *) echo "FAIL the record still has an owner: [${s:-none}]" ;; esac
	[ "$(echo $l)" = factory-reset.log ] && echo "PASS p6 log/ holds only factory-reset.log" || echo "FAIL p6 log/ holds [$(echo $l | cut -c1-120)]"
	case "$fr" in *"factory-reset kind=owner"*) echo "PASS factory-reset.log records this reset (kind=owner)" ;; *) echo "FAIL factory-reset.log's last line is [${fr:-empty}]" ;; esac
	grep -q "factory reset committed" <<< "$lg" && grep -q "factory reset finished" <<< "$lg" &&
		echo "PASS the helper logged the commit and the finish" || echo "FAIL the helper's lines are [$(tr '\n' '|' <<< "$lg" | cut -c1-160)]"
}
# chk_reset_owner_255 <node>: tier B. Base state = an unclaimed file node; the node is left unclaimed.
chk_reset_owner_255() {
	local n=$1 s p pcd kd v st g1 o out=""
	[ $# = 1 ] || { echo "FAIL chk_reset_owner_255 takes one node"; return 1; }
	s=$(or_tools_ok) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; return 1; }
	out=$(or_image_ok "$n") || { echo "$out"; return 1; }
	p=$(or_prep "$n" "$s"); case "$p" in FAIL*) echo "$p"; return 1 ;; esac
	pcd=${p% *}; kd=${p#* }
	out=$(or_run_owner_255 "$n" "$pcd" "$kd")
	out="$out
$(or_unprep "$n" "$pcd" "$kd")"
	out=$(grep -v '^$' <<< "$out")
	echo "$out" | sed -E "s/^(FAIL|PASS) /\1 $n: /"
	grep -q '^FAIL' <<< "$out" && return 1; grep -q '^PASS' <<< "$out" || return 1
	return 0
}
# or_run_owner_255 <node> <node dir> <WSL key dir>: the steps, with the tool already in place
or_run_owner_255() {
	local n=$1 pcd=$2 kd=$3 ow en st v g1 g2 o
	# 1. the keys of this run: made in WSL, used for the claim and for the owner-op that follows it
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/owner.pem' > '$kd/owner.pub' && '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/enc.pem' > '$kd/enc.pub'" >/dev/null 2>&1
	ow=$(or_wsl cat "$kd/owner.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc.pub" | tr -d '\r')
	case "$ow$en" in [0-9a-f]*) ;; *) echo "FAIL no keys for this run (provclient keygen)"; return 0 ;; esac
	# the base state: unclaimed. A claimed node would lose its owner's claim without being asked.
	st=$(or_state "$n" "$pcd" "$kd/owner.pem")
	case "$st" in *"state=unclaimed"*) echo "PASS the base state is an unclaimed node ($st)" ;;
		*) echo "FAIL chk_reset_owner_255 needs an unclaimed node: this one reads [${st:-none}]"; return 0 ;; esac
	# 2. claim it (the node's own claim secret answers the challenge; a chip node has none, so it is driven by hand)
	o=$(or_pc "$n" "$pcd" "$kd/owner.pem" claim "$ow" "$en")
	or_judge_code claim.verify "the claim with this run's key" "$o"
	grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the node was not claimed: nothing to reset"; return 0; }
	echo "PASS the claim reboots the node: $(or_wait "$n" valid "$OR_BOOTWAIT")"
	g1=$(or_state "$n" "$pcd" "$kd/owner.pem"); echo "PASS claimed: $g1"
	# 3. the owner's reset
	o=$(or_pc "$n" "$pcd" "$kd/owner.pem" reset)
	or_judge_code reset "the owner's reset" "$o"
	# 4. the reboot and the finisher
	v=$(or_wait "$n" f1 "$OR_BOOTWAIT"); st=$(or_state "$n" "$pcd" "$kd/owner.pem")
	or_judge_r3 "$v" "$st" \
		"$(or_ssh "$n" 20 'ls /opt/batdata/log/ 2>/dev/null')" \
		"$(or_ssh "$n" 20 'tail -1 /opt/batdata/log/factory-reset.log 2>/dev/null')" \
		"$(or_ssh "$n" 20 'logread | grep "factory reset" | tail -4')"
	# 5. the same card can be claimed again, with a different owner — and reset again, so the node ends unclaimed
	or_wsl bash -c "umask 077; '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/owner2.pem' > '$kd/owner2.pub' && '$OR_TOOLS_WSL/provclient-amd64' keygen '$kd/enc2.pem' > '$kd/enc2.pub'" >/dev/null 2>&1
	ow=$(or_wsl cat "$kd/owner2.pub" | tr -d '\r'); en=$(or_wsl cat "$kd/enc2.pub" | tr -d '\r')
	o=$(or_pc "$n" "$pcd" "$kd/owner2.pem" claim "$ow" "$en")
	or_judge_code claim.verify "the second claim, by another owner" "$o"
	grep -q '^RESULT claim.verify code=0' <<< "$o" || { echo "FAIL the node cannot be claimed again: it is left unclaimed"; return 0; }
	echo "PASS the second claim reboots the node: $(or_wait "$n" valid "$OR_BOOTWAIT")"
	g2=$(or_state "$n" "$pcd" "$kd/owner2.pem")
	[ "${g2#*gen=}" != "${g1#*gen=}" ] && echo "PASS the second claim made a new generation ($g1 -> $g2)" ||
		echo "FAIL the generation did not change: $g1 -> $g2"
	o=$(or_pc "$n" "$pcd" "$kd/owner2.pem" reset)
	or_judge_code reset "the second owner's reset" "$o"
	v=$(or_wait "$n" f1 "$OR_BOOTWAIT"); st=$(or_state "$n" "$pcd" "$kd/owner2.pem")
	case "$v $st" in "f1 after"*"state=unclaimed"*) echo "PASS the node is left as it was found: unclaimed ($v)" ;;
		*) echo "FAIL the node is not left unclaimed: $v [${st:-none}]" ;; esac
}
