#!/usr/bin/env python3
"""pivcard.py — the signing tool's own PIV client: one ES256 signature with the key in slot 9C of a YubiKey, over
PC/SC (#405 B signing-host design §3.3 steps 4-10 for the order, §3.4 for the command bytes). Standard library
(ctypes for libpcsclite) plus `cryptography`; no yubico-piv-tool, no other package.

Contract (tests/405/pivcard-405.py fixes it; the simulated card is tests/405/pivsim.py, never imported here):

  sign(transport, *, k_pub65, msg, ask_pin, hid_state, events, clock, say, insert_timeout=120.0, busy_timeout=10.0)
      -> 64 bytes r||s (low S), ES256 over msg by the key in 9C, verified against k_pub65 before it is returned.
      Any other outcome raises CardRefused(code) with code in CODES; nothing is ever signed on a refusal.
  transport   readers() -> [str]; connect(reader, exclusive); transmit(apdu) -> data+SW; disconnect(reset) -> bool.
              Errors carry .rc. PcscTransport is the real one (libpcsclite.so.1 through ctypes).
  hid_state   () -> list of HID interfaces of the inserted key still authorized (empty = none). On the signing
              host: settled_hid_state(), i.e. hid_authorized() after `udevadm settle` (at most 5 s). This release
              (option C: no signing host, no udev rule) passes hid_state=lambda: [] from release_sign (PivSigner.sign
              and k_setup): the check is not made. Residual until the signing host (#115): the key's OTP keyboard
              interface is turned off by the documented `ykman config usb --disable OTP` step, not checked by the tool.
  events      events(kind, detail): pin-tries-low {"left": n}, pin-already-verified {}, reset-failed {}.
  clock       monotonic(), time(), sleep(s): every wait goes through it (never time.sleep).
  secrets     the PIN appears in no say() line, refusal text, event, exception or output.

Once a connection is made it is ended with SCARD_RESET_CARD exactly once on every path (never LEAVE): a verified PIN
must not outlive the signing. Inside the card scope SIGTERM/INT/HUP/QUIT end the signing (RESET, then refusal
`interrupted` with .signum); SIGTSTP/TTIN/TTOU are ignored; every handler is put back on the way out.
"""
import ctypes
import hashlib
import os
import resource
import signal
import subprocess

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives.asymmetric.utils import (Prehashed, decode_dss_signature,
                                                              encode_dss_signature)

CODES = ("pcsc-unavailable", "card-present", "insert-timeout", "two-keys", "hid-present", "busy", "9c-not-k",
         "policy", "pin-limit", "factory-puk-or-mgm", "pin-locked", "pin-already-verified", "bad-status",
         "bad-pin-format", "wrong-pin", "no-touch", "bad-response", "bad-signature", "card-removed", "no-tty",
         "interrupted")

P256_N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551
MAX_RESPONSE = 4096           # design §3.4: total response data per command, chaining included
MAX_GET_RESPONSE = 64         # GET RESPONSE rounds per command (a real card sends up to 255 bytes a round)
POLL_INTERVAL = 1.0           # design §3.3 step 4: the reader list is looked at every second
CONNECT_RETRY = 0.25          # design §3.3 step 5
SCOPE_SIGNALS = (signal.SIGTERM, signal.SIGINT, signal.SIGHUP, signal.SIGQUIT)
IGNORED_SIGNALS = (signal.SIGTSTP, signal.SIGTTIN, signal.SIGTTOU)

# design §3.4 command bytes
APDU_SELECT = bytes.fromhex("00A4040005A00000030800")
APDU_PIN_COUNT = bytes.fromhex("00200080")
SLOT_SIGN, SLOT_PIN, SLOT_PUK, SLOT_MGM = 0x9C, 0x80, 0x81, 0x9B
ALG_P256 = 0x11
PIN_POLICY_ALWAYS, TOUCH_POLICY_ALWAYS, ORIGIN_GENERATED = 0x03, 0x02, 0x01
PIN_LIMIT = 3

YUBICO_VENDOR = "1050"
HID_CLASS = "03"


class CardRefused(Exception):
    """The card step refused. .code is one of CODES; .signum is set for `interrupted`."""

    def __init__(self, code, message, signum=None):
        if code not in CODES:
            code, message = "bad-status", "internal: unknown refusal %r (%s)" % (code, message)
        super().__init__("%s: %s" % (code, message))
        self.code = code
        self.signum = signum


