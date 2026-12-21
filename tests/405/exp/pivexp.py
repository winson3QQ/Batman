#!/usr/bin/env python3
"""tests/405/exp/pivexp.py — a measurement tool, not product code (#405 B group, design supplement before v3).

Talks to a YubiKey's PIV application directly over the system PC/SC library (Python standard library ctypes only),
so that the facts the next design depends on are measured on the real card and the real OS instead of assumed:
exclusive access, the exact command bytes, the touch time-out, what a card connection leaves behind.

USE ONLY A TEST YUBIKEY. It refuses to run unless --serial names the card it may talk to.

  pivexp.py selftest                                   build the commands, parse sample answers (no card)
  pivexp.py info    --serial N [--shared]              readers; connect (time to get it); serial; slot metadata; PIN tries
  pivexp.py sign    --serial N --slot 9c|9a [--no-pin] [--end leave|reset] [--hold S] [--shared]
                                                       sign a fixed test message, verify it against the slot's public key
  pivexp.py hold    --serial N --seconds S [--verify] [--end leave|reset] [--shared]
                                                       keep the card connected for S seconds (optionally after VERIFY)
  pivexp.py probe   --serial N --count C [--interval S] [--try-sign 9a|9c]
                                                       try to connect (shared) C times; print time and result code;
                                                       optionally try to sign without a PIN (no touch is given)

Every run prints one line per card command: time, command name, bytes sent (header and length), status word.
Python 3.9 compatible (the macOS command line tools' python3 is 3.9). The PIN is read with getpass.
"""
import argparse
import ctypes
import ctypes.util
import getpass
import hashlib
import os
import sys
import time

IS_MAC = sys.platform == "darwin"
if IS_MAC:
    DWORD = ctypes.c_uint32
    LONG = ctypes.c_int32
    HANDLE = ctypes.c_int32
    LIB = "/System/Library/Frameworks/PCSC.framework/PCSC"
else:
    DWORD = ctypes.c_ulong
    LONG = ctypes.c_long
    HANDLE = ctypes.c_long
    LIB = ctypes.util.find_library("pcsclite") or "libpcsclite.so.1"

SCOPE_USER = 0
SHARE_EXCLUSIVE, SHARE_SHARED = 1, 2
PROTO_T0, PROTO_T1 = 1, 2
LEAVE, RESET = 0, 1
ERR = {0x8010000B: "SHARING_VIOLATION", 0x8010002E: "NO_READERS", 0x80100069: "REMOVED_CARD",
       0x8010000C: "NO_SMARTCARD", 0x80100017: "READER_UNAVAILABLE", 0x8010000F: "PROTO_MISMATCH",
       0x80100068: "RESET_CARD", 0x80100066: "UNRESPONSIVE_CARD", 0x8010001D: "NO_SERVICE",
       0x80100001: "INTERNAL_ERROR", 0x8010000A: "TIMEOUT"}
PIV_AID = bytes.fromhex("A000000308")
MESSAGE = b"pivexp test message: not a release, test key only\n"


def now():
    return time.strftime("%H:%M:%S") + ".%03d" % (int(time.time() * 1000) % 1000)


def rc_name(rc):
    rc &= 0xFFFFFFFF
    return "OK" if rc == 0 else "%s(0x%08X)" % (ERR.get(rc, "?"), rc)


class IoRequest(ctypes.Structure):
    _fields_ = [("dwProtocol", DWORD), ("cbPciLength", DWORD)]


class PCSC:
    def __init__(self):
        self.lib = ctypes.CDLL(LIB)
        self.ctx = HANDLE()
        rc = self.lib.SCardEstablishContext(DWORD(SCOPE_USER), None, None, ctypes.byref(self.ctx))
        print("%s establish-context %s" % (now(), rc_name(rc)))
        if rc != 0:
            raise SystemExit("no PC/SC context")
        self.card = HANDLE()
        self.proto = DWORD()

    def readers(self):
        n = DWORD(0)
        rc = self.lib.SCardListReaders(self.ctx, None, None, ctypes.byref(n))
        if (rc & 0xFFFFFFFF) == 0x8010002E or n.value == 0:
            return []
        buf = ctypes.create_string_buffer(n.value)
        rc = self.lib.SCardListReaders(self.ctx, None, buf, ctypes.byref(n))
        if rc != 0:
            print("%s list-readers %s" % (now(), rc_name(rc)))
            return []
        return [r.decode("utf-8", "replace") for r in buf.raw[:n.value].split(b"\0") if r]

    def connect(self, reader, share):
        rc = self.lib.SCardConnect(self.ctx, reader.encode(), DWORD(share), DWORD(PROTO_T1 | PROTO_T0),
                                   ctypes.byref(self.card), ctypes.byref(self.proto))
        return rc & 0xFFFFFFFF

    def transmit(self, apdu):
        pci = IoRequest(self.proto.value, ctypes.sizeof(IoRequest))
        out = ctypes.create_string_buffer(4096)
        n = DWORD(4096)
        rc = self.lib.SCardTransmit(self.card, ctypes.byref(pci), apdu, DWORD(len(apdu)), None, out, ctypes.byref(n))
        if rc != 0:
            raise CardError("transmit %s" % rc_name(rc))
        return out.raw[:n.value]

    def disconnect(self, end):
        rc = self.lib.SCardDisconnect(self.card, DWORD(end))
        print("%s disconnect(%s) %s" % (now(), "RESET" if end == RESET else "LEAVE", rc_name(rc)))

    def release(self):
        self.lib.SCardReleaseContext(self.ctx)


