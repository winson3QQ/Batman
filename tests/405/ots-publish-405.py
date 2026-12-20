#!/usr/bin/env python3
"""tests/405/ots-publish-405.py — #405 A group: the publish script scripts/ots-images-publish.sh (T-P1).

Design docs/design/405-card-ots-design-v8.md §4.2; trace docs/design/405-card-ots-trace.md row P1.
Black box, with a fake `gh` first on PATH that plays GitHub (the run, its two artifacts, the attestations) and the
Batman-P releases. Every gh call is logged; the cases assert on the result AND on which calls were (not) made.

Contract fixed here (the design leaves the words to the implementation):
  sh scripts/ots-images-publish.sh <run id> <out dir>
  token: the file $OTS_PUBLISH_TOKEN_FILE (default ~/.config/batman/ots-publish.token), mode 0600, read into GH_TOKEN
  rc 0 = published; last line "ots-publish: done <set>"; <out>/ots/<set>/ holds the three SBOMs and the four list
       files (for the owner to commit to Batman-P), <out>/pr2/ holds images.sha256/.size/.tags/.source and tag.txt
  rc 1 = stopped, one line "ots-publish: STOP <word>: <detail>" (words: token, gh, run, download, format, sha, sbom,
       attest, api, release-differs), printable characters only; gh older than 2.63.1 (CVE-2024-54132) -> STOP gh; nothing uploaded, created or deleted after a STOP before the upload step
  gh calls: run view, workflow list, run download (-n ots-images / -n ots-sbom), attestation verify, release view / download /
  create / upload / delete-asset. Never a call that writes repository contents (no `gh api`, no git).
  OTS_PUBLISH_PART_BYTES (test knob, default 1.9 GiB): a .tar.gz over it goes up as .tar.gz.partNN.
Written BEFORE the code (global rule): on main the script does not exist, every case FAILs (negative control).
Zero cases run = FAIL.
"""
import gzip
import hashlib
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
PUB = os.path.join(ROOT, "scripts", "ots-images-publish.sh")
B, P = "winson3QQ/Batman", "winson3QQ/Batman-P"
WF = ".github/workflows/ots-images.yml"
RUN = "50550346296"
COMMIT = "43adff82" + "a" * 32
SET = "ots-1.7.13-s1"
TAGS = ["batman/ots:1.7.13-arm64-s1", "imresamu/postgis:18-3.6", "rabbitmq:4.3.6"]
results = []

