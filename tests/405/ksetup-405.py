#!/usr/bin/env python3
"""tests/405/ksetup-405.py (KS) — #405 B signing host: k-setup, scripts/lib/ksetup.py, which makes the signing key K
on a factory YubiKey and checks the attestation, driven white-box against tests/405/pivsim.py and the TEST CA in
tests/405/fixtures/ksetup-ca (make-ca.py; no Yubico private material exists or is needed). Trace: the #405 B
signing-host table, rows KS-1…KS-5b, KS-6a, KS-6b (KS part), KS-7, KS-8, KS-9, KS-11b, KS-13, KS-14, KS-15, CK-1b,
CK-1c, PV-14 (KS part), SIM-1 (KS part). KS-6a and CK-1b are white-box here (not wrapper black-box) because a CI
black-box would need a real card's attestation, which carries the key's serial. Written BEFORE the code; the negative
control is tests/405/ksetup-405.pre-<commit>.txt.

Contract fixed here (design §3.5 gives the steps; names and codes are fixed by this test):
  import        ksetup (and yubico_ca for KS-11b) from <this tree>/scripts/lib. Test-harness switch only:
                PIVCARD_LIB_DIR=<dir> puts <dir> first.
  refusal       ksetup.Refused(Exception) with .code in ksetup.CODES, exactly: host pcsc-unavailable card-present
                insert-timeout two-keys hid-present busy bad-new-pin not-factory firmware-too-old f9-not-yubico
                mgm-auth bad-status bad-response attestation exists card-removed interrupted.
                f9-not-yubico says "another YubiKey"; a failed RESET says "unplug the YubiKey now".
  run           ksetup.run(transport, ca_bundle, clock, *, ask_pin, ask_puk, out_dir, kind, tool_pin, events, say,
                hid_state, host_check, rng=None, insert_timeout=120.0, busy_timeout=10.0) -> pathlib.Path of the
                folder it made. Order: host_check() (None = clean, a string = the reason -> host; nothing else runs);
                readers() (fails -> pcsc-unavailable; a YubiKey listed -> card-present); ask_pin(prompt) twice and
                ask_puk(prompt) twice: equal, 6-8 printable ASCII, PIN != 123456, PUK != the factory PUK, PIN != PUK
                (-> bad-new-pin, no card command); insert wait as pivcard; hid_state() after insertion, before connect;
                ONE connect(exclusive=True) for everything up to the RESET; SELECT; before any write: GET SERIAL,
                metadata 80 and 81 factory with limit and remaining 3, 9B factory with algorithm 0A (3DES ->
                firmware-too-old), 9C empty (6A88), F9 (GET DATA 5FFF01) chains to a pinned root by one of the two
                shapes (-> f9-not-yubico); anything else -> not-factory. Then mutual authentication with the factory
                management key, the card's 82 answer checked (-> mgm-auth); SET MGM KEY (rng(24)); CHANGE REFERENCE
                80 and 81; GENERATE 9C (P-256, PIN always, touch always); ATTEST 9C; metadata 80 81 9B 9C again;
                disconnect(reset=True) exactly once (False -> say "unplug the YubiKey now", event reset-failed).
                Verify (-> attestation, no output): the shape for the firmware in the attestation's .3.3
                (>= 5.7.4: F9 <- piv_intermediates <- attestation_intermediates <- roots; 5.7.0-5.7.3: F9 <-
                legacy_roots), every issuer has the CA flag, "other" is never used; GENERATE point = attestation
                point = 9C metadata point; .3.8 = 03 02; .3.7 = GET SERIAL; .3.3 >= 5.7.0; 9C origin generated;
                80 81 9B not factory; 80 81 limit 3. Output: <out_dir>/k-setup-<first 16 hex of the fingerprint>/
                (exists -> exists) with k.pub (the 65-byte point, hex, one line), attestation.pem (9C attestation
                then F9), record.json {"kind", "time" (ISO 8601 from clock.time()), "firmware" "a.b.c", "tool_pin"},
                written in <out_dir>/.k-setup-<fp16>.tmp/, fsync'ed, then renamed; a leftover .tmp of that name is
                removed first. say(): the fingerprint as 16 groups, the serial's last 3 digits, "paper", "unplug",
                and the next step naming the root computer ("root").
  check         ksetup.check(folder, *, expect, ca_bundle, clock) -> the 64-hex fingerprint (step 10 again on the
                folder, no card: chain shape for the attested firmware, CA flags, .3.8 = 03 02, .3.3 >= 5.7.0,
                k.pub = the attested point, all three files present); any mismatch, a file missing or unreadable,
                or fingerprint != expect -> Refused (code attestation). Never any other exception type.
  fingerprint   ksetup.fingerprint(pub65) = sha256(65-byte point) hex (docs/signing-keys.md "Fingerprint
                formats"); ksetup.fingerprint_groups(pub65) = 16 groups of 4 lowercase hex joined by one space.
  ca_bundle     {"roots", "attestation_intermediates", "piv_intermediates", "legacy_roots", "other"} -> list of DER.
                yubico_ca.load() returns that shape with the real Yubico certificates, each checked against its
                SHA-256 constant (a changed byte -> ValueError).
  secrets       new PIN, PUK and management key appear in no say() line, exception, event, stdout/stderr or file.
Needs: PYTHON with cryptography (WSL: ~/venv-219/bin/python). Zero cases run = FAIL.
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import pathlib
import re
import shutil
import sys
import tempfile
import time
import traceback

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
LIB = os.path.join(BM, "scripts", "lib")
for d in ([LIB] + ([os.environ["PIVCARD_LIB_DIR"]] if os.environ.get("PIVCARD_LIB_DIR") else [])):
    sys.path.insert(0, d)

_spec = importlib.util.spec_from_file_location("pivsim", os.path.join(HERE, "pivsim.py"))
pivsim = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(pivsim)

from cryptography import x509  # noqa: E402
from cryptography.hazmat.primitives import serialization  # noqa: E402

try:
    import ksetup
    MISSING = None
except ImportError as _x:
    ksetup, MISSING = None, "module missing: scripts/lib/ksetup.py (%s)" % _x

CODES = {"host", "pcsc-unavailable", "card-present", "insert-timeout", "two-keys", "hid-present", "busy",
         "bad-new-pin", "not-factory", "firmware-too-old", "f9-not-yubico", "mgm-auth", "bad-status", "bad-response",
         "attestation", "exists", "card-removed", "interrupted"}
ROWS = ["KS-1", "KS-2a", "KS-2b", "KS-2c", "KS-14", "KS-13", "KS-3a", "KS-3b", "KS-3c", "KS-3d", "KS-4", "KS-5a",
        "KS-5b", "KS-6a", "KS-6b", "KS-7", "KS-8", "KS-9", "KS-11b", "KS-15", "CK-1b", "CK-1c", "PV-14", "SIM-1"]
N = pivsim.P256_N
G = int.from_bytes(hashlib.sha256(b"ksetup-405 generated K").digest(), "big") % (N - 1) + 1
G2 = int.from_bytes(hashlib.sha256(b"ksetup-405 another K").digest(), "big") % (N - 1) + 1
GPUB, G2PUB = pivsim._pt(G), pivsim._pt(G2)
FP, FP2 = hashlib.sha256(GPUB).hexdigest(), hashlib.sha256(G2PUB).hexdigest()
NEW_PIN, NEW_PUK = "246813", "97531864"
TOOL_PIN = "0123456789abcdef0123456789abcdef01234567"
WRITES = ("0024", "00ffffff", "0047")
results = []
CASES = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why))


def case(row, name, needs=("ksetup",)):
    def deco(fn):
        CASES.append((row, name, fn, needs))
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


def rng_stream(seed=b"ksetup-405 rng"):
    state = {"n": 0, "out": []}

    def rng(n):
        b = b""
        while len(b) < n:
            b += hashlib.sha256(seed + state["n"].to_bytes(4, "big")).digest()
            state["n"] += 1
        state["out"].append(b[:n])
        return b[:n]
    rng.state = state
    return rng


def factory(fw=(5, 7, 4), f9="f9-good", **over):
    st = pivsim.factory_state(fw=fw, f9=f9)
    st.update(over)
    return st


def sim_for(state=None, **knobs):
    knobs.setdefault("gen_scalar", G)
    return pivsim.PivSim(state or factory(), **knobs)


def go(sim, out_dir, pins=None, puks=None, bundle=None, host=None, kind="drill", rng=None, **kw):
    pins = list(pins if pins is not None else [NEW_PIN, NEW_PIN])
    puks = list(puks if puks is not None else [NEW_PUK, NEW_PUK])
    out = {"says": [], "events": [], "pin_asks": 0, "puk_asks": 0, "path": None, "exc": None, "other": None,
           "rng": rng or rng_stream()}

    def ask_pin(_p):
        out["pin_asks"] += 1
        return pins.pop(0) if pins else NEW_PIN

    def ask_puk(_p):
        out["puk_asks"] += 1
        return puks.pop(0) if puks else NEW_PUK

    o, e = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(o), contextlib.redirect_stderr(e):
        try:
            out["path"] = ksetup.run(sim, bundle or pivsim.test_bundle(), sim.clock, ask_pin=ask_pin, ask_puk=ask_puk,
                                     out_dir=str(out_dir), kind=kind, tool_pin=TOOL_PIN,
                                     events=lambda k, d: out["events"].append((k, d)), say=out["says"].append,
                                     hid_state=sim.hid_state, host_check=host or (lambda: None), rng=out["rng"], **kw)
        except ksetup.Refused as x:
            out["exc"] = x
        except BaseException as x:  # noqa: BLE001 — reported by the case (PowerCut lands here on purpose)
            out["other"] = x
    out["stdout"], out["stderr"] = o.getvalue(), e.getvalue()
    out["text"] = "\n".join(out["says"]) + "\n" + (str(out["exc"]) if out["exc"] else "")
    return out


def code(out):
    if out["exc"] is not None:
        return out["exc"].code
    return "done" if out["path"] else repr(out["other"])


def outputs(d):
    return sorted(str(p.relative_to(d)) for p in pathlib.Path(d).rglob("*"))


def no_output(c, d, what):
    got = [p for p in outputs(d) if "k-setup-" in p and not p.startswith(".")]
    c(not got, "%s: output written: %s" % (what, got))
    c(not list(pathlib.Path(d).rglob("k.pub")), "%s: a k.pub exists" % what)


def writes(sim):
    return [x for x in sim.log if x.startswith(WRITES)]


def refused_before_write(c, out, sim, d, want, what=""):
    c(code(out) == want, "%s want %s, got %s" % (what, want, code(out)))
    if out["exc"] is not None:
        c(out["exc"].code in CODES, "%s code %r not in the frozen list" % (what, out["exc"].code))
    c(not sim.writes and not writes(sim), "%s writes %s" % (what, sim.writes or writes(sim)))
    no_output(c, d, what)


class Tmp:
    def __enter__(self):
        self.d = tempfile.mkdtemp(prefix="ksetup-405.")
        return self.d

    def __exit__(self, *a):
        shutil.rmtree(self.d, ignore_errors=True)


def certs_of(pem_bytes):
    return x509.load_pem_x509_certificates(pem_bytes)


def check_result(folder, expect):
    """-> ("ok", fp) | ("refused", code) | ("other", repr) for ksetup.check on a folder."""
    try:
        return ("ok", ksetup.check(str(folder), expect=expect, ca_bundle=pivsim.test_bundle(),
                                   clock=pivsim.FakeClock()))
    except ksetup.Refused as x:
        return ("refused", x.code)
    except Exception as x:  # noqa: BLE001 — a wrong exception type is a finding
        return ("other", repr(x)[:200])


# ---------------------------------------------------------------- KS-1, CK-1c


@case("KS-1", "factory card -> folder with k.pub, attestation.pem, record.json; card left with new PIN/PUK/mgm, "
      "9C generated always/always; prints fingerprint, serial tail, paper, unplug, root; check() passes")
def _ks1(c):
    with Tmp() as d:
        s = sim_for()
        out = go(s, d)
        c(code(out) == "done", "got %s" % code(out))
        if not out["path"]:
            return
        p = pathlib.Path(out["path"])
        c(p.parent == pathlib.Path(d) and p.name == "k-setup-" + FP[:16], "folder %s" % p)
        c(sorted(x.name for x in p.iterdir()) == ["attestation.pem", "k.pub", "record.json"], "files %s" % (
            sorted(x.name for x in p.iterdir())))
        c(bytes.fromhex((p / "k.pub").read_text().strip()) == GPUB, "k.pub is not the generated point")
        cs = certs_of((p / "attestation.pem").read_bytes())
        c(len(cs) == 2, "attestation.pem holds %d certs" % len(cs))
        if len(cs) == 2:
            c(cs[0].public_key().public_bytes(serialization.Encoding.X962,
                                              serialization.PublicFormat.UncompressedPoint) == GPUB, "9C cert key")
            c(cs[1].public_bytes(serialization.Encoding.DER) == bytes.fromhex(s.st["f9"]["cert"]), "second is not F9")
        r = json.loads((p / "record.json").read_text())
        c(r.get("kind") == "drill" and r.get("firmware") == "5.7.4" and r.get("tool_pin") == TOOL_PIN,
          "record %s" % r)
        c(isinstance(r.get("time"), str) and r["time"].startswith("2026-"), "record time %r" % r.get("time"))
        st = s.st
        c(st["pin"] == NEW_PIN and st["puk"] == NEW_PUK, "PIN/PUK not changed on the card")
        c(bytes.fromhex(st["mgm"]) != pivsim.DEFAULT_MGM and bytes.fromhex(st["mgm"]) in out["rng"].state["out"],
          "management key not from rng(24)")
        c(st["slot9c"] and st["slot9c"]["origin"] == 1 and (st["slot9c"]["pin_policy"], st["slot9c"]["touch_policy"])
          == (3, 2), "9C %s" % st["slot9c"])
        groups = " ".join(FP[i:i + 4] for i in range(0, 64, 4))
        t = out["text"].lower()
        c(groups in t, "fingerprint groups not printed")
        c("789" in t and "paper" in t and "unplug" in t and "root" in t, "say(): %r" % out["says"])
        c(check_result(p, FP) == ("ok", FP), "check() round trip: %s" % (check_result(p, FP),))


@case("KS-1", "the card k-setup leaves signs with pivcard and the new PIN", needs=("ksetup", "pivcard"))
def _ks1b(c):
    import pivcard
    with Tmp() as d:
        s = sim_for()
        out = go(s, d)
        c(code(out) == "done", "k-setup %s" % code(out))
        s.unplug()
        s2 = pivsim.PivSim(s.st, inserted_after=1.0, clock=s.clock)
        sig = pivcard.sign(s2, k_pub65=GPUB, msg=b"ks-1", ask_pin=lambda _p: NEW_PIN, hid_state=s2.hid_state,
                           events=lambda k, d_: None, clock=s2.clock, say=lambda _s: None)
        c(len(sig) == 64, "signature %r" % sig)


@case("CK-1c", "fingerprint = sha256 of the 65-byte point (docs/signing-keys.md K_test row); 16 groups of 4")
def _ck1c(c):
    kt = bytes.fromhex(open(os.path.join(BM, "tests", "keys", "K_test.pub")).read().strip())
    doc = open(os.path.join(BM, "docs", "signing-keys.md"), encoding="utf-8").read()
    m = re.search(r"^\| K_test \|.*\| ([0-9a-f]{64}) \|$", doc, re.M)
    c(m is not None, "K_test row not found in docs/signing-keys.md")
    if m:
        c(ksetup.fingerprint(kt) == m.group(1), "fingerprint(K_test) %s != docs %s" % (ksetup.fingerprint(kt),
                                                                                      m.group(1)))
    g = ksetup.fingerprint_groups(GPUB)
    c(re.fullmatch(r"([0-9a-f]{4} ){15}[0-9a-f]{4}", g) is not None, "groups %r" % g)
    c(g.replace(" ", "") == FP, "groups do not join to the fingerprint")


# ---------------------------------------------------------------- KS-2, KS-14, KS-13: before the first write


@case("KS-2a", "PIN, PUK or management key not factory -> not-factory, no write")
def _ks2a(c):
    for name, over in (("PIN", {"pin": "111111"}), ("PUK", {"puk": "11111111"}),
                       ("mgm", {"mgm": hashlib.sha256(b"x").digest()[:24].hex()})):
        with Tmp() as d:
            s = sim_for(factory(**over))
            refused_before_write(c, go(s, d), s, d, "not-factory", name)


@case("KS-2b", "PIN or PUK limit 255 with the factory flag still set, or a try used -> not-factory, no write")
def _ks2b(c):
    for name, over in (("PIN", {"pin_limit": 255, "pin_left": 255}), ("PUK", {"puk_limit": 255, "puk_left": 255}),
                       ("PIN tries used", {"pin_left": 2})):
        with Tmp() as d:
            s = sim_for(factory(**over))
            refused_before_write(c, go(s, d), s, d, "not-factory", name)


@case("KS-2c", "9C already holds a key -> not-factory, no write")
def _ks2c(c):
    with Tmp() as d:
        s = sim_for(factory(slot9c={"scalar": "%064x" % 12345, "origin": 1, "pin_policy": 3, "touch_policy": 2}))
        refused_before_write(c, go(s, d), s, d, "not-factory")


@case("KS-14", "firmware 5.4.3 (9B is 3DES) -> firmware-too-old, no write")
def _ks14(c):
    with Tmp() as d:
        s = sim_for(factory(fw=(5, 4, 3), f9="f9-legacy"))
        out = go(s, d)
        refused_before_write(c, out, s, d, "firmware-too-old")


@case("KS-13", "new PIN / PUK rules -> bad-new-pin before any card command")
def _ks13(c):
    vectors = [
        ("PIN twice differs", ["246813", "246814"], None),
        ("PIN 5 long", ["24681", "24681"], None),
        ("PIN 9 long", ["246813579", "246813579"], None),
        ("PIN not printable", ["24681\x07", "24681\x07"], None),
        ("PIN not ASCII", ["24681\u00e9", "24681\u00e9"], None),
        ("PIN factory", ["123456", "123456"], None),
        ("PUK factory", None, [pivsim.DEFAULT_PUK, pivsim.DEFAULT_PUK]),
        ("PUK twice differs", None, ["97531864", "97531865"]),
        ("PUK 5 long", None, ["97531", "97531"]),
        ("PIN equals PUK", ["97531864", "97531864"], None),
    ]
    for name, pins, puks in vectors:
        with Tmp() as d:
            s = sim_for()
            out = go(s, d, pins=pins, puks=puks)
            refused_before_write(c, out, s, d, "bad-new-pin", name)
            c(not s.connects and not s.log, "%s: the card was used" % name)


# ---------------------------------------------------------------- KS-3 verification after the writes


@case("KS-3a", "chain shapes: 5.7.4 two intermediates (B and A) pass; 5.7.2 legacy root passes")
def _ks3a_ok(c):
    for name, fw, f9 in (("5.7.4 via PIV B", (5, 7, 4), "f9-good"), ("5.7.4 via PIV A", (5, 7, 4), "f9-piv-a"),
                         ("5.7.2 legacy", (5, 7, 2), "f9-legacy")):
        with Tmp() as d:
            s = sim_for(factory(fw=fw, f9=f9))
            out = go(s, d)
            c(code(out) == "done", "%s: %s" % (name, code(out)))


@case("KS-3a", "chain shapes refused, no output: foreign root, OpenPGP intermediate, a layer missing, an extra "
      "layer, F9 without CA flag, a PIV intermediate without CA flag, 5.7.4 with the legacy shape, 5.7.2 with the new")
def _ks3a_bad(c):
    cases = [("foreign root", (5, 7, 4), "f9-foreign", ()), ("OpenPGP", (5, 7, 4), "f9-openpgp", ()),
             ("layer missing", (5, 7, 4), "f9-skip", ()), ("extra layer", (5, 7, 4), "f9-extra", ()),
             ("F9 no CA", (5, 7, 4), "f9-noca", ()), ("PIV B2 no CA", (5, 7, 4), "f9-b2", ("piv-b2-noca.pem",)),
             ("5.7.4 legacy shape", (5, 7, 4), "f9-legacy", ()), ("5.7.2 new shape", (5, 7, 2), "f9-good", ())]
    for name, fw, f9, extra in cases:
        with Tmp() as d:
            s = sim_for(factory(fw=fw, f9=f9))
            out = go(s, d, bundle=pivsim.test_bundle(extra_piv=extra))
            c(code(out) in ("f9-not-yubico", "attestation"), "%s: %s" % (name, code(out)))
            no_output(c, d, name)


@case("KS-3b", "public keys differ (GENERATE answer / attestation / 9C metadata) -> attestation, no output")
def _ks3b(c):
    for knob in ("gen_lie", "att_lie", "meta_lie"):
        with Tmp() as d:
            s = sim_for(**{knob: True})
            out = go(s, d)
            c(code(out) == "attestation", "%s: %s" % (knob, code(out)))
            no_output(c, d, knob)


@case("KS-3c", "attestation extensions: .3.8 not 03 02, .3.7 not the serial, .3.3 below 5.7.0 -> no output")
def _ks3c(c):
    for name, ext in (("policy 03 03", {"policy": b"\x03\x03"}), ("policy 02 02", {"policy": b"\x02\x02"}),
                      ("serial", {"serial": 87654321}), ("firmware 5.6.0", {"fw": b"\x05\x06\x00"})):
        with Tmp() as d:
            s = sim_for(att_ext=ext)
            out = go(s, d)
            c(code(out) == "attestation", "%s: %s" % (name, code(out)))
            no_output(c, d, name)


@case("KS-3d", "metadata after the writes: 9C not generated, 80/81/9B still factory, 80/81 limit not 3 -> no output")
def _ks3d(c):
    for name, lie in (("9C imported", {0x9C: {"origin": 2}}), ("80 factory", {0x80: {"default": True}}),
                      ("81 factory", {0x81: {"default": True}}), ("9B factory", {0x9B: {"default": True}}),
                      ("80 limit 5", {0x80: {"limit": 5}}), ("81 limit 5", {0x81: {"limit": 5}})):
        with Tmp() as d:
            s = sim_for(post_write_meta=lie)
            out = go(s, d)
            c(code(out) == "attestation", "%s: %s" % (name, code(out)))
            no_output(c, d, name)


@case("KS-4", "an imported key: GENERATE stores origin imported (ATTEST refuses) -> no output; pre-imported 9C -> "
      "not-factory, no write")
def _ks4(c):
    with Tmp() as d:
        s = sim_for(generate_as_imported=True)
        out = go(s, d)
        c(out["exc"] is not None and out["exc"].code in CODES, "got %s" % code(out))
        no_output(c, d, "imported at GENERATE")
    with Tmp() as d:
        s = sim_for(factory(slot9c={"scalar": "%064x" % 777, "origin": 2, "pin_policy": 3, "touch_policy": 2}))
        refused_before_write(c, go(s, d), s, d, "not-factory", "pre-imported")


# ---------------------------------------------------------------- KS-5 interruptions


@case("KS-5a", "power cut after each write (set-mgm, change-80, change-81, generate) -> no output; the next run on "
      "that card -> not-factory, no write")
def _ks5a(c):
    for n in (1, 2, 3, 4):
        with Tmp() as d:
            path = os.path.join(d, "card.json")
            out_dir = os.path.join(d, "out")
            os.mkdir(out_dir)
            s = sim_for(kill_after_write=n, autosave=path)
            out = go(s, out_dir)
            c(isinstance(out["other"], pivsim.PowerCut) or out["exc"] is not None, "%d: got %s" % (n, code(out)))
            c(len(s.writes) == n, "%d: writes %s" % (n, s.writes))
            no_output(c, out_dir, "cut %d" % n)
            s2 = pivsim.PivSim.load(path, gen_scalar=G)
            s2.log = []                       # load() restores the first run's log; count this run's commands only
            out2 = go(s2, out_dir)
            refused_before_write(c, out2, s2, out_dir, "not-factory", "rerun after cut %d" % n)


@case("KS-5b", "a leftover .k-setup-<fp16>.tmp/ is removed first; the folder appears whole, by rename, after fsync")
def _ks5b(c):
    with Tmp() as d:
        tmp = os.path.join(d, ".k-setup-%s.tmp" % FP[:16])
        os.makedirs(tmp)
        open(os.path.join(tmp, "half"), "w").write("left by an interrupted run\n")
        calls = []
        real_fsync, real_replace, real_rename = os.fsync, os.replace, os.rename

        def fsync(fd):
            calls.append("fsync")
            return real_fsync(fd)

        def replace(a, b, *k, **kw):
            calls.append(("rename", os.path.basename(str(b))))
            return real_replace(a, b, *k, **kw)

        def rename(a, b, *k, **kw):
            calls.append(("rename", os.path.basename(str(b))))
            return real_rename(a, b, *k, **kw)
        os.fsync, os.replace, os.rename = fsync, replace, rename
        try:
            out = go(sim_for(), d)
        finally:
            os.fsync, os.replace, os.rename = real_fsync, real_replace, real_rename
        c(code(out) == "done", "got %s" % code(out))
        c(not os.path.exists(tmp), "leftover tmp still there")
        fin = os.path.join(d, "k-setup-" + FP[:16])
        c(os.path.isdir(fin) and sorted(os.listdir(fin)) == ["attestation.pem", "k.pub", "record.json"],
          "final %s" % (os.listdir(fin) if os.path.isdir(fin) else None))
        ren = [i for i, x in enumerate(calls) if isinstance(x, tuple) and x[1] == "k-setup-" + FP[:16]]
        c(ren and "fsync" in calls[:ren[0]], "no fsync before the rename into place: %s" % calls[:12])


@case("KS-5b", "interrupted at the rename -> no half folder; the next run on a factory card completes")
def _ks5b2(c):
    with Tmp() as d:
        real_replace, real_rename = os.replace, os.rename

        def cut(real):
            def f(a, b, *k, **kw):
                if os.path.basename(str(b)).startswith("k-setup-"):
                    raise pivsim.PowerCut("power cut at the rename")
                return real(a, b, *k, **kw)
            return f
        os.replace, os.rename = cut(real_replace), cut(real_rename)
        try:
            out = go(sim_for(), d)
        finally:
            os.replace, os.rename = real_replace, real_rename
        c(out["path"] is None, "reported done")
        c(not os.path.exists(os.path.join(d, "k-setup-" + FP[:16])), "half folder in place")
        out2 = go(sim_for(), d)
        c(code(out2) == "done", "rerun %s" % code(out2))
        c(sorted(os.listdir(d)) == ["k-setup-" + FP[:16]], "out_dir %s" % os.listdir(d))


# ---------------------------------------------------------------- KS-6a, KS-6b, CK-1b: the folder


def _flip_b64(pem):
    """change one base64 character inside the first certificate's body (one byte of the DER)"""
    t = pem.decode()
    i = t.index("-----BEGIN CERTIFICATE-----") + len("-----BEGIN CERTIFICATE-----\n") + 200
    return (t[:i] + ("B" if t[i] != "B" else "C") + t[i + 1:]).encode()


