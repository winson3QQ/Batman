#!/bin/bash
# tests/prov-p1/halow-status-txn.sh <halow-status> — #254 wireless-txn §4 / §11, #255 SL-3 S7: the NETCHANGE line stays
# for the readers of the status page, and since S7 it is always "no": #255 has no wireless transaction (.txn) — a change
# is committed to R and applied at the next boot — so a .txn left on a card (from v1.6) means nothing, root or not.
# Runs the product under busybox ash; no root. `id` shadowed by a function (busybox applet).
# Negative control: 0469e4f's halow-status says "yes" / "unknown" for the .txn / non-root cases. Zero cases run = FAIL.
set -u
HS=$(readlink -f "${1:?usage: $0 <halow-status>}")
command -v busybox >/dev/null || { echo "FAIL busybox missing"; echo "HALOW-STATUS-TXN cases=0 fails=1"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/prov" "$T/bin"
printf 'id(){ if [ "${1:-}" = -u ]; then cat "%s/uid"; else command id "$@"; fi; }\n' "$T" > "$T/fns.sh"
sed -e "1r $T/fns.sh" -e "s#^PROVTXN=/etc/batman-prov/.txn#PROVTXN=$T/prov/.txn#" -e "s#/etc/batman-prov/.txn#$T/prov/.txn#g" "$HS" > "$T/hs"
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
line(){ PATH="$T/bin:$PATH" busybox sh "$T/hs" 2>/dev/null | grep 'unfinished network change:'; }
want(){ local d=$1 w=$2 got; got=$(line); if [ "$got" = "NETCHANGE unfinished network change: $w" ]; then ok "$d -> $w"; else no "$d: want '$w', got '$got'"; fi; }
echo 0 > "$T/uid"
rm -f "$T/prov/.txn"; want "root, no .txn" no
printf 'abc 1 2 network/join\nprev - - -\n' > "$T/prov/.txn"; want "root, a v1.6 .txn left on the card" no
: > "$T/prov/.txn"; want "root, empty .txn" no
echo 1000 > "$T/uid"
want "non-root, .txn present" no
rm -f "$T/prov/.txn"; want "non-root, no .txn" no
echo "HALOW-STATUS-TXN cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