FAKE_GH = r'''#!/usr/bin/env python3
import hashlib, json, os, shutil, sys
S = os.environ["FAKE_GH"]
st = json.load(open(S))
a = sys.argv[1:]
st["log"].append(a)
def save(): json.dump(st, open(S, "w"))
if a == ["--version"]:
    print("gh version %s (2026-04-22)" % st.get("gh_version", "2.91.0")); save(); sys.exit(0)
def die(msg, rc=1):
    save(); sys.stderr.write(msg + "\n"); sys.exit(rc)
def opt(name):
    return a[a.index(name) + 1] if name in a else None
if a and a[0] in st.get("fail5xx", []):
    die("HTTP 502: Bad Gateway (https://api.github.com/)")
# the --json fields real gh accepts (gh 2.108.0 `gh run view --help` / `gh workflow list --help`, 2026-12-20);
# any other field is refused as real gh does ('Unknown JSON field: "path"' was found on the first real run)
RUN_FIELDS = {"attempt", "conclusion", "createdAt", "databaseId", "displayTitle", "event", "headBranch", "headSha",
              "jobs", "name", "number", "startedAt", "status", "updatedAt", "url", "workflowDatabaseId", "workflowName"}
WF_FIELDS = {"id", "name", "path", "state"}
def fields(allowed):
    want = (opt("--json") or "").split(",")
    bad = [f for f in want if f not in allowed]
    if bad: die('Unknown JSON field: "%s"' % bad[0])
    return want
if a[:2] == ["run", "view"]:
    if opt("--repo") != "winson3QQ/Batman": die("wrong repo", 2)
    want = fields(RUN_FIELDS)
    print(json.dumps({k: st["run"][k] for k in want if k in st["run"]})); save(); sys.exit(0)
if a[:2] == ["workflow", "list"]:
    if opt("--repo") != "winson3QQ/Batman": die("wrong repo", 2)
    want = fields(WF_FIELDS)
    print(json.dumps([{k: w[k] for k in want if k in w} for w in st["workflows"]])); save(); sys.exit(0)
if a[:2] == ["run", "download"]:
    if opt("--repo") != "winson3QQ/Batman": die("wrong repo", 2)
    src = st["artifacts"].get(opt("-n"))
    if src is None: die("no artifact matches")
    d = opt("-D"); os.makedirs(d, exist_ok=True)
    for f in os.listdir(src): shutil.copy(os.path.join(src, f), d)
    save(); sys.exit(0)
if a[:2] == ["attestation", "verify"]:
    f = a[2]
    want = {"--repo": "winson3QQ/Batman", "--signer-workflow": "winson3QQ/Batman/.github/workflows/ots-images.yml",
            "--source-ref": "refs/heads/main", "--source-digest": st["run"]["headSha"]}
    bad = [k for k, v in want.items() if opt(k) != v] + ([] if "--deny-self-hosted-runners" in a else ["--deny"])
    if bad: die("fake gh: attestation flags wrong %r" % bad, 2)
    if os.path.basename(f) in st.get("attest_fail", []): die("verification failed: no matching attestation")
    st["verified"].append(os.path.basename(f)); save(); sys.exit(0)
if a[0] == "release":
    if opt("--repo") != "winson3QQ/Batman-P": die("wrong repo", 2)
    tag = a[2]; rel = st["releases"].get(tag)
    if a[1] == "view":
        if rel is None: die("release not found")
        print(json.dumps({"assets": [{"name": n, "state": x["state"], "size": x["size"]} for n, x in rel.items()]}))
        save(); sys.exit(0)
    if a[1] == "create":
        if rel is not None: die("a release with the same tag name already exists")
        st["releases"][tag] = {}; rel = st["releases"][tag]
        files = [x for x in a[3:] if os.path.isfile(x)]
    elif a[1] == "upload":
        if rel is None: die("release not found")
        files = [x for x in a[3:] if not x.startswith("-") and x not in ("winson3QQ/Batman-P",)]
    elif a[1] == "download":
        n = opt("-p"); d = opt("-D")
        if rel is None or n not in rel: die("no assets match the file pattern")
        os.makedirs(d, exist_ok=True); open(os.path.join(d, n), "w", newline="").write(rel[n]["text"]); save(); sys.exit(0)
    elif a[1] == "delete-asset":
        n = a[3]
        if rel is None or n not in rel: die("asset not found")
        del rel[n]; save(); sys.exit(0)
    else:
        die("fake gh: unexpected %r" % a, 2)
    for f in files:
        n = os.path.basename(f)
        if n in rel: die("asset under the same name already exists: " + n)
        b = open(f, "rb").read()
        rel[n] = {"state": "uploaded", "size": len(b), "sha": hashlib.sha256(b).hexdigest(),
                  "text": b.decode() if len(b) < 4096 and n.startswith("images.") else ""}
    save(); sys.exit(0)
die("fake gh: unexpected %r" % a, 2)
'''


def edit(path, fn):
    """read, then write (open(.., "w") inside the same expression would truncate before the read)"""
    with open(path, encoding="utf-8") as f:
        txt = f.read()
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write(fn(txt))


def first_sbom(s):
    return os.path.join(s, sorted(os.listdir(s))[0])


def sha(b):
    return hashlib.sha256(b).hexdigest()


def tarname(t):
    return t.lower().replace("/", "_").replace(":", "_") + ".tar"


def make_build(d, tar_sizes=(3000, 2000, 1000)):
    """the two artifacts as the build job writes them: images/ and sbom/"""
    img, sb = os.path.join(d, "a-images"), os.path.join(d, "a-sbom")
    os.makedirs(img); os.makedirs(sb)
    rows, size = [], 0
    for t, n in zip(TAGS, tar_sizes):
        b = os.urandom(n)   # random: the .gz is about as big as the tar, so the part-size case really splits
        open(os.path.join(img, tarname(t)), "wb").write(b)
        rows.append((tarname(t), sha(b)))
        size += n
        bom = {"bomFormat": "CycloneDX", "specVersion": "1.6",
               "metadata": {"component": {"name": tarname(t), "version": SET},
                            "properties": [{"name": "batman:tar-sha256", "value": sha(b)}]}}
        json.dump(bom, open(os.path.join(sb, "sbom-" + tarname(t)[:-4] + ".cdx.json"), "w"))
    rows.sort(key=lambda r: r[0])
    w = lambda n, s: open(os.path.join(img, n), "w", newline="\n").write(s)
    w("images.sha256", "".join("%s  %s\n" % (h, n) for n, h in rows))
    w("images.size", "%d\n" % size)
    w("images.tags", "".join(t + "\n" for t in sorted(TAGS)))
    w("images.source", "set=%s run=%s attempt=1 commit=%s runner=ubuntu24/20261214.1 engine=27.3.1 engine_sha256=%s\n"
      % (SET, RUN, COMMIT, "4da6a6c7" + "0" * 56))
    return img, sb