class PcscError(Exception):
    """A PC/SC call failed; .rc is the 32-bit return code."""

    def __init__(self, rc, what=""):
        rc &= 0xFFFFFFFF
        super().__init__("PC/SC 0x%08X %s" % (rc, what))
        self.rc = rc


class _Interrupt(BaseException):
    """Raised by the scope's signal handler; BaseException so no `except Exception` of ours swallows it."""

    def __init__(self, signum):
        super().__init__(signum)
        self.signum = signum


# ---------------------------------------------------------------- the real transport (pcsc-lite, 64-bit Linux)

SCARD_SCOPE_USER = 0
SCARD_SHARE_EXCLUSIVE = 1
SCARD_PROTOCOL_T1 = 2
SCARD_LEAVE_CARD, SCARD_RESET_CARD = 0, 1
SCARD_E_INSUFFICIENT_BUFFER = 0x80100008
SCARD_E_NO_READERS_AVAILABLE = 0x8010002E
SCARD_E_INVALID_HANDLE = 0x80100003

# pcsc-lite on Linux (wintypes.h / pcsclite.h): DWORD = unsigned long, LONG = long, SCARDCONTEXT = SCARDHANDLE = LONG.
_DWORD = ctypes.c_ulong
_LONG = ctypes.c_long
_HANDLE = ctypes.c_long


class _IoRequest(ctypes.Structure):
    _fields_ = [("dwProtocol", _DWORD), ("cbPciLength", _DWORD)]


