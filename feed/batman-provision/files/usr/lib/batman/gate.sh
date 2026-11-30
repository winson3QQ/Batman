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
#   web       uhttpd rpcd ttyd tailscale dpp-handler     valid (the web doors, the tailnet, a wireless writer:
#                                                        security re-review r3 B MINOR-4 / A m1)
#   om        openmanetd                                 valid f7 f1 factory-pending (address reservation)
#   payload   dockerd batman-ots-firstload batman-payload-*   valid f7 (the trial checks the payload)
#
# Paths are fixed (#280: no trust root from the environment).
. /usr/lib/batman/rundir.sh

_bg_class() {
	case "$1" in
	dropbear) echo ssh ;;
	uhttpd | rpcd | ttyd | tailscale | dpp-handler) echo web ;;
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
	valid:3 | factory-pending:3 | f1:3 | f7:3) echo "$3" ;;
	f5:4) echo f5 ;;
	*) echo deny:malformed ;;
	esac
}

batman_gate() {
	local cls code
	cls=$(_bg_class "$1")
	[ "$cls" = none ] && return 0
	code=$(_bg_code)
	case "$cls:$code" in
	ssh:valid | web:valid | om:valid | om:f7 | om:f1 | om:factory-pending | payload:valid | payload:f7) return 0 ;;
	ssh:deny:*) ;;
	ssh:*) _bg_bench && return 0 ;;
	esac
	logger -t batman-gate "$1 refused: verdict $code" 2>/dev/null
	return 1
}
