#!/usr/bin/env python3
"""release_sign.py — the owner's pre-signing checks and the release signature (#405 design
docs/design/405-signed-boot-design-v3.md §2.7; trace docs/design/405-trace.md §12 rows R1-R17). Run through
scripts/release-sign.sh on the owner's signing computer (Linux / WSL: needs git, unsquashfs, openssl, mtools, gh).

  release-sign.sh --run ID --attempt N --commit <firmware 40 hex> --fw <firmware clone> --batman <Batman clone>
                  --artifacts DIR --records <Batman-P clone> --endorsement E.cbor --boot-pubkey PEM [--boot-pubkey PEM]
                  --out DIR [--log FILE] [--params FILE] [--first-start <firmware 40 hex>] [--allow-eeprom-drop]
                  [--signer piv|test]

  DIR holds the five files of the release run, downloaded by the owner: payload.tar.gz boot.img boot.sig
  root.squashfs kernel.config. The clones are the owner's own, fetched by the owner (`git fetch`); nothing here
  fetches. Before signing the owner types `sign <version>` on stdin after reading the commit lists.
  rc 0 signed (out/manifest.cbor, the record written); rc 1 refused (the line names the row); rc 2 nothing to check
  (an input missing or unreadable) — never a signature.

Rows (each one function, run in order; any failure refuses):
  R1  the commit is the clone's origin/main; the list starts at the last signing (log = private record = previous S);
      the start is an ancestor; the owner confirms after reading the lists
  R2-R6 one and the same attestation per file carries: the commit (R2); main, release-build.yml as config and signer,
      workflow_dispatch (R3); a GitHub-hosted runner (R4); this run and attempt (R5); the file's sha256 (R6)
  R7  payload.tar.gz = exactly SHA256SUMS metadata boot.img boot.sig root.squashfs; SHA256SUMS names exactly the three,
      each hash matches; the members are the attested files
  R8  the Batman pin in the commit's feeds.conf.default is 40 hex and on the Batman clone's origin/main
  R9  the rootfs stamp: channel rel, not dirty / bench / wbox, commits = R1 and R8, version = metadata release
  R10 the version is past the last signed one and was never signed
  R11 the format gate (check-boot-img-405.sh from the commit) with the selected boot key; the release-key gate
      (check-release-key-gate.sh from the commit, pins from the feed commit); eeprom-verified only grows; the release
      workflows' writing (uses: pinned to 40 hex, no cache, no continue-on-error, nothing fetched by URL,
      workflow_dispatch only)
  R17 the boot key that verifies boot.sig is in the params file; a dev key only while the image root is the one the
      params allow it with, and never once a production key is listed
  R18 (#108) the SBOM, JSON only (scripts/lib/sbom_json.py, the same reader as sbom-record): its rootfs and boot.img
      hashes are the R6-verified root.squashfs and boot.img, its version is R9's, exactly one image_sbom.py tool
      at the R8 pin; the bytes are read once (at most 16 MB) and record() keeps those bytes
Then: S is signed (key 8 = the #405 constant, key 9 = boot.img + boot.sig), verified against E and the image root,
written with E as out/manifest.cbor, recorded in the private records, then appended to the signing log.
"""
import argparse
import datetime
import hashlib
import io
import json
import os
import pathlib
import re
import subprocess
import sys
import tarfile
import tempfile

import sbom_json

try:  # the signing path needs these; --lint-workflows (the firmware CI) does not
    import cbor2
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import ec
    from cryptography.hazmat.primitives.asymmetric.utils import decode_dss_signature, encode_dss_signature
except ImportError as _x:  # noqa: F841
    cbor2 = None

FW_REPO = "winson3QQ/firmware"
RELEASE_WF = ".github/workflows/release-build.yml"
WF_URI = "https://github.com/%s/%s@refs/heads/main" % (FW_REPO, RELEASE_WF)
SBOM = "sbom.cdx.json"  # #108
FILES = ("payload.tar.gz", "boot.img", "boot.sig", "root.squashfs", "kernel.config", SBOM)
MEMBERS = {"SHA256SUMS", "metadata", "boot.img", "boot.sig", "root.squashfs"}
SUMS_NAMES = {"boot.img", "boot.sig", "root.squashfs"}
BOARD = "ekh-bcm2711"
K8 = hashlib.sha256(b"boot_ramdisk=1\n").digest()
LABEL_RELKEY, LABEL_RELEASE = b"batman-relkey-v1", b"batman-release-v1"
CTYPE_RELKEY, CTYPE_RELEASE = "batman/relkey", "batman/release"
P256_N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551
H40 = re.compile(r"^[0-9a-f]{40}$")
REL_VER = re.compile(r"^(\d+)\.(\d+)\.(\d+)-rel\.(\d+)\+([0-9a-f]{7})\.fw([0-9a-f]{7})$")
LAYOUT_PATH = "feed/batman-provision/files/usr/share/batman/ab-layout"
DEFAULT_PARAMS = pathlib.Path(__file__).resolve().parents[1] / "release-sign.params"


class Refuse(Exception):
    pass


class Nothing(Exception):
    """An input is missing or unreadable: rc 2, never a signature."""


def refuse(row, msg):
    raise Refuse("%s: %s" % (row, msg))


