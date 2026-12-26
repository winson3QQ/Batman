#!/usr/bin/env python3
"""tests/405/pivcard-405.py (PS) — #405 B signing host: the tool's own PIV client scripts/lib/pivcard.py, driven
against the simulated card tests/405/pivsim.py. Trace: the #405 B signing-host table, rows PV-1a…PV-12, PV-14 (the
PS part), H-13b, CY-4, SIM-1 (row ids printed as they are in the table). Written BEFORE the code (global rule: tests
from the specification); the negative control is tests/405/pivcard-405.pre-<commit>.txt (every row FAILs with
"module missing").

Contract fixed here (the design gives the order and the byte table; names and codes are fixed by this test):
  import        pivcard is imported from <this tree>/scripts/lib (sys.path). Test-harness switch, never used by the
                product: PIVCARD_LIB_DIR=<dir> puts <dir> first (used once to show the tests are not vacuous).
  refusal       pivcard.CardRefused(Exception) with .code, one of pivcard.CODES, which is exactly:
                pcsc-unavailable card-present insert-timeout two-keys hid-present busy 9c-not-k policy pin-limit
                factory-puk-or-mgm pin-locked pin-already-verified bad-status bad-pin-format wrong-pin no-touch
                bad-response bad-signature card-removed no-tty interrupted
                (interrupted also carries .signum). Refusal text and say() lines are English; the phrases tested:
                9c-not-k and factory-puk-or-mgm: "treat it as an intrusion"; card-present: "unplug";
                pin-already-verified, card-removed, a failed RESET: "unplug the YubiKey now"; pin-locked: "PUK";
                hid-present: "keyboard interface"; tries low: "<n> tries left"; the wait: "insert the YubiKey".
  sign          pivcard.sign(transport, *, k_pub65, msg, ask_pin, hid_state, events, clock, say,
                insert_timeout=120.0, busy_timeout=10.0) -> bytes: r||s (64 bytes, low S) of ES256 over msg by the
                key in slot 9C, verified against k_pub65 before it is returned. Order (design §3.3 steps 4-10):
                RLIMIT_CORE (soft and hard) set to 0; readers() (any exception -> pcsc-unavailable; a YubiKey reader
                already listed -> card-present); say "insert the YubiKey"; poll readers() every 1 s (clock.sleep) up
                to insert_timeout (-> insert-timeout); two or more YubiKey readers -> two-keys; hid_state() AFTER the
                reader appeared and BEFORE connect (non-empty -> hid-present); connect(reader, exclusive=True), any
                error retried every 0.25 s, refused (busy) once busy_timeout has passed after the last failed call;
                SELECT; GET METADATA 9C, 80, 81, 9B (9C point != k_pub65 -> 9c-not-k; PIN policy != always, touch
                != always, origin != generated -> policy; 80 limit != 3 -> pin-limit; 81 or 9B factory ->
                factory-puk-or-mgm); VERIFY without data (63C3 go on; 63C1/63C2 say "<n> tries left", event
                pin-tries-low {"left": n}, go on; 63C0/6983 -> pin-locked; 9000 -> pin-already-verified + event;
                else bad-status); ask_pin(prompt) once (OSError -> no-tty; not 6-8 printable ASCII ->
                bad-pin-format, nothing sent); VERIFY (63Cx -> wrong-pin, 6983 -> pin-locked); say "touch";
                GENERAL AUTHENTICATE immediately (6982 -> no-touch; other SW -> bad-status; bad TLV / DER ->
                bad-response; signature not valid under k_pub65 for msg -> bad-signature); disconnect(reset=True)
                exactly once on EVERY exit path once connected (never LEAVE); a False return -> say "unplug the
                YubiKey now" and event reset-failed. Responses: 61xx fetched with GET RESPONSE 00 C0 00 00 xx, at
                most 4096 bytes in total (-> bad-response); TLV lengths of 1-3 bytes only, never past the response.
                Any exception from transmit -> card-removed. Signals: inside the card scope TERM INT HUP QUIT raise
                (-> RESET -> interrupted with .signum); TSTP TTIN TTOU are SIG_IGN; on the way out every handler is
                the one that was installed before.
  transport     readers() connect(reader, exclusive) transmit(apdu) disconnect(reset) -> bool; errors carry .rc
                (pivsim.py docstring). pivcard.PcscTransport(lib=None): the real one over libpcsclite.so.1 with
                ctypes; a library that cannot be loaded or a context that cannot be made -> CardRefused
                pcsc-unavailable.
  hid           pivcard.hid_authorized(sys_root="/sys") -> list of USB interface names (e.g. "1-1:1.0") of vendor
                1050 whose bInterfaceClass is 03 (HID) and whose "authorized" is not "0" (unreadable counts as
                authorized). The production hid_state is that reader after `udevadm settle` (at most 5 s).
  events        events(kind: str, detail: dict); kinds pin-tries-low, pin-already-verified, reset-failed.
  secrets       the PIN never appears in say() lines, refusal text, events, stdout or stderr (PV-14).
  clock         monotonic(), time(), sleep(s): every wait goes through it (pivsim.FakeClock). The tests make
                time.sleep raise.
Needs: PYTHON with cryptography (WSL: ~/venv-219/bin/python). Zero cases run = FAIL. Rows named SIMSELF check the
test double itself against design §5.2; they are not trace rows and pass without the product.
"""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import resource
import shutil
import signal
import subprocess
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

from cryptography.hazmat.primitives import hashes  # noqa: E402
from cryptography.hazmat.primitives.asymmetric import ec  # noqa: E402
from cryptography.hazmat.primitives.asymmetric.utils import encode_dss_signature  # noqa: E402

try:
    import pivcard
    MISSING = None
except ImportError as _x:
    pivcard, MISSING = None, "module missing: scripts/lib/pivcard.py (%s)" % _x

CODES = {"pcsc-unavailable", "card-present", "insert-timeout", "two-keys", "hid-present", "busy", "9c-not-k",
         "policy", "pin-limit", "factory-puk-or-mgm", "pin-locked", "pin-already-verified", "bad-status",
         "bad-pin-format", "wrong-pin", "no-touch", "bad-response", "bad-signature", "card-removed", "no-tty",
         "interrupted"}
