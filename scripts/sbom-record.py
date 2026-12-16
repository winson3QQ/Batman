#!/usr/bin/env python3
"""sbom-record.py — record the SBOM of an image the owner put on field nodes (#108, design v9 §3.6).

  python3 scripts/sbom-record.py --kind field --sbom S --payload P --repo <Batman-P checkout>

For a build that never went through release-sign (a wsl or bench build installed in the field): checks that the
SBOM S describes exactly the update payload P, then writes R/field/<version>-<sha12 of P>/ with
  sbom.cdx.json  byte for byte S
  record.json    {"provenance": "owner-declared (unattested)", "payload_sha256": ..., "written": <UTC>, ...}
It claims no provenance (nothing here is attested), calls no network tool, unpacks nothing to disk, and commits
nothing: the owner reviews and commits the new folder in Batman-P.

Exit codes: 0 written; 1 refused (the SBOM does not match the payload, a limit or rule is broken, the folder
exists); 2 this build has no SBOM (an old-format or fast-build payload) or the environment is wrong.
Every message on stderr starts with "sbom-record: ".
"""
import datetime
import gzip
import hashlib
import json
import os
import re
import signal
import shutil
import sys
import tarfile
import tempfile

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
import sbom_json  # noqa: E402  (the shared SBOM reader, contract C1)

PFX = "sbom-record: "
MAX_PAYLOAD = 1 << 30          # compressed
MAX_UNPACKED = 2 << 30         # decompressed, all members together
MAX_MEMBERS = 16
MAX_SMALL = 64 << 10           # SHA256SUMS, metadata, a pax header
SUMS_LINE = re.compile(r"([0-9a-f]{64})  ([A-Za-z0-9._-]+)")


class Refuse(Exception):
    """rc 1"""


class NoSbom(Exception):
    """rc 2: this build has no SBOM, or the environment is wrong"""


class Interrupted(Exception):
    pass


def on_signal(signum, _frame):
    raise Interrupted("interrupted by signal %d" % signum)


class Counting:
    """a gzip stream that refuses to give more than MAX_UNPACKED bytes"""

    def __init__(self, f):
        self.f, self.n = f, 0

    def read(self, size=-1):
        b = self.f.read(size if size is not None and size >= 0 else MAX_UNPACKED + 1)
        self.n += len(b)
        if self.n > MAX_UNPACKED:
            raise Refuse("the payload decompresses past %d bytes" % MAX_UNPACKED)
        return b


def parse_args(argv):
    a, i = {}, 0
    while i < len(argv):
        k = argv[i]
        if k not in ("--kind", "--sbom", "--payload", "--repo") or i + 1 >= len(argv) or k in a:
            raise NoSbom("usage: sbom-record.py --kind field --sbom S --payload P --repo R")
        a[k] = argv[i + 1]
        i += 2
    if set(a) != {"--kind", "--sbom", "--payload", "--repo"}:
        raise NoSbom("usage: sbom-record.py --kind field --sbom S --payload P --repo R")
    if a["--kind"] != "field":
        raise NoSbom("--kind must be field (release SBOMs are recorded by release-sign)")
    return a