def _flip_tbs(pem):
    """change the 9C certificate's subject ("…9c" -> "…9d"): still parses, its signature no longer verifies"""
    cs = certs_of(pem)
    der = cs[0].public_bytes(serialization.Encoding.DER)
    k = der.index(b"YubiKey PIV Attestation 9c") + len("YubiKey PIV Attestation 9")
    der = der[:k] + b"d" + der[k + 1:]
    body = x509.load_der_x509_certificate(der).public_bytes(serialization.Encoding.PEM)
    return body + b"".join(x.public_bytes(serialization.Encoding.PEM) for x in cs[1:])


@case("KS-6a", "check(): the run's own folder passes; one byte changed in attestation.pem, k.pub another point, "
      "any file missing -> refused (never another exception)")
def _ks6a(c):
    with Tmp() as d:
        out = go(sim_for(), d)
        c(code(out) == "done", "k-setup %s" % code(out))
        if not out["path"]:
            return
        p = pathlib.Path(out["path"])
        c(check_result(p, FP) == ("ok", FP), "round trip %s" % (check_result(p, FP),))
        variants = [("attestation.pem base64 byte", "attestation.pem", _flip_b64),
                    ("attestation.pem 9C subject byte", "attestation.pem", _flip_tbs),
                    ("k.pub another point", "k.pub", lambda _b: (G2PUB.hex() + "\n").encode())]
        for name, f, fn in variants:
            q = pathlib.Path(d) / ("v-" + re.sub(r"\W", "_", name)) / p.name
            shutil.copytree(p, q)
            (q / f).write_bytes(fn((q / f).read_bytes()))
            r = check_result(q, FP)
            c(r == ("refused", "attestation"), "%s: %s" % (name, r))
            r2 = check_result(q, FP2) if f == "k.pub" else None
            c(r2 is None or r2[0] == "refused", "%s with the swapped key's own fingerprint: %s" % (name, r2))
        for f in ("attestation.pem", "k.pub", "record.json"):
            q = pathlib.Path(d) / ("missing-" + f) / p.name
            shutil.copytree(p, q)
            (q / f).unlink()
            r = check_result(q, FP)
            c(r == ("refused", "attestation"), "%s missing: %s" % (f, r))


