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
  - Release roots and signing keys: the sha256 of the 65-byte P-256 point. `release-sign.sh k-setup` shows a K's
    fingerprint as 16 groups of 4 hex digits (all 64 digits), the form written on paper and compared at the root.
  - Boot keys: the sha256 of the DER SubjectPublicKeyInfo.

## Keys

| key | signs | private part | public part | fingerprint |
|---|---|---|---|---|
| dev boot key | every CI `boot.img` (RSA; format and signing step exercised from day one; trusted by nothing) | published on purpose in the firmware repository | `firmware:boot-dev-key/dev-boot-key.pub` `Batman:scripts/dev-boot-key.fpr` (Batman's copy is the deny list) | cd602375c21854ba79693c6645d0ca5019312e7eaef5eb2569c596dee20f545c |
| production boot key | release `boot.img` once nodes verify it (#115, v2.3) | — | not yet | — |
| T | endorsements E of test builds (`batman/relkey`); trusted only by bench builds (`BATMAN_BENCH_TRUST=T`) | derived from a public name (`tests/keys/README.md`): anyone can sign with it | `Batman:tests/keys/T.pub` `Batman:feed/batman-prov/src/release/testdata/T.pub` | 724e8967c605ff5340b85550d7cd5770aeaea359944a7ec26b33256d6dcd9a5a |
| K_test | release objects S under T (`batman/release`); `release-sign.sh --signer test` | derived from a public name | `Batman:tests/keys/K_test.pub` | 74c4b5ad7a6b8831a12af05d4c7fb9b6e2471d7ce36fdcf066a522e9003fd6fd |
| other | nothing trusted: the un-endorsed key of the negative test objects | derived from a public name | `Batman:feed/batman-prov/src/release/testdata/other.pub` | aed86e89238516ca07bd83640bb7eb941aef593e7452db113ab4e949b94b2bf7 |
| drill root | the drill's endorsement of the drill K; trusted by the drill `rel` images only; retired with the drill | made by `scripts/drill-root.py new` in the signing account, stored encrypted with a passphrase (§ drill below) | not yet | — |
| drill K | release objects S of the drill, under the drill root | generated inside the YubiKey (PIV slot 9c), on the owner's signing computer | not yet | — |
| R | endorsements E of production signing keys; trusted by every production `rel` image | made offline; never on a networked computer | not yet | — |
| E | not a key: R's (or the drill root's) signature over K, given to `release-sign.sh --endorsement`; public | — | none (travels with each release's records) | — |
| K | production release objects S | generated inside the YubiKey (PIV slot 9c), on the owner's signing computer; never leaves it | not yet | — |
| organisation root CA | not a release key: the organisation's certificate authority, listed so nobody mistakes it for one | the owner's private records | none (not part of the release chain) | — |

When a key comes to exist:
- **R and the drill root.** The image root's fingerprint goes into `scripts/release-root.fpr`, the pin that the card tools and the release-key gate check. It also goes into `scripts/release-sign.params` as `root <fpr> prod|drill`. The check above judges these two rows by that params line, not by the file: while the drill runs, `scripts/release-root.fpr` holds the drill root and R is still "not yet"; after the drill the drill root's row says "retired".
- **K.** Its fingerprint goes into the params as `release-k <fpr> prod`.
- **Production boot key.** It goes into the params as `boot-key prod <fpr>`.

All of these change by a PR to Batman main, and this table changes in the same PR.

## How K is made

K is made by the signing tool itself, on a YubiKey whose PIV application is in its factory state:

1. Turn the key's OTP interface off and lock its configuration first (any computer with `ykman`):

   ```sh
   ykman config usb --disable OTP
   ykman config set-lock-code
   ```

   Keep the lock code with the owner's private records. The OTP interface types into whatever has the focus; with
   it off and locked, the key cannot act as a keyboard.
2. Run k-setup with the key not yet inserted; it asks for it:

   ```sh
   scripts/release-sign.sh k-setup --batman <Batman clone> --out <existing directory> --drill
   ```

   It checks that the running tool is the clone's checked-out commit (clean, on `origin/main`), then, over one
   exclusive connection to the card: the key is in its factory state and its attestation certificate (F9) chains
   to Yubico; it replaces the management key, the PIN and the PUK (typed on the terminal, never shown or stored),
   generates K in slot 9c (P-256, PIN and touch required for every signature, never exportable), and verifies the
   attestation of K against the pinned Yubico certificates. Only then it writes `k-setup-<fingerprint>/` (`k.pub`,
   `attestation.pem`, `record.json`) and prints the fingerprint as 16 groups of 4 hex digits.
3. Write the 16 groups on paper. `k-setup --show <folder>` prints them again; `k-setup --check --expect <64 hex>
   <folder>` repeats the attestation check without the card. Both run without the tool check (R0) and on the same
   computer and files as k-setup itself: they are a convenience, not an independent check. The independent check
   is the one on the root's computer (#514), which is not in this release.
4. Take the key and the paper to the root's computer. The root (R, or the drill root for the drill) endorses K only
   when the attestation it reads from the key gives the fingerprint on the paper; that gives E.

Every signature needs the PIN and a touch. K is never exported; a lost or replaced YubiKey means a new K and a new E.
The tool signs through its own PC/SC client (`scripts/lib/pivcard.py`): it checks that slot 9c holds the K that E
endorses before it asks for the PIN.

**This release.** Only `k-setup --drill` and `--signer piv --drill` are accepted. The production K, and signing with
it, come with the dedicated signing host (#115); until then both refuse without `--drill`.

**The drill.** The drill K is made by `k-setup --drill` as above. The drill root is made and used by
`scripts/drill-root.py`, run through the wrapper in the signing account:

```sh
scripts/release-sign.sh drill-root new --out <new folder>
scripts/release-sign.sh drill-root endorse --root <that folder> --expect <the 64 hex digits on the paper> \
    --card-serial-tail <the last 3 digits of the YubiKey's serial> --out <E file>
scripts/release-sign.sh drill-root show --root <that folder>
```

`new` asks for a passphrase twice on the terminal (at least 20 characters; use a randomly generated one, for example
six diceware words) and writes the drill root's private key encrypted with it (PKCS#8, mode 0600, in a 0700 folder)
next to its public point. `endorse` asks for the passphrase once. It checks that the tool is its clone's commit on
`origin/main` and that the params list no production root. It reads the YubiKey without its PIN: the attestation of
slot 9c must chain to the pinned Yubico certificates with PIN and touch always, belong to the card with that serial,
and be a key generated on the card. The key's fingerprint must equal the paper. Only then it writes E (serial 1) and
checks it back against the node's rules. `show` prints the lines for `scripts/release-root.fpr` and the firmware's
`keys/release-root.pub`. Drill `rel` images trust the drill root and are built by the real `release-build.yml`. Drill
signing uses `release-sign.sh --signer piv --drill`, with the records on the `drill` branch.

**The end of the drill** (also when R arrives, with R's values in place of the removed ones):
1. A Batman PR removes the `root <fpr> drill` and `dev-allowed-root` lines from the params and removes (or replaces
   with R's) `scripts/release-root.fpr`; this table's drill root row becomes "retired".
2. A firmware PR removes (or replaces with R's) `keys/release-root.pub` and `keys/release-min-serial`.
3. Every bench node is flashed again with a bench (T) image; its version is recorded.
4. The drill root's folder and the E file are deleted in the signing account, and the drill YubiKey's PIV
   application is reset.
5. The check, read-only: `scripts/release-sign.sh drill-root end-check --batman <Batman clone> --fw <firmware clone>
   --fpr <the drill root's fingerprint> --node-root <file> …`, where each file is a bench node's
   `/usr/share/batman/release-root.pub`, fetched by hand. It passes only when nothing above still names the drill
   root and every node holds T. Run it once during the drill as well: it must fail then.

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
- The tool finds `gh` only in `$HOME/.batman-release/bin` (a link made when the signing computer is set up) and the system directories; it audits where the link points. It reaches the YubiKey over PC/SC itself; it never runs `yubico-piv-tool`.
- Before Python starts, the wrapper checks that nothing it depends on is writable by anyone but root, the signing user, or a group listed in `$HOME/.batman-release/writers`.
- gh's token is a fine-grained token limited to public repositories: before gh handles anything, the tool checks that it is one (`github_pat_…`) and that it sees no private repository; otherwise it refuses.
