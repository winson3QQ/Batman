#!/usr/bin/env python3
"""drill-root.py — the drill root and its endorsement of the drill K (#405 B group, option C: the drill only; the
production root R has its own ceremony on the root's computer, #514 / #115). Run through
`scripts/release-sign.sh drill-root …` in the signing account (the wrapper's audit, `env -i`, `python -I`).

  drill-root new --out <new folder>
      Asks a passphrase twice on the terminal (/dev/tty, no echo; at least 20 characters: use a randomly generated
      one, e.g. six diceware words), makes a P-256 key and writes <folder>/ (0700) with drill-root.key (PKCS#8 PEM
      encrypted with the passphrase, 0600) and drill-root.pub (the 65-byte point, 130 hex), via a temp folder, fsync,
      rename. Prints the fingerprint as 16 groups of 4 hex digits.
  drill-root endorse --root <folder> --expect <64 hex> --card-serial-tail <3 digits> --out <new E file>
      Endorses the K in slot 9C of the one YubiKey in a reader, only when: the tool is its clone's HEAD on
      origin/main (clean; release_sign.tool_pin_check, and this file's own hash); the params list no production
      root; the key opens with the passphrase (asked once) and drill-root.pub is its point; the card's attestation
      chains to the pinned Yubico CA with PIN and touch always (ksetup._attested), its serial is the card's and
      ends in the given 3 digits, the 9C metadata says P-256, PIN and touch always, generated on the card, with the
      attested point; and sha256 of that point is --expect (the 16 groups written on paper at k-setup). E is the
      COSE_Sign1 the node reads (ctype batman/relkey, label batman-relkey-v1, payload {1: K, 2: 1}), checked back
      against the node's rules before it is written (temp file, fsync, rename). The card is only read (no PIN).
  drill-root show --root <folder>
      The drill root's fingerprint (16 groups), the line for scripts/release-root.fpr, the point for the firmware's
      keys/release-root.pub.
  drill-root end-check --batman <clone> --fw <clone> --fpr <64 hex> [--node-root FILE …]
      Read-only, for the end of the drill (docs/signing-keys.md): rc 0 only when the params hold no drill root line
      and no line naming the fingerprint, scripts/release-root.fpr is not it, no file in the firmware's keys/ is the
      drill root's point, and each --node-root file (a bench node's /usr/share/batman/release-root.pub, fetched by
      the owner) holds T.

The passphrase is read from /dev/tty only (never an argument, the environment or stdin) and is never printed.
rc 0 done; 1 "drill-root: REFUSE <code>: <reason>"; 2 "drill-root: USAGE: <reason>" (or argparse's own message).
main(argv, *, card=None, ask=None, ca=None): card (a PC/SC transport such as tests/405/pivsim.py), ask (instead of
/dev/tty) and ca (a CA bundle instead of yubico_ca.load()) are keyword arguments only an in-process test can pass;
ask= or ca= without card= raises ValueError.
"""
import argparse
import collections.abc
import hashlib
import hmac
import os
import pathlib
import re
import secrets
import shutil
import stat
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "lib"))   # run as `python -I`: scripts/lib is not on the path

import cbor2  # noqa: E402
from cryptography import x509  # noqa: E402
from cryptography.exceptions import InvalidSignature, UnsupportedAlgorithm  # noqa: E402
from cryptography.hazmat.primitives import hashes, serialization  # noqa: E402
from cryptography.hazmat.primitives.asymmetric import ec  # noqa: E402
from cryptography.hazmat.primitives.asymmetric.utils import encode_dss_signature  # noqa: E402

import ksetup  # noqa: E402
import pivcard  # noqa: E402
import release_sign as rs  # noqa: E402

CODES = ("tool-pin", "params", "root-key", "no-tty", "pcsc-unavailable", "no-card", "two-keys", "busy", "card",
         "card-removed", "bad-response", "attestation", "serial", "metadata", "origin", "fingerprint", "e-verify",
         "exists", "write", "interrupted", "end-check")
LABEL = rs.LABEL_RELKEY                 # the Sig_structure label: a bstr (node: []byte(LabelRelKey))
CTYPE = rs.CTYPE_RELKEY
SERIAL = 1                              # the drill build's release-min-serial
MIN_PASS = 20                           # characters
MAX_PASS = 256                          # bytes: release_sign.tty_secret keeps at most 255
KEY, PUB = "drill-root.key", "drill-root.pub"
_HEX64 = re.compile(r"[0-9a-f]{64}")
_HEX130 = re.compile(r"04[0-9a-f]{128}")


