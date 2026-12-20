#!/usr/bin/env python3
"""tests/405/signing-keys-doc-405.py (DC) — #405 B group, trace row B-D1: docs/signing-keys.md lists every key once
and its public part matches the files in the repositories.

The doc's key table: one row per key, cells `| name | … | public part | fingerprint |` where "public part" is either
`Batman:<path>` / `firmware:<path>` in backticks, or "not yet" (the key does not exist yet), or "none (…)". Rules:
  1. every key the B group design names has exactly one row (REQUIRED below);
  2. a row with a file: the file exists; the fingerprint cell equals sha256 of the 65-byte point (.pub, hex) or the
     file's content (.fpr); firmware files need FW_SRC (a checkout) — without it the check FAILs, never skips;
  3. every public key or fingerprint file in Batman (tests/keys/*.pub, scripts/*.fpr, feed/**/testdata/*.pub) is
     named by some row;
  4. a "not yet" row's file does not exist yet (scripts/release-root.fpr): when it appears the doc must change.
Then the negative controls run in the same process on altered copies of the doc (a row removed, a fingerprint
changed, a file left out): each must FAIL. Zero rows checked = FAIL.
"""
import hashlib
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
FW = os.environ.get("FW_SRC", "")
DOC = os.path.join(BM, "docs", "signing-keys.md")
REQUIRED = ["dev boot key", "production boot key", "T", "K_test", "other", "drill root", "drill K", "R", "E", "K",
            "organisation root CA"]
NOT_YET_FILES = {"R": "scripts/release-root.fpr", "drill root": "scripts/release-root.fpr"}


def rows(text):
    out = []
    for line in text.splitlines():
        cells = [c.strip() for c in line.strip().strip("|").split("|")] if line.startswith("|") else []
        if len(cells) >= 5 and cells[0] not in ("key", "") and not set(cells[0]) <= set("-: "):
            out.append(cells)
    return out


def fpr_of(repo, path):
    root = BM if repo == "Batman" else FW
    if repo == "firmware" and not FW:
        return None, "FW_SRC not set: cannot check firmware:%s" % path
    f = os.path.join(root, path)
    if not os.path.isfile(f):
        return None, "%s:%s does not exist" % (repo, path)
    data = open(f).read().strip()
    if path.endswith(".pub") and re.fullmatch(r"04[0-9a-f]{128}", data):
        return hashlib.sha256(bytes.fromhex(data)).hexdigest(), None
    if path.endswith(".fpr") and re.fullmatch(r"[0-9a-f]{64}", data):
        return data, None
    if path.endswith(".pub") and "BEGIN PUBLIC KEY" in data:
        der = subprocess.run(["openssl", "pkey", "-pubin", "-outform", "DER"], input=data.encode(), capture_output=True)
        if der.returncode:
            return None, "%s:%s: openssl cannot read it" % (repo, path)
        return hashlib.sha256(der.stdout).hexdigest(), None
    return None, "%s:%s is neither a hex point, a PEM public key nor a fingerprint" % (repo, path)


def check(text):
    """the list of problems in the doc text (empty = good) and how many rows were checked"""
    bad, n = [], 0
    rs = rows(text)
    names = [r[0].strip("*` ") for r in rs]
    for k in REQUIRED:
        c = names.count(k)
        if c != 1:
            bad.append("key %r has %d rows (want 1)" % (k, c))
    named = set()
    for r in rs:
        name, pub, fp = r[0].strip("*` "), r[-2], r[-1].strip("` ")
        for m in re.finditer(r"`(Batman|firmware):([^`]+)`", pub):
            n += 1
            repo, path = m.group(1), m.group(2)
            if repo == "Batman":
                named.add(path)
            got, err = fpr_of(repo, path)
            if err:
                bad.append("%s: %s" % (name, err))
            elif got != fp:
                bad.append("%s: %s:%s has fingerprint %s, the doc says %s" % (name, repo, path, got, fp))
        if pub.lower().startswith("not yet"):
            n += 1
            f = NOT_YET_FILES.get(name)
            if f and os.path.exists(os.path.join(BM, f)):
                bad.append("%s: the doc says 'not yet' but %s exists — update the doc" % (name, f))
    files = subprocess.run(["git", "-C", BM, "ls-files", "tests/keys/*.pub", "scripts/*.fpr", "feed/**/testdata/*.pub"],
                           capture_output=True, text=True).stdout.split()
    if not files:
        bad.append("git ls-files found no key files (git failed?) — never clean")
    for f in files:
        if f not in named:
            bad.append("%s is in the repository but no row names it" % f)
    if n == 0:
        bad.append("no row was checked")
    return bad, n


def main():
    if not os.path.isfile(DOC):
        print("FAIL B-D1 docs/signing-keys.md does not exist")
        print("signing-keys-doc-405: 0 pass, 1 fail")
        sys.exit(1)
    text = open(DOC, encoding="utf-8").read()
    results = []
    bad, n = check(text)
    results.append(("the doc as committed: every key once, every file matches (%d checked)" % n, not bad, bad))
    # negative controls on altered copies
    rs = rows(text)
    t_row = next((l for l in text.splitlines() if l.startswith("|") and "`Batman:tests/keys/T.pub`" in l), None)
    k_row = next((l for l in text.splitlines() if l.startswith("|") and "`Batman:tests/keys/K_test.pub`" in l), None)
    for name, altered in (
            ("the row of T removed", text.replace(t_row + "\n", "") if t_row else None),
            ("K_test's fingerprint changed", text.replace(k_row, re.sub(r"[0-9a-f]{64}", "0" * 64, k_row)) if k_row else None),
            ("K_test's file left out of its row", text.replace(k_row, k_row.replace("`Batman:tests/keys/K_test.pub`", "—")) if k_row else None),
            ("the drill root's row says not yet while scripts/release-root.fpr exists",
             None if os.path.exists(os.path.join(BM, "scripts/release-root.fpr")) else "PLANT")):
        if altered == "PLANT":   # plant the file for this one check, then remove it
            f = os.path.join(BM, "scripts/release-root.fpr")
            open(f, "w").write("0" * 64 + "\n")
            try:
                b2, _ = check(text)
            finally:
                os.remove(f)
            results.append(("negative control: %s -> FAIL" % name, bool(b2), b2[:1] or ["the checker found nothing"]))
            continue
        if altered is None:
            results.append(("negative control: %s" % name, False, ["the row to alter is not in the doc"]))
            continue
        b2, _ = check(altered)
        results.append(("negative control: %s -> FAIL" % name, bool(b2), b2[:1] or ["the checker found nothing"]))
    bad_n = 0
    for name, ok, why in results:
        print("%s B-D1 %s%s" % ("PASS" if ok else "FAIL", name, "" if ok else " -> " + "; ".join(why)))
        bad_n += not ok
    print("signing-keys-doc-405: %d pass, %d fail (rows %d)" % (len(results) - bad_n, bad_n, len(rs)))
    sys.exit(1 if bad_n else 0)


if __name__ == "__main__":
    main()
