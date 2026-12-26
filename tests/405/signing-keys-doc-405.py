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
  4. (#405 drill-root design I-1, I-11) the image roots are judged by scripts/release-sign.params, not by the
     existence of scripts/release-root.fpr (which holds the drill root during the drill and R later):
     - R: a `root <fpr> prod` line -> the row names a file and its fingerprint is <fpr>; no such line -> "not yet";
     - drill root: a `root <fpr> drill` line -> the row names a file and its fingerprint is <fpr> ("in use");
       no such line -> "not yet" (before the drill) or "retired…" (after it); a file or "in use" is then wrong.
Then the negative controls run in the same process on altered copies of the doc and of the params / key files (held
in memory, the repository is not touched, so they work whether or not scripts/release-root.fpr exists): each must
FAIL, and the drill's own states (in use, retired) must PASS. Zero rows checked = FAIL.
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
PARAMS = "scripts/release-sign.params"
ROOT_LINE = re.compile(r"^\s*root\s+([0-9a-f]{64})\s+(prod|drill)\s*(?:#.*)?$", re.M)
ROOT_CLASS = {"R": "prod", "drill root": "drill"}


def rows(text):
    out = []
    for line in text.splitlines():
        cells = [c.strip() for c in line.strip().strip("|").split("|")] if line.startswith("|") else []
        if len(cells) >= 5 and cells[0] not in ("key", "") and not set(cells[0]) <= set("-: "):
            out.append(cells)
    return out


def fpr_of(repo, path, overlay=None):
    root = BM if repo == "Batman" else FW
    if repo == "firmware" and not FW:
        return None, "FW_SRC not set: cannot check firmware:%s" % path
    if repo == "Batman" and overlay and path in overlay:
        if overlay[path] is None:
            return None, "%s:%s does not exist" % (repo, path)
        data = overlay[path].strip()
    else:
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


def roots_of(params_text):
    """{class: [fpr, …]} of the params' `root <fpr> prod|drill` lines"""
    out = {"prod": [], "drill": []}
    for m in ROOT_LINE.finditer(params_text):
        out[m.group(2)].append(m.group(1))
    return out


def check(text, overlay=None):
    """the list of problems in the doc text (empty = good) and how many rows were checked. overlay: {Batman path:
    content or None (absent)} read instead of the repository's files (the negative controls)."""
    bad, n = [], 0
    overlay = overlay or {}
    if PARAMS in overlay:
        params_text = overlay[PARAMS] or ""
    else:
        params_text = open(os.path.join(BM, PARAMS)).read() if os.path.isfile(os.path.join(BM, PARAMS)) else None
    if params_text is None:
        bad.append("%s cannot be read: the roots cannot be judged — never clean" % PARAMS)
        params_text = ""
    roots = roots_of(params_text)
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
            got, err = fpr_of(repo, path, overlay)
            if err:
                bad.append("%s: %s" % (name, err))
            elif got != fp:
                bad.append("%s: %s:%s has fingerprint %s, the doc says %s" % (name, repo, path, got, fp))
        if pub.lower().startswith("not yet") and name not in ROOT_CLASS:
            n += 1                            # counted as before; only the two roots have a rule (below)
        if name in ROOT_CLASS:
            n += 1
            cls, low = ROOT_CLASS[name], pub.lower()
            listed = roots[cls]
            has_file = re.search(r"`(Batman|firmware):", pub) is not None
            if len(listed) > 1:
                bad.append("%s: the params list %d `root … %s` lines (want at most 1)" % (name, len(listed), cls))
            if listed:
                if not has_file or low.startswith(("not yet", "retired")):
                    bad.append("%s: the params list `root %s… %s` but the doc says %r — update the doc"
                               % (name, listed[0][:16], cls, pub[:40]))
                elif fp != listed[0]:
                    bad.append("%s: the doc's fingerprint %s is not the params' `root %s %s`" % (name, fp[:16],
                                                                                                 listed[0][:16], cls))
            else:
                ok = low.startswith("not yet") or (cls == "drill" and low.startswith("retired"))
                if has_file or "in use" in low or not ok:
                    bad.append("%s: the params have no `root … %s` line but the doc says %r — it is %s" % (
                        name, cls, pub[:40], "not yet or retired" if cls == "drill" else "not yet"))
    files = subprocess.run(["git", "-C", BM, "ls-files", "tests/keys/*.pub", "scripts/*.fpr", "feed/**/testdata/*.pub"],
                           capture_output=True, text=True).stdout.split()
    for path, content in overlay.items():
        if path.endswith((".pub", ".fpr")) and path != PARAMS:
            if content is None and path in files:
                files.remove(path)
            elif content is not None and path not in files:
                files.append(path)
    if not files:
        bad.append("git ls-files found no key files (git failed?) — never clean")
    for f in files:
        if f not in named:
            bad.append("%s is in the repository but no row names it" % f)
    if n == 0:
        bad.append("no row was checked")
    return bad, n


def set_row(text, name, pub, fp):
    """the doc with the row of `name` given these public-part and fingerprint cells (None if there is no such row)"""
    for line in text.splitlines():
        cells = [c.strip() for c in line.strip().strip("|").split("|")] if line.startswith("|") else []
        if len(cells) >= 5 and cells[0].strip("*` ") == name:
            return text.replace(line, "| " + " | ".join(cells[:-2] + [pub, fp]) + " |")
    return None


def root_controls(text, results):
    """I-1, I-11: the roots by the params lines (overlays in memory; the repository's files are not touched)"""
    # a neutral start whatever the repository's state (before, during or after the drill): the params without root
    # lines, the doc with both root rows "not yet"
    base = ROOT_LINE.sub("", open(os.path.join(BM, PARAMS)).read())
    f = "d1" * 32
    fpr_file = "scripts/release-root.fpr"
    doc0 = set_row(text, "drill root", "not yet", "—")
    doc0 = doc0 and set_row(doc0, "R", "not yet", "—")
    in_use = doc0 and set_row(doc0, "drill root", "`Batman:%s`" % fpr_file, f)
    retired = doc0 and set_row(doc0, "drill root", "retired (the drill ended; see below)", "—")
    r_in = set_row(in_use, "R", "`Batman:%s`" % fpr_file, f) if in_use else None
    d3 = {PARAMS: base + "root %s drill\n" % f, fpr_file: f + "\n"}
    d4 = {PARAMS: base, fpr_file: None}
    cases = [
        ("the params list `root … drill` while the doc says the drill root is not yet", doc0, d3, True),
        ("the params list `root … prod` while the doc says R is not yet", doc0,
         {PARAMS: base + "root %s prod\n" % f, fpr_file: f + "\n"}, True),
        ("the drill (D3): `root F drill`, release-root.fpr = F, the drill root row names it, R not yet", in_use, d3,
         False),
        ("D3 with the doc's drill root fingerprint not the params' one", in_use and in_use.replace(
            "| %s |" % f, "| %s |" % ("e2" * 32)), dict(d3, **{fpr_file: "e2" * 32 + "\n"}), True),
        ("D3 with R's row naming release-root.fpr (the file is the drill root's, no prod line)", r_in, d3, True),
        ("after the drill (D4): no drill line, the doc still says the drill root is in use", in_use, dict(
            d3, **{PARAMS: base}), True),
        ("after the drill (D4): no drill line, the doc says 'in use' in words", doc0 and set_row(
            doc0, "drill root", "in use (scripts/release-root.fpr)", f), d4, True),
        ("after the drill (D4): no drill line, the drill root row says retired", retired, d4, False),
        ("before the drill: no drill line, release-root.fpr absent, the doc says not yet", doc0, d4, False),
    ]
    for name, altered, overlay, must_fail in cases:
        if altered is None:
            results.append(("I-1 %s" % name, False, ["the row to alter is not in the doc"]))
            continue
        b2, _ = check(altered, overlay)
        if must_fail:
            results.append(("I-1 negative control: %s -> FAIL" % name, bool(b2), b2[:1] or ["the checker found nothing"]))
        else:
            results.append(("I-1 %s -> PASS" % name, not b2, b2[:2]))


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
            ("K_test's file left out of its row", text.replace(k_row, k_row.replace("`Batman:tests/keys/K_test.pub`", "—")) if k_row else None)):
        if altered is None:
            results.append(("negative control: %s" % name, False, ["the row to alter is not in the doc"]))
            continue
        b2, _ = check(altered)
        results.append(("negative control: %s -> FAIL" % name, bool(b2), b2[:1] or ["the checker found nothing"]))
    root_controls(text, results)
    host_rows(text, results)
    bad_n = 0
    for name, ok, why in results:
        print("%s %s%s" % ("PASS" if ok else "FAIL", name if name[:3] in ("DK-", "CK-", "DOC") else "B-D1 " + name,
                             "" if ok else " -> " + "; ".join(why)))
        bad_n += not ok
    print("signing-keys-doc-405: %d pass, %d fail (rows %d)" % (len(results) - bad_n, bad_n, len(rs)))
    sys.exit(1 if bad_n else 0)


