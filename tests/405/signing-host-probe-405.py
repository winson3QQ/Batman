#!/usr/bin/env python3
"""tests/405/signing-host-probe-405.py (PR) — scripts/signing-host-probe.sh, the read-only probe of the signing
computer (#405 B group design §14, order 0; trace B-P1). Runs on Linux (WSL, CI); the macOS-only items (dscl, ACL,
xcode-select) are exercised on the signing computer itself.

Checks:
  P1  it changes nothing: HOME is the same before and after, and its temporary directory is gone
  P2  every section and the summary line are printed; rc agrees with the PROBLEM count
  P3  a gh that another account could change (its directory world-writable) is reported and NEVER run
  P4  a gh older than 2.63.1 is a PROBLEM (CVE-2024-54132)
  P5  the signing tool's audit runs from the probe (release-sign.sh audit) and a refusal is a PROBLEM
  P7  a signing venv python the audit accepts (group-writable by a group the writers file lists: python.org's
      framework is root:admin 775 on the signing computer, 2026-12-21) is run and is not a PROBLEM; the same file
      with the group not listed is still a PROBLEM and is never run
Zero checks run = FAIL.
"""
import glob
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
results = []


def rec(name, ok, why=""):
    results.append((name, bool(ok), why))


def snapshot(d):
    out = []
    for root, dirs, files in os.walk(d):
        for n in sorted(dirs + files):
            p = os.path.join(root, n)
            st = os.lstat(p)
            out.append((p, st.st_mode, st.st_size, st.st_mtime_ns))
    return sorted(out)


def tool_copy(t):
    """scripts/ copied with checkout modes (a Windows drive shows 0777 in WSL; the audit would rightly refuse it)"""
    d = os.path.join(t, "bm", "scripts")
    os.makedirs(os.path.join(d, "lib"))
    for n in ("signing-host-probe.sh", "release-sign.sh", "release-sign.params"):
        shutil.copy(os.path.join(BM, "scripts", n), d)
    for f in glob.glob(os.path.join(BM, "scripts", "lib", "*.py")):
        shutil.copy(f, os.path.join(d, "lib"))
    for root, dirs, files in os.walk(os.path.join(t, "bm")):
        for n in dirs + files:
            q = os.path.join(root, n)
            os.chmod(q, os.stat(q).st_mode & ~0o022)
    os.chmod(t, 0o755)
    return d


def probe(t, scripts, home, path_extra=None, args=()):
    env = {"HOME": home, "PATH": (path_extra + os.pathsep if path_extra else "") + "/usr/bin:/bin:/usr/sbin:/sbin",
           "TMPDIR": os.path.join(t, "tmp")}
    os.makedirs(env["TMPDIR"], exist_ok=True)
    p = subprocess.run(["sh", os.path.join(scripts, "signing-host-probe.sh"), *args], env=env, capture_output=True,
                       text=True, timeout=300)
    return p.returncode, p.stdout + p.stderr


def fake_gh(d, version, mark):
    os.makedirs(d, exist_ok=True)
    p = os.path.join(d, "gh")
    open(p, "w").write("#!/bin/sh\necho ran >> %s\n[ \"$1\" = --version ] && echo 'gh version %s (2026-11-27)'\n"
                       "exit 0\n" % (mark, version))
    os.chmod(p, 0o755)


