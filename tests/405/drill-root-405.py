#!/usr/bin/env python3
"""tests/405/drill-root-405.py (DR) — #405 B group, option C: the drill root and its endorsement tool
scripts/drill-root.py (design: the drill-root design v3 in the private records repository, frozen 2026-12-26; trace
rows D-1..D-14 and the implementation checklist I-2..I-9 that belong to the tool). Driven white-box against the
simulated card tests/405/pivsim.py and the TEST CA tests/405/fixtures/ksetup-ca; E is also judged by the node's own
Go verifier (batman-relverify, env RELVERIFY) and by release_sign.pre_sign (in process, over an rs_fixture image
that trusts the drill root). Written BEFORE the tool; the negative control is tests/405/drill-root-405.pre-tool.txt.

Every case runs the tool from a "tool clone": a temp git repository holding a copy of this tree's scripts/
(drill-root.py, release-sign.sh, release-sign.params, lib/*.py) on main, pushed to a bare origin, so the tool pin
(step 1) passes; cases that need another state make their own clone.

Contract fixed here (the design gives the steps; names and codes are fixed by this test):
  load        scripts/drill-root.py, loaded by file path; it puts its own scripts/lib first on sys.path.
  main        main(argv, *, card=None, ask=None, ca=None) -> rc. Keyword-only; ask= or ca= without card= raises
              ValueError (a real reader's passphrase comes from /dev/tty only, its CA is yubico_ca.load()). card is a
              PC/SC transport (pivsim); for `new` any non-None card only marks the in-process run.
  rc          0 done; 1 "drill-root: REFUSE <code>: <reason>" on stderr; 2 "drill-root: USAGE: …" (or argparse).
  codes       CODES = tool-pin params root-key no-tty pcsc-unavailable no-card two-keys busy card card-removed
              bad-response attestation serial metadata origin fingerprint e-verify exists write interrupted end-check
  new         new --out <not existing; parent exists>: passphrase asked twice (equal, >= 20 characters, < 256 bytes;
              else rc 2, nothing written); <out>/ 0700 with drill-root.key (PKCS#8 PEM, encrypted, 0600) and
              drill-root.pub (130 hex + newline); temp folder <out>.tmp-<pid>-<16 hex>, fsync, rename. Prints the
              fingerprint as 16 groups. --out existing -> REFUSE exists (nothing asked, nothing changed).
  endorse     endorse --root <dir> --expect <64 lowercase hex> --card-serial-tail <3 digits> --out <E, not existing>:
              1 tool pin (clean clone, HEAD on origin/main, release_sign.tool_pin_check, the hash of drill-root.py
              at HEAD) -> tool-pin; 2 values (rc 2; --out existing -> exists); 3 params: any `root … prod` -> params;
              4 key 0600, owned, regular; passphrase once; decrypt; .pub = the key's point -> root-key; 4a exactly
              one YubiKey reader (pcsc-unavailable / no-card / two-keys); 5 one exclusive connection: SELECT, GET
              SERIAL, GET DATA 5FFF01, ATTEST 9C, GET METADATA 9C; RESET once; nothing written to the card;
              6 ksetup._attested -> attestation; 6a attested serial = GET SERIAL and its last 3 digits = the tail ->
              serial; 6b metadata P-256, PIN+touch always (metadata), origin generated (origin), point = attested;
              7 sha256(point) = --expect -> fingerprint (prints 16 hex of each only); 8 E as the design's step 8,
              verify_e() -> e-verify; 9 temp file O_EXCL|O_NOFOLLOW, fsync, rename, fsync dir; leftovers
              <out>.tmp-<digits>-<16 hex> of the caller (regular file / directory) removed first, links left alone.
  verify_e    verify_e(e_bytes, root65, k65=None) -> K (65 bytes); ValueError naming the rule otherwise (the words
              "not canonical", "unprotected map", "protected header", "payload", "low-s", "does not verify").
  show        show --root <dir>: the fingerprint (16 groups), the 64-hex line for release-root.fpr, the 130-hex point.
  end-check   end-check --batman <dir> --fw <dir> --fpr <64 hex> [--node-root FILE …]: rc 0 "end-check ok" only
              when the params have no drill root line and no line naming the fpr, scripts/release-root.fpr is not
              the fpr, no file in <fw>/keys/ is the drill point, each --node-root file holds T; else rc 1.
  wrapper     scripts/release-sign.sh drill-root <args>: the E1 audit, no test seam (rc 2), python -I drill-root.py.
Needs: PYTHON with cryptography, cbor2, ecdsa (WSL: ~/venv-219/bin/python); RELVERIFY = batman-relverify built from
this tree (D-11, I-2: unset = FAIL); FW_SRC = a firmware checkout with the two gates (D-7: unset = FAIL); git,
mksquashfs, mkfs.fat, mtools, openssl. Zero cases run = FAIL.
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import re
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import traceback
import types

sys.dont_write_bytecode = True        # the tool clone must stay clean (its pin checks `git status`)

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
PY = sys.executable
RELVERIFY = os.environ.get("RELVERIFY", "")
FWSRC = os.environ.get("FW_SRC", "")


def load_file(name, path):
    s = importlib.util.spec_from_file_location(name, path)
    m = importlib.util.module_from_spec(s)
    s.loader.exec_module(m)
    return m


pivsim = load_file("dr_pivsim", os.path.join(HERE, "pivsim.py"))
sys.path.insert(0, os.path.join(BM, "tests", "tools", "peer"))
import cbor2  # noqa: E402
import netobj  # noqa: E402
from cryptography.hazmat.primitives import hashes, serialization  # noqa: E402
from cryptography.hazmat.primitives.asymmetric import ec  # noqa: E402
from cryptography.hazmat.primitives.asymmetric.utils import decode_dss_signature  # noqa: E402

CODES = {"tool-pin", "params", "root-key", "no-tty", "pcsc-unavailable", "no-card", "two-keys", "busy", "card",
         "card-removed", "bad-response", "attestation", "serial", "metadata", "origin", "fingerprint", "e-verify",
         "exists", "write", "interrupted", "end-check"}
ROWS = ["D-1", "D-2", "D-3", "D-4", "D-5", "D-6", "D-7", "D-8", "D-9", "D-10", "D-11", "D-12", "D-13", "D-14",
        "I-2", "I-3", "I-4", "I-5", "I-6", "I-7", "I-8", "I-9"]
N = pivsim.P256_N
KS = int.from_bytes(hashlib.sha256(b"drill-root-405 drill K").digest(), "big") % (N - 1) + 1
KPUB = pivsim._pt(KS)
KFP = hashlib.sha256(KPUB).hexdigest()
TAIL = "%03d" % (23456789 % 1000)       # pivsim's default serial
PASS = "anchor-velvet-orbit-tundra-pixel-mango"
LIBMODS = ("release_sign", "ksetup", "pivcard", "yubico_ca", "rsread", "sbom_json", "ots_check", "ots_lint")
CTYPE, LABEL = "batman/relkey", b"batman-relkey-v1"
WRITES = ("0024", "00ff", "0047", "0020", "002c")
GIT = ("git", "-c", "user.name=dr", "-c", "user.email=dr@example.invalid", "-c", "commit.gpgsign=false",
       "-c", "init.defaultBranch=main")
results = []
CASES = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why))


def case(row, name):
    def deco(fn):
        CASES.append((row, name, fn))
        return fn
    return deco


class Check:
    def __init__(self):
        self.n, self.bad = 0, []

    def __call__(self, cond, why):
        self.n += 1
        if not cond:
            self.bad.append(why)
        return cond


class Tmp:
    def __enter__(self):
        self.d = tempfile.mkdtemp(prefix="drill-root-405.")
        return self.d

    def __exit__(self, *a):
        shutil.rmtree(self.d, ignore_errors=True)


def run(*a, cwd=None, env=None, inp=None):
    return subprocess.run(a, cwd=cwd, env=env, input=inp, capture_output=True, text=True)


def git(d, *a):
    p = run(*GIT, "-C", d, *a)
    if p.returncode:
        raise RuntimeError("git %s: %s" % (a, p.stderr.strip()[-300:]))
    return p.stdout.strip()


# ---------------------------------------------------------------- the tool clone


def make_clone(base, params=None, extra_commit=None):
    """<base>/tool: a git clone whose main (pushed to <base>/tool.git) holds this tree's scripts/ tool files."""
    tool = os.path.join(base, "tool")
    bare = os.path.join(base, "tool.git")
    os.makedirs(os.path.join(tool, "scripts", "lib"))
    for n in ("drill-root.py", "release-sign.sh", "release-sign.params"):
        src = os.path.join(BM, "scripts", n)
        if os.path.isfile(src):
            shutil.copyfile(src, os.path.join(tool, "scripts", n))
    for n in sorted(os.listdir(os.path.join(BM, "scripts", "lib"))):
        if n.endswith(".py"):
            shutil.copyfile(os.path.join(BM, "scripts", "lib", n), os.path.join(tool, "scripts", "lib", n))
    if params is not None:
        open(os.path.join(tool, "scripts", "release-sign.params"), "w").write(params)
    for root, dirs, files in os.walk(tool):
        for n in dirs:
            os.chmod(os.path.join(root, n), 0o755)
        for n in files:
            os.chmod(os.path.join(root, n), 0o755 if n.endswith(".sh") or n == "drill-root.py" else 0o644)
    run(*GIT, "init", "-q", "--bare", "-b", "main", bare)
    run(*GIT, "init", "-q", "-b", "main", tool)
    git(tool, "remote", "add", "origin", bare)
    git(tool, "add", "-A")
    git(tool, "commit", "-q", "-m", "tool")
    git(tool, "push", "-q", "origin", "main")
    git(tool, "fetch", "-q", "origin")
    if extra_commit:
        extra_commit(tool)
    return tool


