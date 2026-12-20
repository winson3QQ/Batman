#!/usr/bin/env python3
"""tests/405/rs-b-405.py (RB) — #405 B group: the signing flow of scripts/release-sign.sh (records, interruptions,
root classes, the tool and environment checks). Trace: the B group table in the private records repository, rows
B-C*, B-L1, B-V*, B-Y*, B-I3, B-I5, B-I6, B-O*. Written BEFORE the code (global rule); on main every case FAILs.

Each case builds a fresh fixture (tests/405/rs_fixture.py with records=git tool_in_pin=1: a bare records.git plays
the private records repository, the pinned Batman commit carries this tree's tool) and runs a COPY of this tree's
scripts/release-sign.sh + scripts/lib from a Linux temp dir (so file modes are real), with HOME = a temp home.

Contract fixed here (the design gives the structure; the words are fixed by this test):
  store       $HOME/.batman-release (prod and --signer test) / $HOME/.batman-release-drill (--drill); in it:
              lock, sign.log (piv), pending/<v>/ (format, pin, branch, manifest.cbor, entry.json, records/…, DONE),
              quarantine/<v>/, tmp/
  tools       release-sign.sh runs Python as `env -i HOME=… PATH=$HOME/.batman-release/bin:/usr/local/bin:/usr/bin:
              /bin:/usr/sbin:/sbin LANG=C <python> -I …`; <python> = $HOME/.batman-release/python if it exists, else
              python3 on that PATH. gh and yubico-piv-tool are found on that PATH (no RELEASE_SIGN_GH).
  intent      records clone (git, branch main; drill: branch drill): intents/<v> = "<v> <digest> <fw commit>\\n",
              committed and pushed to origin before the key is used; digest = sha256 of S's payload (fields 1-4, 8, 9)
  out         <--out>/<v>/manifest.cbor
  modes       sign (as today, plus --drill); --complete --records <clone> [--out DIR] [--quarantine <v>]
  rc / words  0 signed; 1 "release-sign: REFUSE <word>: …"; 2 "release-sign: NOTHING TO CHECK: …". Words:
              I1 version prepared for other content · I2 intents/<v> changed in history (version burned) · I3 intent
              not stored remotely, not signed · I4 records clone not clean / not pushed / not on its branch · I5
              origin/main is not a descendant of the last fetch · P1 an unfinished record bundle, run --complete ·
              R0 the running tool is not the pinned one · R10 already signed · R12 key / root class
  test seams  --signer test only (release-sign.sh passes them through env -i only then; piv refuses to start when
              any is set): RELEASE_SIGN_FAIL_AT=<point> ends the process with os._exit(9) at that point (after-intent,
              after-sign, after-bundle-tmp, after-done, after-out, after-releases, after-jsonl);
              RELEASE_SIGN_TRACE_READS=<file> appends one line per image read (rsread call);
              RELEASE_SIGN_TRACE_GATES=<file> appends one line per firmware gate run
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


def pyw(store):
    """$HOME/.batman-release/python: a launcher for the venv's interpreter (a symlink would not activate the venv
    under `python -I`)"""
    p = os.path.join(store, "python")
    open(p, "w").write('#!/bin/sh\nexec %s "$@"\n' % PY)
    os.chmod(p, 0o755)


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
        self.fake("yubico-piv-tool", "rs-fake-piv.py", RS_PIV_KEY=self.piv_key, RS_PIV_RC=self.piv_rc,
                  RS_PIV_LOG=self.pivlog)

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


CASES = [_case00, _case01, _case02, _case03, _case04, _case05, _case06, _case07, _case08, _case09, _case10, _case11, _case12, _case13, _case14, _case15, _case16, _case17, _case18, _case19, _case20, _case21, _case22, _case23, _case24, _case25, _case26, _case27, _case28, _case29]


def cases(t):
    for fn in CASES:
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
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    print("rs-b-405: %d pass, %d fail, %d run" % (len(results) - len(bad), len(bad), len(results)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