class PcscTransport:
    """The transport over libpcsclite.so.1. One card connection at a time; not thread-safe."""

    def __init__(self, lib=None):
        try:
            self._lib = ctypes.CDLL(lib or "libpcsclite.so.1")
            self._bind()
        except (OSError, AttributeError) as x:
            raise CardRefused("pcsc-unavailable", "the PC/SC library cannot be loaded (%s)" % type(x).__name__) \
                from None
        self._ctx = _HANDLE(0)
        rc = self._lib.SCardEstablishContext(_DWORD(SCARD_SCOPE_USER), None, None, ctypes.byref(self._ctx))
        if rc != 0:
            raise CardRefused("pcsc-unavailable", "no PC/SC context (rc 0x%08X)" % (rc & 0xFFFFFFFF))
        self._card = None
        self._proto = _DWORD(0)

    def _bind(self):
        lib = self._lib
        lib.SCardEstablishContext.argtypes = [_DWORD, ctypes.c_void_p, ctypes.c_void_p, ctypes.POINTER(_HANDLE)]
        lib.SCardEstablishContext.restype = _LONG
        lib.SCardReleaseContext.argtypes = [_HANDLE]
        lib.SCardReleaseContext.restype = _LONG
        lib.SCardListReaders.argtypes = [_HANDLE, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(_DWORD)]
        lib.SCardListReaders.restype = _LONG
        lib.SCardConnect.argtypes = [_HANDLE, ctypes.c_char_p, _DWORD, _DWORD, ctypes.POINTER(_HANDLE),
                                     ctypes.POINTER(_DWORD)]
        lib.SCardConnect.restype = _LONG
        lib.SCardTransmit.argtypes = [_HANDLE, ctypes.POINTER(_IoRequest), ctypes.c_char_p, _DWORD,
                                      ctypes.POINTER(_IoRequest), ctypes.c_char_p, ctypes.POINTER(_DWORD)]
        lib.SCardTransmit.restype = _LONG
        lib.SCardDisconnect.argtypes = [_HANDLE, _DWORD]
        lib.SCardDisconnect.restype = _LONG

    def readers(self):
        for _ in range(3):                    # the list may grow between the two calls
            n = _DWORD(0)
            rc = self._lib.SCardListReaders(self._ctx, None, None, ctypes.byref(n)) & 0xFFFFFFFF
            if rc == SCARD_E_NO_READERS_AVAILABLE:
                return []
            if rc != 0:
                raise PcscError(rc, "list readers")
            if n.value == 0 or n.value > 65536:
                if n.value == 0:
                    return []
                raise PcscError(SCARD_E_INSUFFICIENT_BUFFER, "reader list too long")
            buf = ctypes.create_string_buffer(n.value)
            rc = self._lib.SCardListReaders(self._ctx, None, buf, ctypes.byref(n)) & 0xFFFFFFFF
            if rc == SCARD_E_INSUFFICIENT_BUFFER:
                continue
            if rc == SCARD_E_NO_READERS_AVAILABLE:
                return []
            if rc != 0:
                raise PcscError(rc, "list readers")
            raw = buf.raw[:min(n.value, len(buf.raw))]
            return [r.decode("utf-8", "replace") for r in raw.split(b"\0") if r]
        raise PcscError(SCARD_E_INSUFFICIENT_BUFFER, "list readers")

    def connect(self, reader, exclusive):
        if self._card is not None:
            raise PcscError(SCARD_E_INVALID_HANDLE, "already connected")
        if not exclusive:
            raise PcscError(SCARD_E_INVALID_HANDLE, "only exclusive connections are made")
        card, proto = _HANDLE(0), _DWORD(0)
        rc = self._lib.SCardConnect(self._ctx, reader.encode("utf-8"), _DWORD(SCARD_SHARE_EXCLUSIVE),
                                    _DWORD(SCARD_PROTOCOL_T1), ctypes.byref(card), ctypes.byref(proto))
        if rc != 0:
            raise PcscError(rc, "connect")
        self._card, self._proto = card, proto
        if proto.value != SCARD_PROTOCOL_T1:
            self.disconnect(True)
            raise PcscError(SCARD_E_INVALID_HANDLE, "protocol is not T=1")

    def transmit(self, apdu):
        if self._card is None:
            raise PcscError(SCARD_E_INVALID_HANDLE, "not connected")
        apdu = bytes(apdu)
        pci = _IoRequest(SCARD_PROTOCOL_T1, ctypes.sizeof(_IoRequest))
        out = ctypes.create_string_buffer(MAX_RESPONSE + 2)
        n = _DWORD(len(out))
        rc = self._lib.SCardTransmit(self._card, ctypes.byref(pci), apdu, _DWORD(len(apdu)), None, out,
                                     ctypes.byref(n))
        if rc != 0:
            raise PcscError(rc, "transmit")
        if n.value > len(out):
            raise PcscError(SCARD_E_INSUFFICIENT_BUFFER, "transmit")
        resp = out.raw[:n.value]
        ctypes.memset(out, 0, len(out))
        return resp

    def disconnect(self, reset):
        if self._card is None:
            return False
        card, self._card = self._card, None
        rc = self._lib.SCardDisconnect(card, _DWORD(SCARD_RESET_CARD if reset else SCARD_LEAVE_CARD))
        return rc == 0

    def close(self):
        if self._card is not None:
            self.disconnect(True)
        if self._ctx is not None:
            self._lib.SCardReleaseContext(self._ctx)
            self._ctx = None


# ---------------------------------------------------------------- the HID interface check (H-13b)


def _read_attr(path):
    with open(path, "rb") as f:
        return f.read(64).decode("ascii", "replace").strip()


def hid_authorized(sys_root="/sys"):
    """USB interface names (e.g. "1-1:1.0") of vendor 1050 whose bInterfaceClass is 03 (HID) and whose `authorized`
    is not "0". Unreadable values count against the key (fail closed). An unreadable device list raises OSError."""
    base = os.path.join(sys_root, "bus", "usb", "devices")
    names = sorted(os.listdir(base))
    out = []
    for name in names:
        if ":" not in name:
            continue
        parent = name.split(":", 1)[0]
        try:
            vendor = _read_attr(os.path.join(base, parent, "idVendor")).lower()
        except OSError:
            vendor = None                     # unknown vendor: treat as a YubiKey
        if vendor is not None and vendor != YUBICO_VENDOR:
            continue
        try:
            cls = _read_attr(os.path.join(base, name, "bInterfaceClass")).lower()
        except OSError:
            cls = None                        # unknown class: treat as HID
        if cls is not None and cls != HID_CLASS:
            continue
        try:
            auth = _read_attr(os.path.join(base, name, "authorized"))
        except OSError:
            auth = None                       # unreadable: authorized
        if auth != "0":
            out.append(name)
    return out


