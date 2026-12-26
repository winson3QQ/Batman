#!/usr/bin/env python3
"""tests/405/rs-b-405.py (RB) — #405 B group: the signing flow of scripts/release-sign.sh (records, interruptions,
root classes, the tool and environment checks). Trace: the B group table in the private records repository, rows
B-C*, B-L*, B-V*, B-Y*, B-S*, B-G3, B-I3, B-I5, B-I6, B-O*, B-F1; and of the signing-host table (design v7): ORD-*, TK-1*,
H-12*, PV-13b/c, PV-15*, SEAM-*, HP-1*, EV-1*, R0-LIB, C-1..C-3; H-1d, H-11, H-15, H-16, R0-KHa are deferred in this
release (option C; see the block before CASES). Written BEFORE the code (global rule); the
negative controls are recorded in tests/405/rs-b-405.*.txt.

Each case builds a fresh fixture (tests/405/rs_fixture.py with records=git tool_in_pin=1: a bare records.git plays
the private records repository, the pinned Batman commit carries this tree's tool) and runs a COPY of this tree's
scripts/release-sign.sh + scripts/lib from a Linux temp dir (so file modes are real), with HOME = a temp home.

Contract fixed here (the design gives the structure; the words are fixed by this test):
  store       $HOME/.batman-release (prod and --signer test) / $HOME/.batman-release-drill (--drill); in it:
              lock, sign.log (piv), pending/<v>/ (format, pin, branch, manifest.cbor, entry.json, records/…, DONE),
              quarantine/<v>/, tmp/
  tools       release-sign.sh runs Python as `env -i HOME=… PATH=$HOME/.batman-release/bin:/usr/bin:/bin:
              /usr/sbin:/sbin LANG=C <python> -I …`; <python> = $HOME/.batman-release/venv/bin/python if it exists, else
              python3 on that PATH. gh and yubico-piv-tool are found on that PATH (no RELEASE_SIGN_GH).
  intent      records clone (git, branch main; drill: branch drill): intents/<v> = "<v> <digest> <fw commit>\\n",
              committed and pushed to origin before the key is used; digest = sha256 of S's payload (fields 1-4, 8, 9)
  out         <--out>/<v>/manifest.cbor
  modes       sign (as today, plus --drill); --complete --records <clone> [--out DIR] [--quarantine <v>];
              fetch --run <id> --to <new dir>.noindex: `gh api repos/winson3QQ/firmware/actions/runs/<id>` must say
              that repository, workflow_dispatch, head_branch main, path .github/workflows/release-build.yml,
              completed / success — nothing is downloaded otherwise (rc 1); then `gh run download <id> --repo
              winson3QQ/firmware -n release-ekh-bcm2711 -D <dir>`; the dir must then hold exactly the six files, each
              a regular file (rc 1 otherwise). --to must not exist and must end in .noindex
  rc / words  0 signed; 1 "release-sign: REFUSE <word>: …"; 2 "release-sign: NOTHING TO CHECK: …". Words:
              I1 version prepared for other content · I2 intents/<v> changed in history (version burned) · I3 intent
              not stored remotely, not signed · I4 records clone not clean / not pushed / not on its branch · I5
              origin/main is not a descendant of the last fetch · P1 an unfinished record bundle, run --complete ·
              R0 the running tool is not the pinned one · R10 already signed · R12 key / root class
  test seams  --signer test only (release-sign.sh passes them through env -i only then; piv refuses to start when
              any is set): RELEASE_SIGN_FAIL_AT=<point> ends the process with os._exit(9) at that point (after-intent,
              after-sign, after-bundle-tmp, after-done, after-out, after-releases, after-jsonl);
              RELEASE_SIGN_TRACE_READS=<file> appends one line per image read (rsread call);
              RELEASE_SIGN_TRACE_GATES=<file> appends one line per firmware gate run;
              RELEASE_SIGN_NET_TIMEOUT=<s> replaces the 120 s limit on gh and git (B-L2)
  failures    gh or git not answering in time -> NOTHING "… did not answer within <s> s"; gh / git failing for any
              reason but "no attestations found" -> NOTHING with their message (B-L3); gh output past 4 MiB or not
              JSON -> NOTHING (B-I5)
Needs: FW_SRC=<firmware checkout with the two gates>, PYTHON=<python with cbor2, cryptography, ecdsa>, git,
mksquashfs, mkfs.fat, mtools, openssl, xxd. Zero cases run = FAIL.
"""
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
# an absolute path: the tool runs under env -i with a fixed PATH, where a bare "python" is the system one
PY = shutil.which(os.environ.get("PYTHON", sys.executable)) or os.environ.get("PYTHON", sys.executable)
FWSRC = os.environ.get("FW_SRC", "")
results = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why if isinstance(why, str) else repr(why)))


def run(*a, cwd=None, env=None, inp=None):
    return subprocess.run(a, cwd=cwd, env=env, input=inp, capture_output=True, text=True)


def git(d, *a):
    p = run("git", "-C", d, "-c", "user.name=rs", "-c", "user.email=rs@example.invalid", *a)
    if p.returncode:
        raise RuntimeError("git %s: %s" % (a, p.stderr))
    return p.stdout.strip()


def pyw(store, venv=None):
    """The signing account's Python: $HOME/.batman-release/venv (the venv itself, here a link to the test's venv or
    interpreter prefix; venv/bin/python then finds its pyvenv.cfg) — what the wrapper runs since the RW batch. The
    older $HOME/.batman-release/python launcher stays for the negative controls on older wrappers."""
    p = os.path.join(store, "python")
    open(p, "w").write('#!/bin/sh\nexec %s "$@"\n' % PY)
    os.chmod(p, 0o755)
    os.symlink(venv or os.path.dirname(os.path.dirname(PY)), os.path.join(store, "venv"))


class Case:
    def __init__(self, t, name, **knobs):
        self.t = os.path.join(t, name)
        os.makedirs(self.t)
        self.w = os.path.join(self.t, "w")
        k = dict({"records": "git", "tool_in_pin": "1"}, **knobs)
        p = run(PY, os.path.join(HERE, "rs_fixture.py"), self.w, FWSRC, *["%s=%s" % kv for kv in k.items()])
        if p.returncode:
            raise RuntimeError("fixture: " + p.stderr[-400:])
        self.x = json.load(open(os.path.join(self.w, "fx.json")))
        # the tool: a copy of this tree on the Linux file system (real modes)
        self.tool = os.path.join(self.t, "tool")
        os.makedirs(os.path.join(self.tool, "scripts"))
        shutil.copy2(os.path.join(BM, "scripts", "release-sign.sh"), os.path.join(self.tool, "scripts"))
        shutil.copy2(os.path.join(BM, "scripts", "release-sign.params"), os.path.join(self.tool, "scripts"))
        shutil.copytree(os.path.join(BM, "scripts", "lib"), os.path.join(self.tool, "scripts", "lib"),
                        ignore=shutil.ignore_patterns("__pycache__"))
        shutil.copy2(os.path.join(self.w, "params"), os.path.join(self.tool, "scripts", "release-sign.params"))
        if os.path.isfile(os.path.join(BM, "scripts", "github-known-hosts")):
            shutil.copy2(os.path.join(BM, "scripts", "github-known-hosts"), os.path.join(self.tool, "scripts"))
        # the tree may come from a Windows drive (WSL shows its files as 0777): give the copy the modes a checkout
        # has, or the wrapper's audit (B-E1) rightly refuses it
        for root, dirs, files in os.walk(self.tool):
            for n in dirs + files:
                q = os.path.join(root, n)
                os.chmod(q, os.stat(q).st_mode & ~0o022)
        self.home = os.path.join(self.t, "home")
        self.store = os.path.join(self.home, ".batman-release")
        os.makedirs(os.path.join(self.store, "bin"), mode=0o700)
        os.chmod(self.store, 0o700)
        pyw(self.store)
        self.out = os.path.join(self.t, "out")
        self.ghlog, self.pivlog = os.path.join(self.t, "gh.log"), os.path.join(self.t, "piv.log")
        self.fake("gh", "rs-fake-gh.py", RS_ATT=self.x["att"], RS_GH_LOG=self.ghlog)
        self.piv_key, self.piv_rc = "release-key-K_test", "0"
        self.fake_piv()
        self.version = self.x["version"]
        self.first = True

    def fake(self, name, script, **env):
        d = os.path.join(self.store, "bin")
        body = "#!/bin/sh\n" + "".join("%s='%s' " % kv for kv in env.items()) + 'exec %s %s "$@"\n' % (
            PY, os.path.join(HERE, script))
        p = os.path.join(d, name)
        open(p, "w").write(body)
        os.chmod(p, 0o755)

    def fake_piv(self):
        """a yubico-piv-tool on PATH that records each call and fails: the piv path talks to the card over PC/SC and
        must never run it (piv_calls() stays 0); the old fake signer is gone (row H-12k)"""
        p = os.path.join(self.store, "bin", "yubico-piv-tool")
        open(p, "w").write("#!/bin/sh\necho \"$*\" >> %s\nexit 1\n" % self.pivlog)
        os.chmod(p, 0o755)

    def go(self, signer="test", art=None, extra=(), env=None, stdin=None, first=None):
        a = ["--run", "4242", "--attempt", "1", "--commit", self.x["C"], "--fw", self.x["fw"], "--batman", self.x["bm"],
             "--artifacts", art or self.x["art"], "--records", self.x["records"], "--endorsement",
             os.path.join(self.x["keys"], "E.cbor"), "--boot-pubkey", os.path.join(self.x["keys"], "dev.pub"),
             "--signer", signer, "--out", self.out]
        if signer == "test":
            a += ["--log", os.path.join(self.store, "sign.log")]
        if self.first if first is None else first:
            a += ["--first-start", self.x["c0"]]
        a += list(extra)
        # RELEASE_SIGN_PYTHON: today's wrapper honours it (so the negative control runs today's logic); the new
        # wrapper must ignore it (env -i) and use $HOME/.batman-release/python
        e = {"HOME": self.home, "PATH": os.path.join(self.store, "bin") + os.pathsep + os.environ["PATH"],
             "RELEASE_SIGN_PYTHON": PY}
        e.update(env or {})
        p = run("sh", os.path.join(self.tool, "scripts", "release-sign.sh"), *a, env=e,
                inp=(stdin if stdin is not None else "sign %s\n" % self.version))
        return p.returncode, p.stdout + p.stderr

    def complete(self, extra=(), env=None):
        e = {"HOME": self.home, "PATH": os.path.join(self.store, "bin") + os.pathsep + os.environ["PATH"],
             "RELEASE_SIGN_PYTHON": PY}
        e.update(env or {})
        p = run("sh", os.path.join(self.tool, "scripts", "release-sign.sh"), "--complete", "--records",
                self.x["records"], "--out", self.out, *extra, env=e)
        return p.returncode, p.stdout + p.stderr

    # ---- observations
    def remote_intent(self, branch="main"):
        bare = self.x["records"] + ".git"
        p = run("git", "-C", bare, "show", "%s:intents/%s" % (branch, self.version))
        return p.stdout if p.returncode == 0 else None

    def piv_calls(self):
        return sum(1 for _ in open(self.pivlog)) if os.path.exists(self.pivlog) else 0

    def manifest(self, v=None):
        p = os.path.join(self.out, v or self.version, "manifest.cbor")
        return open(p, "rb").read() if os.path.exists(p) else None

    def payload_digest_of(self, m):
        """sha256 of S's payload inside a manifest (what intents/<v> must carry)."""
        code = ("import cbor2,sys,hashlib; m=cbor2.loads(open(sys.argv[1],'rb').read()); e,s=cbor2.loads(m[5]);"
                "print(hashlib.sha256(cbor2.loads(s).value[2]).hexdigest())")
        f = os.path.join(self.t, "m.cbor")
        open(f, "wb").write(m)
        return run(PY, "-c", code, f).stdout.strip()

    def push_records(self):
        r = self.x["records"]
        git(r, "add", "-A")
        if run("git", "-C", r, "diff", "--cached", "--quiet").returncode:
            git(r, "commit", "-q", "-m", "owner commits the records")
        git(r, "push", "-q", "origin", "HEAD")