def read_payload(path):
    """(payload sha256, {member: sha256}, SHA256SUMS dict, metadata dict); never writes a member to disk"""
    try:
        size = os.stat(path).st_size
    except OSError as e:
        raise NoSbom("cannot read the payload %s (%s)" % (path, e.strerror))
    if size > MAX_PAYLOAD:
        raise Refuse("the payload is %d bytes (limit %d): not read" % (size, MAX_PAYLOAD))
    whole = hashlib.sha256()

    class Hashing:
        def __init__(self, f):
            self.f = f

        def read(self, n=-1):
            b = self.f.read(n)
            whole.update(b)
            return b

    sums, meta, hashes, names = None, None, {}, []
    with open(path, "rb") as raw:
        hraw = Hashing(raw)
        try:
            gz = gzip.GzipFile(fileobj=hraw, mode="rb")
            tf = tarfile.open(fileobj=Counting(gz), mode="r|")
        except (OSError, EOFError, tarfile.TarError) as e:
            raise Refuse("the payload is not a gzip tar (%s)" % str(e)[:80])
        try:
            for ti in tf:
                names.append(ti.name)
                n = len(names)
                pax = sum(len(k.encode()) + len(str(v).encode()) + 16 for k, v in (ti.pax_headers or {}).items())
                if pax > MAX_SMALL:
                    raise Refuse("a pax header of about %d bytes (limit %d)" % (pax, MAX_SMALL))
                if not ti.isreg():
                    raise Refuse("member %r is not a regular file" % ti.name[:80])
                if ti.name.startswith("/") or ".." in ti.name.split("/"):
                    raise Refuse("member %r has an absolute path or '..'" % ti.name[:80])
                if ti.name in names[:-1]:
                    raise Refuse("member %r appears twice" % ti.name[:80])
                if ti.size > MAX_UNPACKED:
                    raise Refuse("member %r is %d bytes" % (ti.name[:80], ti.size))
                if n == 1:
                    if ti.name != "SHA256SUMS":
                        raise Refuse("the first member is %r, not SHA256SUMS" % ti.name[:80])
                    if ti.size > MAX_SMALL:
                        raise Refuse("SHA256SUMS is %d bytes (limit %d)" % (ti.size, MAX_SMALL))
                    sums = tf.extractfile(ti).read()
                    continue
                if n == 2:
                    if ti.name != "metadata" or ti.size > MAX_SMALL:
                        raise Refuse("the second member is not a metadata file of at most %d bytes" % MAX_SMALL)
                    meta = {}
                    for line in tf.extractfile(ti).read().decode("utf-8", "replace").split("\n"):
                        if "=" in line:
                            k, v = line.split("=", 1)
                            meta[k.strip()] = v.strip()
                    # P-12: the format decides before any count: an old-format build has no SBOM at all
                    if meta.get("format") != "2":
                        raise NoSbom("this payload is the old format (no format=2): this build has no SBOM")
                    continue
                if n > MAX_MEMBERS:
                    raise Refuse("more than %d members" % MAX_MEMBERS)
                h = hashlib.sha256()
                f = tf.extractfile(ti)
                for b in iter(lambda: f.read(1 << 20), b""):
                    h.update(b)
                hashes[ti.name] = h.hexdigest()
            # read to the end of the gzip stream, so the payload hash covers every byte
            for _ in iter(lambda: hraw.read(1 << 20), b""):
                pass
        except (Refuse, NoSbom, Interrupted):
            raise
        except (OSError, EOFError, tarfile.TarError, zlib_error()) as e:
            raise Refuse("the payload cannot be read as a tar (%s)" % str(e)[:80])
    if sums is None or meta is None:
        raise Refuse("the payload has no SHA256SUMS and metadata")
    try:
        lines = sums.decode("ascii").split("\n")
    except UnicodeDecodeError:
        raise Refuse("SHA256SUMS is not ASCII")
    listed = {}
    for line in lines:
        if not line:
            continue
        m = SUMS_LINE.fullmatch(line)
        if not m or m.group(2) in listed:
            raise Refuse("SHA256SUMS line not understood: %r" % line[:80])
        listed[m.group(2)] = m.group(1)
    for need in ("root.squashfs", "boot.img"):
        if need not in hashes:
            raise Refuse("the payload has no %s" % need)
        if listed.get(need) != hashes[need]:
            raise Refuse("SHA256SUMS does not list the actual SHA-256 of %s" % need)
    for name, v in listed.items():
        if hashes.get(name) != v:
            raise Refuse("SHA256SUMS line for %s does not match the member" % name)
    return whole.hexdigest(), hashes, listed, meta


def zlib_error():
    import zlib
    return zlib.error


def main(argv):
    for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
        signal.signal(s, on_signal)
    tmp = None
    try:
        a = parse_args(argv)
        try:
            with open(a["--sbom"], "rb") as f:
                raw = f.read(sbom_json.MAX_BYTES + 1)
        except OSError as e:
            raise NoSbom("cannot read the SBOM %s (%s)" % (a["--sbom"], e.strerror))
        try:
            _bom, root_sha, boot_sha, ver = sbom_json.load(raw)
        except sbom_json.SbomError as e:
            raise Refuse("the SBOM is refused: %s" % e)
        psha, hashes, _listed, meta = read_payload(a["--payload"])
        if hashes["root.squashfs"] != root_sha:
            raise Refuse("the SBOM's rootfs SHA-256 is not the payload's root.squashfs")
        if hashes["boot.img"] != boot_sha:
            raise Refuse("the SBOM's boot.img SHA-256 is not the payload's boot.img")
        if meta.get("release") != ver:
            raise Refuse("the payload's metadata release=%r is not the SBOM version %r" % (meta.get("release"), ver))
        repo = os.path.abspath(a["--repo"])
        field = os.path.join(repo, "field")
        if os.path.islink(field) or not os.path.isdir(field):
            raise Refuse("%s is not a folder of the repo (missing, or a link)" % field)
        final = os.path.join(field, "%s-%s" % (ver, psha[:12]))
        if os.path.dirname(os.path.realpath(final)) != os.path.realpath(field) or \
                os.path.realpath(field) != os.path.join(os.path.realpath(repo), "field"):
            raise Refuse("the record folder would not be inside %s" % field)
        if os.path.lexists(final):
            raise Refuse("%s exists: a record is never overwritten" % final)
        tmp = tempfile.mkdtemp(prefix=".tmp-", dir=field)
        with open(os.path.join(tmp, "sbom.cdx.json"), "wb") as f:
            f.write(raw)
        rec = {"provenance": "owner-declared (unattested)", "payload_sha256": psha, "version": ver,
               "sbom_sha256": hashlib.sha256(raw).hexdigest(),
               "written": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")}
        with open(os.path.join(tmp, "record.json"), "w", encoding="utf-8") as f:
            f.write(json.dumps(rec, sort_keys=True) + "\n")
        os.chmod(tmp, 0o755)
        os.rename(tmp, final)
        tmp = None
        print("recorded %s (review and commit it in the Batman-P checkout)" % final)
        return 0
    except NoSbom as e:
        sys.stderr.write(PFX + str(e) + "\n")
        return 2
    except (Refuse, Interrupted) as e:
        sys.stderr.write(PFX + str(e) + "\n")
        return 1
    except Exception as e:   # never a traceback
        sys.stderr.write(PFX + "unexpected %s: %s\n" % (e.__class__.__name__, str(e)[:200]))
        return 1
    finally:
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        if tmp:
            shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
