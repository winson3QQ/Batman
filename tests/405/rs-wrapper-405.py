#!/usr/bin/env python3
"""tests/405/rs-wrapper-405.py (RW) — #405 B group: what scripts/release-sign.sh checks before it starts Python
(design §4.4; trace rows B-E1..B-E4; and of the signing-host table, design v7: H-10a, URL-1f,
E3-L*, PV-13a, KS-6c/d, KS-10, KS-11a, KS-12, CK-1a, ORD-6, H-12b, H-12g, C-1..C-3; H-10b-e, DK-1a-c,
HR-1* deferred in this release (option C) — the block before CASES). Written BEFORE the code; the negative controls are recorded in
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
    # the positive control by platform (signing host design v7, H-12g): macOS keeps osxkeychain; on Linux no
    # credential helper is allowed (E3-Lb), so the positive control is the user name alone
    c = Case(t, "e3-ok")
    darwin = os.uname().sysname == "Darwin"
    open(os.path.join(c.home, ".gitconfig"), "w").write(
        "[user]\n\tname = signer\n" + ("[credential]\n\thelper = osxkeychain\n" if darwin else ""))
    r = c.go()
    want("B-E3", "$HOME/.gitconfig with a user name%s -> signs" % (" and credential.helper osxkeychain" if darwin else ""),
         r, 0)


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



# ---- #405 B signing host (design v7): wrapper rows of the signing-host table (private records repository).
# Written BEFORE the code; negative control on d74f3e62 in tests/405/rs-wrapper-405.pre-host-d74f3e62.txt.
#
# Contract fixed here (in addition to the one at the top):
#   modes     audit (as today, then Python runs `release_sign.py --audit-host` with -I -B -X pycache_prefix=… under
#             env -i and prints "host: clean|refuse <codes>|unknown <why>" and "bootloader: running <date>; latest
#             in rpi-eeprom <date> (apt lists <date>)[; update available]" after "audit ok", rc unchanged);
#             k-setup --batman <clone> --out <existing dir> [--drill]; k-setup --check --expect <64 hex> <dir>;
#             k-setup --show <dir>; host-record --records <clone> (stdin: the EEPROM sha256, then the word record).
#   git env   Python and its children get GIT_SSH_COMMAND = "/usr/bin/ssh -F /dev/null -o IdentitiesOnly=yes -o
#             IdentityFile=$HOME/.ssh/batman-p -o UserKnownHostsFile=<tool>/scripts/github-known-hosts -o
#             GlobalKnownHostsFile=/dev/null -o StrictHostKeyChecking=yes -o BatchMode=yes" (built by the wrapper,
#             the caller's value dropped) and GIT_TERMINAL_PROMPT=0.
#   E3 Linux  no credential.helper of any kind, no url.*.insteadof / pushinsteadof in $HOME/.gitconfig, no
#             $HOME/.config/git/config; Darwin keeps osxkeychain. E1 also audits $HOME/.ssh (0700, own) and
#             $HOME/.config/gh.
#   seams     RELEASE_SIGN_CARD joins E4 (only --signer test); k-setup refuses RELEASE_SIGN_CARD and any variable
#             whose name contains _CA (rc 2).
#   host-record facts come from release_sign.main(["host-record", …], host=…) in tests (tests/405/rs-inproc.py).
#
# Scope of this release (option C, owner 2026-12-26): no signing host. audit runs no host check (no host:,
# bootloader: lines), the wrapper builds no deploy-key GIT_SSH_COMMAND, there is no host-record. k-setup without
# --drill stops where the host check would be: "REFUSE R12: … (#115)"; with --drill it goes on to the card, whose
# refusals read "REFUSE K: <ksetup code> …". Deferred rows: DEFERRED before main().

def plant_py(c):
    """the store's venv python replaced by a recorder: it writes its argv and environment, then runs the real one"""
    v = venv_copy(c)
    log = os.path.join(c.t, "py-env.txt")
    py = os.path.join(v, "bin", "python")
    os.remove(py)
    open(py, "w").write("#!/bin/sh\n{ printf 'ARGV'; for a; do printf ' %%s' \"$a\"; done; echo; env; } >> %s\n"
                        "exec %s \"$@\"\n" % (log, rsb.PY))
    os.chmod(py, 0o755)
    return log