ROWS = ["PV-1a", "PV-1b", "PV-1c", "PV-1d", "H-13b", "PV-2a", "PV-2b", "PV-2c", "PV-2d", "PV-3", "PV-4a", "PV-4b",
        "PV-5a", "PV-5b", "PV-5c", "PV-5d", "PV-5e", "PV-6", "PV-7a", "PV-7b", "PV-8a", "PV-8b", "PV-8c", "PV-8d",
        "PV-8e", "PV-9a", "PV-9b", "PV-9c", "PV-10", "PV-11", "PV-12", "PV-14", "CY-4", "SIM-1"]
N = pivsim.P256_N
K1 = int.from_bytes(hashlib.sha256(b"pivcard-405 K1").digest(), "big") % (N - 1) + 1
K2 = int.from_bytes(hashlib.sha256(b"pivcard-405 K2").digest(), "big") % (N - 1) + 1
PUB1, PUB2 = pivsim._pt(K1), pivsim._pt(K2)
PIN = "835291"
MSG = b"pivcard-405 test message: not a release\n"
results = []
CASES = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why))


def case(row, name, needs_product=True):
    def deco(fn):
        CASES.append((row, name, fn, needs_product))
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


def card(**over):
    st = pivsim.provisioned_state(K1, pin=PIN)
    st.update({k: v for k, v in over.items() if k in st})
    return st


def sim_for(state=None, **knobs):
    return pivsim.PivSim(state or card(), **knobs)


def go(sim, pin=PIN, k_pub=PUB1, msg=MSG, ask=None, hid=None, **kw):
    out = {"says": [], "events": [], "asked": 0, "sig": None, "exc": None, "other": None, "t0": sim.clock.monotonic()}

    def ask_pin(prompt):
        out["asked"] += 1
        return ask(prompt) if ask else pin

    o, e = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(o), contextlib.redirect_stderr(e):
        try:
            out["sig"] = pivcard.sign(sim, k_pub65=k_pub, msg=msg, ask_pin=ask_pin, hid_state=hid or sim.hid_state,
                                      events=lambda k, d: out["events"].append((k, d)), clock=sim.clock,
                                      say=out["says"].append, **kw)
        except pivcard.CardRefused as x:
            out["exc"] = x
        except BaseException as x:  # noqa: BLE001 — anything else is a finding, reported by the case
            out["other"] = x
    out["stdout"], out["stderr"] = o.getvalue(), e.getvalue()
    out["text"] = "\n".join(out["says"]) + "\n" + (str(out["exc"]) if out["exc"] else "")
    return out


def code(out):
    return getattr(out["exc"], "code", None) if out["exc"] else ("signed" if out["sig"] else repr(out["other"]))


def resets(sim):
    return sim.log.count("RESET")


def leaves(sim):
    return sim.log.count("LEAVE")


def verifies(sim):
    return [x for x in sim.log if x.startswith("00200080")]


def verify_data(sim):
    return [x for x in sim.log if x.startswith("0020008008")]


def refused(c, out, want, sim=None, asked=None, reset=None):
    c(code(out) == want, "want refusal %s, got %s" % (want, code(out)))
    if out["exc"] is not None:
        c(out["exc"].code in CODES, "code %r not in the frozen list" % out["exc"].code)
    c(out["sig"] is None, "no signature on a refusal")
    if asked is not None:
        c(out["asked"] == asked, "PIN asked %d times, want %d" % (out["asked"], asked))
    if sim is not None and reset is not None:
        c(resets(sim) == reset and leaves(sim) == 0, "RESET %d LEAVE %d, want RESET %d LEAVE 0" % (
            resets(sim), leaves(sim), reset))


def es256_ok(pub65, msg, sig):
    if not sig or len(sig) != 64:
        return False
    try:
        k = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub65)
        k.verify(encode_dss_signature(int.from_bytes(sig[:32], "big"), int.from_bytes(sig[32:], "big")), msg,
                 ec.ECDSA(hashes.SHA256()))
        return True
    except Exception:  # noqa: BLE001
        return False


def signed(c, out, sim=None):
    c(out["sig"] is not None and es256_ok(PUB1, MSG, out["sig"]), "want a valid signature, got %s" % code(out))
    if sim is not None:
        c(resets(sim) == 1 and leaves(sim) == 0, "RESET %d LEAVE %d on success" % (resets(sim), leaves(sim)))


def hook_on(prefix, fn):
    def h(sim, apdu):
        if apdu.hex().startswith(prefix):
            fn(sim, apdu)
    return h


GENAUTH = "0087119c"

# ---------------------------------------------------------------- PV-1 readers, insertion


@case("PV-1a", "PC/SC unavailable (readers() fails) -> pcsc-unavailable, nothing connected, no PIN")
def _pv1a(c):
    s = sim_for(pcsc=False)
    out = go(s)
    refused(c, out, "pcsc-unavailable", s, asked=0, reset=0)
    c(not s.connects, "connect was called")


@case("PV-1a", "PcscTransport with a library that cannot be loaded -> CardRefused pcsc-unavailable")
def _pv1a2(c):
    try:
        pivcard.PcscTransport(lib="/nonexistent/libpcsclite.so.1")
        c(False, "constructed a transport without the library")
    except pivcard.CardRefused as x:
        c(x.code == "pcsc-unavailable", "code %s" % x.code)


@case("PV-1b", "a YubiKey already in the reader at the first look -> card-present (unplug), no connect, no PIN")
def _pv1b(c):
    s = sim_for(present_at_start=True)
    out = go(s)
    refused(c, out, "card-present", s, asked=0, reset=0)
    c("unplug" in out["text"].lower(), "message does not say unplug: %r" % out["text"][-200:])
    c(not s.connects and not s.log, "the card was used: %s" % s.log[:3])


@case("PV-1c", "never inserted -> insert-timeout after 120 s of the injected clock, no PIN")
def _pv1c(c):
    s = sim_for(inserted_after=None)
    out = go(s)
    refused(c, out, "insert-timeout", s, asked=0, reset=0)
    el = s.clock.monotonic() - out["t0"]
    c(120.0 <= el <= 122.0, "waited %.2f s" % el)
    c(s.n_readers >= 100, "polled %d times (once a second expected)" % s.n_readers)
    c("insert the yubikey" in out["text"].lower(), "no insert prompt")