class Refused(Exception):
    def __init__(self, code, msg):
        if code not in CODES:
            code, msg = "card", "internal: unknown refusal %r (%s)" % (code, msg)
        super().__init__("%s: %s" % (code, msg))
        self.code, self.msg = code, msg


class Usage(Exception):
    pass


def say(line):
    print("drill-root: %s" % line, flush=True)


def groups(pub65):
    return ksetup.fingerprint_groups(pub65)


def point_of(key):
    return key.public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


# ---------------------------------------------------------------- step 1: the tool pin


def tool_pin():
    """the clone this file is in is clean, its HEAD on origin/main, and the running release-sign.sh, params,
    scripts/lib/*.py (release_sign.tool_pin_check) and this file are the files at HEAD. -> HEAD"""
    me = pathlib.Path(os.path.abspath(__file__))
    bm = me.parents[1]
    try:
        head = rs.ks_tool_pin(bm)
        p = rs.git(bm, "show", "%s:scripts/%s" % (head, me.name), check=False)
    except (rs.Refuse, rs.Nothing) as x:
        raise Refused("tool-pin", str(x)) from None
    if p.returncode or hashlib.sha256(p.stdout).hexdigest() != rs.sha256f(me):
        raise Refused("tool-pin", "the running %s is not the one at the clone's HEAD %s" % (me.name, head[:12]))
    say("tool pin ok: %s" % head)
    return head


# ---------------------------------------------------------------- files


def _check_file(path, mode=None):
    """a regular file (not a link) owned by the caller, of exactly `mode` when given"""
    try:
        st = os.lstat(path)
    except OSError as x:
        raise Refused("root-key", "%s cannot be read (%s)" % (path, x.strerror)) from None
    if not stat.S_ISREG(st.st_mode):
        raise Refused("root-key", "%s is not a regular file" % path)
    if st.st_uid != os.geteuid():
        raise Refused("root-key", "%s is not owned by this user" % path)
    if mode is not None and stat.S_IMODE(st.st_mode) != mode:
        raise Refused("root-key", "%s has mode %o, not %o" % (path, stat.S_IMODE(st.st_mode), mode))


def _read(path, limit=65536):
    try:
        fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "rb") as f:
            data = f.read(limit + 1)
    except OSError as x:
        raise Refused("root-key", "%s cannot be read (%s)" % (path, x.strerror)) from None
    if len(data) > limit:
        raise Refused("root-key", "%s is too large" % path)
    return data


def _leftover_re(path):
    return re.compile(re.escape(os.path.basename(path)) + r"\.tmp-[0-9]+-[0-9a-f]{16}")


def _remove_leftovers(path):
    """what an interrupted run left next to `path`: <name>.tmp-<pid>-<16 hex>, a regular file or a folder owned by
    the caller (a link, or anything of another user, is left alone)"""
    d = os.path.dirname(os.path.abspath(path))
    pat = _leftover_re(path)
    for n in os.listdir(d):
        if not pat.fullmatch(n):
            continue
        p = os.path.join(d, n)
        st = os.lstat(p)
        if st.st_uid != os.geteuid():
            continue
        if stat.S_ISREG(st.st_mode):
            os.unlink(p)
        elif stat.S_ISDIR(st.st_mode):
            shutil.rmtree(p)


def _tmp_name(path):
    return "%s.tmp-%d-%s" % (os.path.abspath(path), os.getpid(), secrets.token_hex(8))


def _write_new(path, data, mode):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0), mode)
    try:
        os.fchmod(fd, mode)
        view = memoryview(data)
        while view:
            view = view[os.write(fd, view):]
        os.fsync(fd)
    finally:
        os.close(fd)


def _out_path(out, what):
    out = os.path.abspath(out)
    parent = os.path.dirname(out)
    if not os.path.isdir(parent) or os.path.islink(parent):
        raise Usage("the folder of %s %s does not exist" % (what, out))
    if os.path.lexists(out):
        raise Refused("exists", "%s exists: it is left as it is" % out)
    return out


