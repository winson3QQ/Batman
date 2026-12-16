#!/usr/bin/env python3
"""#108 sbom-record tests (trace table section 6, rows REC-* and C6/C1; design v9 section 3.6).

Black-box: builds update payloads with tarfile exactly as scripts/build-ab-payload.sh lays them out (new format:
SHA256SUMS metadata boot.img boot.sig root.squashfs, SHA256SUMS listing the three files, metadata board/version/size/
release/format=2; old format: SHA256SUMS metadata boot/... root.squashfs) plus hostile variants, and runs
`python3 sbom-record.py --kind field --sbom S --payload P --repo R` against a scratch Batman-P checkout R.

Readings this test fixes (the design leaves them open; the implementation follows the test):
  - the record directory is R/field/<SBOM version>-<first 12 hex of the payload's SHA-256>/;
  - rc 0 written; rc 1 refused (content: hashes, names, limits, JSON, an existing directory); rc 2 this build has no
    SBOM (old-format or fast-build payload) or the environment is wrong; every stderr line starts with
    "sbom-record: ", a non-zero rc always prints one, and there is never a traceback;
  - record.json holds "provenance": "owner-declared (unattested)", "payload_sha256" and "written" (UTC, ISO 8601),
    and sbom.cdx.json is byte-identical to the input.

Usage: python3 tests/108/test_sbom_record.py [path/to/sbom-record.py]   (Linux). Prints "108-REC cases=N fails=M".
"""
import gzip
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
TOOL = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.join(REPO, "scripts", "sbom-record.py")
VERSION = "2.0.3-wsl.1+0123456.fwabcdef0"
RESULTS = []
GOOD = []  # the valid input succeeded in this run: a refusal counts only then (as in tests/405)


def say(ok, name, why=""):
    RESULTS.append(ok)
    print(("ok   " if ok else "FAIL ") + name + ("" if ok else " :: " + why), flush=True)


def h(b):
    return hashlib.sha256(b).hexdigest()


ROOT = b"hsqs" + b"\0" * 4092 + b"rootfs fixture\n"
BOOTIMG = b"\xeb\x3c\x90mkfs.fat" + b"\0" * 500 + b"boot fixture\n"
BOOTSIG = b"\x89sig fixture\n"


def sbom(version=VERSION, root_sha=None, boot_sha=None, extra_hash=False, raw=None):
    if raw is not None:
        return raw
    hashes = [{"alg": "SHA-256", "content": root_sha or h(ROOT)}]
    if extra_hash:
        hashes.append({"alg": "SHA-256", "content": "0" * 64})
    d = {"bomFormat": "CycloneDX", "specVersion": "1.6", "serialNumber": "urn:uuid:" + "0" * 8 + "-0000-5000-8000-" + "0" * 12,
         "metadata": {"timestamp": "2026-12-14T00:00:00Z",
                      "component": {"type": "operating-system", "name": "batman", "version": version, "hashes": hashes,
                                    "components": [{"type": "file", "name": "boot.img",
                                                    "hashes": [{"alg": "SHA-256", "content": boot_sha or h(BOOTIMG)}]}]},
                      "tools": {"components": [{"type": "application", "name": "image_sbom.py",
                                                "version": "0123456789abcdef0123456789abcdef01234567"}]}},
         "components": [{"type": "library", "name": "dropbear", "version": "2024.86-r2", "bom-ref": "pkg:dropbear"}]}
    return (json.dumps(d, sort_keys=True, separators=(",", ":")) + "\n").encode()


def member(tf, name, data, **kw):
    ti = tarfile.TarInfo(name)
    ti.size = len(data)
    ti.mode = 0o644
    ti.mtime = 1765670400
    for k, v in kw.items():
        setattr(ti, k, v)
    tf.addfile(ti, io.BytesIO(data) if ti.isreg() else None)


def payload(path, members=None, release=VERSION, fmt2=True, sums=None, root=ROOT, bootimg=BOOTIMG, pax=None):
    """members: list of (name, bytes) or (name, bytes, kw); default = the new format in build-ab-payload order."""
    meta = f"board=ekh-bcm2711\nversion=20261214-000000\nsize={len(root)}\n" + \
        (f"release={release}\n" if release is not None else "") + ("format=2\n" if fmt2 else "")
    if sums is None:
        sums = f"{h(bootimg)}  boot.img\n{h(BOOTSIG)}  boot.sig\n{h(root)}  root.squashfs\n"
    if members is None:
        members = [("SHA256SUMS", sums.encode()), ("metadata", meta.encode()), ("boot.img", bootimg),
                   ("boot.sig", BOOTSIG), ("root.squashfs", root)]
    with tarfile.open(path, "w:gz", format=tarfile.PAX_FORMAT) as tf:
        for m in members:
            kw = dict(m[2]) if len(m) > 2 else {}
            if pax and m[0] == "SHA256SUMS":
                kw["pax_headers"] = pax
            member(tf, m[0], m[1], **kw)
    return path


