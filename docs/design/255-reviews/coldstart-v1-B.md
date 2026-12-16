# Review B — 255-coldstart-hint-design-v1.md

Reviewer B, independent, read-only. Every claim below was checked against source. Line numbers refer to
`app/lib/src/nodelink/node_link.dart` (NL), `app/lib/src/nodelink/core.dart` (C), `app/lib/src/nodelink/app_link.dart`
(AL) and `app/test/nodelink/adv_hint_link_test.dart` (T).

## Verdict: REJECT (v1). The structure can stay. Fix B1 and M1, then send v2 for one more review.

The goal and the prior art are sound: resolve first, then connect, which is how RPA works. The bounded hold also
fails open to today's behaviour. But as written, the hold ends in a way that brings back the very wrong guess it is
meant to stop (B1). For the case the requirement singles out ("節點越多代價越大"), the 2 s cap is a guess with no
measurement behind it, so with many nodes the design may cost 2 s and still guess blind (M1).

## What I checked from real use

| Scenario | Finding |
|---|---|
| Cold start, 2 nodes (the evidence case) | B1: the explicit `_pump` at install runs `next()` before any address has a hint. |
| Cold start, 1 node | Costs up to about 0.5 s (the build time). It helps only if another team's node is in the air. Acceptable; T6 should measure it too (m5). |
| Cold start, 10 nodes | M1: the build is sequential per record (AL:52-57). If it takes longer than 2 s, the hold expires first, blind guesses resume, and the 2 s are lost. |
| Resume from background (process alive) | No hold. `_resolve` survives, because NodeLink is a singleton and is never disposed on background (NL:344-348, AL:145-146, AL:231). Correct behaviour, but §7's row says the opposite (m2). |
| Bluetooth toggled | Off: `_begin` returns while blocked (C:403), so a hold expiring meanwhile has no effect. On: no hold, because `_resolve` is already set. OK. |
| Records re-read (lease release) | `_rebuildResolver` runs at NL:912. It is not held if "first build" means a counter; it may be held if it means `_resolve == null` (m1). |
| Claim just done (N9) | The round starts only `afterLease` = 6 s after release (C:340), which is longer than the 2 s cap, so there is no conflict on the round. `loginFor` is not held (see m3). §6 says "認領時解析器早已建好", which is false when the first build threw (m1). |
| Page flows: node page, take-over, update | Node page: `setPage(node)` starts a round (C:264) and is held. That is fine and bounded by 2 s. Take-over and update go through `acquire` + `loginFor` → `LoginFor.next` (C:853-881), which has its own candidate rule that the design does not mention (m3). `acquire` cancels the round (NL:412, C:291-296), so the hold cannot delay or starve a flow's lease. |
| 30 s 「是 Y」 window | The two blocks are independent ORs on the same `return like` (C:489). Taking 2 s out of a 30 s window is fine. At cold start `isY` is empty anyway: it lives only in memory (C:161) and the core is rebuilt per process (AL:199). |
| Two-queue fairness (C:500-525) | During the hold the `look` queue is empty, so only `known` is served (`useKnown` C:514). After the hold, `lastWasKnown` alternates as before. No starvation. Round end needs the 30 s window (C:657), so an empty `pending` during the hold cannot end a round early. |

## Findings

### B1 (BLOCKER, design: interface NodeLink → core). The hold ends with stale hints and the first attempt is still a blind guess

- **Scenario.** This is the evidence run with the design applied:
  1. During the hold, addresses …D0 (a1e1) and …26 (5b63) are reported with `hint = null`, because `_hint` returns
     null while `_resolve` is null (NL:188-190). `core.onScan` stores no `like` for them (C:384-386).
  2. At 502 ms the resolver installs. The design then sets `hintsPending = false` and calls `_pump` (§5, §9).
  3. `_pump` → `core.next` (NL:979) → `_candidates`. `r.like` is still empty, because hints are computed only when a
     scan result arrives (NL:1021). Nothing re-resolves the addresses already seen.
  4. `next()` therefore picks the first unknown address in scan order: …D0×…5b63. That is exactly the wrong guess of
     §1.