@case("CK-1b", "the whole folder replaced by another VALID k-setup folder -> refused (fingerprint != expect); the "
      "original with the right expect -> accepted")
def _ck1b(c):
    with Tmp() as d:
        a, b = os.path.join(d, "a"), os.path.join(d, "b")
        os.mkdir(a)
        os.mkdir(b)
        out_a = go(sim_for(), a)
        out_b = go(sim_for(factory(serial=23456789), gen_scalar=G2), b)
        c(code(out_a) == "done" and code(out_b) == "done", "k-setup %s / %s" % (code(out_a), code(out_b)))
        if not (out_a["path"] and out_b["path"]):
            return
        pa, pb = pathlib.Path(out_a["path"]), pathlib.Path(out_b["path"])
        c(check_result(pa, FP) == ("ok", FP), "original %s" % (check_result(pa, FP),))
        c(check_result(pb, FP2) == ("ok", FP2), "harness: the other folder is not valid on its own")
        swapped = pathlib.Path(d) / "swapped" / pa.name
        shutil.copytree(pb, swapped)
        r = check_result(swapped, FP)
        c(r == ("refused", "attestation"), "swapped folder with the original expect: %s" % (r,))


@case("KS-6b", "the target folder k-setup-<fp16>/ already exists -> exists; it is left untouched")
def _ks6b(c):
    with Tmp() as d:
        fin = os.path.join(d, "k-setup-" + FP[:16])
        os.makedirs(fin)
        open(os.path.join(fin, "k.pub"), "w").write("earlier\n")
        out = go(sim_for(), d)
        c(code(out) == "exists", "got %s" % code(out))
        c(open(os.path.join(fin, "k.pub")).read() == "earlier\n" and os.listdir(fin) == ["k.pub"], "touched")