def py_env(log):
    """the last Python start's argv and environment"""
    if not os.path.exists(log):
        return None, {}
    argv, env = None, {}
    for line in open(log).read().splitlines():
        if line.startswith("ARGV"):
            argv, env = line[5:].split(" "), {}
        elif "=" in line:
            k, _, v = line.partition("=")
            env[k] = v
    return argv, env


def wrap(c, *a, env=None, inp=None):
    e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
    e.update(env or {})
    p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), *a, env=e, inp=inp)
    return p.returncode, p.stdout + p.stderr


def expected_ssh(c):
    return ("/usr/bin/ssh -F /dev/null -o IdentitiesOnly=yes -o IdentityFile=%s/.ssh/batman-p -o UserKnownHostsFile=%s"
            "/scripts/github-known-hosts -o GlobalKnownHostsFile=/dev/null -o StrictHostKeyChecking=yes -o BatchMode=yes"
            % (c.home, c.tool))


@rsb.rows("H-10a")
def _host_audit(t):
    c = Case(t, "ha2")
    log = plant_py(c)
    open(os.path.join(c.home, ".gitconfig"), "w").write("[core]\n\thooksPath = /tmp/h\n")
    r = wrap(c, "audit")
    rec("H-10a", "audit: E3 refuses -> Python never started", r[0] == 1 and "REFUSE E3" in r[1] and
        py_env(log)[0] is None)


def _deferred_host_audit(t):
    """H-10b, H-10c, H-10e and the audit part of ORD-6 (the host lines of audit; deferred to #115)"""
    c = Case(t, "ha")
    log = plant_py(c)
    r = wrap(c, "audit", "--records", c.x["records"])
    argv, env = py_env(log)
    out = r[1]
    lines = out.splitlines()
    ai = next((i for i, l in enumerate(lines) if "audit ok" in l), None)
    hi = next((i for i, l in enumerate(lines) if l.startswith("host: ")), None)
    bi = next((i for i, l in enumerate(lines) if l.startswith("bootloader: ")), None)
    rec("H-10b", "audit passes -> Python runs; 'host:' and 'bootloader:' lines after 'audit ok'; rc 0",
        r[0] == 0 and argv is not None and None not in (ai, hi, bi) and ai < hi and ai < bi, out.strip()[-300:])
    rec("H-10c", "on a machine that is not the signing host: 'host: refuse …', rc still 0",
        r[0] == 0 and hi is not None and lines[hi].startswith("host: refuse"), out.strip()[-200:])
    rec("H-10e", "audit's Python: -I, -B, -X pycache_prefix=…, --audit-host, under env -i (no caller variables)",
        argv is not None and "-I" in argv and "-B" in argv and any(a.startswith("pycache_prefix=") for a in argv)
        and "--audit-host" in argv and "RS_CALLER_MARK" not in env, "argv %s" % argv)
    rec("ORD-6", "audit's Python ran and never asked gh for a token", argv is not None and "auth token" not in (open(c.ghlog).read() if os.path.exists(c.ghlog)
                                                                       else ""))
    c = Case(t, "ha2")
    log = plant_py(c)
    open(os.path.join(c.home, ".gitconfig"), "w").write("[core]\n\thooksPath = /tmp/h\n")
    r = wrap(c, "audit")
    rec("H-10a", "audit: E3 refuses -> Python never started", r[0] == 1 and "REFUSE E3" in r[1] and
        py_env(log)[0] is None)


def _deferred_host_audit_update(t):
    """H-10d (deferred to #115)"""
    c = Case(t, "hb")
    f = rsb.host_ok(c, eeprom_latest="2026-01-15", apt_lists_date="2026-12-20")
    f["hostfacts"]["version"] = "2025/11/05 10:00:00\nversion abcdef0 (release)\ntimestamp 1762336800\n"
    rc, out, info = rsb.inproc(c, kwargs=("host",), host=f, argv=["--audit-host"])
    rec("H-10d", "a newer bootloader in rpi-eeprom -> 'bootloader: running 2025-11-05; latest in rpi-eeprom 2026-01-15 "
        "(apt lists 2026-12-20); update available'", "update available" in out and "2026-12-20" in out
        and "2026-01-15" in out, out.strip()[-300:])


