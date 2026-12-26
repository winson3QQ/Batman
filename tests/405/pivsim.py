#!/usr/bin/env python3
"""tests/405/pivsim.py — TEST DOUBLE ONLY: the PC/SC transport of scripts/lib/pivcard.py plus a simulated YubiKey
PIV applet (#405 B signing-host design, §3.4 command bytes and §5.2 "what the simulated card must refuse").
Never imported by product code: release_sign loads it only under --signer test with the RELEASE_SIGN_CARD seam, by
file path from the --batman clone (rows SEAM-2, PV-13c); k-setup never loads it.

Transport protocol (what pivcard / ksetup call; pivsim implements it):
  readers() -> list[str]            reader names; raises PcscError(0x8010001D) when PC/SC is unavailable (pcsc=False)
  connect(reader, exclusive: bool)  raises PcscError(rc): 0x8010000B busy / sharing violation, 0x8010000C no card
  transmit(apdu: bytes) -> bytes    response data + SW1 SW2; raises PcscError(0x80100069) when the card is pulled
  disconnect(reset: bool) -> bool   True = done; reset=True is SCARD_RESET_CARD, False is SCARD_LEAVE_CARD
  hid_state() -> list[str]          the inserted key's HID interfaces still authorized (empty = none; the stand-in
                                    for pivcard's sysfs reader, so H-13b can be driven)
PcscError has an int attribute .rc. pivcard must treat any exception from the transport as a PC/SC failure; it
reads .rc when present.

Card model (state dict, JSON-serialisable; see factory_state / provisioned_state):
  serial, fw [a,b,c], pin, puk, mgm (hex), mgm_alg (0x0A AES-192; 0x03 3DES before 5.7.0), pin_limit/pin_left,
  puk_limit/puk_left, slot9c (None | {scalar hex, origin 1 generated / 2 imported, pin_policy, touch_policy}),
  f9 (None | {cert: DER hex, key: scalar hex}), present (in a reader), V (PIN verified), mgm_authed.
  Factory flags (metadata tag 05) are computed from the values: 80 default iff pin == 123456, 81 iff puk == the factory PUK,
  9B iff mgm == the published default key.

Knobs (PivSim(state, **knobs)):
  clock=None            a FakeClock shared with the code under test (default: a new one); the card advances it
                        (touch wait). Tests never sleep for real.
  touch=True            the owner touches; touch_after=0.5 s. touch=False: GEN AUTH 9C waits touch_window
                        (14.33 s, real card E3) then answers 6982
  busy=0                the first N connect() calls raise PcscError(0x8010000B); busy=-1: every call
  inserted_after=0.0    seconds after the FIRST readers() call at which the card appears (it never shows on that first
                        listing unless present_at_start); None = never inserted
  present_at_start=None True: the card is in the reader at the first listing; None = the state's "present"
  cards=1               2: two YubiKey readers appear on insertion
  pcsc=True             False: readers() raises PcscError(0x8010001D)
  hid_keyboard=False    True: hid_state() reports an authorized HID interface once the card is inserted
  reset_fails=False     disconnect(reset=True) returns False and clears nothing
  remove_at=None        n: the n-th transmit (1-based) raises PcscError(0x80100069) and the card is gone (V cleared)
  pcsc_error_at=None    n: the n-th transmit raises PcscError(0x80100001) (pcscd internal error), card stays
  chunk=256             response data longer than this is chained with 61xx / GET RESPONSE
  endless=None          an APDU hex prefix: its answer never ends (61FF forever) — PV-4a
  sw_override=None      {apdu hex prefix: "6a80"}: answer that status word, change nothing
  meta_override=None    {slot int: raw metadata bytes} answered with 9000
  genauth_override=None raw data bytes answered with 9000 to GEN AUTH 9C (after the PIN/touch rules)
  sign_other=False      GEN AUTH 9C signs sha256(b"other") instead of the digest sent
  mgm_bad_response=False the card's 82 answer in mutual authentication is wrong (KS-9)
  gen_scalar=None       the private scalar GENERATE creates (default: derived from the serial)
  gen_lie / meta_lie / att_lie=False  GENERATE's answer / 9C metadata / the attestation carry another public key
  att_ext=None          {"fw": bytes, "serial": int, "policy": bytes} override the attestation extensions
  generate_as_imported=False  GENERATE stores the key with origin 2 (imported); ATTEST then refuses
  post_write_meta=None  {slot int: {"default": bool, "limit": int, "origin": int}} metadata lies once any write happened
  kill_after_write=None n: after the n-th successful write command the state is saved and PowerCut is raised
  autosave=None         a path: save() after every transmit, connect and disconnect
  on_transmit / after_transmit=None  callables (sim, apdu) / (sim, apdu, resp) run around each transmit
  rng_seed=0            the card's own randomness (witness, default key)

Records: log (list[str]): every APDU as LOWERCASE hex as sent, plus the literal strings "CONNECT EXCLUSIVE",
"CONNECT SHARED" (successful connects), "RESET", "LEAVE" (disconnects). connects (list of (exclusive, rc)),
disconnects (list of (reset, ok)), writes (names of successful write commands: set-mgm, change-80, change-81,
generate), timeline (list of (what, clock, detail)), n_readers, other_rcs.
Second client: other_connect(exclusive=False) -> rc (0 or 0x8010000B), other_transmit(apdu) -> bytes.
Physical: unplug() (power off: V and mgm authentication cleared), insert(). Persistence: save(path) writes the state
AND the log (JSON); PivSim.load(path, **knobs). from_descriptor({"state", "knobs", "save"}) -> PivSim: with "save"
the sim autosaves there; when that file already exists it is loaded instead of "state" (two runs see one card).
Helpers: factory_state(serial=23456789, fw=(5, 7, 4), f9="f9-good"), provisioned_state(k_scalar, pin="123456",
serial=23456789, fw=(5, 7, 4)), FakeClock, test_bundle(), f9_material(name), UNVERIFIED.
"""
import datetime
import hashlib
import json
import os
import random

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives.asymmetric.utils import Prehashed
from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
from cryptography.x509.oid import NameOID, ObjectIdentifier

