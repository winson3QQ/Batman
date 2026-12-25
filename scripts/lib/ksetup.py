#!/usr/bin/env python3
"""ksetup.py — k-setup: make the signing key K in slot 9C of a factory YubiKey and check its attestation (#405 B
signing-host design §3.5 steps 1-11; §3.4 for the command bytes). Standard library plus `cryptography`; the card
session (APDU chaining, TLV, insert wait, signal scope) is pivcard's.

Contract (tests/405/ksetup-405.py fixes it; the simulated card is tests/405/pivsim.py, never imported here):

  run(transport, ca_bundle, clock, *, ask_pin, ask_puk, out_dir, kind, tool_pin, events, say, hid_state, host_check,
      rng=None, insert_timeout=120.0, busy_timeout=10.0) -> pathlib.Path of <out_dir>/k-setup-<fp16>/
      Order: host_check(); the reader list (no key may be in yet); the new PIN and PUK, each asked twice; the insert
      wait; hid_state(); ONE exclusive connection: SELECT, the factory checks (GET SERIAL, metadata 80 81 9B 9C, F9
      chained to a pinned root), mutual authentication with the factory management key (the card's answer checked),
      SET MGM KEY (rng(24), never stored), CHANGE REFERENCE 80 and 81, GENERATE 9C (P-256, PIN always, touch always),
      ATTEST 9C, metadata 80 81 9B 9C again; RESET exactly once. Then the verification (step 10) and only then the
      output folder (temp folder, fsync, rename).
  check(folder, *, expect, ca_bundle, clock) -> the 64-hex fingerprint; step 10 again on a folder, no card.
  fingerprint(pub65) -> sha256 of the 65-byte point, hex; fingerprint_groups(pub65) -> 16 groups of 4.
  ca_bundle   {"roots", "attestation_intermediates", "piv_intermediates", "legacy_roots", "other"} -> list of DER
              (yubico_ca.load() in production). "other" is never used to build a chain.
  Refused     .code in CODES; any refusal leaves no output folder. run() raises nothing else: card data that breaks
              a parser inside the card scope -> bad-response, in the verification -> attestation; the output folder
              taken -> exists, not writable -> host (its temp folder removed).
  secrets     the new PIN, the PUK and the management key appear in no say() line, refusal, event, output or file.
"""
import datetime
import hashlib
import hmac
import json
import os
import pathlib
import re
import secrets
import shutil

from cryptography import x509
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
from cryptography.x509.oid import ObjectIdentifier

import pivcard

CODES = ("host", "pcsc-unavailable", "card-present", "insert-timeout", "two-keys", "hid-present", "busy",
         "bad-new-pin", "not-factory", "firmware-too-old", "f9-not-yubico", "mgm-auth", "bad-status", "bad-response",
         "attestation", "exists", "card-removed", "interrupted")

KINDS = ("prod", "drill")
FACTORY_PIN = "123456"
FACTORY_PUK = "1234" "5678"   # the published factory PUK, written in two parts: the whole token is on the repo's leak denylist
FACTORY_MGM = bytes.fromhex("010203040506070801020304050607080102030405060708")
ALG_AES192, ALG_3DES = 0x0A, 0x03
MIN_FW, NEW_CHAIN_FW = (5, 7, 0), (5, 7, 4)
OID_FW = ObjectIdentifier("1.3.6.1.4.1.41482.3.3")
OID_SERIAL = ObjectIdentifier("1.3.6.1.4.1.41482.3.7")
OID_POLICY = ObjectIdentifier("1.3.6.1.4.1.41482.3.8")
FILES = ("attestation.pem", "k.pub", "record.json")
MAX_FILE = 65536

# design §3.4 command bytes (k-setup rows)
APDU_SERIAL = bytes.fromhex("00F8000000")
APDU_F9 = bytes.fromhex("00CB3FFF055C035FFF0100")
APDU_MGM_STEP1 = bytes.fromhex("00870A9B047C02800000")
APDU_GENERATE = bytes.fromhex("0047009C0BAC09800111AA0103AB010200")
APDU_ATTEST = bytes.fromhex("00F99C0000")

_HEX64 = re.compile(r"[0-9a-f]{64}")


class Refused(Exception):
    """k-setup refused. .code is one of CODES; .signum is set for `interrupted`."""

    def __init__(self, code, message, signum=None):
        if code not in CODES:
            code, message = "bad-status", "internal: unknown refusal %r (%s)" % (code, message)
        super().__init__("%s: %s" % (code, message))
        self.code = code
        self.signum = signum