class CardError(Exception):
    pass


# ---- commands (NIST SP 800-73-4 Part 2; Yubico extensions F7 metadata, F8 serial) ----

def apdu_select():
    return bytes([0x00, 0xA4, 0x04, 0x00, len(PIV_AID)]) + PIV_AID + b"\x00"


def apdu_serial():
    return bytes.fromhex("00F8000000")


def apdu_metadata(slot):
    return bytes([0x00, 0xF7, 0x00, slot, 0x00])


def apdu_verify(pin):
    if pin is None:
        return bytes.fromhex("0020008000")[:4]          # no data: ask the retry counter, consumes nothing
    p = pin.encode()
    if not 6 <= len(p) <= 8:
        raise SystemExit("PIN must be 6-8 characters")
    return bytes([0x00, 0x20, 0x00, 0x80, 0x08]) + p + b"\xff" * (8 - len(p))


def tlv(tag, value):
    n = len(value)
    if n < 0x80:
        ln = bytes([n])
    elif n < 0x100:
        ln = bytes([0x81, n])
    else:
        ln = bytes([0x82, n >> 8, n & 0xFF])
    return bytes([tag]) + ln + value


def apdu_sign(slot, digest):
    body = tlv(0x7C, bytes([0x82, 0x00]) + tlv(0x81, digest))
    return bytes([0x00, 0x87, 0x11, slot, len(body)]) + body + b"\x00"


def parse_tlv(data):
    out, i = {}, 0
    while i < len(data):
        tag = data[i]
        i += 1
        if i >= len(data):
            raise CardError("TLV cut after tag %02X" % tag)
        n = data[i]
        i += 1
        if n == 0x81:
            n = data[i]
            i += 1
        elif n == 0x82:
            n = (data[i] << 8) | data[i + 1]
            i += 2
        elif n > 0x82:
            raise CardError("TLV length form %02X" % n)
        if i + n > len(data):
            raise CardError("TLV %02X longer than the answer" % tag)
        out[tag] = data[i:i + n]
        i += n
    return out


def send(card, name, apdu, show_data=False):
    t0 = time.time()
    resp = card.transmit(apdu)
    data = b""
    while len(resp) >= 2 and resp[-2] == 0x61:               # more data: GET RESPONSE
        data += resp[:-2]
        resp = card.transmit(bytes([0x00, 0xC0, 0x00, 0x00, resp[-1]]))
    data += resp[:-2]
    sw = resp[-2:].hex().upper() if len(resp) >= 2 else "??"
    sent = apdu.hex().upper() if show_data else apdu[:4].hex().upper() + " +%d" % (len(apdu) - 4)
    print("%s %-14s %s -> SW %s, %d bytes, %.2f s" % (now(), name, sent, sw, len(data), time.time() - t0))
    return sw, data


def pick(card, serial, share, wait):
    t0 = time.time()
    while True:
        rs = [r for r in card.readers() if "yubico" in r.lower()]
        if len(rs) > 1:
            raise SystemExit("more than one YubiKey reader: %s" % rs)
        if rs:
            rc = card.connect(rs[0], share)
            print("%s connect(%s) %s after %.2f s  [%s]" % (now(), "EXCLUSIVE" if share == SHARE_EXCLUSIVE
                                                            else "SHARED", rc_name(rc), time.time() - t0, rs[0]))
            if rc == 0:
                break
        if time.time() - t0 > wait:
            raise SystemExit("no connection within %d s" % wait)
        time.sleep(0.25)
    sw, _ = send(card, "SELECT PIV", apdu_select())
    if sw != "9000":
        raise CardError("SELECT %s" % sw)
    sw, d = send(card, "GET SERIAL", apdu_serial())
    got = int.from_bytes(d, "big") if sw == "9000" and len(d) == 4 else None
    print("%s serial %s (expected %s)" % (now(), got, serial))
    if got != serial:
        card.disconnect(RESET)
        raise SystemExit("not the test key: refusing to go on")


