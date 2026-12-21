#!/usr/bin/env python3
"""tests/405/rs-wrapper-405.py (RW) — #405 B group: what scripts/release-sign.sh checks before it starts Python
(design §4.4; trace rows B-E1..B-E4). Written BEFORE the code; the negative controls are recorded in
tests/405/rs-wrapper-405.*.txt.

It reuses the RB fixture and Case (tests/405/rs-b-405.py): a fresh fixture per case, a copy of this tree's tool in a
Linux temp dir, HOME = a temp home with $HOME/.batman-release.

Contract fixed here:
  python     $HOME/.batman-release/venv/bin/python (the signing account's venv); else python3 on the fixed PATH
  E1 audit   before Python starts, the wrapper refuses ("release-sign: REFUSE E1: <path> …", rc 1) when anything below
             is writable by someone other than root, the user running it, or a group named in
             $HOME/.batman-release/writers ("group <name> <member>,<member>…", the members must match the system's
             list exactly): the tool's scripts/ (recursive); the venv (bin/python*, pyvenv.cfg, lib/python3*/
             recursive), the interpreter it resolves to and the one pyvenv.cfg's `home` names (each with its
             bin/python* and lib/python3*/); --fw, --batman,
             --records, --artifacts (recursive); $HOME/.gitconfig; the store (recursive); each directory on the fixed
             PATH and the files directly in it; and every ancestor of each up to / (one entry each). A root-owned
             sticky directory (/tmp) is allowed as an ancestor. An ACL entry that lets anyone write → refused; where
             the ACL cannot be read (no getfacl on Linux) a file with an ACL is refused. On macOS a tree on a volume
             that `mount` lists as "sealed" and "read-only" (the system volume: /usr/bin, /bin, /usr/sbin, /sbin) is
             accepted whoever owns its files (/usr/bin/uux belongs to _uucp); if df or mount cannot tell, it is not.
  E2 env     nothing of the caller's environment reaches Python or its children (env -i, python -I): PYTHONPATH,
             LD_PRELOAD / DYLD_INSERT_LIBRARIES, RELEASE_SIGN_GH, GIT_DIR, GIT_CONFIG_GLOBAL; git runs with
             GIT_CONFIG_NOSYSTEM=1; gh runs with GH_TELEMETRY=0 and its update notifiers off
  E3 git     $HOME/.gitconfig with safe.directory=*, core.sshCommand, core.hooksPath, core.fsmonitor, include.path /
             includeIf.*.path, or a credential.helper other than osxkeychain → "REFUSE E3: …" (rc 1)
  E4 seams   RELEASE_SIGN_FAIL_AT / _TRACE_READS / _TRACE_GATES / _NET_TIMEOUT with --signer piv (or fetch) → rc 2
             naming the variable, the signer never called
Needs what RB needs; the ACL case needs setfacl (FAILs where it is missing — never a silent pass).
"""
import importlib.util
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rsb", os.path.join(HERE, "rs-b-405.py"))
rsb = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rsb)
Case, want, rec, run, git, results = rsb.Case, rsb.want, rsb.rec, rsb.run, rsb.git, rsb.results


def chmod_add(p, bits):
    os.chmod(p, os.stat(p, follow_symlinks=False).st_mode & 0o7777 | bits)


def venv_copy(c):
    """a private copy of the test's venv (cp -a keeps the interpreter link), linked as the store's venv"""
    src = os.path.dirname(os.path.dirname(rsb.PY))
    dst = os.path.join(c.t, "venv")
    p = run("cp", "-a", src, dst)
    if p.returncode:
        raise RuntimeError("venv copy: " + p.stderr)
    os.remove(os.path.join(c.store, "venv"))
    os.symlink(dst, os.path.join(c.store, "venv"))
    return dst


def site_file(venv):
    for root, dirs, files in os.walk(os.path.join(venv, "lib")):
        if root.endswith("site-packages") and "cbor2" in dirs:
            return os.path.join(root, "cbor2", "__init__.py")
    raise RuntimeError("no cbor2 in the venv copy %s" % venv)


def bin_link_writable(c):
    """the store's bin/ holds links to the installed tools (design A-F4); a link's target is what runs"""
    d = os.path.join(c.t, "brew-bin")
    os.makedirs(d)
    real = os.path.join(c.store, "bin", "gh")
    os.rename(real, os.path.join(d, "gh"))
    os.symlink(os.path.join(d, "gh"), real)
    os.chmod(d, 0o777)


