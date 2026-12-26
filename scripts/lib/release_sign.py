#!/usr/bin/env python3
"""release_sign.py — the owner's pre-signing checks and the release signature (#405 design
docs/design/405-signed-boot-design-v3.md §2.7; trace docs/design/405-trace.md §12 rows R1-R17; #405 B group: the
records repository as the authority, interruptions, root classes, the pinned tool — design in the private repo).
Run through scripts/release-sign.sh on the owner's signing computer, which starts it under `env -i` with
PATH=$HOME/.batman-release/bin:/usr/bin:/bin:/usr/sbin:/sbin and `python -I` (needs git, openssl, gh; the YubiKey is
reached over PC/SC by scripts/lib/pivcard.py, never by yubico-piv-tool; the image files are read by
scripts/lib/rsread.py, no unsquashfs / mtools).

  release-sign.sh --run ID --attempt N --commit <firmware 40 hex> --fw <firmware clone> --batman <Batman clone>
                  --artifacts DIR --records <Batman-P clone> --endorsement E.cbor --boot-pubkey PEM [--boot-pubkey PEM]
                  --out DIR [--first-start <firmware 40 hex>] [--allow-eeprom-drop] [--drill]
                  [--signer piv|test [--log FILE] [--params FILE]]
  release-sign.sh --complete --records <Batman-P clone> --out DIR [--quarantine <version>] [--drill]
  release-sign.sh fetch --run ID --to <new dir>.noindex      (the release run's six files; rc 1 refused = F1)
  release-sign.sh k-setup --batman <Batman clone> --out <existing dir> [--drill]   (makes K on a factory YubiKey)
  release-sign.sh k-setup --check --expect <64 hex> <k-setup folder> | k-setup --show <k-setup folder>

  This release (#405 B, option C): there is no signing host yet (#115). `--signer piv` and `k-setup` are accepted
  only with --drill; without it they refuse (R12) before gh, PC/SC or the card are touched. No host check runs.

  DIR holds the release run's files, downloaded by the owner: payload.tar.gz boot.img boot.sig root.squashfs
  kernel.config sbom.cdx.json. The Batman and firmware clones are fetched by the owner; the records clone is
  fetched here (forward only) and must be clean, on main (or drill with --drill). Before signing the owner types
  `sign <version>` on stdin after reading the commit lists; the firmware gates run after that.
  Store: $HOME/.batman-release (with --drill: $HOME/.batman-release-drill): sign.log (a cache of the records'
  sign-records.jsonl), the lock, pending/<v>/ (a signing's complete record, written before anything leaves the
  tool), quarantine/. The intent `intents/<v>` (version, payload digest, firmware commit) is pushed to the records
  repository and read back before the key is used; a version is bound to its first intent for good.
  rc 0 signed (out/<v>/manifest.cbor and records/releases/<v>/ written — commit and push the records); rc 1 refused
  (the line names the row: R0-R18, I1-I5 intent / records, P1 an unfinished bundle, TK the gh token, P the card
  (a pivcard code), K k-setup (a ksetup code)); rc 2 nothing to check (an input missing or unreadable, a network
  step failed) — never a signature. --signer test only: the seams RELEASE_SIGN_FAIL_AT, RELEASE_SIGN_TRACE_READS,
  RELEASE_SIGN_TRACE_GATES, RELEASE_SIGN_NET_TIMEOUT, RELEASE_SIGN_CARD (a simulated card: PivSigner over
  tests/405/pivsim.py, loaded by file path from the --batman clone).
  piv: the process is made not dumpable (no core file) first; TK (gh's token is a fine-grained token that sees no
  private repository) runs after r1_start, before gh first handles an artifact; PC/SC is opened only after the
  intent is stored; the PIN is read from /dev/tty only. Events (a low PIN count, a failed card reset) go to
  <store>/events.log and are printed at the start of the next piv / k-setup run (events.printed counts them).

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
  R1  (#405 B) the previous S and every records line the log lacked verify under a root this signer signs under
  R0  (#405 B) the running release-sign.sh, release-sign.params and scripts/lib/*.py are the files at the R8 pin
  R12 (#405 B) piv signs only under a root the params list (prod, or drill with --drill while no prod root is
      listed), never T; E must endorse the listed production K (prod) and not it (drill); test signs only under T
  R16 E verifies under the image root and its serial is at least the image's release-min-serial
Then: the intent is stored, S is signed (key 8 = the #405 constant, key 9 = boot.img + boot.sig) and verified
against E and the image root, the bundle pending/<v>/ is written and marked DONE, then written out: out/<v>/,
records/releases/<v>/, sign-records.jsonl, the log (what --complete repeats after an interruption).
"""
import argparse
import ctypes
import datetime
import fcntl
import hashlib
import importlib.util
import io
import json
import os
import pathlib
import re
import resource
import selectors
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))   # run as `python -I`: this directory is not on the path
import rsread  # noqa: E402  (#405 B: the memory-safe reader for the CI files)
import sbom_json  # noqa: E402
import ots_check  # noqa: E402  (#405 A PR③: the OTS image set's formats and consistency)
import ots_lint  # noqa: E402  (#405 A PR③: lint_ots_images, the one copy of the rules)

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
SCRIPTS = pathlib.Path(__file__).resolve().parents[1]
BUNDLE_FORMAT = "1"
NET_TIMEOUT = int(os.environ.get("RELEASE_SIGN_NET_TIMEOUT", "120") or "120")
SEAMS = ("RELEASE_SIGN_FAIL_AT", "RELEASE_SIGN_TRACE_READS", "RELEASE_SIGN_TRACE_GATES", "RELEASE_SIGN_NET_TIMEOUT",
         "RELEASE_SIGN_CARD")
# #405 B signing host §3.9: gh answers that say nothing about the token (the network, or an expired token) -> NOTHING
NET_ERRORS = ("error connecting", "could not resolve", "connection refused", "connection reset", "timed out",
              "i/o timeout", "no such host", "network is unreachable", "tls handshake", "http 401", "bad credentials")
PIVSIM_IN_CLONE = "tests/405/pivsim.py"     # RELEASE_SIGN_CARD (--signer test only): the simulated card
GH_MAX = 4 << 20        # bytes of a gh answer the tool reads (design L2)
GH_MIN = (2, 63, 1)     # gh run download before 2.63.1 could write outside -D (CVE-2024-54132)
RELEASE_ARTIFACT = "release-ekh-bcm2711"   # firmware release-build.yml upload-artifact name
GIT_ID = ("-c", "user.name=release-sign", "-c", "user.email=release-sign@invalid", "-c", "commit.gpgsign=false")


class Refuse(Exception):
    pass


class Nothing(Exception):
    """An input is missing or unreadable: rc 2, never a signature."""


def refuse(row, msg):
    raise Refuse("%s: %s" % (row, msg))


def run(*a, cwd=None, env=None, check=True, timeout=None):
    try:
        p = subprocess.run(a, cwd=cwd, env=env, capture_output=True, timeout=timeout)
    except subprocess.TimeoutExpired:
        raise Nothing("%s did not answer within %d s" % (a[0], timeout))
    if check and p.returncode != 0:
        raise Nothing("%s failed (rc %d): %s" % (a[0], p.returncode, p.stderr.decode(errors="replace").strip()[-400:]))
    return p


def run_capped(*a, limit=GH_MAX, timeout=None, tmpdir=None):
    """run a network client whose answer is untrusted in size: stdout goes to a file that is watched; past `limit`
    bytes or `timeout` seconds the process is killed and nothing is read (design L2: the bound holds while reading)"""
    with tempfile.TemporaryFile(dir=tmpdir) as out, tempfile.TemporaryFile(dir=tmpdir) as err:
        p = subprocess.Popen(a, stdout=out, stderr=err)
        t0 = time.monotonic()
        while p.poll() is None:
            if os.fstat(out.fileno()).st_size > limit:
                p.kill()
                p.wait()
                raise Nothing("%s answered more than %d bytes" % (a[0], limit))
            if timeout is not None and time.monotonic() - t0 > timeout:
                p.kill()
                p.wait()
                raise Nothing("%s did not answer within %d s" % (a[0], timeout))
            time.sleep(0.05)
        if os.fstat(out.fileno()).st_size > limit:
            raise Nothing("%s answered more than %d bytes" % (a[0], limit))
        out.seek(0)
        err.seek(0)
        return subprocess.CompletedProcess(a, p.returncode, out.read(), err.read(limit))