def scenario(name, expect_rc, word=None, mutate=None, state_mut=None, env_extra=None, token_mode=0o600, check=None):
    t = tempfile.mkdtemp(prefix="ots-publish.")
    try:
        img, sb = make_build(t)
        bindir = os.path.join(t, "bin"); os.makedirs(bindir)
        g = os.path.join(bindir, "gh")
        open(g, "w", newline="\n").write(FAKE_GH); os.chmod(g, 0o755)
        st = {"log": [], "verified": [], "releases": {},
              "run": {"headSha": COMMIT, "event": "workflow_dispatch", "headBranch": "main", "workflowDatabaseId": 460408715,
                      "workflowName": "ots-images", "conclusion": "success", "attempt": 1, "status": "completed"},
              "workflows": [{"id": 460408715, "name": "ots-images", "path": WF, "state": "active"},
                            {"id": 1001, "name": "ci", "path": ".github/workflows/ci.yml", "state": "active"}],
              "artifacts": {"ots-images": img, "ots-sbom": sb}}
        if mutate:
            mutate(img, sb)
        if state_mut:
            state_mut(st, img)
        sf = os.path.join(t, "gh.json"); json.dump(st, open(sf, "w"))
        tok = os.path.join(t, "token"); open(tok, "w").write("github_pat_fake\n"); os.chmod(tok, token_mode)
        out = os.path.join(t, "out")
        env = dict(os.environ, PATH=bindir + os.pathsep + os.environ["PATH"], FAKE_GH=sf, OTS_PUBLISH_TOKEN_FILE=tok,
                   HOME=t)
        env.pop("GH_TOKEN", None)
        env.update(env_extra or {})
        if not os.path.exists(PUB):
            results.append((name, False, "script missing: " + PUB)); return
        p = subprocess.run(["sh", PUB, RUN, out], env=env, capture_output=True, text=True, timeout=300)
        st = json.load(open(sf))
        text = p.stdout + p.stderr
        ok, why = True, ""
        if p.returncode != expect_rc:
            ok, why = False, "rc %d want %d" % (p.returncode, expect_rc)
        elif word and ("ots-publish: STOP %s:" % word) not in text:
            ok, why = False, "no 'STOP %s:' line" % word
        writes = [c for c in st["log"] if c[:1] == ["api"] or c[:2] in (["repo", "clone"],)]
        if ok and writes:
            ok, why = False, "repo-content write calls: %r" % writes
        if ok and expect_rc != 0 and word != "release-differs" and word != "api-release":
            bad = [c for c in st["log"] if c[:2] in (["release", "create"], ["release", "upload"], ["release", "delete-asset"])]
            if bad and word not in ("api-upload",):
                ok, why = False, "release changed after a STOP: %r" % bad
        if ok and check:
            r = check(st, out, text, img)
            if r:
                ok, why = False, r
        results.append((name, ok, why if not ok else ""))
        if not ok:
            sys.stdout.write("---- %s output:\n%s\n" % (name, text[-1500:]))
    finally:
        shutil.rmtree(t, ignore_errors=True)


def rel_names(st):
    return sorted(st["releases"].get(SET, {}).keys())