@case("PV-1c", "inserted after 30 s -> waits and signs; a short insert_timeout (5 s) refuses")
def _pv1c2(c):
    s = sim_for(inserted_after=30.0)
    out = go(s)
    signed(c, out, s)
    c(s.clock.monotonic() - out["t0"] >= 30.0, "did not wait for the insertion")
    s2 = sim_for(inserted_after=30.0)
    out2 = go(s2, insert_timeout=5.0)
    refused(c, out2, "insert-timeout", s2, asked=0, reset=0)
    c(s2.clock.monotonic() - out2["t0"] <= 7.0, "insert_timeout not honoured")


@case("PV-1d", "two YubiKeys appear -> two-keys, nothing connected")
def _pv1d(c):
    s = sim_for(cards=2)
    out = go(s)
    refused(c, out, "two-keys", s, asked=0, reset=0)
    c(not s.connects, "connected to one of two keys")


# ---------------------------------------------------------------- H-13b HID interface after insertion


@case("H-13b", "HID interface authorized once the key is inserted -> hid-present before any connect")
def _h13b(c):
    s = sim_for(hid_keyboard=True, inserted_after=5.0)
    out = go(s)
    refused(c, out, "hid-present", s, asked=0, reset=0)
    c("keyboard interface" in out["text"].lower(), "message: %r" % out["text"][-200:])
    c(not s.connects, "connected although the HID interface is live")
    ins = [t for w, t, _d in s.timeline if w == "inserted"]
    hid = [(t, d) for w, t, d in s.timeline if w == "hid"]
    c(ins and hid and any(t >= ins[0] and d for t, d in hid), "HID not checked after the insertion: %s" % hid)


@case("H-13b", "clean key: hid_state is read after the reader appeared and before connect; signs")
def _h13b2(c):
    s = sim_for(inserted_after=3.0)
    out = go(s)
    signed(c, out, s)
    order = [w for w, _t, _d in s.timeline if w in ("inserted", "hid", "connect")]
    c(order[:3] == ["inserted", "hid", "connect"] or (order and order[0] == "inserted" and "hid" in order and
      order.index("hid") < order.index("connect")), "order %s" % order)


@case("H-13b", "hid_authorized() reads sysfs: vendor 1050 HID with authorized != 0 listed, others not")
def _h13b3(c):
    t = tempfile.mkdtemp(prefix="pivcard-sys.")
    try:
        dev = os.path.join(t, "bus", "usb", "devices")

        def mk(name, files):
            os.makedirs(os.path.join(dev, name))
            for k, v in files.items():
                open(os.path.join(dev, name, k), "w").write(v + "\n")
        mk("1-1", {"idVendor": "1050", "idProduct": "0407"})
        mk("1-1:1.0", {"bInterfaceClass": "03", "authorized": "1"})      # OTP keyboard: listed
        mk("1-1:1.1", {"bInterfaceClass": "03", "authorized": "0"})      # FIDO, unbound: not listed
        mk("1-1:1.2", {"bInterfaceClass": "0b", "authorized": "1"})      # CCID: not HID
        mk("1-2", {"idVendor": "046d", "idProduct": "c31c"})
        mk("1-2:1.0", {"bInterfaceClass": "03", "authorized": "1"})      # another keyboard: not a YubiKey
        mk("1-3", {"idVendor": "1050", "idProduct": "0407"})
        mk("1-3:1.0", {"bInterfaceClass": "03"})                         # no authorized file: fail-closed
        got = sorted(pivcard.hid_authorized(t))
        c(got == ["1-1:1.0", "1-3:1.0"], "got %s" % got)
        open(os.path.join(dev, "1-1:1.0", "authorized"), "w").write("0\n")
        shutil.rmtree(os.path.join(dev, "1-3"))
        shutil.rmtree(os.path.join(dev, "1-3:1.0"))
        c(pivcard.hid_authorized(t) == [], "after unbinding: %s" % pivcard.hid_authorized(t))
    finally:
        shutil.rmtree(t, ignore_errors=True)


# ---------------------------------------------------------------- PV-2 slot checks before the PIN


@case("PV-2a", "9C holds another key than E's K -> RESET, 9c-not-k (intrusion), no VERIFY at all, no PIN")
def _pv2a(c):
    s = sim_for()
    out = go(s, k_pub=PUB2)
    refused(c, out, "9c-not-k", s, asked=0, reset=1)
    c("treat it as an intrusion" in out["text"].lower(), "message: %r" % out["text"][-300:])
    c(not verifies(s), "VERIFY sent: %s" % verifies(s))


for _name, _slot in (("PIN policy once", {"pin_policy": 2}), ("touch policy never", {"touch_policy": 1}),
                     ("touch policy cached", {"touch_policy": 3}), ("origin imported", {"origin": 2})):
    def _mk(slot):
        def f(c):
            st = card()
            st["slot9c"].update(slot)
            s = sim_for(st)
            out = go(s)
            refused(c, out, "policy", s, asked=0, reset=1)
            c(not verify_data(s), "VERIFY with data sent")
        return f
    case("PV-2b", "9C %s -> RESET, policy, no PIN" % _name)(_mk(_slot))


@case("PV-2c", "PIN retry limit 5 or 255 (metadata 80 tag 06) -> RESET, pin-limit, no PIN")
def _pv2c(c):
    for lim in (5, 255):
        s = sim_for(card(pin_limit=lim, pin_left=lim))
        out = go(s)
        refused(c, out, "pin-limit", s, asked=0, reset=1)


@case("PV-2d", "PUK still factory, or management key still factory -> RESET, factory-puk-or-mgm, no PIN")
def _pv2d(c):
    s = sim_for(card(puk=pivsim.DEFAULT_PUK))
    out = go(s)
    refused(c, out, "factory-puk-or-mgm", s, asked=0, reset=1)
    c("treat it as an intrusion" in out["text"].lower(), "message: %r" % out["text"][-300:])
    s2 = sim_for(card(mgm=pivsim.DEFAULT_MGM.hex()))
    out2 = go(s2)
    refused(c, out2, "factory-puk-or-mgm", s2, asked=0, reset=1)


# ---------------------------------------------------------------- PV-3 bytes