def run_piped(*a, limit, timeout):
    """run a client whose answer is a secret (gh auth token): stdout and stderr come through pipes into memory, never
    a file; past `limit` bytes on either -> ValueError, past `timeout` seconds -> Nothing; the process is then killed"""
    p = subprocess.Popen(a, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    bufs = {p.stdout.fileno(): bytearray(), p.stderr.fileno(): bytearray()}
    sel = selectors.DefaultSelector()
    try:
        for f in (p.stdout, p.stderr):
            sel.register(f, selectors.EVENT_READ)
        t0 = time.monotonic()
        while sel.get_map():
            left = timeout - (time.monotonic() - t0)
            if left <= 0:
                raise Nothing("%s did not answer within %d s" % (a[0], timeout))
            for key, _ev in sel.select(left):
                chunk = os.read(key.fd, 4096)
                if not chunk:
                    sel.unregister(key.fileobj)
                    continue
                bufs[key.fd] += chunk
                if len(bufs[key.fd]) > limit:
                    raise ValueError("%s answered more than %d bytes" % (a[0], limit))
        try:
            p.wait(timeout=max(timeout - (time.monotonic() - t0), 0.1))
        except subprocess.TimeoutExpired:
            raise Nothing("%s did not answer within %d s" % (a[0], timeout)) from None
        out, err = bytes(bufs[p.stdout.fileno()]), bytes(bufs[p.stderr.fileno()])
        return subprocess.CompletedProcess(a, p.returncode, out, err)
    finally:
        sel.close()
        if p.poll() is None:
            p.kill()
            p.wait()
        p.stdout.close()
        p.stderr.close()
        for b in bufs.values():
            b[:] = bytes(len(b))


def errtail(p):
    return p.stderr.decode(errors="replace").strip()[-300:]


def git(d, *a, check=True, timeout=None):
    return run("git", "-C", str(d), *a, check=check, timeout=timeout)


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


class RealClock:
    """the clock pivcard / ksetup wait with (a simulated card brings its own)"""

    @staticmethod
    def monotonic():
        return time.monotonic()

    @staticmethod
    def time():
        return time.time()

    @staticmethod
    def sleep(s):
        time.sleep(s)


def say(line):
    print("release-sign: %s" % line, flush=True)


def harden():
    """#405 B signing host §3.3 step 1: no core file and not dumpable, from the start of a piv / k-setup run (this
    reduces accidents; it is not a boundary against programs of the same user). pivcard repeats it."""
    try:
        resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    except (ValueError, OSError):
        pass
    try:
        ctypes.CDLL(None).prctl(4, 0, 0, 0, 0)       # PR_SET_DUMPABLE = 4
    except (OSError, AttributeError):
        pass                                          # not Linux


def tty_secret(prompt):
    """A secret (PIN, PUK) typed on the controlling terminal, echo off. Never read from stdin (that carries the
    owner's confirmation): no /dev/tty -> OSError, which pivcard / ksetup turn into their `no-tty` refusal."""
    import termios
    fd = os.open("/dev/tty", os.O_RDWR | os.O_NOCTTY)
    buf = bytearray()
    try:
        try:
            old = termios.tcgetattr(fd)
        except termios.error as x:
            raise OSError("/dev/tty is not a terminal (%s)" % x) from None
        new = list(old)
        new[3] &= ~termios.ECHO
        termios.tcsetattr(fd, termios.TCSAFLUSH, new)
        end = False
        try:
            os.write(fd, prompt.encode())
            while True:
                b = os.read(fd, 1)
                if b in (b"", b"\n", b"\r"):
                    end = b != b""
                    break
                if len(buf) < 256:   # a longer line is refused by the caller's format check
                    buf += b
        finally:
            termios.tcsetattr(fd, termios.TCSAFLUSH, old)
            os.write(fd, b"\n")
        if not end:
            raise OSError("no line was typed on /dev/tty")
        return buf.decode("utf-8", "replace")
    finally:
        for i in range(len(buf)):
            buf[i] = 0
        os.close(fd)


class Events:
    """#405 B signing host §3.7: <store>/events.log (0600, append only, one JSON line each: time, version, kind,
    detail; never a PIN). Not sign.log, not sign-records.jsonl (their readers take every line as a signing)."""

    def __init__(self, store, version=lambda: None):
        self.path = pathlib.Path(store) / "events.log"
        self.version = version

    def __call__(self, kind, detail):
        line = json.dumps({"time": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
                           "version": self.version(), "kind": kind, "detail": detail}, sort_keys=True)
        try:
            fd = os.open(str(self.path), os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW, 0o600)
            try:
                os.fchmod(fd, 0o600)
                os.write(fd, (line + "\n").encode())
                os.fsync(fd)
            finally:
                os.close(fd)
        except OSError as x:          # the event is also on the screen; a store problem must not hide it
            say("WARNING the event %s could not be written to %s (%s)" % (kind, self.path, x))
        say("event: %s" % line)


_CONTROL = re.compile(r"[\x00-\x1f\x7f-\x9f]")


def printable(text):
    """text with every C0 / DEL / C1 control character shown as \\xNN: a line read from a file must not drive the
    terminal (escape sequences)"""
    return _CONTROL.sub(lambda m: "\\x%02x" % ord(m.group()), text)


def events_print(store):
    """§3.7: at the start of a piv / k-setup run, print the events.log lines past events.printed, then count them.
    A bad line is printed as it is, its control characters shown as \\xNN (printable()); a bad or too large count
    prints everything again."""
    ev, cnt = pathlib.Path(store) / "events.log", pathlib.Path(store) / "events.printed"
    try:
        fd = os.open(str(ev), os.O_RDONLY | os.O_NOFOLLOW)
    except FileNotFoundError:
        return
    except OSError as x:
        say("WARNING %s cannot be read (%s)" % (ev, x))
        return
    with os.fdopen(fd, "rb") as f:
        lines = f.read().decode("utf-8", "replace").splitlines()
    try:
        n = int(cnt.read_text().strip())
    except (OSError, ValueError):
        n = 0
    if not 0 <= n <= len(lines):
        n = 0
    for line in lines[n:]:
        say("event of an earlier run: %s" % printable(line))
    try:
        write_sync(cnt, b"%d\n" % len(lines))
    except OSError as x:
        say("WARNING %s cannot be written (%s)" % (cnt, x))


class PivSigner:
    """K in the YubiKey's PIV slot 9C, signed through scripts/lib/pivcard.py over PC/SC (#405 B signing host §3.3
    steps 4-10). `card` is a transport given by a test (in-process: main(card=…); the RELEASE_SIGN_CARD seam): then
    the simulated card's clock is used and `pin` may stand in for /dev/tty. Without it the real PC/SC transport is
    opened here, i.e. only after the intent is stored (ORD-3). pub65() never touches the card.
    ⚠️ not run on a real YubiKey yet: the drill on the owner's machine is its first real test."""
    name = "piv"

    def __init__(self, pub65, *, card=None, pin=None, events=None):
        self._pub = pub65
        self._card = card
        self._pin = pin
        self._events = events or (lambda kind, detail: None)

    def pub65(self):
        return self._pub

    def _ask(self, prompt):
        if self._pin is not None:
            return self._pin
        return tty_secret(prompt)

    def sign(self, msg):
        import pivcard   # here, not at the top: --lint-workflows (the firmware CI) has no cryptography
        made = None
        try:
            if self._card is not None:
                t, clock = self._card, getattr(self._card, "clock", None) or RealClock()
            else:
                t = made = pivcard.PcscTransport()
                clock = RealClock()
            # hid_state=lambda: [] — this release (option C, no signing host, no udev rule) does not check the key's
            # keyboard interface; residual until the signing host (#115): the OTP interface is turned off by the
            # documented `ykman config usb --disable OTP` step, not checked by the tool
            return pivcard.sign(t, k_pub65=self._pub, msg=msg, ask_pin=self._ask, hid_state=lambda: [],
                                events=self._events, clock=clock, say=say)
        except pivcard.CardRefused as x:
            raise Refuse("P: %s" % x) from None
        finally:
            if made is not None:
                try:
                    made.close()
                except Exception:  # noqa: BLE001 — releasing the PC/SC context; the card was already RESET
                    pass


# ---- the local store, the lock, the test seams (#405 B) ----

def store_dir(drill):
    return pathlib.Path(os.path.expanduser("~")) / (".batman-release-drill" if drill else ".batman-release")


def fullsync(path):
    """F_FULLFSYNC where the platform has it (macOS: fsync does not reach the medium), else fsync."""
    fd = os.open(str(path), os.O_RDONLY)
    try:
        if hasattr(fcntl, "F_FULLFSYNC"):
            try:
                fcntl.fcntl(fd, fcntl.F_FULLFSYNC)
                return
            except OSError:
                pass
        os.fsync(fd)
    finally:
        os.close(fd)


def write_sync(path, data):
    path = pathlib.Path(path)
    with open(path, "wb") as f:
        f.write(data)
    fullsync(path)


def take_lock(store):
    store.mkdir(mode=0o700, parents=True, exist_ok=True)
    f = open(store / "lock", "a")
    try:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        f.close()
        raise Nothing("another signing is running (%s is locked)" % (store / "lock"))
    return f


def seam_check(signer):
    if signer != "test":
        for v in SEAMS:
            if os.environ.get(v):
                raise Nothing("%s is a test seam; not accepted with --signer %s" % (v, signer))


def fail_at(point):
    """--signer test only (seam_check refuses the variable otherwise): end here as a power cut would."""
    if os.environ.get("RELEASE_SIGN_FAIL_AT") == point:
        sys.stdout.flush()
        sys.stderr.flush()
        os._exit(9)


def trace(var, line):
    p = os.environ.get(var)
    if p:
        with open(p, "a", encoding="utf-8") as f:
            f.write(line + "\n")


def tool_hashes():
    """sha256 of the running tool: release-sign.sh, release-sign.params, every scripts/lib/*.py"""
    out = {"scripts/release-sign.sh": SCRIPTS / "release-sign.sh", "scripts/release-sign.params": SCRIPTS / "release-sign.params"}
    for py in sorted((SCRIPTS / "lib").glob("*.py")):
        out["scripts/lib/" + py.name] = py
    return {k: sha256f(v) if v.is_file() else None for k, v in out.items()}


# ---- context ----

class Ctx:
    def __init__(self, a):
        self.a = a
        self.fw, self.bm, self.art = pathlib.Path(a.fw), pathlib.Path(a.batman), pathlib.Path(a.artifacts)
        self.records = pathlib.Path(a.records)
        self.store = store_dir(a.drill)
        self.branch = "drill" if a.drill else "main"
        self.log = pathlib.Path(a.log).expanduser() if a.log else self.store / "sign.log"
        (self.store / "tmp").mkdir(mode=0o700, parents=True, exist_ok=True)
        self.tmp = pathlib.Path(tempfile.mkdtemp(prefix="release-sign-", dir=str(self.store / "tmp")))
        self.out = pathlib.Path(a.out)
        self.intent_exists = False
        self.card = None       # a simulated card given by an in-process test (main(card=…)); None: real PC/SC
        self.pin_given = None  # the PIN given with it (main(pin=…)); None: /dev/tty
        self.events = Events(self.store, lambda: self.version)
        self.rebuilt = []      # records lines the local log did not have (checked by r1_prev)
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
        """one regular file out of the attested root.squashfs, read in Python (#405 B, no unsquashfs); None when
        absent. Only called after R2-R6 (the bytes are the attested ones)."""
        trace("RELEASE_SIGN_TRACE_READS", "squash " + path)
        try:
            return rsread.squash_read(str(self.art / "root.squashfs"), path)
        except rsread.Refused as x:
            raise Nothing("root.squashfs: %s: %s" % (path, x))


def read_params(p):
    if not p.is_file():
        raise Nothing("params file %s missing" % p)
    out = {"boot-key": {}, "prod": set(), "dev-allowed-root": None, "root": {}, "release-k": None}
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
        elif f[0] == "root" and len(f) == 3 and f[2] in ("prod", "drill") and re.fullmatch(r"[0-9a-f]{64}", f[1]):
            out["root"][f[1]] = f[2]          # #405 B: the image roots the YubiKey may sign under, and their class
        elif f[0] == "release-k" and len(f) == 3 and f[2] == "prod" and re.fullmatch(r"[0-9a-f]{64}", f[1]):
            out["release-k"] = f[1]           # #405 B: the production K (sha256 of its 65 B point)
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


# ---- the records clone (#405 B: the private records repository is the authority) ----

def records_prepare(c):
    """Before any check: no unfinished bundle; the records clone is a clean clone on its branch, equal to (or
    fast-forwarded to) origin after a fetch that only moves forward; the local log is a cache of the records' jsonl."""
    pend = c.store / "pending"
    if pend.is_dir() and any(pend.iterdir()):
        refuse("P1", "an unfinished record bundle is in %s — run release-sign.sh --complete first" % pend)
    r = c.records
    if not (r / ".git").exists():
        refuse("I4", "the records clone %s is not a git clone" % r)
    for n in ("releases", "intents", "sign-records.jsonl"):   # the tool writes through these: never a link
        if (r / n).is_symlink():
            refuse("I4", "the records clone's %s is a symbolic link" % n)
    br = git_out(r, "rev-parse", "--abbrev-ref", "HEAD")
    if br != c.branch:
        refuse("I4", "the records clone is on branch %s, not %s" % (br, c.branch))
    if git_out(r, "status", "--porcelain"):
        refuse("I4", "the records clone has changes that are not committed and pushed — commit and push the records first")
    f = git(r, "fetch", "-q", "origin", check=False, timeout=NET_TIMEOUT)
    if f.returncode:
        raise Nothing("git fetch of the records clone failed: %s" % errtail(f))
    new = git_out(r, "rev-parse", "refs/remotes/origin/" + c.branch)
    lastf = c.store / ("origin-" + c.branch)
    if lastf.is_file():
        last = lastf.read_text().strip()
        if git(r, "cat-file", "-e", last + "^{commit}", check=False).returncode or not is_ancestor(r, last, new):
            refuse("I5", "origin/%s %s is not a descendant of the last fetched %s — history was rewritten" % (c.branch, new[:12], last[:12]))
    head = git_out(r, "rev-parse", "HEAD")
    if head != new:
        if is_ancestor(r, head, new):
            git(r, "merge", "-q", "--ff-only", new)
        elif is_ancestor(r, new, head):
            for cm in git_out(r, "rev-list", "%s..%s" % (new, head)).split():
                files = git_out(r, "diff-tree", "--no-commit-id", "--name-only", "-r", cm).split()
                if not git_out(r, "log", "-1", "--format=%s", cm).startswith("intent ") or \
                        any(not f.startswith("intents/") for f in files):
                    refuse("I4", "the records clone has local commits that are not this tool's intents — push or reset them")
            ps = git(r, "push", "-q", "origin", "HEAD:" + c.branch, check=False, timeout=NET_TIMEOUT)
            if ps.returncode:
                refuse("I3", "the stored intent commit could not be pushed; not signed: %s" % errtail(ps))
            git(r, "fetch", "-q", "origin", timeout=NET_TIMEOUT)
            new = git_out(r, "rev-parse", "refs/remotes/origin/" + c.branch)
        else:
            refuse("I4", "the records clone and origin/%s have diverged" % c.branch)
    lastf.write_text(new + "\n")
    # the local signing log is a cache of the records' jsonl (#405 B F-b)
    jf = r / "sign-records.jsonl"
    jl = [l for l in (jf.read_text().splitlines() if jf.is_file() else []) if l.strip()]
    lg = [l for l in (c.log.read_text().splitlines() if c.log.is_file() else []) if l.strip()]
    if lg != jl:
        if lg == jl[:len(lg)]:
            c.rebuilt = [json.loads(l) for l in jl[len(lg):]]
            c.rebuilt_before = json.loads(lg[-1]) if lg else None
            c.log.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            write_sync(c.log, "".join(l + "\n" for l in jl).encode())
            print("release-sign: the local signing log was behind the records (%d of %d lines): rebuilt from the records"
                  % (len(lg), len(jl)))
        elif jl == lg[:len(jl)]:
            refuse("I4", "the records' sign-records.jsonl is behind the local signing log — push the records")
        else:
            refuse("R1", "the local signing log and the records' sign-records.jsonl differ")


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
    if c.a.first_start and (c.records / "releases").is_dir() and any((c.records / "releases").iterdir()):
        refuse("R1", "--first-start given but the records already hold releases/")
    if git(c.fw, "cat-file", "-e", c.start + "^{commit}", check=False).returncode != 0:
        refuse("R1", "the start %s is not in the firmware clone" % c.start[:12])
    if not is_ancestor(c.fw, c.start, c.C):
        refuse("R1", "the start %s is not an ancestor of %s — history was rewritten" % (c.start[:12], c.C[:12]))


# ---- R1 (#405 B): a previous signing is one the owner's keys made ----

def r1_prev(c):
    """The previous S, and every records line the local log did not have, must verify under a root the signer may
    sign under (piv: a params root of this class; test: T) — the records' own release-root.pub proves nothing, as
    anyone who can write the records could write it. Versions of the added lines rise strictly."""
    t = git(c.bm, "show", "%s:tests/keys/T.pub" % c.pin, check=False)
    t65 = bytes.fromhex(t.stdout.decode().strip()) if t.returncode == 0 else None
    want = "drill" if c.a.drill else "prod"
    lines = list(c.rebuilt)
    if c.prev is not None and c.prev not in lines:
        lines.append(c.prev)
    before = getattr(c, "rebuilt_before", None)
    for e in lines:
        v = e.get("version") if isinstance(e, dict) else None
        m0 = REL_VER.match(v or "")
        if not m0 or "/" in v or "\n" in v:
            refuse("R1", "a records line names no release version: %r" % (v,))
        rd = c.records / "releases" / v
        if rd.is_symlink() or not (rd / "manifest.cbor").is_file():
            refuse("R1", "the records hold no manifest for %s" % v)
        try:
            root = bytes.fromhex((rd / "release-root.pub").read_text().strip())
        except (OSError, ValueError):
            refuse("R1", "%s: no readable release-root.pub" % v)
        ok = root == t65 if c.a.signer == "test" else c.params["root"].get(hashlib.sha256(root).hexdigest()) == want
        if not ok:
            refuse("R1", "the records' signing of %s is under a root this signer does not sign under (%s…): not one of "
                   "the owner's signings" % (v, hashlib.sha256(root).hexdigest()[:16]))
        try:
            _e, sv = open_manifest((rd / "manifest.cbor").read_bytes(), root)
        except Exception as x:  # noqa: BLE001
            refuse("R1", "the records' S of %s does not verify: %s" % (v, x))
        m = REL_VER.match(sv.get(1, ""))
        if not m or sv[1] != v or m.group(6) != str(e.get("fw", ""))[:7] or m.group(5) != str(e.get("feed", ""))[:7]:
            refuse("R1", "the records' S of %s does not match its line" % v)
        if e in c.rebuilt:
            if before is not None and not rel_tuple(v) > rel_tuple(before["version"]):
                refuse("R1", "the records add %s after %s: versions do not rise" % (v, before["version"]))
            before = e


# ---- TK (#405 B signing host §3.9): gh's token sees no private repository ----

def tk_check(tmpdir=None):
    """Before gh first handles anything untrusted: `gh auth token` is a fine-grained token (github_pat_) and
    `gh api user/repos?visibility=private&per_page=1` answers an empty JSON list. A token that cannot be read, a
    wrong prefix, an answer that is not an empty list, or gh failing for another reason -> REFUSE TK; the network,
    a time-out or an expired token (401) -> NOTHING. The token stays in memory: never printed or written (it is read
    from a pipe, run_piped, not through run_capped's temp file)."""
    try:
        p = run_piped("gh", "auth", "token", limit=4096, timeout=NET_TIMEOUT)
    except ValueError as x:
        refuse("TK", "gh auth token: %s" % x)
    tok = p.stdout.decode("utf-8", "replace").strip()

    def scrub(text):
        return text.replace(tok, "<token>") if tok else text
    try:
        if p.returncode != 0:
            refuse("TK", "gh gives no token (gh auth token rc %d: %s): log gh in with a fine-grained token limited to "
                         "public repositories" % (p.returncode, scrub(errtail(p))))
        if not tok.startswith("github_pat_") or any(ch.isspace() for ch in tok):
            refuse("TK", "gh's token is not a fine-grained personal access token (github_pat_…): use one limited to "
                         "public repositories")
        q = run_capped("gh", "api", "user/repos?visibility=private&per_page=1", limit=1 << 20, timeout=NET_TIMEOUT,
                       tmpdir=tmpdir)
        if q.returncode != 0:
            err = scrub(errtail(q))
            if any(w in err.lower() for w in NET_ERRORS):
                raise Nothing("TK: gh could not ask GitHub what the token sees (rc %d): %s" % (q.returncode, err))
            refuse("TK", "gh api user/repos failed (rc %d): %s" % (q.returncode, err))
        try:
            got = json.loads(q.stdout)
        except ValueError:
            refuse("TK", "gh api user/repos did not answer JSON")
        if not isinstance(got, list):
            refuse("TK", "gh api user/repos did not answer a JSON list")
        if got:
            refuse("TK", "gh's token sees a private repository: give gh a fine-grained token limited to public "
                         "repositories (Account permissions: none)")
    finally:
        tok = None


def tk(c):
    if c.a.signer == "test":     # --signer test never runs TK (§3.3a)
        return
    tk_check(str(c.tmp))


# ---- R2-R6: one attestation per file carries every field ----

def _cert(a):
    return a["verificationResult"]["signature"]["certificate"]


# #405 A PR③: the predicates take what they compare with (w: digest, wf, run) and the file's sha256, so the firmware
# files (R2-R6) and the OTS set's files (R11-OTS steps 2, 7) are judged by the same code
ATT_PREDS = {
    "R2": lambda w, a, sha: _cert(a).get("sourceRepositoryDigest") == w["digest"],
    "R3": lambda w, a, sha: (_cert(a).get("sourceRepositoryRef") == "refs/heads/main"
                             and _cert(a).get("buildConfigURI") == w["wf"] and _cert(a).get("buildSignerURI") == w["wf"]
                             and _cert(a).get("buildTrigger") == "workflow_dispatch"),
    "R4": lambda w, a, sha: _cert(a).get("runnerEnvironment") == "github-hosted",
    "R5": lambda w, a, sha: _cert(a).get("runInvocationURI") == w["run"],
    "R6": lambda w, a, sha: any(s.get("digest", {}).get("sha256") == sha
                                for s in a["verificationResult"]["statement"].get("subject", [])),
}


def att_want(repo, wf_path, digest, run, attempt):
    return {"digest": digest, "wf": "https://github.com/%s/%s@refs/heads/main" % (repo, wf_path),
            "run": "https://github.com/%s/actions/runs/%s/attempts/%s" % (repo, run, attempt)}


def r2_r6_attestations(c):
    for f in FILES:
        p = run_capped("gh", "attestation", "verify", str(c.art / f), "--repo", FW_REPO, "--source-digest", c.C,
                       "--source-ref", "refs/heads/main", "--signer-workflow", "%s/%s" % (FW_REPO, RELEASE_WF),
                       "--deny-self-hosted-runners", "--format", "json", timeout=NET_TIMEOUT, tmpdir=str(c.tmp))
        if p.returncode != 0:
            if "no attestations found" in p.stderr.decode(errors="replace").lower():
                refuse("R2", "gh finds no attestation for %s: %s" % (f, errtail(p)))
            # anything else (a revoked token, the service down) says nothing about the file: nothing to check
            raise Nothing("gh attestation verify %s failed (rc %d): %s" % (f, p.returncode, errtail(p)))
        try:
            atts = json.loads(p.stdout)
        except ValueError:
            raise Nothing("gh returned no JSON for %s" % f)
        if not isinstance(atts, list) or not atts:
            refuse("R2", "no attestation for %s" % f)
        good, fails = [], []
        w = att_want(FW_REPO, RELEASE_WF, c.C, c.a.run, c.a.attempt)
        for a in atts:
            bad = [row for row, ok in ATT_PREDS.items() if not ok(w, a, c.sha[f])]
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


# ---- R0 (#405 B): the running tool is the pinned one ----

def tool_pin_check(bm, pin):
    """R0's comparison: release-sign.sh, release-sign.params and every scripts/lib/*.py (by glob, both sides) of the
    running tool equal the files of the Batman commit `pin`. -> the hashes."""
    pinned = [l for l in git_out(bm, "ls-tree", "--name-only", pin, "scripts/lib/").splitlines() if l.endswith(".py")]
    want = sorted(pinned + ["scripts/release-sign.params", "scripts/release-sign.sh"])
    have = tool_hashes()
    if sorted(have) != want:
        refuse("R0", "the running tool's files %s are not the pinned %s" % (sorted(set(have) ^ set(want)), pin[:12]))
    for name, h in sorted(have.items()):
        p = git(bm, "show", "%s:%s" % (pin, name), check=False)
        if p.returncode or hashlib.sha256(p.stdout).hexdigest() != h:
            refuse("R0", "the running %s is not the one in the pinned Batman %s" % (name, pin[:12]))
    return have


def r0_tool(c):
    if c.a.signer != "test" and (c.a.params or c.a.log):
        refuse("R0", "%s is not accepted with --signer %s" % ("--params" if c.a.params else "--log", c.a.signer))
    c.tool = tool_pin_check(c.bm, c.pin)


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
    if c.a.signer != "test":       # #405 B: the YubiKey signs only under a listed prod or drill root, never T
        t = git(c.bm, "show", "%s:tests/keys/T.pub" % c.pin, check=False)
        cls = c.params["root"].get(root_fpr)
        if (t.returncode == 0 and bytes.fromhex(t.stdout.decode().strip()) == c.root65) or cls is None:
            refuse("R12", "the image root %s… is the test root or not listed in the params: the YubiKey does not sign it" % root_fpr[:16])
        if (cls == "drill") != bool(c.a.drill):
            refuse("R12", "the image root is a %s root but --drill was %sgiven" % (cls, "not " if cls == "drill" else ""))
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
    tree = c.tmp / "boot-tree"          # #405 B: the gate reads these, not mtools (firmware --tree)
    tree.mkdir()
    img = str(c.art / "boot.img")
    trace("RELEASE_SIGN_TRACE_READS", "fat list")
    try:
        (tree / "files.txt").write_text("".join(l + "\n" for l in rsread.fat_list(img)))
        for n in ("cmdline-a.txt", "cmdline-b.txt", "config.txt"):
            trace("RELEASE_SIGN_TRACE_READS", "fat " + n)
            b = rsread.fat_read(img, n)
            if b is not None:
                (tree / n).write_bytes(b)
    except rsread.Refused as x:
        refuse("R11", "boot.img: %s" % x)
    trace("RELEASE_SIGN_TRACE_GATES", "boot")
    p = run("sh", str(gate), "--img", img, "--sig", str(c.art / "boot.sig"), "--pubkey", c.boot_pub,
            "--layout", str(layout), "--kconfig", str(c.art / "kernel.config"), "--tree", str(tree), check=False)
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
    rt = c.tmp / "kg-rootfs"           # #405 B: only the paths the gate reads, as regular files (no unsquashfs -d)
    for path in ("etc/batman-build", "usr/share/batman/release-root.pub", "usr/share/batman/release-min-serial",
                 "usr/share/batman/lab-authorized-keys"):
        trace("RELEASE_SIGN_TRACE_READS", "squash " + path)
        try:
            b = rsread.squash_read(str(c.art / "root.squashfs"), path)
        except rsread.Refused as x:
            refuse("R11", "root.squashfs: %s: %s" % (path, x))
        if b is not None:
            (rt / path).parent.mkdir(parents=True, exist_ok=True)
            (rt / path).write_bytes(b)
    rt.mkdir(exist_ok=True)
    trace("RELEASE_SIGN_TRACE_GATES", "key")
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
        todo += [u[2:] for u in USES.findall(_code(text)) if u.startswith("./")]
        bad += lint_generic(wf, text)
    return bad


def lint_generic(wf, text):
    """#405 A PR③: the rules every signed workflow keeps (the release path and an OTS set's build): actions pinned to
    a 40-hex commit (local ./ calls are followed by the caller), no unguarded cache, no continue-on-error, no fetch by
    URL. Returns findings."""
    bad = []
    code = _code(text)
    for u in USES.findall(code):
        if not u.startswith("./") and not re.fullmatch(r"[\w.-]+/[\w./-]+@[0-9a-f]{40}", u):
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


# ---- R11-OTS (#405 A group PR③, design 405-card-ots-design-v8.md §4.5): the OTS image set ----

OTS_REPO = "winson3QQ/Batman"
OTS_WF = ".github/workflows/ots-images.yml"
OTS_INPUTS_FLOOR = ("deploy/ots/image", ".github/workflows/ots-images.yml", "scripts/ci/ots-build")
OTS_GOLD = "usr/share/batman/payload-golden/opentakserver/ots.manifest"
OTS_IMAGES = "usr/share/batman/payload-images/opentakserver/images."
OTS_DOCKERD = "usr/lib/opkg/info/dockerd.control"
OTS_SBOM_MAX = 64 << 20
OTS_ATTR_OK = {"text", "diff", "merge", "binary"}    # plus eol: lf (step 4a, allow list)


def ots_refuse(step, msg):
    refuse("R11", "OTS step %s: %s" % (step, msg))


def git_blob(c, repo, commit, path, limit, step):
    """a file of a commit, size-checked with cat-file -s before it is read (design §4.5 'files read from git have a
    limit'); None when the commit has no such file"""
    sz = git(repo, "cat-file", "-s", "%s:%s" % (commit, path), check=False)
    if sz.returncode:
        return None
    n = int(sz.stdout.decode().strip() or "0")
    if n > limit:
        ots_refuse(step, "%s at %s is %d bytes, larger than %d" % (path, commit[:12], n, limit))
    return git(repo, "show", "%s:%s" % (commit, path)).stdout


def ots_att(c, name, data, src, step):
    """one OTS file: gh attestation verify against Batman's ots-images.yml run of images.source, every predicate"""
    d = c.tmp / "ots-att"
    d.mkdir(exist_ok=True)
    p = d / name
    p.write_bytes(data)
    p = run_capped("gh", "attestation", "verify", str(p), "--repo", OTS_REPO, "--source-digest", src["commit"],
                   "--source-ref", "refs/heads/main", "--signer-workflow", "%s/%s" % (OTS_REPO, OTS_WF),
                   "--deny-self-hosted-runners", "--format", "json", timeout=NET_TIMEOUT, tmpdir=str(c.tmp))
    if p.returncode != 0:
        if "no attestations found" in p.stderr.decode(errors="replace").lower():
            ots_refuse(step, "gh finds no attestation for %s: %s" % (name, errtail(p)))
        raise Nothing("gh attestation verify %s failed (rc %d): %s" % (name, p.returncode, errtail(p)))
    try:
        atts = json.loads(p.stdout)
    except ValueError:
        raise Nothing("gh returned no JSON for %s" % name)
    if not isinstance(atts, list) or not atts:
        ots_refuse(step, "no attestation for %s" % name)
    w = att_want(OTS_REPO, OTS_WF, src["commit"], src["run"], src["attempt"])
    sha = hashlib.sha256(data).hexdigest()
    fails = []
    for a in atts:
        bad = [row for row, ok in ATT_PREDS.items() if not ok(w, a, sha)]
        if not bad:
            return a
        fails.append(",".join(bad))
    ots_refuse(step, "no single attestation of %s from %s run %s/%s at %s satisfies every predicate (each fails: %s)"
               % (name, OTS_WF, src["run"], src["attempt"], src["commit"][:12], "; ".join(fails)))


def ots_whole(e):
    """a log line's set identity: the four list-file hashes and the source commit"""
    sh = e.get("sha256") or {}
    return tuple(sh.get("ots-images." + f) for f in ots_check.LISTS) + (e.get("ots_source_commit"),)


def ots_first(log, name):
    for e in log:
        if e.get("ots_set", "none") == name:
            return e
    return None


def ots_tag_in(images):
    t = [i for i in images if i.startswith("batman/ots:")]
    return t[0] if len(t) == 1 else None


def r11_ots(c):
    c.ots = {"ots_set": "none", "ots_source_commit": None,
             "allow_ots_image_change": bool(c.a.allow_ots_image_change),
             "allow_ots_set_downgrade": bool(c.a.allow_ots_set_downgrade)}
    c.ots_files, c.ots_sha, c.ots_atts, c.ots_r1 = {}, {}, {}, []
    man = c.rootfs_cat(OTS_GOLD)
    if man is None:
        return                                   # no OTS in this firmware: nothing to bind, nothing to record
    c.ots_files["ots.manifest"] = man
    c.ots_sha["ots.manifest"] = hashlib.sha256(man).hexdigest()
    images = ots_check.manifest_images(man.decode("utf-8", errors="replace"))
    log = read_jsonl(c.log) or []
    # one set, one source commit, everywhere in the log (the R1 rule; step 4 / 9 keep it so)
    srcs = {}
    for e in log:
        if e.get("ots_set", "none") != "none":
            srcs.setdefault(e["ots_set"], set()).add(e.get("ots_source_commit"))
    for name, cs in sorted(srcs.items()):
        if len(cs) > 1:
            refuse("R1", "the signing log records set %s with %d different ots_source_commit" % (name, len(cs)))
    # (A) step 10: the IMAGE set against the last version
    downgrade = False
    if c.prev is not None:
        pv = c.prev["version"]
        ph = (c.prev.get("sha256") or {}).get("ots.manifest")
        if ph:
            pf = c.records / "releases" / pv / "ots.manifest"
            if pf.is_symlink() or not pf.is_file():
                ots_refuse(10, "the log has %s's ots.manifest hash but releases/%s/ots.manifest is missing" % (pv, pv))
            pm = pf.read_bytes()
            if hashlib.sha256(pm).hexdigest() != ph:
                ots_refuse(10, "releases/%s/ots.manifest does not match the signing log's hash" % pv)
        else:                                    # signed before the record kept it: the previous feed's copy
            pm = git_blob(c, c.bm, c.prev["feed"], "deploy/ots/ots.manifest", ots_check.MAX, 10) or b""
        pimages = ots_check.manifest_images(pm.decode("utf-8", errors="replace"))
        if images != pimages:
            kn, kp = ots_check.set_k(ots_tag_in(images)), ots_check.set_k(ots_tag_in(pimages))
            if kn and kp and kn < kp:
                downgrade = True
                if not c.a.allow_ots_set_downgrade:
                    ots_refuse(10, "downgrade to an older image set (%s after %s): nodes in the field would go back; "
                               "--allow-ots-set-downgrade if this is meant" % (ots_tag_in(images), ots_tag_in(pimages)))
            elif not c.a.allow_ots_image_change:
                what = ("back to the old WSL-built images" if images == ots_check.LEGACY_OTS_IMAGES
                        else "the IMAGE set differs from %s's" % pv)
                ots_refuse(10, "%s ([%s] after [%s]): nodes healthy in the field would go back on OTA to this version; "
                           "a new set = new cards; --allow-ots-image-change if this is meant"
                           % (what, " ".join(images), " ".join(pimages)))
    # (A) step 11: the build-time consistency, again
    lists = {f: c.rootfs_cat(OTS_IMAGES + f) for f in ots_check.LISTS}
    try:
        src = ots_check.check(man, lists)
    except ots_check.Inconsistent as x:
        ots_refuse(11, "the firmware's ots.manifest and images.* disagree: %s: %s" % (x.word, x.detail))
    if not src:
        return                                   # the legacy set: no list files to bind
    name, X = src["set"], src["commit"]
    for f in ots_check.LISTS:
        c.ots_files["ots-images." + f] = lists[f]
        c.ots_sha["ots-images." + f] = hashlib.sha256(lists[f]).hexdigest()
    # (B) steps 1-2: each list file attested by ots-images.yml at X, run/attempt of images.source
    for f in ots_check.LISTS:
        c.ots_atts["images." + f] = ots_att(c, "images." + f, lists[f], src, 2)
    # step 3: X on Batman main and an ancestor of the pin
    if git(c.bm, "cat-file", "-e", X + "^{commit}", check=False).returncode:
        ots_refuse(3, "the set's commit %s is not in the Batman clone" % X[:12])
    if not is_ancestor(c.bm, X, "refs/remotes/origin/main") or not is_ancestor(c.bm, X, c.pin):
        ots_refuse(3, "the set's commit %s is not on Batman origin/main before the pin %s" % (X[:12], c.pin[:12]))
    # step 4: the inputs did not change since X — or this is the last version's set (S'), or a known downgrade
    whole = tuple(c.ots_sha["ots-images." + f] for f in ots_check.LISTS) + (X,)
    same = git(c.bm, "--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--quiet", X, c.pin, "--",
               *OTS_INPUTS_FLOOR, check=False).returncode == 0
    sprime = (c.prev is not None and c.prev.get("ots_set", "none") == name and ots_whole(c.prev) == whole)
    if not same and not sprime:
        if c.prev is not None and c.prev.get("ots_set", "none") == name:
            ots_refuse(4, "the last version carried set %s from another build (list files or source commit differ)" % name)
        first = ots_first(log, name)
        if first is not None and ots_whole(first) == whole:
            downgrade = True
            if not c.a.allow_ots_set_downgrade:
                ots_refuse(4, "set %s was first signed in %s and later versions carried another set: a downgrade; "
                           "--allow-ots-set-downgrade if this is meant" % (name, first["version"]))
        elif first is not None:
            ots_refuse(4, "set %s was signed in %s from another build" % (name, first["version"]))
        else:
            ots_refuse(4, "the image set %s is older than its inputs: the floor changed in %s..%s and this set was never "
                       "signed. Bump deploy/ots/image/set and rebuild — or revert the PR② that bound it and wait for "
                       "the next set" % (name, X[:12], c.pin[:12]))
    # step 4a: the floor at X is plain files, with no attribute that could change their bytes
    ls = git_out(c.bm, "ls-tree", "-r", X, "--", *OTS_INPUTS_FLOOR).splitlines()
    for top in OTS_INPUTS_FLOOR:
        if not any(l.split("\t", 1)[1] == top or l.split("\t", 1)[1].startswith(top + "/") for l in ls):
            ots_refuse("4a", "%s lists nothing at %s (a link where a directory should be?)" % (top, X[:12]))
    for l in ls:
        mode, path = l.split(" ", 1)[0], l.split("\t", 1)[1]
        if mode not in ("100644", "100755"):
            ots_refuse("4a", "%s has mode %s at %s (links and submodules are refused)" % (path, mode, X[:12]))
    bare = c.tmp / "attr.git"                     # no info/attributes of the owner's clone, no system / global file
    git(c.tmp, "init", "-q", "--bare", str(bare))
    (bare / "objects" / "info" / "alternates").write_text(str((c.bm / ".git" / "objects").resolve()) + "\n")
    paths = [l.split("\t", 1)[1] for l in ls]
    at = run("git", "--git-dir", str(bare), "-c", "core.attributesFile=/dev/null", "check-attr", "-a",
             "--source=" + X, "--", *paths, env=dict(os.environ, GIT_ATTR_NOSYSTEM="1"), check=False)
    if at.returncode:
        raise Nothing("git check-attr --source failed (git >= 2.40 needed): %s" % errtail(at))
    for line in at.stdout.decode(errors="replace").splitlines():
        parts = line.rsplit(": ", 2)
        if len(parts) != 3:
            continue
        _p, attr, val = parts
        if attr in OTS_ATTR_OK or (attr == "eol" and val == "lf"):
            continue
        ots_refuse("4a", "%s has the git attribute %s: %s at %s" % (_p, attr, val, X[:12]))
    # step 5: the lint, on X's files (not again for S': it was linted when first signed)
    if not sprime:
        wf = git_blob(c, c.bm, X, OTS_WF, 256 << 10, 5)
        df = git_blob(c, c.bm, X, "deploy/ots/image/Dockerfile", 256 << 10, 5)
        if wf is None or df is None:
            ots_refuse(5, "%s or deploy/ots/image/Dockerfile is missing at %s" % (OTS_WF, X[:12]))
        bad = lint_generic(OTS_WF, wf.decode("utf-8", errors="replace"))
        try:
            doc = ots_lint.parse_yaml(wf.decode("utf-8", errors="replace"))
            bad += ["%s: %s" % b for b in ots_lint.lint_workflow(doc, set(ots_lint.OTS_ACTIONS))]
        except ots_lint.YamlError as x:
            bad.append("yaml: %s" % x)
        bad += ["%s: %s" % b for b in ots_lint.lint_dockerfile(df.decode("utf-8", errors="replace"))]
        sd = c.tmp / "ots-build"
        sd.mkdir()
        for l in ls:
            path = l.split("\t", 1)[1]
            if path.startswith("scripts/ci/ots-build/"):
                rel = path[len("scripts/ci/ots-build/"):]
                if "/" in rel:       # the lint reads one directory: a subdirectory would go unread (review 2026-12-21)
                    bad.append("source: scripts/ci/ots-build/%s is in a subdirectory (only files of the directory)" % rel)
                    continue
                (sd / rel).write_bytes(git_blob(c, c.bm, X, path, 256 << 10, 5))
        bad += ["%s: %s" % b for b in ots_lint.lint_scripts(str(sd))]
        if bad:
            ots_refuse(5, "the set's build at %s breaks the lint: %s" % (X[:12], "; ".join(bad)))
    # step 6: one dockerd: tools.lock at X = engine= = the rootfs's dockerd.control
    lock = git_blob(c, c.bm, X, "deploy/ots/image/tools.lock", 64 << 10, 6)
    lv = re.findall(r"^dockerd ([0-9.]+) ", (lock or b"").decode("utf-8", errors="replace"), re.M)
    ctl = c.rootfs_cat(OTS_DOCKERD)
    cv = re.findall(r"^Version: ([0-9.]+)(?:-r[0-9]+)?\s*$", (ctl or b"").decode("utf-8", errors="replace"), re.M)
    if len(lv) != 1 or len(cv) != 1 or not (lv[0] == src["engine"] == cv[0]):
        ots_refuse(6, "dockerd versions disagree: tools.lock at %s %s, images.source engine=%s, rootfs dockerd.control %s"
                   % (X[:12], lv or "unreadable", src["engine"], cv or "unreadable"))
    # step 7: the records' ots/<set>/: the same list bytes, every SBOM attested, SBOMs one-to-one with the tars
    od = c.records / "ots" / name
    if od.is_symlink() or not od.is_dir():
        ots_refuse(7, "the records hold no ots/%s/" % name)
    for f in ("sha256", "tags"):
        q = od / ("images." + f)
        if q.is_symlink() or not q.is_file() or q.read_bytes() != lists[f]:
            ots_refuse(7, "records ots/%s/images.%s is missing or not the firmware's bytes" % (name, f))
    pairs = []
    for q in sorted(od.glob("sbom-*.cdx.json")):
        if q.is_symlink() or not q.is_file() or q.stat().st_size > OTS_SBOM_MAX:
            ots_refuse(7, "records ots/%s/%s is not a regular file within %d bytes" % (name, q.name, OTS_SBOM_MAX))
        data = q.read_bytes()
        c.ots_atts[q.name] = ots_att(c, q.name, data, src, 7)
        try:
            meta = json.loads(data)["metadata"]
            tar = meta["component"]["name"]
            ts = [p["value"] for p in meta.get("properties", []) if p.get("name") == "batman:tar-sha256"]
        except (ValueError, KeyError, TypeError):
            ots_refuse(7, "records ots/%s/%s is not an SBOM of one tar" % (name, q.name))
        pairs.append((tar, ts[0] if len(ts) == 1 else None))
        c.ots_sha["ots/%s/%s" % (name, q.name)] = hashlib.sha256(data).hexdigest()
    if len(pairs) != len(src["tars"]) or set(pairs) != set(src["tars"].items()):
        ots_refuse(7, "the SBOMs in ots/%s/ name %s, images.sha256 lists %s" % (name, sorted(pairs), sorted(src["tars"].items())))
    # step 8: the attested tags are the firmware's IMAGE set (step 11 compared the same bytes before they were proven)
    if images != src["tags"]:
        ots_refuse(8, "the attested images.tags is not the firmware's IMAGE set")
    # step 9: one name, one set — every signing of this name in the owner's log carried the same whole set
    for e in log:
        if e.get("ots_set", "none") == name and ots_whole(e) != whole:
            ots_refuse(9, "%s carried set %s with other list files or another source commit" % (e.get("version"), name))
    c.ots.update({"ots_set": name, "ots_source_commit": X})
    # R1: the OTS inputs, three sections
    fmt = "--format=%h %ad %s"
    last = None
    for e in reversed(log):
        if e.get("ots_set", "none") != "none":
            last = e
            break
    start = ots_first(log, last["ots_set"]).get("ots_source_commit") if last else None
    if sprime:
        c.ots_r1.append("  OTS inputs: same set as the last version, see %s" % c.prev["version"])
    elif start and is_ancestor(c.bm, start, X):
        s1 = git_out(c.bm, "--literal-pathspecs", "log", "--full-history", fmt, "--date=short", "%s..%s" % (start, X),
                     "--", *OTS_INPUTS_FLOOR).splitlines()
        c.ots_r1.append("  OTS inputs %s..%s: %d commits" % (start[:12], X[:12], len(s1)))
        c.ots_r1 += ["    " + l for l in s1]
    else:
        s1 = git_out(c.bm, "--literal-pathspecs", "log", "--full-history", fmt, "--date=short", X, "--",
                     *OTS_INPUTS_FLOOR).splitlines()
        c.ots_r1.append("  OTS inputs (full history): %d commits" % len(s1))
        c.ots_r1 += ["    " + l for l in s1]
    s2 = git_out(c.bm, "--literal-pathspecs", "log", "--full-history", fmt, "--date=short", "%s..%s" % (X, c.pin), "--",
                 *OTS_INPUTS_FLOOR).splitlines()
    c.ots_r1.append("  OTS inputs %s..%s%s: %d commits" % (X[:12], c.pin[:12],
                                                          " (for the next set, not in this version)" if sprime else "",
                                                          len(s2)))
    c.ots_r1 += ["    " + l for l in s2]
    ps = (git_blob(c, c.bm, c.pin, "deploy/ots/image/set", 4096, "R1") or b"").decode(errors="replace").strip()
    kp, kn = ots_check.set_k(ps), ots_check.set_k(name)
    if downgrade:
        c.ots_r1.append("  OTS set %s: downgrade" % name)
    elif sprime and kp and kn and kp > kn:
        c.ots_r1.append("  OTS set %s, the pin's set %s: next set in preparation" % (name, ps))
    elif not same and ps == name:
        c.ots_r1.append("  OTS set %s: the floor changed after it but the pin's set was not bumped: set not bumped" % name)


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
    for line in getattr(c, "ots_r1", []):     # #405 A PR③: the OTS image set's inputs, three sections
        print(line)
    print("  boot key %s; image root %s…" % (c.boot_key, hashlib.sha256(c.root65).hexdigest()[:16]))
    print("Type `sign %s` to sign, anything else to stop:" % c.version, flush=True)
    line = sys.stdin.readline().strip()
    if line != "sign " + c.version:
        refuse("R1", "not confirmed")


def pre_sign(c):
    """#405 B: everything that can refuse before the owner confirms and before an intent is stored: E (R16), the
    signer and the root class (R12), the payload digest, the remote intent of this version (I1/I2), R10 again."""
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
    root_fpr = hashlib.sha256(c.root65).hexdigest()
    k_fpr = hashlib.sha256(e[1]).hexdigest() if isinstance(e.get(1), bytes) else None
    if c.a.signer == "test":
        if c.root65 != t65:
            refuse("R12", "--signer test signs only for an image that trusts the public test root T")
        seam = seam_card(c)
        c.signer = TestSigner() if seam is None else PivSigner(e[1], card=seam[0], pin=seam[1], events=c.events)
    else:
        cls = c.params["root"].get(root_fpr)
        if c.root65 == t65 or cls is None:
            refuse("R12", "the image root %s… is the test root or not listed in the params: the YubiKey does not sign it" % root_fpr[:16])
        prodk = c.params["release-k"]
        if cls == "drill":
            if not c.a.drill:
                refuse("R12", "the image root is a drill root: sign it with --drill")
            if "prod" in c.params["root"].values():
                refuse("R12", "the params list a production root: drill signing is over")
            if prodk and k_fpr == prodk:
                refuse("R12", "E endorses the production K under a drill root")
        else:
            if c.a.drill:
                refuse("R12", "--drill given but the image root is a production root")
            if not prodk or k_fpr != prodk:
                refuse("R12", "E does not endorse the production K listed in the params")
        c.signer = PivSigner(e[1], card=c.card, pin=c.pin_given, events=c.events)
    if c.signer.pub65() != e[1]:
        refuse("R12", "the signer's key is not the K that E endorses")
    c.e_raw = e_raw
    c.fields = {1: c.version, 2: BOARD, 3: os.path.getsize(c.art / "payload.tar.gz"),
                4: hashlib.sha256(c.sums_bytes).digest(), 8: [K8], 9: c.boot_total}
    c.payload = cb(c.fields)
    c.digest = hashlib.sha256(c.payload).hexdigest()
    if c.a.first_start and (c.records / "intents").is_dir() and \
            any(p.name != c.version for p in (c.records / "intents").iterdir()):
        refuse("R1", "--first-start given but the records hold intents of other versions")
    if (c.store / "quarantine" / c.version).exists():
        refuse("I1", "%s was quarantined (its bundle could not be completed): it is never signed again" % c.version)
    if (c.records / "releases" / c.version).exists() or (c.out / c.version).exists():
        refuse("R10", "%s already has a record or an output" % c.version)
    c.intent_exists = intent_check(c)


def seam_card(c):
    """RELEASE_SIGN_CARD=<descriptor.json> (--signer test only; seam_check and the wrapper refuse it otherwise):
    {"card": {state, knobs, save}, "pin": "…"} -> (a simulated card, the PIN), or None without the seam. The
    simulated card is tests/405/pivsim.py of the --batman clone, loaded by file path (never from sys.path, never
    under the name pivsim); nothing of it is in the tool R0 pins."""
    p = os.environ.get("RELEASE_SIGN_CARD")
    if not p:
        return None
    try:
        with open(p, encoding="utf-8") as f:
            d = json.load(f)
    except (OSError, ValueError) as x:
        raise Nothing("RELEASE_SIGN_CARD %s cannot be read: %s" % (p, x))
    if not isinstance(d, dict) or not isinstance(d.get("card"), dict) or set(d) - {"card", "pin"}:
        raise Nothing("RELEASE_SIGN_CARD %s: want {\"card\": {…}, \"pin\": …} (this release has no host part)" % p)
    sim = c.bm / PIVSIM_IN_CLONE
    if not sim.is_file():
        raise Nothing("RELEASE_SIGN_CARD: the --batman clone %s has no %s (the simulated card pivsim is loaded only "
                      "from there)" % (c.bm, PIVSIM_IN_CLONE))
    spec = importlib.util.spec_from_file_location("release_sign_seam_card", str(sim))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.from_descriptor(d["card"]), d.get("pin")


def intent_first(c, path):
    """the blob intents/<v> had the first time it appeared on origin/<branch>, merges included (#405 B F-a)"""
    out = git_out(c.records, "log", "--reverse", "--full-history", "-m", "--raw", "--no-abbrev", "--format=C %H",
                  "refs/remotes/origin/" + c.branch, "--", path)
    for line in out.splitlines():
        if line.startswith(":"):
            new = line.split()[3]
            if set(new) != {"0"}:
                return new
    return None


def intent_check(c):
    path = "intents/" + c.version
    first = intent_first(c, path)
    if first is None:
        return False
    cur = git(c.records, "rev-parse", "refs/remotes/origin/%s:%s" % (c.branch, path), check=False)
    if cur.returncode or cur.stdout.decode().strip() != first:
        refuse("I2", "%s was changed or removed in the records' history after it was first stored: %s is burned"
               % (path, c.version))
    words = git_out(c.records, "cat-file", "-p", first).split()
    if words != [c.version, c.digest, c.C]:
        refuse("I1", "%s was prepared for other content (%s); this content is %s — build a new version"
               % (c.version, (words[1:2] or ["?"])[0][:16], c.digest[:16]))
    return True


def intent_store(c):
    """the intent goes to the records repository and is read back before the key is used (#405 B, SP 800-208 §8)"""
    if c.intent_exists:
        return
    path = "intents/" + c.version
    (c.records / "intents").mkdir(exist_ok=True)
    write_sync(c.records / path, ("%s %s %s\n" % (c.version, c.digest, c.C)).encode())
    git(c.records, "add", path)
    git(c.records, *GIT_ID, "commit", "-q", "-m", "intent " + c.version)
    ps = git(c.records, "push", "-q", "origin", "HEAD:" + c.branch, check=False, timeout=NET_TIMEOUT)
    if ps.returncode:
        refuse("I3", "the intent of %s could not be pushed to the records repository; not signed: %s"
               % (c.version, errtail(ps)))
    git(c.records, "fetch", "-q", "origin", timeout=NET_TIMEOUT)
    local = git_out(c.records, "rev-parse", "HEAD:" + path)
    remote = git(c.records, "rev-parse", "refs/remotes/origin/%s:%s" % (c.branch, path), check=False)
    if remote.returncode or remote.stdout.decode().strip() != local:
        refuse("I3", "the intent of %s is not on origin/%s after the push; not signed" % (c.version, c.branch))
    (c.store / ("origin-" + c.branch)).write_text(git_out(c.records, "rev-parse", "refs/remotes/origin/" + c.branch) + "\n")


CHECKS = {
    "records": records_prepare,
    "r1_main": r1_main, "r1_start": r1_start, "tk": tk, "r2_r6": r2_r6_attestations, "r7": r7_payload, "r8": r8_feed, "r1_prev": r1_prev,
    "r0": r0_tool, "r9": r9_stamp, "r10": r10_version, "r17": r17_boot_key, "r11_eeprom": r11_eeprom,
    "r11_workflows": r11_workflows, "r18": r18_sbom, "r11_ots": r11_ots, "pre_sign": pre_sign,
    "r1_confirm": r1_confirm,
    "r11_boot_gate": r11_boot_gate, "r11_key_gate": r11_key_gate,   # after the owner confirmed (#405 B)
}


# ---- signing ----

def sign(c):
    sig = c.signer.sign(sig_structure(cb({1: -7, 3: CTYPE_RELEASE}), LABEL_RELEASE, c.payload))
    prot = cb({1: -7, 3: CTYPE_RELEASE})
    s_raw = cbor2.dumps(cbor2.CBORTag(18, [prot, {}, c.payload, sig]), canonical=True)
    m = cb({1: c.fields[1], 2: c.fields[2], 3: c.fields[3], 4: c.fields[4], 5: cb([c.e_raw, s_raw])})
    try:
        _e, s = open_manifest(m, c.root65)  # the chain a node walks: image root -> E -> S
    except Exception as x:  # noqa: BLE001 — e.g. the card holds another key than E endorses: nothing is kept
        refuse("R12", "the signature does not verify under E's K (another card?): %s" % x)
    if s.get(8) != [K8]:
        refuse("R11", "the signed S's key 8 is not the #405 constant")
    return m


def bundle(c, m):
    """the complete record of this signing, frozen in one directory before anything leaves the tool (#405 B)"""
    if c.sbom is None:
        refuse("R18", "no SBOM bytes within %d bytes to record" % sbom_json.MAX_BYTES)
    ots = getattr(c, "ots", None) or {"ots_set": "none", "ots_source_commit": None, "allow_ots_image_change": False,
                                       "allow_ots_set_downgrade": False}
    entry = {"version": c.version, "board": BOARD, "fw": c.C, "feed": c.pin, "run": str(c.a.run),
             "attempt": str(c.a.attempt), "sha256": dict(c.sha, **getattr(c, "ots_sha", {})), "boot_key": c.boot_key,
             "root": hashlib.sha256(c.root65).hexdigest(),
             "time": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), **ots}
    line = json.dumps(entry, sort_keys=True)
    files = {"manifest.cbor": m, "eeprom-verified": "".join(l + "\n" for l in c.eeprom).encode(),
             "release-root.pub": (c.root65.hex() + "\n").encode(), "record.json": (line + "\n").encode(), SBOM: c.sbom}
    for f, a in c.att.items():
        files["attestation-%s.json" % f] = json.dumps(a).encode()
    files.update(getattr(c, "ots_files", {}))       # #405 A PR③: ots.manifest (every version), ots-images.* (a set)
    for f, a in getattr(c, "ots_atts", {}).items():
        files["attestation-ots-%s.json" % f] = json.dumps(a).encode()
    pend = c.store / "pending"
    pend.mkdir(mode=0o700, exist_ok=True)
    tmp = pend / (c.version + ".tmp")
    shutil.rmtree(tmp, ignore_errors=True)
    (tmp / "records").mkdir(parents=True)
    meta = {"format": BUNDLE_FORMAT, "pin": c.pin, "branch": c.branch, "root": c.root65.hex(), "digest": c.digest,
            "version": c.version}
    for name, data in [("bundle.json", json.dumps(meta, sort_keys=True).encode()), ("format", (BUNDLE_FORMAT + "\n").encode()),
                       ("pin", (c.pin + "\n").encode()), ("branch", (c.branch + "\n").encode()), ("manifest.cbor", m),
                       ("entry.json", (line + "\n").encode()),
                       ("tool.json", json.dumps(c.tool, sort_keys=True).encode())]:
        write_sync(tmp / name, data)
    for name, data in files.items():
        write_sync(tmp / "records" / name, data)
    fullsync(tmp / "records")
    fullsync(tmp)
    fail_at("after-bundle-tmp")
    final = pend / c.version
    os.rename(tmp, final)
    fullsync(pend)
    write_sync(final / "DONE", b"")
    fullsync(final)
    fail_at("after-done")
    return final


