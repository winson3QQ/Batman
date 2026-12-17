# shellcheck shell=sh disable=SC3043   # busybox ash has local
# /usr/lib/batman/gate.sh — the #255 service gate (docs/design/255-state-layout.md §6.2). `batman_gate <service>`:
# rc 0 = this service may start / reload now, rc 1 = refused (logged). Sourced by /etc/rc.common before
# start_service / reload_service and by batman-ots-firstload's boot().
#
# It reads RUNDIR `converged` (this boot's boot_id) and `verdict` ("v1 <boot_id> <code> [<reason>]", written by
# batman-provhelper --converge). Missing, another boot's, malformed, a symlink, or an unusable RUNDIR -> refused
# (fail closed). Services not in the table are not gated (network, wpad, mesh11sd, provd ...: the wireless secrets
# are the carried keys' job, design §6.2).
#
#   ssh       dropbear                                   valid; a bench rom: every verdict (lab keys only)
#   web       rpcd tailscale                             valid (rpcd: the local ubus plugins openmanetd needs, no
#                                                        network listener of its own; the tailnet: security re-review
#                                                        r3 B MINOR-4 / A m1)
#   off       dpp-handler uhttpd ttyd                    never. dpp-handler: its wizard writes the wireless at runtime
#                                                        (SL-2 §6.1). uhttpd, ttyd: #439 — a node runs no web server
#                                                        in any verdict, on any rom (docs/design/439-web-services.md
#                                                        §4.2; management and status go through the App)
#   om        openmanetd                                 valid f1 factory-pending (wizard off; its address reservation is deferred since #554, #463)
#   payload   dockerd batman-ots-firstload batman-payload-*   valid, and the data partition usable (#255 SL-4:
#                                                        /opt/batdata mounted and no batman-storage.crit — dockerd's
#                                                        data-root is on it; started without it, dockerd built a
#                                                        new data-root on the overlay)
#
# `batman_wireless_gate <radio>` (SL-2 §6.1): asked by the rom netifd-wireless.sh setup dispatch before a radio comes
# up (teardown never asks). rc 0 when the image has no batconverge (/rom or /etc: a v1.6 image is not gated), or
# RUNDIR/wireless-verified is one line "<this boot_id> <sha256>" written by the S11 read-back, /tmp/.uci/wireless is
# absent or 0 bytes (uci commit leaves 0 bytes; netifd's uci view adds the staged delta), and /etc/config/wireless
# (a regular file) still hashes to that sha256. Anything else refuses: the radio stays down this boot (fail closed;
# a runtime change of the wireless file never comes on the air until S11 rewrites it from R at the next boot).
# It reads neither `converged` nor `verdict` (stage 2 changing the verdict must not refuse a radio).
#
# Paths are fixed (#280: no trust root from the environment).
. /usr/lib/batman/rundir.sh

_bg_class() {
	case "$1" in
	dropbear) echo ssh ;;
	rpcd | tailscale) echo web ;;
	dpp-handler | uhttpd | ttyd) echo off ;;
	openmanetd) echo om ;;
	dockerd | batman-ots-firstload | batman-payload-*) echo payload ;;
	*) echo none ;;
	esac
}

_bg_bench() { grep -qx 'BATMAN_BENCH_TRUST=T' /rom/etc/batman-build 2>/dev/null; }

# _bg_line <file>: the file's single line (regular file, not a symlink, exactly one newline-terminated line)
_bg_line() {
	[ -f "$1" ] && [ ! -L "$1" ] || return 1
	[ "$(wc -l < "$1")" = 1 ] || return 1
	[ -z "$(tail -c 1 "$1")" ] || return 1   # last byte is the newline ($(...) drops it); busybox has no od
	head -n 1 "$1"
}

# _bg_code: this boot's settled verdict code, or "deny:<why>"
_bg_code() {
	local b c v
	batman_rundir 2>/dev/null || { echo deny:rundir; return; }
	b=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null)
	[ -n "$b" ] || { echo deny:boot_id; return; }
	c=$(_bg_line "$RUNDIR/converged") || { echo deny:not-converged; return; }
	[ "$c" = "$b" ] || { echo deny:not-converged; return; }
	v=$(_bg_line "$RUNDIR/verdict") || { echo deny:no-verdict; return; }
	set -f
	# shellcheck disable=SC2086
	set -- $v
	set +f
	[ "$1" = v1 ] || { echo deny:malformed; return; }
	[ "$2" = "$b" ] || { echo deny:stale; return; }
	case "$3:$#" in
	valid:3 | factory-pending:3 | f1:3) echo "$3" ;;
	f5:4) echo f5 ;;
	*) echo deny:malformed ;;
	esac
}

# _bg_data_ok: /opt/batdata is mounted and batdata-mount left no verdict against it this boot (p6.sh). The run dir
# was already checked by _bg_code. Fail closed: anything at the crit path counts, a symlink included.
_bg_data_ok() {
	[ -e "$RUNDIR/batman-storage.crit" ] || [ -L "$RUNDIR/batman-storage.crit" ] && return 1
	awk '$2=="/opt/batdata"{f=1} END{exit !f}' /proc/mounts 2>/dev/null
}

batman_gate() {
	local cls code
	cls=$(_bg_class "$1")
	[ "$cls" = none ] && return 0
	code=$(_bg_code)
	case "$cls:$code" in
	payload:valid)
		_bg_data_ok && return 0
		logger -t batman-gate "$1 refused: the data partition is not usable (see halow-status)" 2>/dev/null
		return 1 ;;
	ssh:valid | web:valid | om:valid | om:f1 | om:factory-pending) return 0 ;;
	ssh:deny:*) ;;
	off:*)
		# not a matter of the verdict: say so (a "refused: verdict valid" line reads like a fault)
		logger -t batman-gate "$1 refused: this service does not run on a node" 2>/dev/null
		return 1 ;;
	ssh:*) _bg_bench && return 0 ;;
	esac
	logger -t batman-gate "$1 refused: verdict $code" 2>/dev/null
	return 1
}

# _bw_sha <file>: the sha256 of a regular file (not a symlink); rc 1 otherwise
_bw_sha() {
	[ -f "$1" ] && [ ! -L "$1" ] || return 1
	# shellcheck disable=SC2046   # split the output into hash and name
	set -- $(sha256sum "$1" 2>/dev/null)
	[ -n "${1:-}" ] || return 1
	echo "$1"
}

batman_wireless_gate() {
	local radio="$1" b v h why
	[ -e /rom/etc/init.d/batconverge ] || [ -e /etc/init.d/batconverge ] || return 0
	if ! batman_rundir 2>/dev/null; then
		why=rundir
	elif ! b=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null) || [ -z "$b" ]; then
		why=boot_id
	elif ! v=$(_bg_line "$RUNDIR/wireless-verified"); then
		why=not-verified
	else
		set -f
		# shellcheck disable=SC2086
		set -- $v
		set +f
		if [ $# != 2 ] || [ "$1" != "$b" ]; then
			why=not-verified
		elif [ -L /tmp/.uci/wireless ] || [ -s /tmp/.uci/wireless ]; then
			why=staged
		elif ! h=$(_bw_sha /etc/config/wireless) || [ "$h" != "$2" ]; then
			why=changed
		else
			return 0
		fi
	fi
	logger -t batman-gate "wireless $radio refused: $why" 2>/dev/null
	return 1
}