def settled_hid_state(sys_root="/sys"):
    """The production hid_state: wait for udev (at most 5 s), then hid_authorized()."""
    for udevadm in ("/usr/bin/udevadm", "/bin/udevadm", "/usr/sbin/udevadm", "/sbin/udevadm"):
        if os.path.isfile(udevadm) and os.access(udevadm, os.X_OK):
            try:
                subprocess.run([udevadm, "settle", "--timeout=5"], stdin=subprocess.DEVNULL,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5, check=False)
            except (OSError, subprocess.TimeoutExpired):
                pass                          # the sysfs read below decides; a late rule shows as authorized
            break
    return hid_authorized(sys_root)


# ---------------------------------------------------------------- signals


class _SignalScope:
    """TERM INT HUP QUIT raise _Interrupt (once); TSTP TTIN TTOU ignored; hold() defers the raise."""

    def __init__(self):
        self.saved = {}
        self.signum = None
        self.fired = False
        self.held = False

    def _handler(self, signum, _frame):
        if self.signum is None:
            self.signum = signum
        if self.held or self.fired:
            return
        self.fired = True
        raise _Interrupt(self.signum)

    def enter(self):
        try:
            for s in SCOPE_SIGNALS:
                self.saved[s] = signal.signal(s, self._handler)
            for s in IGNORED_SIGNALS:
                self.saved[s] = signal.signal(s, signal.SIG_IGN)
        except BaseException:
            self.exit()
            raise

    def exit(self):
        self.held = True
        for s, old in self.saved.items():
            signal.signal(s, old if old is not None else signal.SIG_DFL)
        self.saved = {}

    def hold(self):
        self.held = True

    def release(self):
        self.held = False
        if self.signum is not None and not self.fired:
            self.fired = True
            raise _Interrupt(self.signum)


# ---------------------------------------------------------------- the card session


def _harden():
    """Design §3.3 step 1: no core file, not dumpable (reduces accidents; not a boundary against the same uid)."""
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    try:
        libc = ctypes.CDLL(None, use_errno=True)
        libc.prctl(4, 0, 0, 0, 0)             # PR_SET_DUMPABLE = 4
    except (OSError, AttributeError):
        pass                                  # not Linux: RLIMIT_CORE above is the part that is required


def _is_key(name):
    return "yubico" in str(name).lower()


def _parse_tlv(data):
    """Single-byte tags, lengths of 1-3 bytes (<80, 81 xx, 82 xx xx), never past the data, no repeated tag."""
    out, i, n = {}, 0, len(data)
    while i < n:
        tag = data[i]
        i += 1
        if i >= n:
            raise ValueError("cut after a tag")
        ln = data[i]
        i += 1
        if ln == 0x81:
            if i + 1 > n:
                raise ValueError("cut length")
            ln, i = data[i], i + 1
        elif ln == 0x82:
            if i + 2 > n:
                raise ValueError("cut length")
            ln, i = (data[i] << 8) | data[i + 1], i + 2
        elif ln >= 0x80:
            raise ValueError("length form")
        if i + ln > n:
            raise ValueError("value past the answer")
        if tag in out:
            raise ValueError("repeated tag")
        out[tag] = bytes(data[i:i + ln])
        i += ln
    return out


class _Session:
    def __init__(self, transport):
        self.t = transport

    def send(self, apdu):
        """-> (data, sw int). 61xx is fetched with GET RESPONSE; at most MAX_RESPONSE bytes of data in total, at most
        MAX_GET_RESPONSE rounds, and a GET RESPONSE answer that says 61xx must carry data (no progress -> refused)."""
        data = bytearray()
        resp = self._tx(apdu)
        rounds = 0
        while True:
            if len(resp) < 2 or len(resp) > MAX_RESPONSE + 2:
                raise CardRefused("bad-response", "an answer of %d bytes" % len(resp))
            data += resp[:-2]
            if len(data) > MAX_RESPONSE:
                raise CardRefused("bad-response", "the answer is longer than %d bytes" % MAX_RESPONSE)
            sw1, sw2 = resp[-2], resp[-1]
            if sw1 != 0x61:
                return bytes(data), (sw1 << 8) | sw2
            if rounds and len(resp) == 2:
                raise CardRefused("bad-response", "GET RESPONSE answered 61%02X with no data" % sw2)
            if rounds >= MAX_GET_RESPONSE:
                raise CardRefused("bad-response", "more than %d GET RESPONSE rounds" % MAX_GET_RESPONSE)
            rounds += 1
            resp = self._tx(bytes([0x00, 0xC0, 0x00, 0x00, sw2]))

    def _tx(self, apdu):
        try:
            resp = self.t.transmit(apdu)
        except Exception as x:  # noqa: BLE001 — any transport failure is a lost card
            raise CardRefused("card-removed", "the card connection failed (%s): unplug the YubiKey now and do not "
                              "touch it" % _rc_text(x)) from None
        if not isinstance(resp, (bytes, bytearray)):
            raise CardRefused("bad-response", "the transport returned %s" % type(resp).__name__)
        return bytes(resp)