@case("PV-3", "every APDU of a signing equals the design §3.4 byte table")
def _pv3(c):
    s = sim_for()
    out = go(s)
    signed(c, out, s)
    apdus = [x for x in s.log if x not in ("RESET", "LEAVE", "CONNECT EXCLUSIVE", "CONNECT SHARED")]
    dg = hashlib.sha256(MSG).hexdigest()
    want = {"select": "00a4040005a00000030800", "m9c": "00f7009c00", "m80": "00f7008000", "m81": "00f7008100",
            "m9b": "00f7009b00", "count": "00200080",
            "verify": "0020008008" + PIN.encode().hex() + "ff" * (8 - len(PIN)),
            "genauth": "0087119c267c24820081" + "20" + dg + "00"}
    c(apdus and apdus[0] == want["select"], "first APDU %s" % (apdus[:1],))
    for k in ("m9c", "m80", "m81", "m9b", "count", "verify", "genauth"):
        c(apdus.count(want[k]) == 1, "%s sent %d times (want exactly once): %s" % (k, apdus.count(want[k]), want[k]))
    known = set(want.values())
    extra = [a for a in apdus if a not in known and not a.startswith("00c00000")]
    c(not extra, "APDUs outside the table: %s" % extra)
    c(apdus[-3:] == [want["count"], want["verify"], want["genauth"]] or
      (apdus.index(want["verify"]) + 1 == apdus.index(want["genauth"])), "tail %s" % apdus[-3:])
    c(s.log[0] == "CONNECT EXCLUSIVE", "first log entry %s" % s.log[:1])


# ---------------------------------------------------------------- PV-4 response parsing


@case("PV-4a", "61xx chaining: responses cut in 16-byte pieces are fetched with 00 C0 00 00 xx; signs")
def _pv4a(c):
    s = sim_for(chunk=16)
    out = go(s)
    signed(c, out, s)
    gr = [x for x in s.log if x.startswith("00c0")]
    c(gr and all(len(x) == 10 and x.startswith("00c00000") for x in gr), "GET RESPONSE %s" % gr[:3])


@case("PV-4a", "an answer that never ends (61FF forever) -> bad-response after at most 4096 bytes")
def _pv4a2(c):
    s = sim_for(endless="00f7009c00")
    out = go(s)
    refused(c, out, "bad-response", s, asked=0, reset=1)
    c(s.bytes_out <= 4096 + 600, "read %d bytes" % s.bytes_out)


_BAD_META = {
    "length form 84 (4-byte length)": bytes.fromhex("0184000000011102020302"),
    "inner length past the answer": bytes.fromhex("01011102020302030101" "0443" "8641") + pivsim._pt(K1)[:10],
    "cut after a tag": bytes.fromhex("010111020203020301010486"),
    "tag 04 longer than the answer": bytes.fromhex("0101110202030203010104ff") + b"\x86\x41" + pivsim._pt(K1),
}
_BAD_GA = {
    "DER garbage in 82": bytes.fromhex("7c06820430020101"),
    "7C length past the answer": bytes.fromhex("7c50820430020101"),
    "no 82 inside 7C": bytes.fromhex("7c048102aaaa"),
}


@case("PV-4b", "hostile metadata TLV / GEN AUTH answers -> bad-response (a CardRefused, never another exception)")
def _pv4b(c):
    for name, raw in _BAD_META.items():
        s = sim_for(meta_override={0x9C: raw})
        out = go(s)
        c(code(out) == "bad-response", "%s: %s" % (name, code(out)))
        c(resets(s) == 1 and out["asked"] == 0, "%s: RESET %d asked %d" % (name, resets(s), out["asked"]))
    for name, raw in _BAD_GA.items():
        s = sim_for(genauth_override=raw)
        out = go(s)
        c(code(out) == "bad-response", "%s: %s" % (name, code(out)))
        c(resets(s) == 1 and out["sig"] is None, "%s: RESET %d" % (name, resets(s)))


# ---------------------------------------------------------------- PV-5 PIN counter, PIN format


@case("PV-5a", "tries 3 -> no warning; tries 2 and 1 -> '<n> tries left', event pin-tries-low, then signs")
def _pv5a(c):
    s = sim_for()
    out = go(s)
    signed(c, out, s)
    c(not [e for e in out["events"] if e[0] == "pin-tries-low"], "warning at 3 tries")
    for left in (2, 1):
        s = sim_for(card(pin_left=left))
        out = go(s)
        signed(c, out, s)
        c("%d tries left" % left in out["text"], "%d: no '%d tries left' in %r" % (left, left, out["says"]))
        ev = [d for k, d in out["events"] if k == "pin-tries-low"]
        c(len(ev) == 1 and ev[0].get("left") == left, "%d: events %s" % (left, out["events"]))


@case("PV-5b", "counter 63C0, or 6983 -> RESET, pin-locked (use the PUK), no PIN")
def _pv5b(c):
    s = sim_for(card(pin_left=0))
    out = go(s)
    refused(c, out, "pin-locked", s, asked=0, reset=1)
    c("puk" in out["text"].lower(), "message %r" % out["text"][-200:])
    s2 = sim_for(sw_override={"00200080": "63c0"})
    out2 = go(s2)
    refused(c, out2, "pin-locked", s2, asked=0, reset=1)


@case("PV-5c", "counter answers 9000 (already verified) -> RESET, pin-already-verified, event, unplug now, no PIN")
def _pv5c(c):
    s = sim_for(sw_override={"00200080": "9000"})
    out = go(s)
    refused(c, out, "pin-already-verified", s, asked=0, reset=1)
    c("unplug the yubikey now" in out["text"].lower(), "message %r" % out["text"][-200:])
    c([k for k, _d in out["events"]] == ["pin-already-verified"], "events %s" % out["events"])


@case("PV-5d", "counter answers another SW (6a80, 63c5) -> RESET, bad-status, no PIN")
def _pv5d(c):
    for sw in ("6a80", "63c5"):
        s = sim_for(sw_override={"00200080": sw})
        out = go(s)
        refused(c, out, "bad-status", s, asked=0, reset=1)


@case("PV-5e", "PIN not 6-8 printable ASCII -> bad-pin-format, no VERIFY with data, RESET")
def _pv5e(c):
    for bad in ("12345", "123456789", "12345\x07", "12345\u00e9", ""):
        s = sim_for()
        out = go(s, pin=bad)
        refused(c, out, "bad-pin-format", s, asked=1, reset=1)
        c(not verify_data(s), "%r: VERIFY with data sent" % bad)


# ---------------------------------------------------------------- PV-6, PV-7 touch and the signature