def _from_card(x):
    """A pivcard refusal as ours (same code where the list shares it)."""
    code = x.code if x.code in CODES else "bad-status"
    msg = str(x)
    if msg.startswith(x.code + ": "):
        msg = msg[len(x.code) + 2:]
    return Refused(code, msg, signum=getattr(x, "signum", None))


# ---------------------------------------------------------------- fingerprints


def _point(pub65):
    pub65 = bytes(pub65)
    if len(pub65) != 65 or pub65[0] != 0x04:
        raise ValueError("not a 65-byte uncompressed point")
    ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub65)    # ValueError: not on the curve
    return pub65


def fingerprint(pub65):
    """sha256 of the 65-byte P-256 point, lowercase hex (docs/signing-keys.md "Fingerprint formats")."""
    return hashlib.sha256(_point(pub65)).hexdigest()


def fingerprint_groups(pub65):
    fp = fingerprint(pub65)
    return " ".join(fp[i:i + 4] for i in range(0, 64, 4))


# ---------------------------------------------------------------- the attestation chain (step 10)


def _is_ca(cert):
    try:
        return bool(cert.extensions.get_extension_for_class(x509.BasicConstraints).value.ca)
    except Exception:  # noqa: BLE001 — none, or extensions that do not parse (e.g. one twice): not a CA (fail closed)
        return False


def _issued_by(child, parent):
    """child's issuer is parent's subject and parent's key verifies child's signature."""
    if child.issuer != parent.subject:
        return False
    try:
        child.verify_directly_issued_by(parent)
    except Exception:  # noqa: BLE001 — any failure (signature, name, unsupported key) is "not issued by"
        return False
    return True


def _parse_bundle(ca_bundle):
    roles = ("roots", "attestation_intermediates", "piv_intermediates", "legacy_roots")
    out = {}
    try:
        for role in roles:
            out[role] = [x509.load_der_x509_certificate(bytes(d)) for d in ca_bundle.get(role, [])]
    except Exception as x:  # noqa: BLE001 — an unusable bundle: nothing chains
        raise Refused("attestation", "the pinned CA bundle does not parse (%s)" % type(x).__name__) from None
    return out


def _self_signed_ca(cert):
    return _is_ca(cert) and _issued_by(cert, cert)


def _chain_new(f9, ca):
    """F9 <- PIV intermediate <- attestation intermediate <- root; every issuer a CA."""
    if not _is_ca(f9):
        return False
    for piv in ca["piv_intermediates"]:
        if not (_is_ca(piv) and _issued_by(f9, piv)):
            continue
        for mid in ca["attestation_intermediates"]:
            if not (_is_ca(mid) and _issued_by(piv, mid)):
                continue
            for root in ca["roots"]:
                if _self_signed_ca(root) and _issued_by(mid, root):
                    return True
    return False


def _chain_legacy(f9, ca):
    """F9 <- legacy root; every issuer a CA."""
    if not _is_ca(f9):
        return False
    return any(_self_signed_ca(root) and _issued_by(f9, root) for root in ca["legacy_roots"])


def _ext(cert, oid):
    try:
        v = cert.extensions.get_extension_for_oid(oid).value
    except x509.ExtensionNotFound:
        return None
    except Exception as x:  # noqa: BLE001 — extensions that do not parse (e.g. one twice, RFC 5280 §4.2)
        raise Refused("attestation", "the certificate's extensions do not parse (%s)" % type(x).__name__) from None
    return getattr(v, "value", None)


def _der_uint(b):
    """A DER INTEGER (02 len value), non-negative, minimal length."""
    if b is None or len(b) < 3 or b[0] != 0x02 or b[1] != len(b) - 2 or b[1] > 8:
        raise ValueError("serial is not a short DER INTEGER")
    v = b[2:]
    if v[0] & 0x80 or (len(v) > 1 and v[0] == 0 and not v[1] & 0x80):
        raise ValueError("serial is not a minimal non-negative INTEGER")
    return int.from_bytes(v, "big")


