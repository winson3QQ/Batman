# Review B, round 2: 255-coldstart-hint-design-v2.md

Reviewer B. I worked independently and read-only, and connected to no node. I reviewed the whole of v2 again from real use, and I checked each round-1 finding against the source.

Abbreviations for the sources: NL = `app/lib/src/nodelink/node_link.dart`, C = `core.dart`, AL = `app_link.dart`, T = `app/test/nodelink/adv_hint_link_test.dart`, P329 = `docs/design/329-rotating-id-plan.md`.

## Verdict: APPROVE-WITH-CHANGES

No design BLOCKER or MAJOR is open. B1 (both reviewers), M1 and M2 are fixed in structure. Everything left is text drift between sections and test or implementation details. Each of those carries the test that will catch it (see the summary table). The design can be frozen once the text items m1 to m4 are corrected. No further review round is needed.

## Round-1 findings: are they really fixed?

| Round-1 finding | Status in v2 | Evidence |
|---|---|---|
| B1 (A and B): stale null hints at the end of the hold | **Fixed.** §4 row 2: install, then re-feed `core.onScan(addr, hint: _hint(mfr))` for every address in `_lastMfr`, then lift the hold, then `_pump`. This works against the code. `onScan` updates `r.like` when the hint changes (C:384-388) and sets `news`. `r.seen` already holds the address, so the scan order does not change (C:379-382, C:484). `next()` then sees the like address in the `known` queue (C:509). T1 reports no address after the install, and the "wait only" variant is a negative control. | C:376-390, C:478-525, NL:1019-1021 |
| M1: a 2 s cap with nothing behind it | **Fixed in structure.** The cap is now `600 + 300 × ids` ms, at most 8 s, and §13 states the trade-off. The rate of 250 ms per record still rests on one measurement (2 records, 502 ms), and the records really are opened one after another (AL:52-57). §13 says T6 will measure 10 records, but the T6 row in §16 measures only 2 nodes. See m5. | AL:48-63 |
| M2: R-A6 and R-A3 changed without listing the readers | **Fixed.** §4 lists the readers: `next`, `tick` pending and `_conclude` (they do not read the flag), `LoginFor.next` (not held, with a reason) and the property test (unchanged). §17 rewrites R-A6 and R-A3. I checked P329:237 and P329:240. The other cases in R-A6 (unknown CID, old image, key missing) are not held, which is correct. | C:655-658, C:758, C:853-881 |
| B-m1 / A-m5: two definitions of "first build" | **Half fixed.** §4 and §9 now say "the first build". §6 row 5 still says "only when `_resolve == null`". See m1. | NL:155-178 |
| B-m2: the lifecycle rows were wrong | **Half fixed.** The background/foreground row is now right (NL:344-352). The first-run row still says "不建" (no build). See m2. | NL:322-323 |
| B-m3: `LoginFor` not covered | **Fixed.** It is not held, and T8 tests that. | C:853-881 |
| B-m4 / A-m5: who owns the timer | **Fixed.** NodeLink owns it through `after`, and dispose cancels it (T5). See m6 for the field it must live in. | NL:989-991, NL:1214-1222 |
| B-m5 / A-m2: the property test and the STRIDE D cell | **Fixed.** The test stays as it is. Its single record gives a 900 ms cap, before the first scan at 3000 ms (T:102-127). The D cell is corrected. Still owed: the 1-node T6 run (m5). | T:109 |
| A-m4: an address that resolves to another node is still tried as unknown | This is existing behaviour and out of scope. v2 does not mention it. One line in the #255 checklist is enough. | C:492-493 |

## Walk-through from real use