@case("PV-6", "no touch -> card answers 6982 after the touch window -> RESET, no-touch")
def _pv6(c):
    s = sim_for(touch=False)
    out = go(s)
    refused(c, out, "no-touch", s, asked=1, reset=1)
    c(s.clock.monotonic() - out["t0"] >= pivsim.TOUCH_WINDOW, "touch window not spent")


@case("PV-7a", "the returned r||s verifies under K for msg (64 bytes, low S)")
def _pv7a(c):
    s = sim_for()
    out = go(s)
    signed(c, out, s)
    if out["sig"]:
        c(int.from_bytes(out["sig"][32:], "big") <= N // 2, "high S")


@case("PV-7b", "the card signs another hash -> bad-signature, nothing returned")
def _pv7b(c):
    s = sim_for(sign_other=True)
    out = go(s)
    refused(c, out, "bad-signature", s, asked=1, reset=1)


# ---------------------------------------------------------------- PV-8 RESET on every path, signals


def _exit_paths():
    return [
        ("success", {}, {}, "signed"),
        ("9c-not-k", {}, {"k_pub": PUB2}, "9c-not-k"),
        ("policy", {"slot": {"touch_policy": 1}}, {}, "policy"),
        ("pin-limit", {"state": {"pin_limit": 5, "pin_left": 5}}, {}, "pin-limit"),
        ("factory", {"state": {"puk": pivsim.DEFAULT_PUK}}, {}, "factory-puk-or-mgm"),
        ("pin-locked", {"state": {"pin_left": 0}}, {}, "pin-locked"),
        ("already-verified", {"knobs": {"sw_override": {"00200080": "9000"}}}, {}, "pin-already-verified"),
        ("bad-status", {"knobs": {"sw_override": {"00200080": "6a80"}}}, {}, "bad-status"),
        ("bad-pin-format", {}, {"pin": "12"}, "bad-pin-format"),
        ("wrong-pin", {}, {"pin": "000000"}, "wrong-pin"),
        ("no-touch", {"knobs": {"touch": False}}, {}, "no-touch"),
        ("bad-response", {"knobs": {"genauth_override": bytes.fromhex("7c06820430020101")}}, {}, "bad-response"),
        ("bad-signature", {"knobs": {"sign_other": True}}, {}, "bad-signature"),
        ("no-tty", {}, {"ask": "oserror"}, "no-tty"),
        ("exception in ask_pin", {}, {"ask": "valueerror"}, None),
    ]


@case("PV-8a", "every exit path once connected -> exactly one RESET, never LEAVE, V cleared on the card")
def _pv8a(c):
    for name, setup, call, want in _exit_paths():
        st = card(**setup.get("state", {}))
        if "slot" in setup:
            st["slot9c"].update(setup["slot"])
        s = sim_for(st, **setup.get("knobs", {}))
        kw = dict(call)
        a = kw.pop("ask", None)
        if a == "oserror":
            def a(_p):
                raise OSError(6, "No such device or address: '/dev/tty'")
        elif a == "valueerror":
            def a(_p):
                raise ValueError("harness: ask_pin failed")
        out = go(s, ask=a, **kw)
        got = code(out)
        if want is None:
            c(out["other"] is not None or out["exc"] is not None, "%s: no error surfaced" % name)
        else:
            c(got == want, "%s: got %s" % (name, got))
        c(resets(s) == 1 and leaves(s) == 0, "%s: RESET %d LEAVE %d" % (name, resets(s), leaves(s)))
        c(not s.st["V"], "%s: V still set on the card" % name)


@case("PV-8b", "TERM / INT / HUP / QUIT during GEN AUTH -> RESET once, interrupted(.signum), handlers restored")
def _pv8b(c):
    for sig in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP, signal.SIGQUIT):
        seen = []
        rec_h = lambda n, _f: seen.append(n)  # noqa: E731
        old = signal.signal(sig, rec_h)
        try:
            s = sim_for(on_transmit=hook_on(GENAUTH, lambda _s, _a: os.kill(os.getpid(), sig)))
            out = go(s)
            c(code(out) == "interrupted", "%s: got %s" % (sig.name, code(out)))
            c(getattr(out["exc"], "signum", None) == sig, "%s: signum %s" % (sig.name, getattr(out["exc"], "signum",
                                                                                                None)))
            c(not seen, "%s: the previous handler ran inside the card scope" % sig.name)
            c(resets(s) == 1 and leaves(s) == 0 and not s.st["V"], "%s: RESET %d V %s" % (sig.name, resets(s),
                                                                                           s.st["V"]))
            c(signal.getsignal(sig) is rec_h, "%s: handler not restored" % sig.name)
        finally:
            signal.signal(sig, old)


@case("PV-8b", "TERM while waiting for the insertion -> interrupted, nothing connected, handler restored")
def _pv8b2(c):
    seen = []
    rec_h = lambda n, _f: seen.append(n)  # noqa: E731
    old = signal.signal(signal.SIGTERM, rec_h)
    try:
        s = sim_for(inserted_after=None)
        orig = s.readers

        def readers():
            if s.n_readers == 3:
                os.kill(os.getpid(), signal.SIGTERM)
            return orig()
        s.readers = readers
        out = go(s)
        c(code(out) == "interrupted" and not seen and not s.connects, "got %s seen %s" % (code(out), seen))
        c(signal.getsignal(signal.SIGTERM) is rec_h, "handler not restored")
    finally:
        signal.signal(signal.SIGTERM, old)


@case("PV-8c", "TSTP TTIN TTOU are ignored inside the card scope; afterwards the old handlers (and ^C) work again")
def _pv8c(c):
    seen = []
    rec_h = lambda n, _f: seen.append(n)  # noqa: E731
    sigs = (signal.SIGTSTP, signal.SIGTTIN, signal.SIGTTOU, signal.SIGINT)
    old = {g: signal.signal(g, rec_h) for g in sigs}
    inside = {}
    try:
        def h(_s, _a):
            for g in sigs[:3]:
                inside[g.name] = signal.getsignal(g)
            os.kill(os.getpid(), signal.SIGTSTP)
        s = sim_for(on_transmit=hook_on(GENAUTH, h))
        out = go(s)
        signed(c, out, s)
        c(all(v == signal.SIG_IGN for v in inside.values()) and len(inside) == 3, "inside: %s" % inside)
        c(not seen, "TSTP reached the old handler inside the scope: %s" % seen)
        for g in sigs:
            c(signal.getsignal(g) is rec_h, "%s not restored" % g.name)
        os.kill(os.getpid(), signal.SIGINT)
        c(signal.SIGINT in seen, "^C after the card scope did not reach the handler")
    finally:
        for g, o in old.items():
            signal.signal(g, o)


