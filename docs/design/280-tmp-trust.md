# #280 Stop treating `/tmp` as trusted IPC: decision state moves to a root-only run directory

Status: **design v3.3** (2026-10-09; v3.1 = review 3, §10.8; v3.2 = review 4, §10.9; v3.3 = on-node findings + review 5, §10.11) — §10 adds the docs/design/REVIEW.md sections (evidence, ownership, contracts, lifecycle matrix, security per actor, residuals) and resolves review 2 (whole design + implementation, REJECT); §10 overrides §2–§9 where they differ. Earlier: v1 REJECT; v2 APPROVE-WITH-CHANGES (§9) · Refs #280 #274 #265 #261 #209 #91

## 0. Reality check (2026-10-08, 02/03/04 on 1.5.6-wsl.1; full inventory on #280)

**Filesystem layout**
- `/tmp` is a 1777 tmpfs, and `/var` is a symlink to `tmp`.
- **`/tmp/run` is root 0755.** procd creates it (`initd/early.c`); `/var/run` resolves to it.
- `/tmp/lock` (= `/var/lock`) is 1777.

**sysctls**
- `protected_symlinks=1` and `protected_hardlinks=1`: both set by OpenWrt's `/etc/sysctl.d/10-default.conf`.
- `protected_regular=0` and `protected_fifos=0`.

**Non-root processes on the host**
- dnsmasq, logd, network (hostapd/wpa_supplicant), nobody (gpsd/avahi), ntp.
- **ubus starts in procd's STATE_UBUS, which is before S10 uci-defaults.** The claim "nothing non-root runs before the uci-defaults" is therefore false.
- The OTS containers (uid 1000/999) do not bind the host `/tmp`.

**Verified on 03, as `nobody` via `start-stop-daemon -S -c nobody -n tmptrust280 -a /bin/sh`:**
- `touch /tmp/x` succeeds.
- `mkdir /var/run/x` fails with Permission denied.

**sysupgrade stage 2** (`lib/upgrade/stage2`)
- `/tmp` **is carried across** `supivot`. Our `platform-ab.sh:159` relies on that: it reads `/tmp/batdata.dev`.
- **`/var` in the ramfs is a real, fresh directory**: `mkdir -p $RAM_ROOT/var/lock`.
- **So a path spelled `/var/run/...` is not the same path in stage 2.**

**batpower**
- The shipped default is `source 'mock'` with `crit_action halt`. All three nodes run it.
- It reads `/tmp/batpower.mock` with no owner check. Any non-root process can halt a node.

**Other unprotected patterns**
- `$$` and timestamp names are predictable.
- `mkdir -p /tmp/<predictable>`: an attacker creates the directory first, so it belongs to them. Because that directory is not sticky, protected_symlinks does not apply inside it. Root then writes through planted symlinks, which lets the attacker clobber arbitrary files.
  - Examples: `www/cgi-bin/bundle`, `canary.$$` (its contents feed `docker import`), `bm-p7`, `95-p5.$$`, `slotchk.$$`.
- **The harness runs root-executed payloads out of predictable `/tmp` names on the node:**
  - `daily-validation.sh:597-600` (`.ko` + script, `insmod` / `sh`) and `:627`;
  - `node/soak-node.sh` (`cat > /tmp/dv-*.sh; sh`), `node/container-lifecycle.sh`, `node/dockerd-restart.sh`, `node/p5-onjoin-263.sh`;
  - docs: `golden-image.md:95`, `cloning-a-node.md:47,147`.

## 1. Threat model and goal

**Actor:** a non-root process on the node:
- a compromised host daemon such as dnsmasq, avahi, hostapd, ntpd or ubus;
- or a container that escaped into a non-root uid.

Root is out of scope, because root already owns the node.

**Goal:** this actor cannot change any of the following:
- commit or revert;
- which slot or partition boots;
- whether the node reboots or halts;
- a health verdict that gates commit;
- what is written to boot sectors or applied to UCI;
- **what root executes or `insmod`s.**

**Remaining capability (§6):**
- bounded delay or DoS;
- faking display-only text that is never used for a decision.

## 2. Design

### D1 Run directory: literally `/tmp/run/batman`, never spelled through `/var`
- `/tmp/run` is root 0755 (procd), so a non-root process cannot create anything in it.
- Spelling it `/tmp/run/...` means **stage 2 sees the same directory**: `/tmp` crosses `supivot` (review B1).
- Helper `usr/lib/batman/rundir.sh` (`RUNDIR=${BATMAN_RUNDIR:-/tmp/run/batman}`; the override exists for `tests/ab-card-invariants.sh`, which runs 95 on the WSL host):
  - **`batman_rundir`**
    1. Parent check: `/tmp/run` must be `-d`, `! -L`, owned by root, and not group- or other-writable.
    2. `mkdir -m 700 "$RUNDIR"` if it is missing.
    3. Verify: `-d`, `! -L`, `-O`, and `ls -ld` shows `drwx------` (busybox has no `stat`).
    4. On success it returns rc 0. On failure it logs, returns rc 1, and the caller fails closed (§3).
  - **`batman_tmp [-d]`:** `mktemp [-d] "$RUNDIR/t.XXXXXX"`. This replaces every `$$`, timestamp and `mkdir -p /tmp/<name>` path.
  - **Guarded source:** `[ -r /usr/lib/batman/rundir.sh ] && . /usr/lib/batman/rundir.sh || <fail closed>`. In ash, a `.` of a missing file aborts the script, so the guard is required.
- **Stage 2 support** (`platform-ab.sh`):
  - Add `rundir.sh` to `RAMFS_COPY_DATA` and `/bin/mktemp` to `RAMFS_COPY_BIN`.
  - Proof: on both boards, the stage-2 trace shows `S2 BEGIN p6trace=yes` together with the new `batdata.dev` path (§7).
- **Distribution:**
  - The `deploy/provisioning` copy goes into the `check-provisioning-sync.sh` pairs and into the `depersonalise.sh` install.
  - `batman-payload-host` gets a DEPENDS on `batman-provision`, which installs the helper.

### D2 What moves into `$RUNDIR` (classes A–C, plus everything root executes or writes)

Basenames stay **unchanged**, so the harness can resolve the directory (D4).

**autocommit**
- `decided`, `committed`, `run/`, `wd`, `hold-consumed`, `deadline`, `start`, `canary-ok`, `why`, `hold-discarded`, `ctl/`, `ctl.dry/`, `dryrun.log`.
- Temp files: `canary.*`, `p5.*`.

**slot / firmware**
- `batman-fw-override`, `-pending`, `batman-reboot.want`, `batman-slot.lock/`, `batman-slot.busy`.
- Temp files: `mbr.*` and `batfw.*`.
- `slotchk.*`; `p7` read-back.

**platform-ab**
- `batdata.dev`, `p6t/`, `s2-p1/`, `ab-check.*`, `ab-exclude`, `ab-payload`.
- The `case "$RUNDIR/p6t/"*` in `batman-slot:412-413` follows the move.

**storage / uci-defaults**
- `95-mbr.*`, `95-p5.*`, `bm-p7`, `batman-storage.crit`, `batdata-mount.booted`, `p5-restored`, `overrides.*`, `p5-chanfix.*`.

**power**
- `batpower.state`, `shutdown.reason`, the mock input (D3).

**payload**
- `PAYLOAD_RUNDIR` defaults to `$RUNDIR`. This covers lock, pid, stopping and stop0.
- `firstload-<t>.latch`, `-drift.json`, `-restarts.state`, `-verify.log`, `-resources.log`, `.converging`.
- `batman-ots-pause` (p6 `reconcile-resources.sh`, plus its operator doc).

**joinwatch / config-save**
- `config-saved`, `joinwatch.state`, `cfgsave-*`.

**cgi bundle**
- The report directory comes from `batman_tmp -d`, no longer `rm -rf; mkdir -p /tmp/<host>-report-<ts>` (review M2).

**Operator interfaces that stay in `/tmp`, checked**
- `batman-autocommit.hold`, `batman-fault.*`, `batman-slot.allow-*`.
- The reader requires `-f`, `! -L`, `-O`, **and link count 1** (`ls -ln` field 2), so a hardlink to a root-owned file is refused even if `protected_hardlinks` is ever 0 (review M6).
- A file that fails these checks is logged and shown by halow-status as `TAMPER: <path> not root-owned` — not silently ignored.

### D3 batpower: no production read from a writable path
- **Default `none`, in both places** (review m8):
  - the generated config;
  - the binary's own fallback: `cfg source none`.
- Read dispatch: `hwmon` / `i2c` / `mock` are explicit; anything else is `none`, which means `UNKNOWN` and no action.
- `mock` reads `$RUNDIR/batpower.mock`, which only root can write.
  - It is honoured only with `option mock_ok '1'`, so bench use stays possible.
