# #255 state layout — design review record

Design: `docs/design/255-state-layout.md`. Level L3: two independent reviewers per round, whole document each round.
Full review reports, earlier design versions and the real-node probes are kept with the maintainers (they describe
weaknesses that are not fixed yet) and will be published after #255 ships.

| Round | Reviewer A | Reviewer B | What changed next |
|---|---|---|---|
| Structure v1–v2 | 2 rounds | 2 rounds | single source of truth (S1-strict) accepted |
| State diagram v1–v4 | 3 rounds + 1 confirmation (v3: AWC, 0 BLOCKER) | 3 rounds (v3: AWC, 0 BLOCKER) | v4 finalised by the owner |
| Design v1 | AWC 0 / 11 / 12 | AWC 0 / 10 / 15 | boot order, commit rename, ownership |
| Design v2 | AWC 0 / 8 / 11 | REJECT 0 / 8 / 13 | two-stage verdict, orphan generations, reset progress |
| Design v3 | AWC 0 / 9 / 18 | AWC 0 / 8 / 16 | data partition is plaintext; wipe keeps images |
| Design v4 | AWC 0 / 6 / 12 | REJECT 1 / 6 / 13 | owner narrowed scope: logical reset, no unauthenticated update push |
| Design v5 | REJECT 1 / 2 / 10 | AWC 0 / 6 / 11 | wrong-slot boot guard, carried keys instead of wireless service gates |
| Design v6 | REJECT 1 / 0 / 10 | AWC 0 / 3 / 10 | guardian start on new-overlay boots, continuity rule, OTA gate table |
| Design v7 | AWC: design 0 / 0 / 5, impl. 0 / 0 / 5 | AWC: design 0 / 1 / 5, impl. 6 | **frozen by the owner (2026-11-30)** |

Counts are BLOCKER / MAJOR / MINOR. From v6 on, findings are tagged *design* or *implementation detail* (owner's
rule, 2026-11-30): only design BLOCKER / MAJOR block the freeze; implementation details go into the implementation
PRs, each with a real-node negative test. The one design MAJOR left in v7 (the dropbear host key must be created
at claim time) and the remaining MINORs are listed in the design's §14 and in the traceability table
(`255-state-layout-trace.md`).

Owner decisions recorded during review: logical reset only for transfer (hand over a new card for untrusted
recipients); no unauthenticated update push to frozen nodes; data-partition encryption deferred to v2.3 (#111).
