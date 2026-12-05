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
#   tier B (the node loses its owner; D): the accepted path by the owner's key, the power cut and the full p6 are
#     device tests N1-N11 of the trace table; their daily-validation unit needs the bench base state (prov-bench-s0-254)
#     and is listed in daily-validation.sh as not written yet.
# An image without the feature makes the suite print ONE line "FAIL pre-owner-reset image: <node> runs <version>".
# Tools: DV_PROV_TOOLS / DV_PROV_TOOLS_WSL (scripts/dv-provclient-tools.sh), a provclient that knows `reset`.
OR_SSHO=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -o ConnectTimeout=8)
OR_TOOLS=${DV_PROV_TOOLS:-/c/Users/yello/batman-dv-tools/prov}; OR_TOOLS_WSL=${DV_PROV_TOOLS_WSL:-/home/yello/batman-dv-tools/prov}
OR_SETTLE=${OR_SETTLE:-20}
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
chk_reset_refuse_255() {
	local n r=0 v s pcd kd b a o out
	[ $# -gt 0 ] || { echo "FAIL no node given"; return 1; }
	(cd "$OR_TOOLS" && sha256sum -c --quiet SHA256SUMS) || { echo "FAIL $OR_TOOLS/SHA256SUMS does not verify"; return 1; }
	s=$(sha256sum < "$OR_TOOLS/provclient-arm64" | cut -c1-64)
	for n in "$@"; do
		v=$(or_ssh "$n" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; grep -c "factory reset committed" /usr/bin/batman-provhelper')
		[ -n "$v" ] || { echo "FAIL $n: not reachable"; r=1; continue; }
		[ "$(sed -n 2p <<< "$v")" -ge 1 ] 2>/dev/null || { echo "FAIL pre-owner-reset image: $n runs $(head -1 <<< "$v")"; r=1; continue; }
		# the tool: a directory of its own made by mktemp (#280), root 0711, the binary's hash checked on the node
		pcd=$(or_ssh "$n" 20 'mkdir -p -m 0700 /tmp/run/batman-dv && d=$(mktemp -d /tmp/run/batman-dv/orpc.XXXXXX) && chmod 0711 $d && echo $d')
		case "$pcd" in /tmp/run/batman-dv/orpc.??????) ;; *) echo "FAIL $n: no directory for the bench tool [$pcd]"; r=1; continue ;; esac
		timeout 120 ssh "${OR_SSHO[@]}" "root@$n" "cat > $pcd/provclient && chmod 0755 $pcd/provclient" < "$OR_TOOLS/provclient-arm64"
		[ "$(or_ssh "$n" 20 "sha256sum < $pcd/provclient | cut -c1-64")" = "$s" ] || { echo "FAIL $n: the bench tool did not arrive whole"; or_ssh "$n" 20 "rm -rf $pcd"; r=1; continue; }
		# the key of this run: made in WSL, 0600 in a 0700 directory of its own, removed at the end
		kd=$(or_wsl sh -c 'umask 077; mkdir -p ~/.batman-dv && mktemp -d ~/.batman-dv/or.XXXXXX' | tr -d '\r')
		case "$kd" in /home/*/.batman-dv/or.??????) ;; *) echo "FAIL $n: no key directory in WSL [$kd]"; or_ssh "$n" 20 "rm -rf $pcd"; r=1; continue ;; esac
		if or_wsl "$OR_TOOLS_WSL/provclient-amd64" keygen "$kd/k.pem" | tr -d '\r' | grep -qE '^[0-9a-f]{130}$'; then
			b=$(or_snap "$n" "$pcd" "$kd/k.pem")
			o=$(or_pc "$n" "$pcd" "$kd/k.pem" reset)
			sleep "$OR_SETTLE"
			a=$(or_snap "$n" "$pcd" "$kd/k.pem")
			out=$(or_judge_refuse "$o" "$b" "$a")
		else out="FAIL no key for this run (provclient keygen)"; fi
		or_wsl rm -rf "$kd"; or_ssh "$n" 20 "rm -rf $pcd"
		[ -z "$(or_ssh "$n" 20 "ls -d $pcd 2>/dev/null")" ] || out="$out
FAIL the bench tool's directory is still on the node"
		echo "$out" | sed -E "s/^(FAIL|PASS) /\1 $n: /"
		grep -q '^FAIL' <<< "$out" && r=1; grep -q '^PASS' <<< "$out" || r=1
	done
	return $r
}