def run(*a, cwd=None, env=None, check=True):
    p = subprocess.run(a, cwd=cwd, env=env, capture_output=True)
    if check and p.returncode != 0:
        raise Nothing("%s failed (rc %d): %s" % (a[0], p.returncode, p.stderr.decode(errors="replace").strip()[-400:]))
    return p


def git(d, *a, check=True):
    return run("git", "-C", str(d), *a, check=check)


def git_out(d, *a):
    return git(d, *a).stdout.decode().strip()


def is_ancestor(d, a, b):
    return git(d, "merge-base", "--is-ancestor", a, b, check=False).returncode == 0


def sha256f(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def rel_tuple(v):
    m = REL_VER.match(v)
    return tuple(int(x) for x in m.groups()[:4]) if m else None


# ---- COSE (the same encoding as 219-protocol / release.go) ----

def _det(o):
    if isinstance(o, dict):
        items = sorted(((cbor2.dumps(_det(k)), _det(k), _det(v)) for k, v in o.items()), key=lambda t: t[0])
        return {k: v for _, k, v in items}
    if isinstance(o, (list, tuple)):
        return [_det(x) for x in o]
    return o


def cb(o):
    return cbor2.dumps(_det(o))


def sig_structure(protected, label, payload):
    return cb(["Signature1", protected, label, payload])


def raw_rs(der):
    r, s = decode_dss_signature(der)
    if s > P256_N // 2:
        s = P256_N - s
    return r.to_bytes(32, "big") + s.to_bytes(32, "big")


def es256_verify(pub65, msg, sig):
    if len(sig) != 64:
        return False
    try:
        k = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub65)
        k.verify(encode_dss_signature(int.from_bytes(sig[:32], "big"), int.from_bytes(sig[32:], "big")), msg,
                 ec.ECDSA(hashes.SHA256()))
        return True
    except Exception:  # noqa: BLE001 — any failure is "does not verify"
        return False


def open_sign1(raw, ctype, label, pub65):
    t = cbor2.loads(raw)
    if not isinstance(t, cbor2.CBORTag) or t.tag != 18 or len(t.value) != 4:
        raise ValueError("not a COSE_Sign1")
    prot, _u, payload, sig = t.value
    if cbor2.loads(prot) != {1: -7, 3: ctype}:
        raise ValueError("protected header is not ES256 %s" % ctype)
    if not es256_verify(pub65, sig_structure(prot, label, payload), sig):
        raise ValueError("%s: signature does not verify" % ctype)
    return cbor2.loads(payload)


def open_manifest(raw, root65):
    """-> (E payload, S payload) verified along root -> K -> S."""
    m = cbor2.loads(raw)
    e_raw, s_raw = cbor2.loads(m[5])
    e = open_sign1(e_raw, CTYPE_RELKEY, LABEL_RELKEY, root65)
    return e, open_sign1(s_raw, CTYPE_RELEASE, LABEL_RELEASE, e[1])


# ---- signers ----

class TestSigner:
    """K_test of the harness (tests/tools/peer/netobj._vector_key): only for an image that trusts the test root T."""
    name = "test"

    def __init__(self):
        d = int.from_bytes(hashlib.sha256(b"batman-test-vector/release-key-K_test").digest(), "big") % (P256_N - 1) + 1
        self.k = ec.derive_private_key(d, ec.SECP256R1())

    def pub65(self):
        return self.k.public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)

    def sign(self, msg):
        return raw_rs(self.k.sign(msg, ec.ECDSA(hashes.SHA256())))


class PivSigner:
    """K in the YubiKey's PIV slot 9c (254-p3-impl.md §9). yubico-piv-tool asks for the PIN and the touch itself.
    ⚠️ not run on a real YubiKey yet (trace R12 / A13): the first owner run is its test."""
    name = "piv"

    def __init__(self, pub65):
        self._pub = pub65

    def pub65(self):
        return self._pub

    def sign(self, msg):
        with tempfile.TemporaryDirectory() as d:
            i, o = pathlib.Path(d) / "in", pathlib.Path(d) / "out"
            i.write_bytes(msg)
            p = subprocess.run(["yubico-piv-tool", "-a", "verify-pin", "-a", "sign", "-s", "9c", "-A", "ECCP256",
                                "-H", "SHA256", "-i", str(i), "-o", str(o)], stdin=sys.stdin)
            if p.returncode != 0:
                raise Refuse("R12: the YubiKey did not sign (rc %d)" % p.returncode)
            return raw_rs(o.read_bytes())


# ---- context ----

