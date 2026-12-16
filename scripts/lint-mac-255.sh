#!/bin/bash
# scripts/lint-mac-255.sh — #255 H0: every loop that passes provclient's SIGN lines to the host signer also passes
# its MAC lines (the claim challenge), starts the signer with the macfile and sources mac-255.sh. A loop that forgets
# it makes every claim unit fail with "the host did not answer the claim challenge"; a new loop is caught here.
# Usage: lint-mac-255.sh [repo root]. Finding no loop at all is a FAIL (the check would be empty).
cd "${1:-.}" || exit 2
rc=0; n=0
while IFS= read -r f; do
	n=$((n + 1))
	if grep -qF 'SIGN\ *)' "$f"; then echo "FAIL $f: a SIGN branch without the MAC branch"; rc=1; fi
	grep -qF 'SIGN\ *|MAC\ *)' "$f" || { echo "FAIL $f: no SIGN|MAC branch"; rc=1; }
	grep -q 'mac_arg ' "$f" || { echo "FAIL $f: the signer is started without mac_arg"; rc=1; }
	grep -q 'mac_done ' "$f" || { echo "FAIL $f: no mac_done after the call"; rc=1; }
	grep -qE 'mac-255\.sh' "$f" || { echo "FAIL $f: mac-255.sh is not sourced"; rc=1; }
done < <(grep -rlE 'provclient-amd64" sign ' scripts tests --include='*.sh' | grep -v 'lint-mac-255' | sort)
# the loops known: owner-reset-255 (the v1.6 ones — the prov harness's provclient wrapper, the claim / chain-1 / bench-S0 tools — went with #255)
[ "$n" -ge 1 ] || { echo "FAIL only $n signer loops found (1 known: owner-reset-255)"; rc=1; }
[ "$rc" = 0 ] && echo "ok   lint-mac-255: $n signer loops, each passes MAC lines"
exit $rc