def complete_one(d, records, out, log, branch):
    """write one DONE bundle out: out/<v>/, releases/<v>/, jsonl, log — only what is missing; nothing recomputed,
    no check re-run, the signer never called. Returns the version; raises Refuse / Nothing for this bundle only."""
    try:
        meta = json.loads((d / "bundle.json").read_text())
    except (OSError, ValueError) as x:
        raise Nothing("bundle %s is unreadable: %s" % (d.name, x))
    fmt = (d / "format").read_text().strip() if (d / "format").is_file() else None
    if fmt != BUNDLE_FORMAT or meta.get("format") != BUNDLE_FORMAT:
        raise Nothing("bundle %s has format %r, this tool reads %s" % (d.name, fmt, BUNDLE_FORMAT))
    if meta.get("branch") != branch:
        refuse("I4", "bundle %s belongs to branch %s, the records clone is on %s" % (d.name, meta.get("branch"), branch))
    want = json.loads((d / "tool.json").read_text())
    if want != tool_hashes():
        refuse("R0", "bundle %s was made by another version of the tool (pin %s): complete it with that one"
               % (d.name, str(meta.get("pin"))[:12]))
    m = (d / "manifest.cbor").read_bytes()
    try:
        _e, s = open_manifest(m, bytes.fromhex(meta["root"]))
    except Exception as x:  # noqa: BLE001
        raise Nothing("bundle %s: its manifest does not verify: %s" % (d.name, x))
    v = meta["version"]
    line = (d / "entry.json").read_text().strip()
    if out:
        o = pathlib.Path(out) / v
        o.mkdir(parents=True, exist_ok=True)
        if (o / "manifest.cbor").exists() and (o / "manifest.cbor").read_bytes() != m:
            refuse("R10", "%s/manifest.cbor exists with other bytes" % o)
        write_sync(o / "manifest.cbor", m)
        fail_at("after-out")
    rd = records / "releases" / v
    if (records / "releases").is_symlink() or rd.is_symlink():
        refuse("I4", "the records' releases/%s is a symbolic link" % v)
    rd.mkdir(parents=True, exist_ok=True)
    for f in sorted((d / "records").iterdir()):
        dst = rd / f.name
        if dst.exists():
            if dst.read_bytes() != f.read_bytes():
                refuse("R10", "%s exists with other bytes" % dst)
            continue
        write_sync(dst, f.read_bytes())
    fail_at("after-releases")
    for path in (records / "sign-records.jsonl", log):
        have = path.read_text().splitlines() if path.is_file() else []
        if line not in have:
            path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            with open(path, "a", encoding="utf-8") as fo:
                fo.write(line + "\n")
            fullsync(path)
        if path == records / "sign-records.jsonl":
            fail_at("after-jsonl")
    shutil.rmtree(d)
    return v