def _rc_text(x):
    rc = getattr(x, "rc", None)
    return ("rc 0x%08X" % (rc & 0xFFFFFFFF)) if isinstance(rc, int) else type(x).__name__


def _sw_text(sw):
    return "status %04X" % sw


def _metadata(sess, slot):
    data, sw = sess.send(bytes([0x00, 0xF7, 0x00, slot, 0x00]))
    if sw != 0x9000:
        raise CardRefused("bad-status", "metadata of %02X: %s" % (slot, _sw_text(sw)))
    try:
        return _parse_tlv(data)
    except ValueError as x:
        raise CardRefused("bad-response", "metadata of %02X: %s" % (slot, x)) from None


def _factory_flag(meta, slot):
    v = meta.get(0x05)
    if v is None or len(v) != 1 or v[0] not in (0, 1):
        raise CardRefused("bad-response", "metadata of %02X: no factory flag" % slot)
    return v[0] == 1


def _check_slots(sess, k_pub65):
    """Design §3.3 step 6: 9C holds K with PIN always / touch always / generated; PIN limit 3; PUK and management
    key not factory."""
    m = _metadata(sess, SLOT_SIGN)
    for tag in (0x01, 0x02, 0x03, 0x04):
        if tag not in m:
            raise CardRefused("bad-response", "metadata of 9C: tag %02X missing" % tag)
    try:
        pub = _parse_tlv(m[0x04])
    except ValueError as x:
        raise CardRefused("bad-response", "metadata of 9C: public key: %s" % x) from None
    point = pub.get(0x86)
    if point is None or len(point) != 65:
        raise CardRefused("bad-response", "metadata of 9C: no 65-byte point")
    if point != k_pub65:
        raise CardRefused("9c-not-k", "slot 9C does not hold the key K endorsed by E: if you did not change keys, "
                          "treat it as an intrusion and do not sign again")
    if len(m[0x01]) != 1 or len(m[0x02]) != 2 or len(m[0x03]) != 1:
        raise CardRefused("bad-response", "metadata of 9C: malformed policy fields")
    alg, (pin_pol, touch_pol), origin = m[0x01][0], m[0x02], m[0x03][0]
    if alg != ALG_P256 or pin_pol != PIN_POLICY_ALWAYS or touch_pol != TOUCH_POLICY_ALWAYS or \
            origin != ORIGIN_GENERATED:
        raise CardRefused("policy", "slot 9C: algorithm %02X, PIN policy %d, touch policy %d, origin %d (want P-256, "
                          "PIN always, touch always, generated on the card)" % (alg, pin_pol, touch_pol, origin))
    m = _metadata(sess, SLOT_PIN)
    t = m.get(0x06)
    if t is None or len(t) != 2:
        raise CardRefused("bad-response", "metadata of 80: no retry counter")
    if t[0] != PIN_LIMIT:
        raise CardRefused("pin-limit", "the PIN retry limit is %d, not %d" % (t[0], PIN_LIMIT))
    puk_factory = _factory_flag(_metadata(sess, SLOT_PUK), SLOT_PUK)
    mgm_factory = _factory_flag(_metadata(sess, SLOT_MGM), SLOT_MGM)
    if puk_factory or mgm_factory:
        raise CardRefused("factory-puk-or-mgm", "the PUK or the management key is still the factory value: this "
                          "YubiKey was not set up by k-setup; treat it as an intrusion")