def _path_has_no_usr_local(t):
    # the fixed PATH is the store's bin/ and the system directories only (design §4.4, A-F4): /usr/local/bin is
    # writable by others on some machines (GitHub's runner: drwxrwxrwx) and is where another account's Homebrew lives
    c = Case(t, "e2-path")
    dump = os.path.join(c.t, "gh-env")
    real = os.path.join(c.store, "bin", "gh")
    os.rename(real, real + ".fake")
    open(real, "w").write("#!/bin/sh\nenv > %s\nexec %s \"$@\"\n" % (dump, real + ".fake"))
    os.chmod(real, 0o755)
    r = c.go()
    got = dict(l.split("=", 1) for l in open(dump).read().splitlines() if "=" in l) if os.path.exists(dump) else {}
    want("B-E2", "the tool's PATH is $HOME/.batman-release/bin and the system directories (no /usr/local/bin)", r, 0,
         extra_ok=got.get("PATH") == os.path.join(c.store, "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
         extra_why="PATH %r" % got.get("PATH"))


def venv_home_writable(c):
    """a venv copy whose pyvenv.cfg `home` (where the standard library comes from) is a world-writable directory
    holding the interpreter: what a --copies venv over a writable Python looks like"""
    v = venv_copy(c)
    home = os.path.join(c.t, "base-home")
    os.makedirs(home)
    real = os.path.realpath(os.path.join(v, "bin", "python"))
    for n in ("python3", os.path.basename(real)):
        if not os.path.exists(os.path.join(home, n)):
            os.symlink(real, os.path.join(home, n))
    os.chmod(home, 0o777)
    cfg = os.path.join(v, "pyvenv.cfg")
    lines = [l for l in open(cfg).read().splitlines() if not l.startswith("home")]
    open(cfg, "w").write("home = %s\n" % home + "\n".join(lines) + "\n")


def _e1(t):
    # B-E1 positive control: a clean setup signs through the audit
    c = Case(t, "e1-ok")
    r = c.go()
    want("B-E1", "a clean setup (nothing writable by others) signs", r, 0)
    # each place, made writable by others, is refused before Python starts (the signer never runs)
    cases = [
        ("the tool's scripts/lib/rsread.py world-writable", lambda c: chmod_add(os.path.join(c.tool, "scripts", "lib", "rsread.py"), 0o002)),
        ("the tool's scripts/lib/ group-writable (group not in writers)", lambda c: chmod_add(os.path.join(c.tool, "scripts", "lib"), 0o020)),
        ("the tool's parent directory world-writable (an ancestor)", lambda c: chmod_add(c.t, 0o002)),
        ("a file in the records clone world-writable", lambda c: chmod_add(os.path.join(c.x["records"], "README"), 0o002)),
        ("the firmware clone's .git/config world-writable", lambda c: chmod_add(os.path.join(c.x["fw"], ".git", "config"), 0o002)),
        ("the Batman clone's directory group-writable", lambda c: chmod_add(c.x["bm"], 0o020)),
        ("an artifact world-writable", lambda c: chmod_add(os.path.join(c.x["art"], "boot.img"), 0o002)),
        ("$HOME/.gitconfig world-writable", lambda c: (open(os.path.join(c.home, ".gitconfig"), "w").write("[user]\n\tname = x\n"),
                                                         chmod_add(os.path.join(c.home, ".gitconfig"), 0o002))),
        ("the store's bin/ world-writable", lambda c: chmod_add(os.path.join(c.store, "bin"), 0o002)),
        ("a package in the venv world-writable", lambda c: chmod_add(site_file(venv_copy(c)), 0o002)),
        ("a PATH directory in the store world-writable (a planted tool)", lambda c: chmod_add(os.path.join(c.store, "bin", "gh"), 0o002)),
        ("the venv's base interpreter (pyvenv.cfg home) in a world-writable directory", venv_home_writable),
        ("the store's bin/gh is a link to a tool in a world-writable directory", bin_link_writable),
    ]
    for i, (name, mk) in enumerate(cases):
        c = Case(t, "e1-%d" % i)
        mk(c)
        r = c.go()
        want("B-E1", name + " -> REFUSE E1, signer and gh never run", r, 1, "E1",
             extra_ok=c.manifest() is None and (not os.path.exists(c.ghlog) or open(c.ghlog).read() == ""),
             extra_why=r[1].strip()[-200:])
    # a group listed in writers with its real members is allowed; a wrong member list is refused
    grp = run("id", "-gn").stdout.strip()
    members = run("getent", "group", grp).stdout.strip().split(":")[-1] if shutil.which("getent") else ""
    c = Case(t, "e1-grp-ok")
    chmod_add(os.path.join(c.tool, "scripts", "lib"), 0o020)
    open(os.path.join(c.store, "writers"), "w").write("group %s %s\n" % (grp, members))
    r = c.go()
    want("B-E1", "group-writable by a group listed in writers with its real members -> signs", r, 0,
         extra_why="group %s members %r" % (grp, members))
    c = Case(t, "e1-grp-bad")
    chmod_add(os.path.join(c.tool, "scripts", "lib"), 0o020)
    open(os.path.join(c.store, "writers"), "w").write("group %s %s\n" % (grp, (members + ",nobody").strip(",")))
    r = c.go()
    want("B-E1", "writers names the group with members that differ from the system's -> REFUSE E1", r, 1, "E1")
    # ACL: a named user may write a file in the records clone
    c = Case(t, "e1-acl")
    if not shutil.which("setfacl"):
        rec("B-E1", "an ACL lets another user write a file in the records clone -> REFUSE E1", False,
            "setfacl is not installed here: the case cannot be set up (not a pass)")
    else:
        p = run("setfacl", "-m", "u:nobody:rw", os.path.join(c.x["records"], "README"))
        r = c.go()
        want("B-E1", "an ACL lets another user write a file in the records clone -> REFUSE E1", r, 1, "E1",
             extra_ok=p.returncode == 0, extra_why=p.stderr.strip())


def _e2(t):
    # B-E2 the caller's environment does not reach Python or its children. Seen from inside: the planted json.py
    # leaves a mark if Python imports it; gh (run by the tool) writes the environment it got
    c = Case(t, "e2")
    mark = os.path.join(c.t, "marks")
    pp = os.path.join(c.t, "pp")
    os.makedirs(pp)
    open(os.path.join(pp, "json.py"), "w").write("open(%r, 'a').write('PYTHONPATH json.py imported\\n')\n"
                                                  "raise ImportError('planted')\n" % mark)
    gh = os.path.join(c.t, "planted-gh")
    open(gh, "w").write("#!/bin/sh\necho 'RELEASE_SIGN_GH used' >> %s\nexit 1\n" % mark)
    os.chmod(gh, 0o755)
    dump = os.path.join(c.t, "gh-env")
    real = os.path.join(c.store, "bin", "gh")
    os.rename(real, real + ".fake")
    open(real, "w").write("#!/bin/sh\nenv > %s\nexec %s \"$@\"\n" % (dump, real + ".fake"))
    os.chmod(real, 0o755)
    planted = {"PYTHONPATH": pp, "LD_PRELOAD": "/nonexistent-planted.so",
               "DYLD_INSERT_LIBRARIES": "/nonexistent-planted.dylib", "RELEASE_SIGN_GH": gh,
               "GIT_DIR": os.path.join(c.t, "no-such-git-dir"), "GIT_CONFIG_GLOBAL": os.path.join(c.t, "planted-gitconfig"),
               "OPENSSL_CONF": os.path.join(c.t, "planted-openssl.cnf")}
    open(planted["GIT_CONFIG_GLOBAL"], "w").write("[core]\n\thooksPath = /nonexistent\n")
    r = c.go(env=planted)
    marks = open(mark).read() if os.path.exists(mark) else ""
    got = dict(l.split("=", 1) for l in open(dump).read().splitlines() if "=" in l) if os.path.exists(dump) else None
    leaked = sorted(k for k in planted if got is not None and k in got)
    want("B-E2", "PYTHONPATH (planted json.py), LD_PRELOAD, DYLD_INSERT_LIBRARIES, RELEASE_SIGN_GH, GIT_DIR, "
         "GIT_CONFIG_GLOBAL, OPENSSL_CONF set by the caller -> none reaches Python or gh; GIT_CONFIG_NOSYSTEM=1; it signs",
         r, 0, extra_ok=marks == "" and got is not None and not leaked and got.get("GIT_CONFIG_NOSYSTEM") == "1",
         extra_why="marks %r leaked %s nosystem %r" % (marks, leaked, (got or {}).get("GIT_CONFIG_NOSYSTEM")))
    # B-E2 gh writes $HOME/.local/state/gh/device-id and sends telemetry unless GH_TELEMETRY is 0 (gh 2.108; owner
    # 2026-12-20: off on the signing computer); the update notifiers are off too
    tel = {k: (got or {}).get(k) for k in ("GH_TELEMETRY", "GH_NO_UPDATE_NOTIFIER", "GH_NO_EXTENSION_UPDATE_NOTIFIER")}
    want("B-E2", "gh runs with GH_TELEMETRY=0 and the update notifiers off", r, 0,
         extra_ok=got is not None and tel == {"GH_TELEMETRY": "0", "GH_NO_UPDATE_NOTIFIER": "1",
                                              "GH_NO_EXTENSION_UPDATE_NOTIFIER": "1"},
         extra_why="gh saw %s" % tel)


def _e3(t):
    # B-E3 dangerous settings in $HOME/.gitconfig
    bad = [("safe.directory = *", "[safe]\n\tdirectory = *\n"),
           ("core.sshCommand", "[core]\n\tsshCommand = ssh -o ProxyCommand=evil\n"),
           ("core.hooksPath", "[core]\n\thooksPath = /tmp/hooks\n"),
           ("core.fsmonitor", "[core]\n\tfsmonitor = /tmp/fsm\n"),
           ("include.path", "[include]\n\tpath = /tmp/other.gitconfig\n"),
           ("includeIf path", "[includeIf \"gitdir:/\"]\n\tpath = /tmp/other.gitconfig\n"),
           ("credential.helper store", "[credential]\n\thelper = store\n")]
    for i, (name, body) in enumerate(bad):
        c = Case(t, "e3-%d" % i)
        open(os.path.join(c.home, ".gitconfig"), "w").write(body)
        r = c.go()
        want("B-E3", "$HOME/.gitconfig sets %s -> REFUSE E3" % name, r, 1, "E3", extra_ok=c.manifest() is None)
    c = Case(t, "e3-ok")
    open(os.path.join(c.home, ".gitconfig"), "w").write("[user]\n\tname = signer\n[credential]\n\thelper = osxkeychain\n")
    r = c.go()
    want("B-E3", "$HOME/.gitconfig with a user name and credential.helper osxkeychain -> signs", r, 0)


def _e4(t):
    # B-E4 every test seam is refused with piv (and with fetch), naming it; the signer is never called
    for v in ("RELEASE_SIGN_FAIL_AT", "RELEASE_SIGN_TRACE_READS", "RELEASE_SIGN_TRACE_GATES", "RELEASE_SIGN_NET_TIMEOUT"):
        c = Case(t, "e4-" + v[13:].lower())
        r = c.go(signer="piv", env={v: "after-intent" if v.endswith("FAIL_AT") else (
            "3" if v.endswith("TIMEOUT") else os.path.join(c.t, "trace"))})
        want("B-E4", "%s with --signer piv -> NOTHING TO CHECK naming it, signer 0" % v, r, 2, "NOTHING",
             extra_ok=v in r[1] and c.piv_calls() == 0)
        e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"], v: "3"}
        p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "fetch", "--run", "4242", "--to",
                os.path.join(c.t, "f.noindex"), env=e)
        want("B-E4", "%s with fetch -> NOTHING TO CHECK naming it" % v, (p.returncode, p.stdout + p.stderr), 2,
             "NOTHING", extra_ok=v in p.stdout + p.stderr)