def complete(a):
    """release-sign.sh --complete: finish every bundle in the store (or quarantine one)."""
    store = store_dir(a.drill)
    lock = take_lock(store)
    try:
        records = pathlib.Path(a.records)
        if not (records / ".git").exists():
            raise Nothing("the records clone %s is not a git clone" % records)
        branch = git_out(records, "rev-parse", "--abbrev-ref", "HEAD")
        log = pathlib.Path(a.log).expanduser() if a.log else store / "sign.log"
        pend = store / "pending"
        if a.quarantine:
            src = pend / a.quarantine
            if not src.is_dir():
                raise Nothing("no bundle %s to quarantine" % a.quarantine)
            q = store / "quarantine"
            q.mkdir(mode=0o700, exist_ok=True)
            os.rename(src, q / a.quarantine)
            with open(store / "quarantine.log", "a", encoding="utf-8") as fo:
                fo.write("%s quarantined %s\n" % (datetime.datetime.now(datetime.timezone.utc).isoformat(), a.quarantine))
            print("release-sign: bundle %s moved to %s; %s is never signed again" % (a.quarantine, q / a.quarantine, a.quarantine))
            return 0
        rc = 0
        for d in sorted(pend.iterdir()) if pend.is_dir() else []:
            if not (d / "DONE").exists():
                shutil.rmtree(d)
                print("release-sign: dropped the unfinished bundle %s (no DONE: its signature never left the tool)" % d.name)
                continue
            try:
                v = complete_one(d, records, a.out, log, branch)
                print("release-sign: completed %s — commit and push the records (releases/%s/, sign-records.jsonl)" % (v, v))
            except Refuse as x:
                print("release-sign: REFUSE %s (bundle %s kept; --complete --quarantine %s to set it aside)" % (x, d.name, d.name), file=sys.stderr)
                rc = 1
            except Nothing as x:
                print("release-sign: NOTHING TO CHECK: %s (bundle %s kept)" % (x, d.name), file=sys.stderr)
                rc = max(rc, 2) if rc != 1 else rc
        return rc
    finally:
        lock.close()