def want(row, name, rc_out, rc, word=None, extra_ok=True, extra_why=""):
    r, out = rc_out
    ok = r == rc and (word is None or ("REFUSE %s:" % word) in out or (word == "NOTHING" and "NOTHING TO CHECK" in out))
    ok = ok and extra_ok
    rec(row, name, ok, "" if ok else "rc %d (want %d%s) %s %s" % (r, rc, " " + word if word else "", extra_why,
                                                                   out.strip().splitlines()[-1:] if out.strip() else ""))
    return ok


# ------------------------------------------------------------------------------------------------ cases

def _case00(t):
    # B-C1 the whole good path
    c = Case(t, "c1")
    r = c.go()
    m = c.manifest()
    ri = c.remote_intent()
    good = r[0] == 0 and m is not None and ri is not None
    want("B-C1", "a good release signs: out/<v>/manifest.cbor, remote intents/<v>", r, 0, extra_ok=good,
         extra_why="manifest %s intent %r" % (m is not None, ri))
    if good:
        dg = c.payload_digest_of(m)
        rec("B-C1", "intents/<v> = '<v> <digest of S payload> <fw commit>'", ri == "%s %s %s\n" % (c.version, dg, c.x["C"]),
            "got %r" % ri)
        rec("B-C1", "releases/<v>/manifest.cbor = out/<v>/manifest.cbor",
            open(os.path.join(c.x["records"], "releases", c.version, "manifest.cbor"), "rb").read() == m)
        log = open(os.path.join(c.store, "sign.log")).read().splitlines()
        jl = open(os.path.join(c.x["records"], "sign-records.jsonl")).read().splitlines()
        rec("B-C1", "jsonl and log got the same line", log[-1:] == jl[-1:] and bool(jl))
        rec("B-C1", "no bundle left in pending/", not os.listdir(os.path.join(c.store, "pending"))
            if os.path.isdir(os.path.join(c.store, "pending")) else True)


def _case01(t):
    # B-C2 same version, other content -> refused forever, signer 0 calls (piv path: real-looking signer)
    c = Case(t, "c2", art2="1")
    r = c.go()
    if r[0] == 0:
        c.push_records()
        r2 = c.go(art=c.x["art2"], first=False)
        want("B-C2", "same version, other content after a signing -> refused (R10 or I1)", r2, 1,
             extra_ok=("REFUSE R10:" in r2[1] or "REFUSE I1:" in r2[1]))
    else:
        rec("B-C2", "setup: the first signing", False, r[1].strip().splitlines()[-1:])
    c = Case(t, "c2b", art2="1")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    ri = c.remote_intent()
    r2 = c.go(art=c.x["art2"])
    want("B-C2", "intent stored, then the other content for the same version -> REFUSE I1", r2, 1, "I1",
         extra_ok=ri is not None and c.manifest() is None, extra_why="intent %r manifest %s" % (ri, c.manifest() is not None))


def _case02(t):
    # B-C3 interruption at every point: never two S with different content; J line == L line
    for point in ("after-intent", "after-sign", "after-bundle-tmp", "after-done", "after-out", "after-releases",
                  "after-jsonl"):
        c = Case(t, "c3-" + point, art2="1")
        r = c.go(env={"RELEASE_SIGN_FAIL_AT": point})
        killed = r[0] == 9
        rc_c = c.complete()
        c.push_records()                     # the owner commits and pushes what --complete wrote
        done = c.manifest() is not None      # a completed signing: no --first-start any more
        r2 = c.go(art=c.x["art2"], first=not done)   # try the other content
        r3 = c.go(first=not done)                    # and the same content
        m = c.manifest()
        ok = killed and r2[0] == 1 and ("REFUSE I1:" in r2[1] or "REFUSE R10:" in r2[1]) and m is not None
        jl = os.path.join(c.x["records"], "sign-records.jsonl")
        lg = os.path.join(c.store, "sign.log")
        same = os.path.exists(jl) and os.path.exists(lg) and \
            open(jl).read().splitlines()[-1:] == open(lg).read().splitlines()[-1:]
        dg_ok = m is not None and c.remote_intent() is not None and c.payload_digest_of(m) in c.remote_intent()
        rec("B-C3", "killed %s: other content refused, the same content ends signed, one manifest of the intent's "
            "content, jsonl = log" % point, ok and same and dg_ok,
            "killed %s complete rc %d other %d same %d manifest %s jl=log %s digest %s" % (
                killed, rc_c[0], r2[0], r3[0], m is not None, same, dg_ok))


def _case03(t):
    """B-C4 through the wrapper and the old fake signer: replaced by PV-15b in-process (row H-12e), not run"""
    return
    # B-C4 the signer refuses -> the same content signs next time (piv path)
    c = Case(t, "c4", root="drill", k="K_drill", classes="drill=drill")
    git(c.x["records"], "checkout", "-q", "drill")
    c.piv_key, c.piv_rc = "release-key-K_drill", "1"
    c.fake_piv()
    r = c.go(signer="piv", extra=["--drill"])
    c.piv_rc = "0"
    c.fake_piv()
    r2 = c.go(signer="piv", extra=["--drill"])
    want("B-C4", "signer refused (rc 1), then the same content signs (drill)", r2, 0,
         extra_ok=r[0] == 1 and c.piv_calls() == 2, extra_why="first rc %d piv calls %d" % (r[0], c.piv_calls()))


def _case04(t):
    # B-C5 --complete finishes without the signer
    c = Case(t, "c5")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
    r2 = c.complete()
    want("B-C5", "--complete after DONE writes the records and out/<v>/ (signer not run again)", r2, 0,
         extra_ok=r[0] == 9 and c.manifest() is not None and
         os.path.exists(os.path.join(c.x["records"], "releases", c.version, "manifest.cbor")))


def _case05(t):
    # B-C6 unknown bundle format -> only that bundle is refused
    c = Case(t, "c6")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
    fmt = os.path.join(c.store, "pending", c.version, "format")
    had = r[0] == 9 and os.path.exists(fmt)
    if had:
        open(fmt, "w").write("99\n")
    r2 = c.complete()
    rec("B-C6", "a bundle of an unknown format is not written out (rc 2 / refused, records untouched)",
        had and r2[0] in (1, 2) and not os.path.exists(os.path.join(c.x["records"], "releases", c.version)),
        "rc %d %s" % (r2[0], r2[1].strip().splitlines()[-1:]))


def _case06(t):
    # B-C7 local store and records clone back to before the signing; the remote intent is there
    c = Case(t, "c7", art2="1")
    snap = os.path.join(c.t, "snap")
    shutil.copytree(c.store, snap + "-store", symlinks=True)
    shutil.copytree(c.x["records"], snap + "-records", symlinks=True)
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-out"})   # S has left the tool (out/ written)
    shutil.rmtree(c.store)
    shutil.copytree(snap + "-store", c.store, symlinks=True)
    shutil.rmtree(c.x["records"])
    shutil.copytree(snap + "-records", c.x["records"], symlinks=True)
    shutil.rmtree(c.out, ignore_errors=True)            # the whole computer is restored, out/ included
    r2 = c.go(art=c.x["art2"])
    want("B-C7", "store and clone restored to before the signing, remote intent present -> other content REFUSE I1",
         r2, 1, "I1", extra_ok=r[0] == 9)


def _case07(t):
    # B-C9 --first-start only when everything is empty
    c = Case(t, "c9")
    git(c.x["records"], "checkout", "-q", "main")
    os.makedirs(os.path.join(c.x["records"], "intents"))
    open(os.path.join(c.x["records"], "intents", "2.0.3-rel.0+aaaaaaa.fwbbbbbbb"), "w").write("x y z\n")
    c.push_records()
    r = c.go()
    want("B-C9", "--first-start with an intent already in the records -> refused", r, 1,
         extra_ok="REFUSE R1:" in r[1] or "REFUSE I" in r[1])


def _case08(t):
    # B-C10 records not pushed -> refused before anything
    c = Case(t, "c10")
    open(os.path.join(c.x["records"], "stray"), "w").write("x\n")
    r = c.go()
    want("B-C10", "records clone with an uncommitted file -> REFUSE I4, signer 0", r, 1, "I4",
         extra_ok=c.remote_intent() is None)


def _case09(t):
    # B-C11 a later commit changes intents/<v> -> only v is burned
    c = Case(t, "c11", art2="1")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    bare = c.x["records"] + ".git"
    other = os.path.join(c.t, "other-clone")
    run("git", "clone", "-q", bare, other)
    open(os.path.join(other, "intents", c.version), "w").write("tampered\n")
    git(other, "commit", "-q", "-am", "edit an intent")
    git(other, "push", "-q", "origin", "main")
    r2 = c.go()
    want("B-C11", "intents/<v> edited by a later commit -> REFUSE I2 (v burned)", r2, 1, "I2")


def _case10(t):
    # B-C11b push fails -> not signed, signer 0
    c = Case(t, "c11b")
    os.chmod(c.x["records"] + ".git", 0o500)
    for root, dirs, files in os.walk(c.x["records"] + ".git"):
        for d in dirs:
            os.chmod(os.path.join(root, d), 0o500)
    r = c.go()
    for root, dirs, files in os.walk(c.x["records"] + ".git"):
        for d in dirs:
            os.chmod(os.path.join(root, d), 0o700)
    os.chmod(c.x["records"] + ".git", 0o700)
    want("B-C11", "the intent cannot be pushed -> REFUSE I3, no manifest", r, 1, "I3", extra_ok=c.manifest() is None)


def _case11(t):
    # B-C14 a merge commit that drops intents/<v>
    c = Case(t, "c14", art2="1")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    other = os.path.join(c.t, "other-clone")
    run("git", "clone", "-q", c.x["records"] + ".git", other)
    git(other, "checkout", "-q", "-b", "side", "HEAD~1")
    open(os.path.join(other, "side.txt"), "w").write("s\n")
    git(other, "add", "side.txt")
    git(other, "commit", "-q", "-m", "side")
    git(other, "checkout", "-q", "main")
    run("git", "-C", other, "-c", "user.name=rs", "-c", "user.email=rs@example.invalid", "merge", "--no-commit",
        "--no-ff", "side")
    run("git", "-C", other, "rm", "-q", "intents/" + c.version)
    git(other, "commit", "-q", "-m", "merge (drops an intent)")
    git(other, "push", "-q", "origin", "main")
    r2 = c.go(art=c.x["art2"])
    want("B-C14", "intents/<v> dropped inside a merge commit -> REFUSE I2 (not re-written for other content)", r2, 1,
         "I2")