def _audit(t):
    # `release-sign.sh audit [--fw … --batman … --records … --artifacts …] [--drill]`: the E1/E3 checks alone, for
    # the signing computer's probe (design §14, order 0) — rc 0 "audit ok", rc 1 the same refusal; Python never runs
    def args(c):
        return ["audit", "--fw", c.x["fw"], "--batman", c.x["bm"], "--records", c.x["records"], "--artifacts", c.x["art"]]

    def plant(c):
        v = venv_copy(c)
        mark = os.path.join(c.t, "python-ran")
        py = os.path.join(v, "bin", "python")
        os.remove(py)
        open(py, "w").write("#!/bin/sh\ntouch %s\nexec %s \"$@\"\n" % (mark, rsb.PY))
        os.chmod(py, 0o755)
        return mark
    for name, mk, rc in (("a clean setup -> rc 0 'audit ok'", None, 0),
                         ("a world-writable file in the records clone -> REFUSE E1", "rec", 1),
                         ("$HOME/.gitconfig with core.hooksPath -> REFUSE E3", "gc", 1)):
        c = Case(t, "audit-%s" % (mk or "ok"))
        mark = plant(c)
        if mk == "rec":
            chmod_add(os.path.join(c.x["records"], "README"), 0o002)
        if mk == "gc":
            open(os.path.join(c.home, ".gitconfig"), "w").write("[core]\n\thooksPath = /tmp/h\n")
        e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
        p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), *args(c), env=e)
        out = p.stdout + p.stderr
        want("B-E1", "audit mode: " + name + "; Python never started", (p.returncode, out), rc,
             "E1" if mk == "rec" else ("E3" if mk == "gc" else None),
             extra_ok=not os.path.exists(mark) and (rc != 0 or "audit ok" in out), extra_why=out.strip()[-200:])