def tool_file(tool):
    return os.path.join(tool, "scripts", "drill-root.py")


_loaded = {"n": 0}


def load_tool(tool):
    """the clone's drill-root.py, with the clone's scripts/lib modules (any loaded earlier are dropped first)"""
    for m in LIBMODS:
        sys.modules.pop(m, None)
    p = tool_file(tool)
    if not os.path.isfile(p):
        raise FileNotFoundError("the tool is missing: scripts/drill-root.py")
    _loaded["n"] += 1
    return load_file("drill_root_%d" % _loaded["n"], p)


def asker(*answers):
    q = list(answers)
    prompts = []

    def ask(prompt):
        prompts.append(prompt)
        if not q:
            raise OSError("no more answers")
        return q.pop(0)
    ask.prompts = prompts
    return ask


def dr(mod, argv, card=None, ask=None, ca=None):
    out = {"rc": None, "exc": None}
    o, e = io.StringIO(), io.StringIO()
    kw = {}
    if card is not None:
        kw["card"] = card
    if ask is not None:
        kw["ask"] = ask
    if ca is not None:
        kw["ca"] = ca
    with contextlib.redirect_stdout(o), contextlib.redirect_stderr(e):
        try:
            out["rc"] = mod.main(list(argv), **kw)
        except BaseException as x:  # noqa: BLE001 — reported by the case
            out["exc"] = x
    out["out"], out["err"] = o.getvalue(), e.getvalue()
    out["text"] = out["out"] + out["err"]
    m = re.search(r"drill-root: REFUSE ([a-z0-9-]+):", out["err"])
    out["code"] = m.group(1) if m else None
    return out


def desc(r):
    return "rc %r code %r exc %r: %s" % (r["rc"], r["code"], r["exc"], r["text"].strip()[-300:])


def card(state=None, **knobs):
    knobs.setdefault("present_at_start", True)
    return pivsim.PivSim(state or pivsim.provisioned_state(KS), **knobs)


def writes(sim):
    return [x for x in sim.log if x.startswith(WRITES)]


def new_root(mod, d, name="root", pw=PASS):
    out = os.path.join(d, name)
    r = dr(mod, ["new", "--out", out], card=object(), ask=asker(pw, pw))
    if r["rc"] != 0:
        raise RuntimeError("new failed: " + desc(r))
    return out


def root_pub(rootdir):
    return bytes.fromhex(open(os.path.join(rootdir, "drill-root.pub")).read().strip())


def root_key(rootdir, pw=PASS):
    return serialization.load_pem_private_key(open(os.path.join(rootdir, "drill-root.key"), "rb").read(),
                                              password=pw.encode())


def endorse_argv(rootdir, out, expect=KFP, tail=TAIL):
    return ["endorse", "--root", rootdir, "--expect", expect, "--card-serial-tail", tail, "--out", out]


def endorse(mod, rootdir, out, sim=None, pw=PASS, ca=None, **kw):
    sim = sim or card()
    r = dr(mod, endorse_argv(rootdir, out, **kw), card=sim, ask=asker(pw), ca=ca or pivsim.test_bundle())
    r["sim"] = sim
    return r


class Env:
    """one tool clone + its loaded module + a drill root, for a case"""

    def __init__(self, d, params=None):
        self.d = d
        self.tool = make_clone(os.path.join(d, "c"), params=params)
        self.mod = load_tool(self.tool)
        self.root = None

    def with_root(self):
        self.root = new_root(self.mod, self.d)
        return self


# ---------------------------------------------------------------- E by hand (the faults of I-2, D-11)


def sig_struct(prot, label, payload):
    return netobj.cb(["Signature1", prot, label, payload])


def raw_sign(key, msg):
    r, s = decode_dss_signature(key.sign(msg, ec.ECDSA(hashes.SHA256())))
    if s > N // 2:
        s = N - s
    return r, s


def rs64(r, s):
    return r.to_bytes(32, "big") + s.to_bytes(32, "big")


def make_e(key, k65=KPUB, prot=None, unprot=None, payload=None, label=LABEL, high_s=False, serial=1):
    prot = prot if prot is not None else netobj.cb({1: -7, 3: CTYPE})
    payload = payload if payload is not None else netobj.cb({1: k65, 2: serial})
    r, s = raw_sign(key, sig_struct(prot, label, payload))
    if high_s:
        s = N - s
    return cbor2.dumps(cbor2.CBORTag(18, [prot, unprot if unprot is not None else {}, payload, rs64(r, s)]),
                       canonical=True)


def indefinite(e):
    """the same E with its four fields in an indefinite-length array (not canonical CBOR)"""
    v = cbor2.loads(e).value
    return b"\xd2\x9f" + b"".join(cbor2.dumps(x, canonical=True) for x in v) + b"\xff"