@rsb.rows("URL-1f")
def _host_git_prompt(t):
    c = Case(t, "hg")
    log = plant_py(c)
    c.go(env={"GIT_TERMINAL_PROMPT": "1"})
    argv, env = py_env(log)
    rec("URL-1f", "GIT_TERMINAL_PROMPT=0 reaches Python (the caller's 1 dropped)", env.get("GIT_TERMINAL_PROMPT") == "0",
        "got %r" % env.get("GIT_TERMINAL_PROMPT"))


def _deferred_host_git_env(t):
    """DK-1a, DK-1b, DK-1c (the pinned deploy key; deferred to #115)"""
    c = Case(t, "hg")
    log = plant_py(c)
    r = c.go(env={"GIT_SSH_COMMAND": "ssh -o ProxyCommand=evil", "GIT_TERMINAL_PROMPT": "1"})
    argv, env = py_env(log)
    rec("DK-1a", "Python gets the wrapper's GIT_SSH_COMMAND, exactly the design's string",
        env.get("GIT_SSH_COMMAND") == expected_ssh(c), "got %r" % env.get("GIT_SSH_COMMAND"))
    rec("DK-1b", "the caller's GIT_SSH_COMMAND is dropped (replaced by the wrapper's)",
        argv is not None and env.get("GIT_SSH_COMMAND", "").startswith("/usr/bin/ssh ")
        and "ProxyCommand=evil" not in env["GIT_SSH_COMMAND"])
    rec("URL-1f", "GIT_TERMINAL_PROMPT=0 reaches Python (the caller's 1 dropped)", env.get("GIT_TERMINAL_PROMPT") == "0",
        "got %r" % env.get("GIT_TERMINAL_PROMPT"))
    mark = os.path.join(c.t, "fake-ssh-ran")
    fake = os.path.join(c.store, "bin", "ssh")
    open(fake, "w").write("#!/bin/sh\ntouch %s\nexit 1\n" % mark)
    os.chmod(fake, 0o755)
    if env.get("GIT_SSH_COMMAND"):
        e = {"HOME": c.home, "PATH": os.path.join(c.store, "bin") + ":/usr/bin:/bin", "GIT_TERMINAL_PROMPT": "0",
             "GIT_SSH_COMMAND": env["GIT_SSH_COMMAND"], "GIT_CONFIG_NOSYSTEM": "1"}
        subprocess.run(["timeout", "20", "git", "ls-remote", "git@github.invalid:owner/records.git"], env=e,
                       capture_output=True, start_new_session=True)
    rec("DK-1c", "git with that GIT_SSH_COMMAND never runs a ssh found on PATH ($base/bin/ssh)",
        bool(env.get("GIT_SSH_COMMAND")) and not os.path.exists(mark))


@rsb.rows("E3-La", "E3-Lb", "E3-Lc", "E3-Ld", "E3-Le", "E3-Lf", "E3-Lg", "H-12g")
def _host_e3(t):
    c = Case(t, "e3l-ok")
    open(os.path.join(c.home, ".gitconfig"), "w").write("[user]\n\tname = signer\n")
    r = c.go()
    want("E3-La", "Linux: $HOME/.gitconfig with only a user name -> signs", r, 0)
    want("H-12g", "B-E3's positive control on Linux is the user name only -> signs", r, 0)
    for row, name, body in (
            ("E3-Lb", "credential.helper store", "[credential]\n\thelper = store\n"),
            ("E3-Lb", "credential.helper !gh auth git-credential", "[credential]\n\thelper = !gh auth git-credential\n"),
            ("E3-Lb", "credential.helper osxkeychain (on Linux)", "[credential]\n\thelper = osxkeychain\n"),
            ("E3-Lb", "credential.<url>.helper", "[credential \"https://github.com\"]\n\thelper = store\n"),
            ("E3-Lc", "url.*.insteadOf", "[url \"git@github.com:\"]\n\tinsteadOf = https://github.com/\n"),
            ("E3-Lc", "url.*.pushInsteadOf", "[url \"/tmp/r.git\"]\n\tpushInsteadOf = git@github.com:\n"),
            ("E3-Ld", "core.sshCommand", "[core]\n\tsshCommand = ssh -i /tmp/k\n")):
        c = Case(t, "e3l-%d" % len(results))
        open(os.path.join(c.home, ".gitconfig"), "w").write(body)
        r = c.go()
        want(row, "Linux: $HOME/.gitconfig sets %s -> REFUSE E3" % name, r, 1, "E3", extra_ok=c.manifest() is None)
    c = Case(t, "e3l-xdg")
    os.makedirs(os.path.join(c.home, ".config", "git"))
    open(os.path.join(c.home, ".config", "git", "config"), "w").write("")
    want("E3-Le", "Linux: $HOME/.config/git/config exists (even empty) -> REFUSE E3", c.go(), 1, "E3")
    for name, path, mode in (("$HOME/.ssh 0755", ".ssh", 0o755), ("$HOME/.config/gh world-writable", ".config/gh", 0o777)):
        c = Case(t, "e3l-e1-%d" % len(results))
        d = os.path.join(c.home, path)
        os.makedirs(d)
        os.chmod(d, mode)
        want("E3-Lf", "%s -> REFUSE E1" % name, c.go(), 1, "E1")
    c = Case(t, "e3l-dar")
    fb = os.path.join(c.t, "fakebin")
    os.makedirs(fb)
    open(os.path.join(fb, "uname"), "w").write("#!/bin/sh\necho Darwin\n")
    os.chmod(os.path.join(fb, "uname"), 0o755)
    open(os.path.join(c.home, ".gitconfig"), "w").write("[credential]\n\thelper = osxkeychain\n")
    e = {"HOME": c.home, "PATH": fb + os.pathsep + os.path.join(c.store, "bin") + os.pathsep + os.environ["PATH"]}
    p = run("sh", os.path.join(c.tool, "scripts", "release-sign.sh"), "audit", env=e)
    rec("E3-Lg", "Darwin: credential.helper osxkeychain still passes E3 (audit ok)", p.returncode == 0 and
        "audit ok" in p.stdout + p.stderr, (p.stdout + p.stderr).strip()[-200:])


