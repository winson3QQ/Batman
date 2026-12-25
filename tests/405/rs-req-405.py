#!/usr/bin/env python3
"""tests/405/rs-req-405.py (RQ) — #405 B group: the signing tool's Python packages install from hash-pinned wheels on
the signing computer (macOS arm64, python.org Python 3.13) and on CI (Linux x86_64: Python 3.12, and the runner's
system python3, 3.14 since 2026-12-21, plus whatever version runs this test), and nowhere is
anything built from source. Trace row B-P1 (the macOS subset needs this venv). Written BEFORE the file; the
negative control (the CI closure filtered with awk, which the B-P1 runbook used) is recorded in
tests/405/rs-req-405.pre.txt.

Contract fixed here (scripts/release-sign-requirements.txt):
  RQ1  exactly the packages the tool and its tests import: cbor2, cffi, cryptography, ecdsa, pycparser, six
  RQ2  each at the version tests/vectors/219-protocol/requirements.txt pins (one closure, no drift)
  RQ3  `pip download --require-hashes --no-deps --only-binary=:all:` resolves every package to a wheel whose hash is
       pinned, for macosx_11_0_arm64 / CPython 3.13 and for manylinux x86_64 / CPython 3.12, 3.14 and the version
       running this test on Linux x86_64 (CI builds its venv from the runner's /usr/bin/python3: a new runner image
       moved it from 3.12 to 3.14 and the venv step failed on cbor2's cp314 hash, 2026-12-21)
  RQ4  no source archive is pinned (a hash-pinned sdist would still build code on the signing computer)
Needs network access to PyPI: without it RQ3 FAILs (never a silent pass). RQ_FILE=<path> tests another file.
"""
import json
import os
import re
import subprocess
import sys
import tempfile
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
TOP = os.path.dirname(os.path.dirname(HERE))
REQ = os.environ.get("RQ_FILE") or os.path.join(TOP, "scripts", "release-sign-requirements.txt")
CLOSURE = os.path.join(TOP, "tests", "vectors", "219-protocol", "requirements.txt")
WANT = {"cbor2", "cffi", "cryptography", "ecdsa", "pycparser", "six"}
LINUX = ["manylinux_2_28_x86_64", "manylinux_2_17_x86_64", "manylinux2014_x86_64"]
PLATFORMS = [("macOS arm64, CPython 3.13 (the signing computer)", ["macosx_11_0_arm64"], "3.13"),
             ("Linux x86_64, CPython 3.12 (CI)", LINUX, "3.12"),
             ("Linux x86_64, CPython 3.14 (CI runner's system python3)", LINUX, "3.14"),
             # #405 B signing host (design v7, row RQ-1): Raspberry Pi OS (Debian 13) on the signing host, python3 3.13
             ("Linux aarch64, CPython 3.13 (the signing host)",
              ["manylinux_2_28_aarch64", "manylinux_2_17_aarch64", "manylinux2014_aarch64"], "3.13")]
_here = "%d.%d" % sys.version_info[:2]
if sys.platform.startswith("linux") and os.uname().machine == "x86_64" and _here not in ("3.12", "3.14"):
    PLATFORMS.append(("Linux x86_64, CPython %s (this interpreter)" % _here, LINUX, _here))
results = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why))


def pins(path):
    """{name: version} and the sha256 list of a pip requirements file"""
    text = open(path).read()
    return dict(re.findall(r"^([A-Za-z0-9_.-]+)==([^ \\\n]+)", text, re.M)), re.findall(r"sha256:([0-9a-f]{64})", text)


def main():
    if not os.path.isfile(REQ):
        rec("RQ1", "the requirements file exists", False, REQ)
    else:
        got, hashes = pins(REQ)
        rec("RQ1", "exactly cbor2 cffi cryptography ecdsa pycparser six", set(got) == WANT, "got %s" % sorted(got))
        ref, _ = pins(CLOSURE)
        drift = {n: (v, ref.get(n)) for n, v in got.items() if ref.get(n) != v}
        rec("RQ2", "the same versions as tests/vectors/219-protocol/requirements.txt", not drift and got, "%s" % drift)
        for label, plats, pyv in PLATFORMS:
            if "aarch64" in label:
                # RQ-1 is deferred in this release (option C, owner 2026-12-26: no signing host; #115): kept, not
                # run, printed as DEFERRED (not a pass)
                continue
            d = tempfile.mkdtemp(prefix="rs-req-405.")
            cmd = [sys.executable, "-m", "pip", "download", "-q", "--disable-pip-version-check", "--no-deps",
                   "--require-hashes", "--only-binary=:all:", "--implementation", "cp", "--python-version", pyv,
                   "-d", d, "-r", REQ]
            for p in plats:
                cmd[4:4] = ["--platform", p]
            p = subprocess.run(cmd, capture_output=True, text=True)
            files = sorted(os.listdir(d))
            ok = p.returncode == 0 and len(files) == len(WANT) and all(f.endswith(".whl") for f in files)
            rec("RQ-1" if "aarch64" in label else "RQ3", "pip resolves every package to a pinned wheel for " + label, ok,
                "rc %d, %d files; %s" % (p.returncode, len(files), (p.stderr.strip().splitlines() or [""])[-1][:300]))
        # a pinned sdist would show as a hash pip accepts for a .tar.gz: ask PyPI which files each hash names
        named = {}
        try:
            for n, v in got.items():
                with urllib.request.urlopen("https://pypi.org/pypi/%s/%s/json" % (n, v), timeout=30) as r:
                    for u in json.load(r)["urls"]:
                        named[u["digests"]["sha256"]] = u["filename"]
            unknown = [h for h in hashes if h not in named]
            tars = [named[h] for h in hashes if h in named and not named[h].endswith(".whl")]
            rec("RQ4", "every pinned hash names a wheel on PyPI (no source archive, no unknown file)",
                hashes and not tars and not unknown, "sdists %s, unknown %d" % (tars, len(unknown)))
        except OSError as x:
            rec("RQ4", "every pinned hash names a wheel on PyPI (no source archive, no unknown file)", False, repr(x))
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why and not ok else ""))
    print("DEFERRED RQ-1 pinned wheels for Linux aarch64, CPython 3.13 (the signing host; #115)")
    print("rs-req-405: %d pass, %d fail, 1 deferred (%s)" % (len(results) - len(bad), len(bad), os.path.relpath(REQ, TOP)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