# ---------------------------------------------------------------- the passphrase


def _ask(ask, prompt):
    try:
        pw = ask(prompt)
    except (OSError, EOFError) as x:
        raise Refused("no-tty", "the passphrase cannot be read: no terminal (%s)" % x) from None
    if not isinstance(pw, str):
        raise Refused("no-tty", "the passphrase cannot be read")
    return pw


def _new_passphrase(ask):
    a = _ask(ask, "new drill root passphrase (at least %d characters, randomly generated): " % MIN_PASS)
    b = _ask(ask, "the passphrase again: ")
    if not hmac.compare_digest(a.encode("utf-8", "replace"), b.encode("utf-8", "replace")):
        raise Usage("the two passphrases differ; nothing was written")
    if len(a) < MIN_PASS:
        raise Usage("the passphrase has %d characters, at least %d are needed; nothing was written" % (len(a),
                                                                                                         MIN_PASS))
    if len(a.encode("utf-8", "replace")) >= MAX_PASS:
        raise Usage("the passphrase is %d bytes or longer; nothing was written" % MAX_PASS)
    return a.encode("utf-8")


# ---------------------------------------------------------------- new


def cmd_new(a, ask):
    rs.harden()
    tool_pin()
    out = _out_path(a.out, "--out")
    pw = _new_passphrase(ask)
    key = ec.generate_private_key(ec.SECP256R1())
    pem = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                            serialization.BestAvailableEncryption(pw))
    pw = None
    pt = point_of(key)
    try:
        _remove_leftovers(out)
        tmp = _tmp_name(out)
        os.mkdir(tmp, 0o700)
    except OSError as x:
        raise Refused("write", "%s cannot be written (%s)" % (os.path.dirname(out), x)) from None
    try:
        os.chmod(tmp, 0o700)
        _write_new(os.path.join(tmp, KEY), pem, 0o600)
        _write_new(os.path.join(tmp, PUB), (pt.hex() + "\n").encode("ascii"), 0o644)
        ksetup._fsync_dir(tmp)
        if os.path.lexists(out):
            raise Refused("exists", "%s appeared meanwhile: it is left as it is" % out)
        os.rename(tmp, out)
        tmp = None
        ksetup._fsync_dir(os.path.dirname(out))
    except OSError as x:
        raise Refused("write", "%s cannot be written (%s)" % (out, x)) from None
    finally:
        if tmp is not None:
            shutil.rmtree(tmp, ignore_errors=True)
    say("drill root made in %s. Its fingerprint, 16 groups:" % out)
    say("  " + groups(pt))
    say("copy all 16 groups onto paper; keep the passphrase with the owner's private records")
    return 0


# ---------------------------------------------------------------- endorse


def _load_root(rootdir, ask):
    """step 4 -> (private key, point65)"""
    kp, pp = os.path.join(rootdir, KEY), os.path.join(rootdir, PUB)
    _check_file(kp, 0o600)
    _check_file(pp)
    pem = _read(kp)
    pub_txt = _read(pp).decode("ascii", "replace")
    pw = _ask(ask, "drill root passphrase: ").encode("utf-8")
    try:
        key = serialization.load_pem_private_key(pem, password=pw)
    except (ValueError, TypeError, UnsupportedAlgorithm):
        raise Refused("root-key", "%s does not open with this passphrase (or is not a drill root key)" % kp) from None
    finally:
        pw = None
    if not isinstance(key, ec.EllipticCurvePrivateKey) or not isinstance(key.curve, ec.SECP256R1):
        raise Refused("root-key", "%s is not a P-256 key" % kp)
    pt = point_of(key)
    if pub_txt != pt.hex() + "\n":
        raise Refused("root-key", "%s is not the point of %s" % (pp, kp))
    return key, pt


def _params(bm, root_fpr=None):
    """step 3: the clone's params list no production root (release_sign R12's condition for --drill)"""
    try:
        p = rs.read_params(bm / "scripts" / "release-sign.params")
    except rs.Nothing as x:
        raise Refused("params", str(x)) from None
    prod = sorted(f for f, cls in p["root"].items() if cls == "prod")
    if prod:
        raise Refused("params", "the params list a production root (%s…): the drill is over, nothing is endorsed"
                      % prod[0][:16])
    if root_fpr and p["root"].get(root_fpr) == "prod":
        raise Refused("params", "the params list the drill root as a production root")