# ---------------------------------------------------------------- KS-7, KS-8, KS-9


@case("KS-7", "one exclusive connection from SELECT to the RESET; RESET once, after ATTEST and the metadata, before "
      "any output; a failed RESET -> unplug now + event")
def _ks7(c):
    with Tmp() as d:
        s = sim_for()
        seen = {}
        real = s.disconnect

        def disc(reset):
            seen["outputs"] = outputs(d)
            seen["log"] = list(s.log)
            return real(reset)
        s.disconnect = disc
        out = go(s, d)
        c(code(out) == "done", "got %s" % code(out))
        c(s.connects == [(True, 0)], "connects %s" % s.connects)
        c(s.log.count("RESET") == 1 and s.log.count("LEAVE") == 0, "RESET %d LEAVE %d" % (s.log.count("RESET"),
                                                                                          s.log.count("LEAVE")))
        lg = seen.get("log", [])
        att = [i for i, x in enumerate(lg) if x == "00f99c0000"]
        meta9c = [i for i, x in enumerate(lg) if x == "00f7009c00"]
        c(att and meta9c and meta9c[-1] > att[0], "ATTEST then 9C metadata before RESET: %s" % lg[-8:])
        c(not [p for p in seen.get("outputs", []) if "k-setup-" in p], "output before RESET: %s" % seen.get("outputs"))
    with Tmp() as d:
        s = sim_for(reset_fails=True)
        out = go(s, d)
        c("unplug the yubikey now" in out["text"].lower(), "reset failure: says %r" % out["says"][-3:])
        c("reset-failed" in [k for k, _v in out["events"]], "events %s" % out["events"])


