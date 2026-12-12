# #405 signed boot design v3 — review A (round 3)

2026-12-12. Under review: `C:\src\v203\Batman\docs\design\405-signed-boot-design-v3.md` (branch `design/405-signed-boot`, HEAD `302e481`), `405-slot-states.svg`, `405-ladders.mmd` (L0–L6), `405-bootloader-experiments.md`.
Focus: mechanism, interfaces, lifecycle, state model. Security is reviewer B's lead; I read the whole document and give the two tables the brief asks for.

Read-only: no repo file changed, no device or host touched, nothing posted. This file is the only output.

**Verdict: APPROVE-WITH-CHANGES.**
**Design BLOCKER: 0. Design MAJOR: 0.** One MAJOR tagged implementation detail (M1). 12 MINOR tagged design (text of the design, no structure or interface shape changes), 8 MINOR tagged implementation detail.

The structure holds: six partitions unchanged, the platform's `boot.img` / `[boot_partition=N]` / `PARTITION_WALK`, a fixed-size file overwritten in place, the name as the switch, the disable order ①②③, the EEPROM verified list. Every round-2 design MAJOR of reviewer A is closed, and none is closed by something that opens a new design MAJOR. What v3 adds (rename outcomes, rule 3 half action, boot-tidy rule 2) opens one implementation-level hole (M1) and a set of rows and contract lines that are missing but need no new mechanism.

By the owner's rules the design can freeze once the design MINORs are written into the text (they are wording, rows and conditions); M1 and the implementation MINORs go to the implementation PR checklist with the tests named here.

| Severity | Count | design | implementation detail |
|---|---|---|---|
| BLOCKER | 0 | 0 | 0 |
| MAJOR | 1 | 0 | 1 (M1) |
| MINOR | 20 | 12 (D1–D12) | 8 (I1–I8) |

## 0. What was checked, what was not

- Verified by reading (whole files): design v3, experiment record, ladders, SVG text, `brief-v3.md`, `review-v2-A.md`, the findings list of `review-v1-A.md`; `batman-slot` (all 1181 lines), `platform-ab.sh:1-60,130-389`, `bootfacts.sh:1-50`, `init.d/batman-reboot`, `95-batman-storage:205-240,405-480`, `92-batman-ramoops-fix`, `halow-status` (slot lines), `node/update.go:20-240`, `node/updwork.go:495-515,625-660,690-760,900-1001`, `cmd/batman-provhelper/converge.go:270-290` and `update.go:24-29`, `build-ab-payload.sh:70-109`, GPT lines of `build-gpt-ab-card.sh` / `build-ab-image.sh`, firmware `79_move_config`, `bcm27xx/image/Makefile:15-40`, `generic/config-6.6:4422`, `255-sl7-slots.md` (§0, §4.2, §8a, §9 rows, line 133, 273-274), `lifecycle-states.md` (S-slot, S-ota, S-bypass, T15, T23), App `batman-proto/src/swupd.rs:95-150`.
- Inferred, not verified here (each names the test that settles it): Linux `fs/fat` behaviour for rename onto an existing name, for rename across two directory sectors, and for `dirsync` (M1, D8) — from my knowledge of `namei_vfat.c` / `dir.c`; there is no kernel tree in the two repos.
- Not done: any device behaviour; `release-sign.sh` / CI security detail (reviewer B); the threat model beyond B8, B14, F14, R39, R75, R77, R79, R115; `254-p3-impl.md` beyond what the design quotes; firmware `80_mount_root:39-43` (the file is not in `target/linux/bcm27xx/base-files/lib/preinit/`; the citation was not located).
- Note: the local firmware checkout is on `feat/109-kernel-security` (HEAD `4d8fadd`), not the `30c5aec` the design names; `build-firmware.yml:328` was checked with `git show 30c5aec:` and is correct there.

## 1. Prior art and existing platforms