def old_payload(path, nboot=3):
    root = ROOT
    boot = [(f"boot/f{i}.dtbo", b"x%d" % i) for i in range(nboot)]
    sums = "".join(f"{h(b)}  {n}\n" for n, b in boot) + f"{h(root)}  root.squashfs\n"
    meta = f"board=ekh-bcm2711\nversion=20261214-000000\nsize={len(root)}\nrelease={VERSION}\n"
    return payload(path, members=[("SHA256SUMS", sums.encode()), ("metadata", meta.encode())] + boot + [("root.squashfs", root)])


def run(t, sbom_bytes, pay, extra_env=None, repo=None):
    sp = os.path.join(t, "in.cdx.json")
    with open(sp, "wb") as f:
        f.write(sbom_bytes)
    repo = repo or os.path.join(t, "Batman-P")
    os.makedirs(os.path.join(repo, "field"), exist_ok=True)
    env = dict(os.environ, **(extra_env or {}))
    p = subprocess.run([sys.executable, TOOL, "--kind", "field", "--sbom", sp, "--payload", pay, "--repo", repo],
                       stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env, timeout=600)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace"), repo


def tree(repo):
    out = []
    for d, dirs, files in os.walk(repo):
        for n in dirs + files:
            out.append(os.path.relpath(os.path.join(d, n), repo))
    return sorted(out)


def errcheck(rc, err):
    if "Traceback" in err:
        return "traceback"
    if rc != 0 and not err.strip():
        return "no 'sbom-record: ' message"
    bad = [l for l in err.splitlines() if l and not l.startswith("sbom-record: ")]
    return f"stderr line {bad[0]!r}" if bad else ""


def refuse(name, sbom_bytes, make_payload, want=1):
    """The tool refuses: rc want, a message, and nothing at all is left under the repo except an empty field/."""
    if not GOOD:
        say(False, name, "the valid input did not succeed in this run, so a refusal proves nothing")
        return ""
    with tempfile.TemporaryDirectory() as t:
        pay = make_payload(t)
        rc, out, err, repo = run(t, sbom_bytes, pay)
        left = tree(repo)
        why = errcheck(rc, err)
        if rc != want:
            say(False, name, f"rc {rc}, want {want}; {err.strip()[:300]}")
        elif left != ["field"]:
            say(False, name, f"left behind: {left[:5]}")
        elif why:
            say(False, name, why)
        else:
            say(True, name)
        return err