| Scenario | Result |
|---|---|
| Cold start, 2 nodes (the evidence case) | Scans arrive at about 0.3 s with null hints, the resolver installs at 502 ms, the re-feed sets the like addresses, and `_pump` tries the right pair. This fixes the symptom. Measured on the device by T6. |
| Cold start, 1 node | The cost is the build time (about 0.4-0.5 s, cap 900 ms), with no gain unless another phone's node is in the air. That is acceptable, but §13 and T6 do not state it (m5). |
| Cold start, 10 nodes | The cap is 3.6 s against an estimated build of about 2.5 s. That holds if the per-record cost is ≤ about 300 ms. It has not been measured (m5). If the build overruns the cap, the cost is the cap and then blind guessing as today, which is bounded. |
| App started in the background (`start(life: paused)`) | `core.background` runs before the round (NL:318-320), so no round starts and nothing is held. The hold expires harmlessly. The round that starts on return to the foreground has the resolver. OK. |
| Background → foreground with the process alive | `_builds > 1` or the hold has already ended, so nothing is held. OK (NL:344-352). |
| Bluetooth off at cold start or during the hold | `setRadio` cancels the round (C:353-367). The build needs no radio. When Bluetooth comes back, the new round starts with the resolver. If the hold is still on, the re-feed at install finds no round: `onScan` returns false when `_round == null` (C:379). That is harmless. OK. |
| Records re-read (lease release) | `_rebuildResolver` (NL:912) is build n ≥ 2 and is not held under the "first build" definition. See m1 for the text that contradicts this. |
| Claim just done, on a first-run phone with 0 records | `start` still builds with `ids = []` (NL:322-323, NL:160), so the cap is 600 ms and the build finishes at once. The build after the claim is n = 2 and is not held. The round starts 6 s after the release (C:340). OK, but §7 says "不建" (no build) (m2). |
| Page flows with their own logins (take-over, update, claim follow-up) | `LoginFor.next` is not held (C:853-881). The reason §4 gives is "冷啟動 0.5 s 內不會發生" (it cannot happen within 0.5 s of a cold start). With 10 records the build takes about 2.5 s, so the reason should say "during the first build". The conclusion stands (m4). |
| A page change during the hold (`setPage(node)` cancels the round and starts a new one, C:255-262) | The new round's `seen` is empty. Re-feeding `_lastMfr` from the old round adds those addresses to it. They were seen less than a second earlier, so this is harmless. How `_lastMfr` is cleared at the round's end is not specified, because NodeLink receives no round-end event (m7). |
| Builds overlap (a lease is released before the first build returns) | Build 2 may install first. Build 1 is then dropped (`n < _built`, NL:166-169) and never "succeeds". Under §4's definition the hold lasts until build 1 returns or the cap runs out, while a resolver is already installed and nothing has been re-fed (m3). This is rare and bounded by the cap. |
| Keystore alive but not serving (it stalls) | The hold lasts until the cap. Then the app guesses blind as today. The build that comes back late installs, but nothing re-feeds, so the addresses already seen keep null hints until they are reported again (m3). |

## Findings

No BLOCKER and no MAJOR.

### m1 (MINOR, design text: contract) — "first build" is still defined two ways
- **Scenario.** §6 row 5 says the flag is set "only when `_resolve == null` (first time)". §4 and §9 say "the first build". These differ when the first build throws: `_resolve` stays null (NL:175-177). The rebuild after the next claim would then hold again. The same problem makes §6 row 3 ("認領時解析器早已建好", the resolver is long built at claim time) untrue.
- **Fix.** In §6, write the condition as `n == 1` in `_rebuildResolver` (NL:159), or "the first hold has not ended". In row 3, say that the flag is false whatever the build's outcome.
- **Test.** Add T3b. The first build throws. A lease release then rebuilds, and no hold is applied (unknown addresses are tried at once).

### m2 (MINOR, design text: lifecycle) — the first-run row and the stale "2 s"
- §7 row 1 still says "沒有節點，不建" (no nodes, no build). In fact `start` always builds, with an empty `ids` (NL:322-323). Write: "builds an empty resolver; hold ≤ 600 ms with nothing to hold; the claim's rebuild is n = 2, not held".
- §10's "怎麼結束" (how it ends) column still says "建好／失敗／2 s" (built / failed / 2 s). Replace the 2 s with the formula.

### m3 (MINOR, design: contract NodeLink → core) — which install lifts the hold, and a late install after the cap
- **Scenario A (overlap).** See the walk-through: a newer build installs first, the first build is dropped, and the hold stays until the cap.
- **Scenario B (late install).** The cap has run out, and the build returns later. Under §4 the re-feed happens only when the hold is lifted. Seen addresses therefore keep null hints until they are reported again, which in the evidence took about 6 s (round-1 B1).
- **Fix.** Use one rule: "every install re-feeds the `_lastMfr` of the round in progress, then `_pump`; the first install, or the end of the first build, or the cap, lifts the hold." This is the same code path with no new mechanism, and it also covers rebuilds.
- **Test.** Extend T2. The build returns after the cap with no scan after the install, and the next attempt still goes to the like address.

### m4 (MINOR, design text) — the reason for `LoginFor` and the ladder
- §4 justifies not holding `LoginFor` with "冷啟動 0.5 s 內不會發生" (it cannot happen within 0.5 s of a cold start). The hold can last up to 3.6 s with 10 records. Change it to "the first build (≤ cap) after a cold start".
- The §11 ladder still draws a fresh advert ("hint = 是 a1e1") between `_pump` and the connect. That is the v1 assumption B1 rejected. Draw the re-feed of `_lastMfr` before `hintsPending = false → _pump`, with no new advert needed.

### m5 (MINOR, implementation detail: evidence) — T6 does not measure what §13 promises
- **Gap.** §13 says T6 measures the build with 10 records, and that the cost for 1 node is acceptable. The T6 row in §16 measures only "S20, two nodes".
- **Fix.** T6 should record the `adv resolver 1: … opened, N ms` trace (NL:174) with 1, 2 and 10 records. For 10 records, copies of a real sealed record under 10 ids are enough to measure the open cost. Set the 300 ms coefficient from that measurement before merging. Also run the 1-node cold-start ×10 case to record what the hold costs when it gains nothing.
- **Test.** This is the T6 extension itself.