§0a, §0b exist, with sources and a difference table; the conclusion is "adopt the platform". Passed. No patent met; both the design and the survey say no patent search was done (owner's decision). One gap is D10.

## 2. MAJOR

### M1 (implementation detail) `invalidate_slot` step ① on a slot that already has both names frees the cluster chain both names share

**Scenario.** A write to slot T is cut during step 2-① and leaves both `BOOT.IMG` and `BOOTOFF.IMG` pointing at one chain (design §9 row "2-① two names"). The design handles the next *write* (refused, rc 18). It does not say what *disable* does on that slot. Disable reaches it by: (a) bench `test-invalidate`; (b) the operator runs `rollback` to T (allowed: I and no B, the content is the valid old image), the node then updates the other slot, commits, and on the next boot boot-tidy rule 3 finds T below the new floor; (c) the same with "step 8 two names". §3.2 rule 3 then runs ①: rename `BOOT.IMG` to `BOOTOFF.IMG` while `BOOTOFF.IMG` exists. On Linux vfat a rename onto an existing name unlinks the target inode, and its clusters are freed when it is evicted; here those are the same clusters the surviving entry points at. Result: a 48 MiB directory entry whose chain is marked free. The next small file (`BATMAN-BAD`, `BOOTNEW.SIG`, on slot A also `autoboot.txt` staging) allocates inside it; the write precheck then sees "exactly one 48 MiB file" and overwrites in place through a broken chain; vfat reports the bad chain and (`errors=remount-ro`, the default; `/boot` is mounted `rw,noatime` only, firmware `79_move_config:17`) turns the FAT read-only. On slot A that FAT is `/boot`: `autoboot.txt` can no longer be written, so no commit and no rollback until a reboot.

**Evidence.** Design §3.2 rule 3, §7 dead ends (last bullet: "cannot be written again" — nothing about disable), §9 (rows "two names"), §6b (`invalidate_slot` row has no condition). `batman-slot:1089-1108` (boot-tidy calls `invalidate_slot` for a readable slot below the floor). Kernel behaviour: inference (see §0).

**Why implementation detail.** The structure and interfaces stay as they are; the fix is one condition. It is MAJOR because the unconditioned step damages the FAT that holds the slot-selection file.

**Fix (one rule).** "Two names" → `invalidate_slot` skips ① and does ②③ only (the kernel layer; state "I – B", the same state the design already defines for the unverified EEPROM). No file operation ever targets a name that exists. Add the row to §6b, §7 (transition from "two names"), §9.

**Test (T6, offline, loop image; add to the PR checklist).** Hand-made outer with both names on one chain → `boot-tidy` with the other slot below the floor, and `test-invalidate` → afterwards: FAT region and both directory entries byte-identical, root head cleared, `BATMAN-BAD` present, `fsck.fat -n` reports only the known duplicate. **Negative control:** the unconditioned ① on the same image must FAIL (FAT region changed / `fsck.fat` reports the chain free).

## 3. MINOR — design (to be written into the design text before the freeze; no mechanism added)

| # | Finding | Scenario and evidence | Fix |
|---|---|---|---|
| D1 | The lasting "this slot cannot be written" states have no dependent rows for the worker and the App | States the mechanism can rest in until a reflash: two names; neither name and no room for a second file; a new file whose creation was cut (I3); outer mounts no more. §8 has no row for them. What the dependents do today: `batman-slot` rc 18 → `slotReason` 21 (`node/update.go:45-69`) → App "節點現在無法寫入，請稍後再試", or after phase 2 "這次寫入失敗…請再更新一次" (`swupd.rs:134-135`). The design itself says this text is wrong for a lasting state and gives the EEPROM case its own code (§2.6); the same reasoning applies here. `bootinfo` cannot show the state (fixed three fields), so `update.check` passes and the owner uploads the whole payload before each refusal, unless the check sits in `node_checks` (run by `precheck-node`, `node/update.go:325`) — the design does not say where it sits. (Round 2 I rated the same class of gap for the EEPROM, m5, MINOR design; same scale here. The states are far rarer than the EEPROM one.) | §8: one row per state × {worker, App, `halow-status`, `boot-tidy` (M1), `rollback` / `tryboot-other`}. Put the "one image file, right size" check in `node_checks` so `precheck-node` refuses before the upload. Reuse the new lasting-refusal reason code (D5) with a text that says "needs the maintainer / reflash". Test: T6 images → `precheck-node` rc and the App text; negative control: with the check only in `precheck`, the refusal comes after the upload |
| D2 | boot-tidy rule 1 "(or the outer does not mount) → clear the root head, write BAD" and new rule 2 act on "cannot read"; the frozen baseline says cannot read → nothing | (a) A mount failure of the other slot's outer at one boot (I/O error under a sagging supply, memory) makes rule 1 clear the root head of a healthy fallback slot: lost until the next update. Frozen rule: "Cannot tell, cannot read, low supply → nothing this boot" (`batman-slot:1087-1088,1099`; `255-sl7-slots.md` §4.2; `lifecycle-states.md` T23 "讀不到版本 → 不標"). This is round-2 A-m1, still in §3.2 and L4. (b) The design also keeps `count_fats` in `assert_fw_sane` (§2.5), and boot-tidy calls it first (`batman-slot:1091,277`): with the boot sector gone (E5a) boot-tidy dies rc 18 before rule 1, so the only "does not mount" rule 1 can meet is the damaged-or-transient kind. §2.2 "outer does not mount: `invalidate_slot` does ② directly" has the same conflict. (c) Rule 2 ("root head is not a squashfs → write BAD") does not separate "read failed" from "read, magic differs" (`part_fstype` prints `unknown` for both, `batman-slot:136-143`), does not say it is skipped when BAD exists (else the below-floor reason is overwritten each boot), and does not say whether `power_ok tidy` gates it. §12 lists for T23 only "the idempotent check looks at the name" | Rule 1: outer does not mount → no action, one log line (as today). "Finish ②③" only when the outer mounts and has no `BOOT.IMG`, and only the missing part (H still there → clear; B absent → write). Rule 2: only on a successful read whose magic differs, only when B is absent, behind `power_ok`. State in §12 that T23's "unreadable → not marked" changes for exactly that case. Tests: T6 rows "outer mount fails once → other slot untouched" and "root read error → no BAD"; negative control: the v3 text as written clears the root |
| D3 | The dead end "both slots unbootable" names a way out that the experiment does not support | §7 and §12: "take the card to a PC and rename one slot's `BOOTOFF.IMG` back (done in the E6 recovery)". In E6 the images were renamed by hand and both root partitions were intact. In the product, the slot that carries `BOOTOFF.IMG` was disabled by `invalidate_slot`, whose step ② cleared its root head; the running slot was never renamed (it failed some other way). Renaming the disabled slot back gives "I – B": the kernel finds no root, reboots, the other slot cannot boot, and the node loops. The planned text for `docs/flashing-and-recovery.md` would lead into that loop | Way out = reflash. Keep the PC rename only for "a slot whose image was renamed by hand / by the 'neither name' outcome and whose root is intact", and say so |
| D4 | p1 unreadable now locks the node; the lifecycle row cites E5b, where the node ran | §2.8: `/boot` not a mount point → `f5 internal`. In E5b (p1 boot sector zeroed) the node came up on B and was reachable; with v3 the same card state gives a locked node (mesh down, up to 3 joinwatch restarts), ended only by a reflash. §6d and the cycle table mention the new source of `f5 internal`; the lifecycle row "outer is not a valid FAT … done on the device (E5a, E5b)" does not, and §14 says no new decision is asked. p1 is the FAT that is always mounted rw and the one slot A's 48 MiB image is rewritten on. It follows R75, so it is not a contradiction; it is an availability change the owner has not been shown as one | Split the lifecycle row: p3 unreadable (unchanged) / p1 unreadable (node `f5 internal`, owner sees F5, exit reflash, test T-B4 on a real card with p1's boot sector zeroed, since E5b predates the rule). List it under §14 as acknowledged by the owner |
| D5 | Four interface lines without a contract row | (1) `BATMAN-BAD` content becomes a parsed field: `begin_write` is idempotent "when B says writing" (§3.1), `halow-status` prints a line "when B's reason is writing and `BOOT.IMG` exists" (§8); §6a says "content is the reason" and today a date is appended (`batman-slot:420`). (2) `halow-status` must learn I, the B reason and "two names" of the other slot, but it "takes no slot lock and mounts nothing" (`halow-status:193`) and `bootinfo` cannot grow a field (`parseBootinfo` refuses unknown keys, `node/update.go:113-114`). If it mounted p3 itself, every concurrent `batman-slot` verb would refuse rc 14 (`batman-slot:459`). The source is not specified. (3) The stage-1 EEPROM result that stage 2 adopts is a new file with no owner / format / validity row (§6, §6a, §7 "stored values"). (4) "A dedicated reason code" for the unverified EEPROM needs `batman-slot` to return something the helper can tell from the other rc 18 causes; the design says rc 18 in §2.6 and §3.1 and assigns no number. (5) `bootinfo` `bad=1` now also means "no `BOOT.IMG`" or "outer does not mount" (§8, L2): a meaning change of an existing field, stated only in passing | §6a rows: B = first token from a fixed set (`writing`, `verify-failed`, `below-floor`, `root-unusable`, `disable-finished`), free text after it (or drop the dependency, I2); `halow-status` reads the flight recorder lines `batman-slot` writes for these events (as it does today, `halow-status:203-207`) or a new read-only verb — never a mount; the EEPROM record with the `OTAGATE` rules (root-owned, not a link, age ≤ 600 s; `batman-slot:536-559`); a new exit class → reason number → App text, with an old App showing its generic text; the new meaning of `bad=` with its three readers |
| D6 | The state model leaves out three stored things the bootloader or the write path read | The table has I, H, B. Also resting and read: the number of image names (0 / `BOOT.IMG` / `BOOTOFF.IMG` / both), the outer `CONFIG.TXT` (the bootloader needs `boot_ramdisk=1` to see `BOOT.IMG`; §2.9 says a slot with another `config.txt` is not armed and not rolled back to, §2.2 says selection is "I and no B" — the two disagree), "outer mounts". They are handled in prose (§2.2, §7 dead ends, §9), not as states with transitions, which is how M1 was missed. The SVG still has no "– H B" (round-2 A-m4) | Selection = I and no B and `CONFIG.TXT` is the constant, one sentence in §2.2. Add the extra rows to the §7 table (two names, neither name, config wrong, outer does not mount) with what each verb does. SVG: add "– H B" and the dead-end states |
| D7 | EEPROM contract: a way out that does not exist, a transient failure treated as lasting, a rule that is narrower than what was verified, and one conversation not drawn | (1) "until someone updates the list or the EEPROM": the list is in the rom, and the node cannot take the update that carries a new list because writes are refused — on that node the list can only change by a reflash. (2) "Unreadable / timeout → treated as not on the list" and then rule 3 does the half action: one `vcgencmd` failure at boot leaves the old slot "I – B" for good on a node whose EEPROM is verified (rule 2 ends boot-tidy on later boots), which is the state with the accepted unbounded restart residual. The App would also show the "contact the maintainer" text for a transient. (3) The config rule forbids two keys; what was verified is one exact config (three keys). A `BOOT_ORDER` or `BOOT_WATCHDOG_*` line passes untested. (4) The flashing tool "reads that board's EEPROM version first": the tool runs on a PC, the EEPROM is on the board; how the value crosses (ssh to the node on its old card, typed by the operator) has no ladder and no contract | (1) Say the exit is "reflash with an image whose list has it, or flash the EEPROM". (2) Unreadable ≠ not listed: unreadable → no disable this boot (as supply low) and the existing "retry" text; listed-not → the lasting text. On a boot where the EEPROM is on the list and the other slot is "I – B, below-floor", finish ①. (3) Either compare the whole config with the verified one or list the keys that are allowed to differ. (4) One short ladder flashing tool ↔ node / operator, with "no answer" |
| D8 | "No remaining assumption can change the structure" does not hold for A3, and T7 cannot answer it | If the two bad rename outcomes occur at a rate that matters, the only remedy the design names is an on-node directory-entry editor (§16) — a new mechanism, so a structure change. Slot A is where it can happen: its directory is p1's root (`autoboot.txt`, `ab.good`, the staging file, `BATMAN-TRYOTHER`, `BATMAN-BYPASS`, each with long-name entries, plus anything a PC left there in a recovery), so the two entries can sit in different 512-byte sectors; on p3 the few entries fit the first sector and the rename is one sector write. 50 random power cuts (T7) against a window of milliseconds measure nothing about the rename; T6's hand-made images prove the handling, not which outcomes exist | Keep the freeze, but state A3 as the one assumption that can reopen the structure, and settle it offline before the product code: record the block writes of ① and step 8 with dm-log-writes on a loop image (same kernel `fs/fat`), replay every prefix, list the outcomes. Also record the result with the outer mounted `dirsync` (inference: add-then-remove is then ordered, so "neither name" cannot occur and no 48 MiB is ever lost). Negative control: a directory where the two entries share a sector shows only "old" and "new" |
| D9 | One unlisted assumption on the "trial fails" path | A1–A10 cover a slot without `BOOT.IMG` and one with a cleared root. Not covered: `BOOT.IMG` present, hash-verified, but unusable at the firmware stage (no or damaged `start4.elf` / dtb inside the image — a bad build that passed the hash). For loose files the bootloader falls back since 2025-08-20 (`batman-slot:160-166`); whether it also walks on from a ramdisk it has already loaded was not tested, and there is no boot watchdog (§0b). The CI gate list in §2.5 checks the cmdline files and `config.txt`, not that `kernel8.img`, `start4.elf`, `fixup4.dat` and the dtb are in the image (today `precheck` requires `boot/kernel8.img`, `batman-slot:606`) | Add A11 with the device test (third board: an image without `start4.elf`, tryboot to it; record where the node comes back or that it hangs). Add the four files to the gate. If it hangs, say so in the dead ends (same class as today's kernel that does not start) |
| D10 | Prior art: how the official example writes the boot partition on the device is still not described | Round-2 remark (my §1): the official update carries a whole boot-partition image; the survey does not say how the device writes it. v3's difference table gives the reason for in-place overwrite ("no FAT repair tool") but not why the official device-side method does not fit (p1 carries `autoboot.txt` and the markers and is mounted) | One row in the §0a difference table |
| D11 | Platform row: what the shared `batman-slot` does on a Pi 3 card is not stated | "Pi 3 path not touched" and "the payload has exactly three names, everything else refused" cannot both hold for a `pi3` layout (`batman-slot:216-231`); the SL-7 baseline tests both SoCs in `ab-card-invariants.sh` (`255-sl7-slots.md` §9 last row) | One sentence: on `pi3` every write verb refuses (rc 18), or the old path stays for `pi3` — and the matching test |
| D12 | Statements that say more than the evidence | (1) §2.2 "the allocation table does not change during the whole process": true for the image; each write also creates and deletes `BATMAN-BAD`, `BATMAN-VERIFIED`, `BOOTNEW.SIG` and renames the sig over `BOOT.SIG` on the same FAT, so the table changes and a cut can lose a cluster (harmless; see I6). (2) "The rename was done eight times on the device": the record says "renamed away" without the target name and never did the in-place overwrite (its own "not done" list). (3) Lifecycle rows marked "done on the device": "trial fails and reverts" cites E1a, which shows the judgment, not a revert; "outer is not a valid FAT — the product refuses" was observed on today's code, and v3 changes that code (`fw_part`, `bootinfo`). (4) §13 T1 "the partition table is the same as today" while two partitions double; §2.1 gives sizes, not start offsets, and "(the reserved gap, as today)" does not say whether the 300 MiB gap (`build-gpt-ab-card.sh:91-98`) shrinks or p5 / p6 move | Reword the four places; put the start offsets (or the gap rule) into `ab-layout` and T1 |

## 4. MINOR — implementation detail (PR checklist, each with its test)

| # | Finding | Evidence | Fix and test |
|---|---|---|---|
| I1 | The sysupgrade stage 2 has no `/rom`; `ab-layout` "read only from `/rom`, missing → every reader refuses" makes every ssh sysupgrade refuse rc 18 after the services are stopped | `platform-ab.sh:42` (`RAMFS_COPY_DATA` has `/usr/...` paths only), `batman-slot:534` ("the ramfs has no /rom"). Round-2 A-m8, not written into v3 | Add `/rom/usr/share/batman/ab-layout` to `RAMFS_COPY_DATA`. T5 (ssh sysupgrade on the device) catches it; negative control: without the line, stage 2 rc 18 |
| I2 | `begin_write`'s idempotence depends on the text of B | §3.1; `batman-slot:478-483,767` | Skip ② whenever `BOOT.IMG` is absent and B is present, whatever the reason: step 5 always compares the root with `SHA256SUMS` before step 8, so a stale root cannot pass. Removes the parsed field of D5 (1). T5's negative control stays |
| I3 | "Neither name" → "create a new 48 MiB file": the creation allocates, and a cut leaves an image file of another size; the precheck has no branch for it | §3.1 precheck, §9 | Branch: an image file of the wrong size → refuse, "reflash" (no delete on the node). T6 image; counted in D1's rows |
| I4 | Existing code that must change and is not named in §6b | `cmd_arm` reads the outer `distroconfig.txt` for the key-8 check and dies rc 18 without it (`batman-slot:811-812`); `slot_is_bad` answers "not bad" when the mount fails (`:402`), the design wants "treated as bad"; `commit_gates` skips its floor check only on B (`:1042`); `cmd_bootinfo` dies rc 18 without `distroconfig.txt` (`:833-836`) | `arm` row in §6b gets `CONFIG.TXT`; T8 / T15 cases "outer does not mount" and "no `distroconfig.txt`"; negative control: today's `arm` on a new-format slot → rc 18 |
| I5 | "`vcgencmd` … timeout → not on the list": busybox here has no `timeout` | `platform-ab.sh:253` | The background-and-kill pattern already used there; unit test with a stub that hangs. `precheck-node` is run by procd's image validation, so also run T13 through `sysupgrade` stage 1 |
| I6 | T7's pass condition "used clusters unchanged" and "exactly one name" | B / VERIFIED / sig files come and go; a cut in an unlink can lose one cluster | Compare the image file's chain and the FAT entries of its clusters; allow marker clusters. Otherwise T7 fails for a harmless reason and gets an attribution it does not deserve |
| I7 | Citations | `slotWriteT` is in `cmd/batman-provhelper/update.go:24`, not `node/update.go`; the root size precheck is `batman-slot:645-647` (design: `:649-651`, also noted in round 2); `80_mount_root:39-43` not found under the bcm27xx preinit directory | Correct |
| I8 | SL-7 test S7-D2 passes on "pstore holds the disabled slot's kernel panic" | `255-sl7-slots.md:133`; with v3 a disabled slot is skipped by the bootloader, so there is no panic | Redefine with T12's evidence (next boot's DT `partition` and cmdline); keep its negative control (slot not disabled → it boots). For "I – B" the old condition still applies |

