# Signing keys — which key signs what, and where

Batman #405 (signed boot and signed releases). This page lists every key and endorsement the release chain uses: what
each one signs, where its private part is used, and where its public part lives in a repository. How the private
parts are kept and backed up is not written here (custody stays in the owner's private records).

`tests/405/signing-keys-doc-405.py` checks this table against the repositories: every key has exactly one row, and
every fingerprint equals the file it names. A key that does not exist yet says "not yet"; when its file appears, the
check fails until this page is updated.

## The chain

- **Boot image.** `boot.img` is signed with a **boot key**: the development key now, and later a production key (#115). Nothing verifies it in v2.0 (level 2).
- **Release.** A node verifies a release manifest along the chain
  - image root (**R**; the **drill root** during the drill; **T** on bench builds)
  - → endorsement **E** (the root's signature over a signing key)
  - → release object **S**, signed by that key (**K**; the **drill K** in the drill; **K_test** with T).
- **Fingerprint formats.**
  - Release roots and signing keys: the sha256 of the 65-byte P-256 point.
  - Boot keys: the sha256 of the DER SubjectPublicKeyInfo.

## Keys

| key | signs | private part | public part | fingerprint |
|---|---|---|---|---|
| dev boot key | every CI `boot.img` (RSA; format and signing step exercised from day one; trusted by nothing) | published on purpose in the firmware repository | `firmware:boot-dev-key/dev-boot-key.pub` `Batman:scripts/dev-boot-key.fpr` (Batman's copy is the deny list) | cd602375c21854ba79693c6645d0ca5019312e7eaef5eb2569c596dee20f545c |
| production boot key | release `boot.img` once nodes verify it (#115, v2.3) | — | not yet | — |
| T | endorsements E of test builds (`batman/relkey`); trusted only by bench builds (`BATMAN_BENCH_TRUST=T`) | derived from a public name (`tests/keys/README.md`): anyone can sign with it | `Batman:tests/keys/T.pub` `Batman:feed/batman-prov/src/release/testdata/T.pub` | 724e8967c605ff5340b85550d7cd5770aeaea359944a7ec26b33256d6dcd9a5a |
| K_test | release objects S under T (`batman/release`); `release-sign.sh --signer test` | derived from a public name | `Batman:tests/keys/K_test.pub` | 74c4b5ad7a6b8831a12af05d4c7fb9b6e2471d7ce36fdcf066a522e9003fd6fd |
| other | nothing trusted: the un-endorsed key of the negative test objects | derived from a public name | `Batman:feed/batman-prov/src/release/testdata/other.pub` | aed86e89238516ca07bd83640bb7eb941aef593e7452db113ab4e949b94b2bf7 |
| drill root | the drill's endorsement of the drill K; trusted by the drill `rel` images only; retired with the drill | made offline for the drill (§ drill below) | not yet | — |
| drill K | release objects S of the drill, under the drill root | generated inside the YubiKey (PIV slot 9c), on the owner's signing computer | not yet | — |
| R | endorsements E of production signing keys; trusted by every production `rel` image | made offline; never on a networked computer | not yet | — |
| E | not a key: R's (or the drill root's) signature over K, given to `release-sign.sh --endorsement`; public | — | none (travels with each release's records) | — |
| K | production release objects S | generated inside the YubiKey (PIV slot 9c), on the owner's signing computer; never leaves it | not yet | — |
| organisation root CA | not a release key: the organisation's certificate authority, listed so nobody mistakes it for one | the owner's private records | none (not part of the release chain) | — |

When a key comes to exist:
- **R and the drill root.** The image root's fingerprint goes into `scripts/release-root.fpr`, the pin that the card tools and the release-key gate check. It also goes into `scripts/release-sign.params` as `root <fpr> prod|drill`.
- **K.** Its fingerprint goes into the params as `release-k <fpr> prod`.
- **Production boot key.** It goes into the params as `boot-key prod <fpr>`.

All of these change by a PR to Batman main, and this table changes in the same PR.

## How K is made

On the owner's signing computer, with the YubiKey inserted:

```sh
yubico-piv-tool -a generate -s 9c -A ECCP256 --pin-policy=always --touch-policy=always -o k.pub
```

Every signature needs the PIN and a touch. The root (R, or the drill root for the drill) then endorses the public
part, which gives E. K is never exported; a lost or replaced YubiKey means a new K and a new E.

**The drill.** The drill root is made offline. The drill K is made in slot 9c in the same way, and the drill root
endorses it. Drill `rel` images trust the drill root and are built by the real `release-build.yml`. Drill signing
uses `release-sign.sh --drill`, with the records on the `drill` branch.

When the real R exists:
- K is generated anew in slot 9c and R endorses it;
- the drill K and the drill root are retired, and their `root … drill` line leaves the params;
- once a `prod` root is listed, `--drill` is refused.

## Getting a release run onto the signing computer

Never through a browser:

```sh
scripts/release-sign.sh fetch --run <run id> --to <new directory>.noindex
```

The tool works in three steps:
1. It reads the run's metadata first. It must be a successful `release-build.yml` run of `winson3QQ/firmware` on `main`, started by `workflow_dispatch`; otherwise nothing is downloaded.
2. It downloads the `release-ekh-bcm2711` artifact with gh 2.63.1 or newer (CVE-2024-54132).
3. It accepts exactly the six files, each a regular file:
   - `payload.tar.gz`
   - `boot.img`
   - `boot.sig`
   - `root.squashfs`
   - `kernel.config`
   - `sbom.cdx.json`

## Before signing

- No other user session is logged in on the signing computer.
- `scripts/release-sign.sh` runs from the Batman clone at the pinned commit. It checks itself against that commit (R0).
- The tool finds `gh` and `yubico-piv-tool` only in `$HOME/.batman-release/bin` (links made when the signing computer is set up) and the system directories; it audits where each link points.
- Before Python starts, the wrapper checks that nothing it depends on is writable by anyone but root, the signing user, or a group listed in `$HOME/.batman-release/writers`.