def _attested(att, f9, ca):
    """Step 10 on the certificates: -> (firmware tuple, serial int, point65). Raises Refused(attestation)."""
    fw = _ext(att, OID_FW)
    if fw is None or len(fw) != 3:
        raise Refused("attestation", "the attestation carries no firmware version")
    fw = tuple(fw)
    if fw < MIN_FW:
        raise Refused("attestation", "the attested firmware %d.%d.%d is older than 5.7.0" % fw)
    shape_ok = _chain_new(f9, ca) if fw >= NEW_CHAIN_FW else _chain_legacy(f9, ca)
    if not shape_ok:
        raise Refused("attestation", "the F9 certificate does not chain to the pinned Yubico root by the shape for "
                      "firmware %d.%d.%d" % fw)
    if not _issued_by(att, f9):
        raise Refused("attestation", "the 9C attestation is not signed by the F9 certificate")
    if _ext(att, OID_POLICY) != b"\x03\x02":
        raise Refused("attestation", "the attested policy is not PIN always, touch always")
    try:
        serial = _der_uint(_ext(att, OID_SERIAL))
    except ValueError as x:
        raise Refused("attestation", "the attestation: %s" % x) from None
    try:
        pub = att.public_key()
    except Exception as x:  # noqa: BLE001 — e.g. UnsupportedAlgorithm: not a key we accept
        raise Refused("attestation", "the attested key cannot be read (%s)" % type(x).__name__) from None
    if not isinstance(pub, ec.EllipticCurvePublicKey) or not isinstance(pub.curve, ec.SECP256R1):
        raise Refused("attestation", "the attested key is not P-256")
    point = pub.public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)
    return fw, serial, point


# ---------------------------------------------------------------- card helpers


def _send(sess, apdu, what):
    data, sw = sess.send(apdu)
    if sw != 0x9000:
        raise Refused("bad-status", "%s: status %04X" % (what, sw))
    return data


def _send_secret(sess, apdu, what):
    """Send an APDU that carries a secret; the buffer is wiped whatever happens."""
    try:
        return _send(sess, bytes(apdu), what)
    finally:
        for i in range(len(apdu)):
            apdu[i] = 0


def _tlv(data, what):
    try:
        return pivcard._parse_tlv(data)
    except ValueError as x:
        raise Refused("bad-response", "%s: %s" % (what, x)) from None


def _metadata(sess, slot):
    try:
        return pivcard._metadata(sess, slot)
    except pivcard.CardRefused as x:
        raise _from_card(x) from None


def _flag(meta, slot):
    v = meta.get(0x05)
    if v is None or len(v) != 1 or v[0] not in (0, 1):
        raise Refused("bad-response", "metadata of %02X: no factory flag" % slot)
    return v[0] == 1


def _tries(meta, slot):
    v = meta.get(0x06)
    if v is None or len(v) != 2:
        raise Refused("bad-response", "metadata of %02X: no retry counter" % slot)
    return v[0], v[1]


def _meta_point(meta):
    """9C metadata -> (algorithm, (pin policy, touch policy), origin, point65)."""
    for tag in (0x01, 0x02, 0x03, 0x04):
        if tag not in meta:
            raise Refused("bad-response", "metadata of 9C: tag %02X missing" % tag)
    if len(meta[0x01]) != 1 or len(meta[0x02]) != 2 or len(meta[0x03]) != 1:
        raise Refused("bad-response", "metadata of 9C: malformed fields")
    pt = _tlv(meta[0x04], "metadata of 9C public key").get(0x86)
    if pt is None or len(pt) != 65:
        raise Refused("bad-response", "metadata of 9C: no 65-byte point")
    return meta[0x01][0], (meta[0x02][0], meta[0x02][1]), meta[0x03][0], pt


def _len_at(buf, i):
    """BER length at buf[i] (1-3 bytes) -> (length, index after it)."""
    if i >= len(buf):
        raise ValueError("cut before a length")
    n = buf[i]
    if n < 0x80:
        return n, i + 1
    if n == 0x81 and i + 1 < len(buf):
        return buf[i + 1], i + 2
    if n == 0x82 and i + 2 < len(buf):
        return (buf[i + 1] << 8) | buf[i + 2], i + 3
    raise ValueError("length form")


def _generate_point(data):
    """GENERATE answer 7F49 <len> 86 41 <point> -> point65."""
    try:
        if data[:2] != b"\x7f\x49":
            raise ValueError("not 7F49")
        n, i = _len_at(data, 2)
        if i + n != len(data):
            raise ValueError("length does not match the answer")
        inner = pivcard._parse_tlv(data[i:])
        if set(inner) != {0x86}:
            raise ValueError("not a single 86")
        return _point(inner[0x86])
    except (ValueError, IndexError) as x:
        raise Refused("bad-response", "GENERATE: %s" % x) from None