Optional, no severity: swapping steps 8 and 9 (remove B, then rename) removes the state "I H B" (the one cell where belief and fact differ) and the row "step 8 two names with B"; a cut between them leaves "– H –", which boot-tidy already finishes. Not required.

## 5. The design's statements about existing code

| Statement | Result | Evidence |
|---|---|---|
| `invalidate_slot` today: cmdline first, then BAD (`:416-421`) | Correct | `batman-slot:416-421` |
| `arm` looks at the cmdline (`:807`); `rollback` / `tryboot-other` only at B | Correct | `batman-slot:807,937,1062` |
| boot-tidy "already disabled" = has B (`:1097`); version compare (`:1098-1101`) | Correct | `batman-slot:1097-1101` |
| `fw_part` counts FAT-looking partitions (`:242-259`); `assert_fw_sane` skips a value that is neither slot's (`:283`) | Correct | `batman-slot:242-259,283` |
| Fixed PARTUUIDs (`:45-46`); per-slot cmdline rewritten after a write (`:708`); file-by-file copy and read-back (`:677-700`) | Correct | same lines |
| `apply` runs `begin_write` again after `stage-root` | Correct | `batman-slot:661,767` |
| `stage-root` stdout is one line (`:653-656`); lock waits 3 s then rc 14 (`:113-121`); slot A reuses `/boot` (`:461`) | Correct | `batman-slot:105-121,463-470,653-663` |
| Old node refuses a new payload on three paths | Correct: `sumName` needs `root.squashfs` or `boot/…`; `precheck` dies rc 13 at `:606-608` before `begin_write`; stage 1 checks three member names only, stage 2 `stage-root` refuses | `updwork.go:505-507,638-655`; `batman-slot:606-608`; `platform-ab.sh:155-158,364-367` |
| `parseBootinfo` fields; an empty body after `--` is accepted | Correct (`strings.Cut` on `"\n--\n"`, body may be empty) | `node/update.go:83-121` |
| `BootConfigSectionsOK` needs both slots' `[pi4]` section today | Correct; with an empty body it would be false, so the new definition is required, as the design says | `updwork.go:969-1001` |
| Helper verbs in a private mount namespace | Correct | `cmd/batman-provhelper/update.go:29` |
| Bypass has one reader, `cmdlineBypass()` | Correct | `converge.go:249,279-288`; `s89.go:112` uses the same function |
| `/boot` is p1, mounted in preinit | Correct (`rw,noatime`, no `dirsync`, default `errors=remount-ro`) | firmware `79_move_config:9-18` |
| Wrong-slot self-correction, `bf_pi4`, the hard-coded `1|2` stay valid | Correct: layout and numbers unchanged; the correction needs `p_req >= 32`, so a walk away from a slot without `BOOT.IMG` (`p_req` 0 or `[all]`) is not taken for a wrong-slot boot | `95-batman-storage:431-470`; `bootfacts.sh:36-47`; `init.d/batman-reboot:35`; `platform-ab.sh:316` |
| p6 first-boot grow unaffected | Correct (p6 stays physically last) | `95-batman-storage:219-232` |
| `halow-status` shows the new lines | Not specified how (D5) | `halow-status:193` |
| `CONFIG_PANIC_TIMEOUT=1`; OpenWrt puts `cmdline.txt`, `partuuid.txt` | Correct | firmware `generic/config-6.6:4422`; `bcm27xx/image/Makefile:23-34` |
| `metadata` is outside `SHA256SUMS` | Correct | `build-ab-payload.sh:101-103` |