def metadata(card, slot):
    sw, d = send(card, "GET METADATA %02X" % slot, apdu_metadata(slot))
    if sw != "9000":
        print("%s slot %02X metadata: SW %s (empty slot or old firmware)" % (now(), slot, sw))
        return None
    t = parse_tlv(d)
    pol = t.get(0x02, b"")
    pin = {1: "never", 2: "once", 3: "always", 0: "default"}.get(pol[0] if pol else -1, "?")
    touch = {1: "never", 2: "always", 3: "cached", 0: "default"}.get(pol[1] if len(pol) > 1 else -1, "?")
    origin = {1: "generated", 2: "imported"}.get(t.get(0x03, b"\0")[0], "?")
    pub = parse_tlv(t.get(0x04, b"")).get(0x86) if 0x04 in t else None
    print("%s slot %02X: alg %s, pin %s, touch %s, origin %s, pubkey %s" % (
        now(), slot, t.get(0x01, b"").hex(), pin, touch, origin, pub.hex()[:16] + "..." if pub else None))
    return pub


def pin_tries(card):
    sw, _ = send(card, "VERIFY (count)", apdu_verify(None))
    if sw.startswith("63C"):
        print("%s PIN tries left: %d" % (now(), int(sw[3], 16)))
    else:
        print("%s PIN tries: SW %s (9000 = already verified in this session)" % (now(), sw))


def verify_sig(pub, digest, der):
    try:
        from cryptography.hazmat.primitives.asymmetric import ec, utils
        from cryptography.hazmat.primitives import hashes
    except ImportError:
        print("%s signature check: cryptography not importable here (run with the signing venv)" % now())
        return
    key = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub)
    try:
        key.verify(der, digest, ec.ECDSA(utils.Prehashed(hashes.SHA256())))
        print("%s signature verifies under the slot's public key: YES" % now())
    except Exception as e:  # noqa: BLE001 — a measurement tool: report, do not hide
        print("%s signature verifies under the slot's public key: NO (%s)" % (now(), type(e).__name__))


def cmd_info(a):
    card = PCSC()
    print("%s readers: %s" % (now(), card.readers()))
    pick(card, a.serial, SHARE_SHARED if a.shared else SHARE_EXCLUSIVE, a.wait)
    for slot in (0x9A, 0x9C):
        metadata(card, slot)
    pin_tries(card)
    card.disconnect(RESET)
    card.release()


def cmd_sign(a):
    slot = int(a.slot, 16)
    card = PCSC()
    pick(card, a.serial, SHARE_SHARED if a.shared else SHARE_EXCLUSIVE, a.wait)
    pub = metadata(card, slot)
    pin_tries(card)
    if not a.no_pin:
        sw, _ = send(card, "VERIFY", apdu_verify(getpass.getpass("test PIN: ")))
        print("%s VERIFY %s" % (now(), "ok" if sw == "9000" else "failed " + sw))
    digest = hashlib.sha256(MESSAGE).digest()
    print("%s touch the key now if it blinks (the clock is running)" % now())
    try:
        sw, d = send(card, "GEN AUTH %02X" % slot, apdu_sign(slot, digest), show_data=True)
        if sw == "9000":
            der = parse_tlv(parse_tlv(d)[0x7C])[0x82]
            print("%s signature (DER, %d bytes) %s..." % (now(), len(der), der.hex()[:24]))
            if pub:
                verify_sig(pub, digest, der)
    except CardError as e:
        print("%s %s" % (now(), e))
    if a.hold:
        print("%s holding the connection for %d s" % (now(), a.hold))
        time.sleep(a.hold)
    card.disconnect(RESET if a.end == "reset" else LEAVE)
    card.release()


def cmd_hold(a):
    card = PCSC()
    pick(card, a.serial, SHARE_SHARED if a.shared else SHARE_EXCLUSIVE, a.wait)
    if a.verify:
        sw, _ = send(card, "VERIFY", apdu_verify(getpass.getpass("test PIN: ")))
        print("%s VERIFY %s" % (now(), "ok" if sw == "9000" else "failed " + sw))
    print("%s HOLDING (pid %d) until %s" % (now(), os.getpid(),
                                           time.strftime("%H:%M:%S", time.localtime(time.time() + a.seconds))))
    for _ in range(a.seconds):
        time.sleep(1)
    card.disconnect(RESET if a.end == "reset" else LEAVE)
    card.release()


