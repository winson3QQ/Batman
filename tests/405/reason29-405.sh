#!/bin/bash
# tests/405/reason29-405.sh [<go>] — #405 reason 29 (design 405-signed-boot-design-v3.md §6a "rc 21 → 原因碼 29", §8;
# trace 405-trace.md rows C10, D7), both sides:
#   H  helper: feed/batman-prov/src/node/reason405_test.go (-tags test405): slotReason(21) = 29, the other rc keep their
#      reason (the default stays 21); update.check with precheck-node rc 21 answers reason 29.
#   A  app: app/rust/batman-proto/tests/swupd405.rs (`#[ignore]` until the code lands, run here with --ignored):
#      the sentence in every context; update.check answered 29 shows it, sends nothing more (no retry, no
#      maint/enter); a new try checks again.
# Written before the code: on main H and A FAIL (reason 21 / the generic text). Needs go and cargo; a missing one is
# a FAIL, never a skip.
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
GO=${1:-${GO:-go}}
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }

if command -v "$GO" >/dev/null; then
	out=$(cd "$ROOT/feed/batman-prov/src" && "$GO" test -tags test405 -count=1 -v -run '^(TestSlotReason405|TestUpdateCheckReason29_405)$' ./node 2>&1)
	for n in TestSlotReason405 TestUpdateCheckReason29_405; do
		if grep -q -- "^--- PASS: $n " <<< "$out"; then ok "H $n"
		elif grep -q -- "^--- FAIL: $n " <<< "$out"; then no "H $n: $(awk -v r="=== RUN   $n" '$0==r{f=1;next} /^=== RUN/{f=0} f && /_test.go:/' <<< "$out" | head -3 | sed 's/^ *//' | tr '\n' ' ')"
		else no "H $n did not run: $(grep -m2 -E 'undefined|cannot|error' <<< "$out" | tr '\n' ' ')"; fi
	done
else no "H go missing ($GO)"; fi

if command -v cargo >/dev/null; then
	out=$(cd "$ROOT/app/rust/batman-proto" && cargo test --test swupd405 -- --include-ignored 2>&1)
	for n in r29_the_text_in_every_context r29_check_shows_it_and_does_not_retry_or_enter_maintenance r29_a_new_try_checks_again_and_shows_it_again r29_fallback_of_an_unknown_reason_is_the_generic_text; do
		if grep -q -- "^test $n \.\.\. ok" <<< "$out"; then ok "A $n"
		elif grep -q -- "^test $n \.\.\. FAILED" <<< "$out"; then no "A $n: $(awk -v n="---- $n stdout ----" '$0==n{f=1;next} f&&/^----/{f=0} f' <<< "$out" | grep -m2 -E 'left|right|panicked|assert' | tr '\n' ' ')"
		else no "A $n did not run: $(grep -m3 -E '^error' <<< "$out" | tr '\n' ' ')"; fi
	done
else no "A cargo missing"; fi

echo "405-REASON29 cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