@case("PV-8d", "RESET fails -> 'unplug the YubiKey now' and event reset-failed (after a signature and a refusal)")
def _pv8d(c):
    for name, kw in (("success", {}), ("refusal", {"k_pub": PUB2})):
        s = sim_for(reset_fails=True)
        out = go(s, **kw)
        c("unplug the yubikey now" in out["text"].lower(), "%s: says %r" % (name, out["says"]))
        c("reset-failed" in [k for k, _d in out["events"]], "%s: events %s" % (name, out["events"]))
        c(resets(s) == 1, "%s: RESET tried %d times" % (name, resets(s)))


@case("PV-8e", "RLIMIT_CORE is 0 (soft and hard) while the card is used")
def _pv8e(c):
    got = []
    s = sim_for(on_transmit=lambda _s, _a: got.append(resource.getrlimit(resource.RLIMIT_CORE)))
    out = go(s)
    signed(c, out, s)
    c(got and all(g == (0, 0) for g in got), "RLIMIT_CORE %s" % got[:1])


# ---------------------------------------------------------------- PV-9 busy, removal


@case("PV-9a", "connect busy (8010000B) twice, then free -> signs; retries 0.25 s apart, all exclusive")
def _pv9a(c):
    s = sim_for(busy=2)
    out = go(s)
    signed(c, out, s)
    c([e for e, _rc in s.connects] == [True, True, True], "connects %s" % s.connects)
    ts = [t for w, t, _d in s.timeline if w == "connect"]
    c(len(ts) == 3 and all(abs((b - a) - 0.25) < 0.02 for a, b in zip(ts, ts[1:])), "connect times %s" % ts)


@case("PV-9b", "always busy -> busy after 10 s (plus the last call), no PIN")
def _pv9b(c):
    s = sim_for(busy=-1)
    out = go(s)
    refused(c, out, "busy", s, asked=0, reset=0)
    ts = [t for w, t, _d in s.timeline if w == "connect"]
    c(ts and 10.0 <= ts[-1] - ts[0] <= 10.5, "first..last attempt %.2f s" % ((ts[-1] - ts[0]) if ts else -1))
    c(len(ts) >= 39, "only %d attempts" % len(ts))


@case("PV-9c", "card pulled, or a pcscd error, during GEN AUTH -> card-removed, unplug now")
def _pv9c(c):
    for name, attr in (("removed", "remove_at"), ("pcscd error", "pcsc_error_at")):
        s = sim_for()
        s.on_transmit = hook_on(GENAUTH, lambda sm, _a, at=attr: setattr(sm, at, sm.n_tx))
        out = go(s)
        c(code(out) == "card-removed", "%s: %s" % (name, code(out)))
        c("unplug the yubikey now" in out["text"].lower(), "%s: message %r" % (name, out["text"][-200:]))
        c(out["sig"] is None and resets(s) == 1, "%s: RESET tried %d" % (name, resets(s)))


# ---------------------------------------------------------------- PV-10, PV-11, PV-12


@case("PV-10", "nothing between VERIFY and GENERAL AUTHENTICATE (command log)")
def _pv10(c):
    for knobs in ({}, {"chunk": 16}, {"state": card(pin_left=2)}):
        st = knobs.pop("state", None)
        s = sim_for(st, **knobs)
        out = go(s)
        signed(c, out, s)
        i = [n for n, x in enumerate(s.log) if x.startswith("0020008008")]
        c(len(i) == 1 and i[0] + 1 < len(s.log) and s.log[i[0] + 1].startswith(GENAUTH),
          "after VERIFY: %s" % (s.log[i[0] + 1:i[0] + 2] if i else "no VERIFY"))


@case("PV-11", "exclusive from before the PIN until RESET: a second client is refused at every point")
def _pv11(c):
    s = sim_for()
    seen = []

    def at(_sm, _a):
        seen.append(s.other_connect(False))
        seen.append(s.other_connect(True))
    s.on_transmit = lambda sm, a: at(sm, a) if a.hex().startswith(("0020008008", GENAUTH)) else None

    def ask(_p):
        seen.append(s.other_connect(False))
        return PIN
    out = go(s, ask=ask)
    signed(c, out, s)
    c(s.connects and all(e for e, _rc in s.connects), "not exclusive: %s" % s.connects)
    c(len(seen) == 5 and all(r == pivsim.E_SHARING for r in seen), "second client got %s" % ["%x" % r for r in seen])
    c(s.other_connect(False) == 0, "harness: second client refused even after RESET")


_KILL_CHILD = r"""
import importlib.util, os, signal, sys
lib, sim_py, path, pub = sys.argv[1:5]
for d in (lib, os.environ.get("PIVCARD_LIB_DIR", "")):
    if d:
        sys.path.insert(0, d)
import pivcard
sp = importlib.util.spec_from_file_location("pivsim", sim_py)
pivsim = importlib.util.module_from_spec(sp)
sp.loader.exec_module(pivsim)
def after(sim, apdu, resp):
    if apdu.hex().startswith("0020008008") and resp[-2:] == b"\x90\x00":
        os.kill(os.getpid(), signal.SIGKILL)
sim = pivsim.PivSim.load(path, autosave=path, after_transmit=after)
pivcard.sign(sim, k_pub65=bytes.fromhex(pub), msg=b"pv-12", ask_pin=lambda p: "%s", hid_state=sim.hid_state,
             events=lambda k, d: None, clock=sim.clock, say=lambda s: None)
""" % PIN