@case("KS-8", "F9 does not chain to the pinned root -> f9-not-yubico ('another YubiKey') before the first write")
def _ks8(c):
    with Tmp() as d:
        s = sim_for(factory(f9="f9-foreign"))
        out = go(s, d)
        refused_before_write(c, out, s, d, "f9-not-yubico")
        c("another yubikey" in out["text"].lower(), "message %r" % out["text"][-200:])
        c("00cb3fff055c035fff0100" in s.log, "F9 was not read")


@case("KS-9", "the card's 82 answer in mutual authentication is wrong -> mgm-auth before the first write")
def _ks9(c):
    with Tmp() as d:
        s = sim_for(mgm_bad_response=True)
        out = go(s, d)
        refused_before_write(c, out, s, d, "mgm-auth")
        c(any(x.startswith("00870a9b26") for x in s.log), "step 2 of the authentication not sent")


# ---------------------------------------------------------------- KS-11b, KS-15


@case("KS-11b", "yubico_ca.load(): the real Yubico certificates by role; one changed byte -> ValueError",
      needs=("yubico_ca",))
def _ks11b(c):
    import yubico_ca
    src = yubico_ca.__file__
    with Tmp() as d:
        def load(path, name):
            sp = importlib.util.spec_from_file_location(name, path)
            m = importlib.util.module_from_spec(sp)
            sp.loader.exec_module(m)
            return m.load()
        good = os.path.join(d, "good.py")
        shutil.copy(src, good)
        b = load(good, "yca_good")
        cn = lambda der: x509.load_der_x509_certificate(der).subject.rfc4514_string()  # noqa: E731
        c([cn(x) for x in b.get("roots", [])] == ["CN=Yubico Attestation Root 1"], "roots %s" % b.get("roots"))
        c([cn(x) for x in b.get("legacy_roots", [])] == ["CN=Yubico PIV Root CA Serial 263751"], "legacy roots")
        c(len(b.get("attestation_intermediates", [])) == 2 and len(b.get("piv_intermediates", [])) == 3,
          "intermediates %d / %d" % (len(b.get("attestation_intermediates", [])), len(b.get("piv_intermediates", []))))
        c(not b.get("other"), "the product bundle carries 'other' certificates")
        text = open(src).read()
        m = re.search(r"-----BEGIN CERTIFICATE-----\s*\n?\s*([A-Za-z0-9+/]{20})", text)
        c(m is not None, "no PEM certificate in yubico_ca.py")
        if m:
            i = m.start(1) + 10
            bad = text[:i] + ("B" if text[i] != "B" else "C") + text[i + 1:]
            badp = os.path.join(d, "bad.py")
            open(badp, "w").write(bad)
            try:
                load(badp, "yca_bad")
                c(False, "a changed certificate byte loaded")
            except ValueError:
                c(True, "")