### m6 (MINOR, implementation detail) — the timer needs its own field
- `_pump` cancels and re-arms `_timer` every time (NL:989-991). `core.wakeAt` does not include the hold's deadline (C:762-775), and repeat scans with the same hint do not pump (`onScan` returns false). If the hold timer were stored in `_timer`, the first `_pump` would cancel it. Unknown addresses would then wait until the 30 s window or a new address.
- **Fix.** Give the timer its own field (for example `_holdTimer`) and cancel it in `dispose` next to `_timer` and `_readWake` (NL:1221-1222).
- **Test.** T2 as written (the build never returns, no new scan after the first ones, and an attempt happens at the cap) catches this.

### m7 (MINOR, implementation detail) — clearing `_lastMfr` and the re-feed's time stamp
- NodeLink gets no event when a round ends. "Cleared at the round's end" needs a stated trigger, for example in `_pump` when `!core.roundActive`, or by keying the map with the round's id.
- The re-feed calls `onScan(now(), …)`, which sets `lastSeen[a] = now` (C:377), the freshness that R-A6 mentions. That is harmless within ≤ 8 s. Using the time of the last sighting keeps R-A6's statement exact.
- **Test.** T1 should also assert that `_lastMfr` is empty after the round ends. Alternatively, a test cancels the round during the hold and checks that the new round's first attempt is still correct.

### m8 (MINOR, implementation detail: test) — the claim in the T7 variant
- T7 says the two groups differ "only in that the first attempt is delayed to the cap". Every later attempt follows from `freeAt = end + gap` (C:533), so all of them shift by the same amount, and the log's time stamps differ too.
- **Fix.** Assert that the order of attempts is the same and that each attempt's time shift is ≤ cap − 500 ms.

## STRIDE per boundary / flow

| Element | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 scan results → `_hint`, `_lastMfr`, re-feed | A forged or replayed advert gives a null hint or a 「像 Y」 hint, as today. Login stays gated by Noise, the pinned DAC and `id/prove` (R1). The re-feed computes the same function on the same bytes. | n/a: the App only receives | no change | The bytes kept are public adverts. Nothing is logged (T-S4). | Spoofed addresses grow `_lastMfr` the way they already grow `r.seen` and `lastSeen` (C:377-382). The map is bounded by the round (cap 90 s, C:9). An advertiser cannot lengthen the hold, because the build reads records only (AL:48-63). | n/a |
| B5 logins (before F3, F4, F14) | no change | no change | no change | no change | The worst case is cap ≤ 8 s, once per process | no change |
| `hintsPending` and the hold timer (App memory) | n/a | Only NodeLink writes them | n/a | No secret | Bounded by the formula and 8 s | n/a |

## R-n coverage

| R | Effect |
|---|---|
| R1 (a node-key signature carries the verifier's nonce and is bound to the session) | Kept. No login check changes. |
| R24 (credential purpose separation) | Kept. |
| P329 R-A6 / R-A3 | Changed on purpose, with the readers listed (§4, §17). |
| §10 residual risks | None made worse. |

## Actors

- **Remote attacker** (forged adverts): the same as today. Cannot lengthen the hold.
- **Local unprivileged process:** cannot reach App memory.
- **Compromised node (provd):** can only stay silent or refuse, as today.
- **Removed member:** not relevant.
- **Physical capture:** not relevant.
- **Supply chain:** not relevant.
- **Our own mistakes:** m3, m6 and m5 (an unmeasured coefficient).

## Node state diagram

F1, F3, F4, F5, F6 and S-slot are unaffected (§8). No T-n is triggered by this change. Nothing is missing.

## Prior art

BT Core RPA and Android ScanFilter are cited with the reason the controller-level RPA cannot be used. No patent was met. OK.

## Summary

| # | Severity | Tag | One line |
|---|---|---|---|
| m1 | MINOR | design text | §6 still says `_resolve == null`; use "the first build" (`n == 1`) |
| m2 | MINOR | design text | §7 first run "不建" (no build) is wrong; §10 still says 2 s |
| m3 | MINOR | design (contract) | Re-feed on every install; a late install after the cap, and an overlapping build, are not covered |
| m4 | MINOR | design text | The `LoginFor` reason says "0.5 s"; the §11 ladder still draws v1's assumed advert |
| m5 | MINOR | impl | T6 must measure the build with 1, 2 and 10 records, plus the 1-node cost |
| m6 | MINOR | impl | The hold timer gets its own field, not `_timer`; dispose cancels it |
| m7 | MINOR | impl | State the trigger that clears `_lastMfr`; the re-feed's time stamp |
| m8 | MINOR | impl | The T7 assertion: every attempt shifts, not only the first |