def _card_code(x):
    code = getattr(x, "code", None)
    if code in ("card-removed", "pcsc-unavailable", "bad-response", "two-keys", "busy"):
        return code
    if code == "f9-not-yubico":
        return "attestation"
    return "card"


def _card_reads(transport):
    """steps 4a and 5: one YubiKey; one exclusive connection: SELECT, GET SERIAL, F9, ATTEST 9C, metadata 9C; RESET
    once. -> (serial, f9 certificate, 9C attestation certificate, 9C metadata)"""
    try:
        keys = [r for r in transport.readers() if pivcard._is_key(r)]
    except Exception as x:  # noqa: BLE001 — any failure of the reader list
        raise Refused("pcsc-unavailable", "PC/SC is not available (%s)" % pivcard._rc_text(x)) from None
    if not keys:
        raise Refused("no-card", "no YubiKey in a reader: insert the drill K's YubiKey, then run again")
    if len(keys) > 1:
        raise Refused("two-keys", "more than one YubiKey: keep only the drill K's key in")
    scope = pivcard._SignalScope()
    box = {"connected": False}
    got = refusal = None
    try:
        scope.enter()
        try:
            scope.hold()                      # a signal right after connect must still see `connected`
            try:
                transport.connect(keys[0], exclusive=True)
                box["connected"] = True
            except Exception as x:  # noqa: BLE001 — busy, gone, or refused: nothing was sent
                raise Refused("busy", "the card cannot be opened exclusively (%s)" % pivcard._rc_text(x)) from None
            finally:
                scope.release()
            sess = pivcard._Session(transport)
            ksetup._send(sess, pivcard.APDU_SELECT, "SELECT PIV")
            data = ksetup._send(sess, ksetup.APDU_SERIAL, "GET SERIAL")
            if len(data) != 4:
                raise Refused("bad-response", "GET SERIAL: %d bytes" % len(data))
            serial = int.from_bytes(data, "big")
            f9 = ksetup._f9_cert(ksetup._send(sess, ksetup.APDU_F9, "GET DATA 5FFF01"))
            att_der = ksetup._send(sess, ksetup.APDU_ATTEST, "ATTEST 9C")
            try:
                att = x509.load_der_x509_certificate(att_der)
            except ValueError as x:
                raise Refused("bad-response", "ATTEST 9C: %s" % x) from None
            meta = ksetup._metadata(sess, pivcard.SLOT_SIGN)
            got = (serial, f9, att, meta)
        except pivcard._Interrupt as x:
            refusal = Refused("interrupted", "stopped by signal %d" % x.signum)
        except Refused as x:
            refusal = x
        except (ksetup.Refused, pivcard.CardRefused) as x:
            refusal = Refused(_card_code(x), str(x))
        except Exception as x:  # noqa: BLE001 — card data that broke a parser
            refusal = Refused("bad-response", "the card's answer cannot be read (%s)" % type(x).__name__)
        finally:
            # from here signals are only recorded (the same lines as ksetup.run and pivcard.sign)
            try:
                scope.hold()
            except pivcard._Interrupt:
                scope.hold()
            if box["connected"]:
                box["connected"] = False
                try:
                    ok = transport.disconnect(reset=True)
                except Exception:  # noqa: BLE001 — reported below
                    ok = False
                if ok is not True:
                    say("the card reset failed: unplug the YubiKey now")
    except pivcard._Interrupt as x:
        if refusal is None:
            refusal = Refused("interrupted", "stopped by signal %d" % x.signum)
    finally:
        scope.exit()
    if refusal is not None:
        raise refusal
    if scope.signum is not None:
        raise Refused("interrupted", "stopped by signal %d" % scope.signum)
    return got