- **Evidence.**
  - The resolver installs without touching any seen address (NL:170-174).
  - The hint is produced only inside the scan callback (NL:1019-1021).
  - On the real phone, …D0's hint arrived only at core time 7.0 s, about 6 s after the resolver was built
    (`coldread-wrong-node-1215.txt`:3,8). Re-reports of an address can be seconds apart, so "the next advert fixes it"
    does not hold.
  - The existing test S7 needs a fresh scan report after install before the right attempt happens (T:89-93, "the same
    address again, as a scan reports it over and over").
  - The design's own ladder (§11) draws a fresh advert between "hintsPending = false → _pump" and the connect. That
    ordering is assumed, not guaranteed.
- **Fix.** Within the round, NodeLink keeps the last Manufacturer Data per address (memory only; these are public
  adverts, not secrets). When a resolver is installed, and before it clears the hold, NodeLink re-feeds
  `core.onScan(now, a, hint: _hint(mfr))` for every address seen. The fix belongs in the design's contract table: who
  computes hints for already-seen addresses, and when.
- **Negative control.** T1 must not re-report any address between install and the pump. On v1 as written that test
  FAILs (first probe is B×Y1); with the fix it passes.

### M1 (MAJOR, design: evidence for an assumption). The 2 s cap is not tied to measured build time for many nodes

- **Scenario.** A phone with 10 records does a cold start. `buildResolver` opens the records one after another through
  the platform channel (Keystore), with `await open(id)` in a `for` loop (AL:52-57). Only one measurement exists:
  2 records in 502 ms (evidence:3). How that time grows with the record count is not measured. If a build takes
  longer than 2 s, the hold expires before the resolver arrives. The scheduler then guesses blind, as today, after a
  2 s delay. That is worse than today, in the very case the requirement names.
- **Evidence.** §14 itself marks this ⚠️ ("節點多時會更久，上限 2 s 照顧這個"). The cap bounds the delay; it does
  not deliver the benefit.
- **Fix.** Measure the build time on the S20 with 1, 2 and 10 sealed records before freezing, and set `hintWait` from
  that measurement. Alternatively, open the records concurrently (`Future.wait`). That is an implementation choice,
  and the measurement settles it. Add a T6 row for 10 records, or a simulated build delay equal to the measured
  10-record time.

### m1 (MINOR, design: contract). "First build" is defined two ways

- §4 says "第一次建解析器已開始". §6 says "只在 `_resolve == null`".
- These differ when the first build throws: `_resolve` stays null (NL:175-177), so the build after the next lease
  release (NL:912, for example a claim) would hold again. §6 row 3 ("認領時解析器早已建好") is then false.
- **Fix.** Define it as the first build of this NodeLink instance, for example `n == 1` in `_rebuildResolver`
  (NL:159). Correct §6 row 3.

### m2 (MINOR, design: lifecycle). The lifecycle rows misstate today's behaviour

- §7 says "App 進背景 既有：dispose". In fact background only cancels the round and closes idle links (NL:344-348).
  `AppLink` is a process singleton (AL:145-146) and never disposes NodeLink. So resume-from-background has no hold,
  which is the right behaviour, but the row should say so.
- §7 says the first run without records "不建". In fact `start` always calls `_rebuildResolver`, with an empty `ids`
  (NL:322-323, NL:160), and `buildResolver([])` builds an empty resolver (AL:48-58). With the counter definition
  (m1), that empty build is the first build, so the later first claim is not held. State this explicitly.

### m3 (MINOR, design: scope). `LoginFor` is not covered

- Take-over, update and the claim's follow-up login run through `LoginFor.next` (C:853-881), not `_candidates`. The
  design does not say whether the hold applies there.
- In practice a flow inside the first 0.5 s after a cold start is rare, and leaving `LoginFor` as it is avoids any
  interaction with `n9Login` (C:897).
- **Fix.** Add a §6 row: "LoginFor: not held (reason: …)". Add a test that a flow login started during the hold
  begins at once.

### m4 (MINOR, design: ownership of a deadline). Who owns the 2 s timer

- §11 places `hintWait` in core `Params`. §5 and §9 have NodeLink run its own timer.
- The core is driven only through `wakeAt` (C:762-775), and NodeLink re-arms a single `_timer` from it on every pump
  (NL:989-991).
- **Fix.** Pick one owner. The simplest is for the core to hold a deadline (`hintUntil`) that NodeLink sets at build
  start and clears at install, and for `wakeAt` to include that deadline. Then no second timer is needed, and T5
  (dispose) needs no extra cancel.

### m5 (MINOR, implementation detail). Tests and the STRIDE row

- The existing test "resolves to none = no resolver" (T:102-127) first scans at 3000 ms, after a 2 s hold would
  already have expired. It may pass unchanged. Run it unchanged before rewriting it as §16 proposes.
- T6 should also run the 1-node case, to record what the hold costs when it gains nothing.
- The STRIDE D cell says "假廣播讓解析器慢". The build reads only records, never adverts (AL:211-217), so an
  advertiser cannot lengthen the hold. Correct the cell; the conclusion (no new D exposure) stands.

## STRIDE per boundary / flow

| Element | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 scan results (phone ↔ provd, BLE) | A spoofed or replayed advert gives a null hint or a 「像 Y」 hint, as today. Login is still gated by Noise, the pinned DAC and `id/prove` (R1). | no change | no change | No new data is logged. B1's per-address advert memory is public data. | An advertiser cannot extend the hold, because the build does not read adverts. The worst case is a fixed 2 s. | no change |
| `hintsPending` / deadline (App memory) | n/a | Only App code can write it. | n/a | No secret. | Bounded by the cap. | n/a |
| F3/F4/F14 logins | unchanged | unchanged | unchanged | unchanged | ≤ 2 s at cold start only | unchanged |

## R-n coverage

| R | Effect |
|---|---|
| R1 (nonce + session binding for node-key signatures) | Kept: login checks are untouched. |
| R24 (credential purpose separation) | Kept. |
| Others | Not touched. No residual risk in §10 is made worse. |

## Actors

- **Remote attacker** (fake or replayed advert): unchanged from today. Cannot lengthen the hold.
- **Local unprivileged process:** cannot reach App memory.
- **Compromised node:** can only stay silent or refuse, as today.
- **Removed member:** not relevant.
- **Physical capture:** not relevant.
- **Supply chain:** not relevant.
- **Our own mistakes:** B1 (the hold appears to work but does not) and M1 (a cap that is too small for 10 nodes).

## Node state diagram

The design is App-side ordering only. F1, F3, F4, F5, F6 and S-slot are unaffected, as §8 says. No missing state.

## Prior art

Present and appropriate: BT Core RPA and Android ScanFilter. The design states why the controller-level RPA cannot be
used. No patent was met.