def gh_version_ok():
    p = run_capped("gh", "--version", limit=4096, timeout=NET_TIMEOUT)
    m = re.search(r"gh version (\d+)\.(\d+)\.(\d+)", p.stdout.decode(errors="replace"))
    return m is not None and tuple(int(x) for x in m.groups()) >= GH_MIN, (m.group(0) if m else "unknown")


def fetch(argv):
    """release-sign.sh fetch --run <id> --to <new dir>.noindex — the release run's files, never through a browser
    (design §4.6): the run's metadata first, then the download, then exactly the six regular files."""
    ap = argparse.ArgumentParser(prog="release-sign.sh fetch", allow_abbrev=False)
    ap.add_argument("--run", required=True)
    ap.add_argument("--to", required=True)
    a = ap.parse_args(argv)
    if not re.fullmatch(r"[0-9]{1,15}", a.run):
        refuse("F1", "--run is a number")
    to = pathlib.Path(a.to)
    if not to.name.endswith(".noindex") or os.path.lexists(to):
        refuse("F1", "--to must be a new directory whose name ends in .noindex (Spotlight does not index it)")
    ok, ver = gh_version_ok()
    if not ok:
        refuse("F1", "%s is older than %s (CVE-2024-54132 in gh run download)" % (ver, ".".join(map(str, GH_MIN))))
    tk_check()          # #405 B signing host §3.9: before the first API call
    p = run_capped("gh", "api", "repos/%s/actions/runs/%s" % (FW_REPO, a.run), limit=1 << 20, timeout=NET_TIMEOUT)
    if p.returncode:
        raise Nothing("gh api for run %s failed (rc %d): %s" % (a.run, p.returncode, errtail(p)))
    try:
        r = json.loads(p.stdout)
    except ValueError:
        raise Nothing("gh api returned no JSON for run %s" % a.run)
    want = {"id": int(a.run), "repository": FW_REPO, "event": "workflow_dispatch", "head_branch": "main",
            "path": RELEASE_WF, "status": "completed", "conclusion": "success"}
    got = dict(r, repository=(r.get("repository") or {}).get("full_name")) if isinstance(r, dict) else {}
    bad = ["%s=%r" % (k, got.get(k)) for k, v in want.items() if got.get(k) != v]
    if bad:
        refuse("F1", "run %s is not a successful release-build.yml run on %s main: %s — nothing downloaded"
               % (a.run, FW_REPO, ", ".join(bad)))
    to.mkdir(mode=0o700)
    try:
        d = run("gh", "run", "download", a.run, "--repo", FW_REPO, "-n", RELEASE_ARTIFACT, "-D", str(to),
                check=False, timeout=NET_TIMEOUT * 5)
        if d.returncode:
            raise Nothing("gh run download %s failed (rc %d): %s" % (a.run, d.returncode, errtail(d)))
        names = sorted(os.listdir(to))
        if names != sorted(FILES):
            refuse("F1", "the download holds %s, not exactly %s" % (names, sorted(FILES)))
        for n in names:
            if not stat.S_ISREG(os.lstat(to / n).st_mode):
                refuse("F1", "%s in the download is not a regular file" % n)
    except (Refuse, Nothing):
        shutil.rmtree(to, ignore_errors=True)   # rmtree does not follow links
        raise
    print("release-sign: run %s downloaded to %s: %s" % (a.run, to, " ".join(names)))
    return 0