def high_s_of(e):
    prot, unprot, payload, sig = cbor2.loads(e).value
    r, s = int.from_bytes(sig[:32], "big"), int.from_bytes(sig[32:], "big")
    return cbor2.dumps(cbor2.CBORTag(18, [prot, unprot, payload, rs64(r, N - s)]), canonical=True)


def relverify(e_raw, root65, d):
    """(rc, output) of batman-relverify on a manifest [E, S] whose S is signed by the card's K (software, its scalar)"""
    if not RELVERIFY or not os.access(RELVERIFY, os.X_OK):
        return None, "RELVERIFY is not set to an executable batman-relverify"
    sums = b"0" * 64 + b"  boot.img\n"
    fields = {1: "2.0.3-rel.1+abcdef0.fw1234567", 2: "ekh-bcm2711", 3: 4096, 4: hashlib.sha256(sums).digest(),
              9: 8192}
    kkey = ec.derive_private_key(KS, ec.SECP256R1())
    s_raw = netobj.sign1(kkey, netobj.cb(fields), "batman/release", b"batman-release-v1")
    m = {k: fields[k] for k in (1, 2, 3, 4)}
    m[5] = netobj.cb([e_raw, s_raw])
    os.makedirs(d, exist_ok=True)
    trust = os.path.join(d, "trust")
    os.makedirs(trust, exist_ok=True)
    open(os.path.join(trust, "release-root.pub"), "w").write(root65.hex() + "\n")
    open(os.path.join(trust, "release-min-serial"), "w").write("1\n")
    mp, sp = os.path.join(d, "manifest.cbor"), os.path.join(d, "SHA256SUMS")
    open(mp, "wb").write(netobj.cb(m))
    open(sp, "wb").write(sums)
    p = run(RELVERIFY, mp, trust, sp)
    return p.returncode, (p.stdout + p.stderr).strip()


def verify_e(mod, e, root65, k65=KPUB):
    try:
        return ("ok", mod.verify_e(e, root65, k65))
    except ValueError as x:
        return ("refused", str(x))
    except Exception as x:  # noqa: BLE001 — a wrong exception type is a finding
        return ("other", repr(x)[:200])


# ---------------------------------------------------------------- D-1, D-2, D-3


@case("D-1", "new: <out>/ 0700, drill-root.key encrypted PKCS#8 0600 (no load without the passphrase), "
      "drill-root.pub = the key's point, 16-group fingerprint printed, passphrase asked twice and never printed")
def _d1(c):
    with Tmp() as d:
        e = Env(d)
        out = os.path.join(d, "root")
        ask = asker(PASS, PASS)
        r = dr(e.mod, ["new", "--out", out], card=object(), ask=ask)
        c(r["rc"] == 0, "new: " + desc(r))
        c(len(ask.prompts) == 2, "asked %d times" % len(ask.prompts))
        if r["rc"] != 0:
            return
        c(stat.S_IMODE(os.lstat(out).st_mode) == 0o700, "folder mode %o" % stat.S_IMODE(os.lstat(out).st_mode))
        c(sorted(os.listdir(out)) == ["drill-root.key", "drill-root.pub"], "files %s" % os.listdir(out))
        kp, pp = os.path.join(out, "drill-root.key"), os.path.join(out, "drill-root.pub")
        c(stat.S_IMODE(os.lstat(kp).st_mode) == 0o600, "key mode %o" % stat.S_IMODE(os.lstat(kp).st_mode))
        pem = open(kp, "rb").read()
        c(pem.startswith(b"-----BEGIN ENCRYPTED PRIVATE KEY-----"), "not an encrypted PKCS#8 PEM: %r" % pem[:40])
        try:
            serialization.load_pem_private_key(pem, password=None)
            c(False, "the key loads without a passphrase")
        except (TypeError, ValueError):
            c(True, "")
        k = root_key(out)
        pt = k.public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)
        txt = open(pp).read()
        c(re.fullmatch(r"[0-9a-f]{130}\n", txt) is not None, "pub file %r" % txt[:40])
        c(txt.strip() == pt.hex(), "drill-root.pub is not the key's point")
        fp = hashlib.sha256(pt).hexdigest()
        c(" ".join(fp[i:i + 4] for i in range(0, 64, 4)) in r["out"], "fingerprint groups not printed")
        c(PASS not in r["text"] and PASS.encode() not in pem, "the passphrase appears in the output or the key file")
        c(not [n for n in os.listdir(d) if ".tmp-" in n], "a temp folder is left: %s" % os.listdir(d))


@case("D-2", "new into an existing folder (or file) -> REFUSE exists; nothing asked; the original untouched")
def _d2(c):
    with Tmp() as d:
        e = Env(d)
        for kind in ("dir", "file"):
            out = os.path.join(d, "taken-" + kind)
            if kind == "dir":
                os.mkdir(out)
                open(os.path.join(out, "drill-root.key"), "w").write("earlier\n")
            else:
                open(out, "w").write("earlier\n")
            ask = asker(PASS, PASS)
            r = dr(e.mod, ["new", "--out", out], card=object(), ask=ask)
            c(r["rc"] == 1 and r["code"] == "exists", "%s: %s" % (kind, desc(r)))
            c(not ask.prompts, "%s: the passphrase was asked" % kind)
            got = open(os.path.join(out, "drill-root.key") if kind == "dir" else out).read()
            c(got == "earlier\n", "%s: changed" % kind)


@case("D-3", "endorse: key mode 0644, the key a symbolic link, drill-root.pub of another point, a wrong passphrase "
      "(D-3b) -> REFUSE root-key before the card is used; no E")
def _d3(c):
    with Tmp() as d:
        e = Env(d).with_root()
        kp, pp = os.path.join(e.root, "drill-root.key"), os.path.join(e.root, "drill-root.pub")
        good_pub = open(pp).read()
        variants = []

        def mode_644():
            os.chmod(kp, 0o644)
            return lambda: os.chmod(kp, 0o600)

        def other_pub():
            open(pp, "w").write(pivsim._pt(12345).hex() + "\n")
            return lambda: open(pp, "w").write(good_pub)

        def key_link():
            os.rename(kp, kp + ".real")
            os.symlink(kp + ".real", kp)
            return lambda: (os.remove(kp), os.rename(kp + ".real", kp))
        variants = [("key mode 0644", mode_644, PASS), ("pub another point", other_pub, PASS),
                    ("key is a symbolic link", key_link, PASS), ("D-3b wrong passphrase", lambda: (lambda: None),
                                                                  PASS + "x")]
        for name, setup, pw in variants:
            undo = setup()
            try:
                out = os.path.join(d, "E-" + re.sub(r"\W", "_", name))
                r = endorse(e.mod, e.root, out, pw=pw)
                c(r["rc"] == 1 and r["code"] == "root-key", "%s: %s" % (name, desc(r)))
                c(not os.path.lexists(out), "%s: E written" % name)
                c(not r["sim"].log, "%s: the card was used: %s" % (name, r["sim"].log[:3]))
            finally:
                undo()
        r = endorse(e.mod, e.root, os.path.join(d, "E-ok"))
        c(r["rc"] == 0, "harness: the restored root does not endorse: " + desc(r))


# ---------------------------------------------------------------- D-4, D-5, D-6, D-14 (the card)