## 6. Bootloader claims against the experiment record

| Design claim | Experiment | Does it show it? |
|---|---|---|
| Boots from `boot.img` without OTP / `SIGNED_BOOT`, `boot.sig` not read | E1a, E1b, E1c | Yes |
| `[boot_partition=N]` selects the cmdline inside `boot.img`; one image for both slots | E2, E3 | Yes (E2 includes a control: a third section that would win if conditions were ignored) |
| A slot without `boot.img` is skipped: tryboot target (default B, and default A), default slot warm and cold | E4a, E4-A1b, E4b warm / cold, E6 recovery | Yes, all four slot / role combinations |
| Outer not a FAT is skipped; numbering does not shift | E5a, E5b | Yes for the bootloader. The product side was observed on today's code only (D12) |
| Both slots without image = no response, solid green | E6 | Yes |
| Recovery by renaming on a PC | E6 recovery | Only with an intact root (D3) |
| File name case does not matter | E6 recovery (`boot.IMG`) | Yes |
| Rename switch as designed (`BOOT.IMG` ↔ `BOOTOFF.IMG`, upper-case 8.3, single entry) | "renamed away" | The target name is not recorded; small gap (D12) |
| In-place overwrite | — | Not done (A2, T6). Detail: a write inside the file size allocates nothing |
| 48 MiB image, 128 MiB outer | — | Not done (A1, T2). Detail (size) |
| Partition numbers other than 1, 2 | — | Not done (A4). Detail |
| 100 restarts | E7 running | Not in. Detail (the correction exists and is unchanged) |
| Other EEPROM versions | — | Not done; excluded by the verified list. Structure safe |
| `BOOT.IMG` present but unusable at firmware stage | — | Not done and not listed (D9). Detail unless it hangs, then a dead end to write down |
| Rename outcomes after a cut | — | Not done (A3). **The one item that can change the structure** (D8) |