def _case12(t):
    # B-C15 deleted then restored to the first content -> v usable again
    c = Case(t, "c15")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    other = os.path.join(c.t, "other-clone")
    run("git", "clone", "-q", c.x["records"] + ".git", other)
    if not os.path.exists(os.path.join(other, "intents", c.version)):
        rec("B-C15", "setup: the intent was stored", False, "rc %d %s" % (r[0], r[1].strip().splitlines()[-2:]))
        return
    first = open(os.path.join(other, "intents", c.version)).read()
    git(other, "rm", "-q", "intents/" + c.version)
    git(other, "commit", "-q", "-m", "oops")
    os.makedirs(os.path.join(other, "intents"), exist_ok=True)       # git rm took the empty directory away
    open(os.path.join(other, "intents", c.version), "w").write(first)
    git(other, "add", "-A")
    git(other, "commit", "-q", "-m", "restore")
    git(other, "push", "-q", "origin", "main")
    r2 = c.go()
    want("B-C15", "intents/<v> deleted then restored to its first content -> the same content signs", r2, 0)


def _case13(t):
    # B-C16 local store lost -> log rebuilt from the remote jsonl, next version signs
    c = Case(t, "c16")
    r = c.go()
    c.push_records()
    shutil.rmtree(c.store)
    os.makedirs(os.path.join(c.store, "bin"), mode=0o700)
    pyw(c.store)
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog)
    c.fake_piv()
    r2 = c.go(first=False)
    want("B-C16", "store deleted after a signing; the same version again -> REFUSE R10 (log rebuilt, not 'records "
         "without a log')", r2, 1, "R10", extra_ok=r[0] == 0)


def _case14(t):
    # B-C13 / B-C17 an unfinished bundle blocks; quarantine is the exit
    c = Case(t, "c13")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
    r2 = c.go()
    want("B-C13", "an unfinished bundle -> a normal signing is REFUSE P1", r2, 1, "P1", extra_ok=r[0] == 9)
    r3 = c.complete(extra=["--quarantine", c.version])
    q = os.path.isdir(os.path.join(c.store, "quarantine", c.version))
    r4 = c.go()
    want("B-C17", "after --quarantine <v> the bundle is in quarantine/ and v is never signed again", r4, 1,
         extra_ok=q and ("REFUSE I1:" in r4[1] or "REFUSE R10:" in r4[1] or "REFUSE I2:" in r4[1] or
                         "quarantined" in r4[1]), extra_why="quarantine dir %s, complete rc %d" % (q, r3[0]))


def _case15(t):
    # B-C20 a half-written bundle (no DONE) is dropped by --complete
    c = Case(t, "c20")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-bundle-tmp"})
    r2 = c.complete()
    r3 = c.go()
    want("B-C20", "a bundle without DONE: --complete drops it, the same content then signs", r3, 0,
         extra_ok=r[0] == 9 and r2[0] == 0)


def _case16(t):
    # B-C21 a signature that does not verify (another card) is not kept
    c = Case(t, "c21", root="drill", k="K_drill", classes="drill=drill")
    git(c.x["records"], "checkout", "-q", "drill")
    c.piv_key = "release-key-K_test"          # the card holds another key than E endorses
    c.fake_piv()
    r = c.go(signer="piv", extra=["--drill"])
    left = [f for f in os.listdir(os.path.join(c.home, ".batman-release-drill", "tmp"))] \
        if os.path.isdir(os.path.join(c.home, ".batman-release-drill", "tmp")) else []
    want("B-C21", "card key is not E's K -> refused, no bundle, no signature left in tmp", r, 1,
         extra_ok=not os.path.exists(os.path.join(c.home, ".batman-release-drill", "pending", c.version)) and not left)


def _case17(t):
    # B-L1 lock
    c = Case(t, "l1")
    os.makedirs(c.store, exist_ok=True)
    holder = subprocess.Popen([PY, "-c", "import fcntl,sys,time; f=open(sys.argv[1],'a'); fcntl.flock(f, fcntl.LOCK_EX);"
                               " print('held', flush=True); time.sleep(60)", os.path.join(c.store, "lock")],
                              stdout=subprocess.PIPE)
    holder.stdout.readline()
    try:
        r = c.go()
    finally:
        holder.kill()
        holder.wait()
    want("B-L1", "a second signing while the lock is held -> NOTHING TO CHECK, signer 0", r, 2, "NOTHING",
         extra_ok=c.remote_intent() is None)


def _case18(t):
    # B-V1 R0: the running tool differs from the pinned one
    c = Case(t, "v1")
    open(os.path.join(c.tool, "scripts", "lib", "release_sign.py"), "a").write("\n# a local change\n")
    r = c.go()
    want("B-V1", "the running release_sign.py differs from the pin -> REFUSE R0", r, 1, "R0")
    c = Case(t, "v1b")
    open(os.path.join(c.tool, "scripts", "lib", "extra_module.py"), "w").write("# not in the pin\n")
    r = c.go()
    want("B-V1", "an extra scripts/lib/*.py not in the pin -> REFUSE R0", r, 1, "R0")


def _case19(t):
    # B-V2 piv refuses --params, --log and the test seam
    c = Case(t, "v2", root="drill", k="K_drill", classes="drill=drill")
    c.piv_key = "release-key-K_drill"
    c.fake_piv()
    for label, extra, env in (("--params", ["--params", c.x["params"]], None),
                              ("--log", ["--log", os.path.join(c.t, "x.log")], None),
                              ("RELEASE_SIGN_FAIL_AT", [], {"RELEASE_SIGN_FAIL_AT": "after-intent"})):
        r = c.go(signer="piv", extra=["--drill"] + extra, env=env)
        rec("B-V2", "piv with %s -> refused before the signer, naming it" % label,
            r[0] in (1, 2) and c.piv_calls() == 0 and label in r[1] and "unrecognized arguments" not in r[1],
            "rc %d piv %d %s" % (r[0], c.piv_calls(), r[1].strip().splitlines()[-1:]))


def _case20(t):
    # B-Y1 root classes
    for name, knobs, extra in (
            ("T root under piv", dict(root="T", k="K_test", classes=""), []),
            ("unlisted root under piv", dict(root="other", k="K_test", classes=""), []),
            ("prod root, E endorses a non-production K", dict(root="prod", k="K_drill", classes="prod=prod",
                                                             prodk="K_prod"), []),
            ("drill root, E endorses the production K", dict(root="drill", k="K_prod", classes="drill=drill",
                                                            prodk="K_prod"), ["--drill"])):
        c = Case(t, "y1-" + name.split()[0] + str(len(results)), **knobs)
        if "--drill" in extra:
            git(c.x["records"], "checkout", "-q", "drill")
        c.piv_key = {"K_test": "release-key-K_test", "K_drill": "release-key-K_drill",
                     "K_prod": "release-key-K_prod"}[knobs["k"]]
        c.fake_piv()
        r = c.go(signer="piv", extra=extra)
        want("B-Y1", "%s -> REFUSE R12, signer 0" % name, r, 1, "R12", extra_ok=c.piv_calls() == 0,
             extra_why="piv calls %d" % c.piv_calls())


def _case21(t):
    """B-Y2 through the wrapper and the old fake signer: replaced by PV-15a in-process (row H-12e), not run"""
    return
    # B-Y2 drill writes the drill store and branch only
    c = Case(t, "y2", root="drill", k="K_drill", classes="drill=drill")
    c.piv_key = "release-key-K_drill"
    c.fake_piv()
    git(c.x["records"], "checkout", "-q", "drill")
    r = c.go(signer="piv", extra=["--drill"])
    want("B-Y2", "drill signs into .batman-release-drill and the drill branch; main untouched", r, 0,
         extra_ok=c.remote_intent("drill") is not None and c.remote_intent("main") is None
         and os.path.isdir(os.path.join(c.home, ".batman-release-drill")))


def _case22(t):
    # B-Y3 --drill must match the root class
    c = Case(t, "y3", root="drill", k="K_drill", classes="drill=drill")
    c.piv_key = "release-key-K_drill"
    c.fake_piv()
    r = c.go(signer="piv")
    want("B-Y3", "a drill root without --drill -> REFUSE R12", r, 1, "R12", extra_ok=c.piv_calls() == 0)


def _case23(t):
    # B-Y4 a listed prod root disables drill
    c = Case(t, "y4", root="drill", k="K_drill", classes="drill=drill,prod=prod", prodk="K_prod")
    c.piv_key = "release-key-K_drill"
    c.fake_piv()
    git(c.x["records"], "checkout", "-q", "drill")
    r = c.go(signer="piv", extra=["--drill"])
    want("B-Y4", "params list a prod root -> drill refused (REFUSE R12)", r, 1, "R12", extra_ok=c.piv_calls() == 0)


def _case24(t):
    # B-I3 no unsquashfs / mdir / mcopy during the whole flow
    c = Case(t, "i3")
    mark = os.path.join(c.t, "MARK")
    fb = os.path.join(c.t, "fakebin")
    os.makedirs(fb)
    for tool in ("unsquashfs", "mdir", "mcopy", "mtype"):
        p = os.path.join(fb, tool)
        open(p, "w").write("#!/bin/sh\necho %s >> %s\nexit 1\n" % (tool, mark))
        os.chmod(p, 0o755)
    shutil.copy2(os.path.join(fb, "unsquashfs"), os.path.join(c.store, "bin", "unsquashfs"))
    for tool in ("mdir", "mcopy", "mtype"):
        shutil.copy2(os.path.join(fb, tool), os.path.join(c.store, "bin", tool))
    r = c.go()
    want("B-I3", "a whole signing with marking unsquashfs/mdir/mcopy first on PATH signs and never calls them", r, 0,
         extra_ok=not os.path.exists(mark), extra_why="mark %r" % (open(mark).read() if os.path.exists(mark) else ""))


def _case25(t):
    # B-I6 attestation fails -> the reader never runs (the marking tools would also show a C-tool call)
    c = Case(t, "i6")
    pos = os.path.join(c.t, "reads-good")
    r0 = c.go(env={"RELEASE_SIGN_TRACE_READS": pos})
    seen = os.path.exists(pos) and open(pos).read().strip() != ""
    c = Case(t, "i6b")
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_GH_FAIL="root.squashfs")
    r = c.go(env={"RELEASE_SIGN_TRACE_READS": os.path.join(c.t, "reads")})
    reads = open(os.path.join(c.t, "reads")).read() if os.path.exists(os.path.join(c.t, "reads")) else ""
    want("B-I6", "attestation of root.squashfs fails -> refused before any image read (positive control: a good "
         "run's trace shows reads)", r, 1, extra_ok=reads == "" and seen and r0[0] == 0,
         extra_why="good run rc %d traced %s; reads %r" % (r0[0], seen, reads[:80]))