@rsb.rows("PV-13a", "KS-10", "H-12b")
def _host_seams(t):
    c = rsb.drill_case(t, "hs")
    log = plant_py(c)
    r = c.go(signer="piv", extra=["--drill"], env={"RELEASE_SIGN_CARD": os.path.join(c.t, "x.json")})
    want("PV-13a", "--signer piv with RELEASE_SIGN_CARD -> NOTHING naming it, Python never started", r, 2, "NOTHING",
         extra_ok="RELEASE_SIGN_CARD" in r[1] and py_env(log)[0] is None)
    open(log, "w").close()
    r = c.go(signer="piv", extra=["--drill"], env={"RELEASE_SIGN_FAIL_AT": "after-intent"})
    want("H-12b", "B-E4 still: a seam with piv -> NOTHING before Python (so no reader can be opened)", r, 2, "NOTHING",
         extra_ok=py_env(log)[0] is None)
    out = os.path.join(c.t, "kout")
    os.makedirs(out)
    for v in ("RELEASE_SIGN_CARD", "RELEASE_SIGN_CA_BUNDLE", "MY_CA_DIR"):
        open(log, "w").close()
        r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out, env={v: "/tmp/x"})
        want("KS-10", "k-setup with %s set -> rc 2 naming it, Python never started" % v, r, 2, "NOTHING",
             extra_ok=v in r[1] and py_env(log)[0] is None)