## 7. State table, transitions, cycles, dead ends, interruption table, ladders

- **Eight combinations.** Each is reachable as described; none is unsafe. "I H B" is correctly described as bootable and never selected; if the node lands on it (walk from an unbootable default), `commit` refuses the running slot's B (`batman-slot:863`), writes go to the other slot, no dead end. Missing dimensions: D6.
- **Transitions missed.** "Two names" × disable (M1). Rule 1 on a mount failure and rule 2 on a read error (D2). "I – B" → finish ① once the EEPROM is on the list (D7). New-file creation cut (I3).
- **Cycles.** All listed ones are bounded or are the residual the SL-7 baseline accepted (`255-sl7-slots.md:3,133`). Checked one the design does not list: default slot without `BOOT.IMG` plus the bootloader's `p_req >= 32` misread → `fw_override_check` restarts to `[all]`, which is skipped, and the node lands on the same slot with `p_req` = `[all]`: no further restart (`95-batman-storage:452-455`), bounded at one. No new unbounded cycle found.
- **Dead ends.** Listed: both slots unbootable (exit text wrong, D3), EEPROM not listed (exit text wrong, D7), bypass, neither name twice, two names. Not listed as such: image file of the wrong size (I3); p1 unreadable (D4).
- **Interruption table.** No row ends in "recorded as done but not done": V is written last and bound to `boot_id`; `BOOT.IMG` gets its name only after the read-back; a half-overwritten image never carries the bootable name, because a slot with two names is refused before step 4. Rows to add: step 9's unlink cut (B still present or one lost cluster, both safe); boot-tidy rule 2's write cut (an empty B counts as present, safe); M1.
- **Ladders.** L1, L2, L3, L6: both sides end with the same belief or with "unknown, read `bootinfo`". L0: correct. L4 lacks the branches "boot-tidy refuses (rc 14 lock / mounted elsewhere, rc 17 / 18 from `assert_fw_sane`)" and "outer does not mount" (D2). Not drawn: flashing tool ↔ node for the EEPROM version (D7); `halow-status` ↔ its source (D5). L3's table text names the stale or missing stage-1 record under `-F`; the diagram does not, minor.

