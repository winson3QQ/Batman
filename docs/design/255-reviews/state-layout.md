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
| SL-2 security review r4 (PR 2 code) | REJECT (BLOCKER) | REJECT (BLOCKER) | real `uci` output format differs from the test stub; reproduced on a bench node; owner: no stopgap, fix the structure |
| SL-2 revision r5 | REJECT | REJECT | runtime re-converge with read-back |
| SL-2 revision r6 | REJECT (structure accepted) | REJECT (structure accepted) | same class of findings for the third time → **stop rule**: prior-art survey, structure back to the owner |
| SL-2 r7 (new structure, round 1) | AWC 0 / 5 / 7 | REJECT 0 / 4 / 7 | owner chose: apply once at boot, wireless closed until verified, at runtime only "close"; open or change = write R + reboot |
| SL-2 r8 (round 2) | REJECT 0 / 4 / 9 | REJECT 0 / 3 / 7 | content check in the wireless gate; runtime writers listed and handled |
| SL-2 r9 (round 3) | AWC 0 / 0 / 10 | REJECT 0 / 1 / 7 | the one MAJOR (no way back after a new wireless plan is first applied) recurred for the third round → **stop rule** again |
| SL-2 owner decisions (2026-12-01) | — | — | close / lock / revoke = immediate, no rollback; open / change = trial, confirm when healthy, otherwise back to the previous copy; no release or real deployment before v3.0, so the v1.6 conversion is dropped; **SL-2 part re-frozen** (design §6.1) |

Counts are BLOCKER / MAJOR / MINOR. From v6 on, findings are tagged *design* or *implementation detail* (owner's
rule, 2026-11-30): only design BLOCKER / MAJOR block the freeze; implementation details go into the implementation
PRs, each with a real-node negative test. The one design MAJOR left in v7 (the dropbear host key must be created
at claim time) and the remaining MINORs are listed in the design's §14 and in the traceability table
(`255-state-layout-trace.md`).

Owner decisions recorded during review: logical reset only for transfer (hand over a new card for untrusted
recipients); no unauthenticated update push to frozen nodes; data-partition encryption deferred to v2.3 (#111).

SL-2 revision (2026-12-01): rounds r4–r9 above. Each round's findings were checked against source and, where possible,
on a bench node before the next revision. Both times the stop rule fired, the common cause and a new prior-art survey
went to the owner before any further round. Remaining MINORs (design and implementation detail) go into the SL-2
implementation checklist, each with a real-node negative test; the traceability table lists the new rows.