class Ctx:
    def __init__(self, a):
        self.a = a
        self.fw, self.bm, self.art = pathlib.Path(a.fw), pathlib.Path(a.batman), pathlib.Path(a.artifacts)
        self.records = pathlib.Path(a.records)
        self.log = pathlib.Path(a.log).expanduser()
        self.tmp = pathlib.Path(tempfile.mkdtemp(prefix="release-sign-"))
        for d in (self.fw, self.bm):
            if not (d / ".git").exists():
                raise Nothing("%s is not a git clone" % d)
        if not self.records.is_dir():
            raise Nothing("records dir %s missing" % self.records)
        self.sha = {}
        self.sbom = None  # the SBOM's bytes, read once; R6 checks their hash, R18 and record() use only these
        for f in FILES:
            p = self.art / f
            if not p.is_file() or p.is_symlink():
                raise Nothing("artifact %s missing (or not a regular file)" % p)
            if f == SBOM:
                with open(p, "rb") as fo:
                    raw = fo.read(sbom_json.MAX_BYTES + 1)
                if len(raw) <= sbom_json.MAX_BYTES:
                    self.sbom = raw
                    self.sha[f] = hashlib.sha256(raw).hexdigest()
                    continue
            self.sha[f] = sha256f(p)  # an SBOM over the limit is hashed for R6 and refused by R18
        if not H40.match(a.commit):
            refuse("R1", "--commit '%s' is not 40 hex" % a.commit)
        self.C = a.commit
        self.att = {}
        self.prev = None  # the last signed record (dict) or None for a first release
        self.start = None
        self.pin = None
        self.stamp = {}
        self.meta = {}
        self.version = None
        self.root65 = None
        self.boot_key = None
        self.boot_pub = None
        self.params = read_params(pathlib.Path(a.params) if a.params else DEFAULT_PARAMS)

    def file_at(self, repo, commit, path, name):
        p = git(repo, "show", "%s:%s" % (commit, path), check=False)
        if p.returncode != 0:
            raise Nothing("%s:%s not found in %s" % (commit[:12], path, repo))
        out = self.tmp / name
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_bytes(p.stdout)
        return out

    def rootfs_cat(self, path):
        p = run("unsquashfs", "-cat", str(self.art / "root.squashfs"), path, check=False)
        if p.returncode != 0:
            return None
        return p.stdout


def read_params(p):
    if not p.is_file():
        raise Nothing("params file %s missing" % p)
    out = {"boot-key": {}, "prod": set(), "dev-allowed-root": None}
    for n, line in enumerate(p.read_text().splitlines(), 1):
        line = line.split("#", 1)[0].strip()
        if not line:
            continue
        f = line.split()
        if f[0] == "boot-key" and len(f) == 3 and f[1] in ("dev", "prod") and re.fullmatch(r"[0-9a-f]{64}", f[2]):
            out["boot-key"][f[2]] = f[1]
            if f[1] == "prod":
                out["prod"].add(f[2])
        elif f[0] == "dev-allowed-root" and len(f) == 2 and re.fullmatch(r"[0-9a-f]{64}", f[1]):
            out["dev-allowed-root"] = f[1]
        else:
            raise Nothing("params %s line %d not understood: %s" % (p, n, line))
    return out


def read_jsonl(p):
    if not p.exists():
        return None
    out = []
    for line in p.read_text().splitlines():
        if line.strip():
            out.append(json.loads(line))
    return out


# ---- R1 ----

def r1_main(c):
    head = git_out(c.fw, "rev-parse", "refs/remotes/origin/main")
    if head != c.C:
        refuse("R1", "--commit %s is not the firmware clone's origin/main (%s) — fetch and read main first" % (c.C[:12], head[:12]))


def r1_start(c):
    log = read_jsonl(c.log)
    rec = read_jsonl(c.records / "sign-records.jsonl")
    if log is None:
        c.start = c.a.first_start
        if rec:
            refuse("R1", "the signing log %s is missing but the private records list %d signings — refusing" % (c.log, len(rec)))
        if not c.a.first_start:
            refuse("R1", "no signing log at %s: a first release needs --first-start <commit>" % c.log)
        c.start = c.a.first_start
        if not H40.match(c.a.first_start):
            refuse("R1", "--first-start is not 40 hex")
    else:
        if not log:
            refuse("R1", "the signing log %s is empty" % c.log)
        last = log[-1]
        c.prev, c.start = last, last["fw"]
        if not rec or json.dumps(rec[-1], sort_keys=True) != json.dumps(last, sort_keys=True):
            refuse("R1", "the signing log's last entry is not the private records' last entry")
        mf = c.records / "releases" / last["version"] / "manifest.cbor"
        if not mf.is_file():
            refuse("R1", "the previous release's manifest %s is missing" % mf)
        root = (c.records / "releases" / last["version"] / "release-root.pub")
        try:
            _e, s = open_manifest(mf.read_bytes(), bytes.fromhex(root.read_text().strip()))
        except Exception as x:  # noqa: BLE001
            refuse("R1", "the previous release's S does not verify: %s" % x)
        m = REL_VER.match(s.get(1, ""))
        if not m or s[1] != last["version"] or m.group(6) != last["fw"][:7] or m.group(5) != last["feed"][:7]:
            refuse("R1", "the previous S (%s) does not match the log's last entry (fw %s feed %s)"
                   % (s.get(1), last["fw"][:7], last["feed"][:7]))
        if c.a.first_start:
            refuse("R1", "--first-start given but a signing log exists")
    if git(c.fw, "cat-file", "-e", c.start + "^{commit}", check=False).returncode != 0:
        refuse("R1", "the start %s is not in the firmware clone" % c.start[:12])
    if not is_ancestor(c.fw, c.start, c.C):
        refuse("R1", "the start %s is not an ancestor of %s — history was rewritten" % (c.start[:12], c.C[:12]))


# ---- R2-R6: one attestation per file carries every field ----

def _cert(a):
    return a["verificationResult"]["signature"]["certificate"]


