# Reconcile: `docs/design/255-608b-impl.md` (v5) against the current source

Checked 2026-12-04, read-only, in WSL `~/Batman`, branch `fix/255-se608-prelock-writes` (45fe9139); outside
`se608/`, `cmd/se-lab/` and two docs the tree equals main c00da9d7. Paths are relative to
`feed/batman-prov/src/` unless they start with another top-level directory. `helper/` is short for
`cmd/batman-provhelper/`. "(inferred)" marks a conclusion drawn from code that was read, not a line that says it.

Status: **holds** = still there and behaves as the design says; **moved** = same thing, other place or name;
**replaced** = the mechanism the design builds on is gone or superseded; **unknown** = not determined.
A planned item that does not exist yet is "holds (not built)" when the place it would attach to is unchanged.

The one fact behind most "replaced" rows: commit 17bf5389 (SL-3, #458) deleted `boot/boot.go`, `node/wtxn.go`,
`batman-config-save`, `96-batman-config-migrate` and `99zz-batman-prov-state`; commit 07d0551f deleted the
`batman-prov-lock` init. Boot is now: S11 `batman-provhelper --converge` (init `batconverge`, START=11) gives the
verdict from R; S89 the helper daemon (START=89) runs `ensureIdentity`, then `keystore.Load`.

## §0 Decisions P1-P9

| # | Claim about existing code | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| P1 | Pure-Go driver on `/dev/i2c-1`, no C library; harness and CI build with `CGO_ENABLED=0` (`dv-sbx.sh:69,80`) | holds | `se608/i2c_linux.go:12-50`; `scripts/dv-sbx.sh:69,80` | nothing |
| P2 | Backend chosen by build tag `prov_se` / `BATMAN_PROV_SE=1`; such a helper has no code that generates a software identity | holds (not built) | no `prov_se`, `BATMAN_PROV_SE` or `BATMAN_PROV_BACKEND` anywhere except the comment `cmd/deps_test.go:31-32`; `feed/batman-prov/Makefile:26-30` knows only `BATMAN_PROV_TEST` -> `prov_test` | the code to exclude is no longer `Env.Generate`: generation is `idDeps.generate = keystore.Generate`, wired in `helper/main.go:432`, called in `helper/identity.go:81` |
| P3a | `sn` file = 18 hex + newline (`keystore.go:210`); an old helper refuses `backend=se` (`keystore.go:266-267`) | holds | `keystore/keystore.go:210`, `:266-267` | nothing |
| P3b | The identity directory is saved to p5 "through today's save path"; `boot.go` rc 13 reads `sn`; `96-batman-config-migrate` does `chmod 644 node.cert` | replaced | `boot/boot.go` and `96-batman-config-migrate` deleted (17bf5389). The p5 copy is now `p5:/v2/identity/file/`, written once by `rstore.WriteFileIdentity` (`rstore/fileid.go:48-98`), plus `/v2/identity/node_id` (`rstore/identity.go:14`); both called from `helper/identity.go:143-158` | the cache has to attach to `ensureIdentity` / `rstore` (file list `identityFiles`, `helper/identity.go:16`; directory name constant `fileIdentityDir = "file"`, `rstore/fileid.go:18`), not to a shell save path |
| P3c | Shell must still change: `prov-lock.sh` list and `prov_ident_ok`, `batman-config-save` "7 files" checks (`:229, 521-536`) | replaced | `batman-config-save` deleted. `PROV_IDFILES` / `prov_ident_ok` are still in `feed/batman-provision/files/usr/lib/batman/prov-lock.sh:7,38-44` (and the `deploy/provisioning/` copy), but nothing in `feed/` calls `prov_ident_ok` | no shell identity check is left to edit; the only live file list is the Go one |
| P4 | Final handshake hash `h` exists after msg2 (`noise.go:105`) | holds | `provd/noise.go:105` (`hs.H = ok.ChannelBinding()`) | nothing |
| P5 | Helper-wide signing limit of 2 per second; `ERate` | holds | `node/node.go:333-345` | nothing |
| P6 | `sig_static` and `boot_id` exist today in the helper and in provd | holds | `node/node.go:347-359`; `provd/server.go:337-351` | nothing |
| P7 | Harness talks to the helper directly over `helper.sock` (`provclient/main.go:575-600`) | moved | `tests/tools/provclient/main.go:45` (path), `:601` (dial) | line numbers only |
| P8 | Burning is a helper command-line mode | holds (not built) | no `se-burn` in the mode switch `helper/main.go:262-279` | the switch today accepts only `--ota-gate`, `--version-ge`, `--version-cmp`, `--converge`, `--stage1`, `qr`, `--version` |
| P9 | Node rejects high-s (`proto.go:107-117`); app `es256_verify` (`nodecert.rs:58-63`) | holds | `proto/proto.go:109` (`VerifyES256`), `:124-125` (`SignES256` normalises to low-s); `app/rust/batman-proto/src/nodecert.rs:58` | whether the app accepts high-s was not checked here (the design marks it unverified too) |

## §1 Current state

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 1.1 | `keystore.Identity` with `SN DeviceID Cert DACPub ECDHPub ECDH CheckMac SignPurpose Backend`; only the file backend; files `node.key ecdh.key node.cert claim.secret backend sn` + sha list | holds | `keystore/identity.go:8-33`; `keystore/keystore.go:31`; `node/node.go:100` (`KS keystore.Identity`). The baseline says #379 is unmerged: it is on main now | baseline line only |
| 1.2 | `DeviceID() = hex(sn)` (`keystore.go:45-46`) | holds | `keystore/keystore.go:46` | nothing |
| 1.3 | provd `deviceID = hex(sn)` (`server.go:357`), Noise prologue (`:747`), info (`:597`), advert suffix (`:638-639`) | holds | `provd/server.go:357`, `:747`, `:597`, `:638-639` (same lines) | nothing |
| 1.4 | PSKs derived with `KS.DeviceID()` (`node.go:438`) | moved | `node/node.go:395` | line numbers |
| 1.5 | Claim proof `CheckMacInput` (`proto.go:54-70`); app `device_id = hex(sn)` (`nodecert.rs:118-121`), `claimflow.rs:172`, `replayflow.rs:204` | moved | `proto/proto.go:56`, `:74`; under `app/rust/batman-proto/src/`: `nodecert.rs:118`, `claimflow.rs:172`, `replayflow.rs:182` | line numbers |
| 1.6 | `approve.rs:525` reads `node_cert` field 4 directly | holds | `app/rust/batman-proto/src/approve.rs:525` (`ecdh_pub: arr(nc, 4, "ecdh_pub")`) | nothing |
| 1.7 | `psks()` (`node.go:438-455`) silently omits `psk_replay` / `psk_member` when ECDH fails and still answers OK; provd caches and clears `needPSK` (`server.go:505`) | moved | `node/node.go:394-412` (omission at `:402`, `:407`); dispatch `node/sl3.go:111-118`; `provd/server.go:505` | line numbers |
| 1.8 | `openSecrets` failure becomes `EBadObject` (`node.go:1089-1091`) | moved | `openSecrets` `node/node.go:687-704` returns nil; its caller `parseNet` turns nil into `EBadObject "net_secrets"` at `node/node.go:767-769` | the change point is `parseNet`, not `openSecrets` |
| 1.9 | Finishing an unfinished wireless change at boot classifies an ECDH failure as `causeDesired` (`wtxn.go:328-336`) | replaced | `node/wtxn.go` deleted; `causeDesired`, `transientCheck`, `finishWantsRadio` occur nowhere. A mesh key change is now `network/update` -> `auth.pending`, then `network/switch` -> commit + reboot (`node/sl3net.go:1-11`); the SAE key is stored opened in R (`rstore.Mesh{Key: p.sae}`, `node/sl3verbs.go:284`, `node/sl3net.go:194`) and S11 writes it from R (`helper/converge.go:78-117`) | no boot-time path decrypts with the identity any more (inferred: the only `KS.ECDH` uses are `node/node.go:402` and `node/secrets.go:46`, both request-time) |
| 1.10a | `daemon()` runs `boot.Run` first (`main.go:631`), which reconciles and writes `prov-state` every time (`boot.go:278-303`); rc 7 / 9 generate through `Env.Generate` (`boot.go:33,142`) | replaced | no `boot` package. `daemon()` = `helper/main.go:299-386`: `seam.Arm` (`:303`), `go runS89` (`:304`), `ensureIdentity` (`:306`), `keystore.Load` (`:309`). `prov-state`: `writeProvState` (`helper/provstate.go:48-59`), called once from `wireR` (`helper/sl3.go:410`); it rewrites fields 4 and 6 of an existing well-formed line and never creates the file | everything that says `boot.Run`, rc 0 / 7 / 9 / 13, `Env.Generate` |
| 1.10b | `keystore.Load` fails -> `select {}` forever, no retry (`main.go:632-636`) | moved | `helper/main.go:309-313` | line numbers |
| 1.10c | Then `applyState`, timers, `BootFinish` (`:703`), `Listen` (`:706`) | replaced | no `applyState`, no `BootFinish` (one stale comment, `node/readonly.go:4`). After the load: `node.New` (`:316`), `n.R2Verdict = settledCode` (`:318`), `go wireR` (`:320`), health (`:327-334`), tickers, `listenRoot` (`:371`), `stableWriter` (`:374`), `srv.Listen` (`:377`) | the order the design keeps "unchanged" no longer exists |
| 1.10d | `--boot` (runs `boot.Run`, `main.go:575`) and `--persist-now` are command-line modes | replaced | named only in the header comment `helper/main.go:6,10,11`; the switch `:262-279` rejects them (usage, rc 2). Modes that exist: `--converge` (S11), `--stage1` (its child), `--ota-gate`, `--version-ge`, `--version-cmp`, `qr` | "command-line modes do not touch the chip" has to be restated for `--converge` / `--stage1` (see §7 "Boot, claimed") |
| 1.11 | Identity is write-once: `batman-config-save --prov-only` refuses a different one (`:435-436`); overlay != p5 freezes (`:429-431`, `boot.go:112-114`) | replaced | write-once is now in `rstore/fileid.go:51-52` and `rstore/identity.go:20-21`. Overlay != R no longer freezes: R's set is checked and copied over the overlay at every helper start (`helper/identity.go:64-66`, `:162-196`). R has `node_id` but no set and the overlay is not it -> error "identity-lost" (`helper/identity.go:99-101`) | the freeze rule and its owner |
| 1.12 | Helper writes `$RUNDIR/provd-stable` 60 s after provd connects (`stable.go:30-50`); autocommit re-reads each poll; `is-trial` rc != 1 is a trial (`trial.go:31-35`) | holds | `helper/stable.go:17-51`, `:102-108`; `feed/batman-provision/files/usr/bin/batman-autocommit:574-578`; `helper/trial.go:32-35`; `helper/main.go:146` | nothing (additions in the trial table of §2.4) |
| 1.13 | Release signature accepts only fixed keys (`release.go:262-264`); an app-pushed update compares only the board (`update.go:311-313`) | holds | `release/release.go:262-263`; `node/update.go:313-315` | SL-7 added a version floor and SL-3 an OTA gate outside these two checks (§2.4 trial table) |
| 1.14a | `provclient node claim / claim-attacker / claim-attacker-chal / replay` read `claim.secret` as root on the node (`main.go:517`) | moved | `tests/tools/provclient/main.go:546-552`, path `/etc/batman-prov/identity/claim.secret` | line numbers. The overlay copy still has `claim.secret` because all of `keystore.Files` is copied from R |
| 1.14b | Four `SIGN` loops: `prov-lib-254.sh:52-68`, `prov-254.sh`, `fresh-254.sh:77-93`, `prov-bench-s0-254.sh:335-352` (`pcn`) | moved | `scripts/dv/prov-lib-254.sh:50-66`; `scripts/dv/prov-254.sh:883-918`; `scripts/dv/fresh-254.sh:80-93`; `scripts/dv/prov-bench-s0-254.sh:349-365` | line numbers |
| 1.14c | `prov-lib-254.sh:12` tees all output into the run log | holds | `scripts/dv/prov-lib-254.sh:12` | nothing |
| 1.14d | Preflight reads only `BATMAN_VERSION` and wants one version across the fleet (`dv-preflight.sh:32, 41-42`) | holds | `scripts/dv-preflight.sh:32`, `:42` | nothing |
| 1.15 | Login baseline numbers (`329-app-uiux.md:998, 1021`) | unknown | a document, not code; not re-measured | - |

## §2.1 Identity interface

Exact signatures today (`keystore/identity.go:8-30`):

```
SN() []byte
DeviceID() string
Cert() []byte
DACPub() []byte
ECDHPub() []byte
ECDH(peerPub65 []byte) ([]byte, error)
CheckMac(clientChal, response []byte) bool
SignPurpose(purpose string, fields ...[]byte) ([]byte, error)
Backend() string
```

Every non-test caller of the three chip-touching methods:

| Method | Caller | Reached from |
|---|---|---|
| `ECDH` | `node/node.go:402` in `psks()` | verb `psks.get` (`node/sl3.go:111-118`) |
| `ECDH` | `node/secrets.go:46` in `decryptSecrets()` (passed as a function to `cose.Decrypt`) | `openStoredSecrets` (`secrets.go:16`) <- `netRoot` (`node.go:675`) <- `psks()` (`node.go:407`); and `openSecrets` (`node.go:687`) <- `parseNet` (`node.go:767`) <- `net.apply` (`sl3verbs.go:264`) and `network/update` (`sl3net.go:180`) |
| `CheckMac` | `node/node.go:465` in `claimCheck()` | `claimVerifyR` (`node/sl3.go:147-148`) |
| `CheckMac` | `node/node.go:532` in `replayCheck()` | `claimReplayR` (`node/sl3verbs.go:511-512`) |
| `SignPurpose` | `node/node.go:355` (`PurposeStatic`), `:364` (`PurposeECDH`), `:382` (`PurposePeer`), all in `sign()` | verbs `sign.static`, `sign.ecdh_proof`, `sign.peer` (`node/sl3.go:109-110`) |

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.1a | `CheckMac` returns `bool` (`identity.go:21-22`) | holds | `keystore/identity.go:22`; file backend `keystore/keystore.go:64-66` | nothing |
| 2.1b | A chip error in `claim.replay` would count toward the 10 failures per hour (`node.go:620-636`) | moved | `replayCheck`, `node/node.go:482-535`: counter `:494-503`, `failOnce` `:505-508`, the CheckMac branch `:532-533` | the function is `replayCheck` |
| 2.1c | `claimVerify` (`node.go:574-575`) | moved | the check part is `claimCheck` (`node/node.go:433-479`, CheckMac at `:465`); the verb is `claimVerifyR` (`node/sl3.go:147`), which commits a generation to R and reboots | name and file |
| 2.1d | Purposes `Static`, `ECDH`, `Peer` are a fixed list | holds | `keystore/keystore.go:72-76`, `:79-99` | nothing |
| 2.1e | `peers/challenge` is refused today (`session.go:62`) | holds | `provd/session.go:62` (known type), `:69-70` (`p3Types` -> E_UNSUPPORTED). The helper verb `sign.peer` still exists (`node/node.go:369`) | nothing |
| 2.1f | `DACPub()` is the target of the secrets package (`wtxn.go:132`) | moved | `node/secrets.go:32` | file |

## §2.2 Chip driver

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.2a | `ioctl(I2C_SLAVE = 0x0703)`; exclusive non-blocking `flock` on the bus device itself | holds | `se608/i2c_linux.go:12`, `:24-37` | nothing |
| 2.2b | Command tiers `PolicyDaemon` / `PolicyBurn` | holds | `se608/policy.go:20`, `:65`; `se608/dev.go:45-54` | nothing |
| 2.2c | Two markers: `Provisional` (already false) and `ProvisionalCmds` (still to be cleared) | holds | `se608/doc.go:26` `Provisional = false`; `se608/cmds.go:18` `ProvisionalCmds = false` | the text says `ProvisionalCmds` is still true; it is false on this branch |
| 2.2d | Fault seam: `seam.Arm` at `main.go:629`; the driver half `se608.FailSequences` exists, nothing reads `se-fail=` from the killpoint file | moved | `seam.Arm` at `helper/main.go:303`; `se608/fail_provtest.go:14`; no `se-fail` in `seam/` | line number |
| 2.2e | `se608` is linked only by the rig tools | holds | importers: `cmd/se-lab/*.go`, `se608/lab`, `se608/fakechip`, tests. `cmd/deps_test.go:33-52` fails if either shipped binary links `se608`, `se608/lab`, `se608/fakechip` or `secert`, for tags "" and `prov_test` | nothing |

## §2.3 Boot

What decides today whether the node has an identity, and what the verdict is:

- S11: `runConverge` (`helper/converge.go`) -> `converge.Boot` -> child `--stage1` = `converge.Stage1Child`
  (`converge/child.go:17`) -> `rstore.Stage1(root, liveID)` (`rstore/rstore.go:98`) -> `checkIdentity`
  (`rstore/rstore.go:208-224`). Codes: `valid`, `factory-pending`, `f5 <reason>` with reasons `unreadable missing
  broken too-new identity identity-lost` (`rstore/rstore.go:26-37`).
- S89: `runS89` / `s89Step` (`helper/s89.go:32-64`) turns `factory-pending` into `f1` or `f5` through
  `stage2.Decide`; `ensureIdentity` (`helper/identity.go:39-116`) decides the identity; `settledCode`
  (`helper/s89.go:86-88`) is what the node reads; `dispatch` refuses state changes unless the code is `valid`
  (or `f1` for `claim.verify`) (`node/node.go:246-253`).

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.3-0 | Order `boot.Run` -> load identity -> `applyState` -> timers -> `BootFinish` -> `Listen` stays | replaced | see 1.10a, 1.10c | restate against S11 converge + `daemon()` |
| 2.3-1 | `identSum` inside `boot.Run`, shared by both images, judges `unknown(backend-mismatch)` before branching on rc; checks overlay and p5 | replaced | no `identSum`. The complete-set test is `rstore.ReadFileIdentity` (`rstore/fileid.go:23-44`: absent = `ErrNotExist`, incomplete = another error), called with `identityFiles` in `ensureIdentity` (`helper/identity.go:57`); the backend test is only `keystore.Load` (`keystore/keystore.go:266-267`). No verdict or reason named `backend-mismatch`; the reason set is closed (`rstore/rstore.go:32-37`) | the check attaches to `ensureIdentity` / `ReadFileIdentity` (S89) and, for the verdict, to `Stage1`'s `liveID` (S11) |
| 2.3-2 | `Env.Generate` on rc 7 / 9; cache written to a temp directory then renamed; `--boot` never reads the chip; `copyDir` and other command-line callers of `keystore.Load` | replaced | generation is the "new card" branch of `ensureIdentity` (`helper/identity.go:72-98`): no set in R, no `node_id`, verdict `factory-pending` without `ResetPending`, not a trial -> `generate(overlay+".gen")` -> `intoR` -> `toOverlay`. `keystore.Generate` still writes `dir+".tmp"` then renames (`keystore/keystore.go:173-235`). No `copyDir`. The only command-line `keystore.Load` is `qr` (`helper/main.go:289`) | rc 7 / 9 and `generate-failed` have no counterpart; a failed generate is a log line, then `select {}` (`helper/main.go:306-313`) |
| 2.3-3a | The load step sits where `select {}` is today | moved | `helper/main.go:309-313` | line numbers |
| 2.3-3b | On no answer: wait and re-run the whole `boot.Run` + load; the new result replaces `n.Verdict` and the value `BootFinish` uses | replaced | no `n.Verdict`, no `BootFinish`. The verdict is the RUNDIR file written by S11 (`converge.Boot`) or changed by S89 (`converge.SetVerdict`, `helper/s89.go:102`); the node reads it through `n.R2Verdict` (`helper/main.go:318`) | the retry has no `boot.Run` to re-run; what exists to redo is `ensureIdentity` + `keystore.Load` (S89) and the S11 verdict |
| 2.3-3c | `prov-state` written only when its content changes (`writeProvState` compares first, #104) | replaced | `helper/provstate.go:48-59` does not compare; it is called once per helper start (`helper/sl3.go:410`), keeps field 3, and writes nothing when there is no well-formed line | the claim about `writeProvState` |
| 2.3-3d | A mismatch freezes as `unknown(identity-mismatch)` | replaced | only a comment mentions it (`node/node.go:45`). Today's forms: S11 `f5 identity` / `f5 identity-lost` (`rstore/rstore.go:211-221`); S89 `ensureIdentity` errors (`helper/identity.go:68`, `:74`, `:101`, `:176-179`) | names, and where the freeze is recorded |
| 2.3-4 | While waiting, `applyState`, health, update timers and unfinished wireless changes have not started; the mesh runs on its existing configuration | replaced | at `select {}` this has started: `runS89` (`helper/main.go:304`; stage 2 and the payload guardians). These have not: `wireR` (R open, `prov-state`, the S89 report of a pending `last_op`, the carried commit; `helper/sl3.go:341-439`), the health file (`main.go:327-334`), `helper-root.sock` (`main.go:371`), `helper.sock` (`main.go:377`). Mesh keys were already applied by S11 | the list of what runs. Read from code: without `helper-root.sock`, `batman-provhelper --ota-gate` returns 2 (`helper/rootchan.go:43-48`) and `batman-slot` refuses an OTA (`batman-slot:544-549`) |
| 2.3-5 | Other p5 return codes behave as today (rc 0 restore, rc 13 re-save by `sn`) | replaced | no return codes; see 1.11 | - |
| 2.3-6 | HAT swap = freeze as today's P-U6, records and keys untouched | replaced | P-U6 survives only in the comment `node/node.go:45`; see 2.3-3d | - |

## §2.4 Chip failure, and trial / commit

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.4a | Trial, chip never answers: socket not opened -> provd cannot connect -> `provd-stable` not written -> trial reverts | holds | `srv.Listen` comes after `select {}` (`helper/main.go:313`, `:377`); autocommit needs `provd-stable` = this boot id when helper and provd are enabled (`batman-autocommit:574-578`) and reverts at the deadline (`:192-255`) | add the newer gates below |
| 2.4b | Only `SignPurpose`, `ECDH`, `CheckMac` touch the chip in service | holds | caller table in §2.1 | nothing |
| 2.4c | `psks.get`: provd retries a non-OK answer next cycle and keeps the old set (`server.go:513`) | moved | `provd/server.go:487-517`: OK -> replace; E_UNSUPPORTED -> empty set; anything else -> `continue` (`:517`) | line number |
| 2.4d | `openSecrets` should return a retryable code instead of `EBadObject` | moved | see 1.8 (`node/node.go:767-769`) | attach at `parseNet` |
| 2.4e | Finishing a wireless change at boot: classify as `transientCheck`, keep `.txn` | replaced | see 1.9; no `.txn` on R (`node/readonly.go:165` answers "no wireless transaction on R") | the step has nothing to attach to |
| 2.4f | `decryptSecrets` returns nil for any failure; callers `openStoredSecrets`, `netRoot`, `finishWantsRadio` and the finish path | moved | `decryptSecrets` `node/secrets.go:30-56`; `openStoredSecrets` `node/secrets.go:16-26`; `netRoot` `node/node.go:675-681`. `finishWantsRadio` and the finish path are gone (1.9) | the caller list is now `netRoot` (for `psks`) and `openSecrets` (for `net.apply`, `network/update`) |
| 2.4g | Helper is the only writer of `provd-stable`; a flag next to `stableWriter.done` | holds | `helper/stable.go:24-27`, `:44`, `:102-108` (only `writeStable` writes it) | nothing |
| 2.4h | Card without A/B: `is-trial` returns 2 | holds | `batman-slot:18`; treated as a trial by `helper/main.go:146` and `helper/trial.go:32-35` | nothing |
| 2.4i | (from §4.2, used by §2.4) "inject, then send a chip-touching request such as `claim.verify` during the trial" | replaced | `claim.verify` and `claim.replay` are state-changing and refused with `EBusy` on a trial before any check (`node/node.go:230-232`, `:243-245`). On a trial the chip is reachable only through `sign.*` and `psks.get` | the example verb. Whether this refusal already existed at 4eba26d was not checked |

What SL-2 / SL-3 / SL-7 added that a chip failure during a trial now meets (all read from code):

| Mechanism | Where | Effect |
|---|---|---|
| Trial health needs S11's wireless read-back and a settled verdict that is not `f5` | `batman-autocommit:528-540` (`sl2_health`), used at `:563` | an image whose verdict is `f5 <anything>` is never committed, whatever `provd-stable` says |
| `batman-slot commit` refuses without a settled verdict or with `f5*`, and while the other slot carries a floor above this release | `batman-slot:1029-1039` (`commit_gates`) | the same rule, enforced again in the slot tool |
| Committed boot: on `f5 too-new` or `f5 broken` only, boot the other slot once; `boot-tidy` disables an other slot below the floor | `batman-autocommit:360-385`; `batman-slot:1044-1101` | `identity`, `identity-lost`, `unreadable`, `missing` do not try the other slot (the `case` at `batman-autocommit:380` lists only the two; stated in `docs/design/255-sl7-slots.md:87`) |
| Version floor `release-min-version` | `batman-slot:946`, `:1020-1024`; `helper/main.go:265-268`; `release/floor.go` | rollback and try-other targets must be at or above the floor |
| OTA gate on the root channel: R readable, verdict `valid`, maintenance mode, nothing pending, not silenced | `node/maint.go:271-295`; `helper/rootchan.go:23-76`; `batman-slot:544-556` | no OTA is written or armed unless the helper is serving and the verdict is `valid` |
| Arm-time mesh record `ota-armed.mesh` | `batman-autocommit:478-500`; `batman-slot:995-1003` | decides whether the trial needs neighbours |
| Identity is never generated, or moved into R, on a trial slot | `helper/identity.go:76-78`, `:103-106` | first identity creation cannot happen on a trial boot |
| p6 `prov-state` is never created by the helper | `helper/provstate.go:47-53`; autocommit's rule for "no prov-state" `batman-autocommit:486-500` | fields 4 / 6 may be absent on a #255 image |

## §2.5 Burning

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.5a | `se-burn` refuses without `/etc/batman-dev-open` | replaced | `devOpen()` returns false on any image that has `batconverge` in `/rom` or `/etc`, marker or not (`helper/main.go:203-219`); bench access on #255 is the bench rom (`BATMAN_BENCH_TRUST=T`, `batman-slot:531`) | the marker is not honoured on the image this design targets |
| 2.5b | `se-burn cert` only "when there is no identity cache" | moved | the cache now has two places: overlay `/etc/batman-prov/identity` (`provstore/provstore.go:342`) and `p5:/v2/identity/` | which place is meant |
| 2.5c | `cmd/se-sign` on the developer PC; chip-image `provhelper qr` answers "unsupported" | holds (not built) | `cmd/se-sign` absent; `secert/secert.go` (build and parse the certificate) present; `qr` exists at `helper/main.go:283-297`, now allowed only on verdict `f1`, and reads `claim.secret` from the overlay | `qr`'s precondition changed |
| 2.5d | Refuse on a trial boot; refuse while the daemon holds the lock | holds (not built) | `realSys.IsTrial` `helper/main.go:146`; chip flock `se608/i2c_linux.go:32` | nothing |

## §2.6 provd

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.6a | `buildNodeCert` reads `info.cert`, `info.ecdh_pub`, then `sign.static` and `sign.ecdh_proof` | holds | `provd/server.go:306-363`; helper side `node/readonly.go:143-148` (`info.cert` = `{1: cert, 2: sn}`, no third item yet), `node/node.go:347-368` | nothing |
| 2.6b | provd polls `info.boot_id` and re-signs `node_cert` when it changes | holds | `provd/server.go:443-450`; keepalive `:518` | nothing |
| 2.6c | `psks.get`, `peers/challenge` as today | holds | 2.4c, 2.1e | nothing |
| 2.6d | `id/prove` is new | holds (not built) | no `id/prove` in `provd/` or `node/` | nothing |

## §2.7 Who may touch the chip

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.7a | provd runs as its own uid | holds | `helper/main.go:44-45` (471); `feed/batman-prov/Makefile` `USERID:=provd=471:provd=471` | nothing |
| 2.7b | `batpower` refuses address 0x60 in code | holds (not built) | `feed/batman-provision/files/usr/bin/batpower:44-61`: address from config (default 0x40), no check for 0x60 | nothing |
| 2.7c | `/dev/i2c-1` 0600 by a rule shipped in the chip image; absent in tenant containers | unknown | no such rule in this repo; containers not checked | - |

## §2.8 Build, version, ship gate, shell

| # | Claim | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| 2.8a | `Makefile` passes the tag the way `prov_test` is passed | holds (not built) | `feed/batman-prov/Makefile:23-30` | nothing |
| 2.8b | `build-board.sh --wbox` and `lint-wbox.sh` exist to extend | unknown | `scripts/lint-wbox.sh` is in this repo. `build-board.sh` is in the firmware repo; a local checkout `~/firmware-2710` (branch `stack/255-pr2-bench`, a5b2019e, not its main) has `--wbox` and no `PROV_SE` | firmware main not checked |
| 2.8c | `--version` prints the backend; `/etc/batman-build` gets `BATMAN_PROV_BACKEND` | holds (not built) | `version()` prints the version and the `prov_test` marker only (`helper/main.go:405-420`) | nothing |
| 2.8d | OTA unchanged: a wrong-backend update always reverts in the trial, by `backend-mismatch`, by the file backend refusing `backend=se`, or by `identity-lost` on a pre-#255 image | replaced | `backend-mismatch` does not exist; the pre-#255 path went through `prov_ident_ok` / rc 13, both gone. Still true: `keystore.Load` refuses `backend != file` (`keystore/keystore.go:266`). (inferred) a file image that meets a set in R which is not the six files gets a non-`ErrNotExist` error from `ReadFileIdentity` (`rstore/fileid.go:36-41`) -> "R's set is unusable: not replaced" (`helper/identity.go:67-68`) -> no overlay identity on the new slot -> `select {}` -> no `provd-stable` -> revert | the three cases have to be re-derived on R; the OTA is now also behind the ota-gate and the floor |
| 2.8e | Shell: `prov-lock.sh` `PROV_IDFILES` + `prov_ident_ok`; `batman-config-save` `--prov-identity` / `--prov-get` (`:229, 521-536`); `96-batman-config-migrate` copy (`:158-163`) become backend-dependent | replaced | `batman-config-save` and `96-batman-config-migrate` deleted (17bf5389); `prov_ident_ok` has no caller in `feed/` (`prov-lock.sh` is still installed, `feed/batman-provision/Makefile:116`, and copied into the upgrade ramfs, `platform-ab.sh:42`) | the list to make backend-dependent is `identityFiles` (`helper/identity.go:16`) and `keystore.Files` |
| 2.8f | Image contents `kmod-i2c-bcm2835`, `kmod-i2c-dev`, `dtparam=i2c_arm=on` | unknown | nothing about them in this repo outside docs; firmware repo main not checked | - |
| 2.8g | Ship gate: shipped binaries contain no se backend, fake chip, `se-lab` | holds | `cmd/deps_test.go:33-52` | no line in `.github/workflows/ci.yml` names `se608` or `deps_test`; whether a generic Go test step covers them was not traced |
| 2.8h | CI precedent for a step that is red on main (`ci.yml:172`); `dv-sbx` builds a `prov_test` helper | moved | prov_test step `.github/workflows/ci.yml:170-180`; a "red with that" note at `:319`; `scripts/dv-sbx.sh:70` | line numbers |

## §6 Ownership and contracts

| Resource / interface | Design says | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| Overlay identity cache | two writers in sequence: `96-batman-config-migrate` (S10), then the helper daemon (S89, `Generate`); read by `prov-lock.sh`, `batman-config-save`, scripts, command-line modes | replaced | one writer: the helper daemon in `ensureIdentity` under `helper.flock` (`helper/identity.go:40-44`, `:162-196`; lock wired at `helper/main.go:425`). Readers: `keystore.Load` (daemon `main.go:309`, `qr` `main.go:289`), `provclient` (1.14a), DV scripts | writer and reader lists |
| p5 identity | written once by `batman-config-save`; read by the helper and `96` | replaced | written once by the helper: `rstore.WriteFileIdentity` + `rstore.EnsureIdentity`, p5 mounted read-write under `helper.flock` (`helper/identity.go:143-158`); `node_id` also at the claim commit (`rwrite/rwrite.go:242-243`, `node/sl3.go:163`). Read at S11 by `checkIdentity` (`rstore/rstore.go:208`) | owner; and there are now two objects, the set and `node_id` |
| `provd-stable` | helper writes, autocommit reads | holds | 1.12 | nothing |
| `node_cert` | provd builds it from helper material | holds | 2.6a | nothing |
| `info.cert` item 3 `backend`: absent = file | helper -> provd | holds (not built) | `node/readonly.go:143-144` returns two items | nothing |
| `psks.get` error contract | helper -> provd | holds | 2.4c | nothing |
| Identity cache directory: "sha list mismatch -> the script FAILs" | helper -> scripts | replaced | the shell checkers are gone (2.8e); the check is `keystore.Load` (`keystore/keystore.go:251-265`) | reader |
| `BATMAN_PROV_BACKEND`: absent = file | firmware build -> preflight | holds (not built) | `scripts/dv-preflight.sh:32` reads only `BATMAN_VERSION` | nothing |
| `MAC` / `MACR` lines | `provclient` on the node <-> `provclient mac` on the host | holds (not built) | no `mac` op; `claim.secret` still read on the node (`tests/tools/provclient/main.go:546-552`) | nothing |

Resources that exist now on the paths the chip backend sits in and that the design's table does not name: RUNDIR
`verdict` / `converged` (written by S11 `converge.Boot`, changed by S89 `converge.SetVerdict`); `helper.flock`;
`p5:/v2/identity/node_id`; p6 `prov-state` field 3 (stage 2's witness, `helper/provstate.go:12-16`);
`helper-root.sock`.

## §7 Lifecycle ("today" column, and the mechanism named in the "after" column)

| Path | Design says | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| First boot | file image generates a file identity; chip image `Generate` writes the cache | replaced | 2.3-2. Conditions today: `factory-pending`, no `ResetPending`, not a trial | attach point and conditions |
| First boot, no usable chip | `generate-failed`, back-off retry | replaced | no such verdict; a failed generate = log + `select {}`, no retry (`helper/main.go:306-313`) | - |
| Boot, claimed | load and compare with the chip | moved | a comparison hook exists at S11: `rstore.Stage1(root, liveID)`; today `liveID` = `fileNodeID`, R's own `node_id` (`helper/converge.go:253-260`, used at `:274-278`) | S11 runs as a command-line child, before the daemon |
| Helper restart / crash loop | reads the chip only; `node_cert` unchanged | holds | provd re-signs `node_cert` on a new helper `boot_id` (`provd/server.go:443-450`), as at the baseline; `ensureIdentity` reruns at each start and leaves an equal overlay alone (`helper/identity.go:181-183`) | nothing |
| provd / bluetoothd restart | as today | unknown | not re-checked | - |
| Trial: chip fails at boot / after serving / recovers | revert / revert / commit | holds | 2.4a, 2.4g, plus the trial table | the verdict gates |
| OTA chip image -> chip image | cache moved by `96-batman-config-migrate` | replaced | the new slot's overlay is filled from R by `ensureIdentity` -> `toOverlay` at helper start (`helper/identity.go:64-66`) | mechanism |
| Rollback to the previous chip image | same chip, same identity | holds | R and the identity source are shared by both slots (`converge/child.go:40`); the floor gate applies (`batman-slot:1020-1024`) | nothing |
| App pushes the other backend | reverts in the trial | replaced | 2.8d | - |
| OTA file image -> chip image | `backend-mismatch` freeze -> revert | replaced | 2.3-1 | - |
| Chip node sysupgraded to a file image | post-#255: file backend refuses `backend=se`; pre-#255: `prov_ident_ok` -> rc 13 -> `identity-lost` | replaced | 2.8d | - |
| Card re-flashed to a file image | p5 wiped -> rc 7 -> software identity | replaced | new card = factory HEAD (`scripts/r-factory-head.sh`) -> `factory-pending` -> generate (`helper/identity.go:72-98`); same outcome (inferred) | rc name |
| `Generate` cut by power | temp directory + rename; next boot rc 7 | moved | `keystore.Generate` `.tmp` + rename (`keystore/keystore.go:173-235`); R side `.file.tmp` -> `file` (`rstore/fileid.go:73-90`), `node_id` afterwards (`rstore/identity.go:14-38`); a set without `node_id` is accepted at the next start (`helper/identity.go:65-66`, `:178`) | the steps and their order |
| First save to p5 cut by power | "today's program" | replaced | same as the row above; the saver is `rstore`, not `batman-config-save` | - |
| `sysupgrade -n` | overlay empty, p5 kept -> rc 0 restore | replaced | the overlay copy is rewritten from R at every helper start | - |
| p5 unreadable at boot (rc 1 / 8) | as today; compare the overlay cache with the chip | replaced | `mountRO` fails -> a loadable overlay copy serves, nothing is written (`helper/identity.go:49-56`); the verdict (`f5 unreadable`) refuses state changes (`node/node.go:246-253`) | - |
| Power cut during a claim | "record transaction" | replaced | the claim is one R commit followed by a reboot (`node/sl3.go:147-203`, `rwrite`) | - |
| Re-flash card (chip image), swap HAT, change certificate, convert a file node, burn interrupted, I2C driver, no `/dev/i2c-1`, Pi 3 | new behaviour only | unknown | nothing existing to check, except the freeze name (2.3-3d) | - |

## §9 PR plan

| Item | Design says | Status | Current evidence | What the design must change |
|---|---|---|---|---|
| PR 1 (#379) | done, merge after the v1.6 tag | holds | on main: `keystore/identity.go`, `node/node.go:100`, `node/identity_test.go` (a stub backend plugged into the node) | "not merged" is stale |
| H0 | host answers the claim challenge; the four `SIGN` loops get a `MAC` branch; preflight reads the backend | holds (not built) | 1.14a-d; no `MAC` branch in any loop | nothing |
| PR D1 / D2 | `se608`, fake chip, `se-lab`, certificate build + size check, ship-list check | holds | `se608/`, `se608/fakechip/`, `se608/lab/`, `cmd/se-lab/`, `secert/`, `cmd/deps_test.go` | nothing |
| H1: shell and CI tests to extend | `tests/prov-p1/cfgsave-identity-freeze.sh`, `cfgsave-provget-rc10.sh`, `cfgsave-frozen-nomount.sh`, `sbx/cases/cfgsave.sh`, `sbx/cases/helper.sh`, `prov-lock-init.sh`, `tests/wbox/96-noprov.patch`, `96-norestore.patch` | replaced | all absent except `tests/prov-p1/prov-lock-init.sh`, whose subject (the `batman-prov-lock` init) was deleted in 07d0551f; CI runs it only if that init exists (`.github/workflows/ci.yml:201`). `tests/prov-p1/sbx/cases/` holds only `armmesh.sh`, `escape.sh`; `tests/wbox/` has no `96-*` patch | the list of tests to extend |
| H1: DV unit table | units `prov-provd-254`, `prov-provd-wbox-254`, `prov-overlay-wipe-254`, `fresh-254`, `chain1-254`, `prov-bench-s0-254`, `prov-chain0-254`, `prov-sec-254`, `prov-p1-254`, `prov-claim-254`, `prov-p2-254`, `prov-downgrade-254`, `prov-legacy-upgrade-254`, `negctl-old-slot` | unknown | the script files exist (`scripts/dv/*.sh`, `scripts/node/prov-p1-254.sh`, `scripts/node/prov-p2-254.sh`, `scripts/negctl-old-slot-254.sh`). Many still call `batman-config-save --prov-get` (for example `scripts/dv/prov-claim-254.sh:33`, `scripts/node/prov-p1-254.sh:33`) or expect `prov_files=7` (`scripts/dv/chain1-254.sh:203`); the image no longer ships that program | whether each unit runs on a #255 image was not determined; the table's "reads what" column describes the v1 layout |
| H1: `prov-provd-254` cannot run on a PR 2 chip node because provd still calls `sign.static` (`server.go:337, 531`) | - | holds | `provd/server.go:337` | the second line number was not located |
| PR 2 | chip backend, boot, failure handling, burn mode, §2.8 | replaced | the boot and shell parts: §2.3, 2.8e | the boot part attaches to `ensureIdentity` + `Stage1`'s `liveID`; no shell part is left |
| H2 / PR 3 | vectors and tools | holds | `tests/vectors/219-protocol/gen.py`, `verify.py`, `ci-check.sh`; `tests/tools/peer/`; `app/tools/synth-joinreq`; `app/tools/check-field-build.sh`; `docs/design/219-protocol.cddl` | nothing |

## Hooks for a second backend already in the state-layout code

- `rstore.Stage1(root, liveID func() (string, error))`, comment "liveID returns the node's live identity (chip or
  file identity)" (`rstore/rstore.go:96-98`). A failing `liveID` gives `f5 identity-lost`; a different id gives
  `f5 identity` (`rstore/rstore.go:216-221`). A test case named "chip did not answer" expects `identity-lost`
  (`rstore/rstore_test.go:163`).
- `fileNodeID`, comment "a chip node compares with the chip once the chip backend ships, #255 chip PR"
  (`helper/converge.go:253-260`).
- R's file identity lives in a directory named for the backend: `/v2/identity/file/` (`rstore/fileid.go:12-18`).
- `keystore.Identity`, and `node/identity_test.go:12-32` (the node works with a backend that is not the file one).
- `keystore.Load` refuses `backend != "file"` (`keystore/keystore.go:266-267`).
- `docs/design/255-sl7-slots.md:369` lists "identity-lost under a chip identity" as not tested in that release.
- Nothing else: no `backend`, `chip`, `608` or `prov_se` in `converge/`, `rwrite/`, `stage2/`, `ckeys/`,
  `health/`, `release/`, or in the shell under `feed/batman-provision/`.

## Design steps that no longer have anything to attach to

1. §2.3 item 1: the `identSum` check inside `boot.Run`, and the verdict `unknown(backend-mismatch)`.
2. §2.3 item 2: `Env.Generate` on rc 7 / 9, the verdict `generate-failed`, the `--boot` rule, `copyDir`.
3. §2.3 item 3: "re-run the whole `boot.Run` + load", replacing `n.Verdict` and `BootFinish`'s value; `prov-state`
   "written only when changed"; the freeze name `unknown(identity-mismatch)`.
4. §2.3: "other p5 return codes behave as today (rc 0, rc 13)".
5. §2.4: the boot-time finish of a wireless change (`transientCheck`, `.txn`), and the callers `finishWantsRadio`
   and "the finish path" of `decryptSecrets`.
6. §2.5: the `/etc/batman-dev-open` precondition of `se-burn` (not honoured on a #255 image).
7. §2.8 shell row and P3: `batman-config-save --prov-identity` / `--prov-get`, `96-batman-config-migrate`'s copy,
   and any live use of `prov_ident_ok`.
8. §2.8 OTA row and §7: two of the three "wrong backend reverts" arguments (`backend-mismatch`; `prov_ident_ok` ->
   rc 13 -> `identity-lost`).
9. §6: `96-batman-config-migrate` as first writer of the overlay cache; `batman-config-save` as the writer of the
   p5 identity; `prov-lock.sh` and `batman-config-save` as readers.
10. §7: "cache moved by `96-batman-config-migrate`", "rc 0 restore" after `sysupgrade -n`, "rc 1 / 8", "rc 7 after
    a cut `Generate`", "first save is today's program".
11. §4.2 (used by §9 H1): the tests `cfgsave-identity-freeze.sh`, `cfgsave-provget-rc10.sh`,
    `cfgsave-frozen-nomount.sh`, `sbx/cases/cfgsave.sh`, `sbx/cases/helper.sh`, `96-noprov.patch`,
    `96-norestore.patch`; and the trial test that sends `claim.verify` to reach the chip.

## Could not determine

1. Whether the v1-era DV units in the §4.2 table still run on a #255 image (they call `batman-config-save`, which
   is no longer shipped). Looked at: the scripts and `scripts/daily-validation.sh`; nothing was run.
2. Firmware repo main: `build-board.sh`, `distroconfig.txt`, I2C kmods and `dtparam`. Only a local checkout on
   branch `stack/255-pr2-bench` was looked at.
3. Whether `claim.verify` was already refused on a trial slot at 4eba26d (it is today).
4. Whether CI runs `cmd/deps_test.go` and the `se608` tests (no step names them; the generic Go steps were not
   traced).
5. Real permissions of `/dev/i2c-1`, and its absence inside tenant containers (needs a node; none was touched).
6. App side beyond the cited lines (`nodecert.rs`, `claimflow.rs`, `replayflow.rs`, `approve.rs`): only the
   existence of the functions and lines was checked, not behaviour. §3, §4, §5, §8 were read but not reconciled
   row by row.
7. `provd/server.go:531` (second reference in the H1 table), and the killpoint list in `seam/points.go` (it still
   names the v1 points `Txn1`-`Txn5`, `ClaimAfterPersist`, `ClaimBeforeShadow`; whether any R path still fires
   them was not traced).
8. The login baseline numbers in §1 (a document), and provd / bluetoothd restart behaviour (§7).
