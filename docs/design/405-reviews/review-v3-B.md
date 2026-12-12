# #405 signed boot (level 2), design v3 — review B, round 3 (security, trust boundaries, release pipeline, supply chain)

2026-12-12. Under review: `C:\src\v203\Batman\docs\design\405-signed-boot-design-v3.md` (branch `design/405-signed-boot`, HEAD `302e481`), with `405-slot-states.svg`, `405-ladders.mmd` (L0–L6), `405-bootloader-experiments.md`, `405-prior-art.md`, `405-prestart-decisions.md`, the two earlier B reviews, and `C:\src\v203\405-review\v3-release-pipeline.md`.

Code read: Batman `C:\src\v203\Batman` (same branch). Firmware `C:\src\v203\firmware`: the working tree is on `feat/109-kernel-security`, so every firmware file was read with `git show main:<path>` (main = `30c5aec`, the commit the design names).

Read-only throughout: no node, no network, no test run, no repo change. This file is the only thing written.

## Verdict

**APPROVE-WITH-CHANGES. The design can be frozen once the text changes of m1, m2, m5, m6 and m9 are made; no further full round is needed for them.**

| Severity | Count | Tags |
|---|---|---|
| BLOCKER | 0 | — |
| MAJOR | 0 | — |
| MINOR | 12 | 10 design, 2 implementation detail |

**Design BLOCKER / MAJOR open: 0.** The stop rule is not triggered by this review.

Why no MAJOR, stated so it can be challenged:
- The two round-2 design MAJORs are closed. M1 is closed by withdrawing the reformat and the nine-partition layout (I re-checked the three conflicting checks against the code). M2 is closed by the §2.7 table: every sub-item a–f has a row, the rows match the workflow files, and the claims about `gh attestation verify` match the measurement record line by line.
- The strongest finding of this round (m1) is a real weakness in one row of that table, and I considered MAJOR for it. I tagged it MINOR because (1) its outcome is inside the category the owner accepted as R-b (content on main that the owner did not look at), (2) its precondition is the R-b actor itself (the maintainer account), (3) the fix is one rule plus one negative control, with no change of structure or interface, and (4) in v2.0 what K signs is trusted only under the drill root. It still means **the sentence the owner accepted for R-b is not accurate as written**; that has to be corrected and told to the owner. If the owner reads the acceptance as "row 1 defeats account theft when I read the list", then for the owner this is a MAJOR; I report it as the first thing in my hand-back.
- Level 2 claims no enforcement at boot anywhere I could find. Two sentences still need a qualifier (m9).

## How I checked

✅ Verified against source or the measurement record (`file:line` in each finding):
- `build-firmware.yml` on firmware main: `workflow_call` only; actions pinned by tag (`:53`, `:79`, `:323`); `dl` cache restored (`:77-83`); payload packer fetched by raw URL at a pin of 7–40 hex (`:307-312`); artifacts kept 5 days (`:328`).
- `build-release.yml` runs on any tag push and has `contents: write`; `build-pr-bcm2711.yml` calls the same reusable workflow; `labeler.yml` is `pull_request_target` with a tag-pinned third-party action; four workflows use `openwrt/actions-shared-workflows/...@main`. None of these grants `id-token` in what I read (I did not read every line of every one).
- `stamp-batman-build.sh`: channel / N only from `batman-release.env` (`:39`), DIRTY on any tracked change (`:57`), `rel` needs `keys/release-root.pub` and `keys/release-min-serial` (`:84-85`), commits stamped as 7 hex (`:71`).
- **`/keys/` is in the firmware `.gitignore` with the comment "never commit"** (`.gitignore:46-47`); there is no `keys/` directory on main.
- `feeds.conf.default` on main pins all eight feeds with 40 hex.
- Sysupgrade stage 2 runs in a ramfs that has **no `/rom`** (`batman-slot:532-535` comment; `platform-ab.sh:40-42`: `RAMFS_COPY_DATA` carries no `/rom` path).
- `/boot` is mounted `-t vfat -o rw,noatime` with no check of the result (firmware main `79_move_config:17-18`), so it is root-writable only and an empty directory when the mount fails; the same hook moves `/boot/sysupgrade.tgz` to `/` and `80_mount_root:39-43` unpacks it as root.
- Bypass has one reader in the product (`cmd/batman-provhelper/converge.go:280-288`, used at `:249` and `s89.go:112`).
- Old node against a new payload: `sumName` accepts only `root.squashfs` and `boot/...` (`node/updwork.go:634-657`), so `boot.img` is refused in the first pass; `metadata` is cross-checked for `board`, `release` and the tar member size (`:526`, `:558`); key 8 is skipped when the manifest carries none (`node/update.go:339`).
- `sumName` today refuses any payload file whose name starts with `batman-` and the names `config.txt`, `distroconfig.txt`, `cmdline.txt`, `autoboot.txt` (`updwork.go:651-655`); `batman-slot` writes the cmdline itself from a constant (`:57`, `:708`).
- `assert_fw_sane` dies with rc 18 when the FAT count is not 2 (`batman-slot:276-277`); `boot-tidy`, `rollback` call it first (`:1091`, `:931`).
- `CMDLINE_COMMON` carries `rootfstype=squashfs,ext4` and `panic=10` (`batman-slot:57`).
- The measurement record's fields and negative controls are the ones the design quotes (v3-release-pipeline.md "實測").