@case("D-4", "the card's K is not --expect -> REFUSE fingerprint, no E, only 16 hex of each printed, RESET once")
def _d4(c):
    with Tmp() as d:
        e = Env(d).with_root()
        wrong = KFP[:-1] + ("0" if KFP[-1] != "0" else "1")
        out = os.path.join(d, "E")
        r = endorse(e.mod, e.root, out, expect=wrong)
        c(r["rc"] == 1 and r["code"] == "fingerprint", desc(r))
        c(not os.path.lexists(out), "E written")
        c(KFP not in r["text"] and wrong not in r["text"], "a whole fingerprint printed")
        c(KFP[:16] in r["text"], "the card's first 16 hex not printed")
        c(r["sim"].log.count("RESET") == 1 and not writes(r["sim"]), "RESET %d, writes %s" % (
            r["sim"].log.count("RESET"), writes(r["sim"])))


def meta9c(origin=1, policy=(3, 2), point=KPUB, alg=0x11):
    t = pivsim._tlv
    return t(0x01, bytes([alg])) + t(0x02, bytes(policy)) + t(0x03, bytes([origin])) + t(0x04, t(0x86, point))


@case("D-5", "F9 not chained to the pinned CA (f9-foreign) -> attestation; D-5b metadata says imported while ATTEST "
      "succeeds -> origin; D-5c attested policy not touch-always -> attestation; metadata policy or point differ "
      "-> metadata; no E")
def _d5(c):
    with Tmp() as d:
        e = Env(d).with_root()
        st_foreign = pivsim.provisioned_state(KS)
        der, k = pivsim.f9_material("f9-foreign")
        st_foreign["f9"] = {"cert": der.hex(), "key": "%064x" % k}
        variants = [("F9 foreign", card(st_foreign), "attestation"),
                    ("D-5b metadata origin imported", card(meta_override={0x9C: meta9c(origin=2)}), "origin"),
                    ("D-5c attested policy 03 01", card(att_ext={"policy": b"\x03\x01"}), "attestation"),
                    ("metadata policy 03 01", card(meta_override={0x9C: meta9c(policy=(3, 1))}), "metadata"),
                    ("metadata point another", card(meta_lie=True), "metadata")]
        for name, sim, want in variants:
            out = os.path.join(d, "E-" + re.sub(r"\W", "_", name))
            r = endorse(e.mod, e.root, out, sim=sim)
            c(r["rc"] == 1 and r["code"] == want, "%s: want %s, %s" % (name, want, desc(r)))
            c(not os.path.lexists(out), "%s: E written" % name)
            c(sim.log.count("RESET") == 1 and not writes(sim), "%s: RESET %d writes %s" % (
                name, sim.log.count("RESET"), writes(sim)))


@case("D-6", "PC/SC unavailable, no YubiKey, two YubiKeys, the card pulled mid-way -> refused, no E")
def _d6(c):
    with Tmp() as d:
        e = Env(d).with_root()
        for name, knobs, want in (("PC/SC unavailable", {"pcsc": False}, "pcsc-unavailable"),
                                  ("no YubiKey", {"present_at_start": False, "inserted_after": None}, "no-card"),
                                  ("two YubiKeys", {"cards": 2}, "two-keys"),
                                  ("pulled at the 3rd command", {"remove_at": 3}, "card-removed")):
            out = os.path.join(d, "E-" + re.sub(r"\W", "_", name))
            sim = card(**knobs)
            r = endorse(e.mod, e.root, out, sim=sim)
            c(r["rc"] == 1 and r["code"] == want, "%s: want %s, %s" % (name, want, desc(r)))
            c(not os.path.lexists(out), "%s: E written" % name)


@case("D-14", "attested serial != GET SERIAL, or its last 3 digits != --card-serial-tail -> REFUSE serial, no E")
def _d14(c):
    with Tmp() as d:
        e = Env(d).with_root()
        for name, sim, tail in (("attested serial differs", card(att_ext={"serial": 23456780}), TAIL),
                                ("tail differs", card(), "%03d" % ((int(TAIL) + 1) % 1000))):
            out = os.path.join(d, "E-" + re.sub(r"\W", "_", name))
            r = endorse(e.mod, e.root, out, sim=sim, tail=tail)
            c(r["rc"] == 1 and r["code"] == "serial", "%s: %s" % (name, desc(r)))
            c(not os.path.lexists(out), "%s: E written" % name)


# ---------------------------------------------------------------- D-7, D-8, D-9, D-10