ATT_PREDS = {
    "R2": lambda c, a, f: _cert(a).get("sourceRepositoryDigest") == c.C,
    "R3": lambda c, a, f: (_cert(a).get("sourceRepositoryRef") == "refs/heads/main"
                           and _cert(a).get("buildConfigURI") == WF_URI and _cert(a).get("buildSignerURI") == WF_URI
                           and _cert(a).get("buildTrigger") == "workflow_dispatch"),
    "R4": lambda c, a, f: _cert(a).get("runnerEnvironment") == "github-hosted",
    "R5": lambda c, a, f: _cert(a).get("runInvocationURI") == "https://github.com/%s/actions/runs/%s/attempts/%s"
                           % (FW_REPO, c.a.run, c.a.attempt),
    "R6": lambda c, a, f: any(s.get("digest", {}).get("sha256") == c.sha[f]
                              for s in a["verificationResult"]["statement"].get("subject", [])),
}


def r2_r6_attestations(c):
    gh = os.environ.get("RELEASE_SIGN_GH", "gh")
    for f in FILES:
        p = run(gh, "attestation", "verify", str(c.art / f), "--repo", FW_REPO, "--source-digest", c.C,
                "--source-ref", "refs/heads/main", "--signer-workflow", "%s/%s" % (FW_REPO, RELEASE_WF),
                "--deny-self-hosted-runners", "--format", "json", check=False)
        if p.returncode != 0:
            refuse("R2", "gh attestation verify %s failed (rc %d): %s" % (f, p.returncode, p.stderr.decode(errors="replace").strip()[-300:]))
        try:
            atts = json.loads(p.stdout)
        except ValueError:
            refuse("R2", "gh returned no JSON for %s" % f)
        if not isinstance(atts, list) or not atts:
            refuse("R2", "no attestation for %s" % f)
        good, fails = [], []
        for a in atts:
            bad = [row for row, ok in ATT_PREDS.items() if not ok(c, a, f)]
            (fails if bad else good).append(bad or a)
        if not good:
            rows = sorted({r for b in fails for r in b})
            refuse(rows[0], "no single attestation of %s satisfies R2-R6 together (each fails: %s)"
                   % (f, "; ".join(",".join(b) for b in fails)))
        c.att[f] = good[0]
        (c.tmp / "att").mkdir(exist_ok=True)
        (c.tmp / "att" / (f + ".json")).write_text(json.dumps(good[0]))


# ---- R7 ----

def r7_payload(c):
    try:
        tf = tarfile.open(c.art / "payload.tar.gz", "r:gz")
    except (tarfile.TarError, OSError) as x:
        refuse("R7", "payload.tar.gz is not a gzip tar: %s" % x)
    with tf:
        names = [m.name for m in tf.getmembers()]
        all_reg = all(m.isreg() for m in tf.getmembers())
        have = set(names)
        if not {"SHA256SUMS", "metadata"} <= have or not SUMS_NAMES <= have:
            refuse("R7", "payload members are %s, not exactly %s" % (sorted(names), sorted(MEMBERS)))
        data = {n: tf.extractfile(n).read() for n in ("SHA256SUMS", "metadata")}
        hs = {}
        for n in SUMS_NAMES:
            h = hashlib.sha256()
            fo = tf.extractfile(n)
            for b in iter(lambda: fo.read(1 << 20), b""):
                h.update(b)
            hs[n] = h.hexdigest()
    c.sums_bytes = data["SHA256SUMS"]
    for line in data["metadata"].decode(errors="replace").splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            c.meta[k.strip()] = v.strip()
    c.boot_total = os.path.getsize(c.art / "boot.img") + os.path.getsize(c.art / "boot.sig")
    if sorted(names) != sorted(MEMBERS) or not all_reg:
        refuse("R7", "payload members are %s, not exactly %s" % (sorted(names), sorted(MEMBERS)))
    sums = {}
    for line in data["SHA256SUMS"].decode(errors="replace").splitlines():
        m = re.fullmatch(r"([0-9a-f]{64})  (\S+)", line)
        if not m:
            refuse("R7", "SHA256SUMS line not understood: %r" % line)
        sums[m.group(2)] = m.group(1)
    if set(sums) != SUMS_NAMES:
        refuse("R7", "SHA256SUMS names %s, not exactly %s" % (sorted(sums), sorted(SUMS_NAMES)))
    for n in SUMS_NAMES:
        if sums[n] != hs[n]:
            refuse("R7", "SHA256SUMS says %s for %s, the member is %s" % (sums[n][:12], n, hs[n][:12]))
        if hs[n] != c.sha[n]:
            refuse("R7", "the payload's %s is not the attested %s" % (n, n))


# ---- R8 ----

def r8_feed(c):
    p = git(c.fw, "show", "%s:feeds.conf.default" % c.C, check=False)
    if p.returncode != 0:
        refuse("R8", "no feeds.conf.default at %s" % c.C[:12])
    pins = re.findall(r"^src-git batman \S+\^(\S+)\s*$", p.stdout.decode(), re.M)
    c.pin = pins[0] if len(pins) == 1 else None
    if len(pins) != 1 or not H40.match(pins[0]):
        refuse("R8", "the Batman pin in feeds.conf.default is not one 40-hex commit (%s)" % pins)
    c.pin = pins[0]
    if git(c.bm, "cat-file", "-e", c.pin + "^{commit}", check=False).returncode != 0:
        refuse("R8", "the pinned Batman commit %s is not in the Batman clone (fetch it)" % c.pin[:12])
    if not is_ancestor(c.bm, c.pin, "refs/remotes/origin/main"):
        refuse("R8", "the pinned Batman commit %s is not on Batman origin/main" % c.pin[:12])


