# #405 card OTS images: prior-art survey (raw)

Date: 2026-12-18. Read-only web research. Legend: ✅ read in a primary source (official docs, source, spec, upstream issue); ⚠️ secondary, partial, or not confirmed. Quotes are at most one short phrase per source.

---

## 1. Preloading container images into a device image

### balena-cli `balena preload` (balena)
- ✅ Downloads a fleet release and writes it into a downloaded balenaOS `.img` on the PC; the device then boots without pulling it. Docs recommend combining it with release pinning (`--pin-device-to-release`), otherwise the device may pull a newer release right away. Options: `--commit`, `--splash-image`, `--add-certificate`, `--dont-check-arch`. https://docs.balena.io/reference/balena-cli/latest/ (section `preload`)
- ✅ Storage: the preload script targets the **data partition** (`resin-data`), **grows it** (`part.resize()`, then `resize2fs` / btrfs resize), starts a `dockerd` whose data root is on that partition, and writes `apps.json` onto it. So the images go in as Docker's own image store, not as tar files. Source: https://github.com/balena-io-modules/balena-preload/blob/master/src/preload.py (functions `preload()`, `start_dockerd_and_wait_for_stdin()`, `write_apps_json()`).
- ✅ Verification: the script **checks no digests and no signatures**. It lists images only by repository and tag. Integrity is whatever the Docker pull gave it (registry digests over TLS). Same source.
- ✅ The standalone balena-preload is deprecated in favour of balena-cli. Source: the repo README.
- First boot: ⚠️ the supervisor reads `apps.json` and starts the preloaded release without downloading it (inferred from the docs' "no download needed" plus `apps.json`; supervisor source not read).

### Toradex Torizon (TorizonCore Builder)
- ✅ The `bundle` command makes a tarball "containing all the containers" plus a modified Compose file. `build` or `combine` puts it into the OS image so the device starts the containers on first boot without pulling. https://developer.toradex.com/torizon/os-customization/use-cases/pre-provisioning-docker-containers-onto-a-torizoncore-image/
- ✅ The page warns that if the Compose file uses tags, containers may not start after an offline update. Its fix is a **canonicalized** Compose file, with images referenced by digest. Same page.
- ⚠️ `platform push --canonicalize` rewrites the Compose file to digests (`*.lock.yml`). In the Torizon Cloud update path the lock file is part of signed (Uptane/TUF) metadata. Source: Toradex docs and community threads (https://developer.toradex.com/torizon/torizon-platform/torizon-updates/signing-and-pushing-torizoncore-packages-to-torizon-ota , https://community.toradex.com/t/canonical-docker-compose-files-and-resolve-image-digests-option/30240). The format inside the bundle (docker-storage tar or `docker save`) was not confirmed.
- Verification at preload time: ✅ the page describes none beyond digest references.

### Mender
- ✅ The classic Docker Update Module artifact carries **no payload**, only image names in metadata, so the device pulls them. Not suited to offline use. https://hub.mender.io/t/docker/324
- ✅ The newer docker-compose Update Module "packages container images directly inside the Mender Artifact" and works in standalone (offline) mode. https://mender.io/blog/whats-new-in-mender-new-update-modules-for-container-updates
- ⚠️ Integrity comes from Mender Artifact checksums and an optional artifact signature (general Mender behaviour; not re-read for this module). Mender documents no preload-at-flash path for containers; the community workaround is `docker save` → artifact → `docker load` in a custom module (https://hub.mender.io/t/deploying-offline-docker-images-on-devices-within-private-networks/5084).

### FoundriesFactory (LmP), found during the search
- ✅ `assemble-system-image` preloads apps into the `.wic.gz`. They sit under `/var/sota/reset-apps/apps` (restorable apps) or `/var/sota/compose-apps/<app>`. A `compose-apps-early-start` systemd service starts them before the device registers. The docs warn that preloading makes the image much larger. https://docs.foundries.io/95/user-guide/containers-and-docker/container-preloading.html
- ⚠️ Apps are selected per TUF Target (`APP_SHORTLIST`), so the preloaded set is tied to signed TUF metadata. The page does not describe the TUF check itself.

### Yocto / meta-virtualization and related layers
- ✅ savoirfairelinux/meta-embedded-containers has three recipes. `container-image` puts a filled Docker store (`/var/lib/docker`) into the **rootfs**. `container-archive` saves image archives in the rootfs. `container-multiple-archives` adds docker-compose start at boot. The README describes no verification and no digest pinning, and says the layer "is not actively maintained" (dunfell). https://github.com/savoirfairelinux/meta-embedded-containers
- ⚠️ meta-virtualization has no documented single `CONTAINER_IMAGE` preload variable (not found). Related: `container-import` (meta-container-deploy) imports preloaded tars into Podman storage at first boot, and meta-arm-autonomy `import-docker-image` imports one tar at boot. Mailing list: https://docs.yoctoproject.org/pipermail/meta-virtualization/2019-July/004301.html , recipe index https://layers.openembedded.org/layerindex/recipe/476519 . Not read in source.
- ⚠️ Digi's DEY docs warn that the rootfs grows and the partition table may need changing. https://docs.digi.com/resources/documentation/digidocs/embedded/dey/5.0/cc6/yocto-containers-docker_r.html

### Ubuntu Core / snapd seeding
- ✅ The model assertion "drives image creation", and the seed holds the snaps plus assertions it names. It allows "first boot verification of the system seed" before installation. https://documentation.ubuntu.com/core/reference/assertions/model/
- ✅ Each seeded snap has a `snap-revision` assertion carrying `snap-sha3-384` and `snap-size`, signed by the store, indexed by the blob digest. https://documentation.ubuntu.com/core/reference/assertions/snap-revision/
- ✅ On classic systems the seed is `/var/lib/snapd/seed/{snaps,assertions,seed.yaml}`, and snaps without assertions must be flagged `unasserted: true` (snapd test suite: https://sources.debian.org/src/snapd/2.72-1/tests/main/classic-firstboot/task.yaml).
- ⚠️ snapd checks the digest of each blob against its signed assertion **on the device at first boot** (the seed is verified, then installed). Inferred from the model page plus the assertion fields; the snapd seeding code was not read. This is the only surveyed system that verifies preloaded payloads end-to-end against signed metadata **on the device**.

### Raspberry Pi tools (rpi-image-gen, pi-gen)
- ⚠️ No built-in container preload found. rpi-image-gen has hook scripts that could do it. https://github.com/raspberrypi/rpi-image-gen

---

## 2. Pinning Python dependencies with hashes

- ✅ pip hash-checking mode turns on globally once any requirement has `--hash`, or with `--require-hashes`. All requirements must then be pinned (`==`) and hashed, dependencies included. https://pip.pypa.io/en/stable/topics/secure-installs/
- ✅ **VCS URLs are refused**: hash-checking "prevents the combination of hashed requirements with local directories or VCS URLs". So `pip install git+https://...@sha` cannot be combined with `--require-hashes`. Same page.
- ✅ That page also says pip ≥ 26.2 has `--no-require-hashes`, under which hashes are checked only where given. Do not use it: it would quietly accept unhashed lines.
- ✅ `pip download` and `pip wheel` work in hash-checking mode. Locally built wheels from the cache are checked against the hashes of the original sdist (`origin.json`). For your own project, use `pip install --no-deps .`. Same page.
- ✅ The pip docs warn that packages using `setup_requires` have those downloaded by setuptools directly, outside pip's hash check. Same page.
- ✅ **Build dependencies are NOT hash-checked under build isolation.** pypa/pip#12942 (open): maintainers confirm pip has no way to give hashes for the requirements of the isolated build environment, and constraint files do not support hashes. A maintainer calls it "basically a standards issue at the core". The workaround is to install pinned, hashed build deps first and build with `--no-build-isolation`. https://github.com/pypa/pip/issues/12942
- ✅ With `--no-build-isolation` the user must install every build-time requirement and manage the build environment; pip will not. https://pip.pypa.io/en/latest/reference/build-system/
- ⚠️ A third-party write-up says pip's build-env installer passes `require_hashes=False`, with a TODO to extend hashing to build deps. Not checked in pip source. https://www.safeguard.sh/resources/blog/pip-require-hashes-hash-checking-mode-build-dependencies
- ✅ pip-tools: `pip-compile --generate-hashes` emits `--hash=sha256:` per pin. `--all-build-deps` pins build dependencies into a constraints file. Whether hashes are emitted for build deps is not stated, and constraints files cannot carry hashes for pip anyway (see #12942). https://pip-tools.pypa.io/en/latest/
- ⚠️ uv: build constraints (`--build-constraints`, `tool.uv.build-constraint-dependencies` since 0.6.2) pin build-dep versions. Hash support for build constraints and uv's handling of git deps (pinned by commit, no archive hash) were not confirmed in uv docs. https://docs.astral.sh/uv/concepts/resolution/ , https://github.com/astral-sh/uv/pull/7093
- Standard path, combining the confirmed parts above: (1) a separate pinned, hashed build venv (`poetry-core`, `poetry-dynamic-versioning`, ...) installed with `--require-hashes`; (2) `pip wheel --no-deps --no-build-isolation <git checkout at sha>` builds the OTS wheel; (3) record the wheel's sha256; (4) the final image installs from a requirements file where every line (OTS wheel included, as a local file with its own `--hash`) is hashed, using `--require-hashes --no-deps` or a full lock. ⚠️ poetry-dynamic-versioning reads git metadata (tags) at build time, so the checkout needs full tags or a fixed version override. Inferred, not tested.

## 3. Pinning Debian apt packages

- ✅ Debian trixie `sources.list(5)`: deb822 sources accept `Snapshot:` (`enable` default / `disable` / an ID). IDs are usually `YYYYMMDDTHHMMSSZ` timestamps. `apt --snapshot <ID>` selects an earlier archive state. The page says APT "does not perform any checks so far" on the ID format. https://manpages.debian.org/trixie/apt/sources.list.5.en.html
- ✅ reproducible-containers/repro-sources-list.sh rewrites the apt sources to snapshot.debian.org / snapshot.ubuntu.com, stamped by `SOURCE_DATE_EPOCH` or else by the mtime of the distro's sources file. Debian ≥ 12 uses `debian.sources`. https://github.com/reproducible-containers/repro-sources-list.sh
- ✅ Docker best practices: pinning the base image "to a specific digest" keeps it unchanged even if the tag is moved, at the cost of opting out of automatic security fixes. Use Dependabot (`package-ecosystem: docker`) to bump. Pinning apt versions (`pkg=1.3.*`) is presented as cache busting. https://docs.docker.com/build/building/best-practices/
- ✅ BuildKit reproducibility: `SOURCE_DATE_EPOCH` (build arg, BuildKit ≥ 0.11; `=context` uses the git commit time) sets the config, history and annotation timestamps. File timestamps inside layers need the exporter option `rewrite-timestamp=true` (≥ 0.13). Base image pinning can be enforced with `--source-policy-file` CONVERT rules to `@sha256:`. https://github.com/moby/buildkit/blob/master/docs/build-repro.md , https://docs.docker.com/build/ci/github-actions/reproducible-builds/
- ⚠️ Integrity of apt-from-snapshot still rests on the signed `InRelease`/`Release` → `Packages` → `.deb` sha256 chain. Old snapshots may need `Check-Valid-Until`-style relaxation on older apt. Not re-read.
- ⚠️ Whether the `python:3.13` default tag is now trixie-based (so apt ≥ 3.0 has `--snapshot`) depends on the digest chosen. Check the pinned digest's `/etc/os-release`.

## 4. Verifying provenance before use

- ✅ `gh attestation verify` flags (https://cli.github.com/manual/gh_attestation_verify):
  - `--owner` or `--repo` is required.
  - `--signer-workflow [host/]owner/repo/path/to/workflow` and `--signer-repo` / `--signer-digest` check the signing workflow.
  - `--source-ref` and `--source-digest` check the source ref and commit.
  - `--deny-self-hosted-runners` fails attestations made on self-hosted runners.
  - `--cert-identity` / `--cert-identity-regex` / `--cert-oidc-issuer` check the certificate SAN and issuer.
  - `--predicate-type` defaults to SLSA provenance v1.
  - `--bundle` takes a local JSON or JSONL bundle. `--custom-trusted-root` takes a `trusted_root.jsonl`. `--no-public-good` is available.
  - `--format json` outputs `[{attestation, verificationResult}]`, usable with `--jq`.
- ✅ Caveat from the manual: with `--bundle` the repo and owner are compared only to the names in the certificate. It "cannot detect" later renames. Same page.
- ✅ **Offline / air-gapped verification is supported.** Online: `gh attestation download <artifact> -R org/repo` gives a `.jsonl` bundle, and `gh attestation trusted-root > trusted_root.jsonl`. Offline: `gh attestation verify <artifact> -R ... --bundle <file> --custom-trusted-root trusted_root.jsonl`. The trusted root has no built-in expiry. Artifacts signed after it was made verify until Sigstore rotates keys ("a few times a year"). Revocation since the file was made cannot be detected. Regenerate the file when importing newly signed material. To catch renames, compare the repository ID in the certificate against the API. https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline
- ✅ Attestations give SLSA v1.0 **Build L2**. **L3** needs the build in a shared reusable workflow. They are "not a guarantee that an artifact is secure": consumers must define and enforce a policy. Public repos sign with the Sigstore Public Good instance and its public transparency log. Private repos use GitHub's Sigstore instance, which has no transparency log. https://docs.github.com/en/actions/concepts/security/artifact-attestations
- ✅ Attestations are available for public repos on all current plans. Private and internal repos need **GitHub Enterprise Cloud**. https://docs.github.com/actions/security-guides/using-artifact-attestations-to-establish-provenance-for-builds , https://github.com/actions/attest-build-provenance
- ✅ Workflow: `actions/attest@v4` with `subject-path` (any file, e.g. a `docker save` tar) needs permissions `id-token: write`, `attestations: write`, `contents: read`. For an SBOM, add `sbom-path`, generated e.g. by anchore sbom-action. Verify the SBOM with `--predicate-type https://spdx.dev/Document/v2.3` (CycloneDX also supported). https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations
- ✅ SLSA v1.0 verification: check the envelope signature against trusted roots, the subject digest against the artifact, the predicate type, and the builder ID against trusted builders. Then compare `buildType` and `externalParameters` with expectations. "Any unrecognized externalParameters SHOULD cause verification to fail." Recursive dependency checks are optional. https://slsa.dev/spec/v1.0/verifying-artifacts
- ✅ slsa-verifier is **archived**. It points to github.com/slsa-framework/verifier, and to `gh attestation verify` for GitHub artifact attestations. https://github.com/slsa-framework/slsa-verifier
- ⚠️ A `docker save` tar is not guaranteed byte-identical across saves or Docker versions (forum report of index.json/manifest.json drift after load/save: https://forums.docker.com/t/docker-save-creates-tarball-with-inconsistent-index-json-and-manifest-json-after-docker-load/150415). The attestation subject must be the exact tar file that is shipped, not a re-export.

## 5. Patents

No patent documents met during this search.

---

## Implications for the design (⚠️ inference)

> **Note (2026-12-19, design v3).** The bullets below are the inferences drawn for design v1, when a PC-side
> `gh attestation verify` was the card tool's gate. The owner chose structure ① on 2026-12-18: the image hashes go
> through a PR into the firmware (`payload-images/`), signed with `root.squashfs` by S, and the card tool compares
> offline against that list. Attestation is audit only; the bullets about the PC verify policy, offline bundles and
> repo visibility no longer describe the design. The pip, apt, digest and "attest the exact shipped tar" bullets still
> apply.

- **The structure is established.** Our "PC tool writes images into the data partition at flash time" matches balena preload (data partition, grown) and Foundries (`/var/sota/...`), not the Yocto rootfs-embedding style. The difference: balena loads into a dockerd store on the PC, while we carry tars that the device `docker load`s on first boot (Mender/Yocto `container-import` style). The design should state that choice and why (no dockerd on the Windows PC, A/B rootfs stays clean).
- **Close the gap the surveyed tools leave.** balena checks no digests at preload time. Only Ubuntu Core verifies seeds against signed metadata on the device. Our PC-side `gh attestation verify` covers the PC → card step. The design must also say what the device checks at first boot (at least the tar sha256 against a manifest written by the verified step), or record "device trusts the card" as an assumption in the threat model.
- **OTS cannot use `pip install git+...@sha` under `--require-hashes`** (pip refuses VCS URLs). Use two stages: a hashed, pinned build venv, then `pip wheel --no-build-isolation` from the pinned checkout, then install the hashed local wheel. Otherwise the build deps (poetry-core, poetry-dynamic-versioning) stay unhashed (pypa/pip#12942).
- **Do not use `--no-require-hashes`** (pip ≥ 26.2). Make the CI step fail if any line in the final requirements lacks a hash (negative control: drop one hash and confirm the build fails).
- **Pin apt with `Snapshot:` (trixie apt) or repro-sources-list.sh**, keyed to one recorded timestamp, plus a base image `@sha256`. Record both in the SBOM and in the attestation's external parameters so the PC policy can compare them.
- **Pin the verify policy, not only the repo.** The card tool should pass `--repo`, `--signer-workflow` (exact path, and ref if possible), `--source-ref refs/heads/main` or a tag, `--deny-self-hosted-runners` and `--predicate-type`. It should parse `--format json` and fail closed on empty or non-zero results.
- **Offline PC is feasible but needs a lifecycle.** Ship `bundle.jsonl` next to each tar plus a `trusted_root.jsonl`, refreshed when online. Document the staleness window (Sigstore key rotation a few times a year) and the rename blind spot (compare the repository ID).
- **Repo visibility decides the plan.** Private repos need GitHub Enterprise Cloud and have no public transparency log. Public repos on any current plan use the Public Good instance and Rekor. Decide this before designing.
- **Attest the exact shipped tar** (subject-path of the `docker save` output uploaded as the release asset), never a re-saved copy. postgis and rabbitmq are third-party pulls by digest, so the attestation then proves "our workflow fetched digest X", not that upstream built X. Say so in the threat model.
- **SLSA L2 vs L3.** For L3, move the build into a reusable workflow and have `--signer-workflow` point at it. Otherwise state that the design is L2.

## Round-3 redo (2026-12-19, stop rule): OS commit vs app health, and where the image set is bound

Redone after round 3 left design MAJORs on the same mechanism. ✅ primary source read; ⚠️ secondary or inference. No patent documents met.

**Is the OS update's commit coupled to app health?**
- Foundries (aktualizr-lite): only for apps the Target changes; OS-only update rolls back on deploy failure or 3 failed boots ✅ https://docs.foundries.io/96/reference-manual/ota/update-rollback.html
- Torizon: coupled only for synchronous OS+compose updates; OS-only updates look at boot signals (watchdog, boot-complete, greenboot) ✅ https://developer.toradex.com/torizon/how-to/torizon-updates/torizon-updates-technical-overview/
- balena: not coupled; rollback-health checks the engine and the VPN, not user containers ✅ https://docs.balena.io/reference/os/updates/rollbacks
- Mender: optional, integrator's state script (`ArtifactCommit_Enter`) ✅ https://docs.mender.io/artifact-creation/state-scripts
- Ubuntu Core: try-mode for kernel/base looks at boot success ⚠️ https://snapcraft.io/docs/ubuntu-core-boot-modes
- None uses "every app healthy" as the OS commit condition (⚠️ synthesis). Batman's autocommit does (`batman-autocommit:607-617`).

**Where the exact image set is bound**
- Foundries: CI pins compose apps by digest into targets.json (online key); production adds the owner's offline targets key (threshold 2) via `fioctl waves`; the offline signer trusts the CI Target ✅ https://docs.foundries.io/96/reference-manual/security/offline-keys.html ✅ https://docs.foundries.io/97/reference-manual/ota/production-targets.html
- Torizon: `platform push --canonicalize` writes a digest lock file, signed in TUF ⚠️
- Uptane: offline-signed image repo vs online director ⚠️ https://uptane.org/docs/2.1.0/standard/uptane-standard
- Ubuntu Core: validation sets (signed assertion pinning exact revisions) ⚠️ https://documentation.ubuntu.com/core/reference/assertions/validation-set/
- "Change the workflow, build, change it back": not handled by the OTA systems' signing steps; handled by verifying SLSA provenance (builder.id, source repo, workflow path/ref/commit, unknown externalParameters fail) ✅ https://slsa.dev/spec/v1.0/verifying-artifacts

## Round-4 additions (2026-12-19): target name fixed before the build; who decides the checked scope

Added for design v5 (round-4 findings A-M1 / B-MAJOR-1 and B-MAJOR-3). ⚠️ = from known specifications, not re-read in this round; to be re-read with the implementation PR. No patent documents met.

- **Name the target before building it.** TUF targets metadata lists target names (with hashes and lengths) that the repository commits to; a client rejects a target whose bytes differ from the listed ones, so one name maps to one set of bytes ⚠️ https://theupdateframework.github.io/specification/latest/ . Lockfiles (pip `--require-hashes`, npm `package-lock.json`) also fix the name and version first and resolve/verify afterwards ⚠️. v5: the set name `ots-<version>-s<k>` is written in the repo before dispatch; "one name, one set of bytes" is enforced at signing by scanning signed records, since the build is not reproducible.
- **The verifier, not the verified party, decides what is checked.** in-toto layouts (signed by the project owner) state `expected_materials` / `expected_products` for each step; the functionary producing the link metadata cannot widen or narrow them ⚠️ https://github.com/in-toto/docs/blob/master/in-toto-spec.md . SLSA verification likewise takes the expected builder and source from the verifier's own policy, not from the provenance ✅ https://slsa.dev/spec/v1.0/verifying-artifacts (read in round 3). v5: a floor constant in `release_sign.py` (owner's code); the in-repo list may only add paths.

## Round-5 additions (2026-12-19): consistency checked at build time; producing step isolated

Added for design v6 (owner decision 4 after round 5; round-5 finding B-MAJOR-2). ⚠️ = from known documentation, not re-read in this round; to be re-read with the implementation PR. No patent documents met.

- **Fail the build, not the device.** Torizon's `platform push --canonicalize` rewrites a compose file's tags to digests at publish time and fails when an image cannot be resolved ⚠️ https://developer.toradex.com/torizon/ ; Yocto/meta-virtualization container import fails the build when a referenced image is missing ⚠️. v6: the firmware build runs `ots-images-consistent.sh`; the tag set the firmware wants must equal the image set it carries, else the build stops. Comparing against what the field nodes hold needs the previous release and stays at signing (R11 step 10).
- **Isolate the step that produces attested outputs.** SLSA Build L3 requires that the provenance-generating build be isolated from user-defined steps ⚠️ https://slsa.dev/spec/v1.0/levels ; in-toto lets each step declare only its own materials ⚠️. v6: the build job runs floor code only; reader tests run in a separate job; the attest job downloads the build job's artifact by ID. The design claims L2, not L3 (no reusable workflow).

## Round-6 redo (2026-12-19, stop rule): scope by construction, not by enumeration

Redone because rounds 4-6 kept finding design MAJORs in "which inputs can influence the attested images", always through a path the enumerated scope missed. ⚠️ = from known documentation, not re-read in this round. No patent documents met.

- **in-toto**: a step's `materials` are what the functionary declares and records; verification compares the recorded materials with the layout's rules — the guarantee holds only if the step cannot read anything outside its materials ⚠️ https://github.com/in-toto/docs/blob/master/in-toto-spec.md .
- **SLSA Build L3 ("isolated") and hermetic builds**: the build cannot be influenced by other builds or by user-controlled steps, and (hermetic, beyond L3) all inputs are declared up front and nothing else is reachable ⚠️ https://slsa.dev/spec/v1.0/levels .
- **Practical form in GitHub Actions**: `actions/checkout` sparse checkout limits the working tree to listed paths (already used by Batman-P `cve-report.yml:23-30`); symlinks inside the listed paths must be refused, or they reach outside.
- Conclusion for v7 (owner decision 5): the producing job sees only the floor (sparse checkout, no symlinks/gitlinks), and every output of that job (tars, four list files, SBOMs) is attested and recorded.