def _verify_card(got, ca, tail):
    """steps 6, 6a, 6b -> the attested point"""
    serial, f9, att, meta = got
    try:
        _fw, att_serial, att_point = ksetup._attested(att, f9, ksetup._parse_bundle(ca))
    except ksetup.Refused as x:
        raise Refused("attestation", str(x)) from None
    except Exception as x:  # noqa: BLE001 — certificate data that broke a parser: not verified
        raise Refused("attestation", "the attestation cannot be checked (%s)" % type(x).__name__) from None
    if att_serial != serial:
        raise Refused("serial", "the attested serial is not the card's serial")
    if "%03d" % (serial % 1000) != tail:
        raise Refused("serial", "the card's serial ends in %03d, not %s: this is not the YubiKey on the paper"
                      % (serial % 1000, tail))
    try:
        alg, policy, origin, meta_point = ksetup._meta_point(meta)
    except ksetup.Refused as x:
        raise Refused("metadata", str(x)) from None
    if origin != pivcard.ORIGIN_GENERATED:
        raise Refused("origin", "slot 9C's key was not generated on the card (origin %d): it is not endorsed" % origin)
    if alg != pivcard.ALG_P256 or policy != (pivcard.PIN_POLICY_ALWAYS, pivcard.TOUCH_POLICY_ALWAYS):
        raise Refused("metadata", "slot 9C metadata: algorithm %02X, policy %s (want P-256, PIN always, touch always)"
                      % (alg, policy))
    if meta_point != att_point:
        raise Refused("metadata", "slot 9C metadata names another key than the attestation")
    return att_point


def make_e(root_key, k65):
    """step 8: E = COSE_Sign1 {1: -7, 3: batman/relkey}, {}, {1: K, 2: 1}, ES256 r||s (low s) by the drill root"""
    protected = rs.cb({1: -7, 3: CTYPE})
    payload = rs.cb({1: bytes(k65), 2: SERIAL})
    der = root_key.sign(rs.sig_structure(protected, LABEL, payload), ec.ECDSA(hashes.SHA256()))
    return cbor2.dumps(cbor2.CBORTag(18, [protected, {}, payload, rs.raw_rs(der)]), canonical=True)


def _canonical(raw, what):
    try:
        obj = cbor2.loads(raw)
    except Exception:  # noqa: BLE001 — any decoding failure
        raise ValueError("%s: not CBOR" % what) from None
    if cbor2.dumps(obj, canonical=True) != raw:
        raise ValueError("%s: not canonical CBOR" % what)
    return obj


def verify_e(e, root65, k65=None):
    """step 8's check of E by the node's rules (release.Verify, cose.VerifySign1). -> K; ValueError naming the rule"""
    t = _canonical(bytes(e), "E")
    if not isinstance(t, cbor2.CBORTag) or t.tag != 18 or not isinstance(t.value, (list, tuple)) or \
            len(t.value) != 4:
        raise ValueError("E: not a COSE_Sign1 (tag 18, four fields)")
    prot, unprot, payload, sig = t.value
    if not isinstance(unprot, collections.abc.Mapping) or unprot:
        raise ValueError("E: the unprotected map is not empty")
    if not isinstance(prot, bytes):
        raise ValueError("E: the protected header is not a bstr")
    ph = _canonical(prot, "protected header")
    if not (isinstance(ph, collections.abc.Mapping) and set(ph) == {1, 3} and type(ph[1]) is int and ph[1] == -7  # noqa: E721
            and type(ph[3]) is str and ph[3] == CTYPE):  # noqa: E721
        raise ValueError("protected header is not exactly {1: -7, 3: %s}" % CTYPE)
    if not isinstance(payload, bytes):
        raise ValueError("payload is not a bstr")
    pl = _canonical(payload, "payload")
    ok = isinstance(pl, collections.abc.Mapping) and set(pl) == {1, 2} and type(pl[2]) is int and pl[2] == SERIAL  # noqa: E721
    k = pl.get(1) if ok else None
    if ok:
        try:
            ok = isinstance(k, bytes) and ksetup._point(k) == k
        except ValueError:
            ok = False
    if not ok:
        raise ValueError("payload is not exactly {1: K (65-byte point on P-256), 2: %d}" % SERIAL)
    if k65 is not None and k != bytes(k65):
        raise ValueError("payload names another K than the card's")
    if not isinstance(sig, bytes) or len(sig) != 64:
        raise ValueError("the signature is not 64 bytes")
    r, s = int.from_bytes(sig[:32], "big"), int.from_bytes(sig[32:], "big")
    if not (0 < r < rs.P256_N and 0 < s < rs.P256_N):
        raise ValueError("the signature is out of range")
    if s > rs.P256_N // 2:
        raise ValueError("the signature is not low-s")
    try:
        pub = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), bytes(root65))
        pub.verify(encode_dss_signature(r, s), rs.sig_structure(prot, LABEL, payload), ec.ECDSA(hashes.SHA256()))
    except (ValueError, InvalidSignature):
        raise ValueError("the signature does not verify under the drill root") from None
    return k