@rsb.rows("KS-6c", "KS-6d", "KS-11a", "KS-12", "CK-1a", "ORD-6", "C-1", "C-2")
def _host_ksetup(t):
    c = Case(t, "hk")
    log = plant_py(c)
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", os.path.join(c.t, "missing"))
    rec("KS-6c", "k-setup --out a directory that does not exist -> refused before Python", r[0] != 0 and
        "--out" in r[1] and py_env(log)[0] is None, r[1].strip()[-160:])
    par = os.path.join(c.t, "par")
    os.makedirs(os.path.join(par, "out"))
    os.chmod(par, 0o777)
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", os.path.join(par, "out"))
    want("KS-6c", "k-setup --out whose parent is world-writable -> REFUSE E1", r, 1, "E1")
    out = os.path.join(c.t, "out-ok")
    os.makedirs(out)
    drill = os.path.join(c.home, ".batman-release-drill")
    os.makedirs(drill, exist_ok=True)
    os.chmod(drill, 0o777)
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out)
    want("KS-6c", "k-setup: the other (drill) store world-writable -> REFUSE E1", r, 1, "E1")
    os.chmod(drill, 0o700)
    # tool pin (step 0) is checked before H, so it is visible on a machine that is not the signing host
    open(os.path.join(c.x["bm"], "untracked-file"), "w").write("x\n")
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out)
    want("KS-11a", "k-setup: the --batman clone is not clean -> REFUSE R0", r, 1, "R0")
    os.remove(os.path.join(c.x["bm"], "untracked-file"))
    open(os.path.join(c.tool, "scripts", "lib", "release_sign.py"), "a").write("\n# local\n")
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out)
    want("KS-11a", "k-setup: the running tool differs from the clone's HEAD -> REFUSE R0", r, 1, "R0")
    c = Case(t, "hk2")
    out = os.path.join(c.t, "out")
    os.makedirs(out)
    r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out)
    rec("KS-11a", "k-setup with a clean pinned clone passes the pin; without --drill it then stops (REFUSE R12, #115)",
        r[0] == 1 and "REFUSE R12:" in r[1] and "#115" in r[1] and "REFUSE H:" not in r[1], r[1].strip()[-160:])
    rec("C-1", "k-setup without --drill -> REFUSE R12 naming the signing host (#115); no PIN asked, no reader listed",
        r[0] == 1 and "REFUSE R12:" in r[1] and "PIN" not in r[1] and "pcsc" not in r[1].lower(), r[1].strip()[-160:])
    rd = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out, "--drill")
    rec("C-2", "k-setup --drill runs no host check: it reaches the card step (REFUSE K: pcsc-unavailable here)",
        rd[0] == 1 and "REFUSE H:" not in rd[1] and "REFUSE K: pcsc-unavailable" in rd[1], rd[1].strip()[-160:])
    rec("ORD-6", "k-setup never asks gh for a token",
        "auth token" not in (open(c.ghlog).read() if os.path.exists(c.ghlog) else ""))
    import fcntl
    for st in (".batman-release", ".batman-release-drill"):
        d = os.path.join(c.home, st)
        os.makedirs(d, mode=0o700, exist_ok=True)
        f = open(os.path.join(d, "lock"), "a")
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        try:
            r = wrap(c, "k-setup", "--batman", c.x["bm"], "--out", out)
        finally:
            f.close()
        want("KS-12", "k-setup while %s/lock is held -> NOTHING 'another signing is running'" % st, r, 2, "NOTHING",
             extra_ok="lock" in r[1])
    kdir = os.path.join(c.t, "k-setup-show")
    os.makedirs(kdir)
    import hashlib as _h
    from cryptography.hazmat.primitives.asymmetric import ec
    from cryptography.hazmat.primitives import serialization
    k = ec.derive_private_key(rsb.kscalar("release-key-K_test"), ec.SECP256R1())
    p65 = k.public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)
    open(os.path.join(kdir, "k.pub"), "w").write(p65.hex() + "\n")
    r = wrap(c, "k-setup", "--show", kdir)
    fpr = _h.sha256(p65).hexdigest()
    grouped = " ".join(fpr[i:i + 4] for i in range(0, 64, 4))
    rec("KS-6d", "k-setup --show prints the SHA-256 of k.pub's point in 16 groups of 4", grouped in r[1],
        r[1].strip()[-200:])
    r = wrap(c, "k-setup", "--check", kdir)
    want("CK-1a", "k-setup --check without --expect -> rc 2 naming --expect", r, 2, extra_ok="--expect" in r[1]
         and "the following arguments are required: --records" not in r[1])


