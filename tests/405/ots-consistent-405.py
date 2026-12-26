#!/usr/bin/env python3
"""tests/405/ots-consistent-405.py — #405 A group: the build-time consistency check (owner decision 4).

Design docs/design/405-card-ots-design-v8.md §4.4a, §0000; trace docs/design/405-card-ots-trace.md rows L1-L5, G4.
Black box: sh scripts/ci/ots-check/ots-images-consistent.sh <dir>, where <dir> is a deploy/ots-like directory holding
ots.manifest and maybe images.{sha256,size,source,tags}. The SAME committed vector table
(tests/405/fixtures/ots/consistent-vectors.json) drives R11's Python version in tests/405/release-sign-405.sh (row L5, PR③).

Contract fixed here (the design leaves the words to the implementation):
  rc 0 = consistent, nothing on stdout; rc 1 = inconsistent, lines "ots-consistent: <word>: <detail>"; rc 2 = usage.
  words: tags (IMAGE set != images.tags), format (a file's format), set (images.source set's OTS tag not in images.tags),
         names (images.sha256 file names != names derived from images.tags), legacy (no images.* and IMAGE set !=
         LEGACY_OTS_IMAGES), partial (only some of the four files).
  tar file name for a tag (the filename contract [a-z0-9][a-z0-9._-]*\\.tar, fixed here): lowercase the tag, replace
  every "/" and ":" with "_", append ".tar" — batman/ots:1.7.13-arm64-s1 -> batman_ots_1.7.13-arm64-s1.tar.
  The check never reads deploy/ots/image/set (vector set-ahead: the repo's next set does not matter).

Written BEFORE the code (global rule): on main the script does not exist, every case FAILs (negative control).
Zero cases run = FAIL.
#405 A PR③ (trace L5): CONS_IMPL=sign runs every vector through R11's Python copy instead,
`$PYTHON -I scripts/lib/release_sign.py --ots-consistent <dir>`, with the same output contract. Without PR③ that entry
does not exist: every vector FAILs there (negative control).
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
CHK = os.path.join(ROOT, "scripts", "ci", "ots-check", "ots-images-consistent.sh")
SIGN = os.path.join(ROOT, "scripts", "lib", "release_sign.py")
IMPL = os.environ.get("CONS_IMPL", "sh")
VEC = os.path.join(HERE, "fixtures", "ots", "consistent-vectors.json")
results = []


def run(files):
    if IMPL != "sign" and not os.path.isfile(CHK):
        return 127, "ots-images-consistent.sh missing"
    d = tempfile.mkdtemp(prefix="ots-cons.")
    try:
        for name, text in files.items():
            p = os.path.join(d, name)
            os.makedirs(os.path.dirname(p), exist_ok=True)
            with open(p, "w", encoding="utf-8", newline="\n") as f:
                f.write(text)
        cmd = ([os.environ.get("PYTHON", sys.executable), "-I", SIGN, "--ots-consistent", d] if IMPL == "sign"
               else ["sh", CHK, d])
        pr = subprocess.run(cmd, capture_output=True, text=True, timeout=60)
        return pr.returncode, (pr.stdout + pr.stderr).strip()
    finally:
        shutil.rmtree(d, ignore_errors=True)


vec = json.load(open(VEC, encoding="utf-8"))
for c in vec["cases"]:
    files = dict(vec["base"]) if c.get("base", True) else {}
    files.update(c.get("files", {}))
    for gone in c.get("remove", []):
        files.pop(gone, None)
    rc, out = run(files)
    if c["expect"] == "ok":
        ok = rc == 0 and out == ""
    else:
        ok = rc == 1 and any(l.startswith("ots-consistent: %s: " % c["expect"]) for l in out.splitlines())
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + "%s %s -> %s" % (c["row"], c["name"], c["expect"]) + ("" if ok else " — rc=%s %s" % (rc, out[:300])))

n, bad = len(results), results.count(False)
print("ots-consistent-405 (%s): %d pass, %d fail, %d run" % (IMPL, n - bad, bad, n))
sys.exit(0 if n and not bad else 1)