# ---- R9 ----

def r9_stamp(c):
    raw = c.rootfs_cat("etc/batman-build")
    if raw is None:
        refuse("R9", "the rootfs has no /etc/batman-build")
    for line in raw.decode(errors="replace").splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            c.stamp[k] = v
    s = c.stamp
    v = s.get("BATMAN_VERSION", "")
    c.version = v
    if s.get("BATMAN_CHANNEL") != "rel":
        refuse("R9", "channel %r, not rel" % s.get("BATMAN_CHANNEL"))
    if s.get("BATMAN_DIRTY") != "0":
        refuse("R9", "BATMAN_DIRTY=%r — the build does not equal its commits" % s.get("BATMAN_DIRTY"))
    if "BATMAN_BENCH_TRUST" in s or "BATMAN_WBOX" in s:
        refuse("R9", "a bench / wbox build")
    m = REL_VER.match(v)
    if not m:
        refuse("R9", "version %r is not <x.y.z>-rel.<n>+<feed7>.fw<fw7> (bench / dirty / wbox suffixes are never signed)" % v)
    if s.get("BATMAN_FEED_COMMIT") != c.pin[:7] or m.group(5) != c.pin[:7]:
        refuse("R9", "the stamp's feed commit %s is not the pinned %s" % (s.get("BATMAN_FEED_COMMIT"), c.pin[:7]))
    if s.get("BATMAN_FW_COMMIT") != c.C[:7] or m.group(6) != c.C[:7]:
        refuse("R9", "the stamp's firmware commit %s is not %s" % (s.get("BATMAN_FW_COMMIT"), c.C[:7]))
    if s.get("BATMAN_BOARD") != BOARD or c.meta.get("board") != BOARD:
        refuse("R9", "board %s / metadata %s, not %s" % (s.get("BATMAN_BOARD"), c.meta.get("board"), BOARD))
    if c.meta.get("release") != v:
        refuse("R9", "metadata release %r is not the stamp's version %r" % (c.meta.get("release"), v))


# ---- R10 ----

def r10_version(c):
    log = read_jsonl(c.log) or []
    if any(e.get("version") == c.version for e in log):
        refuse("R10", "%s was already signed" % c.version)
    if c.prev and not rel_tuple(c.version) > rel_tuple(c.prev["version"]):
        refuse("R10", "%s is not past the last signed %s" % (c.version, c.prev["version"]))


# ---- R17 (before the gates: it selects the boot key they verify with) ----

def r17_boot_key(c):
    root = c.rootfs_cat("usr/share/batman/release-root.pub")
    if root is None or not re.fullmatch(r"04[0-9a-f]{128}", root.decode().strip()):
        refuse("R17", "the rootfs has no well-formed release-root.pub")
    c.root65 = bytes.fromhex(root.decode().strip())
    root_fpr = hashlib.sha256(c.root65).hexdigest()
    listed = []
    for pem in c.a.boot_pubkey:
        der = run("openssl", "pkey", "-pubin", "-in", pem, "-outform", "DER").stdout
        fpr = hashlib.sha256(der).hexdigest()
        if fpr in c.params["boot-key"]:
            listed.append((pem, fpr, c.params["boot-key"][fpr]))
    if not listed and c.a.boot_pubkey:  # keep a key to verify with, so a later row still runs (refused below)
        der = run("openssl", "pkey", "-pubin", "-in", c.a.boot_pubkey[0], "-outform", "DER").stdout
        c.boot_pub, c.boot_key = c.a.boot_pubkey[0], "unlisted:%s" % hashlib.sha256(der).hexdigest()
    if len(listed) != 1:
        refuse("R17", "%d of the given boot public keys are in the params file (want exactly one)" % len(listed))
    pem, fpr, kind = listed[0]
    c.boot_pub, c.boot_key = pem, "%s:%s" % (kind, fpr)
    if kind == "dev":
        if c.params["prod"]:
            refuse("R17", "boot.img is under the development key but a production boot key exists (params)")
        if root_fpr != c.params["dev-allowed-root"]:
            refuse("R17", "boot.img is under the development key and the image root %s… is not the root the params "
                          "allow it with" % root_fpr[:16])


# ---- R11 ----

def r11_boot_gate(c):
    gate = c.file_at(c.fw, c.C, "scripts/check-boot-img-405.sh", "gate/check-boot-img-405.sh")
    layout = c.file_at(c.bm, c.pin, LAYOUT_PATH, "gate/ab-layout")
    p = run("sh", str(gate), "--img", str(c.art / "boot.img"), "--sig", str(c.art / "boot.sig"), "--pubkey", c.boot_pub,
            "--layout", str(layout), "--kconfig", str(c.art / "kernel.config"), check=False)
    if p.returncode == 2:
        raise Nothing("the boot.img gate found nothing to check: %s" % p.stderr.decode(errors="replace").strip())
    if p.returncode != 0:
        refuse("R11", "boot.img gate: %s" % (p.stdout + p.stderr).decode(errors="replace").strip()[-400:])


