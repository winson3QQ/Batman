#!/usr/bin/env python3
"""tests/405/b-p1.py — the macOS subset of the signing tool, run on the owner's signing computer before the B group PR
merges (#405 B group design §4.7 order 2; trace B-P1). Also runs on Linux (a dry run of the runner itself).

  <signing venv>/bin/python tests/405/b-p1.py [--venv DIR]      (DIR default: $HOME/.batman-release/venv)

It uses the prebuilt fixture (tests/405/b-p1-build.sh made it on Linux: the signing computer has no mksquashfs or
mtools), unpacked at the fixed path /tmp/bp1fx, and a throwaway HOME whose store links the signing venv and holds a copy
of the signing store's writers file (the store that holds the venv; read only). Nothing in the real HOME, the real
store or the records repository is changed; no YubiKey is used (--signer test, the public T).

  M0  the fixture is the committed one (sha256) and not stale (its pinned tool = this checkout's tool)
  M1  rsread on this machine reads the files the oracle hashed on Linux (unsquashfs -cat / mtype / mdir), byte for byte
  M2  a whole signing through the wrapper: audit on this file system, env -i, python -I, both firmware gates (this
      machine's /bin/sh, bash and openssl), intent pushed and read back, bundle with F_FULLFSYNC, out/<v>/manifest.cbor
      that verifies under T
  M3  an ACL that lets everyone write a file in the records clone -> REFUSE E1 (macOS: chmod +a; Linux: setfacl)
  M4  DYLD_INSERT_LIBRARIES / PYTHONPATH from the caller reach neither Python nor gh; it signs
  M5  $HOME/.gitconfig with core.hooksPath -> REFUSE E3
  M6  interrupted after the bundle is DONE (--signer test seam), then --complete writes it out without the signer
Print the whole output into the private records. Zero checks run = FAIL.
"""
import argparse
import hashlib
import os
import platform
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
FX = os.path.join(HERE, "fixtures")
W = "/tmp/bp1fx"
results = []


def rec(name, ok, why=""):
    results.append((name, bool(ok), why))


def run(*a, env=None, inp=None, cwd=None):
    return subprocess.run(a, env=env, input=inp, capture_output=True, text=True, cwd=cwd)


def unpack():
    if os.path.lexists(W):
        st = os.lstat(W)
        if stat.S_ISLNK(st.st_mode) or st.st_uid != os.getuid():
            raise SystemExit("b-p1: %s exists and is not this account's directory — remove it first" % W)
        shutil.rmtree(W)
    os.mkdir(W, 0o700)
    with tarfile.open(os.path.join(FX, "b-p1.tar.gz")) as tf:
        for m in tf.getmembers():
            if not m.name.startswith("bp1fx/w") or m.issym() or m.islnk() or ".." in m.name.split("/"):
                raise SystemExit("b-p1: unexpected member %s in the fixture" % m.name)
        tf.extractall("/tmp", filter="data") if hasattr(tarfile, "data_filter") else tf.extractall("/tmp")
    return os.path.join(W, "w")


def git(d, *a):
    return run("git", "-C", d, *a).stdout