# ---- #405 B signing host (design v7): rows DK-1d, CK-1c, DOC-1 of the signing-host table (private records
# repository). Written BEFORE the change; negative control on d74f3e62: signing-keys-doc-405.pre-host-d74f3e62.txt.
# GitHub's published SSH host key fingerprints (docs.github.com, "GitHub's SSH key fingerprints"):
GITHUB_FPRS = {"ssh-rsa": "uNiVztksCsDhcc0u9e8BujQXVUpKZIDTMczCvj3tD2s",
               "ecdsa-sha2-nistp256": "p2QAMXNIC1TJYWeIOttrVc98/R1BUFWu3/LiyKgUfQM",
               "ssh-ed25519": "+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU"}


def known_hosts_fprs(text):
    """{key type: SHA256 fingerprint (OpenSSH form, no padding)} of a known_hosts file; None if a line is not
    'github.com <type> <base64>' (comments and blank lines aside)"""
    import base64
    out = {}
    for line in text.splitlines():
        if not line.strip() or line.startswith("#"):
            continue
        f = line.split()
        if len(f) != 3 or f[0] != "github.com":
            return None
        try:
            blob = base64.b64decode(f[2], validate=True)
        except ValueError:
            return None
        out[f[1]] = base64.b64encode(hashlib.sha256(blob).digest()).decode().rstrip("=")
    return out