def _sealed(t):
    # B-E1 on macOS: the system directories on the PATH live on the sealed, read-only system volume (SSV), where
    # files belong to system accounts (/usr/bin/uux: _uucp, seen on the signing computer 2026-12-21) and nobody can
    # change them while the system runs. A tree on a volume that `mount` lists as both "sealed" and "read-only" is
    # accepted whoever owns it; anything else keeps the checks (a volume that is only read-only, only sealed, a
    # failing df, or not macOS). White-box: uname / df / mount are faked on the caller's PATH, which the wrapper's own
    # commands use (the caller is the signing account; E1 is a configuration audit, design §4.4).
    def fakes(c, os_name, opts, df_ok=True):
        fb = os.path.join(c.t, "fakebin")
        os.makedirs(fb)
        sealed = os.path.realpath(c.tool)
        files = {
            "uname": "#!/bin/sh\necho %s\n" % os_name,
            "df": "#!/bin/sh\n%sfor p; do :; done\ncase \"$p\" in %s|%s/*) m=/fake-sealed ;; *) m=/ ;; esac\n"
                  "echo 'Filesystem 512-blocks Used Available Capacity Mounted on'\n"
                  "echo \"/dev/disk9 1 1 1 1%% $m\"\n" % ("" if df_ok else "exit 1\n", sealed, sealed),
            "mount": "#!/bin/sh\necho '/dev/disk3s1 on / (apfs, local, journaled)'\n"
                     "echo '/dev/disk9 on /fake-sealed (apfs, %s, journaled)'\n" % opts,
        }
        for n, body in files.items():
            open(os.path.join(fb, n), "w").write(body)
            os.chmod(os.path.join(fb, n), 0o755)
        return fb
    for name, os_name, opts, df_ok, where, rc in (
            ("macOS, the tool's tree on a sealed read-only volume holds a world-writable file -> audit ok",
             "Darwin", "sealed, local, read-only", True, "tool", 0),
            ("macOS, the volume is read-only but not sealed -> REFUSE E1", "Darwin", "local, read-only", True, "tool", 1),
            ("macOS, the volume is sealed but not read-only -> REFUSE E1", "Darwin", "sealed, local", True, "tool", 1),
            ("not macOS (Linux), the same mount table -> REFUSE E1", "Linux", "sealed, local, read-only", True, "tool", 1),
            ("macOS, df fails -> REFUSE E1 (fail closed)", "Darwin", "sealed, local, read-only", False, "tool", 1),
            ("macOS, a sealed tool tree does not cover the records clone -> REFUSE E1", "Darwin",
             "sealed, local, read-only", True, "rec", 1)):
        c = Case(t, "sealed-%d" % len(results))
        fb = fakes(c, os_name, opts, df_ok)
        chmod_add(os.path.join(c.tool, "scripts", "lib", "rsread.py") if where == "tool"
                  else os.path.join(c.x["records"], "README"), 0o002)
        e = {"HOME": c.home, "PATH": fb + os.pathsep + os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
        p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "audit", "--records", c.x["records"], env=e)
        out = p.stdout + p.stderr
        want("B-E1", "sealed system volume: " + name, (p.returncode, out), rc, "E1" if rc else None,
             extra_ok=rc != 0 or "audit ok" in out, extra_why=out.strip()[-200:])


CASES = [_e1, _e2, _path_has_no_usr_local, _e3, _e4, _audit, _sealed]


def main():
    if not rsb.FWSRC:
        print("rs-wrapper-405: NOTHING TO CHECK: FW_SRC must name a firmware checkout with the two gates")
        sys.exit(2)
    t = tempfile.mkdtemp(prefix="rs-wrapper-405.")
    pick = [n for n in os.environ.get("RW_CASES", "").split(",") if n]
    try:
        for fn in CASES:
            if pick and fn.__name__ not in pick:
                continue
            try:
                fn(t)
            except Exception as x:  # noqa: BLE001 — a harness error is a FAIL, never a pass
                rec("HARNESS", "%s ran to the end" % fn.__name__, False, repr(x)[:300])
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
    print("rs-wrapper-405: %d pass, %d fail, %d run%s" % (len(results) - len(bad), len(bad), len(results),
                                                         " (subset RW_CASES=%s)" % os.environ["RW_CASES"]
                                                         if os.environ.get("RW_CASES") else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