⚠️ Inferred, not measured:
- A GitHub release (body and assets) can be edited by anyone with write access to the repo and keeps no history. From my knowledge of GitHub; not looked up in this round.
- `gh attestation verify` succeeds when any one of several attestations for a digest matches, and `--format json` returns all of them. From my knowledge of the tool; the measurement had one attestation only.
- With `boot_ramdisk=1` the bootloader's self-update may read `pieeprom.upd` from inside `boot.img`. From memory of the secure-boot documentation; not confirmed (m6).
- `rpi-eeprom-digest` writes a `ts:` line with the signing time. From memory; if true the "build twice, same hash" gate depends on the clock.
- Who can open `/dev/vcio` on the node. Not looked at (no node access).

❌ Not done:
- No node, no test, no network. No patent search (the design says none was made; I saw nothing close to a specific patented method).
- I did not re-read `halow-status`, `95-batman-storage`, `release/release.go`, or the App.
- Reviewer A's findings were not checked one by one.

## Prior art (first check)

§0a and §0b are present, sourced, and each difference from the official `signed_ota` example names the requirement (hard-coded partition numbers, `bf_pi4`, no FAT repair tool on the node). The conclusion "adopt the platform, add no mechanism" holds for the node half. For the release half the platform features are now actually used (`--source-digest`, `--source-ref`, `--deny-self-hosted-runners`, JSON fields), and the environment-with-reviewers feature is evaluated and declined with a reason. No finding.

---

## Findings

### m1 (MINOR, design — security / supply chain) Row 1's commit list starts at a point read from a record that the same account can edit; the residual table is not the union it says it is

**Scenario.** The maintainer account is taken over (the R-b actor). The attacker pushes commit M to firmware main, or to Batman main with a pin bump. He then edits the last entry of the signing record in the private repo so that "last signed commit" is M or later. Later the owner merges ordinary work, starts `release-build.yml`, fetches, and runs `release-sign.sh`. Row 1 prints "last signed commit → this one": M is not in it. The owner reads every line, confirms, touches the YubiKey. Every row passes and K signs an image containing M.

**Evidence.**
- §2.7 row 1 prints the list between "上一次簽過的 commit" and the commit to sign; row 10 says the record of what was signed is "私有 repo 裡的簽章紀錄", forgeable by "能改私有 repo 的人"; the text below the table says the record is a release in the private repo. Row 1's own "who can forge" cell names only the fake clone and the owner not reading.
- R-b says: accepted, "做法是第 1、12 列；剩下的是「確認了清單但沒看內容」". With the scenario above what is left is larger: the owner read everything shown.
- "殘餘（表裡「誰能偽造」那一欄的聯集）": the forgers of row 10 (private repo) and row 12 (YubiKey plus PIN) are in no row of R-a…R-e. R-e names only firmware main; row 8 depends on Batman main in the same way.
- R-c and R-d carry "列出，不處理" / "#514" in the column titled owner's decision, while the header and §14 say the owner accepted two residuals. Both let a bad image be signed.

**Why MINOR and not MAJOR.** See the verdict section. This is the same kind of gap as rounds 1 and 2 (a condition whose source is not authenticated), now down to one input of one row.