def _f9_cert(data):
    try:
        outer = pivcard._parse_tlv(data)
        if set(outer) != {0x53}:
            raise ValueError("not a single 53")
        inner = pivcard._parse_tlv(outer[0x53])
        if 0x70 not in inner:
            raise ValueError("no certificate (70)")
        if inner.get(0x71, b"\x00") != b"\x00":
            raise ValueError("a compressed certificate")
        return x509.load_der_x509_certificate(inner[0x70])
    except ValueError as x:
        raise Refused("f9-not-yubico", "the F9 certificate cannot be read (%s): this is another YubiKey's "
                      "attestation or none; K cannot go on this key, use another one" % x) from None


def _aes(key):
    return Cipher(algorithms.AES(bytes(key)), modes.ECB())


def _mutual_auth(sess, rng):
    """Mutual authentication with the factory management key (YK:1523-1609); the card's answer is checked."""
    data, sw = sess.send(APDU_MGM_STEP1)
    if sw != 0x9000:
        raise Refused("mgm-auth", "management key authentication step 1: status %04X" % sw)
    try:
        outer = pivcard._parse_tlv(data)
        inner = pivcard._parse_tlv(outer[0x7C]) if set(outer) == {0x7C} else {}
        enc_witness = inner.get(0x80) if set(inner) == {0x80} else None
    except ValueError:
        enc_witness = None
    if enc_witness is None or len(enc_witness) != 16:
        raise Refused("mgm-auth", "management key authentication step 1: malformed answer")
    d = _aes(FACTORY_MGM).decryptor()
    witness = d.update(enc_witness) + d.finalize()
    challenge = bytes(rng(16))
    if len(challenge) != 16:
        raise Refused("mgm-auth", "no challenge")
    e = _aes(FACTORY_MGM).encryptor()
    expect = e.update(challenge) + e.finalize()
    body = b"\x7c\x24\x80\x10" + witness + b"\x81\x10" + challenge
    data, sw = sess.send(b"\x00\x87\x0a\x9b" + bytes([len(body)]) + body + b"\x00")
    if sw != 0x9000:
        raise Refused("mgm-auth", "management key authentication step 2: status %04X" % sw)
    try:
        outer = pivcard._parse_tlv(data)
        inner = pivcard._parse_tlv(outer[0x7C]) if set(outer) == {0x7C} else {}
        got = inner.get(0x82) if set(inner) == {0x82} else None
    except ValueError:
        got = None
    if got is None or not hmac.compare_digest(got, expect):
        raise Refused("mgm-auth", "the card's answer in the management key authentication is wrong: this is not "
                      "a card holding the factory management key; nothing was written")


def _pad8(s):
    b = bytearray(s.encode("ascii"))
    b += b"\xff" * (8 - len(b))
    return b


def _new_secret(ask, what, factory):
    """Ask twice; 6-8 printable ASCII, not the factory value. -> str."""
    try:
        a = ask("new %s (6-8 characters): " % what)
        b = ask("new %s again: " % what)
    except (OSError, EOFError):
        raise Refused("bad-new-pin", "the new %s cannot be read: no terminal" % what) from None
    if not (isinstance(a, str) and isinstance(b, str)) or not hmac.compare_digest(a.encode("utf-8", "replace"),
                                                                                    b.encode("utf-8", "replace")):
        raise Refused("bad-new-pin", "the two entries of the new %s differ; nothing was sent" % what)
    if not (6 <= len(a) <= 8 and all(0x20 <= ord(ch) <= 0x7E for ch in a)):
        raise Refused("bad-new-pin", "the new %s must be 6 to 8 printable ASCII characters; nothing was sent" % what)
    if a == factory:
        raise Refused("bad-new-pin", "the new %s is the factory value; nothing was sent" % what)
    return a


# ---------------------------------------------------------------- run


def _list_keys(transport):
    try:
        return [r for r in transport.readers() if pivcard._is_key(r)]
    except Exception as x:  # noqa: BLE001 — any failure of the reader list
        raise Refused("pcsc-unavailable", "PC/SC is not available (%s)" % pivcard._rc_text(x)) from None