def _case26(t):
    # B-O1 the gates run only after the owner confirms
    c = Case(t, "o1")
    gmark = os.path.join(c.t, "GATE")
    r = c.go(stdin="no\n", env={"RELEASE_SIGN_TRACE_GATES": gmark})
    c2 = Case(t, "o1b")
    gpos = os.path.join(c2.t, "GATE")
    r0 = c2.go(env={"RELEASE_SIGN_TRACE_GATES": gpos})
    want("B-O1", "owner does not type 'sign <v>' -> refused and the firmware gates never ran (positive control: a "
         "good run traces two gate runs)", r, 1,
         extra_ok=not os.path.exists(gmark) and os.path.exists(gpos) and len(open(gpos).read().splitlines()) == 2,
         extra_why="good run rc %d gates %s" % (r0[0], open(gpos).read().splitlines() if os.path.exists(gpos) else None))


def _case27(t):
    # B-O2 E does not verify -> no intent stored
    c = Case(t, "o2")
    eb = bytearray(open(os.path.join(c.x["keys"], "E.cbor"), "rb").read())
    eb[-1] ^= 0x01                                    # inside E's signature
    open(os.path.join(c.x["keys"], "E.cbor"), "wb").write(bytes(eb))
    r = c.go()
    c2 = Case(t, "o2b")
    r0 = c2.go()
    want("B-O2", "E does not verify (R16) -> refused and no intents/<v> in the records (positive control: a good run "
         "stores one)", r, 1, extra_ok=c.remote_intent() is None and r0[0] == 0 and c2.remote_intent() is not None)


FORGE = r"""
import io, json, os, pathlib, subprocess, sys, tarfile
sys.path.insert(0, sys.argv[1])
import signrel
rec, ver, fw, feed = pathlib.Path(sys.argv[2]), sys.argv[3], sys.argv[4], sys.argv[5]
d = rec.parent / "forge"; d.mkdir(exist_ok=True)
p = d / "p.tar.gz"
with tarfile.open(p, "w:gz") as tf:
    for n, data in [("SHA256SUMS", b"0" * 64 + b"  root.squashfs\n"), ("metadata", ("board=ekh-bcm2711\nrelease=%s\n" % ver).encode())]:
        ti = tarfile.TarInfo(n); ti.size = len(data); tf.addfile(ti, io.BytesIO(data))
a = signrel.parse([str(p), "--board", "ekh-bcm2711"]); a.allow_no_key = True
_e, _s, m, _f = signrel.build(a)            # signed T -> K_test: keys anyone holds (they are public test keys)
rd = rec / "releases" / ver; rd.mkdir(parents=True)
(rd / "manifest.cbor").write_bytes(m)
(rd / "eeprom-verified").write_text("1790164934 e60abc25945403e3337025582c09846647b4bbabc57d59b126dd7f389f2ff22c\n")
(rd / "release-root.pub").write_text(signrel.pub("T").hex() + "\n")
e = {"version": ver, "board": "ekh-bcm2711", "fw": fw, "feed": feed, "run": "4000", "attempt": "1", "sha256": {},
     "boot_key": "dev:x", "root": "x", "time": "2026-12-01T00:00:00Z"}
open(rec / "sign-records.jsonl", "a").write(json.dumps(e, sort_keys=True) + "\n")
"""


def forge(c, branch):
    """someone who can write the records repository (not the owner's keys) pushes a 'previous signing'"""
    other = os.path.join(c.t, "forger")
    run("git", "clone", "-q", "-b", branch, c.x["records"] + ".git", other)
    ver = "2.0.3-rel.1+%s.fw%s" % (c.x["feed"][:7], c.x["c0"][:7])
    p = run(PY, "-c", FORGE, os.path.join(BM, "tests", "tools", "peer"), other, ver, c.x["c0"], c.x["feed"])
    if p.returncode:
        raise RuntimeError("forge: " + p.stderr[-400:])
    git(other, "add", "-A")
    git(other, "commit", "-q", "-m", "forged previous signing")
    git(other, "push", "-q", "origin", "HEAD:" + branch)


def _case28(t):
    # B-S1 (security review 2026-12-20, F1): a records line the log lacks is a signing only if the owner's keys made
    # it — the records' own release-root.pub proves nothing. Positive control: the same forged line under T is
    # accepted by --signer test (T is that signer's root), so the refusal is the root class, not the setup.
    c = Case(t, "s1", n="2", root="drill", k="K_drill", classes="drill=drill")
    c.piv_key = "release-key-K_drill"
    c.fake_piv()
    git(c.x["records"], "checkout", "-q", "drill")
    forge(c, "drill")
    r = c.go(signer="piv", extra=["--drill"], first=False)
    p = Case(t, "s1p", n="2")
    forge(p, "main")
    rp = p.go(first=False)
    want("B-S1", "a forged earlier signing pushed to the records (under a root the YubiKey does not sign under) -> "
         "REFUSE R1, signer 0", r, 1, "R1", extra_ok=c.piv_calls() == 0 and rp[0] == 0,
         extra_why="piv calls %d; positive control (test signer, T) rc %d %s" % (c.piv_calls(), rp[0], rp[1][-200:]))


def _case29(t):
    # B-S2 the records' releases/ is a symbolic link -> refused before anything (the tool would write through it)
    c = Case(t, "s2")
    outside = os.path.join(c.t, "outside")
    os.makedirs(outside)
    os.symlink(outside, os.path.join(c.x["records"], "releases"))
    c.push_records()
    r = c.go()
    want("B-S2", "records/releases is a symbolic link -> REFUSE I4, nothing written through it", r, 1, "I4",
         extra_ok=os.listdir(outside) == [], extra_why=os.listdir(outside))


# ---- second RB batch (2026-12-20): rows the first batch left as gaps

def _case30(t):
    # B-G3 the key gate's tree holds regular files only: a symbolic link in the rootfs where the gate reads -> R11
    c = Case(t, "g3", rootfs_link="usr/share/batman/lab-authorized-keys")
    r = c.go()
    want("B-G3", "lab-authorized-keys is a symbolic link in the rootfs -> REFUSE R11, nothing signed", r, 1, "R11",
         extra_ok=c.manifest() is None)


def _case31(t):
    # B-I5 gh's answer: over 4 MiB, or not JSON -> NOTHING (never a refusal that names a row, never a signature)
    for name, knob in (("over 4 MiB", "big"), ("not JSON", "garbage")):
        c = Case(t, "i5-" + knob)
        c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_GH_OUT=knob)
        r = c.go()
        want("B-I5", "gh answers %s -> NOTHING TO CHECK, nothing signed" % name, r, 2, "NOTHING",
             extra_ok=c.manifest() is None and c.remote_intent() is None)


def _case32(t):
    # B-L2 a dependency alive but not answering: gh, then git (records fetch) -> NOTHING after the time limit
    # (RELEASE_SIGN_NET_TIMEOUT, a --signer test seam, shortens the 120 s)
    c = Case(t, "l2-gh")
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_GH_HANG="30")
    t0 = time.time()
    r = c.go(env={"RELEASE_SIGN_NET_TIMEOUT": "3"})
    dt = time.time() - t0
    want("B-L2", "gh does not answer -> NOTHING TO CHECK within the time limit (3 s here)", r, 2, "NOTHING",
         extra_ok=dt < 25 and "within 3 s" in r[1], extra_why="%.1f s" % dt)
    c = Case(t, "l2-git")
    hang = os.path.join(c.t, "hang-upload-pack")
    open(hang, "w").write("#!/bin/sh\nsleep 30\n")
    os.chmod(hang, 0o755)
    git(c.x["records"], "config", "remote.origin.uploadpack", hang)
    t0 = time.time()
    r = c.go(env={"RELEASE_SIGN_NET_TIMEOUT": "3"})
    dt = time.time() - t0
    want("B-L2", "git fetch of the records does not answer -> NOTHING TO CHECK within the time limit", r, 2, "NOTHING",
         extra_ok=dt < 25 and c.piv_calls() == 0 and c.remote_intent() is None, extra_why="%.1f s" % dt)


def _case33(t):
    # B-L3 a revoked token: gh (401), git (authentication failed) -> NOTHING, and the message carries the reason
    c = Case(t, "l3-gh")
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_GH_AUTH="1")
    r = c.go()
    want("B-L3", "gh says 401 Bad credentials -> NOTHING TO CHECK naming it", r, 2, "NOTHING",
         extra_ok="Bad credentials" in r[1])
    c = Case(t, "l3-git")
    deny = os.path.join(c.t, "deny-upload-pack")
    open(deny, "w").write("#!/bin/sh\necho \"remote: Invalid username or token.\" >&2\n"
                          "echo \"fatal: Authentication failed for 'https://github.com/x/records.git/'\" >&2\nexit 128\n")
    os.chmod(deny, 0o755)
    git(c.x["records"], "config", "remote.origin.uploadpack", deny)
    r = c.go()
    want("B-L3", "git says Authentication failed -> NOTHING TO CHECK naming it", r, 2, "NOTHING",
         extra_ok="Authentication failed" in r[1])