def chk_happy(st, out, text, img):
    names = rel_names(st)
    want = sorted([tarname(x) + ".gz" for x in TAGS] + ["images.sha256", "images.size", "images.tags", "images.source"])
    if names != want:
        return "release assets %r want %r" % (names, want)
    if "ots-publish: done " + SET not in text:
        return "no done line"
    od = os.path.join(out, "ots", SET)
    got = sorted(os.listdir(od)) if os.path.isdir(od) else []
    w2 = sorted(["images.sha256", "images.size", "images.tags", "images.source"] +
                ["sbom-" + tarname(x)[:-4] + ".cdx.json" for x in TAGS])
    if got != w2:
        return "ots/<set>/ has %r want %r" % (got, w2)
    for f in ("images.sha256", "images.tags"):
        if open(os.path.join(od, f), "rb").read() != open(os.path.join(img, f), "rb").read():
            return f + " not byte-identical"
    tg = os.path.join(out, "pr2", "tag.txt")
    if not os.path.isfile(tg) or "batman/ots:1.7.13-arm64-s1" not in open(tg).read():
        return "pr2/tag.txt missing or without the new tag"
    v = sorted(st["verified"])
    wv = sorted([tarname(x) for x in TAGS] + ["images.sha256", "images.size", "images.tags", "images.source"] +
                ["sbom-" + tarname(x)[:-4] + ".cdx.json" for x in TAGS])
    if v != wv:
        return "attestation verified %r want %r" % (v, wv)
    if any(c[:2] == ["release", "delete-asset"] for c in st["log"]):
        return "deleted an asset on a fresh release"
    return ""


def chk_parts(st, out, text, img):
    names = rel_names(st)
    big = tarname(TAGS[0]) + ".gz"
    parts = [n for n in names if n.startswith(big + ".part")]
    if big in names or len(parts) < 2:
        return "big tar not split: %r" % names
    if sorted(parts) != ["%s.part%02d" % (big, i) for i in range(len(parts))]:
        return "part names %r" % parts
    return ""


def chk_only_missing(st, out, text, img):
    ups = [c for c in st["log"] if c[:2] == ["release", "upload"]]
    up_names = sorted(os.path.basename(x) for c in ups for x in c[3:] if x != P and not x.startswith("-")
                      and (os.sep in x or "/" in x))
    if up_names != [tarname(TAGS[2]) + ".gz"]:
        return "uploaded %r, want only the missing one" % up_names
    if any(c[:2] in (["release", "delete-asset"], ["release", "create"]) for c in st["log"]):
        return "deleted or re-created on an existing release"
    return ""


def chk_differs(st, out, text, img):
    if any(c[:2] in (["release", "delete-asset"], ["release", "upload"], ["release", "create"]) for c in st["log"]):
        return "touched a release whose images.sha256 differs"
    return ""


def chk_partial(st, out, text, img):
    dels = [c[3] for c in st["log"] if c[:2] == ["release", "delete-asset"]]
    if dels != [tarname(TAGS[1]) + ".gz"]:
        return "deleted %r, want only the unfinished asset" % dels
    if st["releases"][SET].get(tarname(TAGS[1]) + ".gz", {}).get("state") != "uploaded":
        return "unfinished asset not re-uploaded"
    return ""


def existing(st, img, drop=(), partial=(), sha_text=None):
    rel = {}
    for n in [tarname(x) + ".gz" for x in TAGS] + ["images.sha256", "images.size", "images.tags", "images.source"]:
        if n in drop:
            continue
        txt = open(os.path.join(img, n)).read() if n.startswith("images.") else ""
        if n == "images.sha256" and sha_text is not None:
            txt = sha_text
        rel[n] = {"state": "starter" if n in partial else "uploaded", "size": 10, "sha": "", "text": txt}
    st["releases"][SET] = rel