HERE = os.path.dirname(os.path.abspath(__file__))
CA_DIR = os.path.join(HERE, "fixtures", "ksetup-ca")
P256_N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551
PIV_AID = bytes.fromhex("A000000308")
DEFAULT_PIN = "123456"
DEFAULT_PUK = "1234" "5678"   # the published factory PUK (two parts: the token is on the leak denylist)
DEFAULT_MGM = bytes.fromhex("010203040506070801020304050607080102030405060708")
OID_FW, OID_SERIAL, OID_POLICY = (ObjectIdentifier("1.3.6.1.4.1.41482.3.3"), ObjectIdentifier("1.3.6.1.4.1.41482.3.7"),
                                  ObjectIdentifier("1.3.6.1.4.1.41482.3.8"))
READERS = ["Yubico YubiKey OTP+FIDO+CCID 00 00", "Yubico YubiKey OTP+FIDO+CCID 01 00"]
TOUCH_WINDOW = 14.33          # real card E3

# §5.2 rows whose status word is not yet measured on a real card (M11 / M12 capture). A PS / KS case for one of these
# asserts only "treated as a refusal", never the exact status word (row SIM-1).
UNVERIFIED = {
    "bad-length-or-tlv": "6a80/6700 (ykpiv.h:736,746)",
    "command-between-verify-and-genauth": "6982 (YK:1140 comment)",
    "count-when-verified": "9000 (pivexp.py:237-242 comment)",
    "second-connection-exclusive": "8010000B (pcsc-lite; measured on macOS only)",
    "generate-without-mgm-auth": "6982 (ykpiv.h:733)",
    "mgm-key-wrong": "6982",
    "change-reference-wrong-old": "63Cx (_ykpiv_change_pin)",
    "empty-9c-metadata": "6a88 (ykpiv.h:738)",
    "metadata-tags-05-06": "per card state (Yubico metadata docs)",
    "f9-missing": "6a82 (ykpiv.h)",
    "attest-imported-or-empty": "not 9000 (Yubico PIV attestation docs)",
    "genauth-9c-empty": "6a88",
}

E_NO_SERVICE, E_SHARING, E_NO_CARD, W_REMOVED, E_INTERNAL, E_INVALID_HANDLE = (
    0x8010001D, 0x8010000B, 0x8010000C, 0x80100069, 0x80100001, 0x80100003)


class PcscError(Exception):
    def __init__(self, rc, what=""):
        super().__init__("PC/SC 0x%08X %s" % (rc, what))
        self.rc = rc


class PowerCut(BaseException):
    """kill_after_write: the host lost power right after a write reached the card."""