def _case34(t):
    # B-C12 an abandoned version (intent stored, the signer refused, never signed) lives only in intents/: the
    # readers of releases/ and the jsonl see "never signed", and the version still signs with that content
    c = Case(t, "c12")
    rec_ = c.x["records"]
    r = c.go(signer="test", env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    git(rec_, "fetch", "-q", "origin")
    git(rec_, "merge", "-q", "--ff-only", "origin/main")
    rel = os.path.join(rec_, "releases")
    jl = os.path.join(rec_, "sign-records.jsonl")
    only_intent = (c.remote_intent() is not None and not (os.path.isdir(rel) and os.listdir(rel))
                   and not (os.path.exists(jl) and open(jl).read().strip()))
    r2 = c.go()
    want("B-C12", "intent stored then abandoned: no releases/<v>, no jsonl line; the same content then signs "
         "(Batman-P cve-collect part: with #108's branch)", r2, 0, extra_ok=only_intent and r[0] == 9,
         extra_why="first rc %d only-intent %s" % (r[0], only_intent))


def _case35(t):
    # B-C18 a bundle records its branch: --complete in a records clone on another branch -> refused, bundle kept
    c = Case(t, "c18")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
    git(c.x["records"], "checkout", "-q", "drill")
    r2 = c.complete()
    kept = os.path.isdir(os.path.join(c.store, "pending", c.version))
    want("B-C18", "bundle made on main, --complete with the clone on drill -> REFUSE I4, bundle kept", r2, 1, "I4",
         extra_ok=r[0] == 9 and kept and not os.path.exists(os.path.join(c.x["records"], "releases", c.version)),
         extra_why="first rc %d kept %s" % (r[0], kept))


def _bare_readonly(c, ro):
    for root, dirs, files in os.walk(c.x["records"] + ".git"):
        for d in dirs:
            os.chmod(os.path.join(root, d), 0o500 if ro else 0o755)
    os.chmod(c.x["records"] + ".git", 0o500 if ro else 0o755)


def _case36(t):
    # B-C19 the intent was committed but its push failed: the next run pushes only the tool's own commit and signs;
    # any other local commit -> refused
    c = Case(t, "c19")
    _bare_readonly(c, True)
    r = c.go()
    _bare_readonly(c, False)
    local_ahead = git(c.x["records"], "log", "-1", "--format=%s").startswith("intent ")
    r2 = c.go()
    want("B-C19", "push failed (I3), the next run re-pushes the tool's intent commit and signs", r2, 0,
         extra_ok=r[0] == 1 and "REFUSE I3:" in r[1] and local_ahead and c.remote_intent() is not None,
         extra_why="first rc %d %s, local intent commit %s" % (r[0], r[1].strip()[-120:], local_ahead))
    c = Case(t, "c19b")
    _bare_readonly(c, True)
    c.go()
    _bare_readonly(c, False)
    open(os.path.join(c.x["records"], "note.txt"), "w").write("x\n")
    git(c.x["records"], "add", "note.txt")
    git(c.x["records"], "commit", "-q", "-m", "a local commit that is not an intent")
    r = c.go()
    want("B-C19", "the local clone is ahead by a commit that is not the tool's intent -> REFUSE I4, signer 0", r, 1,
         "I4", extra_ok=c.manifest() is None and c.remote_intent() is None, extra_why=r[1].strip()[-220:])
    # the same with a commit that LOOKS like the tool's (message "intent <v>") but touches a file outside intents/
    c = Case(t, "c19c")
    _bare_readonly(c, True)
    c.go()
    _bare_readonly(c, False)
    open(os.path.join(c.x["records"], "note.txt"), "w").write("x\n")
    git(c.x["records"], "add", "note.txt")
    git(c.x["records"], "commit", "-q", "-m", "intent %s" % c.version)
    r = c.go()
    want("B-C19", "a local commit named like an intent that touches a file outside intents/ -> REFUSE I4", r, 1, "I4",
         extra_ok=c.manifest() is None and c.remote_intent() is None, extra_why=r[1].strip()[-220:])
    # and a hand-made commit inside intents/ that the tool did not make (not named "intent <v>")
    c = Case(t, "c19d")
    _bare_readonly(c, True)
    c.go()
    _bare_readonly(c, False)
    os.makedirs(os.path.join(c.x["records"], "intents"), exist_ok=True)
    open(os.path.join(c.x["records"], "intents", "9.9.9"), "w").write("hand made\n")
    git(c.x["records"], "add", "intents/9.9.9")
    git(c.x["records"], "commit", "-q", "-m", "hand-made")
    r = c.go()
    want("B-C19", "a local commit in intents/ that the tool did not make -> REFUSE I4", r, 1, "I4",
         extra_ok=c.manifest() is None and c.remote_intent() is None, extra_why=r[1].strip()[-220:])


def _case37(t):
    # B-C22 the records history was rewritten on the remote (force push) after the last fetch -> REFUSE I5
    c = Case(t, "c22")
    r = c.go()
    c.push_records()
    other = os.path.join(c.t, "rewriter")
    run("git", "clone", "-q", c.x["records"] + ".git", other)
    git(other, "checkout", "-q", "--orphan", "new")
    git(other, "rm", "-rq", "--cached", ".")
    open(os.path.join(other, "README"), "w").write("rewritten\n")
    git(other, "add", "README")
    git(other, "commit", "-q", "-m", "rewritten history")
    git(other, "push", "-q", "--force", "origin", "new:main")
    r2 = c.go(first=False)
    want("B-C22", "origin/main force-pushed to an unrelated history -> REFUSE I5", r2, 1, "I5",
         extra_ok=r[0] == 0, extra_why="first rc %d" % r[0])


def _run_json(c, **over):
    d = {"id": 4242, "repository": {"full_name": "winson3QQ/firmware"}, "event": "workflow_dispatch",
         "head_branch": "main", "path": ".github/workflows/release-build.yml", "status": "completed",
         "conclusion": "success", "run_attempt": 1}
    d.update(over)
    p = os.path.join(c.t, "run.json")
    json.dump(d, open(p, "w"))
    return p


def _dl_dir(c, extra=None, link=None):
    d = os.path.join(c.t, "dl")
    shutil.rmtree(d, ignore_errors=True)
    os.makedirs(d)
    for n in ("payload.tar.gz", "boot.img", "boot.sig", "root.squashfs", "kernel.config", "sbom.cdx.json"):
        shutil.copy2(os.path.join(c.x["art"], n), d)
    if extra:
        open(os.path.join(d, extra), "w").write("x\n")
    if link:
        os.remove(os.path.join(d, link))
        os.symlink("/etc/passwd", os.path.join(d, link))
    return d


def _fetch(c, to, run_json, dl):
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_RUN_JSON=run_json, RS_DL_DIR=dl)
    e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
    p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "fetch", "--run", "4242", "--to", to, env=e)
    return p.returncode, p.stdout + p.stderr


def _case38(t):
    # B-F1 release-sign.sh fetch: the run's metadata first (nothing downloaded if it does not match), then exactly the
    # six files, regular, no link
    c = Case(t, "f1")
    good = os.path.join(c.t, "good.noindex")
    r = _fetch(c, good, _run_json(c), _dl_dir(c))
    files = sorted(os.listdir(good)) if os.path.isdir(good) else []
    want("B-F1", "a release-build run on main: the six files land in <dir>.noindex", r, 0,
         extra_ok=files == sorted(["payload.tar.gz", "boot.img", "boot.sig", "root.squashfs", "kernel.config",
                                   "sbom.cdx.json"]), extra_why=files)
    for name, over in (("triggered by push", {"event": "push"}), ("from a branch", {"head_branch": "probe"}),
                       ("another workflow", {"path": ".github/workflows/build-firmware.yml"}),
                       ("another repository", {"repository": {"full_name": "someone/firmware"}}),
                       ("not successful", {"conclusion": "failure"})):
        open(c.ghlog, "w").close()
        to = os.path.join(c.t, "m%d.noindex" % len(results))
        r = _fetch(c, to, _run_json(c, **over), _dl_dir(c))
        downloaded = "run download" in open(c.ghlog).read()
        want("B-F1", "run metadata: %s -> refused before any download" % name, r, 1,
             extra_ok=not downloaded and not os.path.exists(to), extra_why="downloaded %s" % downloaded)
    for name, kw in (("an extra file", {"extra": "evil.sh"}), ("a symbolic link", {"link": "kernel.config"})):
        to = os.path.join(c.t, "x%d.noindex" % len(results))
        r = _fetch(c, to, _run_json(c), _dl_dir(c, **kw))
        want("B-F1", "the download holds %s -> refused" % name, r, 1)
    c.fake("gh", "rs-fake-gh.py", RS_GH_LOG=c.ghlog, RS_GH_VERSION="2.62.0", RS_RUN_JSON=_run_json(c),
           RS_DL_DIR=_dl_dir(c))
    open(c.ghlog, "w").close()
    e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
    to = os.path.join(c.t, "old.noindex")
    p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "fetch", "--run", "4242", "--to", to, env=e)
    want("B-F1", "gh older than 2.63.1 (CVE-2024-54132) -> refused before any download", (p.returncode, p.stdout + p.stderr),
         1, extra_ok="run download" not in open(c.ghlog).read() and not os.path.exists(to))
    r = _fetch(c, good, _run_json(c), _dl_dir(c))
    want("B-F1", "--to an existing directory -> refused (a new directory each time)", r, 1)
    r = _fetch(c, os.path.join(c.t, "plain"), _run_json(c), _dl_dir(c))
    want("B-F1", "--to without .noindex -> refused", r, 1)



# ---- #405 B signing host (design v7, frozen 2026-12-23): rows of the signing-host table in the private records
# repository. Written BEFORE the code; negative control on d74f3e62 in tests/405/rs-b-405.pre-host-d74f3e62.txt.
#
# Contract fixed here (in addition to the one at the top):
#   card      release_sign.main(argv, *, card=None, host=None, pin=None): keyword arguments only a test can pass.
#             card = a transport (tests/405/pivsim.py) used instead of PC/SC; host = fact overrides for
#             hostcheck.read_facts (a dict, or a list of dicts: one per H run, H-1 then H-1b); pin = the PIN instead
#             of /dev/tty. host or pin without card -> raises (never reaches a real reader).
#   seam      RELEASE_SIGN_CARD=<descriptor.json> with --signer test only: {"card": {state, knobs, save}, "host":
#             {...}, "pin": "..."}; the tool then signs with PivSigner over pivsim.from_descriptor(card), pivsim
#             loaded by file path from <--batman clone>/tests/405/pivsim.py (never from sys.path).
#   words     "REFUSE H: <code> …" (the host check, codes of hostcheck), "REFUSE TK: …" (the gh token check),
#             "REFUSE P: <code> …" (the card, codes of pivcard), network trouble in TK -> NOTHING.
#   order     piv: … r1_start -> TK -> r2_r6 … pre_sign -> H-1 -> r1_confirm -> gates -> intent -> PC/SC, H-1b,
#             "insert the YubiKey" -> card. fetch: gh version -> TK -> run metadata -> download.
#   events    <store>/events.log (0600, JSON lines with "kind"), <store>/events.printed (a line count); printed at the
#             start of the next --signer piv / k-setup run.
#
# Scope of this release (owner 2026-12-26, option C): no signing host yet. --signer piv accepts only --drill
# (without it: "REFUSE R12" before TK and before PC/SC, row C-1); the host check H does not exist (row C-2), so
# main() takes card= and pin= only, and the seam descriptor has no "host". The cases of the deferred rows stay
# below (_deferred_*) but are not run: each prints "DEFERRED <row>", which is not a pass (row C-3). A row listed in
# DEFERRED that still gets a PASS/FAIL, or a row in DECLARED with neither a result nor a deferral, FAILs.

import importlib.util  # noqa: E402

INPROC = os.path.join(HERE, "rs-inproc.py")
PIVSIM = os.path.join(HERE, "pivsim.py")
HCT = os.path.join(HERE, "hostcheck-405.py")
URL = "git@github.com:owner/records.git"
N256 = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551
PIN = "123456"


def kscalar(label):
    """the harness's vector key (tests/tools/peer/netobj._vector_key, release_sign.TestSigner)"""
    return int.from_bytes(hashlib.sha256(b"batman-test-vector/" + label.encode()).digest(), "big") % (N256 - 1) + 1


def load_file(name, path):
    s = importlib.util.spec_from_file_location(name, path)
    m = importlib.util.module_from_spec(s)
    s.loader.exec_module(m)
    return m


def rows(*ids):
    """a case that cannot even be set up (a module the rows need is missing) FAILs every row it covers"""
    def deco(fn):
        def run_(t):
            try:
                fn(t)
            except Exception as x:  # noqa: BLE001
                for i in ids:
                    rec(i, "%s could be run" % fn.__name__, False, repr(x)[:300])
        run_.__name__ = fn.__name__
        return run_
    return deco


def sim():
    return load_file("rb_pivsim", PIVSIM)


def card_desc(c, label, name="card", **knobs):
    return {"state": sim().provisioned_state(kscalar(label), pin=PIN), "knobs": knobs,
            "save": os.path.join(c.t, name + ".json")}


def unplug(desc):
    """the owner pulls the key between two runs: the saved card is no longer present, its PIN state cleared"""
    p = desc["save"]
    if os.path.exists(p):
        d = json.load(open(p))
        st = d.get("state", d)
        st["present"], st["V"] = False, False
        json.dump(d, open(p, "w"))


