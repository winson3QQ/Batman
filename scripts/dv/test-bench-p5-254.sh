#!/bin/bash
# scripts/dv/test-bench-p5-254.sh — offline tests (no node) of the bench helper (#254 H5 review round 2, A-m9):
#   bench_ip (scripts/dv/bench-254.sh): keep line, restored= last line, a line without " ip=", a missing store
# (Its second half, P5's AP-key restore p5_ap_back, went with fault-injection's case p5 in #255.)
# Prints "ok"/"FAIL" lines and "N passed, M failed"; rc 1 on any FAIL. Run by scripts/test-h4-offline-254.sh.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd)
P=0; F=0
tok(){ echo "ok   $1"; P=$((P + 1)); }
tbad(){ echo "FAIL $1"; F=$((F + 1)); }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT

# ---- bench_ip: the store is read through wsl.exe -- cat <file>; the stub prints $T/nodes.txt
. "$REPO/scripts/dv/bench-254.sh"
wsl.exe(){ [ -f "$T/nodes.txt" ] && cat "$T/nodes.txt"; }
bi(){ printf '%s\n' "$@" > "$T/nodes.txt"; bench_ip 04; }
[ "$(bi 'node=04 run=keep-a date=d ip=10.1.2.3 mac=m sn=s' 'node=02 run=keep-b date=d ip=10.9.9.9 mac=m')" = 10.1.2.3 ] && tok "bench_ip: keep line -> its address" || tbad "bench_ip keep line"
[ -z "$(bi 'node=04 run=keep-a date=d ip=10.1.2.3 mac=m' 'node=04 restored=a date=d')" ] && tok "bench_ip: restored= last line -> nothing" || tbad "bench_ip restored line"
[ "$(bi 'node=04 restored=a date=d' 'node=04 run=keep-c date=d ip=10.4.4.4 mac=m')" = 10.4.4.4 ] && tok "bench_ip: keep after restored -> the new address" || tbad "bench_ip keep after restored"
[ -z "$(bi 'node=04 run=keep-a date=d ip=10.1.2.3')" ] && tok "bench_ip: no space after ip= (truncated line) -> nothing" || tbad "bench_ip truncated line"
rm -f "$T/nodes.txt"; [ -z "$(bench_ip 04)" ] && tok "bench_ip: no store -> nothing" || tbad "bench_ip no store"
unset -f wsl.exe

echo "$P passed, $F failed"; [ "$F" = 0 ]
