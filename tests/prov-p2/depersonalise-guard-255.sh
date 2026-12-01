#!/bin/bash
# depersonalise-guard-255.sh — scripts/depersonalise.sh never bakes the public placeholder key (CHANGE-ME-NOW) onto
# a node that has no guard keeping those radios down (Batman #255; security re-review #455 A M1: PR 2 stopped
# installing halow-keyguard, and a stock OpenMANET rom has neither halow-keyguard nor batconverge).
#
# Safe on any host: the script is copied alone into a temp dir with no deploy/provisioning, so past its argument and
# guard checks it stops at its own "missing <file>" check (rc 1) before touching anything. The guard looks for
# ${DEPERSONALISE_ROOT}/etc/init.d/{batconverge,halow-keyguard}. (DEPERSONALISE_ROOT only lets the caller — root on
# the node it is depersonalising — point the check elsewhere: it guards against a mistake, not an attacker.)
#
# Applicability (#290: the harness lands first): a product without /etc/init.d/batconverge predates #255 PR 2 (its
# depersonalise.sh installs halow-keyguard itself) — not applicable. With batconverge it always applies: a
# depersonalise.sh that still installs halow-keyguard there is a FAIL (security re-review r3 A m8). Then:
#   no keys, no guard on the node        -> refused (rc 2, "refusing")
#   no keys, batconverge on the node     -> not refused (reaches the file check, rc 1)
#   no keys, halow-keyguard on the node  -> not refused
#   both keys given, no guard            -> not refused
# Nothing checked = FAIL.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd)
D=$REPO/scripts/depersonalise.sh
[ -f "$D" ] || { echo "FAIL: no $D"; exit 1; }
if [ ! -f "$REPO/feed/batman-provision/files/etc/init.d/batconverge" ]; then
	echo "product predates #255 PR 2 (no etc/init.d/batconverge): depersonalise guard test not applicable"
	exit 0
fi
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/scripts" "$T/root/etc/init.d"
cp "$D" "$T/scripts/depersonalise.sh"
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
run(){ out=$(DEPERSONALISE_ROOT="$T/root" sh "$T/scripts/depersonalise.sh" "$@" 2>&1); rc=$?; r=no; case "$out" in *refusing*) r=yes;; esac; echo "rc=$rc refused=$r"; }

ck "no keys, no guard: refused"           "$(run)"                                   "rc=2 refused=yes"
ck "only the mesh key, no guard: refused" "$(run --mesh-key deploy-mesh-key-1)"      "rc=2 refused=yes"
ck "both keys, no guard: not refused"     "$(run --mesh-key deploy-mesh-key-1 --ap-key deploy-ap-key-1)" "rc=1 refused=no"
: > "$T/root/etc/init.d/batconverge"
ck "no keys, batconverge: not refused"    "$(run)"                                   "rc=1 refused=no"
rm -f "$T/root/etc/init.d/batconverge"; : > "$T/root/etc/init.d/halow-keyguard"
ck "no keys, halow-keyguard: not refused" "$(run)"                                   "rc=1 refused=no"
echo "depersonalise-guard-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