def card_log(path):
    return [str(x) for x in sim().PivSim.load(path).log] if os.path.exists(path) else []


def has_apdu(log, prefix):
    return any(x.replace(" ", "").upper().startswith(prefix.upper()) for x in log)


def host_ok(c, **change):
    """clean signing-host facts (hostcheck-405.py's set) for this case's home, and the matching host.json"""
    m = load_file("rb_hct", HCT)
    sys.path.insert(0, os.path.join(BM, "scripts", "lib"))
    try:
        hc = importlib.import_module("hostcheck")
    finally:
        sys.path.pop(0)
    f = m.clean(hc)
    f.pop("store")
    f["mountinfo"] = ("22 1 179:2 / / rw - ext4 /dev/mmcblk0p2 rw\n"
                      "41 22 253:0 / %s rw - ext4 /dev/mapper/signer rw\n" % c.home)
    f["records_url"] = f["records_pushurl"] = URL
    hj = dict(m.hostjson(f), records_url=URL)
    p = os.path.join(c.store, "host.json")
    json.dump(hj, open(p, "w"))
    os.chmod(p, 0o600)
    f.update(change)
    return f


def argv_of(c, signer="piv", extra=(), first=None):
    a = ["--run", "4242", "--attempt", "1", "--commit", c.x["C"], "--fw", c.x["fw"], "--batman", c.x["bm"],
         "--artifacts", c.x["art"], "--records", c.x["records"], "--endorsement", os.path.join(c.x["keys"], "E.cbor"),
         "--boot-pubkey", os.path.join(c.x["keys"], "dev.pub"), "--signer", signer, "--out", c.out]
    if c.first if first is None else first:
        a += ["--first-start", c.x["c0"]]
    return a + list(extra)


def inproc(c, extra=(), kwargs=(), card=None, host=None, pin=PIN, stdin=None, tty=None, signer="piv", first=None,
           argv=None):
    """release_sign.main(argv, **kwargs) in a child process (tests/405/rs-inproc.py); HOME is the case's home"""
    if not os.path.realpath(c.home).startswith(os.path.realpath(tempfile.gettempdir())):
        raise RuntimeError("HP-1e: the case's HOME is not under the temp dir")
    spec = {"tool": c.tool, "argv": argv if argv is not None else argv_of(c, signer, extra, first),
            "kwargs": list(kwargs), "card": card,
            "pivsim": PIVSIM, "host": host, "pin": pin}
    sp = os.path.join(c.t, "inproc-%d.json" % len(results))
    json.dump(spec, open(sp, "w"))
    e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + "/usr/bin:/bin:/usr/sbin:/sbin",
         "LANG": "C"}
    inp = stdin if stdin is not None else "sign %s\n" % c.version
    if tty is None:
        p = subprocess.run([PY, INPROC, sp], env=e, input=inp, capture_output=True, text=True, cwd=c.t,
                           start_new_session=True)   # no controlling terminal: /dev/tty cannot be opened
        out = p.stdout + p.stderr
    else:
        out = tty_run([PY, INPROC, sp], e, inp, tty, c.t)
    info = {}
    for line in out.splitlines():
        if line.startswith("RS-INPROC "):
            info = json.loads(line[10:])
    return info.get("rc"), out, info


def tty_run(cmd, env, stdin_text, pin_line, cwd):
    """the child gets a pseudo-terminal as its controlling terminal (/dev/tty) and a pipe as stdin; pin_line is
    written to the terminal once it shows a prompt containing 'PIN'"""
    import fcntl
    import pty
    import select
    import termios
    m, s = pty.openpty()

    def pre():
        os.setsid()
        fcntl.ioctl(s, termios.TIOCSCTTY, 0)
    p = subprocess.Popen(cmd, env=env, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.STDOUT, preexec_fn=pre, pass_fds=(s,), text=True)
    os.close(s)
    p.stdin.write(stdin_text)
    p.stdin.close()
    seen, t0 = "", time.time()
    while time.time() - t0 < 60 and p.poll() is None:
        r, _, _ = select.select([m], [], [], 0.2)
        if r:
            try:
                seen += os.read(m, 4096).decode(errors="replace")
            except OSError:
                break
            if "PIN" in seen:
                os.write(m, (pin_line + "\n").encode())
                break
    out = p.stdout.read()
    p.wait(timeout=120)
    os.close(m)
    return seen + out


def gh_lines(c):
    return open(c.ghlog).read().splitlines() if os.path.exists(c.ghlog) else []


def first_idx(lines, needle):
    for i, l in enumerate(lines):
        if needle in l:
            return i
    return None


def drill_case(t, name, **knobs):
    k = dict(root="drill", k="K_drill", classes="drill=drill")
    k.update(knobs)
    c = Case(t, name, **k)
    git(c.x["records"], "checkout", "-q", "drill")
    # PV-13b: a yubico-piv-tool that leaves a mark when it runs (not rs-fake-piv.py, which H-12k deletes)
    c.pivmark = os.path.join(c.t, "piv-ran")
    p = os.path.join(c.store, "bin", "yubico-piv-tool")
    open(p, "w").write("#!/bin/sh\ntouch %s\nexit 1\n" % c.pivmark)
    os.chmod(p, 0o755)
    return c


def refused(out, word):
    return ("REFUSE %s:" % word) in out


@rows("ORD-1", "PV-15a", "PV-13b", "HP-1d", "HP-1e")
def _host01(t):
    real = os.path.expanduser("~/.batman-release-drill")
    before = os.path.exists(real) and os.stat(real).st_mtime
    c = drill_case(t, "h01")
    cd = card_desc(c, "release-key-K_drill")
    rc, out, info = inproc(c, ["--drill"], ("card", "pin"), card=cd)
    g = gh_lines(c)
    a, u, v = first_idx(g, "auth token"), first_idx(g, "user/repos"), first_idx(g, "attestation verify")
    rec("ORD-1", "piv (drill) signs; gh.log: auth token, then api user/repos, then the first attestation verify",
        rc == 0 and None not in (a, u, v) and a < u < v, "rc %r order %s %s %s %s" % (rc, a, u, v, out.strip()[-200:]))
    rec("PV-15a", "B-Y2 in-process: intent on the drill branch, none on main, the drill store, a manifest",
        rc == 0 and c.remote_intent("drill") is not None and c.remote_intent("main") is None
        and os.path.isdir(os.path.join(c.home, ".batman-release-drill")) and c.manifest() is not None)
    rec("PV-13b", "piv never runs yubico-piv-tool (the marker fake on PATH stays unused)",
        rc == 0 and not os.path.exists(c.pivmark), "rc %r" % rc)
    rec("HP-1d", "the signing process is not dumpable (PR_GET_DUMPABLE 0 after main)", info.get("dumpable") == 0,
        "dumpable %r" % info.get("dumpable"))
    after = os.path.exists(real) and os.stat(real).st_mtime
    rec("HP-1e", "the store was made under the case's temp HOME; the real ~/.batman-release-drill untouched",
        os.path.isdir(os.path.join(c.home, ".batman-release-drill")) and before == after)


@rows("PV-15b")
def _host02(t):
    c = drill_case(t, "h02")
    r1 = inproc(c, ["--drill"], ("card", "pin"), card=card_desc(c, "release-key-K_drill", "c1", touch=False))
    i1 = c.remote_intent("drill")
    r2 = inproc(c, ["--drill"], ("card", "pin"), card=card_desc(c, "release-key-K_drill", "c2"))
    rec("PV-15b", "B-C4: the card refuses (no touch) -> rc 1 REFUSE P; the same content then signs, same intent",
        r1[0] == 1 and refused(r1[1], "P") and r2[0] == 0 and i1 is not None and c.remote_intent("drill") == i1,
        "first %r second %r %s" % (r1[0], r2[0], r2[1].strip()[-200:]))


@rows("PV-15c")
def _host03(t):
    c = drill_case(t, "h03")
    cd = card_desc(c, "release-key-K_test")         # E endorses K_drill; the card holds K_test
    rc, out, info = inproc(c, ["--drill"], ("card", "pin"), card=cd)
    log = card_log(cd["save"])
    rec("PV-15c", "B-C21: the card's 9C is not E's K -> REFUSE P naming 9C, no VERIFY with a PIN, no bundle",
        rc == 1 and refused(out, "P") and "9C" in out and not has_apdu(log, "0020008008")
        and not os.path.exists(os.path.join(c.home, ".batman-release-drill", "pending", c.version)),
        "rc %r %s" % (rc, out.strip()[-200:]))


@rows("C-2", "PV-13c")
def _host04(t):
    c = drill_case(t, "h04")
    rc, out, info = inproc(c, ["--drill"], ())       # no card given: the real PC/SC of this machine
    rec("C-2", "piv --drill runs no host check: no REFUSE H, the intent is stored, then the card step refuses (P)",
        rc == 1 and refused(out, "P") and "REFUSE H:" not in out and c.remote_intent("drill") is not None,
        "rc %r %s" % (rc, out.strip()[-200:]))
    rec("C-2", "scripts/lib has no hostcheck.py in this release",
        not os.path.exists(os.path.join(BM, "scripts", "lib", "hostcheck.py")))
    rec("PV-13c", "the piv process never imported pivsim", info.get("pivsim") is False, info)


def _deferred_host04(t):
    """H-1d, H-16 (deferred to the signing host, #115): kept as written before the code"""
    c = drill_case(t, "h04")
    rc, out, info = inproc(c, ["--drill"], ())       # the real machine's facts: not the signing host
    rec("H-1d", "H refuses on a machine that is not the signing host -> REFUSE H; libpcsclite never loaded",
        rc == 1 and refused(out, "H") and info.get("pcsc") is False, "rc %r pcsc %r %s" % (rc, info.get("pcsc"),
                                                                                         out.strip()[-200:]))
    rec("PV-13c", "the piv process never imported pivsim", info.get("pivsim") is False, info)
    rec("H-16", "H-1 refuses -> no intent on the remote", rc == 1 and c.remote_intent("drill") is None)
    c2 = drill_case(t, "h04b")
    rc, out, info = inproc(c2, ["--drill"], ("card", "pin"), card=card_desc(c2, "release-key-K_drill"),
                           host=host_ok(c2, model="Raspberry Pi 5 Model B Rev 1.0"))
    rec("H-16", "with a card given, H refuses (model) -> REFUSE H naming H-model, no intent, the card untouched",
        rc == 1 and refused(out, "H") and "H-model" in out and c2.remote_intent("drill") is None
        and card_log(os.path.join(c2.t, "card.json")) == [], "rc %r %s" % (rc, out.strip()[-200:]))


def _deferred_host05(t):
    """H-15 (deferred to the signing host, #115)"""
    c = drill_case(t, "h05")
    ok = host_ok(c)
    second = dict(ok, kb1_rule=None)
    cd = card_desc(c, "release-key-K_drill")
    rc, out, info = inproc(c, ["--drill"], ("card", "pin"), card=cd, host=[ok, second])
    rec("H-15", "facts change between H-1 and H-1b -> REFUSE H (H-kb1) before 'insert the YubiKey', card untouched",
        rc == 1 and refused(out, "H") and "H-kb1" in out and "insert the YubiKey" not in out
        and card_log(cd["save"]) == [], "rc %r %s" % (rc, out.strip()[-200:]))


