#!/bin/bash
# scripts/test-mac-canary-255.sh — offline cases for mac_canary_cmd (scripts/dv/mac-255.sh, #255 H0): the command the
# host runs in WSL to search a node's logs and the run log for the claim secret. Each case changes one thing; a search
# that cannot be made must say ERR, never 0. Exit 0 = all cases behaved.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
# shellcheck source=scripts/dv/mac-255.sh
. "$REPO/scripts/dv/mac-255.sh"
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT
S=00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff
printf 'secret=%s\nsn=0123456789abcdef01\n' "$S" > "$W/mac"
P=0; F=0
t(){	# <name> <want> <macfile> <text>
	local got; got=$(printf '%b' "$4" | bash -c "$(mac_canary_cmd "$3")")
	if [ "$got" = "$2" ]; then echo "ok   $1 -> $2"; P=$((P + 1)); else echo "FAIL $1: got [$got], want [$2]"; F=$((F + 1)); fi
}
t "a clean log" 0 "$W/mac" 'daemon.info provd: node_cert ready\nuser.notice x: 00112233445566\n'
t "the secret's first 16 hex in one line" 1 "$W/mac" 'a\nhelper: secret 0011223344556677 leaked\nb\n'
t "the whole secret, upper case, in two lines" 2 "$W/mac" "x ${S^^}\ny\nz=${S^^}\n"
t "an empty log" 0 "$W/mac" ''
: > "$W/empty"
t "an empty macfile (the fetch failed) is not a clean result" ERR "$W/empty" 'anything\n'
t "no macfile at all" ERR "$W/none" 'anything\n'
printf 'secret=0011\nsn=01\n' > "$W/short"
t "a macfile with a short secret" ERR "$W/short" '0011\n'
case "$(mac_canary_cmd "$W/mac")" in *'$'*) echo "FAIL the command carries a \$ (wsl.exe would drop it)"; F=$((F + 1));; *) echo "ok   no \$ in the command"; P=$((P + 1));; esac
echo "test-mac-canary-255: $P passed, $F failed"
[ "$F" = 0 ] && [ "$P" -ge 8 ]