def host_rows(text, results):
    # DK-1d is deferred in this release (option C, owner 2026-12-26: the pinned GitHub host key comes with the
    # signing host's deploy key; #115): kept below, not run, printed as DEFERRED (not a pass)
    print("DEFERRED DK-1d scripts/github-known-hosts holds GitHub's published keys (#115)")
    kh = os.path.join(BM, "scripts", "github-known-hosts")
    if False and not os.path.isfile(kh):
        results.append(("DK-1d scripts/github-known-hosts holds GitHub's published keys, github.com only", False,
                        ["the file does not exist"]))
    elif False:
        got = known_hosts_fprs(open(kh).read())
        results.append(("DK-1d scripts/github-known-hosts holds GitHub's published keys, github.com only",
                        got == GITHUB_FPRS, ["got %s" % got]))
        bad = known_hosts_fprs(open(kh).read().replace("github.com ", "github.com.evil ", 1))
        results.append(("DK-1d negative control: another host name -> not accepted", bad != GITHUB_FPRS, ["accepted"]))
    sec = text.split("- **Fingerprint formats.**", 1)[-1].split("## Keys", 1)[0]
    results.append(("CK-1c the doc's fingerprint formats say a K is shown as 16 groups of 4 hex digits",
                    "65-byte P-256 point" in sec and "16 groups of 4" in sec, ["section: %r" % sec.strip()[:200]]))
    how = text.split("## How K is made", 1)[-1].split("\n## ", 1)[0] if "## How K is made" in text else ""
    for name, ok in (("K is made by `release-sign.sh k-setup`", "k-setup" in how),
                     ("the key's OTP interface is turned off first (`ykman config usb --disable OTP`)",
                      "ykman config usb --disable OTP" in how),
                     ("and a configuration lock code is set (`ykman config set-lock-code`)",
                      "set-lock-code" in how),
                     ("the doc no longer tells you to generate K with yubico-piv-tool", "-a generate" not in how)):
        results.append(("DOC-1 How K is made: " + name, ok, ["section: %r" % how.strip()[:160]]))


if __name__ == "__main__":
    main()