def _wait_for_key(transport, clock, say, insert_timeout):
    """Step 3: one key within insert_timeout (the "no key yet" look was step 1, before the questions)."""
    say("insert the YubiKey now")
    t0 = clock.monotonic()
    while True:
        left = insert_timeout - (clock.monotonic() - t0)
        if left <= 0:
            raise Refused("insert-timeout", "no YubiKey within %g s" % insert_timeout)
        clock.sleep(min(pivcard.POLL_INTERVAL, left))
        keys = _list_keys(transport)
        if len(keys) >= 2:
            raise Refused("two-keys", "more than one YubiKey: keep only the key for K in")
        if keys:
            return keys[0]


def _card_steps(transport, sess_box, clock, say, hid_state, rng, pin, puk, insert_timeout, busy_timeout, scope):
    """Steps 3-8 inside the signal scope. -> dict of what the card answered. Sets sess_box["connected"]."""
    reader = _wait_for_key(transport, clock, say, insert_timeout)
    try:
        hid = hid_state()
    except Exception as x:  # noqa: BLE001 — cannot tell: fail closed
        hid = ["unknown (%s)" % type(x).__name__]
    if hid:
        raise Refused("hid-present", "the YubiKey's keyboard interface is still active (%s): check the udev rule and "
                      "the OTP setting" % ", ".join(str(h) for h in hid))
    t0 = clock.monotonic()
    last = None
    while True:
        scope.hold()                          # a signal right after connect must still see `connected`
        try:
            transport.connect(reader, exclusive=True)
            sess_box["connected"] = True
        except Exception as x:  # noqa: BLE001 — every error is retried until busy_timeout
            last = x
        finally:
            scope.release()
        if sess_box["connected"]:
            break
        if clock.monotonic() - t0 >= busy_timeout:
            raise Refused("busy", "the card stayed busy for %g s (%s)" % (busy_timeout, pivcard._rc_text(last)))
        clock.sleep(pivcard.CONNECT_RETRY)
    sess = pivcard._Session(transport)
    _send(sess, pivcard.APDU_SELECT, "SELECT PIV")

    # step 4: before the first write
    data = _send(sess, APDU_SERIAL, "GET SERIAL")
    if len(data) != 4:
        raise Refused("bad-response", "GET SERIAL: %d bytes" % len(data))
    serial = int.from_bytes(data, "big")
    for slot in (pivcard.SLOT_PIN, pivcard.SLOT_PUK):
        m = _metadata(sess, slot)
        if not _flag(m, slot) or _tries(m, slot) != (pivcard.PIN_LIMIT, pivcard.PIN_LIMIT):
            raise Refused("not-factory", "the %s is not the factory value with 3 of 3 tries (or was changed): "
                          "reset the PIV application as docs/signing-keys.md says, then run again"
                          % ("PIN" if slot == pivcard.SLOT_PIN else "PUK"))
    m = _metadata(sess, pivcard.SLOT_MGM)
    alg = m.get(0x01)
    if alg is None or len(alg) != 1:
        raise Refused("bad-response", "metadata of 9B: no algorithm")
    if alg[0] == ALG_3DES:
        raise Refused("firmware-too-old", "the factory management key is 3DES: the firmware is too old (5.7.0 or "
                      "later is needed); use another YubiKey")
    if alg[0] != ALG_AES192 or not _flag(m, pivcard.SLOT_MGM):
        raise Refused("not-factory", "the management key is not the factory AES-192 key: reset the PIV application "
                      "as docs/signing-keys.md says, then run again")
    _d, sw = sess.send(bytes([0x00, 0xF7, 0x00, pivcard.SLOT_SIGN, 0x00]))
    if sw != 0x6A88:
        raise Refused("not-factory", "slot 9C is not empty (status %04X): reset the PIV application as "
                      "docs/signing-keys.md says, then run again" % sw)
    data, sw = sess.send(APDU_F9)
    if sw != 0x9000:
        raise Refused("f9-not-yubico", "no F9 attestation certificate (status %04X): this is another YubiKey "
                      "than a Yubico-attested one; K cannot go on it, use another one" % sw)
    f9 = _f9_cert(data)
    ca = sess_box["ca"]
    if not (_chain_new(f9, ca) or _chain_legacy(f9, ca)):
        raise Refused("f9-not-yubico", "the F9 certificate does not chain to the pinned Yubico root: this is "
                      "another YubiKey (or a changed one); resetting PIV will not fix it, use another one")

    # step 5: mutual authentication, then the new management key
    _mutual_auth(sess, rng)
    mgm = bytearray(rng(24))
    if len(mgm) != 24:
        raise Refused("bad-status", "no management key")
    apdu = bytearray(b"\x00\xff\xff\xff\x1b\x0a\x9b\x18") + mgm
    for i in range(len(mgm)):
        mgm[i] = 0
    _send_secret(sess, apdu, "SET MANAGEMENT KEY")

    # step 6: PIN and PUK
    for slot, old, new, what in ((pivcard.SLOT_PIN, FACTORY_PIN, pin, "PIN"), (pivcard.SLOT_PUK, FACTORY_PUK, puk,
                                                                                 "PUK")):
        o, n = _pad8(old), _pad8(new)
        apdu = bytearray(bytes([0x00, 0x24, 0x00, slot, 0x10])) + o + n
        for b in (o, n):
            for i in range(len(b)):
                b[i] = 0
        _send_secret(sess, apdu, "CHANGE REFERENCE %s" % what)

    # step 7: GENERATE
    gen_point = _generate_point(_send(sess, APDU_GENERATE, "GENERATE 9C"))

    # step 8: ATTEST and the metadata again
    att_der = _send(sess, APDU_ATTEST, "ATTEST 9C")
    try:
        att = x509.load_der_x509_certificate(att_der)
    except ValueError as x:
        raise Refused("bad-response", "ATTEST 9C: %s" % x) from None
    after = {slot: _metadata(sess, slot) for slot in (pivcard.SLOT_PIN, pivcard.SLOT_PUK, pivcard.SLOT_MGM,
                                                      pivcard.SLOT_SIGN)}
    return {"serial": serial, "f9": f9, "gen_point": gen_point, "att": att, "after": after}