def _write_e(out, e):
    """step 9: temp file (O_EXCL, O_NOFOLLOW), fsync, rename, fsync the folder"""
    tmp = None
    try:
        _remove_leftovers(out)
        tmp = _tmp_name(out)
        _write_new(tmp, e, 0o644)
        if os.path.lexists(out):
            raise Refused("exists", "%s appeared meanwhile: it is left as it is" % out)
        os.rename(tmp, out)
        tmp = None
        ksetup._fsync_dir(os.path.dirname(out))
    except OSError as x:
        raise Refused("write", "%s cannot be written (%s)" % (out, x)) from None
    finally:
        if tmp is not None:
            try:
                os.unlink(tmp)
            except OSError:
                pass                          # the next run removes it


def cmd_endorse(a, ask, transport, ca):
    head = tool_pin()                                            # step 1
    expect = a.expect                                            # step 2
    if not isinstance(expect, str) or not _HEX64.fullmatch(expect):
        raise Usage("--expect is the 64 lower-case hex digits of K's fingerprint (the paper, without spaces)")
    if not re.fullmatch(r"[0-9]{3}", a.card_serial_tail or ""):
        raise Usage("--card-serial-tail is the last 3 digits of the YubiKey's serial")
    out = _out_path(a.out, "--out")
    bm = pathlib.Path(os.path.abspath(__file__)).parents[1]
    _params(bm)                                                  # step 3
    rs.harden()
    key, root65 = _load_root(os.path.abspath(a.root), ask)      # step 4
    root_fpr = ksetup.fingerprint(root65)
    _params(bm, root_fpr)
    made = None
    try:
        if transport is None:
            try:
                transport = made = pivcard.PcscTransport()
            except pivcard.CardRefused as x:
                raise Refused("pcsc-unavailable", str(x)) from None
        if ca is None:
            import yubico_ca
            try:
                ca = yubico_ca.load()
            except ValueError as x:
                raise Refused("attestation", "the pinned Yubico certificates do not load: %s" % x) from None
        got = _card_reads(transport)                             # steps 4a, 5
    finally:
        if made is not None:
            try:
                made.close()
            except Exception:  # noqa: BLE001 — releasing the PC/SC context; the card was already RESET
                pass
    k65 = _verify_card(got, ca, a.card_serial_tail)              # steps 6, 6a, 6b
    k_fpr = ksetup.fingerprint(k65)                              # step 7
    if not hmac.compare_digest(k_fpr, expect):
        raise Refused("fingerprint", "the card's K is %s…, the paper says %s…: nothing is endorsed"
                      % (k_fpr[:16], expect[:16]))
    e = make_e(key, k65)                                         # step 8
    key = None
    try:
        verify_e(e, root65, k65)
    except ValueError as x:
        raise Refused("e-verify", "the E just made does not pass the node's rules: %s" % x) from None
    _write_e(out, e)                                             # step 9
    say("E written: %s" % out)
    say("  K fingerprint:          " + groups(k65))
    say("  drill root fingerprint: " + groups(root65))
    say("  serial %d; tool %s" % (SERIAL, head))
    return 0


# ---------------------------------------------------------------- show, end-check


def cmd_show(a):
    pp = os.path.join(os.path.abspath(a.root), PUB)
    _check_file(pp)
    txt = _read(pp).decode("ascii", "replace")
    if not _HEX130.fullmatch(txt.rstrip("\n")) or txt.count("\n") != 1 or not txt.endswith("\n"):
        raise Refused("root-key", "%s is not one 130-hex point" % pp)
    pt = bytes.fromhex(txt.strip())
    try:
        fp = ksetup.fingerprint(pt)
    except ValueError as x:
        raise Refused("root-key", "%s: %s" % (pp, x)) from None
    say("drill root fingerprint (16 groups): " + groups(pt))
    say("scripts/release-root.fpr line:      " + fp)
    say("firmware keys/release-root.pub:     " + pt.hex())
    return 0


