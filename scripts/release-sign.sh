#!/bin/sh
# release-sign.sh — the owner's pre-signing checks and the release signature (#405 design §2.7, trace §12; #405 B
# group: records, interruptions, root classes, the tool and environment checks).
# The checks and their order live in scripts/lib/release_sign.py (its docstring is the usage); --complete finishes
# a signing that was interrupted after the signature was taken. rc 0 signed, 1 refused, 2 nothing to check.
#
# The tool runs with a clean environment: `env -i`, a fixed PATH ($HOME/.batman-release/bin first, then the system
# directories) and `python -I`, so nothing from the caller's environment (PYTHONPATH, DYLD_*, GIT_*, a gh named by a
# variable) reaches it. Python: $HOME/.batman-release/python if present (the signing user's venv), else python3 on
# that PATH. The test seams RELEASE_SIGN_FAIL_AT / _TRACE_READS / _TRACE_GATES / _NET_TIMEOUT pass only with
# --signer test. `release-sign.sh fetch --run <id> --to <dir>.noindex` downloads a release run (no --signer).
here=$(cd "$(dirname "$0")" && pwd) || exit 2
signer=piv; drill=0; prev=
for a in "$@"; do
	[ "$prev" = --signer ] && signer=$a
	[ "$a" = --drill ] && drill=1
	prev=$a
done
base=$HOME/.batman-release
PATHX="$base/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
py=$base/python
[ -x "$py" ] || py=$(PATH=$PATHX command -v python3) || { echo "release-sign: NOTHING TO CHECK: no python3" >&2; exit 2; }
seam_fail=; seam_reads=; seam_gates=; seam_net=
if [ -n "${RELEASE_SIGN_FAIL_AT:-}${RELEASE_SIGN_TRACE_READS:-}${RELEASE_SIGN_TRACE_GATES:-}${RELEASE_SIGN_NET_TIMEOUT:-}" ]; then
	if [ "$signer" != test ]; then
		for v in RELEASE_SIGN_FAIL_AT RELEASE_SIGN_TRACE_READS RELEASE_SIGN_TRACE_GATES RELEASE_SIGN_NET_TIMEOUT; do
			eval "val=\${$v:-}"
			[ -n "$val" ] && { echo "release-sign: NOTHING TO CHECK: $v is a test seam; not accepted with --signer $signer" >&2; exit 2; }
		done
	fi
	seam_fail=${RELEASE_SIGN_FAIL_AT:-}; seam_reads=${RELEASE_SIGN_TRACE_READS:-}; seam_gates=${RELEASE_SIGN_TRACE_GATES:-}
	seam_net=${RELEASE_SIGN_NET_TIMEOUT:-}
fi
store=$base; [ "$drill" = 1 ] && store=$HOME/.batman-release-drill
mkdir -p "$store" && chmod 700 "$store" || exit 2
exec env -i HOME="$HOME" PATH="$PATHX" LANG=C \
	RELEASE_SIGN_FAIL_AT="$seam_fail" RELEASE_SIGN_TRACE_READS="$seam_reads" RELEASE_SIGN_TRACE_GATES="$seam_gates" \
	RELEASE_SIGN_NET_TIMEOUT="$seam_net" \
	"$py" -I -X pycache_prefix="$store/pycache" "$here/lib/release_sign.py" "$@"