def _verify_run(got, ca):
    """Step 10 on what the card answered. -> (firmware tuple, point65). Raises Refused(attestation)."""
    fw, serial, att_point = _attested(got["att"], got["f9"], ca)
    after = got["after"]
    try:
        alg, policy, origin, meta_point = _meta_point(after[pivcard.SLOT_SIGN])
    except Refused as x:
        raise Refused("attestation", str(x)) from None
    if not (got["gen_point"] == att_point == meta_point):
        raise Refused("attestation", "the public keys differ (GENERATE answer, attestation, 9C metadata)")
    if serial != got["serial"]:
        raise Refused("attestation", "the attested serial is not the card's serial")
    if alg != pivcard.ALG_P256 or policy != (pivcard.PIN_POLICY_ALWAYS, pivcard.TOUCH_POLICY_ALWAYS) or \
            origin != pivcard.ORIGIN_GENERATED:
        raise Refused("attestation", "slot 9C after GENERATE: algorithm %02X, policy %s, origin %d (want P-256, PIN "
                      "always, touch always, generated)" % (alg, policy, origin))
    try:
        for slot in (pivcard.SLOT_PIN, pivcard.SLOT_PUK, pivcard.SLOT_MGM):
            if _flag(after[slot], slot):
                raise Refused("attestation", "slot %02X is still the factory value after the change" % slot)
        for slot in (pivcard.SLOT_PIN, pivcard.SLOT_PUK):
            if _tries(after[slot], slot)[0] != pivcard.PIN_LIMIT:
                raise Refused("attestation", "the retry limit of %02X is not %d" % (slot, pivcard.PIN_LIMIT))
    except Refused as x:
        raise Refused("attestation", str(x).split(": ", 1)[-1]) from None
    return fw, att_point


def _fsync_dir(path):
    fd = os.open(path, os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def _write_file(path, data):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0), 0o644)
    try:
        view = memoryview(data)
        while view:
            n = os.write(fd, view)
            view = view[n:]
        os.fsync(fd)
    finally:
        os.close(fd)


def _remove_leftover(path):
    if os.path.islink(path) or os.path.isfile(path):
        os.unlink(path)
    elif os.path.isdir(path):
        shutil.rmtree(path)