## 8. Negative controls

Present and adequate: T5 (non-idempotent `begin_write` fails on the sysupgrade path), T6 (v1 disable order), T9 / T10, T15 (`bootcfg=-`), T-B2 / T-B4, `fw_part` on a zeroed p1 (today's code answers 1), the CI gates, the 12 `release-sign.sh` rows.

Missing, to add with the row: M1 (unconditioned rename on two names); D1 (check only in `precheck` → refusal after the upload); D2 (v3 wording clears the root on a failed mount); T13 (state what the unchanged code does: writes with a warning, `batman-slot:168-176`); "two names → write refused" (a version without the precheck overwrites the booting image); "in-place overwrite leaves the FAT region unchanged" (a write-temp-and-rename version changes it); I1; I4.

## 9. Earlier findings of reviewer A

**Round 2**

| Finding | Status in v3 |
|---|---|
| M1 new layout breaks `bf_pi4` and the hard-coded numbers | **Closed**: layout withdrawn; verified that the three gates and four constants are untouched and still right |
| M2 key 8 against a `config.txt` rewritten at each write | **Closed**: no writer after flashing; a damaged one gives reason 5, which is then true. Not reopened by anything new |
| M3 numbering by counting FAT contents | **Closed** for the numbering (`ab-layout`; E5b shows the bootloader does not shift). The kept `count_fats` check conflicts with the "outer does not mount" branches (D2) — a detail, not the old finding |
| M4 p6 not physically last | **Closed**: layout withdrawn |
| M5 (impl) disable stops at a failed file operation | **Closed** by the §2.2 rule (do ②, try ③, report) |
| m1 boot-tidy on an outer that does not mount; "finish" not limited to what is missing | **Open** (D2) |
| m2 state after an interrupted format | No longer applies |
| m3 new card on an old EEPROM | **Closed** (§2.6: read before flashing); how the tool reads it is D7 (4) |
| m4 missing states; SVG without "– H B" | **Partly open** (D6). "I – –" is now correctly attributed to the mechanism |
| m5 App sees reason 21 for the EEPROM | **Closed** for the EEPROM (own code, declared); the number and the exit class are D5 (4); the same gap for the slot states is D1 |
| m6 FAT16 `boot.img` | **Closed** by E1–E3 (24 / 32 MiB FAT16 booted); 48 MiB is A1 |
| m7 files missing from the affected list | **Closed** for the layout readers (now "not changed", verified). `scripts/node/prov-rbarm-254.sh`, `prov-rbfix-254.sh`, `scripts/dv/slot-guard-254.sh`, `fresh-254.sh`, `eh13-pre-254.sh`, `scripts/test-dv-preflight.sh`, `tests/prov-p1/tryboot-ack.sh`, `lib-host.sh`, `scripts/lib/protected-set.txt` are still not in §8's list; check each against "reads the outer" when the traceability table is made. The `:649-651` citation is still off (I7) |
| m8 `apply` clears the streamed root; ramfs copy lists | **Half closed**: idempotent `begin_write` (§3.1, T5). The ramfs list is **open** (I1) |
| m9 p7 mounted at each boot | No longer applies |
| m10 order without a file-system delete | Answered by the design (rename; ② as second layer) |
| m11 `release-build.yml` vs `build-release.yml` | **Closed** (main only, no tags; the collision is named) |
| m12 reflash returns the node to F1 | **Open, minor**: §6d still has no row for "the only migration is a reflash → F1, claim again" |

**Round 1** (status after round 2 → now)

| Finding | Status |
|---|---|
| M1 disable order, undrawn state | Closed (order ①②③; "I H B" drawn and explained) |
| M2 `bootinfo` readers, loop mount | Closed (format kept, key 8 constant, no conflict left) |
| M3 layout, FAT behaviour under power loss, S0 with no exit | Closed as a design finding: no allocation for the image; the two bad rename outcomes are named with their handling. What remains is M1 (detail) and D8 (assumption) |
| M4 EEPROM load-bearing | Closed (verified list, stricter than a floor); D7 are refinements |
| M5 bootloader ladder, unlisted assumptions | Closed (L0 backed by E1–E6); D9 is one more assumption |
| M6 bypass entry | Closed; consequence D4 |
| M7 single producer, pipeline, readers without tests | Closed for the producer and pipeline; reader rows: D1, D5 |
| m1–m12 | Closed or no longer applicable, as recorded in round 2; none reopened by v3 |

Nothing in v3 closes an old finding by opening a new design BLOCKER or MAJOR. The pattern of the first two rounds (an interface changed, a reader on the other side not found) shows once more in a small form: the new resting states got their write-side handling but not every dependent row (M1, D1, D5).

## 10. STRIDE per boundary / flow (mechanism side)

| Boundary / flow | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B8: outer `BOOT.IMG` / `BOOTOFF.IMG` / `BOOT.SIG` / `CONFIG.TXT` / markers | Level 2 verifies nothing; stated | Root or the card holder; unchanged | otalog | no secret | Power cut in a rename → a slot that cannot be written again (D1, D8); M1 can make `/boot` read-only | none |
| B8: p1 (`autoboot.txt`, `BATMAN-BYPASS`) | — | Root or the card holder | `halow-status` | none | p1 unreadable → node locked (D4): availability, for the card holder nothing new | Bypass only closes |
| B14 / F14 / F-405a: update payload | Update signature unchanged | Exactly three names; `metadata` not used to decide | existing | none | Sizes and outer state checked before any write | R115 kept: the payload cannot reach p1's selection file, the markers or `CONFIG.TXT` |
| F-405b: `batman-slot` → outer and root | — | One writer under the slot lock; device paths from `ab-layout` in the rom | otalog | — | D2 (a fallback slot disabled on a read failure) | Runs as root on fixed partitions; no interface that acts for a lower-privileged party |
| F-405d: `bootinfo` → helper | — | Fixed format; the reader refuses unknown keys | — | `distroconfig` no longer printed | Helper's timeout | none |
| F-405g: `vcgencmd` → `batman-slot` | — | Root only | — | — | A failed read blocks updates and triggers the half action (D7) | none |
| B8 as a hostile but well-formed sender (L0) | A foreign `boot.img` boots (stated, L9) | — | — | — | — | Level 2 adds no enforcement; stated in five places |

## 11. R-n coverage

| Requirement | Design's claim | Judgment |
|---|---|---|
| R77 (no downgrade below the floor on the update path) | Rules unchanged | Kept. The unverified-EEPROM half action keeps a below-floor slot from running at the kernel layer; D7 (2) is about when that half action is taken, not whether the floor holds |
| R115 (update right is not root) | The payload can write less | Kept |
| R75 (unreadable state fails closed) | `/boot`, `ab-layout`, `eeprom-verified`, `vcgencmd` | Kept; D2 and D4 are where failing closed costs a fallback slot or the node — availability, not a violation; D2 additionally contradicts the SL-7 rule "cannot read → nothing" |
| R79 (development trust never trusted by a customer machine) | Fingerprint list, #115 check | Kept (test is in #115, listed as missing) |
| R39 (trusted publisher) | Provenance as material; R-a, R-b accepted | Kept, scope wider, §10-7 update listed (reviewer B judges the detail) |
| §10 residuals | §10-7 wider; SL-7's restart residual narrower | Agree; the residual also arises on a verified EEPROM after a transient `vcgencmd` failure unless D7 (2) is taken |

No R-n newly violated.

## 12. Verdict

**APPROVE-WITH-CHANGES.** Design BLOCKER 0, design MAJOR 0. The stop rule's condition (a design BLOCKER or MAJOR still open after round 3) is not met on reviewer A's side.

Before the freeze, write D1–D12 into the text (rows, conditions, corrected exits and wording; none adds a mechanism or changes an interface's shape; D2, D3, D5 and D7 change sentences that an implementer would otherwise follow literally). M1 and I1–I8 go to the implementation PR checklist with the tests named above. D8's offline replay of the rename and D9's device test are cheaper than another review round and should run before the product code, since A3 is the one assumption that could still send the structure back.