def _check_pin_counter(sess, say, events):
    """Design §3.3 step 7: VERIFY without data reads the counter and consumes nothing."""
    data, sw = sess.send(APDU_PIN_COUNT)
    if data:
        raise CardRefused("bad-response", "the PIN counter came with data")
    if sw == 0x63C3:
        return
    if sw in (0x63C1, 0x63C2):
        left = sw & 0x0F
        say("%d tries left on the PIN; if you did not mistype it, find out why" % left)
        events("pin-tries-low", {"left": left})
        return
    if sw in (0x63C0, 0x6983):
        raise CardRefused("pin-locked", "the PIN is blocked: unblock it with the PUK")
    if sw == 0x9000:
        events("pin-already-verified", {})
        raise CardRefused("pin-already-verified", "the card says the PIN is already verified (left over from an "
                          "interrupted run): unplug the YubiKey now and do not touch it")
    raise CardRefused("bad-status", "PIN counter: %s" % _sw_text(sw))


def _pin_apdu(ask_pin):
    """Design §3.3 step 8. -> the VERIFY APDU as a bytearray (the caller wipes it)."""
    try:
        pin = ask_pin("YubiKey PIN: ")
    except OSError:
        raise CardRefused("no-tty", "the PIN cannot be read: no terminal") from None
    ok = isinstance(pin, str) and 6 <= len(pin) <= 8 and all(0x20 <= ord(ch) <= 0x7E for ch in pin)
    if not ok:
        pin = None
        raise CardRefused("bad-pin-format", "the PIN must be 6 to 8 printable ASCII characters; nothing was sent")
    apdu = bytearray(b"\x00\x20\x00\x80\x08")
    apdu += pin.encode("ascii")
    apdu += b"\xff" * (8 - len(pin))
    pin = None
    return apdu


def _verify_and_sign(sess, apdu, digest, say):
    """Design §3.3 step 9: VERIFY, then GENERAL AUTHENTICATE with nothing in between (one VERIFY, one signature)."""
    try:
        data, sw = sess.send(bytes(apdu))
    finally:
        for i in range(len(apdu)):
            apdu[i] = 0
    if sw != 0x9000:
        if sw & 0xFFF0 == 0x63C0:
            raise CardRefused("wrong-pin", "wrong PIN: %d tries left" % (sw & 0x0F))
        if sw == 0x6983:
            raise CardRefused("pin-locked", "the PIN is blocked: unblock it with the PUK")
        raise CardRefused("bad-status", "VERIFY: %s" % _sw_text(sw))
    if data:
        raise CardRefused("bad-response", "VERIFY came with data")
    say("touch the YubiKey when it blinks")
    body = bytes([0x7C, 0x24, 0x82, 0x00, 0x81, 0x20]) + digest
    data, sw = sess.send(bytes([0x00, 0x87, 0x11, SLOT_SIGN, len(body)]) + body + b"\x00")
    if sw == 0x6982:
        raise CardRefused("no-touch", "the card did not sign (no touch, or the PIN was not accepted)")
    if sw != 0x9000:
        raise CardRefused("bad-status", "GENERAL AUTHENTICATE: %s" % _sw_text(sw))
    try:
        outer = _parse_tlv(data)
        if set(outer) != {0x7C}:
            raise ValueError("not a single 7C")
        inner = _parse_tlv(outer[0x7C])
        if set(inner) != {0x82}:
            raise ValueError("no single 82 in 7C")
        der = inner[0x82]
        r, s = decode_dss_signature(der)
        if encode_dss_signature(r, s) != der:
            raise ValueError("not DER")
    except ValueError as x:
        raise CardRefused("bad-response", "GENERAL AUTHENTICATE: %s" % x) from None
    if not (0 < r < P256_N and 0 < s < P256_N):
        raise CardRefused("bad-response", "GENERAL AUTHENTICATE: r or s out of range")
    return r, s


def _check_signature(k_pub, digest, r, s):
    if s > P256_N // 2:
        s = P256_N - s
    try:
        k_pub.verify(encode_dss_signature(r, s), digest, ec.ECDSA(Prehashed(hashes.SHA256())))
    except InvalidSignature:
        raise CardRefused("bad-signature", "the card's signature does not verify under K") from None
    return r.to_bytes(32, "big") + s.to_bytes(32, "big")