def r11_key_gate(c):
    gate = c.file_at(c.fw, c.C, "scripts/check-release-key-gate.sh", "kg/check-release-key-gate.sh")
    feed = c.tmp / "kg-feed"
    c.file_at(c.bm, c.pin, "scripts/release-root.fpr", "kg-feed/scripts/release-root.fpr")
    tp = git(c.bm, "show", "%s:tests/keys/T.pub" % c.pin, check=False)
    if tp.returncode == 0:
        (feed / "tests/keys").mkdir(parents=True, exist_ok=True)
        (feed / "tests/keys/T.pub").write_bytes(tp.stdout)
    rt = c.tmp / "kg-rootfs"
    run("unsquashfs", "-no-progress", "-d", str(rt), str(c.art / "root.squashfs"), "etc/batman-build", "usr/share/batman")
    p = run("bash", str(gate), str(rt), "--normal", env=dict(os.environ, BATMAN_FEED=str(feed)), check=False)
    if p.returncode != 0:
        refuse("R11", "release-key gate: %s" % (p.stdout + p.stderr).decode(errors="replace").strip()[-400:])


def _eeprom_lines(raw):
    out = []
    for line in raw.decode(errors="replace").splitlines():
        if not line.strip():
            continue
        if not re.fullmatch(r"[0-9]{1,12} [0-9a-f]{64}", line):
            refuse("R11", "eeprom-verified line not understood: %r" % line)
        out.append(line)
    return out


def r11_eeprom(c):
    raw = c.rootfs_cat("usr/share/batman/eeprom-verified")
    if raw is None:
        refuse("R11", "the rootfs has no eeprom-verified")
    c.eeprom = _eeprom_lines(raw)
    if not c.eeprom:
        refuse("R11", "eeprom-verified is empty")
    if not c.prev:
        return
    pf = c.records / "releases" / c.prev["version"] / "eeprom-verified"
    if not pf.is_file():
        refuse("R11", "the previous release's eeprom-verified %s is missing" % pf)
    dropped = sorted(set(_eeprom_lines(pf.read_bytes())) - set(c.eeprom))
    if dropped:
        ts = ", ".join(l.split()[0] for l in dropped)
        if not c.a.allow_eeprom_drop:
            refuse("R11", "eeprom-verified drops bootloaders the previous release accepted (%s): boards on them would "
                          "never be updatable again — --allow-eeprom-drop to do it on purpose" % ts)
        print("release-sign: WARNING eeprom-verified drops %s: boards on these bootloaders get no further update" % ts)


USES = re.compile(r"^\s*(?:-\s+)?uses:\s*['\"]?([^'\"\s#]+)", re.M)
FETCH = re.compile(r"(?:^|[\s;&|(`]|\$\()(?:curl|wget)\s+(?:-|https?://|\$)")
CACHE_GUARD = "if: ${{ !inputs.checks_only && !inputs.release }}"


def _code(text):
    """the workflow text without comment lines and trailing comments (a word in a comment is not a step)"""
    out = []
    for line in text.splitlines():
        if line.lstrip().startswith("#"):
            continue
        out.append(re.sub(r"\s+#.*$", "", line))
    return "\n".join(out)


def _steps(text):
    """split a workflow's lines into step blocks: each starts at a `- ` list item (name / uses / run)"""
    blocks, cur = [], []
    for line in text.splitlines():
        if re.match(r"^\s*- (name|uses|run|id|if):", line) and cur:
            blocks.append("\n".join(cur))
            cur = []
        cur.append(line)
    if cur:
        blocks.append("\n".join(cur))
    return blocks


def lint_workflows(read):
    """§2.7 row 11 on the release path: release-build.yml and every workflow it calls. read(path) -> text or None.
    Returns a list of findings (empty = clean). The same function runs in release-sign (row 11, on the commit) and in
    the firmware CI (--lint-workflows, on the tree)."""
    bad, seen, todo = [], set(), [RELEASE_WF]
    rb = read(RELEASE_WF)
    if rb is not None:
        rbc = _code(rb)
        on = re.search(r"^on:\s*\n((?:[ \t]+.*\n?)+)", rbc, re.M)
        keys = re.findall(r"^  ([a-z_]+):", on.group(1), re.M) if on else []
        if keys != ["workflow_dispatch"]:
            bad.append("%s is triggered by %s, not only workflow_dispatch" % (RELEASE_WF, keys))
        if re.search(r"^\s*inputs:", on.group(1) if on else "", re.M):
            bad.append("%s takes workflow inputs (the version must come from git, not an input)" % RELEASE_WF)
        if not re.search(r'"\$GITHUB_REF" = refs/heads/main', rbc):
            bad.append("%s does not check its ref is refs/heads/main" % RELEASE_WF)
        if not re.search(r"^\s*release: true\s*$", rbc, re.M):
            bad.append("%s does not call the build with release: true (cache, stamp --rel)" % RELEASE_WF)
    while todo:
        wf = todo.pop()
        if wf in seen:
            continue
        seen.add(wf)
        text = read(wf)
        if text is None:
            bad.append("%s is missing" % wf)
            continue
        code = _code(text)
        for u in USES.findall(code):
            if u.startswith("./"):
                todo.append(u[2:])
            elif not re.fullmatch(r"[\w.-]+/[\w./-]+@[0-9a-f]{40}", u):
                bad.append("%s: `uses: %s` is not pinned to a 40-hex commit" % (wf, u))
        for blk in _steps(code):
            if re.search(r"uses:\s*actions/cache(/[\w-]+)?@", blk) and CACHE_GUARD not in blk:
                bad.append("%s restores a cache on the release path (a cache step needs `%s`)" % (wf, CACHE_GUARD))
        if re.search(r"^\s*continue-on-error:", code, re.M):
            bad.append("%s has continue-on-error: a failing gate would not stop the release" % wf)
        if FETCH.search(code):
            bad.append("%s fetches by URL (curl / wget) on the release path" % wf)
    return bad