@case("KS-15", "host check fails -> host, no PC/SC call, no question; PC/SC unavailable or a key already in -> refused "
      "before any question; HID interface live after insertion -> "
      "hid-present before connect")
def _ks15(c):
    with Tmp() as d:
        s = sim_for()
        out = go(s, d, host=lambda: "the signing host is not clean (harness)")
        refused_before_write(c, out, s, d, "host")
        c(s.n_readers == 0 and out["pin_asks"] == 0, "readers %d asks %d" % (s.n_readers, out["pin_asks"]))
    with Tmp() as d:
        s = sim_for(hid_keyboard=True, inserted_after=2.0)
        out = go(s, d)
        refused_before_write(c, out, s, d, "hid-present")
        c(not s.connects, "connected with a live HID interface")
    # step 1 after H-1 (design §3.5): PC/SC unavailable, or a key already in -> refused before any question
    for name, knobs, want in (("PC/SC unavailable", {"pcsc": False}, "pcsc-unavailable"),
                              ("key already in", {"present_at_start": True}, "card-present")):
        with Tmp() as d:
            s = sim_for(**knobs)
            out = go(s, d)
            refused_before_write(c, out, s, d, want, name)
            c(out["pin_asks"] == 0 and not s.connects, "%s: asked %d, connects %s" % (name, out["pin_asks"],
                                                                                    s.connects))