def fingerprint_groups(pub65):
    """docs/signing-keys.md "Fingerprint formats": sha256 of the 65-byte point, 16 groups of 4 hex digits"""
    h = hashlib.sha256(pub65).hexdigest()
    return " ".join(h[i:i + 4] for i in range(0, 64, 4))


ATT_SERIAL_OID = "1.3.6.1.4.1.41482.3.7"    # Yubico PIV attestation: the key's serial number


def ks_show(folder):
    """k-setup --show <folder>: the fingerprint of its k.pub again (and the serial's last 3 digits when the folder's
    attestation names it). Touches no card; checks nothing but the point's form (--check verifies)."""
    if not folder:
        raise Nothing("k-setup --show needs the k-setup folder")
    d = pathlib.Path(folder)
    try:
        pub = bytes.fromhex((d / "k.pub").read_text().strip())
    except (OSError, ValueError) as x:
        raise Nothing("%s/k.pub cannot be read as hex: %s" % (d, x))
    try:
        if len(pub) != 65 or pub[0] != 4:
            raise ValueError("not 65 bytes starting 04")
        ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub)
    except ValueError as x:
        refuse("K", "attestation: %s/k.pub is not a P-256 point (%s)" % (d, x))
    serial = "unknown (no readable attestation.pem)"
    try:
        from cryptography import x509
        cert = x509.load_pem_x509_certificate((d / "attestation.pem").read_bytes())
        raw = cert.extensions.get_extension_for_oid(x509.ObjectIdentifier(ATT_SERIAL_OID)).value.value
        if len(raw) >= 3 and raw[0] == 0x02 and raw[1] == len(raw) - 2:
            serial = "…%03d" % (int.from_bytes(raw[2:], "big") % 1000)
    except Exception:  # noqa: BLE001 — --show only prints; --check is the verification
        pass
    print("release-sign: k-setup %s: K fingerprint (sha256 of the 65-byte point)\n  %s\n  serial %s"
          % (d, fingerprint_groups(pub), serial))
    return 0