def main():
    if not os.path.isfile(TOOL):
        say(False, "sbom-record present", f"{TOOL} does not exist")
        print(f"108-REC cases={len(RESULTS)} fails={RESULTS.count(False)}")
        return 1

    # ---- the good case ---------------------------------------------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        pay = payload(os.path.join(t, "p.tar.gz"))
        ps = h(open(pay, "rb").read())
        sb = sbom()
        fakebin = os.path.join(t, "fakebin")
        os.makedirs(fakebin)
        mark = os.path.join(t, "gh-called")
        with open(os.path.join(fakebin, "gh"), "w") as f:
            f.write(f"#!/bin/sh\ntouch {mark}\nexit 0\n")
        os.chmod(os.path.join(fakebin, "gh"), 0o755)
        rc, out, err, repo = run(t, sb, pay, extra_env={"PATH": fakebin + os.pathsep + os.environ["PATH"]})
        d = os.path.join(repo, "field", f"{VERSION}-{ps[:12]}")
        say(rc == 0 and not errcheck(rc, err), "REC-ok a matching SBOM and new-format payload -> rc 0",
            f"rc {rc}; {err.strip()[:300]}")
        if rc == 0 and os.path.isfile(os.path.join(d, "sbom.cdx.json")) and open(os.path.join(d, "sbom.cdx.json"), "rb").read() == sb:
            GOOD.append(True)
        say(sorted(os.listdir(os.path.join(repo, "field"))) == [os.path.basename(d)],
            "REC-ok exactly one directory field/<version>-<sha12>/", str(tree(repo)[:6]))
        say(os.path.isfile(os.path.join(d, "sbom.cdx.json")) and open(os.path.join(d, "sbom.cdx.json"), "rb").read() == sb,
            "REC-ok sbom.cdx.json byte-identical to the input", "missing or different")
        try:
            rj = json.load(open(os.path.join(d, "record.json"), encoding="utf-8"))
        except (OSError, ValueError) as e:
            rj = {}
            say(False, "REC-prov record.json readable", str(e))
        say(rj.get("provenance") == "owner-declared (unattested)", "REC-prov provenance owner-declared (unattested)",
            str(rj.get("provenance")))
        say(rj.get("payload_sha256") == ps, "REC-prov record.json carries the payload SHA-256", str(rj.get("payload_sha256")))
        say(bool(re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", str(rj.get("written", "")))),
            "REC-prov record.json 'written' is UTC ISO 8601", str(rj.get("written")))
        say(sorted(os.listdir(d)) == ["record.json", "sbom.cdx.json"] if os.path.isdir(d) else False,
            "REC-ok only sbom.cdx.json and record.json are written (nothing unpacked)", str(tree(repo)))
        say(not os.path.exists(mark), "REC-prov gh is never called", "the stand-in gh ran")

        # T-REC4: the same record again
        before = open(os.path.join(d, "record.json"), "rb").read() if os.path.isdir(d) else b""
        rc2, _o, err2, _r = run(t, sb, pay)
        say(bool(GOOD) and rc2 == 1 and not errcheck(rc2, err2), "REC-exist (T-REC4) the directory exists -> rc 1", f"rc {rc2}; {err2.strip()[:200]}")
        say(os.path.isdir(d) and open(os.path.join(d, "record.json"), "rb").read() == before,
            "REC-exist the existing record is untouched", "record.json changed or vanished")

    P = lambda **kw: (lambda t: payload(os.path.join(t, "p.tar.gz"), **kw))

    # ---- T-REC1 / REC-hash -------------------------------------------------------------------------------------------
    refuse("REC-hash (T-REC1) SBOM rootfs hash differs from the payload -> rc 1", sbom(root_sha="1" * 64), P())
    refuse("REC-hash (T-REC1) SBOM boot.img hash differs from the payload -> rc 1", sbom(boot_sha="1" * 64), P())
    refuse("REC-hash SHA256SUMS line for root.squashfs differs from the member -> rc 1", sbom(),
           P(sums=f"{h(BOOTIMG)}  boot.img\n{h(BOOTSIG)}  boot.sig\n{'2' * 64}  root.squashfs\n"))
    refuse("REC-hash SHA256SUMS line for boot.img differs from the member -> rc 1", sbom(),
           P(sums=f"{'2' * 64}  boot.img\n{h(BOOTSIG)}  boot.sig\n{h(ROOT)}  root.squashfs\n"))

    # ---- T-REC6 / REC-rel ---------------------------------------------------------------------------------------------
    refuse("REC-rel (T-REC6) metadata release= differs from the SBOM version -> rc 1", sbom(),
           P(release="2.0.3-wsl.2+0123456.fwabcdef0"))
    refuse("REC-rel metadata without release= -> rc 1", sbom(), P(release=None))

    # ---- T-REC2 / REC-old (P-12: format is read before the member count) ----------------------------------------------
    err = refuse("REC-old (T-REC2) old-format payload -> rc 2", sbom(), lambda t: old_payload(os.path.join(t, "o.tar.gz")), want=2)
    say("no SBOM" in err, "REC-old the message says this build has no SBOM", err.strip()[:200])
    refuse("REC-old (P-12) old format with 20 boot files is rc 2, not the member-count refusal", sbom(),
           lambda t: old_payload(os.path.join(t, "o.tar.gz"), nboot=20), want=2)

    # ---- T-REC3 / T-REC7 / REC-path -----------------------------------------------------------------------------------
    for bad in ("../../escape", "1/../../escape", ".hidden", "x1.0", "1.0/sub", "1" * 81, "1.0\nx", "1.0 x", ""):
        refuse(f"REC-path version {bad!r} -> rc 1", sbom(version=bad), P(release=bad))
    with tempfile.TemporaryDirectory() as t:
        pay = payload(os.path.join(t, "p.tar.gz"))
        repo = os.path.join(t, "Batman-P")
        os.makedirs(repo)
        os.symlink(os.path.join(t, "elsewhere"), os.path.join(repo, "field"))
        os.makedirs(os.path.join(t, "elsewhere"))
        sp = os.path.join(t, "in.cdx.json")
        open(sp, "wb").write(sbom())
        p = subprocess.run([sys.executable, TOOL, "--kind", "field", "--sbom", sp, "--payload", pay, "--repo", repo],
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        say(bool(GOOD) and p.returncode != 0 and not os.listdir(os.path.join(t, "elsewhere")),
            "REC-path field/ is a link out of the repo -> refused, nothing written there",
            f"rc {p.returncode}; written: {os.listdir(os.path.join(t, 'elsewhere'))}")

    # ---- T-REC5 / REC-tar -----------------------------------------------------------------------------------------------
    sums_ok = f"{h(BOOTIMG)}  boot.img\n{h(BOOTSIG)}  boot.sig\n{h(ROOT)}  root.squashfs\n".encode()
    meta_ok = f"board=ekh-bcm2711\nversion=20261214-000000\nsize={len(ROOT)}\nrelease={VERSION}\nformat=2\n".encode()
    base = [("SHA256SUMS", sums_ok), ("metadata", meta_ok), ("boot.img", BOOTIMG), ("boot.sig", BOOTSIG), ("root.squashfs", ROOT)]
    cases = {
        "metadata first, SHA256SUMS second": [base[1], base[0]] + base[2:],
        "17 members": base + [(f"pad{i}", b"") for i in range(12)],
        "a symlink member": base + [("link", b"", {"type": tarfile.SYMTYPE, "linkname": "root.squashfs"})],
        "a hard-link member": base + [("hard", b"", {"type": tarfile.LNKTYPE, "linkname": "root.squashfs"})],
        "a duplicate root.squashfs": base + [("root.squashfs", ROOT)],
        "a '..' member": base + [("../evil", b"x")],
        "an absolute member": base + [("/tmp/evil", b"x")],
        "no root.squashfs": base[:4],
        "no boot.img": base[:2] + base[3:],
        "SHA256SUMS larger than 64 KB": [("SHA256SUMS", sums_ok + b"#" * 65537)] + base[1:],
        "a directory member": base + [("dir", b"", {"type": tarfile.DIRTYPE})],
    }
    for label, mem in cases.items():
        refuse(f"REC-tar (T-REC5) {label} -> rc 1", sbom(), lambda t, mem=mem: payload(os.path.join(t, "p.tar.gz"), members=mem))
    refuse("REC-tar (T-REC5) pax header over 64 KB -> rc 1", sbom(), P(pax={"comment": "x" * 70000}))

    def bomb(t):
        p = os.path.join(t, "bomb.tar.gz")
        with gzip.open(p, "wb", compresslevel=1) as g:
            for name, data in base[:4]:
                hdr = tarfile.TarInfo(name)
                hdr.size = len(data)
                g.write(hdr.tobuf(format=tarfile.PAX_FORMAT) + data + b"\0" * (-len(data) % 512))
            ti = tarfile.TarInfo("root.squashfs")
            ti.size = (2 << 30) + 512
            g.write(ti.tobuf(format=tarfile.PAX_FORMAT))
            z = b"\0" * (1 << 20)
            for _ in range(((2 << 30) + 512) // len(z) + 1):
                g.write(z)
        return p
    refuse("REC-tar (T-REC5) decompresses past 2 GB -> rc 1", sbom(), bomb)

    def huge(t):
        p = os.path.join(t, "huge.tar.gz")
        with open(p, "wb") as f:
            f.truncate((1 << 30) + 1)
        return p
    refuse("REC-tar (T-REC5) payload larger than 1 GB -> rc 1 (refused before reading)", sbom(), huge)

    # ---- C1: the SBOM JSON rules (same as RS-R18) -------------------------------------------------------------------------
    good = sbom()
    js = {
        "duplicate key": good.replace(b'"bomFormat":"CycloneDX"', b'"bomFormat":"CycloneDX","bomFormat":"CycloneDX"', 1),
        "NaN": good.replace(b'"specVersion":"1.6"', b'"specVersion":"1.6","x":NaN', 1),
        "Infinity": good.replace(b'"specVersion":"1.6"', b'"specVersion":"1.6","x":Infinity', 1),
        "UTF-16": good.decode().encode("utf-16"),
        "invalid UTF-8": good.replace(b'"dropbear"', b'"drop\xffbear"', 1),
        "nesting deeper than 64": good[:-2] + b',"deep":' + b"[" * 65 + b"]" * 65 + b"}\n",
        "two SHA-256 on the rootfs": sbom(extra_hash=True),
        "not CycloneDX": good.replace(b'"CycloneDX"', b'"SPDX"', 1),
        "larger than 16 MB": good[:-2] + b',"pad":"' + b"x" * (16 << 20) + b'"}\n',
        "a 5000-digit number": good[:-2] + b',"n":' + b"9" * 5000 + b"}\n",
    }
    for label, data in js.items():
        refuse(f"C1 SBOM JSON with {label} -> rc 1", data, P())

    print(f"108-REC cases={len(RESULTS)} fails={RESULTS.count(False)}")
    return 1 if (not RESULTS or False in RESULTS) else 0


if __name__ == "__main__":
    sys.exit(main())