def _deferred_host_record(t):
    """HR-1a..HR-1j and the host-record part of ORD-6 (deferred to #115)"""
    eh = "e" * 64

    def hr(c, f, stdin):
        return rsb.inproc(c, kwargs=("host",), host=f, argv=["host-record", "--records", c.x["records"]], stdin=stdin)

    def hj(c):
        p = os.path.join(c.store, "host.json")
        return json.load(open(p)) if os.path.exists(p) else None
    c = Case(t, "hr")
    f = rsb.host_ok(c)
    os.remove(os.path.join(c.store, "host.json"))           # host_ok wrote one; host-record starts without
    for n in ("vcgencmd", "sudo", "flashrom"):
        p = os.path.join(c.store, "bin", n)
        open(p, "w").write("#!/bin/sh\ntouch %s/%s-ran\nexit 1\n" % (c.t, n))
        os.chmod(p, 0o755)
    open(os.path.join(c.store, "host.json.tmp"), "w").write("{half")   # a leftover of an interrupted run
    rc, out, info = hr(c, f, "%s\nnope\n" % eh)
    rec("HR-1a", "an answer other than 'record' -> host.json not written", hj(c) is None, out.strip()[-160:])
    rc, out, info = hr(c, f, "%s\nrecord\n" % eh)
    h = hj(c)
    rec("HR-1d", "an empty store (no host.json) -> host-record runs and writes it", rc == 0 and h is not None,
        out.strip()[-200:])
    rec("HR-1a", "'record' -> host.json with the recorded facts", h is not None and h.get("eeprom_sha256") == eh
        and h.get("records_url") == rsb.URL and h.get("model") == f["model"], h)
    rec("HR-1i", "the OTP hash comes from the boot service's file, not from the owner; no vcgencmd, sudo, flashrom",
        h is not None and h.get("otp_sha256") == f["hostfacts"]["otp_sha256"]
        and not any(os.path.exists(os.path.join(c.t, n + "-ran")) for n in ("vcgencmd", "sudo", "flashrom")))
    rec("HR-1f", "a leftover temporary file is replaced; host.json is whole JSON",
        h is not None and not os.path.exists(os.path.join(c.store, "host.json.tmp")))
    rec("HR-1j", "it prints the model, the bootloader version, the whole config with BOOT_ORDER, the account, the URL",
        all(s in out for s in (f["model"], "BOOT_ORDER=0xf1", "signer", rsb.URL, "2025/11/05")), out.strip()[-300:])
    rec("ORD-6", "host-record never asks gh for a token",
        "auth token" not in (open(c.ghlog).read() if os.path.exists(c.ghlog) else ""))
    for bad in ("e" * 63, "E" * 64, "g" * 64, ""):
        c = Case(t, "hr-b%d" % len(results))
        f = rsb.host_ok(c)
        os.remove(os.path.join(c.store, "host.json"))
        rc, out, info = hr(c, f, "%s\nrecord\n" % bad)
        rec("HR-1b", "EEPROM hash %r (not 64 lower-case hex) -> refused, nothing written" % bad[:8],
            rc not in (0, None) and hj(c) is None, out.strip()[-120:])
    for row, name, change in (
            ("HR-1c", "records URL https://…", {"records_url": "https://github.com/owner/records.git",
                                               "records_pushurl": "https://github.com/owner/records.git"}),
            ("HR-1e", "KB-1 rule absent", {"kb1_rule": None}),
            ("HR-1e", "bootloader config with a [none] tail", "tail"),
            ("HR-1e", "bootloader config with NET_INSTALL_ENABLED=1", "netinst"),
            ("HR-1e", "a listening socket", "listen")):
        c = Case(t, "hr-e%d" % len(results))
        f = rsb.host_ok(c)
        os.remove(os.path.join(c.store, "host.json"))
        if change == "tail":
            f["hostfacts"]["config"] += "[none]\nBOOT_ORDER=0xf14\n"
        elif change == "netinst":
            f["hostfacts"]["config"] = f["hostfacts"]["config"].replace("NET_INSTALL_ENABLED=0", "NET_INSTALL_ENABLED=1")
        elif change == "listen":
            f["net"]["tcp"] += "  99: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000  0 0 1 1\n"
        else:
            f.update(change)
        rc, out, info = hr(c, f, "%s\nrecord\n" % eh)
        rec(row, "%s -> host-record refuses, nothing written" % name, rc not in (0, None) and hj(c) is None,
            out.strip()[-120:])
    c = Case(t, "hr-lock")
    f = rsb.host_ok(c)
    os.remove(os.path.join(c.store, "host.json"))
    import fcntl
    d = os.path.join(c.home, ".batman-release-drill")
    os.makedirs(d, mode=0o700, exist_ok=True)
    lf = open(os.path.join(d, "lock"), "a")
    fcntl.flock(lf, fcntl.LOCK_EX | fcntl.LOCK_NB)
    try:
        rc, out, info = hr(c, f, "%s\nrecord\n" % eh)
    finally:
        lf.close()
    rec("HR-1g", "the drill store's lock held -> host-record does nothing (NOTHING, lock)", rc == 2 and hj(c) is None
        and "lock" in out, out.strip()[-160:])
    c = Case(t, "hr-e1")
    d = os.path.join(c.home, ".batman-release-drill")
    os.makedirs(d, exist_ok=True)
    os.chmod(d, 0o777)
    r = wrap(c, "host-record", "--records", c.x["records"], inp="%s\nrecord\n" % eh)
    want("HR-1h", "host-record with the other store world-writable -> REFUSE E1", r, 1, "E1")


