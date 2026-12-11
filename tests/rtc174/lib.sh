# shellcheck shell=bash
# tests/rtc174/lib.sh — shared harness for the #174 script tests (sourced by bash).
#
# The node runs busybox 1.36.1 with the applets in openwrt-busybox-applets.txt. A test host's busybox has more of
# them, and a static busybox (Ubuntu busybox-static, SH_STANDALONE) runs its own applet before anything on PATH, so
# neither a PATH of fakes nor a PATH of allowed applets is enough. prep_script therefore rewrites the script under test
# and puts, right after its first line:
#   - one shell function per fake in <fakedir> (functions win over applets in ash): name(){ <fakedir>/name "$@"; }
#   - one failing function per applet the host's busybox has and the node does not: stat(){ ...; return 127; }
#   - flock limited to busybox's options (the host's busybox has no flock; util-linux flock also takes -w)
# and the script then runs as `busybox sh <copy>`. A test that checks nothing must FAIL: summary() fails on zero checks.
BB=$(command -v busybox) || { echo "FAIL busybox not installed"; exit 1; }
LIBDIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
node_applets(){ grep -v '^#' "$LIBDIR/openwrt-busybox-applets.txt" | tr ' ' '\n' | grep -v '^$'; }
# prep_script <src> <dst> <fakedir> [sed -e args...]
prep_script(){
	local src=$1 dst=$2 fk=$3; shift 3
	[ $# -gt 0 ] || set -- -e ""   # no rewrites: sed still needs a script, never the file name
	local pre="$dst.prelude" a
	: > "$pre"
	for a in $("$BB" --list); do
		case "$a" in *[!a-z0-9_]*) continue;; esac
		[ -e "$fk/$a" ] && continue
		node_applets | grep -qx "$a" && continue
		echo "$a(){ echo \"$a: not an applet on the node (tests/rtc174/openwrt-busybox-applets.txt)\" >&2; return 127; }" >> "$pre"
	done
	for a in "$fk"/*; do [ -f "$a" ] && echo "${a##*/}(){ \"$a\" \"\$@\"; }" >> "$pre"; done
	# busybox flock takes only -s -x -n -u (no -w, no long options); the host's util-linux flock takes more, so a
	# script that would fail on the node must fail here too
	[ -e "$fk/flock" ] || cat >> "$pre" <<'FL'
flock(){ local o; for o in "$@"; do case "$o" in --*) echo "flock: busybox flock has no $o" >&2; return 1;; -*) case "${o#-}" in *[!sxnu]*) echo "flock: busybox flock has no $o" >&2; return 1;; esac;; *) break;; esac; done; /usr/bin/flock "$@"; }
FL
	sed "$@" "$src" | { IFS= read -r first; echo "$first"; cat "$pre"; cat; } > "$dst"
	rm -f "$pre"
}
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "FAIL $1: got [$2] want [$3]"; fi; }
summary(){
	echo "--- $1: $pass ok, $bad FAIL"
	[ $((pass + bad)) -gt 0 ] || { echo "FAIL $1: zero checks"; exit 1; }
	[ "$bad" -eq 0 ]
}