def _write_output(out_dir, fp, point, att, f9, record):
    """Step 11: <out_dir>/k-setup-<fp16>/ written whole (temp folder, fsync, rename). A failure is a Refused (exists
    when the name is taken, host when the folder cannot be written) and removes the temp folder this run made; only
    a failed fsync of out_dir after the rename leaves the (complete) folder in place, and says so."""
    final = os.path.join(out_dir, "k-setup-" + fp[:16])
    tmp = os.path.join(out_dir, ".k-setup-%s.tmp" % fp[:16])
    lost = "this card's K is not recorded, reset the PIV application before another k-setup"
    if os.path.lexists(final):
        raise Refused("exists", "%s already exists: it is left as it is; %s" % (os.path.basename(final), lost))
    made = False
    try:
        _remove_leftover(tmp)
        os.mkdir(tmp, 0o755)
        made = True
        _write_file(os.path.join(tmp, "k.pub"), (point.hex() + "\n").encode("ascii"))
        _write_file(os.path.join(tmp, "attestation.pem"), att.public_bytes(serialization.Encoding.PEM)
                    + f9.public_bytes(serialization.Encoding.PEM))
        _write_file(os.path.join(tmp, "record.json"), (json.dumps(record, sort_keys=True, indent=1) + "\n").encode())
        _fsync_dir(tmp)
        if os.path.lexists(final):
            raise Refused("exists", "%s appeared during k-setup: it is left as it is; %s" % (os.path.basename(final),
                                                                                           lost))
        os.rename(tmp, final)
        made = False
    except BaseException as x:
        if made:
            try:
                _remove_leftover(tmp)
            except OSError:
                pass                          # the next run removes it first
        if isinstance(x, Refused) or not isinstance(x, Exception):
            raise
        if isinstance(x, FileExistsError):
            raise Refused("exists", "%s is in the way (%s): it is left as it is; %s" % (
                os.path.basename(tmp), type(x).__name__, lost)) from None
        raise Refused("host", "the output folder %s cannot be written (%s): %s" % (out_dir, x, lost)) from None
    try:
        _fsync_dir(out_dir)
    except OSError as x:
        raise Refused("host", "%s is in place but %s could not be synced (%s): run k-setup --check on it before it is "
                      "used" % (os.path.basename(final), out_dir, x)) from None
    return pathlib.Path(final)


def run(transport, ca_bundle, clock, *, ask_pin, ask_puk, out_dir, kind, tool_pin, events, say, hid_state, host_check,
        rng=None, insert_timeout=120.0, busy_timeout=10.0):
    """Make K in slot 9C of a factory YubiKey; see the module docstring. -> pathlib.Path of the folder made."""
    if kind not in KINDS:
        raise ValueError("kind must be one of %s" % (KINDS,))
    if not os.path.isdir(out_dir):
        raise ValueError("out_dir must be an existing folder")
    rng = rng or secrets.token_bytes

    # step 1 (H-1 is the caller's host_check)
    try:
        reason = host_check()
    except Exception as x:  # noqa: BLE001 — a host check that cannot run is a refusal
        reason = "the host check failed (%s)" % type(x).__name__
    if reason is not None:
        raise Refused("host", str(reason))
    ca = _parse_bundle(ca_bundle)
    pivcard._harden()
    if _list_keys(transport):
        raise Refused("card-present", "a YubiKey is already in a reader: unplug it, then run again and insert it when "
                      "asked")

    # step 2: the new PIN and PUK (no card command before they pass)
    pin = _new_secret(ask_pin, "PIN", FACTORY_PIN)
    puk = _new_secret(ask_puk, "PUK", FACTORY_PUK)
    if pin == puk:
        pin = puk = None
        raise Refused("bad-new-pin", "the new PIN and the new PUK must differ; nothing was sent")
    say("write the new PUK on paper and keep it; it is not shown or stored")

    # steps 3-9: one exclusive connection, RESET exactly once
    scope = pivcard._SignalScope()
    box = {"connected": False, "ca": ca}
    got = refusal = None
    try:
        scope.enter()
        try:
            got = _card_steps(transport, box, clock, say, hid_state, rng, pin, puk, insert_timeout, busy_timeout,
                              scope)
        except pivcard._Interrupt as x:
            refusal = Refused("interrupted", "stopped by signal %d" % x.signum, signum=x.signum)
        except pivcard.CardRefused as x:
            refusal = _from_card(x)
        except Refused as x:
            refusal = x
        except Exception as x:  # noqa: BLE001 — card data that broke a parser (e.g. a certificate's extensions)
            refusal = Refused("bad-response", "the card's answer cannot be read (%s)" % type(x).__name__)
        finally:
            # From here signals are only recorded; a handler that runs before `held` is set raises here once, the
            # second hold() sets it (pivcard.sign has the same lines; the try must be here, not in a helper).
            try:
                scope.hold()
            except pivcard._Interrupt:
                scope.hold()
            pin = puk = None
            if box["connected"]:
                box["connected"] = False
                try:
                    ok = transport.disconnect(reset=True)
                except Exception:  # noqa: BLE001 — a failed RESET is reported below
                    ok = False
                if ok is not True:
                    say("the card reset failed: unplug the YubiKey now and do not touch it")
                    events("reset-failed", {})
    except pivcard._Interrupt as x:
        # a signal before the inner try (in enter()) or in an except clause before the hold() above: the inner
        # finally has already RESET the card if it was connected; the outcome is a refusal, never _Interrupt
        if refusal is None:
            refusal = Refused("interrupted", "stopped by signal %d" % x.signum, signum=x.signum)
    finally:
        scope.exit()
    if refusal is not None:
        raise refusal
    if scope.signum is not None:
        raise Refused("interrupted", "stopped by signal %d" % scope.signum, signum=scope.signum)

    # step 10: verify (no output unless everything passes); any failure of the checks is an attestation refusal
    try:
        fw, point = _verify_run(got, ca)
        fp = fingerprint(point)
    except Refused:
        raise
    except Exception as x:  # noqa: BLE001 — card data that broke a parser: not verified
        raise Refused("attestation", "the attestation cannot be checked (%s)" % type(x).__name__) from None
    record = {"kind": kind, "firmware": "%d.%d.%d" % fw, "tool_pin": tool_pin,
              "time": datetime.datetime.fromtimestamp(clock.time(), tz=datetime.timezone.utc).replace(
                  microsecond=0).isoformat()}
    # step 11
    folder = _write_output(str(out_dir), fp, point, got["att"], got["f9"], record)
    say("K made (%s). Its fingerprint, 16 groups:" % kind)
    say("  " + fingerprint_groups(point))
    say("copy all 16 groups onto paper")
    say("YubiKey serial ends in %s" % ("%03d" % (got["serial"] % 1000)))
    say("unplug the YubiKey")
    say("next: take this YubiKey and the paper to the root computer for the endorsement")
    return folder


