# Reviewer brief — 41-volatile-design-v6.md

You are an independent adversarial design reviewer.

## Under review
- `<worktree>\docs\design\41-volatile-design-v6.md`

## Prior-art files
- `<worktree>\docs\design\41-states.mmd`
- `<worktree>\docs\design\41-ladders.mmd`
- `<worktree>\docs\design\41-stop-round3.md`
- `<worktree>\docs\design\41-reviews\review-v4-D.md`
- `<worktree>\docs\design\41-reviews\review-v5-E.md`
- `<worktree>\docs\design\41-volatile-design-v5-history.md`

## Frozen baseline (do not re-review; flag contradictions and paths it requires that are unhandled)
- `<worktree>\docs\storage-architecture.md`
- `<worktree>\docs\design\463-address-plan-design-v3.md`
- `<worktree>\docs\design\280-tmp-trust.md`
- `<worktree>\docs\design\255-state-layout.md`
- `<worktree>\docs\design\264-ots-eud-patch.md`

## Code / probes to verify against
- `<worktree>\feed\batman-prov\src\ckeys\files.go`
- `<worktree>\feed\batman-prov\src\converge\converge.go`
- `<worktree>\feed\batman-prov\src\cmd\batman-provhelper\s89.go`
- `<worktree>\feed\batman-prov\files\batman-provd.init`
- `<worktree>\scripts\flash-write-guard.sh`
- `<worktree>\scripts\daily-validation.sh`
- `<worktree>\feed\batman-provision\files\usr\bin\batman-autocommit`
- `<worktree>\feed\batman-provision\files\usr\bin\meshled`
- `<worktree>\feed\batman-provision\files\usr\bin\joinwatch`
- `<worktree>\feed\batman-provision\files\usr\libexec\batman-addr-defer`
- `<worktree>\feed\batman-provision\files\usr\sbin\batman-slot`
- `<worktree>\feed\batman-provision\files\usr\bin\halow-status`
- `<worktree>\scripts\check-tmp-trust.sh`

## Fixed inputs (always read)
- Owner's global rules, section "Design review": `%USERPROFILE%\.claude\CLAUDE.md` — apply all of it.
- Project review checklist: `<Batman checkout>/docs/design/REVIEW.md`.
- **Threat model** `<Batman checkout>/docs/design/255-threat-model.md`: §1 assets, §2 **DFD and trust boundaries B1–B16**, §4 actors, §5 STRIDE per
  boundary and §5.6 **flows F1–F15**, §6 attack trees, §9 **requirements R-n**, §10 residual risks.
- Security foundation (reviewed, APPROVE): `<Batman checkout>/docs/design/security-architecture.md` §4, §5 invariants I-1..I-13, §16 actor table.
- **Node state diagram** `%USERPROFILE%\Desktop\Batman\v20\state-layout\lifecycle-states.md`: §2 main states (F1 unclaimed, F3 claimed, F4 member, F5 frozen, F6 reset in
  progress, ...), §4 side states (S-slot trial, S-p6, ...), §5 transitions T-n. Walk the design through every state
  and transition it can meet, and say what the owner sees and can still do in each; a state the design does not
  cover is a design finding.
- **Existing platforms**: the design's "現成平台對照" section. A conclusion that builds something an established
  platform already provides, without naming the requirement the platform fails, is a design MAJOR.

## What you must do (not a checklist of the design's own points — start from real use)
1. Prior art first: missing, or rebuilding a solved problem without saying why the known solution does not fit = design
   MAJOR. Flag any part too close to a patent listed in the design or its prior-art files.
2. Review the **whole** design. Look first for missing lifecycle paths — install / first run, start, clean stop,
   restart, upgrade and rollback, downgrade to a version without the change, crash / crash loop, power or network loss,
   restart of each dependency, every platform — and for missing resources.
3. Ownership: one writer per resource. Contracts: writer, reader, validity, format, missing / stale / malformed
   behaviour (fail-open or fail-closed, why), who can write. Check the design's **verb × field** and **feature ×
   feature** tables for missing rows: every stored field against every existing and planned writer; every pair of
   rules that interact.
4. **Threat model method**: list the boundaries B-n and flows F-n the design touches and what it adds to the DFD; run
   all six STRIDE categories on each; map to R-n; say which R-n it keeps, weakens or newly violates and which residual
   risk in §10 it makes worse. Output a table "STRIDE per boundary / flow" and a table "R-n coverage".
5. Attack as each actor: remote attacker, local unprivileged process, compromised component (provd, openmanetd, a
   tenant container), removed member / admin, physical capture (SD card), supply chain, our own mistakes.
6. Verify every assumption against source (`file:line`) or the probe outputs. "Should be" is not evidence. If a finding
   is about real-system behaviour, name the on-node test that settles it (the owner prefers a bench test to another
   review round).
7. Require a negative control for every claimed fix.
8. Report numbered BLOCKER / MAJOR / MINOR (scenario, evidence, fix), each tagged **design** or **implementation
   detail** (security, ownership and interface findings are always design), and a verdict APPROVE /
   APPROVE-WITH-CHANGES / REJECT.
9. Do not propose new mechanisms where existing code already covers the case; do not add mechanisms for scenarios with
   no real field trigger. No secret values in your output. Read-only: write nothing but your output file; no ssh.