@rows("ORD-3")
def _host06(t):
    c = drill_case(t, "h06")
    cd = card_desc(c, "release-key-K_drill", present_at_start=True)
    rc, out, info = inproc(c, ["--drill"], ("card", "pin"), card=cd)
    rec("ORD-3", "a card already inserted is seen only after the intent is stored (REFUSE P, intent on the remote)",
        rc == 1 and refused(out, "P") and c.remote_intent("drill") is not None, "rc %r %s" % (rc, out.strip()[-200:]))


@rows("ORD-4")
def _host07(t):
    c = Case(t, "h07")
    r = c.go()
    rec("ORD-4", "--signer test (no seam) signs without asking gh for a token", r[0] == 0 and
        first_idx(gh_lines(c), "auth token") is None, "rc %d" % r[0])
    c = Case(t, "h07b")
    r = c.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
    open(c.ghlog, "w").close()
    r2 = c.complete()
    rec("ORD-4", "--complete runs no TK", r[0] == 9 and r2[0] == 0 and gh_lines(c) == [], "rc %d %d" % (r[0], r2[0]))


@rows("ORD-5", "H-12i")
def _host08(t):
    c = Case(t, "h08")
    to = os.path.join(c.t, "good.noindex")
    r = _fetch(c, to, _run_json(c), _dl_dir(c))
    g = gh_lines(c)
    idx = [first_idx(g, n) for n in ("--version", "auth token", "user/repos", "api repos/", "run download")]
    rec("ORD-5", "fetch: gh --version, auth token, api user/repos, the run's metadata, then the download",
        r[0] == 0 and None not in idx and idx == sorted(idx), "rc %d order %s" % (r[0], idx))
    rec("H-12i", "B-F1's good fetch still downloads the six files after TK", r[0] == 0 and os.path.isdir(to))
    c.fake("gh", "rs-fake-gh.py", RS_GH_LOG=c.ghlog, RS_RUN_JSON=_run_json(c), RS_DL_DIR=_dl_dir(c), RS_GH_TK="nonempty")
    open(c.ghlog, "w").close()
    to = os.path.join(c.t, "tk.noindex")
    e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
    p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "fetch", "--run", "4242", "--to", to, env=e)
    g = gh_lines(c)
    rec("ORD-5", "fetch with a token that sees a private repository -> REFUSE TK before the metadata and the download",
        p.returncode == 1 and refused(p.stdout + p.stderr, "TK") and first_idx(g, "api repos/") is None
        and first_idx(g, "run download") is None and not os.path.exists(to), "rc %d" % p.returncode)


@rows("TK-1a", "TK-1b", "TK-1c", "TK-1d", "TK-1e", "TK-1f", "TK-1g", "TK-1h")
def _host09(t):
    outs, asked = [], 0
    for row, flag, rc, word in (("TK-1a", "", None, None), ("TK-1b", "gho", 1, "TK"), ("TK-1c", "nonempty", 1, "TK"),
                                ("TK-1d", "notjson", 1, "TK"), ("TK-1d", "notlist", 1, "TK"),
                                ("TK-1e", "rc1", 1, "TK"), ("TK-1f", "noauth", 1, "TK"),
                                ("TK-1g", "net", 2, "NOTHING"), ("TK-1g", "401", 2, "NOTHING")):
        c = drill_case(t, "tk-%s-%d" % (flag or "ok", len(results)))
        c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_GH_LOG=c.ghlog, RS_GH_TK=flag)
        r = c.go(signer="piv", extra=["--drill"])
        outs.append(r[1])
        g = gh_lines(c)
        asked += first_idx(g, "auth token") is not None
        handled = first_idx(g, "attestation verify") is not None
        if word is None:
            rec(row, "a fine-grained token that sees no private repository passes TK (gh then verifies attestations; "
                "the run stops later, not at TK)", first_idx(g, "auth token") is not None and handled
                and not refused(r[1], "TK"), r[1].strip()[-200:])
        else:
            ok = r[0] == rc and (refused(r[1], word) if word != "NOTHING" else "NOTHING TO CHECK" in r[1])
            rec(row, "TK with gh answering '%s' -> %s, gh handled no artifact" % (flag, word), ok and not handled,
                "rc %d %s" % (r[0], r[1].strip()[-200:]))
    rec("TK-1h", "TK read the token (gh auth token asked) and the token never appears in the tool's output",
        asked > 0 and not any("TESTTOKEN0123456789" in o for o in outs), "token asked in %d runs" % asked)


@rows("H-12a", "H-12c")
def _host10(t):
    c = drill_case(t, "h10")
    rc, out, info = inproc(c, ["--drill", "--params", c.x["params"]], ())
    rec("H-12a", "B-V2 in-process: piv with --params -> REFUSE R0; libpcsclite not loaded, pivsim not imported",
        rc == 1 and refused(out, "R0") and info.get("pcsc") is False and info.get("pivsim") is False, info)
    for name, knobs, extra in (
            ("B-Y1 drill root, E endorses the production K", dict(k="K_prod", prodk="K_prod"), ["--drill"]),
            ("B-Y4 the params list a production root", dict(classes="drill=drill,prod=prod", prodk="K_prod"),
             ["--drill"])):
        c = drill_case(t, "h10-%d" % len(results), **knobs)
        rc, out, info = inproc(c, extra, ())
        rec("H-12c", "%s -> still REFUSE R12 after TK ran; libpcsclite not loaded" % name,
            rc == 1 and refused(out, "R12") and info.get("pcsc") is False
            and first_idx(gh_lines(c), "auth token") is not None, "rc %r %s" % (rc, out.strip()[-160:]))


@rows("H-12d")
def _host11(t):
    c = drill_case(t, "h11", n="2")
    forge(c, "drill")
    rc, out, info = inproc(c, ["--drill"], (), first=False)
    rec("H-12d", "B-S1 in-process: a forged earlier signing -> REFUSE R1; libpcsclite not loaded, signer not run",
        rc == 1 and refused(out, "R1") and info.get("pcsc") is False and not os.path.exists(c.pivmark),
        "rc %r %s" % (rc, out.strip()[-160:]))


@rows("H-12k")
def _host12(t):
    name = "rs-fake-" + "piv.py"          # spelled in two parts so this check does not find itself
    users = [i for i, l in enumerate(open(os.path.join(HERE, "rs-b-405.py")).read().splitlines(), 1)
             if name in l and not l.lstrip().startswith("#")]
    rec("H-12k", "tests/405/%s is gone and no RB case still uses it" % name,
        not os.path.exists(os.path.join(HERE, name)) and not users, "users at lines %s" % users)


@rows("HP-1a", "HP-1b", "HP-1c")
def _host13(t):
    c = drill_case(t, "h13")
    rc, out, info = inproc(c, ["--drill"], ("pin",), pin=PIN)
    rec("HP-1a", "main(..., pin=...) without card -> raises (never reaches a reader); not just an unknown keyword",
        info.get("raised") is not None and "unexpected keyword" not in info["raised"] and info.get("pcsc") is False,
        info)
    c = drill_case(t, "h13b")
    cd = card_desc(c, "release-key-K_drill")
    rc, out, info = inproc(c, ["--drill"], ("card",), card=cd, tty="654321")
    log = card_log(cd["save"])
    pin_hex = ("654321".encode().hex() + "ff" * 2).upper()
    rec("HP-1b", "stdin a pipe (the confirmation), the PIN from /dev/tty: VERIFY carries the terminal's PIN",
        any(x.replace(" ", "").upper() == "0020008008" + pin_hex for x in log), "rc %r log %s" % (rc, log[:6]))
    c = drill_case(t, "h13c")
    cd = card_desc(c, "release-key-K_drill")
    rc, out, info = inproc(c, ["--drill"], ("card",), card=cd)   # no controlling terminal
    rec("HP-1c", "no /dev/tty -> refused at the PIN step, no VERIFY with data reached the card",
        rc == 1 and not has_apdu(card_log(cd["save"]), "0020008008"), "rc %r %s" % (rc, out.strip()[-160:]))


@rows("EV-1a", "EV-1b", "EV-1c", "EV-1d")
def _host14(t):
    c = drill_case(t, "h14")
    store = os.path.join(c.home, ".batman-release-drill")
    cd = card_desc(c, "release-key-K_drill")
    r1 = inproc(c, ["--drill"], ("card", "pin"), card=cd, pin="000000")   # wrong: 63C2
    unplug(cd)
    r2 = inproc(c, ["--drill"], ("card", "pin"), card=cd)                 # 2 left: event
    ev = os.path.join(store, "events.log")
    lines = open(ev).read().splitlines() if os.path.exists(ev) else []
    kinds = []
    for l in lines:
        try:
            kinds.append(json.loads(l).get("kind"))
        except ValueError:
            kinds.append(None)
    slog = os.path.join(store, "sign.log")
    sl = open(slog).read() if os.path.exists(slog) else ""
    rec("EV-1a", "a low PIN count is an event in events.log (0600), not a line of sign.log",
        r1[0] == 1 and r2[0] == 0 and "pin-tries-low" in kinds and oct(os.stat(ev).st_mode & 0o777) == "0o600"
        and "pin-tries-low" not in sl, "rc %r %r kinds %s" % (r1[0], r2[0], kinds))
    unplug(cd)
    r3 = inproc(c, ["--drill"], ("card", "pin"), card=cd)    # already signed: R10
    unplug(cd)
    r4 = inproc(c, ["--drill"], ("card", "pin"), card=cd)
    rec("EV-1b", "the next run prints the event of the run that signed, the run after it does not",
        "pin-tries-low" in r3[1] and "pin-tries-low" not in r4[1], "r3 %s" % r3[1].strip()[-200:])
    open(ev, "a").write("not json at all\n")
    open(os.path.join(store, "events.printed"), "w").write("999\n")
    unplug(cd)
    r5 = inproc(c, ["--drill"], ("card", "pin"), card=cd)
    rec("EV-1c", "a bad line and a bad count: everything is printed again, the bad line as it is, no traceback",
        "not json at all" in r5[1] and "pin-tries-low" in r5[1] and "Traceback" not in r5[1] and r5[0] == 1)
    before = open(ev).read()
    m = os.stat(ev).st_mtime_ns
    c.complete()
    rec("EV-1d", "--complete neither reads nor writes events.*", open(ev).read() == before and os.stat(ev).st_mtime_ns == m)


def seam_desc(c, host=None):
    d = {"card": card_desc(c, "release-key-K_test"), "pin": PIN}
    if host is not None:
        d["host"] = host
    p = os.path.join(c.t, "card-seam.json")
    json.dump(d, open(p, "w"))
    return p, d