@rsb.rows("REV-5")
def _rev5(t):
    """review finding 5 on dc5fcc7e: Python takes no abbreviated option, so what the wrapper reads (exact names) is
    what Python reads: --dri is not --drill (the other store), --bat is not --batman, --ru is not --run"""
    c = rsb.drill_case(t, "rev5")
    drill = os.path.join(c.home, ".batman-release-drill")
    shutil.rmtree(drill, ignore_errors=True)
    r = c.go(signer="piv", extra=["--dri"])
    rec("REV-5", "release-sign.sh --signer piv --dri -> rc 2 'unrecognized arguments'; the drill store is never made",
        r[0] == 2 and "unrecognized arguments: --dri" in r[1] and not os.path.exists(drill),
        "rc %d drill store %s %s" % (r[0], os.path.exists(drill), r[1].strip()[-200:]))
    c = Case(t, "rev5b")
    out = os.path.join(c.t, "kout")
    os.makedirs(out)
    r = wrap(c, "k-setup", "--bat", c.x["bm"], "--out", out, "--drill")
    rec("REV-5", "k-setup --bat <clone> -> rc 2 'unrecognized arguments'", r[0] == 2 and
        "unrecognized arguments: --bat" in r[1], "rc %d %s" % (r[0], r[1].strip()[-200:]))
    r = wrap(c, "fetch", "--ru", "4242", "--to", os.path.join(c.t, "dl.noindex"))
    rec("REV-5", "fetch --ru <id> -> rc 2 (--run is required; --ru is not it)", r[0] == 2 and
        "--run" in r[1] and "auth token" not in (open(c.ghlog).read() if os.path.exists(c.ghlog) else ""),
        "rc %d %s" % (r[0], r[1].strip()[-200:]))


HOST_CASES = [_host_audit, _host_git_prompt, _host_e3, _host_seams, _host_ksetup, _rev5]

# Row C-3 (option C, owner 2026-12-26): deferred rows keep their cases but are not run; DEFERRED is printed, never
# counted as a pass. A deferred row with a result, or a declared row with neither, FAILs.
DEFERRED = {r: "deferred to the signing host (#115): %s" % fn for fn, rs in (
    ("_deferred_host_audit", ("H-10b", "H-10c", "H-10e")), ("_deferred_host_audit_update", ("H-10d",)),
    ("_deferred_host_git_env", ("DK-1a", "DK-1b", "DK-1c")),
    ("_deferred_host_record", ("HR-1a", "HR-1b", "HR-1c", "HR-1d", "HR-1e", "HR-1f", "HR-1g", "HR-1h", "HR-1i",
                               "HR-1j"))) for r in rs}
DECLARED = {"H-10a", "URL-1f", "E3-La", "E3-Lb", "E3-Lc", "E3-Ld", "E3-Le", "E3-Lf", "E3-Lg", "H-12g", "PV-13a",
            "KS-10", "H-12b", "KS-6c", "KS-6d", "KS-11a", "KS-12", "CK-1a", "ORD-6", "C-1", "C-2", "REV-5"} | set(DEFERRED)


def deferral_check(subset):
    got = {r[0] for r in results}
    stale = sorted(set(DEFERRED) & got)
    silent = sorted(r for r in DECLARED - set(DEFERRED) if r not in got)
    rec("C-3", "no deferred row produced a result (a stale deferral)", not stale, "rows %s" % stale)
    rec("C-3", "every declared row produced a result or is deferred", not silent or subset, "rows %s" % silent)


CASES = [_e1, _e2, _path_has_no_usr_local, _e3, _e4, _audit, _sealed] + HOST_CASES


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
    deferral_check(bool(pick))
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    for row, why in sorted(DEFERRED.items()):
        print("DEFERRED %s %s" % (row, why))
    print("rs-wrapper-405: %d pass, %d fail, %d run, %d deferred%s" % (len(results) - len(bad), len(bad), len(results),
                                                                     len(DEFERRED),
                                                         " (subset RW_CASES=%s)" % os.environ["RW_CASES"]
                                                         if os.environ.get("RW_CASES") else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