**Fix (no new mechanism).**
1. The start of the list comes from something the account cannot edit, checked before the list is printed. Material that already exists: the previous signed manifest S, verified with the release key chain, whose version string carries `+<feed7>.fw<fw7>`; the record must agree with it. Or the owner's local, append-only signing log. State which.
2. `release-sign.sh` prints the start commit with its date and the number of commits, refuses when the start is not an ancestor of the commit to sign (history rewrite), and takes the start as an explicit argument for the first `rel`.
3. Row 1's forger cell and R-b's "what is left" are rewritten. Add the two missing residual rows (signing record; K custody with a pointer to the existing key table). R-e names all three repos and says the protection must also bind administrators.
4. R-c and R-d get an explicit owner decision or the header stops saying "two".

**Negative controls** (each must sign on a version without the check): record edited so the start moves forward past a commit → refused or shown; start not an ancestor → refused; record missing → refused, not "first release".

### m2 (MINOR, design — key lifecycle) The drill root's lifecycle does not say what happens to K

**Scenario.** v2.0 signs `2.0.3-rel.N` with K on the YubiKey under the drill root, under residuals accepted "until v3.0". At v3.0 the real R is generated and endorses a K. If it is the same K, every S signed during the drill verifies under the real R. A drill-era payload that the version rules still admit is then installable on a production node, and that payload's rom carries the drill root, so installing it swaps the node's trust anchor back.

**Evidence.** §2.7 "演練根的生命週期" covers the root, the three repos and the bench nodes; K is not mentioned. `254-p3-impl.md` §3.7.1: the minimum serial is per root, and R endorses K by public key.

**Fix.** One sentence in that paragraph and in `security-architecture.md` §3: the drill K is retired with the drill root (the real R endorses a newly generated K), or the first production image's version floor is above every drill-signed version; say which. Negative control in the root-change rehearsal: a drill-era S with a production endorsement → refused.

### m3 (MINOR, design — claimed protection without a check) "Every action pinned by SHA", "no cache restored", "attestation step in its own job" are statements about a file; nothing refuses when the file regresses

**Scenario.** Months later a PR to firmware re-adds a `uses: ...@v6`, or the release path again reaches the `actions/cache` step of the shared `build-firmware.yml` (today unconditional for a full build, `:77-83`). The run is on main, by dispatch, attested. Rows 2–11 pass. The cache content is in neither the commit nor the provenance, so this is outside R-a as the owner accepted it (R-a lists actions, runner packages and unpinned downloads; the cache is listed as closed).

**Evidence.** §2.7 "怎麼建" states the three properties; no row of the table and no negative control in §11 or in the pipeline note checks them. The workflow files at the commit are available to `release-sign.sh` through the local clone of row 1.