def _wait_for_key(transport, clock, say, insert_timeout):
    """Design §3.3 step 4: no key at the first look, then one key within insert_timeout."""
    def listing():
        try:
            return [r for r in transport.readers() if _is_key(r)]
        except Exception as x:  # noqa: BLE001 — any failure of the reader list
            raise CardRefused("pcsc-unavailable", "PC/SC is not available (%s)" % _rc_text(x)) from None

    if listing():
        raise CardRefused("card-present", "a YubiKey is already in a reader: unplug it, then run again and insert "
                          "it when asked")
    say("insert the YubiKey now")
    t0 = clock.monotonic()
    while True:
        left = insert_timeout - (clock.monotonic() - t0)
        if left <= 0:
            raise CardRefused("insert-timeout", "no YubiKey within %g s" % insert_timeout)
        clock.sleep(min(POLL_INTERVAL, left))
        keys = listing()
        if len(keys) >= 2:
            raise CardRefused("two-keys", "more than one YubiKey: keep only the signing key in")
        if keys:
            return keys[0]


def sign(transport, *, k_pub65, msg, ask_pin, hid_state, events, clock, say, insert_timeout=120.0,
         busy_timeout=10.0):
    """One ES256 signature over msg by the key in slot 9C; see the module docstring."""
    k_pub65 = bytes(k_pub65)
    k_pub = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), k_pub65)   # ValueError: not a point
    if len(k_pub65) != 65 or k_pub65[0] != 0x04:
        raise ValueError("k_pub65 must be the 65-byte uncompressed point")
    digest = hashlib.sha256(bytes(msg)).digest()
    _harden()
    scope = _SignalScope()
    connected = reset_done = False
    result = refusal = None
    try:
        scope.enter()
        try:
            reader = _wait_for_key(transport, clock, say, insert_timeout)
            try:
                hid = hid_state()
            except Exception as x:  # noqa: BLE001 — cannot tell: fail closed
                hid = ["unknown (%s)" % type(x).__name__]
            if hid:
                raise CardRefused("hid-present", "the YubiKey's keyboard interface is still active (%s): check the "
                                  "udev rule and the OTP setting" % ", ".join(str(h) for h in hid))
            t0 = clock.monotonic()
            while True:
                scope.hold()                  # a signal right after connect must still see `connected`
                try:
                    transport.connect(reader, exclusive=True)
                    connected = True
                except Exception as x:  # noqa: BLE001 — every error is retried until busy_timeout
                    last = x
                finally:
                    scope.release()
                if connected:
                    break
                if clock.monotonic() - t0 >= busy_timeout:
                    raise CardRefused("busy", "the card stayed busy for %g s (%s)" % (busy_timeout, _rc_text(last)))
                clock.sleep(CONNECT_RETRY)
            sess = _Session(transport)
            data, sw = sess.send(APDU_SELECT)
            if sw != 0x9000:
                raise CardRefused("bad-status", "SELECT PIV: %s" % _sw_text(sw))
            _check_slots(sess, k_pub65)
            _check_pin_counter(sess, say, events)
            apdu = _pin_apdu(ask_pin)
            r, s = _verify_and_sign(sess, apdu, digest, say)
            result = _check_signature(k_pub, digest, r, s)
        except _Interrupt as x:
            refusal = CardRefused("interrupted", "stopped by signal %d" % x.signum, signum=x.signum)
        except CardRefused as x:
            refusal = x
        finally:
            # From here signals are only recorded. A handler that runs before `held` is set (at the call into hold())
            # raises _Interrupt here; it raises only once (.fired), so the second hold() sets `held`. The try is
            # written here, not in a helper: a helper's own try would not cover the check at its entry.
            try:
                scope.hold()
            except _Interrupt:
                scope.hold()
            if connected and not reset_done:
                reset_done = True
                try:
                    ok = transport.disconnect(reset=True)
                except Exception:  # noqa: BLE001 — a failed RESET is reported below
                    ok = False
                if ok is not True:
                    say("the card reset failed: unplug the YubiKey now and do not touch it")
                    events("reset-failed", {})
    except _Interrupt as x:
        # a signal before the inner try (in enter()) or in an except clause before the hold() above: the inner
        # finally has already RESET the card if it was connected; the outcome is a refusal, never _Interrupt
        if refusal is None:
            refusal = CardRefused("interrupted", "stopped by signal %d" % x.signum, signum=x.signum)
    finally:
        scope.exit()
    if refusal is not None:
        raise refusal
    if scope.signum is not None:
        raise CardRefused("interrupted", "stopped by signal %d" % scope.signum, signum=scope.signum)
    return result