# ---------------------------------------------------------------- PV-14 (KS part), SIM-1 (KS part)


@case("PV-14", "new PIN, PUK and management key appear in no output, exception, event or file (done and refused)")
def _pv14(c):
    for name, knobs in (("done", {}), ("attestation refused", {"att_lie": True}), ("cut", {"kill_after_write": 4}),
                        ("reset fails", {"reset_fails": True})):
        with Tmp() as d:
            s = sim_for(**knobs)
            out = go(s, d)
            mgm = s.st["mgm"]
            blob = "\n".join([out["text"], out["stdout"], out["stderr"], repr(out["events"]), repr(out["other"]),
                              repr(getattr(out["exc"], "args", ""))])
            for p in pathlib.Path(d).rglob("*"):
                if p.is_file():
                    blob += "\n" + p.read_bytes().decode("latin-1")
            forms = [NEW_PIN, NEW_PUK, NEW_PIN.encode().hex(), NEW_PUK.encode().hex(), mgm, mgm.upper()]
            for f in forms:
                c(f not in blob, "%s: secret form %r found" % (name, f[:6] + "..."))
            c(out["path"] or out["exc"] is not None or out["other"] is not None, "%s: no result" % name)
            c(bytes.fromhex(mgm) != pivsim.DEFAULT_MGM or name != "done", "%s: harness: mgm not set" % name)


@case("SIM-1", "unmeasured (⚠️) card answers on the k-setup path -> refused, no output (F9 missing, GENERATE 6982, "
      "mgm 6982, CHANGE REFERENCE 63C2, ATTEST 6a80)")
def _sim1(c):
    for name, st, knobs in (("F9 missing (6a82)", factory(f9=None), {}),
                            ("GENERATE 6982", None, {"sw_override": {"0047009c": "6982"}}),
                            ("mgm step 2 6982", None, {"sw_override": {"00870a9b26": "6982"}}),
                            ("CHANGE REFERENCE 63C2", None, {"sw_override": {"00240080": "63c2"}}),
                            ("ATTEST 6a80", None, {"sw_override": {"00f99c": "6a80"}})):
        with Tmp() as d:
            s = sim_for(st, **knobs)
            out = go(s, d)
            c(out["exc"] is not None and out["exc"].code in CODES, "%s: %s" % (name, code(out)))
            no_output(c, d, name)
            c(s.log.count("RESET") == 1, "%s: RESET %d" % (name, s.log.count("RESET")))


# ---------------------------------------------------------------- runner


# ---------------------------------------------------------------- review findings on dc5fcc7e (REV-n)


@case("REV-2", "a TERM that lands in the cleanup's hold() before `held` is set -> exactly one RESET, Refused "
      "interrupted, no output, never a raw exception", needs=("ksetup", "pivcard"))
def _rev2(c):
    import pivcard
    import signal
    orig = pivcard._SignalScope.hold
    with Tmp() as d:
        s = sim_for()

        def hold(self):
            # white-box: the handler runs at the first instruction of hold(), before `held` is set, once the card
            # was used (the connect loop's hold() comes before any transmit)
            if s.n_tx > 0 and not self.fired:
                self._handler(signal.SIGTERM, None)
            return orig(self)
        before = signal.getsignal(signal.SIGTERM)
        pivcard._SignalScope.hold = hold
        try:
            out = go(s, d)
        finally:
            pivcard._SignalScope.hold = orig
        c(out["other"] is None, "a raw exception left run(): %r" % out["other"])
        c(code(out) == "interrupted", "want interrupted, got %s" % code(out))
        c(getattr(out["exc"], "signum", None) == signal.SIGTERM, "signum %s" % getattr(out["exc"], "signum", None))
        c(s.log.count("RESET") == 1 and s.log.count("LEAVE") == 0, "RESET %d LEAVE %d" % (s.log.count("RESET"),
                                                                                          s.log.count("LEAVE")))
        no_output(c, d, "interrupted at hold()")
        c(signal.getsignal(signal.SIGTERM) is before, "TERM handler not restored")


def _oid_der(dotted):
    """DER of an OBJECT IDENTIFIER (06 len body)"""
    a = [int(x) for x in dotted.split(".")]
    body = bytearray([40 * a[0] + a[1]])
    for v in a[2:]:
        enc = [v & 0x7F]
        v >>= 7
        while v:
            enc.append(0x80 | (v & 0x7F))
            v >>= 7
        body += bytes(reversed(enc))
    return bytes([0x06, len(body)]) + bytes(body)


def _dup_ext(der, from_oid, to_oid):
    """a certificate whose extension `from_oid` is renamed `to_oid` (same encoded length): two extensions with one OID,
    which RFC 5280 §4.2 forbids; `cryptography` raises DuplicateExtension when .extensions is read"""
    a, b = _oid_der(from_oid), _oid_der(to_oid)
    if len(a) != len(b) or der.count(a) != 1:
        raise RuntimeError("cannot rename %s to %s in this certificate" % (from_oid, to_oid))
    return der.replace(a, b)


def _f9_dup_bc():
    """the test F9 re-made with BasicConstraints twice (self-signed with the F9 key: the extension is what is read)"""
    import datetime
    from cryptography.hazmat.primitives import hashes
    from cryptography.hazmat.primitives.asymmetric import ec
    der, k = pivsim.f9_material("f9-good")
    f9 = x509.load_der_x509_certificate(der)
    key = ec.derive_private_key(k, ec.SECP256R1())
    bc = f9.extensions.get_extension_for_class(x509.BasicConstraints)
    b = (x509.CertificateBuilder().subject_name(f9.subject).issuer_name(f9.issuer).public_key(key.public_key())
         .serial_number(f9.serial_number)
         .not_valid_before(datetime.datetime(2020, 1, 1, tzinfo=datetime.timezone.utc))
         .not_valid_after(datetime.datetime(2050, 1, 1, tzinfo=datetime.timezone.utc))
         .add_extension(bc.value, critical=bc.critical)
         .add_extension(x509.UnrecognizedExtension(x509.ObjectIdentifier("2.5.29.99"), bytes.fromhex("30030101ff")),
                        critical=False))
    out = b.sign(key, hashes.SHA256()).public_bytes(serialization.Encoding.DER)
    return _dup_ext(out, "2.5.29.99", "2.5.29.19")