def cmd_probe(a):
    card = PCSC()
    for i in range(a.count):
        rs = [r for r in card.readers() if "yubico" in r.lower()]
        if not rs:
            print("%s #%d no YubiKey reader" % (now(), i))
        else:
            rc = card.connect(rs[0], SHARE_SHARED)
            line = "%s #%d connect(SHARED) %s" % (now(), i, rc_name(rc))
            if rc == 0:
                try:
                    if not a.no_select:                  # an attacker would not re-select: that may clear the PIN state
                        sw, _ = send(card, "SELECT PIV", apdu_select())
                        sw2, d = send(card, "GET SERIAL", apdu_serial())
                        line += "; serial %s" % (int.from_bytes(d, "big") if sw2 == "9000" else sw2)
                    else:
                        line += "; no SELECT"
                    if a.try_sign:
                        slot = int(a.try_sign, 16)
                        sw3, _ = send(card, "GEN AUTH %02X" % slot, apdu_sign(slot, hashlib.sha256(b"probe").digest()))
                        line += "; sign %02X without PIN: SW %s%s" % (slot, sw3, "  <-- SIGNED" if sw3 == "9000" else "")
                except CardError as e:
                    line += "; %s" % e
                card.disconnect(LEAVE)
            print(line)
        time.sleep(a.interval)
    card.release()


def cmd_selftest(_a):
    ok = True
    d = bytes(range(32))
    s = apdu_sign(0x9C, d)
    want_head = bytes.fromhex("0087119C26" "7C24" "8200" "8120")
    ok &= s[:len(want_head)] == want_head and s[-1] == 0 and len(s) == 5 + 0x26 + 1
    ok &= apdu_select() == bytes.fromhex("00A4040005A00000030800")
    ok &= apdu_verify("123456") == bytes.fromhex("002000800831323334353 6FFFF".replace(" ", ""))
    ok &= apdu_verify(None) == bytes.fromhex("00200080")
    ok &= apdu_metadata(0x9C) == bytes.fromhex("00F7009C00")
    sample = bytes.fromhex("7C08" "8206" "3004020101FF")
    ok &= parse_tlv(parse_tlv(sample)[0x7C])[0x82] == bytes.fromhex("3004020101FF")
    for bad in (bytes.fromhex("7C05820100"), bytes.fromhex("7C"), bytes.fromhex("7C83000001")):
        try:
            parse_tlv(bad)
            ok = False
        except (CardError, IndexError):
            pass
    print("selftest:", "ok" if ok else "FAIL")
    return 0 if ok else 1


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("info", "sign", "hold", "probe"):
        p = sub.add_parser(name)
        p.add_argument("--serial", type=int, required=True, help="the test key's serial (refuses any other card)")
        p.add_argument("--wait", type=int, default=120, help="seconds to wait for the card / connection")
        if name != "probe":
            p.add_argument("--shared", action="store_true", help="connect shared instead of exclusive")
        if name in ("sign", "hold"):
            p.add_argument("--end", choices=("leave", "reset"), default="reset")
        if name == "sign":
            p.add_argument("--slot", choices=("9a", "9c"), required=True)
            p.add_argument("--no-pin", action="store_true")
            p.add_argument("--hold", type=int, default=0)
        if name == "hold":
            p.add_argument("--seconds", type=int, required=True)
            p.add_argument("--verify", action="store_true")
        if name == "probe":
            p.add_argument("--count", type=int, default=20)
            p.add_argument("--interval", type=float, default=1.0)
            p.add_argument("--try-sign", choices=("9a", "9c"), help="also try to sign with this slot without a PIN")
            p.add_argument("--no-select", action="store_true",
                           help="send nothing before the sign (no SELECT, no serial): what an attacker would do")
    sub.add_parser("selftest")
    a = ap.parse_args()
    print("pivexp %s on %s, python %s" % (a.cmd, sys.platform, sys.version.split()[0]))
    if a.cmd == "selftest":
        sys.exit(cmd_selftest(a))
    if a.cmd == "probe":
        a.shared = True
    {"info": cmd_info, "sign": cmd_sign, "hold": cmd_hold, "probe": cmd_probe}[a.cmd](a)


if __name__ == "__main__":
    main()