def ks_tool_pin(bm):
    """k-setup step 0: the --batman clone is clean and its HEAD is on its origin/main; the running tool equals the
    files at HEAD (R0's comparison). -> HEAD"""
    if not (bm / ".git").exists():
        raise Nothing("the --batman clone %s is not a git clone" % bm)
    if git_out(bm, "status", "--porcelain"):
        refuse("R0", "the Batman clone %s is not clean (changes or files git does not track)" % bm)
    head = git_out(bm, "rev-parse", "HEAD")
    if not is_ancestor(bm, head, "refs/remotes/origin/main"):
        refuse("R0", "the Batman clone's HEAD %s is not on its origin/main" % head[:12])
    tool_pin_check(bm, head)
    return head


def k_refusal(x):
    """'K: <ksetup code>: …' (ksetup.Refused) — the word the wrapper's caller reads"""
    text, code = str(x), getattr(x, "code", "bad-status")
    return "K: " + (text if text.startswith(code) else "%s: %s" % (code, text))


def k_setup(argv):
    """release-sign.sh k-setup (#405 B signing host §3.5; this release: --drill only)."""
    ap = argparse.ArgumentParser(prog="release-sign.sh k-setup", allow_abbrev=False)
    ap.add_argument("--batman")
    ap.add_argument("--out")
    ap.add_argument("--drill", action="store_true")
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--show", action="store_true")
    ap.add_argument("--expect")
    ap.add_argument("folder", nargs="?")
    a = ap.parse_args(argv)
    if a.show:
        return ks_show(a.folder)
    if a.check:
        if not a.expect:
            raise Nothing("k-setup --check needs --expect <the 64 hex digits of the fingerprint written on paper>")
        exp = a.expect.replace(" ", "")
        if not re.fullmatch(r"[0-9a-f]{64}", exp):
            raise Nothing("k-setup --check: --expect is 64 lower-case hex digits")
        if not a.folder:
            raise Nothing("k-setup --check needs the k-setup folder")
        try:
            import ksetup
            import yubico_ca
        except ImportError as x:
            raise Nothing("k-setup: %s" % x)
        try:
            fp = ksetup.check(pathlib.Path(a.folder), expect=exp, ca_bundle=yubico_ca.load(), clock=RealClock())
        except ksetup.Refused as x:
            raise Refuse(k_refusal(x)) from None
        except ValueError as x:          # yubico_ca.load(): a pinned certificate changed
            refuse("K", "attestation: the pinned Yubico certificates do not load: %s" % x)
        print("release-sign: k-setup --check ok: %s" % " ".join(fp[i:i + 4] for i in range(0, 64, 4)))
        return 0
    if a.folder or a.expect:
        raise Nothing("k-setup: a folder and --expect go with --check / --show only")
    if not a.batman or not a.out:
        raise Nothing("k-setup needs --batman <Batman clone> --out <existing directory>")
    out = pathlib.Path(a.out)
    if not out.is_dir() or out.is_symlink():
        raise Nothing("k-setup --out %s is not an existing directory" % out)
    harden()
    pin = ks_tool_pin(pathlib.Path(a.batman))
    locks = []
    try:
        for drill in (False, True):           # §3.5 step 0: both stores (no signing may run meanwhile)
            locks.append(take_lock(store_dir(drill)))
        store = store_dir(a.drill)
        events_print(store)
        if not a.drill:
            refuse("R12", "k-setup makes the production K only on the signing host, which this release does not have "
                          "(#115); --drill makes the drill K")
        try:
            import ksetup
            import yubico_ca
        except ImportError as x:
            raise Nothing("k-setup: %s" % x)
        try:
            ca = yubico_ca.load()
        except ValueError as x:
            refuse("K", "attestation: the pinned Yubico certificates do not load: %s" % x)
        import pivcard
        try:
            t = pivcard.PcscTransport()
        except pivcard.CardRefused as x:
            raise Refuse("K: %s" % x) from None     # pivcard's pcsc-unavailable is ksetup's code too
        try:
            # hid_state=lambda: [] — not checked in this release (option C, no udev rule); residual until the signing
            # host (#115): the OTP interface is turned off by the documented `ykman config usb --disable OTP` step
            folder = ksetup.run(t, ca, RealClock(), ask_pin=tty_secret, ask_puk=tty_secret, out_dir=out,
                                kind="drill", tool_pin=pin, events=Events(store), say=say, hid_state=lambda: [],
                                host_check=lambda: None)
        except ksetup.Refused as x:
            raise Refuse(k_refusal(x)) from None
        finally:
            try:
                t.close()
            except Exception:  # noqa: BLE001 — releasing the PC/SC context
                pass
        say("k-setup wrote %s" % folder)
        return 0
    finally:
        for f in locks:
            f.close()