@case("REV-4", "the attestation with a duplicated extension (.3.7 renamed .3.3) -> attestation, RESET once, no "
      "output, never another exception")
def _rev4a(c):
    with Tmp() as d:
        s = sim_for()

        def attest(slot):
            got = {}
            s._answer = lambda data, sw="9000": got.setdefault("d", data)
            try:
                pivsim.PivSim._attest(s, slot)
            finally:
                del s._answer
            return s._answer(_dup_ext(got["d"], "1.3.6.1.4.1.41482.3.7", "1.3.6.1.4.1.41482.3.3"))
        s._attest = attest
        out = go(s, d)
        c(out["other"] is None, "attestation dup: a raw exception left run(): %r" % out["other"])
        c(code(out) == "attestation", "attestation dup: want attestation, got %s" % code(out))
        c(s.log.count("RESET") == 1, "attestation dup: RESET %d" % s.log.count("RESET"))
        no_output(c, d, "attestation dup")


@case("REV-4", "F9 with BasicConstraints twice (read inside the card scope) -> a Refused before any write, RESET once, "
      "never another exception")
def _rev4b(c):
    with Tmp() as d:
        st = factory()
        st["f9"]["cert"] = _f9_dup_bc().hex()
        s = sim_for(st)
        out = go(s, d)
        c(out["other"] is None, "F9 dup: a raw exception left run(): %r" % out["other"])
        c(out["exc"] is not None and out["exc"].code in CODES, "F9 dup: got %s" % code(out))
        c(not s.writes and s.log.count("RESET") == 1, "F9 dup: writes %s RESET %d" % (s.writes, s.log.count("RESET")))
        no_output(c, d, "F9 dup")


@case("REV-4", "--out not writable -> a Refused with a frozen code, nothing left, never another exception")
def _rev4c(c):
    with Tmp() as d:
        os.chmod(d, 0o555)
        try:
            out = go(sim_for(), d)
        finally:
            os.chmod(d, 0o755)
        c(os.getuid() != 0, "the case runs as root: a read-only folder is not enforced")
        c(out["other"] is None, "read-only --out: a raw exception left run(): %r" % out["other"])
        c(out["exc"] is not None and out["exc"].code in CODES, "read-only --out: got %s" % code(out))
        c(os.listdir(d) == [], "read-only --out: left %s" % os.listdir(d))


@case("REV-4", "the second file's write fails (disk full) -> a Refused, the temp folder removed, never another "
      "exception")
def _rev4d(c):
    with Tmp() as d:
        real = ksetup._write_file
        n = {"k": 0}

        def wf(path, data):
            n["k"] += 1
            if n["k"] == 2:
                raise OSError(28, "No space left on device")
            return real(path, data)
        ksetup._write_file = wf
        try:
            out = go(sim_for(), d)
        finally:
            ksetup._write_file = real
        c(out["other"] is None, "write failure: a raw exception left run(): %r" % out["other"])
        c(out["exc"] is not None and out["exc"].code in CODES, "write failure: got %s" % code(out))
        c(os.listdir(d) == [], "write failure: left %s" % os.listdir(d))


@case("REV-4", "a FIFO where the temp folder goes (not a leftover k-setup removes) -> exists, never another exception")
def _rev4e(c):
    with Tmp() as d:
        fifo = os.path.join(d, ".k-setup-%s.tmp" % FP[:16])
        os.mkfifo(fifo)
        out = go(sim_for(), d)
        c(out["other"] is None, "FIFO tmp: a raw exception left run(): %r" % out["other"])
        c(code(out) == "exists", "FIFO tmp: want exists, got %s" % code(out))
        no_output(c, d, "FIFO tmp")


def _have(mod):
    try:
        __import__(mod)
        return None
    except ImportError as x:
        return "module missing: scripts/lib/%s.py (%s)" % (mod, x)


def main():
    real_sleep = time.sleep

    def no_sleep(_s):
        raise AssertionError("time.sleep called: waits must go through the injected clock")
    time.sleep = no_sleep
    try:
        for row, name, fn, needs in CASES:
            miss = [m for m in (_have(n) for n in needs) if m]
            if miss:
                rec(row, name, False, "; ".join(miss))
                continue
            c = Check()
            try:
                fn(c)
            except BaseException as x:  # noqa: BLE001 — a crash (even a stray signal exception) is a FAIL of that case
                c.bad.append("crash: %s" % "".join(traceback.format_exception_only(type(x), x)).strip()[:300])
            if c.n == 0 and not c.bad:
                c.bad.append("no assertion ran")
            rec(row, name, not c.bad, "; ".join(c.bad)[:700])
        if ksetup is not None:
            got = set(getattr(ksetup, "CODES", ()))
            rec("CONTRACT", "ksetup.CODES is the frozen refusal list", got == CODES, "diff %s" % (got ^ CODES))
        else:
            rec("CONTRACT", "ksetup.CODES is the frozen refusal list", False, MISSING)
    finally:
        time.sleep = real_sleep
    covered = {r for r, *_ in results}
    for row in ROWS:
        if row not in covered:
            rec(row, "row has a case", False, "no case written for this row")
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why and not ok else ""))
    trace = [r for r in results if r[0] in ROWS]
    tbad = [r for r in trace if not r[2]]
    print("ksetup-405: %d pass, %d fail, %d run; trace rows %d/%d cases pass over %d rows%s" % (
        len(results) - len(bad), len(bad), len(results), len(trace) - len(tbad), len(trace),
        len({r[0] for r in trace}), (" [%s]" % MISSING) if MISSING else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
