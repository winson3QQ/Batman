#!/bin/bash
# tests/405/go-units-405.sh [<go>] — #405 Go units in node/ (design 405-signed-boot-design-v3.md §2.3, §6a, §8; trace
# 405-trace.md rows P1, P3, C12, C15, D4): feed/batman-prov/src/node/update405_test.go under -tags test405.
#   G1 TestParseSums405              SHA256SUMS of the new format: exactly boot.img, boot.sig, root.squashfs
#   G2 TestUpdateWorker405Accepts    the worker takes a new-format payload and hands batman-slot a dir without boot/
#      TestUpdateWorker405Refusals   48 MiB ±1, boot.sig 0 / 4097, an old member, a symlink, key 9 short, a missing
#                                    boot.img: refused before begin_write, reason 11 (counted only when the valid
#                                    payload is written in the same run)
#   G3 TestBootConfigSectionsOK405   a key-8-constant slot needs no [pi4] body; zeros and old rules unchanged
#   G4 TestUpdateCheckKey8_405       update.check with key 8 = [the constant] (existing rule: a guard)
# Written before the code: on main G1–G3 FAIL, G4 passes. Every named test must have run; none run = FAIL.
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
GO=${1:-${GO:-go}}
command -v "$GO" >/dev/null || { echo "FAIL $GO missing"; echo "405-GO cases=0 fails=1"; exit 1; }
out=$(cd "$ROOT/feed/batman-prov/src" && "$GO" test -tags test405 -count=1 -v -run '405' ./node 2>&1)
cases=0; fails=0
for n in TestParseSums405 TestUpdateWorker405Accepts TestUpdateWorker405Refusals TestBootConfigSectionsOK405 TestUpdateCheckKey8_405; do
	cases=$((cases + 1))
	if grep -q -- "^--- PASS: $n " <<< "$out"; then echo "ok   $n"
	elif grep -q -- "^--- FAIL: $n " <<< "$out"; then fails=$((fails + 1))
		echo "FAIL $n: $(awk -v n="$n" '$0 ~ "^=== RUN   "n"$"{f=1;next} f && /^=== RUN   Test[^\/]*$/{f=0} f && /_test.go:/' <<< "$out" | head -3 | sed 's/^ *//' | tr '\n' ' ')"
		grep -E "^ +--- FAIL: $n/" <<< "$out" | sed 's/^ */     /'
	else fails=$((fails + 1)); echo "FAIL $n did not run: $(grep -m3 -E 'undefined|cannot|error' <<< "$out" | tr '\n' ' ')"; fi
done
echo "405-GO cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
