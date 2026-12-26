#!/usr/bin/env python3
"""tests/405/ots-check-405.py — #405 A group: the advisory PR check scripts/ci/ots-check/check-ots-images.sh.

Design docs/design/405-card-ots-design-v8.md §4.2a; trace docs/design/405-card-ots-trace.md row Q1 (T-Q1).
Black box in a scratch git repo, with a fake `gh` first on PATH (the check talks to GitHub only through `gh`).

Contract fixed here (the design leaves the words to the implementation):
  sh scripts/ci/ots-check/check-ots-images.sh <base sha>     (run at the repo root, HEAD = the PR head)
  rc 0 = green; warnings are lines "ots-check: WARN <word>: <detail>" (words: stale, set-not-bumped);
  rc 1 = red, lines "ots-check: RED <word>: <detail>" (words: format, run, artifact, api, consistent, partial).
  gh calls it may make: `gh run view <run> --json headSha,event,headBranch,conclusion,workflowDatabaseId`,
  `gh workflow list --all --limit 500 --json id,path` and `gh run download <run> -n ots-images -D <dir>`.
  The floor is the constant deploy/ots/image .github/workflows/ots-images.yml scripts/ci/ots-build; paths reach git
  as an array with --literal-pathspecs (a floor file literally named '*' must not glob).
Written BEFORE the code (global rule): on main the check does not exist, every case FAILs (negative control).
Zero cases run = FAIL. The consistency step calls scripts/ci/ots-check/ots-images-consistent.sh (its own test:
ots-consistent-405.py); here only one red case depends on it.
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
CHK = os.path.join(ROOT, "scripts", "ci", "ots-check", "check-ots-images.sh")
VEC = json.load(open(os.path.join(HERE, "fixtures", "ots", "consistent-vectors.json"), encoding="utf-8"))
FULL = next(c["files"] for c in VEC["cases"] if c["name"].startswith("four files"))
LEGACY_MANIFEST = next(c["files"] for c in VEC["cases"] if c["name"].startswith("no images.*, IMAGE =="))["ots.manifest"]
results = []

FAKE_GH = r'''#!/usr/bin/env python3
import json, os, shutil, sys
cfg = json.load(open(os.environ["FAKE_GH"]))
a = sys.argv[1:]
if cfg.get("fail"):
    sys.stderr.write("HTTP 502: Bad Gateway\n"); sys.exit(1)
# --json fields real gh accepts (gh 2.108.0 `gh run view --help` / `gh workflow list --help`, 2026-12-20); real gh
# refuses others ('Unknown JSON field: "path"', found on #598). The artifact is named ots-images
# (.github/workflows/ots-images.yml, upload-artifact name:); real gh finds no other name.
RUN_FIELDS = {"attempt", "conclusion", "createdAt", "databaseId", "displayTitle", "event", "headBranch", "headSha",
              "jobs", "name", "number", "startedAt", "status", "updatedAt", "url", "workflowDatabaseId", "workflowName"}
WF_FIELDS = {"id", "name", "path", "state"}
def fields(allowed):
    want = a[a.index("--json") + 1].split(",") if "--json" in a else []
    bad = [f for f in want if f not in allowed]
    if bad:
        sys.stderr.write('Unknown JSON field: "%s"\n' % bad[0]); sys.exit(1)
    return want
WFS = cfg.get("workflows", [{"id": 460408715, "name": "ots-images", "path": ".github/workflows/ots-images.yml", "state": "active"},
                            {"id": 1001, "name": "ci", "path": ".github/workflows/ci.yml", "state": "active"}])
if a[:2] == ["run", "view"]:
    want = fields(RUN_FIELDS)
    print(json.dumps({k: cfg["run"][k] for k in want if k in cfg["run"]})); sys.exit(0)
if a[:2] == ["workflow", "list"]:
    want = fields(WF_FIELDS)
    print(json.dumps([{k: w[k] for k in want if k in w} for w in WFS])); sys.exit(0)
if a[:2] == ["run", "download"]:
    if a[a.index("-n") + 1] != "ots-images":
        sys.stderr.write("no valid artifacts found to download\n"); sys.exit(1)
    d = a[a.index("-D") + 1]; os.makedirs(d, exist_ok=True)
    for k, v in cfg["artifact"].items():
        open(os.path.join(d, k), "w", newline="\n").write(v)
    sys.exit(0)
sys.stderr.write("fake gh: unexpected %r\n" % a); sys.exit(2)
'''


def git(d, *a):
    return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main",
                           "-c", "core.autocrlf=false"] + list(a), cwd=d, check=True, capture_output=True, text=True).stdout.strip()


def write(d, files):
    for k, v in files.items():
        p = os.path.join(d, k)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w", encoding="utf-8", newline="\n") as f:
            f.write(v)


def scenario(name, expect, pr_files, base_files=None, gh=None, extra=None, seed_images=False):
    """base commit (with the source commit = base), then the PR commit; run the check at the PR head"""
    t = tempfile.mkdtemp(prefix="ots-check.")
    try:
        r = os.path.join(t, "repo")
        os.makedirs(r)
        git(r, "init", "-q")
        base = {"deploy/ots/image/Dockerfile": "FROM x@sha256:" + "0" * 64 + "\n", "deploy/ots/image/set": "ots-1.7.13-s1\n",
                ".github/workflows/ots-images.yml": "name: ots-images\n", "scripts/ci/ots-build/fetch-pinned.sh": "#!/bin/sh\n",
                "deploy/ots/ots.manifest": LEGACY_MANIFEST}
        base.update(base_files or {})
        write(r, base)
        git(r, "add", "-A"); git(r, "commit", "-qm", "base")
        bsha = git(r, "rev-parse", "HEAD")
        if seed_images:   # images.* already on main, built at the first commit (images.source commit = it)
            write(r, {k: v.replace("COMMIT", bsha) for k, v in PR_IMGS.items()})
            git(r, "add", "-A"); git(r, "commit", "-qm", "images")
            bsha = git(r, "rev-parse", "HEAD")
        files = {k: v.replace("COMMIT", bsha) for k, v in pr_files.items()}
        write(r, files)
        for k in (extra or {}).get("delete", []):
            os.remove(os.path.join(r, k))
        git(r, "add", "-A"); git(r, "commit", "-qm", "pr", "--allow-empty")
        bindir = os.path.join(t, "bin"); os.makedirs(bindir)
        open(os.path.join(bindir, "gh"), "w", newline="\n").write(FAKE_GH); os.chmod(os.path.join(bindir, "gh"), 0o755)
        cfgp = os.path.join(t, "gh.json")
        g = gh or {}
        g = json.loads(json.dumps(g).replace("COMMIT", bsha))
        json.dump(g, open(cfgp, "w"))
        if not os.path.isfile(CHK):
            rc, out = 127, "check-ots-images.sh missing"
        else:
            env = dict(os.environ, PATH=bindir + os.pathsep + os.environ["PATH"], FAKE_GH=cfgp)
            # the check lives in the real repo; it is run against the scratch repo as cwd
            p = subprocess.run(["sh", CHK, bsha], cwd=r, capture_output=True, text=True, timeout=120, env=env)
            rc, out = p.returncode, (p.stdout + p.stderr).strip()
    finally:
        shutil.rmtree(t, ignore_errors=True)
    kind, word = expect
    lines = out.splitlines()
    if kind == "green":
        ok = rc == 0 and not any(" RED " in l for l in lines) and (word is None or any(l.startswith("ots-check: WARN %s: " % word) for l in lines))
        if word is None:
            ok = ok and not any(" WARN " in l for l in lines)
    else:
        ok = rc == 1 and any(l.startswith("ots-check: RED %s: " % word) for l in lines)
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + "Q1 %s -> %s %s" % (name, kind, word or "") + ("" if ok else " — rc=%s %s" % (rc, out[:300])))


src_ok = FULL["images.source"].replace("d" * 40, "COMMIT")
pr_imgs = dict(FULL, **{"images.source": src_ok})
pr_imgs = {"deploy/ots/" + k: v for k, v in pr_imgs.items()}
PR_IMGS = pr_imgs
art = {k: v for k, v in FULL.items() if k.startswith("images.")}
art["images.source"] = src_ok
run_ok = {"headSha": "COMMIT", "event": "workflow_dispatch", "headBranch": "main", "workflowDatabaseId": 460408715, "conclusion": "success"}
GH_OK = {"run": run_ok, "artifact": art}

scenario("no images.*, legacy tags, nothing changed", ("green", None), {"README.md": "x\n"})
# stale / set-not-bumped: images.* already on main (seed_images), the PR changes the floor
scenario("floor changed, set not bumped -> warnings, not red", ("green", "set-not-bumped"),
         {"deploy/ots/image/Dockerfile": "FROM y@sha256:" + "1" * 64 + "\n"}, seed_images=True)
scenario("floor changed and set bumped -> stale warning, not red", ("green", "stale"),
         {"deploy/ots/image/Dockerfile": "FROM y@sha256:" + "1" * 64 + "\n", "deploy/ots/image/set": "ots-1.7.13-s2\n"}, seed_images=True)
scenario("PR adds images.* from a good main dispatch run", ("green", None), pr_imgs, gh=GH_OK)
bad_art = dict(art, **{"images.sha256": art["images.sha256"].replace("a" * 64, "f" * 64)})
scenario("images.sha256 differs from the run's artifact", ("red", "artifact"), pr_imgs, gh={"run": run_ok, "artifact": bad_art})
scenario("the run is a pull_request run", ("red", "run"), pr_imgs, gh={"run": dict(run_ok, event="pull_request"), "artifact": art})
scenario("the run's headSha is not images.source commit", ("red", "run"), pr_imgs, gh={"run": dict(run_ok, headSha="e" * 40), "artifact": art})
scenario("the run did not succeed", ("red", "run"), pr_imgs, gh={"run": dict(run_ok, conclusion="failure"), "artifact": art})
scenario("the run is another workflow", ("red", "run"), pr_imgs, gh={"run": dict(run_ok, workflowDatabaseId=1001), "artifact": art})
scenario("the run's workflow id is not in the workflow list", ("red", "run"), pr_imgs, gh={"run": dict(run_ok, workflowDatabaseId=7), "artifact": art})
bad_src = dict(pr_imgs, **{"deploy/ots/images.source": src_ok.replace("run=123", "run=12;3")})
scenario("images.source malformed (run not a number)", ("red", "format"), bad_src, gh=GH_OK)
scenario("GitHub API 5xx", ("red", "api"), pr_imgs, gh={"fail": True})
mism = dict(pr_imgs, **{"deploy/ots/ots.manifest": LEGACY_MANIFEST})
scenario("tags in ots.manifest != images.tags (consistency)", ("red", "consistent"), mism, gh=GH_OK)
part = {"deploy/ots/images.sha256": FULL["images.sha256"]}
scenario("images.sha256 without the other three", ("red", "partial"), part, gh=GH_OK)
scenario("a floor file literally named '*' is a floor change like any other (literal pathspec)", ("green", "set-not-bumped"),
         {"deploy/ots/image/*": "literal\n"}, seed_images=True)

n, bad = len(results), results.count(False)
print("ots-check-405: %d pass, %d fail, %d run" % (n - bad, bad, n))
sys.exit(0 if n and not bad else 1)