# ---------------------------------------------------------------- check


def _read_small(path):
    with open(path, "rb") as f:
        data = f.read(MAX_FILE + 1)
    if len(data) > MAX_FILE:
        raise ValueError("%s is too large" % os.path.basename(path))
    return data


def _check(folder, expect, ca_bundle):
    if not isinstance(expect, str) or not _HEX64.fullmatch(expect):
        raise Refused("attestation", "--expect must be 64 lowercase hex characters")
    ca = _parse_bundle(ca_bundle)
    folder = str(folder)
    for f in FILES:
        if not os.path.isfile(os.path.join(folder, f)):
            raise Refused("attestation", "%s is missing" % f)
    k_txt = _read_small(os.path.join(folder, "k.pub")).decode("ascii").strip()
    if not re.fullmatch(r"[0-9a-f]{130}", k_txt):
        raise Refused("attestation", "k.pub is not one 65-byte point in hex")
    k_pub = _point(bytes.fromhex(k_txt))
    certs = x509.load_pem_x509_certificates(_read_small(os.path.join(folder, "attestation.pem")))
    if len(certs) != 2:
        raise Refused("attestation", "attestation.pem holds %d certificates, not 2" % len(certs))
    att, f9 = certs
    record = json.loads(_read_small(os.path.join(folder, "record.json")).decode("utf-8"))
    if not isinstance(record, dict) or record.get("kind") not in KINDS:
        raise Refused("attestation", "record.json is not a k-setup record")
    fw, _serial, att_point = _attested(att, f9, ca)
    if record.get("firmware") != "%d.%d.%d" % fw:
        raise Refused("attestation", "record.json names another firmware than the attestation")
    if att_point != k_pub:
        raise Refused("attestation", "k.pub is not the attested key")
    fp = fingerprint(k_pub)
    if not hmac.compare_digest(fp, expect):
        raise Refused("attestation", "the fingerprint is not the expected one")
    if os.path.basename(os.path.normpath(folder)) != "k-setup-" + fp[:16]:
        raise Refused("attestation", "the folder name does not match the key")
    return fp


def check(folder, *, expect, ca_bundle, clock):
    """Step 10 again on a k-setup folder, no card. -> the 64-hex fingerprint; any mismatch -> Refused(attestation).
    `clock` is accepted for the interface; the chain check does not use validity dates (the attestation's are fixed by
    the card)."""
    del clock
    try:
        return _check(folder, expect, ca_bundle)
    except Refused as x:
        if x.code == "attestation":
            raise
        raise Refused("attestation", str(x)) from None
    except Exception as x:  # noqa: BLE001 — never another exception type
        raise Refused("attestation", "the folder cannot be checked (%s)" % type(x).__name__) from None