def r11_workflows(c):
    def read(path):
        p = git(c.fw, "show", "%s:%s" % (c.C, path), check=False)
        return p.stdout.decode(errors="replace") if p.returncode == 0 else None
    bad = lint_workflows(read)
    if bad:
        refuse("R11", "; ".join(bad))


# ---- R18 (#108) ----

def r18_sbom(c):
    if c.sbom is None:
        refuse("R18", "%s is larger than %d bytes" % (SBOM, sbom_json.MAX_BYTES))
    try:
        bom, root, boot, ver = sbom_json.load(c.sbom)
    except sbom_json.SbomError as x:
        refuse("R18", "%s: %s" % (SBOM, x))
    if root != c.sha["root.squashfs"]:
        refuse("R18", "the SBOM describes rootfs %s, not the attested root.squashfs %s" % (root[:12], c.sha["root.squashfs"][:12]))
    if boot != c.sha["boot.img"]:
        refuse("R18", "the SBOM describes boot.img %s, not the attested boot.img %s" % (boot[:12], c.sha["boot.img"][:12]))
    if ver != c.version:
        refuse("R18", "the SBOM's version %r is not the stamp's %r" % (ver, c.version))
    tools = bom["metadata"].get("tools")
    comps = tools.get("components") if isinstance(tools, dict) else None
    gens = [t for t in comps if isinstance(t, dict) and t.get("name") == "image_sbom.py"] if isinstance(comps, list) else []
    if len(gens) != 1:
        refuse("R18", "the SBOM names %d image_sbom.py tools, want 1" % len(gens))
    if gens[0].get("version") != c.pin:
        refuse("R18", "the SBOM was written by image_sbom.py %r, not the pinned Batman %s" % (str(gens[0].get("version"))[:45], c.pin[:12]))


def r1_confirm(c):
    # c.start is None only when r1_start was removed (RS's negative control): then the whole history, what a tool
    # without the start rule would show
    rng = "%s..%s" % (c.start, c.C) if c.start else c.C
    fwlog = git_out(c.fw, "log", "--format=%h %ad %s", "--date=short", rng)
    prev_feed = c.prev["feed"] if c.prev else None
    bmlog = git_out(c.bm, "log", "--format=%h %ad %s", "--date=short", "%s..%s" % (prev_feed, c.pin)) if prev_feed \
        else git_out(c.bm, "log", "-n", "30", "--format=%h %ad %s", "--date=short", c.pin)
    date = git_out(c.fw, "show", "-s", "--format=%ad", "--date=iso", c.start) if c.start else "-"
    print("release-sign: about to sign %s" % c.version)
    print("  start: %s (%s)%s" % (c.start, date, " — first release, given on the command line" if not c.prev else ""))
    print("  firmware %s: %d commits" % (rng, len(fwlog.splitlines())))
    print("\n".join("    " + l for l in fwlog.splitlines()))
    print("  Batman %s: %d commits" % ("%s..%s" % (prev_feed[:12], c.pin[:12]) if prev_feed else "(last 30 up to %s)" % c.pin[:12],
                                     len(bmlog.splitlines())))
    print("\n".join("    " + l for l in bmlog.splitlines()))
    print("  boot key %s; image root %s…" % (c.boot_key, hashlib.sha256(c.root65).hexdigest()[:16]))
    print("Type `sign %s` to sign, anything else to stop:" % c.version, flush=True)
    line = sys.stdin.readline().strip()
    if line != "sign " + c.version:
        refuse("R1", "not confirmed")


CHECKS = {
    "r1_main": r1_main, "r1_start": r1_start, "r2_r6": r2_r6_attestations, "r7": r7_payload, "r8": r8_feed,
    "r9": r9_stamp, "r10": r10_version, "r17": r17_boot_key, "r11_boot_gate": r11_boot_gate,
    "r11_key_gate": r11_key_gate, "r11_eeprom": r11_eeprom, "r11_workflows": r11_workflows, "r18": r18_sbom,
    "r1_confirm": r1_confirm,
}


# ---- signing ----