- Migration rewrite of an existing `mock` config to `none`: kept for the non-A/B golden nodes; it does nothing on A/B nodes, because the overlay is fresh after every flash.
- **Rollback to an old slot brings back the old behaviour.** This is documented.
- `batpower.state` consumers: halow-status, batman-slot and flightrec all run as root. The EMS collector (#65) does not exist yet. Its future reader must run as root or read through halow-status JSON.

### D4 Harness: version-tolerant, and no root execution from predictable `/tmp`
- **Resolve the directory per node (review M5):** `R=/tmp/run/batman; [ -d "$R" ] || R=/tmp`. Basenames are identical, so one variable serves pre-#280 and post-#280 nodes. Applied in:
  - `daily-validation.sh` 288, 462, 637, 640, 1221;
  - `fault-injection.sh` 191, 195, 209, 210, 225, 246, 278;
  - `node/p5-onjoin-263.sh`;
  - `depersonalise.sh`.
- **Staging (review M1):** every copy-then-execute on the node becomes
  `d=$(ssh node 'mktemp -d')`, then scp into `$d`, then run from `$d`, then `rm -rf $d`.
  - Applies to `daily-validation.sh` 597-600 and 627, and to `node/soak-node.sh`, `node/container-lifecycle.sh`, `node/dockerd-restart.sh`, `node/p5-onjoin-263.sh`.
  - The docs `golden-image.md` and `cloning-a-node.md` say: scp the image into a `mktemp -d` directory, not to `/tmp/<name>`.

### D5 Defence in depth
- New `/etc/sysctl.d/90-batman.conf`: pins `protected_symlinks=1` and `protected_hardlinks=1`, and sets `protected_regular=2` and `protected_fifos=2`.
- **Before enabling `protected_regular=2` (review m7):**
  - Every remaining `/tmp` write must have its exit status checked. A refused `>` must not leave attacker content behind, and the static check enforces this for the allowlisted writers.
  - The restart paths must be exercised: dnsmasq restart, network/wifi reload, opkg, sysupgrade, luci, and openmanetd.
- **openmanetd** (closed by #41, `41-volatile-design-v7.md`): golden images already use `dbFile: /tmp/run/openmanetd.db` (`depersonalise.sh:187`); v2.0 images get the same key from Batman's converge (ckeys). The text below is the original finding: openmanetd used `dbFile: /tmp/openmanetd.db`, a root SQLite file in `/tmp`. It moves to `$RUNDIR`, or golden images are declared out of scope (decided in implementation, and recorded).
- **If any restart path breaks under `protected_regular=2`, D5 ships with only the symlink and hardlink pins**, and the gap is recorded on #280. D1–D4 are the actual fix; D5 is only defence in depth.

### D6 Regression guards
**Static CI check `scripts/check-tmp-trust.sh`** (review M3)
- **Scope:** `feed/**`, every `deploy/**` file that lands on a node (including `deploy/ots/*`), `scripts/node/**`, and the remote snippets in `scripts/*.sh` (strings passed to ssh).
- **Patterns:**
  - `/tmp\b`, `/var/(tmp|lock)\b`, `\$\{[A-Z_]*:-/tmp`;
  - `$$`, `$(date` or `$(cut -c… /proc/sys/kernel/random/boot_id)` inside a path;
  - `mkdir -p /tmp/`;
  - `tar -C /tmp`;
  - `df -k /tmp` is allowed as a read.
- Every hit must match an allowlist line `path-regex <TAB> reason`. The allowlist covers display-only paths (`meshled.*`, `bat-hosts`) and the checked operator interfaces. For the operator interfaces, the checker also verifies the reader has `! -L`, `-O` and the link-count test.
- **Mutation proofs, one per bypass form:**
  - a literal `/tmp/autocommit.decided`;
  - a `${X:-/tmp}` default;
  - a `$$` path;
  - `mkdir -p /tmp/x`;
  - an operator interface missing `-O`.
  - Each must make the check FAIL.

**Runtime `tmp-trust-280` (daily-validation, every fleet node) — safe by construction (review B2)**
- **Version gate:** it runs only when `/usr/lib/batman/rundir.sh` exists. Otherwise it reports SKIP with the reason "pre-#280 image" — never a planted mock on an old image.
- **Permission assertions:**
  - `/tmp/run` is root 755 and `$RUNDIR` is root 700;
  - the sysctls match `90-batman.conf`;
  - a non-root `mkdir $RUNDIR/x` gets EACCES.
- **batpower, without the daemon ever seeing three bad readings:**
  1. As root, `batpower once` (one tick, confirm ≥ 2, checked first) with a non-root-planted `/tmp/batpower.mock=1000`. The tick must record `UNKNOWN`, not `1000`.
  2. Daemon check:
     - a root guard loop on the node (via setsid) deletes the planted file within 1 s of any numeric reading appearing in `$RUNDIR/batpower.state`;
     - CRIT needs 3 consecutive readings, so a regression shows up as a FAIL and the node does not halt;
     - assert: across 45 s, the state never shows a numeric reading from the planted value.
- **Negative control, run for real:** the same test pointed at the old code path through a bench seam (`BATPOWER_MOCK_PATH=/tmp/batpower.mock` honoured only in `once` mode). It must read `1000`. That proves the oracle can tell the difference.
- **Dynamic sweep after a full daily-validation run:**
  - `find /tmp /tmp/lock -maxdepth 2 -user root` (busybox `find` supports `-user`);
  - every entry must be on the allowlist;
  - this catches runtime-built names that the static grep misses (review m12).
- **Planted operator interface:**
  - A `nobody`-owned `/tmp/batman-autocommit.hold` must NOT hold;
  - halow-status must show TAMPER;
  - a dry-run autocommit must not report "held".

## 3. Fail closed when the run directory is unusable (it should never be: `/tmp/run` is root 755)

| component | behaviour |
|---|---|
| autocommit main | never commits; `why=run dir unsafe` (logged, and printed to the console) |
| autocommit watchdog | **explicit fallback (review M4):** `mkdir $RUNDIR/wd` failing because the directory itself is unusable is NOT "another watchdog is running". The watchdog runs anyway and reverts at the deadline, with no claim. This is safe because main cannot commit and batman-slot refuses apply in this state, so nothing else writes p7 |
| batman-slot | refuses apply / commit / rollback with a reason. `is-trial`, `active` and the other reads still work: the Pi 3 MBR cache is skipped and the MBR is read raw every time (slower, correct) (review M4) |
| batpower | `UNKNOWN`, no action |
| payload-run / guardian | refuse start/converge; the drift verdict is FAIL (visible) |
| 95-batman-storage / uci-defaults | `mktemp` directly in `/tmp`. O_EXCL with a random name is safe against pre-creation |
| stage 2 (platform-ab) | the stage-2 trace is skipped (as today when p6 cannot be found); the OTA proceeds |

## 4. Alternatives
- **Only `protected_regular=2`:** it does not cover `mkdir` claims, `[ -f ]` tests, globs, or directories created first by an attacker. Not taken.
- **Per-path owner checks:** about 70 sites, and every new marker would have to remember to do it. Not taken; one directory plus the CI allowlist enforces this instead.
- **`/var/run/batman`:** wrong in stage 2 (review B1). Not taken.
- **A per-boot random run directory name published by root:** not needed, because procd already guarantees a 0755 parent. Not taken.

## 5. Ordering and compatibility
- **New slot booting after an OTA from an old slot:** `/tmp` is a fresh tmpfs, so no old state carries over. Stage 2 runs the **old** slot's `platform-ab` (the running image) against old paths, so it is consistent with itself.
- **The first boot of the new slot** creates `$RUNDIR` on demand.
- **Rollback to an old slot:** the old code uses the old paths, again consistent. The old exposure returns, as documented.
- **Harness across versions:** D4 resolves the directory per node.

## 6. Known limits
- Display-only `/tmp` text can still be faked: `meshled.*`, `bat-hosts` (alfred).
- tmpfs exhaustion is a DoS. Writes fail, components fail closed, and the deadline revert still runs.
- **Liveness checks match on argv** (`pid_is`, `pgrep -f "docker load"`, `"payload-run --worker"`), so a non-root process can fake them. The effect is bounded by `DEFER_MAX` (600 s) and the 1800 s claim cap: a delay, never a commit (review m11).
- Rolling back to a pre-#280 slot reopens the exposure.

## 7. Test plan
1. **Offline:**
   - `check-tmp-trust.sh` plus its 5 mutation proofs;
   - `test-payload-run.sh` under GNU and busybox (with `PAYLOAD_RUNDIR`);
   - `test-harness-265.sh`;
   - `ab-card-invariants` with `BATMAN_RUNDIR`;
   - shellcheck.
2. **rc 1.5.7-wsl.1, both boards; ab-card.**
3. **Stage-2 proof on both boards:** an OTA whose ota-trace shows `S2 BEGIN p6trace=yes` and a complete stage-2 chain, with `batdata.dev` read from `$RUNDIR`.
4. **Fleet OTA, then the full destructive daily-validation**, including `tmp-trust-280` on all 3 nodes:
   - fi-r1/r3/r4 and hold-261 prove autocommit is intact after the move;
   - cleanstop-274 and converge-274 prove the same for payload;
   - ab-selftest covers slot.
5. **D5:**
   - for one boot per board: dnsmasq restart, `wifi reload`, `opkg update`;
   - one sysupgrade;
   - one full run;
   - `logread | grep -iE "permission denied|EACCES"` must show nothing unexpected.
   - If it fails: ship D5 with the pins only, and record it.

## 8. v1 review → v2

| # | finding | resolution |
|---|---|---|
| B1 | `/var` is fresh in stage 2; `rundir.sh` and mktemp are not in the ramfs | D1 uses the literal `/tmp/run/batman` path; D1 stage-2 support (`RAMFS_COPY_*`); §7.3 proof |
| B2 | the runtime test could halt a node | D6 version gate; one-tick oracle; guard loop; real negative control through a bench seam |
| M1 | the harness executes files from predictable `/tmp` | D4 `mktemp -d` staging; D6 scope includes `scripts/node` and ssh snippets; docs updated |
| M2 | bundle and `mkdir -p /tmp/<name>` | D2 moves them all to `batman_tmp -d`; D6 bans `mkdir -p /tmp/` |
| M3 | inventory gaps; regex bypasses | D2 completed; D6 patterns and 5 mutations; full `deploy/` scope |
| M4 | the watchdog `mkdir \|\| exit 0` contradicts §3; the Pi 3 MBR cache | §3 explicit watchdog fallback; raw MBR read |
| M5 | harness version skew | D4 per-node directory resolve with identical basenames |
| M6 | hardlinks | D5 pins the sysctl; D2 adds the link-count check and a halow-status TAMPER flag |
| m7 | `protected_regular` side effects; openmanetd db | D5 checked writes, restart paths and openmanetd; fallback to pins only |
| m8 | batpower binary default; migration; rollback; EMS | D3 |
| m9 | `/tmp/run` creator; ubus before S10 | §0 corrected; D1 parent check |
| m10 | provisioning sync, depersonalise, payload-host DEPENDS, guarded `.`, test override | D1 |
| m11 | argv-spoofable liveness checks | §6, bounded |
| m12 | the runtime test was tautological | D6 permission assertions, dynamic sweep, operator-interface TAMPER |
| m13 | `ots-pause` on p6 | D2 payload, plus its doc |

## 9. v2 re-review (APPROVE-WITH-CHANGES): resolutions, binding on the implementation

### N3: exact path table (supersedes the short names in D2)
**Every full basename is kept; only the directory changes.**

- **Old:** `/tmp/<basename>`
- **New:** `$RUNDIR/<basename>`, where `RUNDIR=/tmp/run/batman`
- **Exception:** `$$` / timestamp names become `batman_tmp`, `mktemp` in `$RUNDIR`. The name is random; the prefix is kept for readability.

| family | basenames (unchanged) |
|---|---|
| autocommit | `autocommit.decided/` `autocommit.committed` `autocommit.run/` `autocommit.wd/` `autocommit.hold-consumed` `autocommit.deadline` `autocommit.start` `autocommit.canary-ok` `autocommit.why` `autocommit.hold-discarded` `autocommit.ctl/` `autocommit.ctl.dry/` `autocommit-dryrun.log` |
| autocommit temp | `canary.XXXXXX/` `autocommit.p5.XXXXXX/` |
| slot / fw | `batman-fw-override` `batman-fw-override-pending` `batman-reboot.want` `batman-slot.lock/` `batman-slot.busy` |
| slot temp | `batman-slot.mbr.XXXXXX` `batfw.{root,new,sec,sec.old,ro}.XXXXXX` `slotchk.XXXXXX/` |
| platform-ab | `batdata.dev` `p6t/` `s2-p1/` `ab-exclude` `ab-payload/`; temp `ab-check.XXXXXX` |
| storage | `batman-storage.crit` `batdata-mount.booted` `p5-restored` `bm-p7/`; temp `95-mbr.XXXXXX` `95-mbr.bak` `95-mbr.now` `95-p5.XXXXXX/` `overrides.XXXXXX` `p5-chanfix.XXXXXX` |
| power | `batpower.state` `batpower.mock` `shutdown.reason` |
| payload (`PAYLOAD_RUNDIR` default = `$RUNDIR`) | `batman-firstload-<t>.latch` `batman-payload-<t>-drift.json` `batman-payload-<t>-restarts.state` `batman-payload-<t>-verify.log` `batman-payload-<t>-resources.log` `batman-payload-<t>.converging` `batman-payload-<t>.lock` `batman-payload-<t>.pid` `batman-payload-<t>.stopping` `batman-payload-<t>.stop0` `batman-ots-pause` |
| joinwatch / cfgsave | `config-saved` `joinwatch.state` `cfgsave-onjoin.state` `cfgsave-pi3gate.failed` `cfgsave-mount.failed` `cfgsave-save.failed` (writer: batman-config-save `not_saved`; readers: its `--on-join` backoff and `--check`; cleared by a successful save); temp `cfgsave-mbr.XXXXXX` `cfgsave-p7.XXXXXX/` |
| cgi bundle | report dir from `batman_tmp -d` (`<host>-report.XXXXXX/`) |

- `check-tmp-trust.sh` cross-checks this table against the harness. Every `/tmp/<name>` or `$R/<name>` read in `scripts/**` must name a basename from this table, or from the allowlist.

### N1: the batpower oracle covers the mock path
`tmp-trust-280` runs steps 1 and 2 twice:

1. **Default config** (`source=none`).
2. **Staged, uncommitted mock config:**
   - `uci set batpower.main.source=mock; uci set batpower.main.mock_ok=1` (not committed);
   - restart batpower;
   - run the test;
   - `uci revert batpower`;
   - restart batpower again.

With the staged mock config:
- a correct build reads the absent `$RUNDIR/batpower.mock` and reports `UNKNOWN`;
- a regression reads the planted `/tmp` value.

### N2: the time-bounded plant makes the test safe whatever the build does
- **Precondition:** read `confirm` and `interval` from uci. SKIP with a reason unless CONFIRM ≥ 3 and INTERVAL ≥ 10.
- The plant lives for at most `(CONFIRM−1)×INTERVAL − 5` s, which is 15 s at the defaults.
- A root guard, `setsid` on the node with a `trap`, deletes it at that deadline **unconditionally**, even if ssh drops.
- It deletes it earlier on any of these:
  - a numeric reading in **either** `/tmp/batpower.state` or `$RUNDIR/batpower.state`;
  - a kmsg `LOW BATTERY` line.
- Fewer than CONFIRM consecutive readings cannot reach CRIT, so the node cannot halt even on a full regression.
- **FAIL condition:** any numeric reading equal to the planted value.

### N4: static check patterns (added)
- **FAIL on `(/var)?/run/batman` anywhere** except two exact allowlist entries:
  - the `RUNDIR=` literal in `rundir.sh`;
  - the harness resolver.
- This stops anyone spelling the path through `/var` again, which was B1.
- Add `/dev/shm` and `/tmp/shm`, which are 1777 (`early.c`).
- **D5 wording corrected:** a grep cannot prove a write checks its exit status. The allowlisted `/tmp` writers are display-only, each one listed, and each entry carries the reviewer's note. Nothing that influences a decision stays in `/tmp`.

### N5: harness resolve keyed on the version marker
- `R=/tmp; [ -r /usr/lib/batman/rundir.sh ] && R=/tmp/run/batman` (same gate as `tmp-trust-280`).
- On a post-#280 node whose `R` is missing: **FAIL** ("run dir missing"), never a fallback to `/tmp` names an attacker can plant.

### N6: watchdog fallback details
1. **How to tell "unusable" from "taken":** `batman_rundir` runs first. Only its rc 1 selects the no-claim fallback. A failed `mkdir autocommit.wd` on a good run dir still means `exit 0` (another watchdog is running).
2. **Without a claim, every procd respawn of main can start another watchdog.** They all revert to the same committed slot, which is harmless and logged. This is documented, not deduplicated: the case should never happen.
3. **hold-once is lost:** `HOLDC` cannot be written after the p6 flag was removed, so a held trial is reverted. This is the safe direction and is documented.
4. **`batman-slot reboot`:** the `want` file cannot be written, so it explicitly takes the plain-reboot path (`why=run dir unusable`). The batdata-mount self-check is the backstop.

### N7: §3 stage-2 row corrected
If the run dir is unusable in stage 2, batman-slot refuses apply: **the OTA is refused (fail closed)** and the node reboots onto the old slot. The stage-2 trace records why.

### N8: dynamic sweep
- `find /tmp /tmp/lock /tmp/shm -mindepth 1 -maxdepth 1 -user root ! -path /tmp/run`, compared against a stock-entry allowlist:
  - `.uci`, `resolv.conf*`, `state`, `log`, `etc`, `hosts`, `dhcp.leases`, `luci-*`, `sysinfo`, `overlay`, `extroot`, …
  - The list is captured from a fresh boot of each board and committed alongside the check.
- **Plus:** any root-owned file whose parent directory is not root-owned is a FAIL. That is the M2 pattern.

### N9: `BATMAN_RUNDIR` override and races
- The parent check runs on `dirname "$RUNDIR"`.
- Under the override (tests only), the parent must be owned by the invoking user and not other-writable.
- The create step is `mkdir -m 700 "$RUNDIR" 2>/dev/null` followed by **always** verifying, whether or not the mkdir succeeded (EEXIST from a concurrent creator is fine).

### N10: harness enumeration
The static check is authoritative; the D4 list is examples only. Known extra snippets are fixed with `mktemp` staging or `$R`:
- `daily-validation.sh` 274, 296, 400-406;
- 964, 1100, 1114 — rc.d links rebuilt from a `/tmp` glob; a planted name could add an S/K link.

## 10. v3 (2026-10-09): written against `docs/design/REVIEW.md`; review 2 (whole design + implementation) resolved

Review 2 was the first review under REVIEW.md. It read the whole document and the implementation, and checked the code and all three nodes read-only. Verdict: **REJECT**, with 2 BLOCKERs and 3 MAJORs (#280 comment 6072601765).

This section adds the REVIEW.md sections the design lacked. Where it differs from §2–§9, it overrides them.

### 10.0 Evidence (assumptions, each checked)

**A1 — `/tmp/run` exists, root 0755, before any process starts.** procd `initd/early.c:75-79` mounts `/tmp` 01777 and runs `mkdir("/tmp/run",0755)` before it starts anything. All three nodes show `drwxr-xr-x root /tmp/run`.

**A2 — `/tmp` survives into the stage-2 ramfs; `/var` does not.** `stage2:30` moves `/tmp` into the ramfs (`supivot`), and `/var` there is a fresh directory. That is design B1, and why the run dir is spelled through `/tmp/run`.

**A3 — A non-root process can plant a root-executed file through `/tmp/root`.** Evidence:
- `lib/upgrade/common.sh:1` sets `RAM_ROOT=/tmp/root`.
- `install_file` (`common.sh:8-27`) copies only when `[ ! -f "$dest" ]` and uses `mkdir -p`.
- `sbin/sysupgrade:407` calls `install_bin /sbin/upgraded`; procd then chroots there and execs it as root.
- stage 2 `switch_to_ramfs` (`stage2:42-65`) copies into the same directory.
- Today `/tmp/root` is absent on all three nodes, so the path is exploitable but has not been exploited.
- **The only user of the path is the variable.** `common.sh:1` is the only `/tmp/root` in the upgrade code. Stage 1 `install_file`, the procd `prefix` (`sysupgrade:415`), the failsafe hand-over (`sysupgrade:411`) and stage 2 `switch_to_ramfs`/`supivot` (`stage2:61-65`) all use `$RAM_ROOT`. `preinit.sh:83-86` uses a separate `/tmp/root` overlay at preinit, before procd and before any non-root process. fstools `snapshot` sources `common.sh` without `platform.sh`, so it would see `/tmp/root`; it is not installed in our images (review 4 #12).
- **`include /lib/upgrade` sources `*.sh` in `ls` order**, so `platform.sh` (ours) comes after `common.sh` in stage 1, `validate_firmware_image`, stage 2 and do_stage2. A `RAM_ROOT=` in `platform.sh` therefore moves every user (`functions.sh` `include`).

**A4 — `validate_firmware_image` calls our `platform_check_image` on every path into an upgrade: stage 1 first, then procd after stage 1's `install_bin`.** Evidence: `/usr/libexec/validate_firmware_image` and procd `system.c` (sysupgrade handler: validate, then `service_stop_all`).

**A5 — Non-root code cannot trigger validation over ubus.** `acl.d` grants `nobody` only `board` and `info`.

**A6 — A generated init is a separate process.** The `batdata-mount` init is written from a quoted heredoc and run as `"$INIT" boot` (`95-batman-storage`), so it inherits nothing from 95. This was BLOCKER 1, and it is now checked statically.

**A7 — The node sysctls today: `protected_regular=0`, `protected_fifos=0`, `protected_symlinks=1`, `protected_hardlinks=1`.** `sysctl -n` on 02/03/04.

**A8 — The upstream `/etc/init.d/boot:31` creates `/tmp/.uci` (then `chmod 0700`) after ubusd (uid 81) has started.** Evidence: the boot script and §0. This is a residual (R2).

### 10.1 Ownership

| resource | owner (writer) | readers | notes |
|---|---|---|---|
| `/tmp/run` | procd (A1) | — | never created by us |
| `$RUNDIR` (`/tmp/run/batman`) | **`batman_rundir` in `rundir.sh`** (every caller, idempotent `mkdir -m 700` + verify) | all | the one creator function; no other code may create it |
| `shutdown.reason` | batpower, joinwatch: first writer wins; batman-slot `cmd_apply`/`cmd_reboot`: overwrite | batdata-mount `stop()` (K10) | The process that actually triggers the shutdown names it. batman-slot is that process when it reboots. batpower and joinwatch never overwrite a reason someone else already set, because they may lose a race with a shutdown that is already under way. |
| `batman-reboot.want` | batman-slot `reboot` | K90 `batman-reboot` (consumes it) | batpower deletes it so that a pending controlled reboot cannot turn a low-battery halt into a restart. One writer, two deleters, both intentional. |
| `batman-fw-override(-pending)`, `batdata.dev`, `batdata-mount.booted`, `batman-storage.crit` | batdata-mount init / 95 (via `mark`) | autocommit, batman-slot, halow-status, platform-ab (stage 2) | |
| autocommit state (`autocommit.*`) | batman-autocommit | halow-status, harness | table in `scripts/rundir-paths.txt` |
| payload state (`batman-payload-<t>.*`, firstload latch) | payload-run / payload-stop / guardian / firstload | autocommit, halow-status, harness | consumed by #274 |
| `eeprom-ok`, `eeread.*/` (#405 §2.6) | batman-slot `ee_gate` (stage 1, sysupgrade's live system): `eeprom-ok` = the bootloader is on `eeprom-verified`; `eeread.*` = the temp dir holding `vcgencmd`'s raw output (the EEPROM settings can carry Morse's persistent secrets, so only under the run dir, never `/tmp`; removed at once, only a hash leaves) | batman-slot stage 2 (`eeprom-ok`: root-owned, not a link, ≤ 600 s old; otherwise rc 18) | One writer. `eeread` is refused outside `$RUNDIR` (firmware `check-pvs-shim.sh` allow-list entry, owner 2026-12-13). |
| `batpower.state`, `batpower.mock` | batpower; mock = an operator on the bench (root) | halow-status, flightrec, batman-slot | |
| `/etc/.batman-p5-restored` | 96-batman-config-migrate | 99-halow-identity (consumes it) | **Deliberately persistent (deviation from N3).** See the note below this table. |
| operator flags `/tmp/batman-autocommit.hold`, `/tmp/batman-fault.*`, `/tmp/batman-slot.allow-*`, `/tmp/batman-ots-pause` | an operator (root, by hand) | via `batman_opf` only | they stay in `/tmp` because operators type them; `batman_opf` (rundir.sh) is the one check (D1) |
| sysupgrade `RAM_ROOT` | **`platform-ab.sh` sets it to `$RUNDIR/ramroot`** at include time; upstream code fills it (install_file, switch_to_ramfs) | procd (`prefix`, chroot + exec `upgraded`), stage 2 (pivot) | review 3: replaces the review-2 "take /tmp/root back" fix, which could lose a race under `-F` and whose `rm -rf` could be steered |
| `/tmp/sysupgrade*` (image copy, config backup, conffiles, failsafe hand-over) | upstream sysupgrade (root) | upstream; **checked by `_ab_ramroot_guard`**, never removed | |
| uci `batpower.main.source`/`mock_ok` | the batpower init migration (commits `none` once), an operator; `tmp-trust-280` stages but never commits them | batpower | the test's detached guard reverts its staging whatever happens to ssh |
| `RAMFS_COPY_BIN`/`RAMFS_COPY_DATA` additions (`/bin/mktemp` = busybox applet link, `rundir.sh`) | platform-ab | stage 2 `switch_to_ramfs` | |
| `/tmp/run/soakprof`, `/tmp/run/deep-sample.sh`, `/tmp/run/openmanetd.db` | dev scripts / openmanetd (root) | the same | under root-only `/tmp/run`; allowlisted |
| `/tmp/bat-hosts` | upstream alfred / openmanetd (root) | halow-status, mesh CGI (display only) | residual R5 |
| `/tmp/run/batman-dv` | the harness (root over ssh) | the harness | 0700, owner-checked |
| `/tmp/.uci` | upstream `boot` | uci | residual R2 |
| `/etc/sysctl.d/90-batman.conf` | batman-provision | procd sysctl at boot | Applied after OpenWrt's `10-default.conf`, so our values win for the keys we set: `protected_regular=2`, `protected_fifos=2`. The runtime check verifies the values are live. |
| #41 T41-4 write-watch marker (`volatile-41.*`, mktemp) | harness (`scripts/node/volatile-41.sh`) | the same run (removed at its end) | `scripts/rundir-paths.txt` |

**Why `/etc/.batman-p5-restored` stays persistent.** The flag tells 99 "the identity came from p5, don't re-personalise". 96 writes it and 99 consumes it in the same uci-defaults pass.
- If power is lost between 96 and 99, a run-dir copy would be gone at the next boot. 99 would then overwrite the restored identity.
- `/etc` is root-only overlay.

### 10.2 Contracts

**`$RUNDIR` (`/tmp/run/batman`)**
- Valid when the parent `/tmp/run` is root-owned, not a symlink, and not group/other-writable, and `$RUNDIR` itself is `drwx------` root.
- Missing or bad: `batman_rundir` returns rc 1, and every caller fails CLOSED (§3, N6, N7).
- Trust: only root can create anything in it.

**A marker `$RUNDIR/<name>`**
- Written by the owner named in §10.1; the names are those in `scripts/rundir-paths.txt`. Valid for the current boot (tmpfs).
- Missing: the reader takes the safe default named per reader. Examples: no fw-override means no correcting reboot; no `batdata.dev` means no stage-2 trace.
- Trust: root-only.

**An operator flag in `/tmp`**
- Valid only through `batman_opf`: a regular file, owned by root, not a symlink, link count 1.
- Present but failing the check: TAMPER, logged and shown by halow-status, and the flag is ignored. A non-root process can therefore cancel an operator hold (R1).

**sysupgrade `RAM_ROOT`**
- It is `$RUNDIR/ramroot`, set by `platform.sh` whenever `batman_rundir` succeeds.
- Stage 1, procd and stage 2 all read the same variable after the same include, so they agree.
- Inside the 0700 root run dir no other user can create, swap or pre-populate anything. There is no race, and nothing is ever removed.
- If the run dir is unusable, `platform.sh` itself exits 1 at include time when `$0` is `sysupgrade` or `stage2`, before any `install_bin`. The upgrade is refused even under `-F` (review 4 #3). `validate_firmware_image` refuses as well.
- **Fresh per OTA.** Stage 1's validation (its parent is `/sbin/sysupgrade`) removes `$RUNDIR/ramroot` before `install_bin`. `install_file` never overwrites, so files from an OTA aborted earlier in the same boot are not reused. The `rm` is inside the root-only run dir, so nobody can steer it. procd's validation runs after `install_bin` and never removes.

**Upgrade inputs (`_ab_ramroot_guard`, runs first in `platform_check_image`)**
- The image argument must be a root-owned regular file, not a symlink, with link count 1.
- Its directory must be `/tmp` (sticky: nobody else can rename our file there), or root's and not writable by others (review 4 #5).
- Every `/tmp/sysupgrade*` must be root-owned and not a symlink.
- Otherwise the upgrade is refused. Checks only: nothing is removed.

**Path table `scripts/rundir-paths.txt`**
- Owner: the code that writes the names. Readers: the static check.
- A name missing from the table fails the check (N3).

### 10.3 Lifecycle matrix

**Today, for every row** (pre-#280; REVIEW.md item 3 asks for this column): the same state lived at `/tmp/<basename>`. Any process could pre-create, read or replace it, and root followed whatever was there. Rows that differ say so with a "Today:" line.

**First boot**
- Behaviour: 95 runs at S10 and writes the init. The generated `batdata-mount` init sources `rundir.sh` and defines `mark`/`tmpd`/`tmpf` itself (BLOCKER 1). The S11 re-run is idempotent.
- Proof: `tmp-trust-280` §2 (the markers exist); the static check "INIT HELPER MISSING" plus 2 mutations.

**Every boot**
- Behaviour: the run dir is created on first use by the first caller.
- Proof: `tmp-trust-280` §1/§2.

**Clean shutdown / reboot**
- Behaviour: K10 `stop()` reads `$RUNDIR/shutdown.reason`; K90 consumes `batman-reboot.want`.
- Proof: boot-reasons.log shows the reason (ab-selftest / fi-r*).

**OTA stage 1 — every entry path:** CLI `sysupgrade`, `-T` (validate only), `-F` (force), the LuCI flash (`/tmp/firmware.bin` via rpcd, then `sysupgrade`), a direct `ubus call system sysupgrade` (no stage 1, procd validates), and failsafe (`/tmp/sysupgrade` hand-over).
- Behaviour: `RAM_ROOT` is `$RUNDIR/ramroot` on every path, because every path includes `/lib/upgrade`. The input guard runs in every validation (stage 1 and procd). A direct ubus call passes procd's own `prefix` — its caller's choice. If that caller is not our stage 1, it is root by A5.
- Proof:
  - `tmp-trust-280` §5: `include /lib/upgrade` gives `RAM_ROOT=$RUNDIR/ramroot`; `validate_firmware_image` refuses a `/tmp/sysupgrade*` owned by nobody; a control with the plant removed passes.
  - Static: "GUARD NOT WIRED" plus 2 mutations.

**The first OTA onto #280, and every re-upgrade after a downgrade**
- Today: always `/tmp/root`.
- Behaviour: it runs the OLD slot's `platform.sh` (`RAM_ROOT=/tmp/root`, no guard).
- Mitigation (review 4 #4): the OTA tooling (fault-injection `ota_boot`, and the operator runbook) first runs `mkdir -m 700 /tmp/root` as root. That is atomic, with no `rm`: if it succeeds, the directory is root's and nothing can be planted. If it already exists and is not a private root directory, the OTA is aborted. An OTA started by hand without this step keeps the old exposure for that one OTA.
- Proof: fault-injection aborts on a non-root `/tmp/root`, by code; not induced.

**Stage 1 aborted after `install_bin` (e.g. procd's validation refuses), then a second OTA in the same boot**
- Today: the stale `/tmp/root` files are reused.
- Behaviour: stage 1 recreates `$RUNDIR/ramroot` fresh.
- Proof: by code (the reset is keyed on the parent being `sysupgrade`).

**`tmp-trust-280` during a live A/B trial**
- Behaviour: it SKIPs. Its dry-run autocommit must not race the real one for the watchdog claim.
- Proof: the first line of the test.

**OTA stage 2 (ramfs)**
- Behaviour:
  - `rundir.sh` and `mktemp` are copied in, and `/tmp` crosses into the ramfs (A2).
  - The ramfs is built in `$RUNDIR/ramroot`, and `supivot` bind-mounts and pivots into it.
  - This nests inside the `/tmp` tmpfs exactly like upstream's `/tmp/root` does. Only the parent's mode differs (0700 root vs 0755), and only root runs after `kill_remaining`.
  - If the run dir is unusable, the apply is refused (fail closed, N7).
- Proof: ❌ **not run yet.** Required before the PR: an rc→rc OTA on both boards.
  - **The discriminator (review 4 #2):** `S2 BEGIN` now records `ramfs=` (the kernel's root of the pivoted ramfs, read from `/proc/self/mountinfo`). It must read `/run/batman/ramroot`; stock reads `/root`.
  - The procd-time `S1 CHECK` records `ramroot=` and `upg=y`.
  - The 1.5.6→rc OTA is the negative control: its stage 2 is the old one, so it writes no `ramfs=` field.
  - `chk_otatrace_209` fails if the last OTA's `ramfs=` is anything else.

**Mid-trial OTA from a pre-#280 slot**
- Behaviour: the old `platform-ab` runs and is self-consistent, with its own `/tmp` names.
- Proof: the fi-r* OTA legs from 1.5.6 to the rc.

**autocommit commit / revert**
- Behaviour: run-dir claim and markers. With the run dir unusable: never commit; the watchdog reverts without the claim (N6). Several watchdogs can result, which is harmless.
- Proof: fi-r1/r3/r4, hold-261.

**Power loss**
- Behaviour: run-dir state is lost (tmpfs; per-boot by design). `/etc/.batman-p5-restored` survives on purpose (§10.1).
- Proof: by design.

**Restart of a component (batpower, guardian, autocommit, procd services)**
- Behaviour: each re-verifies the run dir on start.
- Proof: `tmp-trust-280` §7 (batpower restart).

**Crash / crash loop of a run-dir user**
- Behaviour: state is per boot and re-verified on each start. autocommit with an unusable run dir can start several watchdogs (N6): harmless, they all revert to the same slot.
- Proof: by design (N6).

**dockerd restart**
- Behaviour: payload state lives in the run dir, and payload-run, payload-stop and the guardian re-resolve it on every call. A dockerd restart does not touch it.
- Proof: #274 (dockerd-restart).

**Once-per-boot guard with an unusable run dir**
- Behaviour: `mark batdata-mount.booted` fails, so `boot()` runs again on its S11 re-run. The guard fails OPEN: crash capture and the boot-reasons line may run twice. That is acceptable, since it duplicates records and never loses them.
- Proof: stated.

**Restart of dnsmasq, network, firewall, odhcpd, LuCI under `protected_regular=2` / `protected_fifos=2`**
- Behaviour: none of them may break: an `O_CREAT` on a file another user owns in sticky `/tmp` now fails.
- Proof: **D5 / §7.5 restart-path test** on the rc: each restart, then the service is healthy, and no `EACCES` in logread.

**Downgrade to an image without #280**
- Behaviour: the downgraded slot runs that image's code in full: its `/tmp` names, its `/tmp/root`, and its batpower default.
- **Measured on 02 (rc → 1.5.6, 2026-10-09):** the downgraded slot came up with batpower `source=mock`.
  - `sysupgrade -n` gives the new slot a fresh overlay, so the uci `none` that our migration wrote on the rc slot does not carry over.
  - The p5 seed holds no batpower config, so the image default applies.
  - The earlier claim that "a downgrade keeps `none`" was wrong and is withdrawn.
  - A downgrade therefore brings the `/tmp/batpower.mock` halt risk back for as long as that image runs (R3).
- Re-upgrading to the rc brought `source=none` back, measured.
- Proof (measured on 02):
  - rc→1.5.6 ran on the rc's stage 2 (`ramfs=/run/batman/ramroot`) and committed;
  - 1.5.6→rc ran on 1.5.6's stage 1 (procd `prefix` `/tmp/root`, pre-taken root 0700 by the OTA tooling) and committed;
  - batpower `none` again on the rc.

**Failsafe boot**
- Behaviour: no procd services. `/tmp/run` still comes from `early.c`, and our scripts don't run.
- Proof: n/a (no batman services in failsafe).

**Both boards**
- Behaviour: Pi 3: the MBR cache falls back to a `/tmp` mktemp (O_EXCL, random name, 0600) when the run dir is unusable, never to a fixed name.
- Proof: `tmp-trust-280` and the stage-2 proof on 03.

### 10.4 Security (per actor)

**Local non-root process** (dnsmasq, ubus, avahi, an escaped container uid). This is the main actor.
- It cannot create anything in `/tmp/run` or `$RUNDIR`.
- Its plants in `/tmp` have no effect, because every reader looks in the run dir. The runtime test checks the *effect* (autocommit still decides; payload-run not stopped), not only "not honoured".
- It cannot own `/tmp/root` at upgrade time (guard).
- It can cancel an operator flag by pre-creating its name (R1).
- It can make an upgrade refuse by planting `/tmp/sysupgrade*` (DoS only).

**Compromised tenant container**
- The containers run as uid 1000/999 with no `/tmp` bind (verified on 04), so at most it is a local non-root process once escaped.
- `lora-rx` has `/opt/batdata` mounted RW. That is a p6 writer, handled in #274, not a `/tmp` path.

**Remote over the mesh**
- No new surface. `tmp-trust` adds no network input.
- The CGI bundle uses a private mktemp report directory.

**Physical capture**
- Unchanged. The run dir is tmpfs and is gone at power-off.

**Supply chain**
- The static check plus the mutation test run in CI on every change. A new file under `deploy/` or `feed/` that names `/tmp` fails the build.

**Our own mistakes**
- Most regressions are caught statically: per-hit allowlist (no line waivers), N3 path table, init-helper check, 21 mutations.
- The rest are caught at runtime by `tmp-trust-280`: markers produced, N8 sweep, effects.
- BLOCKER 1 was exactly this class of mistake, and it is now covered both ways.

### 10.5 Deviations from §2–§9, with reasons

**D6 `$(date` / boot_id patterns.**
- A path in a world-writable directory is flagged whatever its name, and that is now proven by a mutation (`/tmp/ac.$(date +%s)`).
- The 9 `$(date`/`$(bid)` names in the tree are all in root-only p6 directories (`$CRASH`, `$LOG`) or are run IDs, not paths.
- A pattern on the name alone would only add allowlist noise. Not added.

**N8 sweep.**
- A committed per-board list of stock root-owned `/tmp` entries would break with every package change.
- Instead, the runtime sweep fails on (a) any root-owned entry under a directory someone else owns, the M2 pattern, and (b) any batman decision name still at the top of `/tmp`.

**N9 / `BATMAN_RUNDIR`.**
- Removed (review 2 #7). Production code takes its trust root from the environment nowhere.
- No test used it. Host tests fall back to `mktemp`.

**D1 `opf`.**
- Now the single `batman_opf` in `rundir.sh`, which logs TAMPER unless told to be quiet (halow-status displays it itself).
- Every former copy calls it: autocommit, batman-slot, joinwatch, platform-ab, halow-status, reconcile-resources.
- `reconcile-resources` on an image without `rundir.sh` never honours the pause (fail closed).

### 10.6 Residuals (stated, not fixed here)

**R1 — Operator-flag DoS.**
- A non-root process can pre-create `/tmp/batman-autocommit.hold`. The operator's `touch` then leaves it owned by nobody, so the hold is ignored (TAMPER shown) and the trial is reverted. That is the safe direction.
- The persistent hold-commit of #261 is not affected and is the preferred hold: the root-only p6 flag `/opt/batdata/state/autocommit-hold-commit`, lifted by `batman-autocommit release`.

**R2 — Upstream `/etc/init.d/boot:31`** creates `/tmp/.uci` after ubusd (uid 81) is running.
- If a non-root process wins that race and owns `/tmp/.uci`, it can stage uci deltas that a later root `uci commit` applies.
- `/tmp/.uci` is absent before `boot`. Only ubusd and procd-started root services exist at that point, so the window is boot-only and uid 81 only.
- To report upstream together with A3. #263's upstream report is pending the user's decision, so this one is not posted either without asking.

**R3 — Downgrade.**
- A slot downgraded to a pre-#280 image is pre-#280 in full, measured on 02: batpower `source=mock` (that image's default; `-n` leaves no uci carry-over), `/tmp` names and `/tmp/root`.
- Only re-upgrading fixes it. Every re-upgrade is a "first OTA onto #280" (§10.3).

**R4 — `sysupgrade -F` (superseded by review 4 #3: an unusable run dir now refuses at include time, even under `-F`).**
- `RAM_ROOT` does not depend on a refusal (§10.2). What `-F` still lets through is a non-root-owned image or config backup, and the operator forced it.
- The one exception is an unusable run dir, where `RAM_ROOT` falls back to `/tmp/root`. That needs `/tmp/run` itself to be broken (A1).

**R5 — `/tmp/bat-hosts`.**
- It is written by upstream alfred/openmanetd (root) into world-writable `/tmp`.
- With `protected_regular=2`, a pre-created file permanently stops name updates.
- Without the sysctl (older images), a non-root process controls the displayed names.
- It is display only: halow-status and the mesh CGI. The mesh CGI already treats the names as untrusted and filters them.
- Upstream report: bundled with R2, pending the user's decision.

**R6 — Root-only env seams.**
- `BATPOWER_MOCK_PATH`: `batpower once` only, never the daemon.
- `PAYLOAD_RUNDIR`: `scripts/test-payload-run.sh`.
- Both are read from the environment of root-started processes. Only root controls that environment, so neither is a non-root input.
- `BATMAN_RUNDIR` was removed because nothing used it.

**R7 — The runtime test waives its whole file in the static check.**
- `scripts/node/tmp-trust-280.sh` IS the attacker simulation. Every `/tmp` name in it is a plant made as nobody, or a check of one.
- It never takes a decision from `/tmp`. It plants only names that do not exist yet, and removes only what it planted.
- A per-line list would list every line. Stated instead of hidden.

### 10.7 Review 2 → v3 mapping

**#1 BLOCKER — init lacked the helpers.**
- Fix: the INITBODY sources `rundir.sh` and defines `mark`/`tmpd`/`tmpf`.
- Static check: INIT HELPER MISSING, plus 2 mutations.
- Runtime: `tmp-trust-280` §2.

**#2 BLOCKER — `/tmp/root`.**
- Fix: `_ab_ramroot_guard` in `platform_check_image`; refuse on non-root `/tmp/sysupgrade*`.
- Runtime: `tmp-trust-280` §5. Mutation: RAM_ROOT path outside the guard.

**#3 MAJOR — REVIEW.md sections.** Added as §10.0–§10.6.

**#4 MAJOR — N8, N3, D6, D1 and D5.**
- N8: runtime sweep (§10.5).
- N3: `scripts/rundir-paths.txt` plus the check, with a mutation.
- D6: a mutation, plus the rationale in §10.5.
- D1: `batman_opf`.
- D5: restart-path test on the rc (§10.3).

**#5 MAJOR — negative controls.**
- Effects asserted: autocommit decides with committed/decided/wd/busy planted; payload-run is not stopped by a planted stopping/stop0.
- The batpower daemon must have ticked in the window.
- The staged uci is reverted at start, and the test asserts none is left.
- The "not honoured" check is reported as info, not as a gate.

**#6 MINOR — per-hit allowlist.**
- Fix: the allowlist is applied per hit, and the entries were tightened to the exact hit text.
- Mutation: an allowed mktemp sharing a line with a decision path.

**#7 MINOR.** `BATMAN_RUNDIR` removed.

**#8 MINOR.** `batpower once` uses the daemon's rule (no run dir: no mock, print only).

**#9 MINOR.** Stated as R1.

**#10 MINOR.** Stated as R2.

**#11 MINOR.** The firstload comment has been fixed.

### 10.8 Review 3 → v3.1

Review 3 reviewed the whole document and 9de8bd5 under REVIEW.md: **REJECT**, 1 BLOCKER, 6 MAJORs. It confirmed BLOCKER 1 fixed (generated init self-contained, both copies identical, no other 95-only helper used) and that busybox `find -user` works.

**#1 BLOCKER and #2 MAJOR — the review-2 `/tmp/root` fix.**
- The problem: "take /tmp/root back" lost a race under `-F` (rm, then mkdir; the refusal was ignored), and `rm -rf` of an attacker tree could be steered by symlinks.
- The fix (review 3's proposal): `RAM_ROOT=$RUNDIR/ramroot` in `platform.sh`. No `/tmp/root`, no race, nothing removed. The guard only checks the inputs. A3 now carries the evidence.

**#3 MAJOR — the guard was never shown to be wired in.**
- Static "GUARD NOT WIRED" (RAM_ROOT move; guard before `_ab_check_image`), plus 2 mutations.
- Runtime §5 runs the real `include /lib/upgrade` and the real `validate_firmware_image` with a nobody plant, plus a control.

**#4 MAJOR — the test deleted an operator's real hold.**
- It now plants only absent names, never touches existing ones, and SKIPs the batpower step if a mock file already exists.

**#5 MAJOR — the test started the tenant.**
- `--start-only` now runs only when the whole stack is already up and not being stopped, which makes it a pure no-op.
- It requires rc 0 exactly. rc 4 means FAIL; rc 3 is reported.

**#6 MAJOR — an interrupted test left battery protection off.**
- Signal traps; `trap '' PIPE`; a staged-config revert at start.
- A detached `setsid` guard that ignores HUP and PIPE owns the end of the bench window: it removes the plant, reverts the staged config and restarts batpower. The test asserts that the guard finished and that nothing is left staged.

**#7 MAJOR — lifecycle rows missing.**
- Added rows: crash/crash loop, dockerd restart, every stage-1 entry path, the first OTA onto #280, and the once-per-boot guard failing open.
- The stage-2 row is marked ❌ not run.
- All runtime proofs in §10.3 are plans until the rc runs on the nodes. They are required before the PR.

**#8 MINOR — the image argument was not checked.** It is now: root-owned regular file, not a symlink, link count 1.

**#9 MINOR — the N3 extractor.**
- Comments are dropped.
- The extractor now accepts `${X:-default}/name` and does not take `$R/etc/...` as a name.
- `mark <name>` is extracted from 95, with a mutation.

**#10 MINOR — `/var/<x>`.**
- PAT now flags every `/var/<x>`. Container-internal `/var/lib/...` and container tmpfs entries are allowlisted.
- Mutation: `/var/autocommit.flag`.

**#11 MINOR — allowlist breadth.**
- `bat-hosts` is narrowed to halow-status, the mesh CGI and depersonalise (R5).
- The whole-file waiver of the runtime test is stated as R7.

**#12 MINOR — leftovers.**
- The once-per-boot guard failing open is stated in §10.3.
- The suite text no longer hard-codes a mutation count.
- The env seams are stated as R6.

**Ownership rows added:** RAM_ROOT, `/tmp/sysupgrade*`, uci batpower source, the RAMFS_COPY additions, the `/tmp/run` dev files, and `/tmp/bat-hosts`.

### 10.9 Review 4 → v3.2

**Verdict: APPROVE-WITH-CHANGES, no BLOCKER.** Review 4 checked the RAM_ROOT move against upstream sysupgrade, stage2, do_stage2, the `include` order, procd and `upgraded`:
- every consumer reads the override;
- `supivot` uses the same topology as stock;
- the inputs of a legitimate OTA pass the guard (`sysupgrade -n`, LuCI, procd's validation).

**#1 MAJOR — the batpower negative control wrote 1000 mV into the production state file.**
- The gate became timing-dependent, and `halow-status`/`flightrec` saw a fake reading.
- Fix: with the seam set, `once` prints to stdout only. It never publishes.

**#2 MAJOR — the stage-2 proof could not tell old from new.**
- `S2 BEGIN ramfs=` and `S1 CHECK ramroot= upg=` are now recorded, and `chk_otatrace_209` asserts them.
- The 1.5.6→rc leg is the negative control.

**#3 MINOR — fail-closed was overstated.** An unusable run dir now exits at include time for `sysupgrade`/`stage2`, before any `install_bin`, and also under `-F`.

**#4 MINOR — the first OTA onto #280.** Atomic `mkdir -m 700 /tmp/root` in the OTA tooling, aborting if someone else's directory is already there.

**#5 MINOR — the image's directory.** It must be `/tmp`, or root's and not writable by others.

**#6 MINOR — the `/tmp/sysupgrade.tt280` plant.** A detached remover takes it away within 60 s, whatever kills the test.

**#7 MINOR — the harness.** It requires the `== tmp-trust-280: PASS` trailer as well as rc 0.

**#8 MINOR — the guard's result files.** They now live in a private `mktemp -d`.

**#9 MINOR — the payload step.** `PAYLOAD_LOCK_WAIT=5` for the test's start-only run.

**#10 MINOR — the meshled state** (`meshled.state`/`.undervolt`/`.txstat`) moves into the run dir. meshtest reads it there. Path table updated.

**#11 MINOR — OTA forensics.** The test's validations set `OTATRACE_FILE=/nonexistent/tt280`, so they never write the persistent `ota-trace.log`.

**#12 MINOR — fstools `snapshot`** is stated in A3.

**Matrix rows added:**
- the "today" column;
- stage 1 aborted after `install_bin` (ramroot is now fresh per OTA);
- the test during a trial (SKIP);
- every re-upgrade after a downgrade counts as a "first OTA".

**Ownership rows:**
- uci `batpower` staging is in the shared `/tmp/.uci`. The detached guard reverts it within LIFE+3 s, which is the window in which a foreign bare `uci commit` could persist it. The only such committers are the 1.8.0 meshpoint wizard and 99-halow-identity, which run at provisioning and first boot only, never during the steady state in which the test runs. Stated.
- meshled state: owner meshled; readers meshtest and the LED.

### 10.10 On-node validation of rc 1.5.7-wsl.1+b0bba53 (2026-10-09)

**OTA legs.** Every leg: `sysupgrade -n`; the OTA tooling takes `/tmp/root` first, root 0700; then committed.

| leg | stage that ran | `S2 BEGIN ramfs=` | procd `prefix` | result |
|---|---|---|---|---|
| 02 Pi 4, 1.5.6→rc | old (1.5.6) | absent (negative control) | `/tmp/root` | committed, slot B |
| 02 Pi 4, rc→rc | #280 | `/run/batman/ramroot` | `/tmp/run/batman/ramroot` | committed, slot A |
| 03 Pi 3, 1.5.6→rc | old | absent | `/tmp/root` | committed, slot A |
| 03 Pi 3, rc→rc | #280 | `/run/batman/ramroot` | `/tmp/run/batman/ramroot` | committed, slot B |
| 04 Pi 4 OTS, 1.5.6→rc | old | absent | `/tmp/root` | committed, slot B |
| 04 Pi 4 OTS, rc→rc | #280 | `/run/batman/ramroot` | `/tmp/run/batman/ramroot` | committed, slot A |
| 02, rc→1.5.6 (downgrade) | #280 | `/run/batman/ramroot` | `/tmp/run/batman/ramroot` | committed; batpower `mock` on 1.5.6 (R3) |
| 02, 1.5.6→rc (re-upgrade) | old | — | `/tmp/root` | committed; batpower `none` |

On every #280 stage 1, `S1 CHECK` showed `upg=n` (stage 1, before `install_bin`, after the reset) and then `upg=y` (procd's call, after `install_bin`).

**`tmp-trust-280`: PASS on all three nodes**, with the autocommit check as info.
- **Correction (review 5 M1).** The first run FAILed the "autocommit still decides" check on all three nodes. I then demoted it to info, saying the old code "cannot discriminate". That was **wrong**.
- origin/main's autocommit exits on `[ -f /tmp/batman-fw-override ]` (l.281) before any verdict, dry runs included. So a nobody plant blocks every commit there, and the trial is then reverted at the deadline: a non-root OTA denial.
- The first-run FAIL was my over-narrow oracle: an unhealthy dry run ends in "NOT committed by uptime", not in "DRYRUN decision".
- v3.3 restores it as a gate: no "firmware booted the wrong slot" line, and a verdict reached. It is re-run on the rc that carries v3.3.
- 04: the payload `--start-only` effect check passed (rc 0 with a `/tmp` stopping flag planted by nobody).

**D5 restart paths: PASS on 02, 03 and 04.**
- Services restarted: dnsmasq, firewall, uhttpd, rpcd, log, sysntpd, dropbear, cron, dbus, avahi-daemon, collectd, openmanetd, batpower, meshled, joinwatch, alfred, mesh11sd. A network reload followed.
- All of them ran again afterwards, `br-ahwlan` got its address back, and there were 2 batman neighbours.
- logread had no permission-denied line.
- `protected_regular=2` and `protected_fifos=2` are live.

### 10.11 Full suite on the rc, review 5 → v3.3

**Full daily-validation on rc 1.5.7-wsl.1+b0bba53.**
- Run from the wt-280 harness at f718086, with `--destructive`, bench 02, destructive node 03, OTS 04.
- Result: **58 passed, 3 failed, 1 skipped, 2 not applicable** (p7-209: the bench is a Pi 4; guardian-192: the Pi 3 carries no tenant).
- The skip is `ab-card-invariants`. It cannot run on the Windows host, and it was run in WSL as root: bcm2711 40/0, bcm2710 62/0.

Every FAIL is attributed with evidence, or marked ❓:

**tmp-trust-static — ✅ the harness environment, plus a real test defect.**
- In the suite, git refused to work in the WSL worktree reached from Git Bash ("dubious ownership").
- Flip test (only `safe.directory` added): the mutation test went from 0/25 to 25/25.
- The flip also exposed a **false green**: `check-tmp-trust.sh` printed "0 untrusted" with rc 0 although it had scanned no file.
- Fixed:
  - both scripts pass `safe.directory`;
  - fewer than 100 listed files is now an ERROR (exit 2), never "clean";
  - a new mutation proves it, giving 26/26.

**ots-cot-e2e-264 and soak-cot-264 — ✅ #264, not #280.** The same suites on 1.5.6 (two canonical runs) failed the same way:

| run | P2B lost | P3 lost | soak CoT lost |
|---|---|---|---|
| 1.5.6, canonical #1 | 20/20 | 19/100 | 2182/8945 (24%) |
| 1.5.6, canonical #2 | 20/20 | 18/100 | 2018/8950 (23%) |
| rc (#280) | 20/20 | 19/100 | 1486/8955 (17%) |

**test-payload-run, one failure on the host (earlier, right after a firmware build, with WSL under heavy load) — ❓ unattributed.**
- It did not reproduce: 40 runs (4 concurrent × 10) were all clean.
- The suspect: two setups waited a fixed `sleep 1` for a background holder to take the tenant lock. Both now wait until the lock is really held, up to 10 s.
- This removes the race. It does not prove the race was the cause.

**Review 5 → v3.3**
- **M1:** as above. The autocommit gate is restored on the `/tmp/batman-fw-override` plant.
- **M2:**
  - the raw outputs of tmp-trust, D5 and the downgrade are re-run on the v3.3 rc and kept;
  - the OTA leg script now selects trace lines by boot id, because `ota-trace.log` is capped at 1500 lines;
  - the 02 re-upgrade leg's lines were read on the node: boot 7ace70d5, `S1 CHECK` without `ramroot`, `S2 BEGIN` without `ramfs`, so that row reads "absent".
- **m1:** `chk_otatrace_209` fails if a #280 stage 1 (procd-time `S1 CHECK ramroot=`) is followed by a stage 2 without `ramfs=`.
- **m2: accepted, residual R8.** A second `sysupgrade` (or `-T`) started inside the ~13 s between stage 1's `install_bin` and procd's exec of `upgraded` resets `$RUNDIR/ramroot`, so that OTA aborts. Nothing is written and the node stays up.
  - Two concurrent sysupgrades already race upstream on `/tmp/sysupgrade.img` and `/tmp/sysupgrade.tgz`.
  - Not guarded further.
- **m3:** the include-time refusal applies to upgrades only. `sysupgrade -b`/`-r`/`-l`/`-h` still run when the run dir is unusable, which is exactly when an operator wants a backup.
- **m4:** `tmp-trust-280` FAILs if `mock_ok` reached `/etc/config/batpower` (a foreign bare `uci commit` inside the window).
- **m5:** the `once` seam never acts. On CRIT it reports, with no shutdown marker and no halt.
- **m6:** `docs/led-indicator.md` now names the run-dir path.

**Still not proven:**
- a LuCI or attended-sysupgrade OTA (only the CLI `-n` path was run);
- `sysupgrade -F` with an unusable run dir;
- the fresh-ramroot reset reusing a stale tree (no leg aborted after `install_bin`).

### 10.12 On-node round on rc 1.5.7-wsl.2+12189f6 (the v3.3 image; raw outputs attached to the PR)

**OTA legs**

| leg | stage that ran | procd `prefix` | `S2 BEGIN ramfs=` | result |
|---|---|---|---|---|
| 02, wsl.1→wsl.2 | #280 | `/tmp/run/batman/ramroot` | `/run/batman/ramroot` | committed |
| 03 (Pi 3), wsl.1→wsl.2 | #280 | `/tmp/run/batman/ramroot` | `/run/batman/ramroot` | committed |
| 04 (OTS), wsl.1→wsl.2 | #280 | `/tmp/run/batman/ramroot` | `/run/batman/ramroot` | committed |
| 02, wsl.2→1.5.6 | #280 | `/tmp/run/batman/ramroot` | `/run/batman/ramroot` | committed |
| 02, 1.5.6→wsl.2 | 1.5.6 | `/tmp/root` (pre-taken root 0700) | absent | committed |

- On every #280 stage, `S1 CHECK` showed `ramroot=/tmp/run/batman/ramroot` with `upg=n` and then `upg=y`.
- On 1.5.6, after the downgrade: batpower `source=mock`, no run dir, `protected_regular=0`. That is pre-#280 in full (R3), measured.
- Back on wsl.2: `none`, `protected_regular=2`.

**`tmp-trust-280`.** The first run FAILed on all three nodes, only on the new m4 check. Evidence that the check was wrong, not the node:
- the only match was line 3, a **comment** in the shipped default `/etc/config/batpower` ("mock (bench: + mock_ok 1)");
- `uci get batpower.main.mock_ok` was empty, with no staged changes;
- the file's mtime is the boot time, before the test.

The check now matches only `option mock_ok` / `option source 'mock'` lines. Re-run: **PASS on all three** (31, 31 and 32 ok). It includes:
- the restored autocommit gate ("ignored the /tmp/batman-fw-override planted by nobody" and "evaluated to a verdict") on all three;
- the RAM_ROOT include on all three;
- the `validate_firmware_image` refusal on all three;
- payload `--start-only` rc 0 on 04.

**D5 restart paths:** PASS on all three.