@case("PV-12", "KILL after VERIFY leaves V=1 with the card in; next run -> card-present; unplug and re-insert -> signs")
def _pv12(c):
    t = tempfile.mkdtemp(prefix="pivcard-pv12.")
    try:
        path = os.path.join(t, "card.json")
        pivsim.PivSim(card()).save(path)
        p = subprocess.run([sys.executable, "-c", _KILL_CHILD, LIB, os.path.join(HERE, "pivsim.py"), path,
                            PUB1.hex()], capture_output=True, text=True, timeout=120)
        c(p.returncode == -signal.SIGKILL, "child rc %s: %s" % (p.returncode, p.stderr[-300:]))
        st = json.load(open(path))["state"]
        c(st["V"] and st["present"], "after KILL: V %s present %s" % (st["V"], st["present"]))
        s = pivsim.PivSim.load(path)
        n0 = len(s.log)
        c(any(x.startswith("0020008008") for x in s.log), "harness: the child never sent VERIFY")
        out = go(s)
        refused(c, out, "card-present", s, asked=0)
        c(not s.log[n0:], "the V=1 card was used: %s" % s.log[n0:n0 + 3])
        s.unplug()
        s.save(path)
        s2 = pivsim.PivSim.load(path, inserted_after=2.0)
        out2 = go(s2)
        signed(c, out2)
        c(not s2.st["V"], "V left set")
    finally:
        shutil.rmtree(t, ignore_errors=True)


# ---------------------------------------------------------------- PV-14 secrets


@case("PV-14", "the PIN never appears in say(), refusal text, events, stdout or stderr (success and refusals)")
def _pv14(c):
    variants = [({}, {}), ({"touch": False}, {}), ({}, {"pin": "98765432"}), ({"sign_other": True}, {}),
                ({}, {"pin": "1234567890"}), ({"reset_fails": True}, {})]
    for knobs, kw in variants:
        pin = kw.get("pin", PIN)
        s = sim_for(**knobs)
        out = go(s, **kw)
        blob = "\n".join([out["text"], out["stdout"], out["stderr"], repr(out["events"]),
                          repr(getattr(out["exc"], "args", "")), repr(out["other"])])
        for form in (pin, pin.encode().hex(), pin.encode().hex().upper()):
            c(form not in blob, "%s/%s: PIN form %r found in the output" % (knobs, kw, form))
        c(out["sig"] is not None or out["exc"] is not None, "%s/%s: no result (%s)" % (knobs, kw, code(out)))


# ---------------------------------------------------------------- CY-4, SIM-1


@case("CY-4", "one VERIFY -> one GEN AUTH (log); the card refuses a second 9C signature after one VERIFY")
def _cy4(c):
    s = sim_for()
    out = go(s)
    signed(c, out, s)
    c(len(verify_data(s)) == 1 and len([x for x in s.log if x.startswith(GENAUTH)]) == 1, "log %s" % s.log)
    s2 = sim_for(card(), present_at_start=True)
    s2.connect(pivsim.READERS[0], True)
    s2.transmit(bytes.fromhex("00a4040005a00000030800"))
    s2.transmit(bytes.fromhex("0020008008") + PIN.encode() + b"\xff" * 2)
    ga = bytes.fromhex("0087119c267c2482008120") + hashlib.sha256(b"x").digest() + b"\x00"
    r1, r2 = s2.transmit(ga), s2.transmit(ga)
    c(r1[-2:] == b"\x90\x00" and r2[-2:] == b"\x69\x82", "sim: %s then %s" % (r1[-2:].hex(), r2[-2:].hex()))


_SIM1 = [
    ("bad-length-or-tlv (GEN AUTH 6a80)", {"sw_override": {GENAUTH: "6a80"}}, None),
    ("bad-length-or-tlv (GEN AUTH 6700)", {"sw_override": {GENAUTH: "6700"}}, None),
    ("command-between-verify-and-genauth (6982 at GEN AUTH)", {"sw_override": {GENAUTH: "6982"}}, None),
    ("empty-9c-metadata (6a88)", {}, "empty9c"),
    ("genauth-9c-empty (6a88)", {"sw_override": {GENAUTH: "6a88"}}, None),
    ("metadata-tags-05-06 (80 answers 6a80)", {"sw_override": {"00f7008000": "6a80"}}, None),
]


@case("SIM-1", "every unmeasured (⚠️) card answer on the signing path is treated as a refusal (any code), RESET")
def _sim1(c):
    for name, knobs, special in _SIM1:
        st = card()
        if special == "empty9c":
            st["slot9c"] = None
        s = sim_for(st, **knobs)
        out = go(s)
        c(out["exc"] is not None and out["exc"].code in CODES and out["sig"] is None, "%s: %s" % (name, code(out)))
        c(resets(s) == 1 and leaves(s) == 0, "%s: RESET %d" % (name, resets(s)))
    c(set(k for k, _v in pivsim.UNVERIFIED.items()) >= {"bad-length-or-tlv", "command-between-verify-and-genauth",
                                                        "empty-9c-metadata"}, "UNVERIFIED list incomplete")


# ---------------------------------------------------------------- SIMSELF: the test double vs design §5.2


def _raw(state=None, **knobs):
    s = pivsim.PivSim(state or card(), present_at_start=True, **knobs)
    s.connect(pivsim.READERS[0], True)
    return s


def _sw(r):
    return r[-2:].hex()


@case("SIMSELF", "§5.2 rows: no SELECT 6d00, CLA 6e00, unknown INS 6d00, 7C 22 rejected, no PIN 6982, wrong PIN "
      "63Cx, 6983 when used up, count 9000 when verified, command between -> 6982, RESET clears V, LEAVE keeps it",
      needs_product=False)