def main():
    scenario("fresh release: verify all, create, upload tars.gz + four lists, print ots/<set>/ and pr2", 0, check=chk_happy)
    scenario("token file 0644 -> STOP token", 1, "token", token_mode=0o644)
    scenario("run is a push, not a dispatch -> STOP run", 1, "run",
             state_mut=lambda st, i: st["run"].update(event="push"))
    scenario("run not on main -> STOP run", 1, "run", state_mut=lambda st, i: st["run"].update(headBranch="feature"))
    scenario("run of another workflow -> STOP run", 1, "run",
             state_mut=lambda st, i: st["run"].update(workflowDatabaseId=1001))
    scenario("run's workflow id not in the workflow list -> STOP run", 1, "run",
             state_mut=lambda st, i: st["run"].update(workflowDatabaseId=7))
    scenario("run did not succeed -> STOP run", 1, "run", state_mut=lambda st, i: st["run"].update(conclusion="failure"))
    scenario("images.source commit != headSha -> STOP run", 1, "run",
             state_mut=lambda st, i: st["run"].update(headSha="b" * 40))
    scenario("images.source run != the run asked -> STOP run", 1, "run",
             mutate=lambda i, s: edit(os.path.join(i, "images.source"), lambda x: x.replace("run=" + RUN, "run=1")))
    scenario("images.source malformed (shell in runner) -> STOP format", 1, "format",
             mutate=lambda i, s: edit(os.path.join(i, "images.source"), lambda x: x.replace("runner=ubuntu24", "runner=$(id)")))
    scenario("images.sha256 malformed -> STOP format", 1, "format",
             mutate=lambda i, s: open(os.path.join(i, "images.sha256"), "a").write("zz  ../x.tar\n"))
    scenario("a tar does not match images.sha256 -> STOP sha", 1, "sha",
             mutate=lambda i, s: open(os.path.join(i, tarname(TAGS[1])), "ab").write(b"x"))
    scenario("an extra tar not in images.sha256 -> STOP sha", 1, "sha",
             mutate=lambda i, s: open(os.path.join(i, "extra.tar"), "wb").write(b"x"))
    scenario("an SBOM names another hash -> STOP sbom", 1, "sbom",
             mutate=lambda i, s: edit(first_sbom(s), lambda x: x.replace(
                 json.loads(x)["metadata"]["properties"][0]["value"], "c" * 64)))
    scenario("an SBOM missing -> STOP sbom", 1, "sbom", mutate=lambda i, s: os.remove(first_sbom(s)))
    scenario("an SBOM with the wrong set -> STOP sbom", 1, "sbom",
             mutate=lambda i, s: edit(first_sbom(s), lambda x: x.replace(SET, "ots-1.7.13-s9")))
    scenario("attestation of a tar fails -> STOP attest", 1, "attest",
             state_mut=lambda st, i: st.update(attest_fail=[tarname(TAGS[2])]))
    scenario("attestation of images.tags fails -> STOP attest", 1, "attest",
             state_mut=lambda st, i: st.update(attest_fail=["images.tags"]))
    scenario("attestation of an SBOM fails -> STOP attest", 1, "attest",
             state_mut=lambda st, i: st.update(attest_fail=["sbom-rabbitmq_4.3.6.cdx.json"]))
    scenario("gh 2.63.0 (before the CVE-2024-54132 fix) -> STOP gh, nothing downloaded", 1, "gh",
             state_mut=lambda st, i: st.update(gh_version="2.63.0"),
             check=lambda st, o, t, i: "downloaded" if any(c[:2] == ["run", "download"] for c in st["log"]) else "")
    scenario("gh 2.63.1 is enough", 0, state_mut=lambda st, i: st.update(gh_version="2.63.1"), check=chk_happy)
    scenario("an escape sequence in a file name never reaches the terminal", 1, "sha",
             mutate=lambda i, s: open(os.path.join(i, "x\x1b[2Jy.tar"), "wb").write(b"x"),
             check=lambda st, o, t, i: "ESC printed" if "\x1b" in t else "")
    scenario("5xx on run view -> STOP api", 1, "api", state_mut=lambda st, i: st.update(fail5xx=["run"]))
    scenario("5xx on attestation -> STOP attest", 1, "attest", state_mut=lambda st, i: st.update(fail5xx=["attestation"]))
    scenario("5xx on release view -> STOP api, nothing created", 1, "api",
             state_mut=lambda st, i: st.update(fail5xx=["release"]))
    scenario("a .tar.gz over the part size goes up as .partNN", 0, check=chk_parts,
             env_extra={"OTS_PUBLISH_PART_BYTES": "1500"},
             mutate=lambda i, s: None)
    scenario("release exists, same images.sha256, one tar.gz missing -> upload only it", 0, check=chk_only_missing,
             state_mut=lambda st, i: existing(st, i, drop=[tarname(TAGS[2]) + ".gz"]))
    scenario("release exists with another images.sha256 -> STOP release-differs, nothing touched", 1, "release-differs",
             check=chk_differs, state_mut=lambda st, i: existing(st, i, sha_text="d" * 64 + "  x.tar\n"))
    scenario("release exists, one asset not 'uploaded' -> delete only it and re-upload", 0, check=chk_partial,
             state_mut=lambda st, i: existing(st, i, partial=[tarname(TAGS[1]) + ".gz"]))
    n = len(results); bad = [r for r in results if not r[1]]
    for name, ok, why in results:
        print("%s %s%s" % ("PASS" if ok else "FAIL", name, (" -> " + why) if why else ""))
    print("ots-publish-405: %d pass, %d fail, %d run" % (n - len(bad), len(bad), n))
    sys.exit(0 if n > 0 and not bad else 1)


if __name__ == "__main__":
    main()