**Fix.** Row 11 gains: in the local clone at the commit, `release-build.yml` and every workflow it calls have only 40-hex `uses:`, no cache step on the release path, no `continue-on-error` on a gate, and the packer is not fetched by URL (`build-firmware.yml:307-312` is on this path today). The same lint runs in CI. Also require the Batman pin to be 40 hex (the packer's own sed accepts 7; a 7-hex string can also be a branch name). Negative controls: one tag-pinned action → refused; cache step present → refused; 7-hex pin → refused.

### m4 (MINOR, design — verification detail) Several attestations for one digest; unmeasured items are not in the assumption table

1. `boot.img` and `boot.sig` are reproducible by design (§2.5), so the same digest will be attested by more than one run. The check must find **one** attestation that satisfies rows 2–5 together, not read the first entry and not match fields across entries. Also compare `buildSignerURI`, which the measurement shows and row 3 does not use. Negative control at the first trial run: the same `boot.img` attested from a branch run and from the main run → the branch one never satisfies the rows; a first-entry-only implementation fails one of the two orders.
2. §5 says the remaining assumptions are A1–A10 and that each enters the trace table. Missing from it: the two provenance cases not measured (`workflow_dispatch` on main; reusable workflow), the YubiKey 9c "touch every time" policy (row 12, and R-b leans on it), the secret-scanning check for the public key, and (1) above. Add them with their tests.
3. The `release-sign.sh` tests should run on real captured attestation bundles (probe branch, PR, main). If a stub `gh` is used, list what the real service enforces that the stub does not.
4. If `rpi-eeprom-digest` stamps the signing time (⚠️), the "build twice" gate passes or fails by the clock; fix the timestamp from `SOURCE_DATE_EPOCH` and run the two builds at least a second apart.

### m5 (MINOR, design — interface) "`ab-layout` and `eeprom-verified` are read only from `/rom`; missing → every reader refuses" meets a reader that has no `/rom`

**Scenario.** ssh sysupgrade, new format. Stage 1 passes. Stage 2 runs `batman-slot stage-root` in the ramfs; `fw_part` now needs `ab-layout`; `/rom` does not exist there; rc 18 after services were killed; the node reboots unchanged. Every ssh sysupgrade fails this way.

**Evidence.** `batman-slot:532-535`; `platform-ab.sh:40-42`. Round 2 m4 (last bullet) raised the ramfs; §2.6 handles it for `vcgencmd` only.

**Fix.** §6a row: in stage 2 the reader uses the copy stage 1 placed from `/rom` (the `/rom/...` path in `RAMFS_COPY_DATA`), and nothing else. T5's sysupgrade leg is the test; negative control: without the copy T5 fails with rc 18.

### m6 (MINOR, design — attack surface) What an update can write did not only shrink: the kernel command line, `config.txt` and `distroconfig.txt` moved from the node into the payload, and the node no longer checks any name inside it

**Evidence.**
- Today the node writes the cmdline from its own constant and an update never replaces `config.txt` / `distroconfig.txt` (design §1); the worker refuses those names and any `batman-*` name in a payload (`updwork.go:651-655`).
- After the change all of them are inside `boot.img`, which the node treats as one opaque file. §11 says "更新包能寫的更少" and "攻擊面的變化：…從一類變成固定兩個".
- §2.8 keeps `batman_bypass=1` on the cmdline as a bypass condition. A payload can now carry it; before, no payload could.
- The CI gate of §2.5 checks that some files are present and two are absent. It does not fix the list of files, nor the exact content of the two cmdline files.

No actor gains anything: a K-signed payload already decides the kernel and the rootfs. The point is that an enforcement moved from the node to the release tools, and the design should say so and make the gate match what the node used to refuse.

**Fix.** §11 states the move. The gate (CI and `release-sign.sh`) becomes an allow-list: `boot.img` contains only the expected classes of files, and each cmdline file equals `<CMDLINE_COMMON> root=PARTUUID=<GUID> batman_slot=<X>` exactly. Add to the deny cases `pieeprom.*`, `recovery.bin`, `autoboot.txt`, `tryboot.txt` (⚠️ whether the bootloader self-updates from inside a ramdisk is not confirmed; "更新包不帶 EEPROM" in §2.6 rests on it). Negative controls: an extra file → refused; `batman_bypass=1` or `init=` appended to a cmdline → refused.

### m7 (MINOR, design — lifecycle) A release whose verified list no longer contains a node's EEPROM leaves that node unable to update, and the stated way out does not exist on that node

**Scenario.** Release N+1 ships `eeprom-verified` without timestamp X (a slip, or a version withdrawn on purpose). Nodes with EEPROM X install it (the write is done by N, whose list has X), commit it, and from then on refuse every write. Shipping N+2 with a corrected list does not help: the check runs in N+1's rom. Recovery is a reflash of each card or of each EEPROM.

**Evidence.** §2.6: the list is a file in the running rom; §7 dead ends: "直到清單或 EEPROM 更新". Round 2 m3 point 4 raised the same for the floor; §15 lists m3 as handled, this point is not in §2.6.

**Fix (rules, not mechanisms).** (1) State the exit correctly: reflash the card or the EEPROM. (2) Entries are not removed by a release; `release-sign.sh` row 11 compares the list with the previous signed release's (superset or explicit override by the owner). (3) Decide whether a trial image whose own list lacks the running EEPROM may be committed; if not, it is an autocommit health condition and reverts by itself. (4) State that the bench rom has no override for the EEPROM check, and that stage 2 refuses when stage 1 left no record (`sysupgrade -F`). T13 gains the case.

### m8 (MINOR, design — contract; open from round 2 m6) The flashing tool is a new verifier and a new reader with no contract

- "先驗 S 再寫卡" (row 7, T1): against which root, for which build kind? `wsl` builds carry no root and are what the bench flashes every day. Taken literally they cannot be flashed, so a skip flag will exist, and that flag is the fail-open path. Rule by the payload's stamp: `rel` → must verify under the pinned root, no flag; bench → T; plain `wsl` / `ci` without a root → not verified.
- Which `eeprom-verified` does it use: its own checkout or the one inside the payload it flashes? Only the second is what the node will enforce.
- How does it read "that machine's" EEPROM version before flashing (ssh to the old card, the operator types it)? A board with no card cannot answer. This is a conversation across a boundary with no ladder, and boundary B9 (factory / repair ↔ node) is not in §6e.
- Row 7's "who can forge: nobody" holds for the hashes; for the card it holds at flashing time and for whoever controls the flashing computer and the pinned fingerprint.

### m9 (MINOR, design — security statements) Sentences and baseline entries that still read as more than level 2 gives

1. §11: the demonstration is to say "沒簽或簽錯的更新包被節點拒絕". True on the App path. On ssh sysupgrade the node does not verify S (I-6), and the demonstration runs on bench roms, which have ssh. Add "經 App" and one line that an unsigned new-format payload is accepted by root's sysupgrade. Round 1 m1 said this.
2. L3 is listed as crossing B14 (§10) but draws no "hostile, well-formed payload" case; the honest case is "accepted: this path has no update signature".
3. T14 still has no rule that `halow-status` never prints "signed / verified boot", and no note that `BATMAN-VERIFIED` means read-back (round 2 m7).
4. §12, `sp800-193-crosswalk.md`: row 4.1.1-7 (`:52`) credits dm-verity to "v2.0 #405"; "v2.0 不強制" is not the correction, it is not in #405 at all (#109).
5. §12 is missing: `docs/boards-and-builds.md` §1 (a rule-setting file; today it says the EEPROM check is a warning at 2025-08-20); threat model asset A12 ("exists only in state ON": a boot signing key now exists in state OFF and is public); the R116 table for the root CLI verb `test-invalidate`.
6. `405-ladders.mmd` L5 still has the round-2 wording ("head_sha on main", "stamp commits = the pin"); §2.7 requires equality with the given commit and the local HEAD. The ladder is a baseline.
7. Dangling references: "A13" (§2.1), "A15" (§2.5, twice); the table has A1–A10.

### m10 (MINOR, design — privilege; open from round 2 m10) `test-invalidate`

§6 and §11 still give two descriptions ("exists only on a bench rom"; "the `rel` gate refuses bench"). State that it is a run-time check of the rom's stamp, like `bench_rom()` (`batman-slot:537`), that it refuses the running slot and the committed default (otherwise a bench script reaches the E6 dead end), and that it obeys the EEPROM rule. Negative tests, missing from §11: on a production rom → refused; aimed at the running slot → refused; in the stage-2 ramfs (no `/rom`) → refused.

### m11 (MINOR, implementation detail) Rule 3 and `invalidate_slot` in three states the text does not cover

1. **Two names** (`BOOT.IMG` and `BOOTOFF.IMG` on one cluster chain, §9): a write is refused, but rule 3 or `test-invalidate` would rename one name onto the other. On vfat that removes the existing entry and frees the chain both names share. Rule: with two names skip ①, do ② and ③. T6: two-name image plus a below-floor root → not selectable, used-cluster count unchanged, later write still refused.
2. **Outer FAT not mountable**: §2.2 says do ② directly; `boot-tidy` calls `assert_fw_sane` first, which ends with rc 18 when the FAT count is not 2 (`:276-277`, `:1091`), and §2.5 keeps that check. The slot is not bootable either way (E5a), so this is not a hole; the two sentences disagree. T6 case decides.
3. **"Clear the root head"**: the cmdline says `rootfstype=squashfs,ext4`. Define the cleared length so that no ext4 superblock (offset 1024) survives. T6: after ② neither type mounts.

### m12 (MINOR; 1–5 design, 6–8 implementation detail) Small items still open from round 2

1. Marker content: print only printable ASCII in `halow-status` and any diagnostics bundle (m2.3).
2. Bypass exit on v2.3 (eMMC cannot be pulled; rpiboot) belongs in the §2.8 v2.3 bullet (m2.4).
3. §6d has no row for T11 (reflash is the only way in; the node returns to F1) nor for maintenance mode (m8).
4. Threat-model mapping in §11 omits R71 (rule 3 is what serves it), R80 (bypass and unverified EEPROM are visible only on a bench rom or as one App reason) and R116.
5. The parameter file that allows the dev boot key: default value not stated (should be "refuse"); tying it to "the image's root is the drill root" was proposed and neither adopted nor declined (m5.4). The `boot-key=<fingerprint>` line printed by CI has no stated reader; `release-sign.sh` must decide from its own verification.
6. Nothing makes the release tools refuse a new-format manifest without key 8 equal to the constant (m9).
7. `release-build.yml` next to the existing `build-release.yml` (runs on any tag, `contents: write`): rename one or remove the old one (m12).
8. `keys/release-root.pub` "enters the repo by a PR", but `/keys/` is ignored with "never commit" (`.gitignore:46-47`; stamp header). The PR must un-ignore exactly two files and keep `keys/lab-authorized-keys` ignored.

---

## Level 2 adds no enforcement at boot: what is claimed, and whether each claim has a mechanism and a negative test

| Claim | Mechanism | Negative test | Result |
|---|---|---|---|
| The bootloader does not read `boot.sig` | — (stated as absence) | E1b, E1c on the real Pi 4 | Stated consistently: header, §2.4, §2.5 gate name, §6f, §11, L0 |
| The update signature still gates what is written | Unchanged chain R → K → S → key 4 → `SHA256SUMS` with exactly three names, checked in three places | T9, T10; "one more name → refused"; the existing signature tests in the suites §8 lists | Holds **on the App path**. Needs the qualifier of m9.1, and a named row for "new-format payload with a wrong S → refused, slot untouched" |
| The pipeline and the signing tool refuse a bad `boot.img` | CI gate, re-run by `release-sign.sh` row 11 | "one byte changed → `boot.sig` fails"; not 48 MiB; cmdlines swapped; twelve per-row cases | Holds for the listed properties. Not yet an allow-list (m6); pinning and cache have no check (m3) |
| The public dev boot key is never trusted by a customer machine | `dev-boot-key.fpr` (the OTP form of the hash) + CI check that the repo key equals it; the refusal itself is in the #115 provisioning tool; from the first production key `release-sign.sh` refuses dev-signed `rel` | CI check: this ticket. "Feed the dev key → refused": named, owed by #115 | Acceptable: the reader is written as missing with its test and ticket. Today no machine trusts it for the one board that was read; the other two are an assumption (A6) |

No sentence claims that a node refuses an unsigned boot image.

## The new inputs and rules, one by one

| Item | Who can make it go their way | What they gain | Finding |
|---|---|---|---|
| `/boot/BATMAN-BYPASS` | root; card holder. Not an unprivileged process (vfat, root-owned, `79_move_config:17`). Not an update: names are fixed, and today's worker already refuses `batman-*` | A locked node; on a bench rom, the state in which dropbear takes lab keys (same as any F5) | Sound. Content filter: m12.1 |
| Mount-point check | root only (mount) | — | Sound; fail-closed to `f5 internal`, bounded at 3 |
| Verified EEPROM list via `vcgencmd` | Pass or fail: root (replace the tool), card holder (`recovery.bin` on p1). Fail only: our own release (m7) | Fail = the node stays on its version. No actor below root can cause it | Sound for attackers; m7 for our own mistake |
| Rule 3 on an unverified EEPROM | — | Does a below-floor slot stay runnable? **No**: after ②③ it is "I – B": the kernel finds no root, `rollback` cannot read a version, `arm` / `tryboot-other` refuse B. A crash between ② and ③ leaves "I – –", which boot-tidy marks at the next boot | Sound. Edge states: m11 |
| Three fixed names; `metadata` uncovered | Transport tamperer (compromised provd) can change `metadata` | Only a refusal: `board` and `release` are compared with S, `size` with the tar member (`updwork.go:526,558`) | Sound |
| Key 8 as a constant | — | Old node: honest "reflash". Absent key 8 is only a late refusal | Sound; m12.6 |
| `ab-layout`, `eeprom-verified` from `/rom` | root | — | m5 (stage 2) |
| `test-invalidate` | root on a bench rom | Disable the other slot | m10 |
| "I H B" | — | Boots if the bootloader lands on it, never armed or committed; rule 3 still judges it by version (§3.2 point 3 does not look at B) | Sound |
| Holder of update rights, not root | — | Cannot write p1, markers, outer `config.txt`, slot choice. Can now deliver cmdline and config inside `boot.img` | m6 |

## §2.7 row by row

| Row | Stops | Still passes |
|---|---|---|
| 1 | An old commit; a commit not on the owner's main; a pushed commit the owner reads in the list | A commit hidden by moving the list's start (m1); a list confirmed unread (R-b) |
| 2 | Artifacts of another commit | Unfaithful build of the right commit (R-a) |
| 3 | PR builds, other branches, tags, push-triggered runs, other workflows | A regressed `release-build.yml` on main (m3) |
| 4 | Self-hosted runners | — |
| 5 | Another run or attempt of the same commit | — |
| 6 | Swapped or damaged downloads | — |
| 7 | Inconsistent payload | For the card: see m8 |
| 8 | A feed commit from a branch or a fork | Other feeds' pins: only as a line in the list (R-b) |
| 9 | bench / wbox / dirty / wrong channel; stamp not matching the commits | Stamp written by an unfaithful build (R-a) |
| 10 | Re-signing a version; going backwards | Record edited (m1) |
| 11 | Structural errors in `boot.img`; wrong root key; test seams | Anything the gates do not look at (m3, m6) |
| 12 | Signing without a person | Touch policy not yet tested (m4.2) |

Residuals: R-a and R-b are stated correctly as categories. They are **not** the only ones through which a bad image can be signed: R-c and R-d also are (listed, no explicit owner decision), and the two missing rows of m1 amplify R-b. The claims about the workflows and about `gh attestation verify` match the files and the record; I found no misquote.

---

## Earlier B findings

**Round 1**

| Finding | Status |
|---|---|
| M1 pre-sign comparison undefined | Closed (§2.7 table, measured). Remainder: m1, m3, m4 |
| M2 how CI builds `rel` | Closed. Detail: m12.8 |
| M3 dev-key check contradictory and misplaced | Closed (§2.5) |
| M4 readers not all listed | Closed from my side: each has a test or a "missing" row with its PR |
| M5 EEPROM only a warning | Closed (§2.6). Remainder: m7 |
| m1 `format=` not signed | Closed; the App-path qualifier is still owed (m9.1) |
| m2 key 7 as format switch | Closed |
| m3 key 8 | Closed; m12.6 remains |
| m4 loop mount | No longer applies |
| m5 "no new enforcement" wording | Mostly closed; m9 |
| m6 evidence for A2 | Closed by E1a, E1b, E1c |
| m7 migration | Closed for T9 / T10; the T11 row is still missing (m12.3) |
| m8 card content not tied to a signed release | Closed by row 7; m8 remains |
| m9 reproducibility untested | Closed (gate); note m4.4 |

**Round 2**

| Finding | Status |
|---|---|
| M1 reformat against key 8 / FAT count / precheck | **Closed** by withdrawal; outer `config.txt` is written once; `fw_part` from `ab-layout` (E5b) |
| M2 a (fields to verify) | **Closed**: row 3, measured, "`--repo` alone passes" reproduced |
| M2 b (tags) | **Closed**: main only, checked twice |
| M2 c (version as input) | **Closed**: version in git, row 10 |
| M2 d (7 hex, undefined pin) | **Closed**: 40 hex, local clone, ancestor check; add the 40-hex refusal (m3) |
| M2 e (cache) | Closed in intent; **no check** (m3) |
| M2 f (residual incomplete) | Closed as a category (R-b, accepted); the remainder sentence is inaccurate (m1) |
| M3 p7–p9 position | No longer applies |
| m1 readers of p1 | Closed (§2.8, #115 list) |
| m2 bypass marker | Points 1, 2 closed; 3, 4 open (m12.1, m12.2) |
| m3 EEPROM premise | Points 1, 2, 3, 5 closed; 4 open (m7); 6 partly (m7.4) |
| m4 `mkfs.fat` target, `ab-layout` | Closed; the ramfs point is now m5 |
| m5 not-to-be-trusted list | Points 1, 2, 3, 6 closed; 4, 5 open (m12.5) |
| m6 flashing tool, three build kinds | **Open** (m8) |
| m7 remaining wording | Mostly closed; m9.3, m9.4 |
| m8 T11 row | **Open** (m12.3) |
| m9 key 8 forced by the tools | **Open**, implementation detail (m12.6) |
| m10 `test-invalidate` | **Open** (m10) |
| m11 two bench cases | No longer apply (no reformat, six partitions) |
| m12 workflow names | **Open**, implementation detail (m12.7) |

Nothing that closed a finding opened a new hole, with one exception to note: closing M2-f by a commit list introduced the list's start as a new unauthenticated input (m1).

## STRIDE per boundary / flow

"Unchanged" = not touched by this design. Brackets name the finding.

| Boundary / flow | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 release → node; F14 | Update signature unchanged | Three fixed names; `metadata` only causes refusal | otalog | none | New-format refusal paths all leave the slot untouched | Payload cannot write p1, markers, slot choice; delivers cmdline / config inside `boot.img` (m6) |
| F-405e CI → owner's computer | Other workflow / ref / trigger refused by rows 2–5 | Cache and unpinned actions closed only by intent (m3); several attestations per digest (m4) | No "who triggered" in provenance; run and attempt recorded | none | Actions stopped → no release (stated) | Who controls main decides content: R-b; list start editable (m1) |
| Owner's computer, `release-sign.sh`, K | — | Local clone and `gh` trusted (R-d) | Record in a private repo release, editable (m1) | K in the YubiKey | Artifacts expire in 5 days (stated) | Drill K carried into production (m2); dev-key parameter default (m12.5) |
| Key becoming trusted (OTP / EEPROM; level 3, v2.3) | Public key = anyone signs | List form and binding now defined | — | private key public by design | irreversible | Enforcement owed by #115, written as missing |
| B8 card: slot outer FAT | Level 2: not defended, stated | Replace, rename; one byte of outer `config.txt` stops updates (stated) | — | none | Both slots renamed = E6 | no more than root |
| B8 card: p1 | — | `autoboot.txt`, marker, `sysupgrade.tgz`, `recovery.bin` (listed for #115) | Marker content printed unfiltered (m12.1) | none | Marker or unmounted p1 = locked | Level 2: no more than root |
| B9 factory / flashing ↔ node | Which root verifies the card's payload (m8) | Tool's own list against the payload's (m8) | — | — | Unreadable EEPROM version on a blank board (m8) | Skip flag = fail-open (m8) |
| F-405g `vcgencmd` → `batman-slot` | — | root only | — | — | Our own list regression (m7) | — |
| F-405b `batman-slot` → outer FAT and root | — | Single writer | BAD carries the reason | — | Two-name state under rule 3 (m11) | `/rom`-only reading; stage 2 (m5) |
| F-405d `bootinfo` → helper | — | Format unchanged | — | no longer prints `distroconfig` | — | — |
| F-405f helper → marker | — | root / card | one status line | none | lock | bypass is never more open than other F5 |
| B5 / B6 / B11 / B15 | Unchanged | Unchanged | Unchanged | Unchanged | New reason code for an old App: reviewer A's area | Unchanged |

## R-n coverage

| Requirement | This design | Note |
|---|---|---|
| R39 | Kept, with stated residuals | Provenance is material; rootfs not reproducible (#73) |
| R71 | Kept | Rule 3 now also acts on an unverified EEPROM. Not named in §11 (m12.4) |
| R75 | Kept | `/boot`, `ab-layout`, `eeprom-verified`, `vcgencmd` unreadable → refuse |
| R77 | Kept on the node; kept at the release end by row 1 and row 10 | Row 10's record is editable (m1) |
| R79 | Kept for the dev boot key | Drill K not covered (m2) |
| R80 | Slightly weaker | m12.4 |
| R82 | Kept | — |
| R115 | Kept | The statement "can write less" needs m6 |
| R116 | One new root CLI verb, not listed | m9.5, m10 |
| §10-7 | Wider, written and accepted | Remainder of R-b inaccurate (m1) |
| L9, T-SE7 | Unchanged, correctly not claimed | — |
| `security-architecture.md` I-6 | Kept | The demonstration sentence must respect its limit (m9.1) |

## Actors

| Actor | Tried | Result |
|---|---|---|
| Remote, no owner key | New inputs reachable from the network | None; one new reason code |
| Local unprivileged process | Marker, `/boot`, run dir, `batman-slot` verbs, `vcgencmd` result | Nothing reachable. `/dev/vcio` permissions not checked (⚠️) |
| Compromised provd / container | Tamper the upload; provoke refusals | Refusals only |
| Removed member / admin | Old signed payloads | Version rules unchanged |
| root on the node | Marker; rename; outer `config.txt`; EEPROM through p1 | All possible, all stated (S-A) |
| Card holder | Same, plus replace anything | Not defended at level 2, stated |
| Supply chain: a run, an action, a runner package | — | R-a, accepted |
| Supply chain: whoever controls main / the account | Push, then hide it from the list | m1 |
| Our own mistakes | List regression (m7); workflow regression (m3); flashing unverified (m8); `/rom` in stage 2 (m5); drill K reused (m2) | As listed |

## After this round

- No design BLOCKER or MAJOR is open from reviewer B.
- Text changes to make before the freeze commit: m1 (and tell the owner that R-b's "what is left" was incomplete), m2, m5, m6, m9.
- Into the findings register / the implementation PR checklists, each with the test named above: m3, m4, m7, m8, m10, m11, m12.