def _simself(c):
    s = _raw()
    c(_sw(s.transmit(bytes.fromhex("00f7009c00"))) == "6d00", "no SELECT")
    sel = bytes.fromhex("00a4040005a00000030800")
    c(_sw(s.transmit(sel)) == "9000", "SELECT")
    c(_sw(s.transmit(bytes.fromhex("80f7009c00"))) == "6e00", "CLA")
    c(_sw(s.transmit(bytes.fromhex("00e2000000"))) == "6d00", "unknown INS")
    dg = hashlib.sha256(b"x").digest()
    bad = bytes.fromhex("0087119c247c2282008120") + dg + b"\x00"
    c(_sw(s.transmit(bad)) != "9000", "7C 22 accepted")
    ga = bytes.fromhex("0087119c267c2482008120") + dg + b"\x00"
    c(_sw(s.transmit(ga)) == "6982", "GEN AUTH without PIN")
    vd = lambda p: bytes.fromhex("0020008008") + p.encode() + b"\xff" * (8 - len(p))  # noqa: E731
    c(_sw(s.transmit(vd("000000"))) == "63c2", "wrong PIN")
    c(_sw(s.transmit(bytes.fromhex("00200080"))) == "63c2", "count consumes")
    c(_sw(s.transmit(vd(PIN))) == "9000", "right PIN")
    c(_sw(s.transmit(bytes.fromhex("00200080"))) == "9000", "count when verified")
    c(_sw(s.transmit(ga)) == "6982", "a command between VERIFY and GEN AUTH")
    c(_sw(s.transmit(vd(PIN))) == "9000" and _sw(s.transmit(ga)) == "9000", "VERIFY then GEN AUTH")
    c(s.disconnect(False) and s.st["V"], "LEAVE cleared V")
    s.connect(pivsim.READERS[0], True)
    c(s.disconnect(True) and not s.st["V"], "RESET kept V")
    s2 = _raw(card(pin_left=1))
    s2.transmit(sel)
    c(_sw(s2.transmit(vd("000000"))) == "63c0" and _sw(s2.transmit(vd(PIN))) == "6983", "used up")
    s3 = _raw(touch=False)
    s3.transmit(sel)
    s3.transmit(vd(PIN))
    t0 = s3.clock.monotonic()
    c(_sw(s3.transmit(ga)) == "6982" and s3.clock.monotonic() - t0 >= pivsim.TOUCH_WINDOW, "no touch")
    c(s3.other_connect(False) == pivsim.E_SHARING, "second client during exclusive")
    st = card()
    st["slot9c"] = None
    s4 = _raw(st)
    s4.transmit(sel)
    c(_sw(s4.transmit(bytes.fromhex("00f7009c00"))) == "6a88", "empty 9C metadata")
    c(_sw(s4.transmit(bytes.fromhex("0047009c0bac09800111aa0103ab010200"))) == "6982", "GENERATE without mgm auth")
    c(_sw(s4.transmit(bytes.fromhex("00f99c0000"))) != "9000", "ATTEST on an empty 9C")


# ---------------------------------------------------------------- runner


@case("REV-2", "a TERM that lands in the cleanup's hold() before `held` is set -> exactly one RESET, a CardRefused "
      "(interrupted after a signature, the earlier refusal kept after a refusal), never a raw exception")
def _rev2(c):
    orig = pivcard._SignalScope.hold
    for name, k_pub, want in (("after the signature", PUB1, "interrupted"), ("after a refusal", PUB2, "9c-not-k")):
        s = sim_for()

        def hold(self, _s=s):
            # white-box: the handler runs at the first instruction of hold(), i.e. before `held` is set; only once
            # the card was used (the connect loop's hold() comes before any transmit)
            if _s.n_tx > 0 and not self.fired:
                self._handler(signal.SIGTERM, None)
            return orig(self)
        before = signal.getsignal(signal.SIGTERM)
        pivcard._SignalScope.hold = hold
        try:
            out = go(s, k_pub=k_pub)
        finally:
            pivcard._SignalScope.hold = orig
        c(out["other"] is None, "%s: a raw exception left sign(): %r" % (name, out["other"]))
        c(code(out) == want, "%s: want %s, got %s" % (name, want, code(out)))
        c(out["exc"] is None or out["exc"].code in CODES, "%s: code not in the frozen list" % name)
        if want == "interrupted":
            c(getattr(out["exc"], "signum", None) == signal.SIGTERM, "%s: signum %s" % (
                name, getattr(out["exc"], "signum", None)))
        c(out["sig"] is None, "%s: a signature was returned" % name)
        c(resets(s) == 1 and leaves(s) == 0 and not s.st["V"], "%s: RESET %d LEAVE %d V %s" % (
            name, resets(s), leaves(s), s.st["V"]))
        c(signal.getsignal(signal.SIGTERM) is before, "%s: TERM handler not restored" % name)


class _Runaway(BaseException):
    """the test's own stop for a reader without a bound (not an Exception: pivcard's transport guard must not eat it)"""


@case("REV-3", "61xx chaining without progress (61 00 with no data forever; 1 byte and 61 01 forever) -> "
      "bad-response within 64 GET RESPONSE rounds, RESET once, no PIN")
def _rev3(c):
    for name, ans in (("61 00 with no data", b"\x61\x00"), ("1 byte and 61 01", b"\x41\x61\x01")):
        s = sim_for(sw_override={"00f7009c00": "6100"})      # the first metadata answer: 61 00, no data
        orig = s.transmit
        n = {"gr": 0}

        def tx(apdu, _o=orig, _n=n, _a=ans):
            if bytes(apdu)[:2] == b"\x00\xc0":
                _n["gr"] += 1
                if _n["gr"] > 5000:
                    raise _Runaway("more than 5000 GET RESPONSE rounds")
                return _a
            return _o(apdu)
        s.transmit = tx
        out = go(s)
        c(code(out) == "bad-response", "%s: want bad-response, got %s" % (name, code(out)))
        c(n["gr"] <= 64, "%s: %d GET RESPONSE rounds" % (name, n["gr"]))
        c(resets(s) == 1 and out["asked"] == 0, "%s: RESET %d asked %d" % (name, resets(s), out["asked"]))


def main():
    real_sleep = time.sleep

    def no_sleep(_s):
        raise AssertionError("time.sleep called: waits must go through the injected clock")
    time.sleep = no_sleep
    try:
        for row, name, fn, needs in CASES:
            if needs and pivcard is None:
                rec(row, name, False, MISSING)
                continue
            c = Check()
            try:
                fn(c)
            except BaseException as x:  # noqa: BLE001 — a crash (even a stray signal exception) is a FAIL of that case
                c.bad.append("crash: %s" % "".join(traceback.format_exception_only(type(x), x)).strip()[:300])
            if c.n == 0 and not c.bad:
                c.bad.append("no assertion ran")
            rec(row, name, not c.bad, "; ".join(c.bad)[:600])
        if pivcard is not None:
            got = set(getattr(pivcard, "CODES", ()))
            rec("CONTRACT", "pivcard.CODES is the frozen refusal list", got == CODES, "diff %s" % (got ^ CODES))
        else:
            rec("CONTRACT", "pivcard.CODES is the frozen refusal list", False, MISSING)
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
    print("pivcard-405: %d pass, %d fail, %d run; trace rows %d/%d cases pass over %d rows%s" % (
        len(results) - len(bad), len(bad), len(results), len(trace) - len(tbad), len(trace),
        len({r[0] for r in trace}), (" [%s]" % MISSING) if MISSING else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