@rows("SEAM-1", "SEAM-2")
def _host15(t):
    c = Case(t, "h15")
    os.makedirs(os.path.join(c.x["bm"], "tests", "405"), exist_ok=True)
    shutil.copy2(PIVSIM, os.path.join(c.x["bm"], "tests", "405", "pivsim.py"))
    os.chmod(os.path.join(c.x["bm"], "tests", "405", "pivsim.py"), 0o644)
    p, d = seam_desc(c)
    r = c.go(env={"RELEASE_SIGN_CARD": p})
    log = card_log(d["card"]["save"])
    rec("SEAM-1", "--signer test with RELEASE_SIGN_CARD signs through PivSigner over pivsim (GEN AUTH on the card)",
        r[0] == 0 and c.manifest() is not None and has_apdu(log, "0087119C"), "rc %d %s" % (r[0], r[1].strip()[-200:]))
    c = Case(t, "h15c")       # the --batman clone has no tests/405/pivsim.py
    p, d = seam_desc(c)
    r = c.go(env={"RELEASE_SIGN_CARD": p})
    rec("SEAM-2", "pivsim is loaded only from the --batman clone: absent there -> not signed, the message names it",
        r[0] != 0 and c.manifest() is None and "pivsim" in r[1], "rc %d %s" % (r[0], r[1].strip()[-160:]))


def _deferred_host15(t):
    """H-16 on the seam path (deferred to the signing host, #115)"""
    desc = seam_desc
    c = Case(t, "h15b")
    os.makedirs(os.path.join(c.x["bm"], "tests", "405"), exist_ok=True)
    shutil.copy2(PIVSIM, os.path.join(c.x["bm"], "tests", "405", "pivsim.py"))
    os.chmod(os.path.join(c.x["bm"], "tests", "405", "pivsim.py"), 0o644)
    gates = os.path.join(c.t, "gates")
    p, d = desc(c, host_ok(c, model="Raspberry Pi 4 Model B Rev 1.5"))
    r = c.go(env={"RELEASE_SIGN_CARD": p, "RELEASE_SIGN_TRACE_GATES": gates})
    rec("H-16", "seam path: H refuses -> REFUSE H, no gate ran, no intent", r[0] == 1 and refused(r[1], "H")
        and not os.path.exists(gates) and c.remote_intent() is None, "rc %d %s" % (r[0], r[1].strip()[-160:]))


@rows("R0-LIB")
def _host16(t):
    for name in ("pivcard.py", "ksetup.py", "yubico_ca.py"):
        if not os.path.isfile(os.path.join(BM, "scripts", "lib", name)):
            rec("R0-LIB", "scripts/lib/%s is pinned by R0" % name, False, "not in the tree")
            continue
        c = Case(t, "h16-%s" % name.split(".")[0])
        open(os.path.join(c.tool, "scripts", "lib", name), "a").write("\n# a local change\n")
        want("R0-LIB", "one line added to scripts/lib/%s -> REFUSE R0" % name, c.go(), 1, "R0")


@rows("C-1")
def _host17(t):
    c = drill_case(t, "h17")
    r = c.go(signer="piv")
    out = r[1]
    rec("C-1", "piv without --drill -> REFUSE R12 naming the signing host (#115), before TK: gh asked for no token",
        r[0] == 1 and refused(out, "R12") and "#115" in out and first_idx(gh_lines(c), "auth token") is None
        and c.remote_intent("drill") is None and c.remote_intent("main") is None, "rc %d %s" % (r[0], out.strip()[-200:]))
    c = drill_case(t, "h17b")
    cd = card_desc(c, "release-key-K_drill")
    rc, out, info = inproc(c, [], ("card", "pin"), card=cd)
    rec("C-1", "in-process with a card: piv without --drill -> REFUSE R12, the card untouched, libpcsclite not loaded",
        rc == 1 and refused(out, "R12") and "#115" in out and card_log(cd["save"]) == [] and info.get("pcsc") is False,
        "rc %r %s" % (rc, out.strip()[-200:]))
    c = Case(t, "h17c")
    r = c.go()
    rec("C-1", "--signer test (no --drill) is not affected: signs", r[0] == 0, "rc %d %s" % (r[0], r[1].strip()[-160:]))


def _deferred_host16(t):
    """R0-KHa (deferred to the signing host, #115)"""
    kh = os.path.join(BM, "scripts", "github-known-hosts")
    if not os.path.isfile(kh):
        rec("R0-KHa", "scripts/github-known-hosts exists and is pinned by R0", False, "not in the tree")
    else:
        c = Case(t, "h16")
        r0 = c.go()
        c2 = Case(t, "h16b")
        open(os.path.join(c2.tool, "scripts", "github-known-hosts"), "a").write("#")
        r = c2.go()
        want("R0-KHa", "one byte added to scripts/github-known-hosts -> REFUSE R0 (unchanged: signs)", r, 1, "R0",
             extra_ok=r0[0] == 0, extra_why="unchanged rc %d" % r0[0])
    hcpy = os.path.join(BM, "scripts", "lib", "hostcheck.py")
    if not os.path.isfile(hcpy):
        rec("R0-LIB", "scripts/lib/hostcheck.py is pinned by R0", False, "not in the tree")
    else:
        c = Case(t, "h16c")
        open(os.path.join(c.tool, "scripts", "lib", "hostcheck.py"), "a").write("\n# a local change\n")
        want("R0-LIB", "one line added to scripts/lib/hostcheck.py -> REFUSE R0", c.go(), 1, "R0")


@rows("REV-6")
def _rev6(t):
    """review finding 6 on dc5fcc7e: `gh auth token`'s answer is read from a pipe, never through a file"""
    c = drill_case(t, "rev6")
    r = c.go(signer="piv", extra=["--drill"])
    g = gh_lines(c)
    kinds = [l.split("=", 1)[1] for l in g if l.startswith("token-stdout=")]
    rec("REV-6", "TK reads gh auth token's stdout from a pipe (no file ever holds the token); TK still passes",
        kinds and all(k == "pipe" for k in kinds) and first_idx(g, "attestation verify") is not None
        and not refused(r[1], "TK") and "TESTTOKEN0123456789" not in r[1], "stdout kinds %s rc %d %s" % (
            kinds, r[0], r[1].strip()[-160:]))


@rows("REV-9")
def _rev9(t):
    """review finding 9 on dc5fcc7e: an events.log line carrying terminal escapes is printed with them neutralised"""
    c = drill_case(t, "rev9")
    store = os.path.join(c.home, ".batman-release-drill")
    os.makedirs(store, mode=0o700, exist_ok=True)
    ev = os.path.join(store, "events.log")
    with open(ev, "w", encoding="utf-8") as f:
        f.write("planted-head\x1b[2J\x1b]0;title\x07\u009b31m\x7fplanted-tail\n")
    os.chmod(ev, 0o600)
    rc, out, info = inproc(c, ["--drill"], ("card", "pin"), card=card_desc(c, "release-key-K_drill"))
    bad = sorted({"%02x" % ord(ch) for ch in out if ch in "\x1b\x07\x7f\x9b"})
    rec("REV-9", "a planted events.log line with ESC [2J, an OSC title, C1 CSI and DEL: no control byte reaches the "
        "output, the rest of the line is still shown", not bad and "planted-head" in out and "planted-tail" in out
        and "Traceback" not in out, "control bytes %s; %s" % (bad, [l for l in out.splitlines() if "planted" in l]))


HOST_CASES = [_host01, _host02, _host03, _host04, _host06, _host07, _host08, _host09, _host10, _host11,
              _host12, _host13, _host14, _host15, _host16, _host17, _rev6, _rev9]

# Row C-3: the rows this file covers, and those deferred in this release (option C, owner 2026-12-26) with the
# case that keeps their test. A deferred row is printed as DEFERRED, never counted as a pass.
DEFERRED = {
    "H-1d": "_deferred_host04 (no host check in this release; #115)",
    "H-16": "_deferred_host04, _deferred_host15 (no host check in this release; #115)",
    "H-15": "_deferred_host05 (no host check in this release; #115)",
    "H-11": "no host check in this release, so nothing to skip (#115)",
    "R0-KHa": "_deferred_host16 (the pinned GitHub host key comes with the deploy key; #115)",
}
DEFERRED_CASES = [_deferred_host04, _deferred_host05, _deferred_host15, _deferred_host16]
DECLARED = {"ORD-1", "ORD-3", "ORD-4", "ORD-5", "TK-1a", "TK-1b", "TK-1c", "TK-1d", "TK-1e", "TK-1f", "TK-1g",
            "TK-1h", "H-12a", "H-12c", "H-12d", "H-12i", "H-12k", "PV-13b", "PV-13c", "PV-15a", "PV-15b", "PV-15c",
            "HP-1a", "HP-1b", "HP-1c", "HP-1d", "HP-1e", "EV-1a", "EV-1b", "EV-1c", "EV-1d", "SEAM-1", "SEAM-2",
            "R0-LIB", "C-1", "C-2", "REV-6", "REV-9"} | set(DEFERRED)


def deferral_check():
    """C-3: every declared row has a result or a deferral; no deferred row has a result"""
    got = {r[0] for r in results}
    stale = sorted(set(DEFERRED) & got)
    silent = sorted(r for r in DECLARED - set(DEFERRED) if r not in got)
    rec("C-3", "no deferred row produced a result (a stale deferral)", not stale, "rows %s" % stale)
    rec("C-3", "every declared row produced a result or is deferred", not silent or bool(os.environ.get("RB_CASES")),
        "rows %s" % silent)


CASES = [_case00, _case01, _case02, _case03, _case04, _case05, _case06, _case07, _case08, _case09, _case10, _case11, _case12, _case13, _case14, _case15, _case16, _case17, _case18, _case19, _case20, _case21, _case22, _case23, _case24, _case25, _case26, _case27, _case28, _case29, _case30, _case31, _case32, _case33, _case34, _case35, _case36, _case37, _case38] + HOST_CASES


def cases(t):
    # RB_CASES=_case35,_case36: only those blocks (mutation runs); the summary line then says it was a subset
    pick = [n for n in os.environ.get("RB_CASES", "").split(",") if n]
    for fn in CASES:
        if pick and fn.__name__ not in pick:
            continue
        try:
            fn(t)
        except Exception as x:  # noqa: BLE001 — a harness error in one block is a FAIL of that block
            rec("HARNESS", "%s ran to the end" % fn.__name__, False, repr(x)[:300])

def main():
    if not FWSRC or not os.path.isfile(os.path.join(FWSRC, "scripts", "check-boot-img-405.sh")):
        print("rs-b-405: NOTHING TO CHECK: FW_SRC must name a firmware checkout with the two gates")
        sys.exit(2)
    t = tempfile.mkdtemp(prefix="rs-b-405.")
    try:
        try:
            cases(t)
        except Exception as x:  # noqa: BLE001 — a harness error is a FAIL, never a pass
            rec("HARNESS", "the cases ran to the end", False, repr(x)[:300])
    finally:
        for root, dirs, files in os.walk(t):
            for d in dirs:
                try:
                    os.chmod(os.path.join(root, d), 0o700)
                except OSError:
                    pass
        shutil.rmtree(t, ignore_errors=True)
    deferral_check()
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    for row, why in sorted(DEFERRED.items()):
        print("DEFERRED %s %s" % (row, why))
    print("rs-b-405: %d pass, %d fail, %d run, %d deferred%s" % (
        len(results) - len(bad), len(bad), len(results), len(DEFERRED),
        " (subset RB_CASES=%s)" % os.environ["RB_CASES"] if os.environ.get("RB_CASES") else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