def _point_file(path):
    try:
        t = _read(path).decode("ascii", "replace").strip()
    except (OSError, Refused):
        return None
    return t if _HEX130.fullmatch(t) else None


def cmd_end_check(a):
    fpr = a.fpr or ""
    if not _HEX64.fullmatch(fpr):
        raise Usage("--fpr is the drill root's 64 lower-case hex fingerprint")
    bm, fw = pathlib.Path(a.batman), pathlib.Path(a.fw)
    bad = []
    pfile = bm / "scripts" / "release-sign.params"
    try:
        p = rs.read_params(pfile)
        if "drill" in p["root"].values():
            bad.append("%s still lists a drill root (`root … drill`)" % pfile)
        if fpr in p["root"] or p["dev-allowed-root"] == fpr or fpr in p["boot-key"] or p["release-k"] == fpr:
            bad.append("%s still names the drill root's fingerprint" % pfile)
    except rs.Nothing as x:
        bad.append("%s cannot be read: %s" % (pfile, x))
    ffile = bm / "scripts" / "release-root.fpr"
    if ffile.is_symlink() or (ffile.exists() and not ffile.is_file()):
        bad.append("%s is not a regular file" % ffile)
    elif ffile.is_file() and ffile.read_text(errors="replace").strip() == fpr:
        bad.append("%s is still the drill root" % ffile)
    keys = fw / "keys"
    if not keys.is_dir():
        bad.append("%s is not a folder (not a firmware clone?)" % keys)
    else:
        for f in sorted(keys.iterdir()):
            t = _point_file(str(f)) if f.is_file() and not f.is_symlink() else None
            if t is not None and hashlib.sha256(bytes.fromhex(t)).hexdigest() == fpr:
                bad.append("%s is still the drill root's point" % f)
    t_hex = _point_file(str(bm / "tests" / "keys" / "T.pub"))
    for n in a.node_root or ():
        got = _point_file(n)
        if t_hex is None:
            bad.append("%s: T (tests/keys/T.pub of --batman) cannot be read" % n)
        elif got != t_hex:
            bad.append("%s: the node's release-root.pub is not T" % n)
    for b in bad:
        say("end-check: FAIL %s" % b)
    if bad:
        raise Refused("end-check", "%d item(s) still trust the drill root" % len(bad))
    say("end-check ok: no params line, pin, firmware key%s names the drill root" % (
        " or node" if a.node_root else " (bench nodes: not given, check them by hand)"))
    return 0


# ---------------------------------------------------------------- main


def parser():
    ap = argparse.ArgumentParser(prog="drill-root", allow_abbrev=False,
                                 description="the #405 drill root and its endorsement of the drill K")
    sub = ap.add_subparsers(dest="cmd", required=True)
    n = sub.add_parser("new", allow_abbrev=False)
    n.add_argument("--out", required=True)
    e = sub.add_parser("endorse", allow_abbrev=False)
    e.add_argument("--root", required=True)
    e.add_argument("--expect", required=True)
    e.add_argument("--card-serial-tail", required=True)
    e.add_argument("--out", required=True)
    s = sub.add_parser("show", allow_abbrev=False)
    s.add_argument("--root", required=True)
    c = sub.add_parser("end-check", allow_abbrev=False)
    c.add_argument("--batman", required=True)
    c.add_argument("--fw", required=True)
    c.add_argument("--fpr", required=True)
    c.add_argument("--node-root", action="append")
    return ap


def main(argv, *, card=None, ask=None, ca=None):
    if (ask is not None or ca is not None) and card is None:
        raise ValueError("main(ask=…, ca=…) needs card=: a real card's passphrase is read from /dev/tty only and its "
                         "attestation is checked against the pinned Yubico certificates")
    try:
        a = parser().parse_args(argv)
    except SystemExit as x:
        return 2 if x.code else 0
    try:
        if a.cmd == "new":
            return cmd_new(a, ask or rs.tty_secret)
        if a.cmd == "endorse":
            return cmd_endorse(a, ask or rs.tty_secret, card, ca)
        if a.cmd == "show":
            return cmd_show(a)
        return cmd_end_check(a)
    except Usage as x:
        print("drill-root: USAGE: %s" % x, file=sys.stderr)
        return 2
    except Refused as x:
        print("drill-root: REFUSE %s" % x, file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