def sign(c):
    e_raw = pathlib.Path(c.a.endorsement).read_bytes()
    try:
        e = open_sign1(e_raw, CTYPE_RELKEY, LABEL_RELKEY, c.root65)
    except Exception as x:  # noqa: BLE001
        refuse("R16", "E does not verify under the image root: %s" % x)
    ms = c.rootfs_cat("usr/share/batman/release-min-serial")
    if ms is None or not ms.decode().strip().isdigit() or not isinstance(e.get(2), int) or e[2] < int(ms.decode().strip()):
        refuse("R16", "E's serial %r is below the image's release-min-serial" % e.get(2))
    t_fpr = git(c.bm, "show", "%s:tests/keys/T.pub" % c.pin, check=False)
    t65 = bytes.fromhex(t_fpr.stdout.decode().strip()) if t_fpr.returncode == 0 else None
    if c.a.signer == "test":
        if c.root65 != t65:
            refuse("R12", "--signer test signs only for an image that trusts the public test root T")
        signer = TestSigner()
    else:
        signer = PivSigner(e[1])
    if signer.pub65() != e[1]:
        refuse("R12", "the signer's key is not the K that E endorses")
    fields = {1: c.version, 2: BOARD, 3: os.path.getsize(c.art / "payload.tar.gz"),
              4: hashlib.sha256(c.sums_bytes).digest(), 8: [K8], 9: c.boot_total}
    payload = cb(fields)
    prot = cb({1: -7, 3: CTYPE_RELEASE})
    sig = signer.sign(sig_structure(prot, LABEL_RELEASE, payload))
    s_raw = cbor2.dumps(cbor2.CBORTag(18, [prot, {}, payload, sig]), canonical=True)
    m = cb({1: fields[1], 2: fields[2], 3: fields[3], 4: fields[4], 5: cb([e_raw, s_raw])})
    _e, s = open_manifest(m, c.root65)  # the chain a node walks: image root -> E -> S
    if s.get(8) != [K8]:
        refuse("R11", "the signed S's key 8 is not the #405 constant")
    return m


def record(c, m):
    if c.sbom is None:  # nothing written yet: record only SBOM bytes that were read within the limit (#108)
        refuse("R18", "no SBOM bytes within %d bytes to record" % sbom_json.MAX_BYTES)
    out = pathlib.Path(c.a.out)
    out.mkdir(parents=True, exist_ok=True)
    (out / "manifest.cbor").write_bytes(m)
    entry = {"version": c.version, "board": BOARD, "fw": c.C, "feed": c.pin, "run": str(c.a.run),
             "attempt": str(c.a.attempt), "sha256": c.sha, "boot_key": c.boot_key,
             "root": hashlib.sha256(c.root65).hexdigest(),
             "time": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")}
    line = json.dumps(entry, sort_keys=True)
    rd = c.records / "releases" / c.version
    rd.mkdir(parents=True, exist_ok=False)
    (rd / "manifest.cbor").write_bytes(m)
    (rd / "eeprom-verified").write_text("".join(l + "\n" for l in c.eeprom))
    (rd / "release-root.pub").write_text(c.root65.hex() + "\n")
    (rd / "record.json").write_text(line + "\n")
    (rd / SBOM).write_bytes(c.sbom)  # the bytes R6 and R18 checked, never the file read again (#108)
    for f, a in c.att.items():
        (rd / ("attestation-%s.json" % f)).write_text(json.dumps(a))
    with open(c.records / "sign-records.jsonl", "a", encoding="utf-8") as fo:
        fo.write(line + "\n")
    # the log last: a crash between the two leaves them unequal, and R1 refuses the next signing until the owner
    # reconciles them by hand (never a silent second signing of the same version)
    c.log.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with open(c.log, "a", encoding="utf-8") as fo:
        fo.write(line + "\n")
    print("release-sign: signed %s -> %s (records %s)" % (c.version, out / "manifest.cbor", rd))


def parse(argv):
    ap = argparse.ArgumentParser(prog="release-sign.sh", description="#405 §2.7 pre-signing checks and signature")
    ap.add_argument("--run", required=True)
    ap.add_argument("--attempt", required=True)
    ap.add_argument("--commit", required=True)
    ap.add_argument("--fw", required=True)
    ap.add_argument("--batman", required=True)
    ap.add_argument("--artifacts", required=True)
    ap.add_argument("--records", required=True)
    ap.add_argument("--endorsement", required=True)
    ap.add_argument("--boot-pubkey", action="append", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--log", default="~/.batman-release/sign.log")
    ap.add_argument("--params")
    ap.add_argument("--first-start")
    ap.add_argument("--allow-eeprom-drop", action="store_true")
    ap.add_argument("--signer", choices=("piv", "test"), default="piv")
    a = ap.parse_args(argv)
    if not re.fullmatch(r"[0-9]{1,15}", a.run) or not re.fullmatch(r"[0-9]{1,4}", a.attempt):
        ap.error("--run / --attempt are numbers")
    return a


def main(argv):
    if argv[:1] == ["--lint-workflows"]:
        # the firmware CI's run of the same row-11 lint, on a checked-out tree: release-lint <firmware tree>
        root = pathlib.Path(argv[1] if len(argv) > 1 else ".")

        def read(path):
            f = root / path
            return f.read_text(encoding="utf-8", errors="replace") if f.is_file() else None
        bad = lint_workflows(read)
        for b in bad:
            print("release-lint: " + b, file=sys.stderr)
        print("release-lint: %s" % ("ok" if not bad else "%d finding(s)" % len(bad)))
        return 1 if bad else 0
    if cbor2 is None:
        print("release-sign: NOTHING TO CHECK: python lacks cbor2 / cryptography (RELEASE_SIGN_PYTHON)", file=sys.stderr)
        return 2
    try:
        a = parse(argv)
    except SystemExit as x:
        return 2 if x.code else 0
    try:
        c = Ctx(a)
        for fn in CHECKS.values():
            fn(c)
        record(c, sign(c))
        return 0
    except Refuse as x:
        print("release-sign: REFUSE %s" % x, file=sys.stderr)
        return 1
    except Nothing as x:
        print("release-sign: NOTHING TO CHECK: %s" % x, file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