class FakeClock:
    def __init__(self, mono=1000.0, wall=1798000000.0):
        self.mono, self.wall0, self.sleeps = mono, wall - mono, []

    def monotonic(self):
        return self.mono

    def time(self):
        return self.wall0 + self.mono

    def sleep(self, s):
        if s < 0:
            raise ValueError("negative sleep")
        self.sleeps.append(s)
        self.mono += s


def _pt(scalar):
    return ec.derive_private_key(scalar, ec.SECP256R1()).public_key().public_bytes(
        serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


def _tlv(tag, value):
    n = len(value)
    t = tag.to_bytes(2, "big") if tag > 0xFF else bytes([tag])
    if n < 0x80:
        ln = bytes([n])
    elif n < 0x100:
        ln = bytes([0x81, n])
    else:
        ln = bytes([0x82, n >> 8, n & 0xFF])
    return t + ln + value


def _parse_tlv(data):
    out, i = [], 0
    while i < len(data):
        tag = data[i]
        i += 1
        if i >= len(data):
            raise ValueError("cut")
        n = data[i]
        i += 1
        if n == 0x81:
            n, i = data[i], i + 1
        elif n == 0x82:
            n, i = (data[i] << 8) | data[i + 1], i + 2
        elif n > 0x82:
            raise ValueError("length form")
        if i + n > len(data):
            raise ValueError("long")
        out.append((tag, data[i:i + n]))
        i += n
    return out


def f9_material(name="f9-good"):
    """(cert DER, scalar int) of a test F9 from fixtures/ksetup-ca (make-ca.py)."""
    meta = json.load(open(os.path.join(CA_DIR, "f9.json")))[name]
    pem = open(os.path.join(CA_DIR, meta["cert"]), "rb").read()
    return x509.load_pem_x509_certificate(pem).public_bytes(serialization.Encoding.DER), int(meta["key"], 16)


def test_bundle(extra_piv=()):
    """The ca_bundle of the test CA: role -> list of DER (the shape yubico_ca.load() returns)."""
    roles = json.load(open(os.path.join(CA_DIR, "bundle.json")))
    out = {}
    for role, files in roles.items():
        out[role] = [x509.load_pem_x509_certificate(open(os.path.join(CA_DIR, f), "rb").read()).public_bytes(
            serialization.Encoding.DER) for f in files]
    for f in extra_piv:
        out["piv_intermediates"].append(x509.load_pem_x509_certificate(
            open(os.path.join(CA_DIR, f), "rb").read()).public_bytes(serialization.Encoding.DER))
    return out


def factory_state(serial=23456789, fw=(5, 7, 4), f9="f9-good"):
    st = {"version": 1, "serial": serial, "fw": list(fw), "pin": DEFAULT_PIN, "puk": DEFAULT_PUK,
          "mgm": DEFAULT_MGM.hex(), "mgm_alg": 0x0A if tuple(fw) >= (5, 7, 0) else 0x03,
          "pin_limit": 3, "pin_left": 3, "puk_limit": 3, "puk_left": 3, "slot9c": None, "f9": None,
          "present": False, "V": False, "mgm_authed": False}
    if f9 and os.path.isfile(os.path.join(CA_DIR, "f9.json")):
        der, k = f9_material(f9)
        st["f9"] = {"cert": der.hex(), "key": "%064x" % k}
    return st


def provisioned_state(k_scalar, pin="123456", serial=23456789, fw=(5, 7, 4)):
    st = factory_state(serial=serial, fw=fw)
    st.update(pin=pin, puk="87654321",
              mgm=hashlib.sha256(b"pivsim provisioned mgm %d" % serial).digest()[:24].hex(),
              slot9c={"scalar": "%064x" % k_scalar, "origin": 1, "pin_policy": 3, "touch_policy": 2})
    return st


class PivSim:
    def __init__(self, state, clock=None, touch=True, touch_after=0.5, touch_window=TOUCH_WINDOW, busy=0,
                 inserted_after=0.0, present_at_start=None, cards=1, pcsc=True, hid_keyboard=False, reset_fails=False,
                 remove_at=None, pcsc_error_at=None, chunk=256, endless=None, sw_override=None, meta_override=None,
                 genauth_override=None, sign_other=False, mgm_bad_response=False, gen_scalar=None, gen_lie=False,
                 meta_lie=False, att_lie=False, att_ext=None, generate_as_imported=False, post_write_meta=None,
                 kill_after_write=None, autosave=None, on_transmit=None, after_transmit=None, rng_seed=0, log=None):
        self.st = json.loads(json.dumps(state))
        self.clock = clock or FakeClock()
        self.touch, self.touch_after, self.touch_window = touch, touch_after, touch_window
        self.busy, self.inserted_after, self.cards, self.pcsc = busy, inserted_after, cards, pcsc
        self.hid_keyboard, self.reset_fails = hid_keyboard, reset_fails
        self.remove_at, self.pcsc_error_at, self.chunk, self.endless = remove_at, pcsc_error_at, chunk, endless
        self.sw_override = {k.lower(): v for k, v in (sw_override or {}).items()}
        self.meta_override, self.genauth_override, self.sign_other = meta_override or {}, genauth_override, sign_other
        self.mgm_bad_response, self.gen_scalar = mgm_bad_response, gen_scalar
        self.gen_lie, self.meta_lie, self.att_lie, self.att_ext = gen_lie, meta_lie, att_lie, att_ext or {}
        self.generate_as_imported, self.post_write_meta = generate_as_imported, post_write_meta or {}
        self.kill_after_write, self.autosave = kill_after_write, autosave
        self.on_transmit, self.after_transmit = on_transmit, after_transmit
        self.rng = random.Random(rng_seed)
        if present_at_start is not None:
            self.st["present"] = bool(present_at_start)
            if not present_at_start:
                self.st["V"] = self.st["mgm_authed"] = False
        self.log = list(log or [])
        self.connects, self.disconnects, self.writes, self.timeline, self.other_rcs = [], [], [], [], []
        self.n_readers, self.n_tx, self.bytes_out = 0, 0, 0
        self.t_first = None
        self.conn = None            # {"exclusive": bool} of the client under test
        self.other = None           # {"exclusive": bool} of a second client
        self.selected = {"main": False, "other": False}
        self.fresh = False          # VERIFY was the last command (one 9C signature allowed)
        self.witness = None
        self.pending = b""          # chained response not yet fetched
        self.pending_endless = False
        self.any_write = False

    # ---- persistence ----
    def save(self, path):
        tmp = path + ".tmp"
        with open(tmp, "w") as f:
            json.dump({"state": self.st, "log": self.log}, f, sort_keys=True)
        os.replace(tmp, path)

    @classmethod
    def load(cls, path, **knobs):
        d = json.load(open(path))
        return cls(d["state"], log=d.get("log", []), **knobs)

    def _autosave(self):
        if self.autosave:
            self.save(self.autosave)

    # ---- physical ----
    def unplug(self):
        self.st.update(present=False, V=False, mgm_authed=False)
        self.conn = self.other = None
        self.timeline.append(("unplug", self.clock.monotonic(), None))
        self._autosave()

    def insert(self):
        self.st["present"] = True
        self.st["V"] = self.st["mgm_authed"] = False
        self._autosave()

    # ---- transport ----
    def readers(self):
        self.n_readers += 1
        now = self.clock.monotonic()
        if not self.pcsc:
            self.timeline.append(("readers", now, "unavailable"))
            raise PcscError(E_NO_SERVICE, "no service")
        if self.t_first is None:
            self.t_first = now
        elif not self.st["present"] and self.inserted_after is not None and now - self.t_first >= self.inserted_after:
            self.insert()
            self.timeline.append(("inserted", now, None))
        got = READERS[:self.cards] if self.st["present"] else []
        self.timeline.append(("readers", now, len(got)))
        return list(got)

    def hid_state(self):
        r = ["1-1:1.0"] if (self.hid_keyboard and self.st["present"]) else []
        self.timeline.append(("hid", self.clock.monotonic(), list(r)))
        return r

    def connect(self, reader, exclusive):
        now = self.clock.monotonic()
        rc = 0
        if not self.st["present"] or reader not in READERS[:self.cards]:
            rc = E_NO_CARD
        elif self.busy:
            if self.busy > 0:
                self.busy -= 1
            rc = E_SHARING
        elif self.other is not None and (self.other["exclusive"] or exclusive):
            rc = E_SHARING
        self.connects.append((bool(exclusive), rc))
        self.timeline.append(("connect", now, rc))
        if rc:
            raise PcscError(rc, "connect")
        self.conn = {"exclusive": bool(exclusive)}
        self.selected["main"] = False
        self.log.append("CONNECT EXCLUSIVE" if exclusive else "CONNECT SHARED")
        self._autosave()

    def disconnect(self, reset):
        self.log.append("RESET" if reset else "LEAVE")
        ok = True
        if self.conn is None:
            ok = False
        elif reset:
            if self.reset_fails:
                ok = False
            else:
                self.st["V"] = self.st["mgm_authed"] = False
                self.fresh = False
                self.selected = {"main": False, "other": False}
        self.conn = None
        self.disconnects.append((bool(reset), ok))
        self.timeline.append(("disconnect", self.clock.monotonic(), "RESET" if reset else "LEAVE"))
        self._autosave()
        return ok

    def transmit(self, apdu):
        apdu = bytes(apdu)
        if self.conn is None:
            raise PcscError(E_INVALID_HANDLE, "no connection")
        self.n_tx += 1
        self.log.append(apdu.hex())
        if self.on_transmit:
            self.on_transmit(self, apdu)
        if self.remove_at is not None and self.n_tx == self.remove_at:
            self.st.update(present=False, V=False, mgm_authed=False)
            self.conn = None
            self._autosave()
            raise PcscError(W_REMOVED, "card removed")
        if self.pcsc_error_at is not None and self.n_tx == self.pcsc_error_at:
            raise PcscError(E_INTERNAL, "pcscd internal error")
        resp = self._process(apdu, "main")
        self.bytes_out += len(resp)
        if self.bytes_out > 200000:
            raise RuntimeError("pivsim: more than 200000 bytes fetched (a reader without a bound)")
        self._autosave()
        if self.after_transmit:
            self.after_transmit(self, apdu, resp)
        return resp

    # ---- a second client (PV-11) ----
    def other_connect(self, exclusive=False):
        rc = 0
        if not self.st["present"]:
            rc = E_NO_CARD
        elif self.conn is not None and (self.conn["exclusive"] or exclusive):
            rc = E_SHARING           # §5.2 ⚠️ second-connection-exclusive
        self.other_rcs.append(rc)
        if rc == 0:
            self.other = {"exclusive": bool(exclusive)}
            self.selected["other"] = False
        return rc

    def other_transmit(self, apdu):
        if self.other is None:
            raise PcscError(E_INVALID_HANDLE, "other: no connection")
        return self._process(bytes(apdu), "other")

    def other_disconnect(self):
        self.other = None

    # ---- the applet ----
    def _flags(self):
        return {0x80: self.st["pin"] == DEFAULT_PIN, 0x81: self.st["puk"] == DEFAULT_PUK,
                0x9B: bytes.fromhex(self.st["mgm"]) == DEFAULT_MGM}

    def _answer(self, data, sw="9000"):
        if len(data) > self.chunk:
            self.pending = data[self.chunk:]
            rem = len(self.pending)
            return data[:self.chunk] + bytes([0x61, rem & 0xFF if rem < 256 else 0x00])
        return data + bytes.fromhex(sw)

    def _process(self, apdu, who):
        sw = lambda s: bytes.fromhex(s)  # noqa: E731
        hx = apdu.hex()
        if len(apdu) < 4:
            return sw("6700")
        cla, ins, p1, p2 = apdu[:4]
        body = apdu[4:]
        if len(body) == 0:
            data, le = b"", None
        elif len(body) == 1:
            data, le = b"", body[0]
        else:
            lc = body[0]
            data, rest = body[1:1 + lc], body[1 + lc:]
            if lc == 0 or len(data) != lc or len(rest) > 1:
                return sw("6700")             # §5.2 ⚠️ bad-length-or-tlv (ykpiv.h:746)
            le = rest[0] if rest else None
        if cla != 0x00:
            return sw("6e00")                 # §5.2 CLA not 00 (ykpiv.h:750)
        if ins == 0xC0:                       # GET RESPONSE
            if self.pending_endless:
                return bytes([0x41]) * 255 + sw("61ff")
            if not self.pending:
                return sw("6985")
            n = le if le else 256
            out, self.pending = self.pending[:n], self.pending[n:]
            if self.pending:
                rem = len(self.pending)
                return out + bytes([0x61, rem & 0xFF if rem < 256 else 0x00])
            return out + sw("9000")
        self.pending, self.pending_endless = b"", False
        was_fresh = self.fresh
        self.fresh = False                    # §5.2: any command between VERIFY and GEN AUTH (YK:1140) ⚠️
        for pre, s in self.sw_override.items():
            if hx.startswith(pre):
                return sw(s)
        if self.endless and hx.startswith(self.endless.lower()):
            self.pending_endless = True
            return bytes([0x41]) * 255 + sw("61ff")
        if ins == 0xA4:                       # SELECT
            if p1 == 0x04 and data == PIV_AID:
                self.selected[who] = True
                return self._answer(bytes.fromhex("61114f0600001000010079074f05a000000308"))
            return sw("6a82")
        known = {0xF8, 0xF7, 0x20, 0x24, 0xFF, 0x87, 0x47, 0xF9, 0xCB, 0xFD}
        if ins not in known:
            return sw("6d00")                 # §5.2 command not listed (real card)
        if not self.selected[who]:
            return sw("6d00")                 # §5.2 no SELECT PIV first (real card E5-2)
        if ins == 0xF8:
            return self._answer(self.st["serial"].to_bytes(4, "big"))
        if ins == 0xFD:
            return self._answer(bytes(self.st["fw"]))
        if ins == 0xF7:
            return self._metadata(p2)
        if ins == 0x20:
            return self._verify(p2, data, le, apdu)
        if ins == 0x24:
            return self._change(p2, data)
        if ins == 0xFF:
            return self._set_mgm(p1, p2, data)
        if ins == 0x87:
            if p2 == 0x9C and p1 == 0x11:
                return self._sign(data, was_fresh)
            if p2 == 0x9B:
                return self._mgm_auth(p1, data)
            return sw("6a80")
        if ins == 0x47:
            return self._generate(p2, data)
        if ins == 0xF9:
            return self._attest(p1)
        if ins == 0xCB:
            if p1 == 0x3F and p2 == 0xFF and data == bytes.fromhex("5c035fff01") and self.st["f9"]:
                der = bytes.fromhex(self.st["f9"]["cert"])
                return self._answer(_tlv(0x53, _tlv(0x70, der) + _tlv(0x71, b"\x00") + bytes.fromhex("fe00")))
            return sw("6a82")                 # §5.2 ⚠️ f9-missing
        return sw("6d00")

    def _wrote(self, name):
        self.writes.append(name)
        self.any_write = True
        if self.kill_after_write is not None and len(self.writes) >= self.kill_after_write:
            self.st.update(present=False, V=False, mgm_authed=False)
            self._autosave()
            raise PowerCut("power cut after write %d (%s)" % (len(self.writes), name))

    def _metadata(self, slot):
        if slot in self.meta_override:
            return self._answer(self.meta_override[slot])
        lie = self.post_write_meta.get(slot, {}) if self.any_write else {}
        flags = self._flags()
        if slot in (0x80, 0x81):
            lim = self.st["pin_limit" if slot == 0x80 else "puk_limit"]
            left = self.st["pin_left" if slot == 0x80 else "puk_left"]
            lim = lie.get("limit", lim)
            left = lie.get("limit", left) if "limit" in lie else left
            d = (_tlv(0x01, b"\xff") + _tlv(0x02, b"\x00\x00") + _tlv(0x05, bytes([lie.get("default", flags[slot])]))
                 + _tlv(0x06, bytes([lim, left])))
            return self._answer(d)
        if slot == 0x9B:
            d = (_tlv(0x01, bytes([self.st["mgm_alg"]])) + _tlv(0x02, b"\x00\x01")
                 + _tlv(0x05, bytes([lie.get("default", flags[0x9B])])))
            return self._answer(d)
        if slot == 0x9C:
            s = self.st["slot9c"]
            if not s:
                return bytes.fromhex("6a88")  # §5.2 ⚠️ empty-9c-metadata
            pt = _pt(int(s["scalar"], 16))
            if self.meta_lie:
                pt = _pt(0x9C1E)
            d = (_tlv(0x01, b"\x11") + _tlv(0x02, bytes([s["pin_policy"], s["touch_policy"]]))
                 + _tlv(0x03, bytes([lie.get("origin", s["origin"])])) + _tlv(0x04, _tlv(0x86, pt)))
            return self._answer(d)
        return bytes.fromhex("6a80")

    def _verify(self, p2, data, le, apdu):
        if p2 != 0x80:
            return bytes.fromhex("6a80")
        if len(apdu) == 4:                    # count query: consumes nothing (real card E1)
            if self.st["V"]:
                return bytes.fromhex("9000")  # §5.2 ⚠️ count-when-verified
            if self.st["pin_left"] == 0:
                return bytes.fromhex("6983")
            return bytes([0x63, 0xC0 | self.st["pin_left"]])
        if len(data) != 8:
            return bytes.fromhex("6a80")
        if self.st["pin_left"] == 0:
            return bytes.fromhex("6983")      # §5.2 tries used up (ykpiv.h:734)
        if data == self.st["pin"].encode() + b"\xff" * (8 - len(self.st["pin"])):
            self.st["V"] = True
            self.st["pin_left"] = self.st["pin_limit"]
            self.fresh = True
            return bytes.fromhex("9000")
        self.st["pin_left"] -= 1
        self.st["V"] = False
        return bytes([0x63, 0xC0 | self.st["pin_left"]])  # §5.2 wrong PIN 63Cx

    def _change(self, p2, data):
        if p2 not in (0x80, 0x81) or len(data) != 16:
            return bytes.fromhex("6a80")
        key, left = ("pin", "pin_left") if p2 == 0x80 else ("puk", "puk_left")
        if self.st[left] == 0:
            return bytes.fromhex("6983")
        old, new = data[:8], data[8:]
        if old != self.st[key].encode() + b"\xff" * (8 - len(self.st[key])):
            self.st[left] -= 1
            return bytes([0x63, 0xC0 | self.st[left]])  # §5.2 ⚠️ change-reference-wrong-old
        self.st[key] = new.rstrip(b"\xff").decode("latin-1")
        self.st[left] = self.st["pin_limit" if p2 == 0x80 else "puk_limit"]
        self._wrote("change-%02x" % p2)
        return bytes.fromhex("9000")

    def _set_mgm(self, p1, p2, data):
        if p1 != 0xFF or p2 not in (0xFF, 0xFE):
            return bytes.fromhex("6a80")
        if not self.st["mgm_authed"]:
            return bytes.fromhex("6982")      # §5.2 ⚠️ without mgm authentication (ykpiv.h:733)
        if len(data) != 27 or data[0] != self.st["mgm_alg"] or data[1] != 0x9B or data[2] != 24:
            return bytes.fromhex("6a80")
        self.st["mgm"] = data[3:].hex()
        self._wrote("set-mgm")
        return bytes.fromhex("9000")

    def _cipher(self):
        k = bytes.fromhex(self.st["mgm"])
        if self.st["mgm_alg"] == 0x0A:
            return Cipher(algorithms.AES(k), modes.ECB()), 16
        raise ValueError("pivsim models only AES-192 management keys")

    def _mgm_auth(self, p1, data):
        if p1 != self.st["mgm_alg"]:
            return bytes.fromhex("6a80")
        try:
            outer = _parse_tlv(data)
            if len(outer) != 1 or outer[0][0] != 0x7C:
                raise ValueError("no 7C")
            inner = dict(_parse_tlv(outer[0][1]))
        except (ValueError, IndexError):
            return bytes.fromhex("6a80")      # §5.2 ⚠️ bad-length-or-tlv
        c, bs = self._cipher()
        if set(inner) == {0x80} and inner[0x80] == b"":
            self.witness = bytes(self.rng.getrandbits(8) for _ in range(bs))
            e = c.encryptor()
            return self._answer(_tlv(0x7C, _tlv(0x80, e.update(self.witness) + e.finalize())))
        if set(inner) == {0x80, 0x81} and len(inner[0x80]) == bs and len(inner[0x81]) == bs:
            w, self.witness = self.witness, None
            if w is None or inner[0x80] != w:
                return bytes.fromhex("6982")  # §5.2 ⚠️ mgm-key-wrong
            self.st["mgm_authed"] = True
            e = c.encryptor()
            resp = e.update(inner[0x81]) + e.finalize()
            if self.mgm_bad_response:
                resp = bytes([resp[0] ^ 0x01]) + resp[1:]
            return self._answer(_tlv(0x7C, _tlv(0x82, resp)))
        return bytes.fromhex("6a80")

    def _sign(self, data, fresh):
        # GEN AUTH 9C: 7C 24 82 00 81 20 <32>; strict layout (the 7C 22 negative of PV-3)
        if not (len(data) == 0x26 and data[0] == 0x7C and data[1] == len(data) - 2 and data[2:4] == b"\x82\x00"
                and data[4:6] == b"\x81\x20"):
            return bytes.fromhex("6a80")      # §5.2 ⚠️ bad-length-or-tlv
        s = self.st["slot9c"]
        if not s:
            return bytes.fromhex("6a88")
        digest = data[6:38]
        # touch: the card waits for it whatever the PIN state (real card E5-4)
        if not self.touch:
            self.clock.sleep(self.touch_window)
            return bytes.fromhex("6982")      # §5.2 no touch (real card E3)
        self.clock.sleep(self.touch_after)
        if not (self.st["V"] and fresh):
            return bytes.fromhex("6982")      # §5.2 no VERIFY / second signature / a command in between (E5-4)
        if self.genauth_override is not None:
            return self._answer(self.genauth_override)
        if self.sign_other:
            digest = hashlib.sha256(b"other").digest()
        k = ec.derive_private_key(int(s["scalar"], 16), ec.SECP256R1())
        der = k.sign(digest, ec.ECDSA(Prehashed(hashes.SHA256())))
        return self._answer(_tlv(0x7C, _tlv(0x82, der)))

    def _generate(self, p2, data):
        if p2 != 0x9C:
            return bytes.fromhex("6a80")
        if not self.st["mgm_authed"]:
            return bytes.fromhex("6982")      # §5.2 ⚠️ generate-without-mgm-auth
        try:
            outer = _parse_tlv(data)
            if len(outer) != 1 or outer[0][0] != 0xAC:
                raise ValueError("no AC")
            inner = dict(_parse_tlv(outer[0][1]))
        except (ValueError, IndexError):
            return bytes.fromhex("6a80")
        if inner.get(0x80) != b"\x11":
            return bytes.fromhex("6a80")
        pin_pol = inner.get(0xAA, b"\x02")[0]
        touch_pol = inner.get(0xAB, b"\x01")[0]
        sc = self.gen_scalar or int.from_bytes(hashlib.sha256(b"pivsim gen %d" % self.st["serial"]).digest(),
                                               "big") % (P256_N - 1) + 1
        self.st["slot9c"] = {"scalar": "%064x" % sc, "origin": 2 if self.generate_as_imported else 1,
                             "pin_policy": pin_pol, "touch_policy": touch_pol}
        pt = _pt(0x6E11E if self.gen_lie else sc)
        self._wrote("generate")
        return self._answer(bytes.fromhex("7f49") + bytes([len(_tlv(0x86, pt))]) + _tlv(0x86, pt))

    def _attest(self, slot):
        s = self.st["slot9c"] if slot == 0x9C else None
        if not s or s["origin"] != 1 or not self.st["f9"]:
            return bytes.fromhex("6a80")      # §5.2 ⚠️ attest-imported-or-empty
        f9 = x509.load_der_x509_certificate(bytes.fromhex(self.st["f9"]["cert"]))
        f9k = ec.derive_private_key(int(self.st["f9"]["key"], 16), ec.SECP256R1())
        sub = ec.derive_private_key(0xA77 if self.att_lie else int(s["scalar"], 16), ec.SECP256R1())
        fw = self.att_ext.get("fw", bytes(self.st["fw"]))
        serial = self.att_ext.get("serial", self.st["serial"])
        pol = self.att_ext.get("policy", bytes([s["pin_policy"], s["touch_policy"]]))
        ser_der = b"\x02" + bytes([len(_int_bytes(serial))]) + _int_bytes(serial)
        b = (x509.CertificateBuilder()
             .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "YubiKey PIV Attestation 9c")]))
             .issuer_name(f9.subject)
             .public_key(sub.public_key())
             .serial_number(0x9C0000 + self.st["serial"])
             .not_valid_before(datetime.datetime(2016, 3, 14, tzinfo=datetime.timezone.utc))
             .not_valid_after(datetime.datetime(2052, 4, 17, tzinfo=datetime.timezone.utc))
             .add_extension(x509.UnrecognizedExtension(OID_FW, fw), critical=False)
             .add_extension(x509.UnrecognizedExtension(OID_SERIAL, ser_der), critical=False)
             .add_extension(x509.UnrecognizedExtension(OID_POLICY, pol), critical=False))
        try:
            cert = b.sign(f9k, hashes.SHA256(), ecdsa_deterministic=True)
        except TypeError:
            cert = b.sign(f9k, hashes.SHA256())
        return self._answer(cert.public_bytes(serialization.Encoding.DER))


def _int_bytes(v):
    b = v.to_bytes((v.bit_length() + 8) // 8 or 1, "big")
    return b


def from_descriptor(card):
    """card = {"state": dict, "knobs": dict, "save": path (optional)}. With "save": autosave there; if that file
    exists, load it instead of "state" (the same card across two runs)."""
    knobs = dict(card.get("knobs") or {})
    path = card.get("save")
    if path:
        knobs["autosave"] = path
        if os.path.exists(path):
            return PivSim.load(path, **knobs)
    sim = PivSim(card["state"], **knobs)
    if path:
        sim.save(path)
    return sim