def pb1(t, scripts):
    """#405 B signing host (design v7, row PB-1 of the signing-host table, private records repository). Written
    BEFORE the change; negative control on d74f3e62: signing-host-probe-405.pre-host-d74f3e62.txt.
    Contract: on Linux the probe has a section "== signing host (Linux)" with the items model, uid range, polkit,
    wireless, swap, cloud-init, bootloader; it prints the audit's "host:" line; the YubiKey section touches the key
    (runs yubico-piv-tool or ykman) only when that line is "host: clean", else it prints
    "YubiKey: not touched (host: …)"; macOS-only items print "n/a" on Linux."""
    home = os.path.join(t, "home-pb1")
    os.makedirs(home)
    os.chmod(home, 0o755)
    fk = os.path.join(t, "pb1-bin")
    os.makedirs(fk)
    mark = os.path.join(t, "pb1-key-touched")
    for n in ("yubico-piv-tool", "ykman"):
        p = os.path.join(fk, n)
        open(p, "w").write("#!/bin/sh\necho %s >> %s\nexit 0\n" % (n, mark))
        os.chmod(p, 0o755)
    rc, out = probe(t, scripts, home, path_extra=fk)
    sec = out.split("== signing host (Linux)", 1)[1].split("\n== ", 1)[0] if "== signing host (Linux)" in out else ""
    items = ["model", "uid range", "polkit", "wireless", "swap", "cloud-init", "bootloader"]
    miss = [i for i in items if ("  %s:" % i) not in sec]
    rec("PB-1 Linux: the signing-host section with model, uid range, polkit, wireless, swap, cloud-init, bootloader",
        sec != "" and not miss, "missing %s" % (miss if sec else "the section"))
    hl = [l for l in out.splitlines() if "host: " in l and ("refuse" in l or "clean" in l or "unknown" in l)]
    rec("PB-1 the audit's host: line is shown (not the signing host here: refuse)", any("host: refuse" in l for l in hl),
        hl[:2])
    rec("PB-1 the YubiKey is not touched while host is not clean (no yubico-piv-tool, no ykman ran)",
        not os.path.exists(mark) and "YubiKey: not touched (host:" in out,
        open(mark).read() if os.path.exists(mark) else [l for l in out.splitlines() if "YubiKey" in l][:2])
    rec("PB-1 macOS-only items say n/a on Linux", "n/a" in out, "no n/a in the output")
    rec("PB-1 P5's marker is still found next to the new lines", "rc 0: release-sign: audit ok" in out,
        [l for l in out.splitlines() if "audit" in l][:2])