class Env:
    """a throwaway HOME, store and tool copy around a freshly unpacked fixture"""

    def __init__(self, venv, name):
        self.w = unpack()
        self.t = tempfile.mkdtemp(prefix="b-p1-%s." % name)
        os.chmod(self.t, 0o755)
        self.home = os.path.join(self.t, "home")
        self.store = os.path.join(self.home, ".batman-release")
        os.makedirs(os.path.join(self.store, "bin"), mode=0o700)
        os.chmod(self.home, 0o755)
        os.chmod(self.store, 0o700)
        os.symlink(venv, os.path.join(self.store, "venv"))
        # the signing store's writers file (read, never changed): it lists the group that may write the venv's
        # Python (python.org's framework is root:admin 775 on the signing computer, 2026-12-21); without it the
        # audit rightly refuses that Python and M2, M4, M5, M6 test nothing but that refusal
        wr = os.path.join(os.path.dirname(venv), "writers")
        if os.path.isfile(wr):
            shutil.copyfile(wr, os.path.join(self.store, "writers"))
            os.chmod(os.path.join(self.store, "writers"), 0o600)
        self.py = os.path.join(venv, "bin", "python")
        self.tool = os.path.join(self.t, "tool", "scripts")
        os.makedirs(os.path.join(self.tool, "lib"))
        shutil.copy(os.path.join(BM, "scripts", "release-sign.sh"), self.tool)
        shutil.copy(os.path.join(self.w, "params"), os.path.join(self.tool, "release-sign.params"))
        for n in os.listdir(os.path.join(BM, "scripts", "lib")):
            if n.endswith(".py"):
                shutil.copy(os.path.join(BM, "scripts", "lib", n), os.path.join(self.tool, "lib"))
        for root, dirs, files in os.walk(os.path.join(self.t, "tool")):
            for n in dirs + files:
                q = os.path.join(root, n)
                os.chmod(q, os.stat(q).st_mode & ~0o022)
        self.ghenv = os.path.join(self.t, "gh-env")
        gh = os.path.join(self.store, "bin", "gh")
        open(gh, "w").write("#!/bin/sh\nenv > %s\nRS_ATT=%s exec %s %s \"$@\"\n"
                            % (self.ghenv, os.path.join(self.w, "att.json"), self.py, os.path.join(HERE, "rs-fake-gh.py")))
        os.chmod(gh, 0o755)
        self.out = os.path.join(self.t, "out")
        self.fx = __import__("json").load(open(os.path.join(self.w, "fx.json")))
        self.version = self.fx["version"]

    def go(self, extra=(), env=None, complete=False):
        if complete:
            a = ["--complete", "--records", self.fx["records"], "--out", self.out]
        else:
            a = ["--run", "4242", "--attempt", "1", "--commit", self.fx["C"], "--fw", self.fx["fw"], "--batman",
                 self.fx["bm"], "--artifacts", self.fx["art"], "--records", self.fx["records"], "--endorsement",
                 os.path.join(self.fx["keys"], "E.cbor"), "--boot-pubkey", os.path.join(self.fx["keys"], "dev.pub"),
                 "--signer", "test", "--out", self.out, "--first-start", self.fx["c0"], *extra]
        e = {"HOME": self.home, "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"}
        e.update(env or {})
        p = run("sh", os.path.join(self.tool, "release-sign.sh"), *a, env=e,
                inp=None if complete else "sign %s\n" % self.version)
        return p.returncode, p.stdout + p.stderr

    def manifest(self):
        p = os.path.join(self.out, self.version, "manifest.cbor")
        return p if os.path.exists(p) else None

    def verifies(self):
        m = self.manifest()
        if not m:
            return False, "no manifest"
        code = ("import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r; "
                "m = open(sys.argv[2], 'rb').read(); t = bytes.fromhex(open(sys.argv[3]).read().strip()); "
                "e, s = r.open_manifest(m, t); print(s[1])")
        p = run(self.py, "-I", "-c", code, os.path.join(BM, "scripts", "lib"), m, os.path.join(BM, "tests", "keys", "T.pub"))
        return p.returncode == 0 and p.stdout.strip() == self.version, (p.stdout + p.stderr).strip()[-200:]

    def close(self):
        for root, dirs, files in os.walk(self.t):
            for d in dirs:
                try:
                    os.chmod(os.path.join(root, d), 0o700)
                except OSError:
                    pass
        shutil.rmtree(self.t, ignore_errors=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--venv", default=os.path.expanduser("~/.batman-release/venv"))
    a = ap.parse_args()
    venv = os.path.realpath(a.venv)
    print("b-p1: %s %s, python %s, venv %s" % (platform.system(), platform.release(), sys.version.split()[0], venv))
    # M0
    want = open(os.path.join(FX, "b-p1.sha256")).read().split()[0]
    got = hashlib.sha256(open(os.path.join(FX, "b-p1.tar.gz"), "rb").read()).hexdigest()
    rec("M0 the fixture is the committed one (sha256)", got == want, "%s != %s" % (got, want))
    if got != want:
        return finish()
    w = unpack()
    pin = __import__("json").load(open(os.path.join(w, "fx.json")))["feed"]
    stale = []
    names = git(os.path.join(w, "bm"), "ls-tree", "--name-only", pin, "scripts/lib/").split()
    for n in ["scripts/release-sign.sh"] + [x for x in names if x.endswith(".py")]:
        if git(os.path.join(w, "bm"), "show", "%s:%s" % (pin, n)) != open(os.path.join(BM, n)).read():
            stale.append(n)
    mine = sorted("scripts/lib/" + x for x in os.listdir(os.path.join(BM, "scripts", "lib")) if x.endswith(".py"))
    if sorted(x for x in names if x.endswith(".py")) != mine:
        stale.append("the scripts/lib/*.py list")
    rec("M0 the fixture pins this checkout's tool (rebuild with tests/405/b-p1-build.sh if not)", not stale, stale)
    if stale:
        return finish()
    # M1
    sys.path.insert(0, os.path.join(BM, "scripts", "lib"))
    import rsread
    bad = []
    for line in open(os.path.join(FX, "b-p1-oracle.txt")):
        if line.startswith("#") or not line.strip():
            continue
        kind, path, h = line.split()
        if kind == "squash":
            b = rsread.squash_read(os.path.join(w, "art", "root.squashfs"), path)
        elif kind == "fat":
            b = rsread.fat_read(os.path.join(w, "art", "boot.img"), path)
        else:
            b = "".join(l + "\n" for l in rsread.fat_list(os.path.join(w, "art", "boot.img"))).encode()
        if b is None or hashlib.sha256(b).hexdigest() != h:
            bad.append("%s %s" % (kind, path))
    rec("M1 rsread reads what unsquashfs / mtype / mdir read on Linux, byte for byte (%d files)"
        % sum(1 for l in open(os.path.join(FX, "b-p1-oracle.txt")) if not l.startswith("#")), not bad, bad)
    # M2
    e = Env(venv, "m2")
    try:
        r = e.go()
        ok, why = e.verifies()
        intent = run("git", "-C", e.fx["records"] + ".git", "show", "main:intents/%s" % e.version).stdout
        rec("M2 a whole signing through the wrapper signs; the manifest verifies under T; the intent is on origin",
            r[0] == 0 and ok and intent.startswith(e.version), "rc %d %s | %s" % (r[0], r[1].strip()[-300:], why))
    finally:
        e.close()
    # M3
    e = Env(venv, "m3")
    try:
        f = os.path.join(e.fx["records"], "README")
        if platform.system() == "Darwin":
            p = run("chmod", "+a", "everyone allow write", f)
        elif shutil.which("setfacl"):
            p = run("setfacl", "-m", "u:nobody:rw", f)
        else:
            p = None
        if p is None or p.returncode:
            rec("M3 an ACL that lets everyone write -> REFUSE E1", False, "the ACL could not be set: %s"
                % (p.stderr if p else "no setfacl"))
        else:
            r = e.go()
            rec("M3 an ACL that lets everyone write a file in the records clone -> REFUSE E1",
                r[0] == 1 and "REFUSE E1:" in r[1] and e.manifest() is None, r[1].strip()[-300:])
    finally:
        e.close()
    # M4
    e = Env(venv, "m4")
    try:
        pp = os.path.join(e.t, "pp")
        os.makedirs(pp)
        mark = os.path.join(e.t, "mark")
        open(os.path.join(pp, "json.py"), "w").write("open(%r, 'a').write('x')\nraise ImportError('planted')\n" % mark)
        planted = {"DYLD_INSERT_LIBRARIES": "/nonexistent-planted.dylib", "PYTHONPATH": pp,
                   "GIT_CONFIG_GLOBAL": os.path.join(e.t, "nope")}
        r = e.go(env=planted)
        got = open(e.ghenv).read() if os.path.exists(e.ghenv) else ""
        leaked = [k for k in planted if k + "=" in got]
        rec("M4 DYLD_INSERT_LIBRARIES / PYTHONPATH / GIT_CONFIG_GLOBAL reach neither Python nor gh; it signs",
            r[0] == 0 and not leaked and not os.path.exists(mark) and "GIT_CONFIG_NOSYSTEM=1" in got,
            "rc %d leaked %s mark %s %s" % (r[0], leaked, os.path.exists(mark), r[1].strip()[-200:]))
    finally:
        e.close()
    # M5
    e = Env(venv, "m5")
    try:
        open(os.path.join(e.home, ".gitconfig"), "w").write("[core]\n\thooksPath = /tmp/h\n")
        r = e.go()
        rec("M5 $HOME/.gitconfig with core.hooksPath -> REFUSE E3", r[0] == 1 and "REFUSE E3:" in r[1], r[1].strip()[-200:])
    finally:
        e.close()
    # M6
    e = Env(venv, "m6")
    try:
        r = e.go(env={"RELEASE_SIGN_FAIL_AT": "after-done"})
        pend = os.path.isdir(os.path.join(e.store, "pending", e.version))
        r2 = e.go(complete=True)
        ok, why = e.verifies()
        rec("M6 interrupted after DONE; --complete writes out/<v>/ and releases/<v>/ without the signer",
            r[0] == 9 and pend and r2[0] == 0 and ok and not os.path.exists(os.path.join(e.store, "pending", e.version))
            and os.path.isdir(os.path.join(e.fx["records"], "releases", e.version)),
            "first rc %d pending %s; complete rc %d %s | %s" % (r[0], pend, r2[0], r2[1].strip()[-200:], why))
    finally:
        e.close()
    return finish()


def finish():
    shutil.rmtree(W, ignore_errors=True)
    bad = [r for r in results if not r[1]]
    for name, ok, why in results:
        print("%s %s%s" % ("PASS" if ok else "FAIL", name, "" if ok else " -> %s" % (why,)))
    print("b-p1: %d pass, %d fail" % (len(results) - len(bad), len(bad)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
