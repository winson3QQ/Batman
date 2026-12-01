#!/bin/bash
# tests/sl2/setkey-argv-255.sh — halow-setkey passes a key to uci on stdin (`uci batch`), never as a command-line
# argument (SL-2 design §9; trace §8): any process can read another's argv while it runs. `uci_set_secret` is taken
# from the real script and run against a uci stub that records its argv and stdin; validate() must refuse a key with
# a newline (it would add a second batch command). The script has no `uci ... set ...=$MESH / $AP` left.
# Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
H=${SETKEY:-$R/feed/batman-provision/files/usr/bin/halow-setkey}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
fn=$(sed -n '/^uci_set_secret()/,/^}/p' "$H")
[ -n "$fn" ] || { echo "FAIL uci_set_secret not found in $H"; exit 1; }
mkdir -p "$T/bin"
printf '#!/bin/sh\necho "$*" > %s/argv\ncat > %s/stdin\n' "$T" "$T" > "$T/bin/uci"; chmod +x "$T/bin/uci"
K='Sup3r-secret-mesh-key'
PATH="$T/bin:/usr/bin:/bin" bash -c "$fn
uci_set_secret wireless.mesh0.key '$K'"
ck "uci argv carries no key"       "$(grep -c -- "$K" "$T/argv")" 0
ck "uci argv is a batch"           "$(cat "$T/argv")" "-q batch"
ck "the key reaches uci on stdin"  "$(cat "$T/stdin")" "set wireless.mesh0.key='$K'"
# no secret-bearing uci argument left in the script
left=$(grep -n -E 'uci[^|]*set[^|]*=\$\{?(MESH|AP)\}?([^A-Za-z0-9_]|$)' "$H" | grep -v '^[0-9]*:\s*#' | head -3)
ck "no uci set ...=\$MESH / \$AP in argv" "${left:-none}" none
# validate refuses a newline in a key
vf=$(sed -n '/^validate()/,/^}/p' "$H")
out=$(MESH=$'abcdefgh\ncommit firewall' AP= MESHID= CHAN= PLACEHOLDER=CHANGE-ME-NOW bash -c "morse_radio(){ :; }; $vf
validate" 2>&1); rc=$?
ck "validate refuses a newline in a key (rc)" "$rc" 2
echo "setkey-argv-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