def main():
    t = tempfile.mkdtemp(prefix="probe-405.")
    try:
        scripts = tool_copy(t)
        home = os.path.join(t, "home")
        os.makedirs(home)
        os.chmod(home, 0o755)
        # P1, P2 on a plain setup
        before = snapshot(home)
        rc, out = probe(t, scripts, home)
        after = snapshot(home)
        left = os.listdir(os.path.join(t, "tmp"))
        rec("P1 HOME unchanged and the temporary directory removed", before == after and left == [],
            "home changed: %s" % sorted({x[0] for x in set(before) ^ set(after)})[:5] if before != after
            else "left %s" % left)
        sections = ["== system", "== account", "== python", "== tools", "== what the firmware gates",
                    "== YubiKey", "== the signing tool's own audit", "== to check by hand", "== summary:"]
        miss = [s for s in sections if s not in out]
        n = out.count("\nPROBLEM ")
        rec("P2 every section and the summary printed; rc agrees with the PROBLEM count", not miss and
            ("== summary: %d PROBLEM" % n) in out and (rc == 0) == (n == 0), "missing %s rc %d n %d" % (miss, rc, n))
        rec("P5 the audit ran from the probe and passed on a clean setup", "release-sign.sh audit" in out
            and "rc 0: release-sign: audit ok" in out, [l for l in out.splitlines() if "audit" in l][:2])
        # P3 a gh in a world-writable directory: reported, never run
        bad = os.path.join(t, "wbin")
        mark = os.path.join(t, "gh-ran")
        fake_gh(bad, "2.108.0", mark)
        os.chmod(bad, 0o777)
        rc, out = probe(t, scripts, home, path_extra=bad)
        rec("P3 a gh another account could change is a PROBLEM and is never run",
            "PROBLEM gh (" in out and "writable by others" in out and not os.path.exists(mark),
            "ran" if os.path.exists(mark) else [l for l in out.splitlines() if "gh" in l][:3])
        # P4 an old gh in a safe directory
        old = os.path.join(t, "obin")
        fake_gh(old, "2.60.0", os.path.join(t, "old-ran"))
        os.chmod(old, 0o755)
        rc, out = probe(t, scripts, home, path_extra=old)
        rec("P4 gh 2.60.0 is a PROBLEM (older than 2.63.1)", "PROBLEM gh 2.60.0 is older than 2.63.1" in out and rc == 1,
            [l for l in out.splitlines() if "gh" in l][:3])
        # P6 a gh that writes $HOME/.local/state/gh/device-id unless telemetry is off (gh 2.108 does: CI 2026-12-20,
        # P1 "home changed" on the runner's /usr/bin/gh; WSL's gh was not on the probe's PATH) -> HOME still unchanged
        tel = os.path.join(t, "tbin")
        os.makedirs(tel)
        open(os.path.join(tel, "gh"), "w").write(
            "#!/bin/sh\ncase \"${GH_TELEMETRY:-}\" in 0|false) ;; *) mkdir -p \"$HOME/.local/state/gh\" && "
            "echo id > \"$HOME/.local/state/gh/device-id\" ;; esac\n"
            "[ \"$1\" = --version ] && echo 'gh version 2.108.0 (2026-12-16)'\nexit 0\n")
        os.chmod(os.path.join(tel, "gh"), 0o755)
        os.chmod(tel, 0o755)
        before = snapshot(home)
        rc, out = probe(t, scripts, home, path_extra=tel)
        after = snapshot(home)
        rec("P6 a gh that writes HOME unless GH_TELEMETRY=0 leaves HOME unchanged (the probe turns telemetry off)",
            before == after and "2.108.0" in out,
            "home changed: %s" % sorted({x[0] for x in set(before) ^ set(after)})[:5] if before != after
            else [l for l in out.splitlines() if "gh" in l][:3])
        # P7 the probe follows the audit's writers rule for the signing venv's python (not a stricter rule of its own)
        h7 = os.path.join(t, "home7")
        os.makedirs(h7)
        os.chmod(h7, 0o755)
        st = os.path.join(h7, ".batman-release")
        venv = os.path.join(st, "venv")
        subprocess.run([sys.executable, "-m", "venv", "--copies", "--without-pip", venv], check=True)
        for root, dirs, files in os.walk(st):
            for n in dirs + files:
                q = os.path.join(root, n)
                if not os.path.islink(q):
                    os.chmod(q, os.stat(q).st_mode & ~0o022)
        os.chmod(st, 0o700)
        vpy = os.path.join(venv, "bin", "python")
        vpy = os.path.realpath(vpy)
        os.chmod(vpy, os.stat(vpy).st_mode | 0o020)
        import grp
        gname = grp.getgrgid(os.getgid()).gr_name
        members = ",".join(sorted(grp.getgrgid(os.getgid()).gr_mem))
        wf = os.path.join(st, "writers")
        open(wf, "w").write("group %s %s\n" % (gname, members))
        os.chmod(wf, 0o600)
        rc, out = probe(t, scripts, h7)
        vline = [l for l in out.splitlines() if l.strip().startswith(os.path.join(st, "venv", "bin", "python"))]
        rec("P7 a group-writable venv python the audit accepts (writers lists the group) is run, not a PROBLEM",
            "rc 0: release-sign: audit ok" in out and "PROBLEM the signing venv's python" not in out
            and any("Python 3" in l for l in vline), vline[:2] + [l for l in out.splitlines() if "audit" in l][:2])
        os.remove(wf)
        rc, out = probe(t, scripts, h7)
        vline = [l for l in out.splitlines() if l.strip().startswith(os.path.join(st, "venv", "bin", "python"))]
        rec("P7 the same python with the group not in writers is a PROBLEM and is not run",
            "PROBLEM the signing venv's python" in out and not any("Python 3" in l for l in vline)
            and "REFUSE E1" in out, vline[:2])
        # P5 negative: a world-writable store makes the audit refuse, and the probe says so
        os.makedirs(os.path.join(home, ".batman-release", "bin"))
        os.chmod(os.path.join(home, ".batman-release"), 0o700)
        os.chmod(os.path.join(home, ".batman-release", "bin"), 0o777)
        rc, out = probe(t, scripts, home)
        rec("P5 the audit's refusal is a PROBLEM", "PROBLEM the signing tool's audit refuses this setup" in out
            and "REFUSE E1" in out and rc == 1, [l for l in out.splitlines() if "audit" in l][:2])
        # PB-1 is deferred in this release (option C, owner 2026-12-26: no signing host; #115): pb1() is kept,
        # not run, and printed as DEFERRED (not a pass)
    finally:
        for root, dirs, files in os.walk(t):
            for d in dirs:
                try:
                    os.chmod(os.path.join(root, d), 0o700)
                except OSError:
                    pass
        shutil.rmtree(t, ignore_errors=True)
    bad = [r for r in results if not r[1]]
    for name, ok, why in results:
        print("%s %s%s" % ("PASS" if ok else "FAIL", name, "" if ok else " -> %s" % (why,)))
    print("DEFERRED PB-1 the probe's signing-host section (no signing host in this release; #115): pb1()")
    print("signing-host-probe-405: %d pass, %d fail, 1 deferred" % (len(results) - len(bad), len(bad)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