def parse(argv):
    # allow_abbrev=False (here, in fetch and k_setup): the wrapper reads options by their exact names (which store,
    # which paths it audits), so Python must not take --dri for --drill or --bat for --batman
    ap = argparse.ArgumentParser(prog="release-sign.sh", description="#405 §2.7 pre-signing checks and signature",
                                 allow_abbrev=False)
    ap.add_argument("--complete", action="store_true")
    ap.add_argument("--quarantine")
    ap.add_argument("--drill", action="store_true")
    ap.add_argument("--run")
    ap.add_argument("--attempt")
    ap.add_argument("--commit")
    ap.add_argument("--fw")
    ap.add_argument("--batman")
    ap.add_argument("--artifacts")
    ap.add_argument("--records", required=True)
    ap.add_argument("--endorsement")
    ap.add_argument("--boot-pubkey", action="append")
    ap.add_argument("--out")
    ap.add_argument("--log")
    ap.add_argument("--params")
    ap.add_argument("--first-start")
    ap.add_argument("--allow-eeprom-drop", action="store_true")
    ap.add_argument("--allow-ots-image-change", action="store_true")    # #405 A PR③ R11-OTS step 10
    ap.add_argument("--allow-ots-set-downgrade", action="store_true")   # #405 A PR③ R11-OTS steps 4, 10
    ap.add_argument("--signer", choices=("piv", "test"), default="piv")
    a = ap.parse_args(argv)
    if not a.complete:
        miss = [n for n in ("run", "attempt", "commit", "fw", "batman", "artifacts", "endorsement", "boot_pubkey", "out")
                if not getattr(a, n)]
        if miss:
            ap.error("required: %s" % ", ".join("--" + n.replace("_", "-") for n in miss))
        if not re.fullmatch(r"[0-9]{1,15}", a.run) or not re.fullmatch(r"[0-9]{1,4}", a.attempt):
            ap.error("--run / --attempt are numbers")
    return a


def main(argv, *, card=None, pin=None):
    """card= (a PC/SC transport, e.g. tests/405/pivsim.py) and pin= are keyword arguments only an in-process test can
    pass (no command line or environment reaches them). pin= without card= raises: a real reader's PIN comes from
    /dev/tty only."""
    if pin is not None and card is None:
        raise ValueError("main(pin=…) needs card=: the PIN of a real card is read from /dev/tty only")
    if card is not None and argv[:1] in (["--lint-workflows"], ["--lint-ots-images"], ["--ots-consistent"], ["fetch"],
                                         ["k-setup"]):
        raise ValueError("main(card=…) is for a signing run only")
    if argv[:1] == ["--lint-ots-images"]:
        # #405 A PR③: the same lint the signing runs on a set's build commit, on files (tests; the CI wrapper calls
        # ots_lint.main directly)
        return ots_lint.main(argv[1:])
    if argv[:1] == ["--ots-consistent"]:
        return ots_check.main_dir(argv[1] if len(argv) > 1 else "")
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
    if argv[:1] == ["fetch"]:
        try:
            return fetch(argv[1:])
        except SystemExit as x:
            return 2 if x.code else 0
        except Refuse as x:
            print("release-sign: REFUSE %s" % x, file=sys.stderr)
            return 1
        except Nothing as x:
            print("release-sign: NOTHING TO CHECK: %s" % x, file=sys.stderr)
            return 2
    if cbor2 is None:
        print("release-sign: NOTHING TO CHECK: python lacks cbor2 / cryptography", file=sys.stderr)
        return 2
    if argv[:1] == ["k-setup"]:
        try:
            return k_setup(argv[1:])
        except SystemExit as x:
            return 2 if x.code else 0
        except Refuse as x:
            print("release-sign: REFUSE %s" % x, file=sys.stderr)
            return 1
        except Nothing as x:
            print("release-sign: NOTHING TO CHECK: %s" % x, file=sys.stderr)
            return 2
    try:
        a = parse(argv)
    except SystemExit as x:
        return 2 if x.code else 0
    if card is not None and (a.complete or a.signer != "piv"):
        raise ValueError("main(card=…) is for --signer piv (the seam RELEASE_SIGN_CARD is the --signer test one)")
    try:
        seam_check(a.signer)
        if a.signer != "test" and a.log:
            refuse("R0", "--log is not accepted with --signer %s" % a.signer)
        if a.signer != "test" and a.params:
            refuse("R0", "--params is not accepted with --signer %s" % a.signer)
        if a.complete:
            return complete(a)
        if a.signer == "piv":
            # this release (option C, #115): no signing host, so the YubiKey signs only drill releases
            if not a.drill:
                refuse("R12", "--signer piv signs only with --drill in this release: production signing needs the "
                              "signing host, which does not exist yet (#115)")
            harden()
        lock = take_lock(store_dir(a.drill))
        try:
            if a.signer == "piv":
                events_print(store_dir(a.drill))
            c = Ctx(a)
            c.card, c.pin_given = card, pin
            try:
                for fn in CHECKS.values():
                    fn(c)
                intent_store(c)
                fail_at("after-intent")
                m = sign(c)
                fail_at("after-sign")
                d = bundle(c, m)
                v = complete_one(d, c.records, str(c.out), c.log, c.branch)
                print("release-sign: signed %s -> %s (records %s) — commit and push the records"
                      % (v, c.out / v / "manifest.cbor", c.records / "releases" / v))
                return 0
            finally:
                shutil.rmtree(c.tmp, ignore_errors=True)
        finally:
            lock.close()
    except Refuse as x:
        print("release-sign: REFUSE %s" % x, file=sys.stderr)
        return 1
    except Nothing as x:
        print("release-sign: NOTHING TO CHECK: %s" % x, file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