def check_e_shape(c, e_raw, root65, what):
    t = cbor2.loads(e_raw)
    c(cbor2.dumps(t, canonical=True) == e_raw, "%s: E is not canonical" % what)
    c(isinstance(t, cbor2.CBORTag) and t.tag == 18 and len(t.value) == 4, "%s: not a COSE_Sign1" % what)
    prot, unprot, payload, sig = t.value
    c(prot == netobj.cb({1: -7, 3: CTYPE}), "%s: protected %r" % (what, prot))
    c(unprot == {}, "%s: unprotected %r" % (what, unprot))
    c(payload == netobj.cb({1: KPUB, 2: 1}), "%s: payload is not {1: K, 2: 1}" % what)
    s = int.from_bytes(sig[32:], "big")
    c(len(sig) == 64 and 0 < s <= N // 2, "%s: not a low-s 64-byte signature" % what)
    c(netobj.es256_verify(root65, sig_struct(prot, LABEL, payload), sig), "%s: does not verify under the root" % what)


@case(("D-7", "I-8"), "endorse: E written (0644, the step-8 rules hold, the card untouched but read, RESET once); "
      "release_sign.pre_sign over an rs_fixture image trusting the drill root (root <fpr> drill) passes R16 and R12 "
      "with this E; an E of another root -> R16 (I-8: rs_fixture takes an injected root and E)")
def _d7(c):
    with Tmp() as d:
        e = Env(d).with_root()
        out = os.path.join(d, "E.cbor")
        r = endorse(e.mod, e.root, out)
        c(r["rc"] == 0, "endorse: " + desc(r))
        if r["rc"] != 0:
            return
        root65 = root_pub(e.root)
        e_raw = open(out, "rb").read()
        c(stat.S_IMODE(os.lstat(out).st_mode) == 0o644, "E mode %o" % stat.S_IMODE(os.lstat(out).st_mode))
        check_e_shape(c, e_raw, root65, "E")
        c(not writes(r["sim"]) and r["sim"].log.count("RESET") == 1, "card: writes %s RESET %d" % (
            writes(r["sim"]), r["sim"].log.count("RESET")))
        for apdu in ("00f8000000", "00cb3fff055c035fff0100", "00f99c0000", "00f7009c00"):
            c(apdu in r["sim"].log, "APDU %s not sent" % apdu)
        groups = " ".join(KFP[i:i + 4] for i in range(0, 64, 4))
        c(groups in r["out"], "K fingerprint groups not printed")
        c(PASS not in r["text"], "the passphrase printed")
        # pre_sign in process (rs_fixture with the injected root and E)
        if not FWSRC:
            c(False, "FW_SRC is not set: the rs_fixture image cannot be built (never a skip)")
            return
        rsf = load_file("dr_rs_fixture", os.path.join(HERE, "rs_fixture.py"))
        c("root_pub" in rsf.KNOBS and "e_cbor" in rsf.KNOBS, "rs_fixture has no root_pub / e_cbor knobs (I-8)")
        rs = sys.modules["release_sign"]                 # the clone's, as the tool loaded it
        other = ec.derive_private_key(int.from_bytes(hashlib.sha256(b"dr another root").digest(), "big") % (N - 1)
                                      + 1, ec.SECP256R1())
        e_other = os.path.join(d, "E-other.cbor")
        open(e_other, "wb").write(make_e(other))
        for name, epath, want in (("the tool's E", out, None), ("an E of another root", e_other, "R16")):
            w = os.path.join(d, "fx-" + ("ok" if want is None else "other"))
            k = dict(rsf.KNOBS)
            k.update(records="git", root="drill", k="K_drill", classes="drill=drill", root_pub=root65.hex(),
                     e_cbor=epath)
            fx = rsf.build(w, FWSRC, k)
            git(fx["records"], "checkout", "-q", "drill")
            got = pre_sign(rs, fx, d, name)
            if want is None:
                c(got == "ok", "%s: pre_sign %s" % (name, got))
            else:
                c(got.startswith("Refuse " + want), "%s: want %s, pre_sign %s" % (name, want, got))
            pfx = open(fx["params"]).read()
            c("root %s drill" % hashlib.sha256(root65).hexdigest() in pfx, "%s: params lack the drill root" % name)


def pre_sign(rs, fx, d, name):
    home = os.path.join(d, "home-" + re.sub(r"\W", "_", name))
    os.makedirs(home)
    old = os.environ.get("HOME")
    os.environ["HOME"] = home
    ctx = None
    try:
        a = types.SimpleNamespace(fw=fx["fw"], batman=fx["bm"], artifacts=fx["art"], records=fx["records"], drill=True,
                                  log=None, out=os.path.join(d, "out"), commit=fx["C"], params=fx["params"],
                                  endorsement=os.path.join(fx["keys"], "E.cbor"), signer="piv", first_start=None)
        ctx = rs.Ctx(a)
        ctx.pin, ctx.version = fx["feed"], fx["version"]
        ctx.root65 = bytes.fromhex(ctx.rootfs_cat("usr/share/batman/release-root.pub").decode().strip())
        import tarfile
        with tarfile.open(os.path.join(fx["art"], "payload.tar.gz")) as tf:
            ctx.sums_bytes = tf.extractfile("SHA256SUMS").read()
        ctx.boot_total = os.path.getsize(os.path.join(fx["art"], "boot.img"))
        ctx.card, ctx.pin_given = card(), "123456"
        rs.pre_sign(ctx)
        if ctx.signer.pub65() != KPUB:
            return "signer is not K"
        return "ok"
    except rs.Refuse as x:
        return "Refuse %s" % x
    except rs.Nothing as x:
        return "Nothing %s" % x
    finally:
        if ctx is not None:
            shutil.rmtree(str(ctx.tmp), ignore_errors=True)
        if old is None:
            os.environ.pop("HOME", None)
        else:
            os.environ["HOME"] = old


@case("D-8", "--out exists -> REFUSE exists before the card or the key is touched; the file unchanged")
def _d8(c):
    with Tmp() as d:
        e = Env(d).with_root()
        out = os.path.join(d, "E.cbor")
        open(out, "wb").write(b"earlier")
        r = endorse(e.mod, e.root, out)
        c(r["rc"] == 1 and r["code"] == "exists", desc(r))
        c(open(out, "rb").read() == b"earlier", "overwritten")
        c(not r["sim"].log, "the card was used")


DRIVER = r'''
import importlib.util, json, os, signal, sys
sys.dont_write_bytecode = True
spec = json.load(open(sys.argv[1]))
def load(name, path):
    s = importlib.util.spec_from_file_location(name, path); m = importlib.util.module_from_spec(s)
    s.loader.exec_module(m); return m
pivsim = load("pivsim", spec["pivsim"])
tool = load("drill_root", spec["tool"])
real = os.fsync
def fsync(fd):
    path = os.readlink("/proc/self/fd/%d" % fd)
    if (spec["kill"] + ".tmp-") in path:
        os.kill(os.getpid(), signal.SIGTERM)
    return real(fd)
os.fsync = fsync
answers = list(spec["answers"])
sim = pivsim.PivSim(pivsim.provisioned_state(int(spec["ks"], 16)), present_at_start=True)
rc = tool.main(spec["argv"], card=sim, ask=lambda p: answers.pop(0), ca=pivsim.test_bundle())
print("DRIVER rc %r" % rc)
'''


def driver(d, tool, argv, answers, kill):
    sp = os.path.join(d, "driver-spec.json")
    json.dump({"pivsim": os.path.join(HERE, "pivsim.py"), "tool": tool_file(tool), "argv": argv, "answers": answers,
               "ks": "%064x" % KS, "kill": kill}, open(sp, "w"))
    dp = os.path.join(d, "driver.py")
    open(dp, "w").write(DRIVER)
    return subprocess.run([PY, "-B", dp, sp], capture_output=True, text=True)


@case("D-9", "TERM while E's temp file is written -> no E, only <E>.tmp-*; the rerun removes it and succeeds; a "
      "symbolic link with that name pattern is not followed or removed; the same for new's temp folder")
def _d9(c):
    with Tmp() as d:
        e = Env(d).with_root()
        out = os.path.join(d, "E.cbor")
        p = driver(d, e.tool, endorse_argv(e.root, out), [PASS], "E.cbor")
        c(p.returncode == -signal.SIGTERM, "the run was not ended by TERM: rc %s %s" % (p.returncode,
                                                                                         (p.stdout + p.stderr)[-300:]))
        left = [n for n in os.listdir(d) if n.startswith("E.cbor.tmp-")]
        c(not os.path.lexists(out), "E exists after TERM")
        c(len(left) == 1 and re.fullmatch(r"E\.cbor\.tmp-[0-9]+-[0-9a-f]{16}", left[0] if left else ""),
          "leftover %s" % left)
        target = os.path.join(d, "target")
        open(target, "w").write("not ours to delete\n")
        link = os.path.join(d, "E.cbor.tmp-1-%s" % ("ab" * 8))
        os.symlink(target, link)
        r = endorse(e.mod, e.root, out)
        c(r["rc"] == 0, "rerun: " + desc(r))
        c(os.path.isfile(out) and not os.path.islink(out), "no E after the rerun")
        c(not [n for n in left if os.path.lexists(os.path.join(d, n))], "the leftover was not removed")
        c(os.path.islink(link) and open(target).read() == "not ours to delete\n", "the link or its target changed")
        # new: TERM while the key file in the temp folder is synced
        rout = os.path.join(d, "root2")
        p = driver(d, e.tool, ["new", "--out", rout], [PASS, PASS], "root2")
        c(p.returncode == -signal.SIGTERM, "new: not ended by TERM: rc %s %s" % (p.returncode,
                                                                                 (p.stdout + p.stderr)[-300:]))
        left = [n for n in os.listdir(d) if n.startswith("root2.tmp-")]
        c(not os.path.lexists(rout) and len(left) == 1, "new after TERM: %s" % os.listdir(d))
        r = dr(e.mod, ["new", "--out", rout], card=object(), ask=asker(PASS, PASS))
        c(r["rc"] == 0 and os.path.isdir(rout), "new rerun: " + desc(r))
        c(not [n for n in os.listdir(d) if n.startswith("root2.tmp-")], "new: the leftover was not removed")


@case("D-10", "--expect upper case or 63 characters, --card-serial-tail of 2 or 4 digits -> rc 2, card untouched")
def _d10(c):
    with Tmp() as d:
        e = Env(d).with_root()
        for name, kw in (("upper case", {"expect": KFP.upper()}), ("63 characters", {"expect": KFP[:63]}),
                         ("tail 2 digits", {"tail": TAIL[1:]}), ("tail 4 digits", {"tail": "1" + TAIL}),
                         ("tail not digits", {"tail": "7a9"})):
            out = os.path.join(d, "E-" + re.sub(r"\W", "_", name))
            r = endorse(e.mod, e.root, out, **kw)
            c(r["rc"] == 2, "%s: %s" % (name, desc(r)))
            c(not r["sim"].log and not os.path.lexists(out), "%s: card used or E written" % name)


# ---------------------------------------------------------------- D-11, I-2, I-3 (E against the node's verifier)


@case("D-11", "the tool's E + an S by the card's K -> batman-relverify (drill root as the root) ok; the same E with "
      "high s, or as an indefinite-length array -> relverify refuses and verify_e refuses")
def _d11(c):
    with Tmp() as d:
        e = Env(d).with_root()
        out = os.path.join(d, "E.cbor")
        r = endorse(e.mod, e.root, out)
        c(r["rc"] == 0, "endorse: " + desc(r))
        if r["rc"] != 0:
            return
        root65, e_raw = root_pub(e.root), open(out, "rb").read()
        rc, txt = relverify(e_raw, root65, os.path.join(d, "rv-ok"))
        fpr = hashlib.sha256(root65).hexdigest()
        c(rc == 0 and ("root-fpr=" + fpr) in txt, "relverify on the tool's E: rc %s %s" % (rc, txt))
        for name, bad, rule in (("high s", high_s_of(e_raw), "low-s"), ("indefinite", indefinite(e_raw), "canonical")):
            rc, txt = relverify(bad, root65, os.path.join(d, "rv-" + name.replace(" ", "")))
            c(rc == 1, "relverify %s: rc %s %s" % (name, rc, txt))
            v = verify_e(e.mod, bad, root65)
            c(v[0] == "refused" and rule in v[1], "verify_e %s: %s" % (name, v))


@case("I-2", "every step-8 rule has a fault that only it catches: high s (n - s), payload {2:1, 1:K}, unprotected "
      "{4: h'78'}, label as tstr, a third protected key, protected not canonical, K off the curve, another root -> "
      "verify_e refuses naming the rule AND relverify refuses; the good E passes both")
def _i2(c):
    with Tmp() as d:
        e = Env(d).with_root()
        key, root65 = root_key(e.root), root_pub(e.root)
        off = b"\x04" + b"\x01" * 64
        other = ec.derive_private_key(0xD1, ec.SECP256R1())
        good = make_e(key)
        v = verify_e(e.mod, good, root65)
        c(v == ("ok", KPUB), "the good E: %s" % (v,))
        rc, txt = relverify(good, root65, os.path.join(d, "rv-good"))
        c(rc == 0, "relverify on the good E: rc %s %s" % (rc, txt))
        faults = [
            ("high s", make_e(key, high_s=True), "low-s"),
            ("payload {2:1, 1:K}", make_e(key, payload=b"\xa2\x02\x01\x01\x58\x41" + KPUB), "payload"),
            ("unprotected {4: h'78'}", make_e(key, unprot={4: b"x"}), "unprotected map"),
            ("label as tstr", make_e(key, label=LABEL.decode()), "does not verify"),
            ("a third protected key", make_e(key, prot=netobj.cb({1: -7, 3: CTYPE, 4: b"k"})), "protected header"),
            ("protected not canonical", make_e(key, prot=b"\xa2\x03\x6d" + CTYPE.encode() + b"\x01\x26"),
             "protected header"),
            ("K off the curve", make_e(key, k65=off), "payload"),
            ("another root", make_e(other), "does not verify"),
        ]
        for name, bad, rule in faults:
            v = verify_e(e.mod, bad, root65, None)
            c(v[0] == "refused" and rule in v[1], "verify_e %s: want '%s', %s" % (name, rule, v))
            rc, txt = relverify(bad, root65, os.path.join(d, "rv-" + re.sub(r"\W", "_", name)))
            c(rc == 1, "relverify %s: rc %s %s" % (name, rc, txt))
        # rules the node does not have: the serial is exactly 1, K is the card's K
        for name, bad, k65 in (("serial 2", make_e(key, serial=2), KPUB), ("serial True", make_e(key, payload=netobj.cb(
                {1: KPUB, 2: True})), KPUB), ("another K", make_e(key, k65=pivsim._pt(777)), KPUB)):
            v = verify_e(e.mod, bad, root65, k65)
            c(v[0] == "refused" and "payload" in v[1], "verify_e %s: %s" % (name, v))


@case("I-3", "the label is the bstr LABEL_RELKEY (relverify verifies the tool's E, a tstr label does not); protected "
      "and payload are each re-encoded canonically and compared byte for byte")
def _i3(c):
    with Tmp() as d:
        e = Env(d).with_root()
        key, root65 = root_key(e.root), root_pub(e.root)
        c(getattr(e.mod, "LABEL", None) == LABEL or getattr(sys.modules.get("release_sign"), "LABEL_RELKEY",
                                                                 None) == LABEL, "no bstr label constant")
        out = os.path.join(d, "E.cbor")
        r = endorse(e.mod, e.root, out)
        c(r["rc"] == 0, "endorse " + desc(r))
        if r["rc"] == 0:
            rc, txt = relverify(open(out, "rb").read(), root65, os.path.join(d, "rv"))
            c(rc == 0, "relverify: rc %s %s" % (rc, txt))
        # payload with K as an indefinite-length bstr: decodes to the same map, not canonical
        pl = b"\xa2\x01\x5f\x58\x41" + KPUB + b"\xff\x02\x01"
        v = verify_e(e.mod, make_e(key, payload=pl), root65)
        c(v[0] == "refused" and "payload" in v[1] and "canonical" in v[1], "indefinite payload bstr: %s" % (v,))
        prot = b"\xa2\x01\x38\x06\x03\x6d" + CTYPE.encode()            # -7 as a 2-byte head: not the shortest
        v = verify_e(e.mod, make_e(key, prot=prot), root65)
        c(v[0] == "refused" and "protected header" in v[1] and "canonical" in v[1], "long-form -7: %s" % (v,))


# ---------------------------------------------------------------- D-12, D-13, I-4, I-9 (params, the tool pin, the wrapper)


@case("D-12", "params with a `root … prod` line (any, or the drill root's own fingerprint) -> REFUSE params, before "
      "the passphrase or the card")
def _d12(c):
    with Tmp() as d:
        e = Env(d).with_root()
        base = open(os.path.join(BM, "scripts", "release-sign.params")).read()
        fpr = hashlib.sha256(root_pub(e.root)).hexdigest()
        for name, line in (("another prod root", "root %s prod\n" % ("ab" * 32)),
                           ("the drill root listed prod", "root %s prod\n" % fpr)):
            dd = os.path.join(d, re.sub(r"\W", "_", name))
            os.makedirs(dd)
            tool = make_clone(dd, params=base + line)
            mod = load_tool(tool)
            out = os.path.join(dd, "E")
            sim = card()
            ask = asker(PASS)
            r = dr(mod, endorse_argv(e.root, out), card=sim, ask=ask, ca=pivsim.test_bundle())
            c(r["rc"] == 1 and r["code"] == "params", "%s: %s" % (name, desc(r)))
            c(not ask.prompts and not sim.log and not os.path.lexists(out), "%s: asked, card used or E" % name)
        e.mod = load_tool(e.tool)
        r = endorse(e.mod, e.root, os.path.join(d, "E-ok"))
        c(r["rc"] == 0, "harness: the clean params do not endorse: " + desc(r))


def pin_run(tool, rootdir, out):
    """the tool as a program (no seam): rc, output. It stops at the tool pin, or (pin passed) at a later refusal."""
    p = subprocess.run([PY, "-B", tool_file(tool)] + endorse_argv(rootdir, out), capture_output=True, text=True,
                       start_new_session=True, stdin=subprocess.DEVNULL)
    return p.returncode, p.stdout + p.stderr


def one_byte(path):
    open(path, "ab").write(b"#")


@case("D-13", "the tool's clone: clean on origin/main passes the pin (prints it); a change not committed, an "
      "untracked file, HEAD not on origin/main -> REFUSE tool-pin before anything else")
def _d13(c):
    with Tmp() as d:
        variants = [("clean", None),
                    ("drill-root.py changed, not committed", lambda t: one_byte(tool_file(t))),
                    ("an untracked file", lambda t: open(os.path.join(t, "scripts", "x.txt"), "w").write("x\n")),
                    ("HEAD not on origin/main", lambda t: (open(os.path.join(t, "README"), "w").write("x\n"),
                                                           git(t, "add", "-A"), git(t, "commit", "-q", "-m", "x")))]
        for name, change in variants:
            dd = os.path.join(d, re.sub(r"\W", "_", name))
            os.makedirs(dd)
            tool = make_clone(dd)
            if change:
                change(tool)
            rc, txt = pin_run(tool, os.path.join(dd, "no-root"), os.path.join(dd, "E"))
            if change is None:
                head = git(tool, "rev-parse", "HEAD")
                c(rc == 1 and "REFUSE tool-pin" not in txt and head[:12] in txt, "clean: rc %s %s" % (rc, txt[-300:]))
            else:
                c(rc == 1 and "REFUSE tool-pin:" in txt, "%s: rc %s %s" % (name, rc, txt[-300:]))


@case("I-4", "the pin compares the running files with HEAD (not only `git status`): scripts/lib/ksetup.py or "
      "drill-root.py changed by one byte behind `git update-index --assume-unchanged` (status clean) -> REFUSE "
      "tool-pin; the same change without the flag -> tool-pin too")
def _i4(c):
    with Tmp() as d:
        for name, rel, hide in (("ksetup.py, not committed", "scripts/lib/ksetup.py", False),
                                ("ksetup.py, assume-unchanged", "scripts/lib/ksetup.py", True),
                                ("drill-root.py, assume-unchanged", "scripts/drill-root.py", True)):
            dd = os.path.join(d, re.sub(r"\W", "_", name))
            os.makedirs(dd)
            tool = make_clone(dd)
            if hide:
                git(tool, "update-index", "--assume-unchanged", rel)
            one_byte(os.path.join(tool, rel))
            if hide:
                c(git(tool, "status", "--porcelain") == "", "%s: harness: status is not clean" % name)
            rc, txt = pin_run(tool, os.path.join(dd, "no-root"), os.path.join(dd, "E"))
            c(rc == 1 and "REFUSE tool-pin:" in txt, "%s: rc %s %s" % (name, rc, txt[-300:]))


def wrapper_home(d):
    home = os.path.join(d, "home")
    store = os.path.join(home, ".batman-release")
    os.makedirs(store, mode=0o700)
    os.chmod(home, 0o755)
    os.chmod(store, 0o700)
    os.symlink(os.path.dirname(os.path.dirname(os.path.abspath(PY))), os.path.join(store, "venv"))
    return home


def wrap(tool, home, args, env=None):
    e = {"HOME": home, "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "C"}
    e.update(env or {})
    p = subprocess.run(["sh", os.path.join(tool, "scripts", "release-sign.sh"), "drill-root"] + list(args), env=e,
                       capture_output=True, text=True, start_new_session=True, stdin=subprocess.DEVNULL)
    return p.returncode, p.stdout + p.stderr


@case("I-9", "release-sign.sh drill-root: show runs the tool (python -I, env -i); new without a terminal -> REFUSE "
      "no-tty after the pin (nothing from stdin or the environment); a test seam or a *_CA variable -> rc 2; a "
      "world-writable file in scripts/ -> REFUSE E1 before Python")
def _i9(c):
    with Tmp() as d:
        e = Env(d).with_root()
        home = wrapper_home(d)
        rc, txt = wrap(e.tool, home, ["show", "--root", e.root])
        fpr = hashlib.sha256(root_pub(e.root)).hexdigest()
        c(rc == 0 and fpr in txt, "show through the wrapper: rc %s %s" % (rc, txt[-300:]))
        out = os.path.join(d, "root-w")
        rc, txt = wrap(e.tool, home, ["new", "--out", out], env={"DRILL_ROOT_PASSPHRASE": PASS})
        c(rc == 1 and "REFUSE no-tty:" in txt and not os.path.lexists(out), "new without a tty: rc %s %s" % (
            rc, txt[-300:]))
        for var in ("RELEASE_SIGN_CARD", "RELEASE_SIGN_FAIL_AT", "DRILL_CA"):
            rc, txt = wrap(e.tool, home, ["show", "--root", e.root], env={var: "/tmp/x"})
            c(rc == 2 and var in txt, "%s: rc %s %s" % (var, rc, txt[-300:]))
        ww = os.path.join(e.tool, "scripts", "lib", "ksetup.py")
        os.chmod(ww, 0o666)
        try:
            rc, txt = wrap(e.tool, home, ["show", "--root", e.root])
        finally:
            os.chmod(ww, 0o644)
        c(rc == 1 and "REFUSE E1:" in txt, "world-writable ksetup.py: rc %s %s" % (rc, txt[-300:]))
        c(not [p for p in os.listdir(os.path.join(e.tool, "scripts", "lib")) if p == "__pycache__"],
          "the wrapper left bytecode in the clone")


# ---------------------------------------------------------------- I-5, I-6, I-7


@case("I-5", "main(ask=…) or main(ca=…) without card= raises ValueError; no command-line option carries a "
      "passphrase (rc 2); the program without a terminal refuses no-tty even with a passphrase on stdin and in the "
      "environment")
def _i5(c):
    with Tmp() as d:
        e = Env(d)
        for kw in ({"ask": asker(PASS, PASS)}, {"ca": pivsim.test_bundle()}):
            try:
                e.mod.main(["new", "--out", os.path.join(d, "x")], **kw)
                c(False, "%s without card= did not raise" % list(kw))
            except ValueError:
                c(True, "")
            except Exception as x:  # noqa: BLE001
                c(False, "%s without card=: %r" % (list(kw), x))
        c(not os.path.lexists(os.path.join(d, "x")), "a folder was made")
        for opt in ("--passphrase", "--password", "--pass"):
            r = dr(e.mod, ["new", "--out", os.path.join(d, "y"), opt, PASS], card=object(), ask=asker(PASS, PASS))
            c(r["rc"] == 2 and not os.path.lexists(os.path.join(d, "y")), "%s: %s" % (opt, desc(r)))
        p = subprocess.run([PY, "-B", tool_file(e.tool), "new", "--out", os.path.join(d, "z")], input=PASS + "\n" + PASS
                           + "\n", capture_output=True, text=True, start_new_session=True,
                           env=dict(os.environ, DRILL_ROOT_PASSPHRASE=PASS, PASSPHRASE=PASS))
        c(p.returncode == 1 and "REFUSE no-tty:" in p.stderr and not os.path.lexists(os.path.join(d, "z")),
          "no terminal: rc %s %s" % (p.returncode, (p.stdout + p.stderr)[-300:]))


@case("I-6", "a passphrase of 19 characters, two different entries, or 256 bytes -> rc 2, nothing written; 20 "
      "characters -> done")
def _i6(c):
    with Tmp() as d:
        e = Env(d)
        for name, a, b, rc in (("19 characters", "x" * 19, "x" * 19, 2), ("entries differ", PASS, PASS + "!", 2),
                               ("256 bytes", "y" * 256, "y" * 256, 2), ("20 characters", "z" * 20, "z" * 20, 0)):
            out = os.path.join(d, re.sub(r"\W", "_", name))
            r = dr(e.mod, ["new", "--out", out], card=object(), ask=asker(a, b))
            c(r["rc"] == rc, "%s: want rc %d, %s" % (name, rc, desc(r)))
            c(os.path.isdir(out) == (rc == 0), "%s: folder %s" % (name, os.path.lexists(out)))
            c(a not in r["text"], "%s: the passphrase printed" % name)


@case("I-7", "end-check (read-only): in D3 (params `root <fpr> drill`, release-root.fpr = it, firmware "
      "keys/release-root.pub = the point, a node still on the drill root) -> rc 1 naming each; in D4 -> rc 0; each "
      "single leftover alone -> rc 1")
def _i7(c):
    with Tmp() as d:
        e = Env(d).with_root()
        pt = root_pub(e.root)
        fpr = hashlib.sha256(pt).hexdigest()
        t_hex = open(os.path.join(BM, "tests", "keys", "T.pub")).read().strip()
        base = open(os.path.join(BM, "scripts", "release-sign.params")).read()

        def tree(name, params="", fpr_file=False, fw_pub=False, node=False):
            b, f = os.path.join(d, name, "bm"), os.path.join(d, name, "fw")
            os.makedirs(os.path.join(b, "scripts"))
            os.makedirs(os.path.join(b, "tests", "keys"))
            os.makedirs(os.path.join(f, "keys"))
            open(os.path.join(b, "scripts", "release-sign.params"), "w").write(base + params)
            open(os.path.join(b, "tests", "keys", "T.pub"), "w").write(t_hex + "\n")
            if fpr_file:
                open(os.path.join(b, "scripts", "release-root.fpr"), "w").write(fpr + "\n")
            if fw_pub:
                open(os.path.join(f, "keys", "release-root.pub"), "w").write(pt.hex() + "\n")
                open(os.path.join(f, "keys", "release-min-serial"), "w").write("1\n")
            nf = os.path.join(d, name, "node1.pub")
            open(nf, "w").write((pt.hex() if node else t_hex) + "\n")
            return ["end-check", "--batman", b, "--fw", f, "--fpr", fpr, "--node-root", nf]

        snap = lambda p: sorted((str(q), os.stat(q).st_mtime_ns) for q in __import__("pathlib").Path(p).rglob("*"))  # noqa: E731
        d3 = tree("d3", params="root %s drill\ndev-allowed-root %s\n" % (fpr, fpr), fpr_file=True, fw_pub=True,
                  node=True)
        before = snap(os.path.join(d, "d3"))
        r = dr(e.mod, d3)
        c(r["rc"] == 1, "D3: %s" % desc(r))
        for word in ("params", "release-root.fpr", "keys/release-root.pub", "node1.pub"):
            c(word in r["text"], "D3: %s not named: %s" % (word, r["text"][-400:]))
        c(snap(os.path.join(d, "d3")) == before, "end-check changed a file")
        r = dr(e.mod, tree("d4"))
        c(r["rc"] == 0 and "end-check ok" in r["text"], "D4: %s" % desc(r))
        for name, kw in (("only the params line", {"params": "root %s drill\n" % fpr}),
                         ("only dev-allowed-root", {"params": "dev-allowed-root %s\n" % fpr}),
                         ("only release-root.fpr", {"fpr_file": True}), ("only the firmware pub", {"fw_pub": True}),
                         ("only a node", {"node": True})):
            r = dr(e.mod, tree(re.sub(r"\W", "_", name), **kw))
            c(r["rc"] == 1, "%s: %s" % (name, desc(r)))


# ---------------------------------------------------------------- show, the contract


@case("I-9", "show --root: the fingerprint as 16 groups, the 64-hex line for release-root.fpr, the 130-hex point")
def _show(c):
    with Tmp() as d:
        e = Env(d).with_root()
        pt = root_pub(e.root)
        fpr = hashlib.sha256(pt).hexdigest()
        r = dr(e.mod, ["show", "--root", e.root])
        c(r["rc"] == 0, desc(r))
        c(" ".join(fpr[i:i + 4] for i in range(0, 64, 4)) in r["out"] and re.search(r"(?m)\b%s\b" % fpr, r["out"])
          and pt.hex() in r["out"], "show: %s" % r["out"][-400:])


def main():
    for row, name, fn in CASES:
        c = Check()
        try:
            fn(c)
        except BaseException as x:  # noqa: BLE001 — a crash is a FAIL of that case
            c.bad.append("crash: %s" % "".join(traceback.format_exception_only(type(x), x)).strip()[:300])
        if c.n == 0 and not c.bad:
            c.bad.append("no assertion ran")
        for r in (row if isinstance(row, tuple) else (row,)):
            rec(r, name, not c.bad, "; ".join(c.bad)[:900])
    try:
        with Tmp() as d:
            mod = load_tool(make_clone(d))
            got = set(getattr(mod, "CODES", ()))
            rec("CONTRACT", "CODES is the frozen refusal list", got == CODES, "diff %s" % (got ^ CODES))
    except Exception as x:  # noqa: BLE001
        rec("CONTRACT", "CODES is the frozen refusal list", False, repr(x)[:200])
    covered = {r for r, *_ in results}
    for row in ROWS:
        if row not in covered:
            rec(row, "row has a case", False, "no case written for this row")
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why and not ok else ""))
    trace = [r for r in results if r[0] in ROWS]
    tbad = [r for r in trace if not r[2]]
    print("drill-root-405: %d pass, %d fail, %d run; trace rows %d/%d cases pass over %d rows" % (
        len(results) - len(bad), len(bad), len(results), len(trace) - len(tbad), len(trace),
        len({r[0] for r in trace})))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
