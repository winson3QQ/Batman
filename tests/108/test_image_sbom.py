#!/usr/bin/env python3
"""#108 generator tests (trace table section 2, rows G-*; design v9 section 3.1 and 3.3).

Black-box: every case builds a real squashfs (mksquashfs) and a real FAT boot.img (mkfs.vfat + mtools) from the
fixture spec below, runs the generator as CI and build-board.sh will (`python3 image_sbom.py --rootfs R --bootimg B
--batman-commit C [--go-list F]`) and checks rc, stdout and stderr. A few cases put a stand-in `unsquashfs` first on
PATH to produce what mksquashfs cannot (an old version, crafted listings, a slow extraction to interrupt).

Readings this test fixes (the design leaves them open; the implementation follows the test):
  - every message of the generator on stderr starts with "image_sbom: " (so rc 2 from a missing script or from
    argparse is never taken for the generator's own environment error) and no case prints a Python traceback;
  - the Linux kernel component is named "linux" with the version from kernel8.img ("6.6.138"); the GPU firmware
    component is "raspberrypi-firmware" with the 40-hex VC_BUILD_ID_VERSION; the Go standard library is "stdlib"
    with the toolchain version ("go1.26.4"); a Go module is its module path with its version and a
    pkg:golang purl; an opkg package is its name and Version, with "cpe" when its control has CPE-ID;
  - stdout is json.dumps(sort_keys=True, separators=(",", ":"), ensure_ascii=True) plus one newline.

Usage: python3 tests/108/test_image_sbom.py [path/to/image_sbom.py]   (Linux; needs mksquashfs/unsquashfs >= 4.6,
mkfs.vfat, mtools). Prints one line per case and "108-GEN cases=N fails=M"; exit 1 when any case fails or when the
generator is missing (a run that finds nothing to check fails).
"""
import hashlib
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
GEN = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.join(REPO, "scripts", "lib", "image_sbom.py")
FIXAPP = os.path.join(HERE, "fixture", "fixapp")
COMMIT = "0123456789abcdef0123456789abcdef01234567"
GPU_ID = "cd866525580337c0aee4b25880e1f5f9f674fb24"
VERSION = "2.0.3-wsl.1+0123456.fwabcdef0"

STAMP = {
    "BATMAN_VERSION": VERSION, "BATMAN_BOARD": "ekh-bcm2711", "BATMAN_CHANNEL": "wsl",
    "BATMAN_BUILD_DATE": "2026-12-14", "BATMAN_BASE": "OpenMANET-1.8.0-r28739-d9340319c6",
    "BATMAN_FEED_COMMIT": "0123456", "BATMAN_FW_COMMIT": "abcdef0", "BATMAN_FW_FEED_PIN": "0123456",
    "BATMAN_DIRTY": "0",
}

# package -> (version, depends, extra control lines, {path: content or ("link", target) or ("elf",)})
PACKAGES = {
    "libc": ("1.2.5-r4", "", "", {"lib/libc.so": b"libc\n"}),
    "busybox": ("1.36.1-r2", "libc", "", {"bin/busybox": b"busybox\n", "bin/[": ("link", "busybox")}),
    "dropbear": ("2024.86-r2", "libc", "CPE-ID: cpe:/a:dropbear_ssh_project:dropbear_ssh\nLicense: MIT\n", {
        "usr/sbin/dropbear": b"dropbear\n", "etc/init.d/dropbear": b"#!/bin/sh\n",
        "usr/share/doc/dropbear/a b.txt": b"space in name\n",
        "etc/dropbear/dropbear_ed25519_host_key": b"-----BEGIN OPENSSH PRIVATE KEY-----\nFAKE\n",
        "usr/bin/ssh": ("link", "../sbin/dropbear")}),
    "kernel": ("6.6.138~b2e7605f31d5d04e99c3a2dcf4ee554e-r1", "libc", "", {
        "lib/modules/6.6.138/modules.builtin": b"kernel/fs/ext4.ko\n"}),
    "fixapp": ("1.0-r1", "libc", "", {"usr/bin/fixapp": ("elf",)}),
}
ALLOWED = {"etc/batman-patch-witness": b"13:1ddc6ada5b18b0c9\n", "usr/lib/opkg/lists/base": b"Package: x\n",
           # written by firmware scripts/stamp-batman-build.sh, owned by no package (seen in a real 2.0.2 image)
           "usr/share/batman/release-root.pub": b"04" + b"ab" * 64 + b"\n", "usr/share/batman/release-min-serial": b"1\n",
           "usr/share/batman/lab-authorized-keys": b"ssh-ed25519 AAAAfixture lab\n"}

GO_LIST = ("usr/bin/fixapp: go1.26.4\n\tpath\texample.com/fixapp\n\tmod\texample.com/fixapp\t(devel)\t\n"
           "\tdep\texample.com/fixdep\tv0.1.0\n\t=>\t./fixdep\t(devel)\t\n\tbuild\t-buildmode=exe\n"
           "\tbuild\t-compiler=gc\n\tbuild\tCGO_ENABLED=0\n\tbuild\tGOARCH=arm64\n\tbuild\tGOOS=linux\n")

BOOT = {
    "start4.elf": b"\x7fELF" + b"\0" * 64 + b"VC_BUILD_ID_VARIANT: start\0VC_BUILD_ID_VERSION: " + GPU_ID.encode() + b" (clean)\0",
    "start4x.elf": b"\x7fELF" + b"\0" * 64 + b"VC_BUILD_ID_VARIANT: start_x\0VC_BUILD_ID_VERSION: " + GPU_ID.encode() + b" (clean)\0",
    "start4cd.elf": b"\x7fELF" + b"\0" * 64 + b"VC_BUILD_ID_VARIANT: start_cd\0VC_BUILD_ID_VERSION: " + GPU_ID.encode() + b" (clean)\0",
    "fixup4.dat": b"fixup\n",
    "kernel8.img": b"\0" * 64 + b"Linux version 6.6.138 (runner@x) (aarch64-openwrt-linux-musl-gcc 13.3.0) #0 SMP\0",
    "bcm2711-rpi-4-b.dtb": b"\xd0\x0d\xfe\xed dtb\n",
    "config.txt": b"[pi4]\narm_64bit=1\n",
    "cmdline-a.txt": b"root=/dev/mmcblk0p2\n",
    # as the firmware's boot.img carries them (mdir -b of 2.0.2-wsl.33, 2026-12-26): FAT names, lower case
    "copying.linux": b"GPL\n",
    "licence.broadcom": b"licence\n",
    "overlays/README": b"overlays\n",
    "overlays/disable-bt.dtbo": b"\xd0\x0d\xfe\xed dtbo\n",
}

RESULTS = []
GOOD = []  # the base fixture gave rc 0 in this run: a refusal counts only then (as in tests/405)


def say(ok, name, why=""):
    RESULTS.append(ok)
    print(("ok   " if ok else "FAIL ") + name + ("" if ok else " :: " + why), flush=True)


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


class Fixture:
    """A mutable copy of the spec; build() writes rootfs.sqfs and boot.img into a fresh directory."""

    def __init__(self):
        self.packages = {k: (v[0], v[1], v[2], dict(v[3])) for k, v in PACKAGES.items()}
        self.allowed = dict(ALLOWED)
        self.stamp = dict(STAMP)
        self.boot = dict(BOOT)
        self.extra_files = {}       # regular files owned by no package
        self.status_override = None  # text for usr/lib/opkg/status
        self.control_override = {}   # pkg -> full control text
        self.drop_control = set()
        self.fixapp_bytes = None
        self.pseudo = ["dev/console c 600 0 0 5 1"]

    def build(self, root):
        r = os.path.join(root, "rfs")
        os.makedirs(r)

        def put(rel, content):
            p = os.path.join(r, rel)
            os.makedirs(os.path.dirname(p), exist_ok=True)
            if isinstance(content, tuple) and content[0] == "link":
                os.symlink(content[1], p)
            elif isinstance(content, tuple) and content[0] == "elf":
                with open(p, "wb") as f:
                    f.write(self.fixapp_bytes if self.fixapp_bytes is not None else open(FIXAPP, "rb").read())
                os.chmod(p, 0o755)
            else:
                with open(p, "wb") as f:
                    f.write(content)

        status = []
        for name, (ver, dep, extra, files) in sorted(self.packages.items()):
            for rel, c in files.items():
                put(rel, c)
            ctl = f"Package: {name}\nVersion: {ver}\n" + (f"Depends: {dep}\n" if dep else "") + extra + \
                "Architecture: aarch64_cortex-a72\nDescription: fixture\n"
            if name in self.control_override:
                ctl = self.control_override[name]
            if name not in self.drop_control:
                put(f"usr/lib/opkg/info/{name}.control", ctl.encode())
            put(f"usr/lib/opkg/info/{name}.list", "".join("/" + p + "\n" for p in sorted(files)).encode())
            status.append(f"Package: {name}\nVersion: {ver}\n" + (f"Depends: {dep}\n" if dep else "") +
                          "Status: install ok installed\nArchitecture: aarch64_cortex-a72\n")
        put("usr/lib/opkg/info/dropbear.prerm", b"#!/bin/sh\n")
        put("usr/lib/opkg/status", (self.status_override if self.status_override is not None
                                    else "\n".join(status) + "\n").encode())
        put("etc/batman-build", "".join(f"{k}={v}\n" for k, v in self.stamp.items()).encode())
        for rel, c in {**self.allowed, **self.extra_files}.items():
            put(rel, c)
        sq = os.path.join(root, "rootfs.sqfs")
        cmd = ["mksquashfs", r, sq, "-noappend", "-quiet", "-no-progress", "-all-root", "-comp", "xz"]
        for p in self.pseudo:
            # squashfs-tools 4.7 (ubuntu-26.04) wants the parent of a pseudo file to exist; 4.6 made it
            os.makedirs(os.path.join(r, os.path.dirname(p.split()[0])), exist_ok=True)
            cmd += ["-p", p]
        subprocess.run(cmd, check=True, stdout=subprocess.DEVNULL)
        bi = os.path.join(root, "boot.img")
        subprocess.run(["mkfs.vfat", "-C", bi, "8192", "-n", "BOOT"], check=True, stdout=subprocess.DEVNULL)
        env = dict(os.environ, MTOOLS_SKIP_CHECK="1")
        dirs = sorted({os.path.dirname(k) for k in self.boot if os.path.dirname(k)})
        for d in dirs:
            subprocess.run(["mmd", "-i", bi, "::/" + d], check=True, env=env)
        src = os.path.join(root, "bootsrc")
        for rel, c in self.boot.items():
            p = os.path.join(src, rel)
            os.makedirs(os.path.dirname(p), exist_ok=True)
            with open(p, "wb") as f:
                f.write(c)
            subprocess.run(["mcopy", "-i", bi, p, "::/" + rel], check=True, env=env)
        gl = os.path.join(root, "go-version-m.txt")
        with open(gl, "w") as f:
            f.write(GO_LIST)
        return sq, bi, gl


def run(sq, bi, gl=None, commit=COMMIT, env=None, path_prefix=None, stdout=subprocess.PIPE, timeout=300):
    cmd = [sys.executable, GEN, "--rootfs", sq, "--bootimg", bi, "--batman-commit", commit]
    if gl:
        cmd += ["--go-list", gl]
    e = dict(os.environ if env is None else env)
    if path_prefix:
        e["PATH"] = path_prefix + os.pathsep + e["PATH"]
    p = subprocess.run(cmd, stdout=stdout, stderr=subprocess.PIPE, env=e, timeout=timeout)
    return p.returncode, (p.stdout or b""), p.stderr.decode("utf-8", "replace")


def clean_err(err, need=True):
    """Every stderr line is the generator's own (prefix), there is no traceback, and (need) there is a message."""
    if "Traceback" in err:
        return "traceback on stderr"
    if need and not err.strip():
        return "no 'image_sbom: ' message on stderr"
    bad = [l for l in err.splitlines() if l and not l.startswith("image_sbom: ")]
    return f"stderr line without 'image_sbom: ': {bad[0]!r}" if bad else ""


def expect_rc(name, fx, want, no_go_list=False, **kw):
    if want != 0 and not GOOD:
        say(False, name, "the base fixture did not give rc 0 in this run, so a refusal proves nothing")
        return
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = fx.build(t)
        rc, out, err = run(sq, bi, None if no_go_list else gl, **kw)
        why = clean_err(err, need=want != 0)
        if rc != want:
            say(False, name, f"rc {rc}, want {want}; stderr: {err.strip()[:300]}")
        elif want != 0 and out.strip():
            say(False, name, "rc != 0 but something was written to stdout")
        elif why:
            say(False, name, why)
        else:
            say(True, name)


def stub_dir(t, script):
    """A directory with a stand-in `unsquashfs` (bash) that may hand over to the real one."""
    d = os.path.join(t, "stub")
    os.makedirs(d)
    real = shutil.which("unsquashfs")
    p = os.path.join(d, "unsquashfs")
    with open(p, "w") as f:
        f.write("#!/bin/bash\nREAL=" + real + "\n" + script)
    os.chmod(p, 0o755)
    return d


def comps(bom):
    return bom.get("components", [])


SCHEMA_DIR = os.path.join(HERE, "schema")   # CycloneDX/specification tag 1.6.2 (e833d732), see schema/README


def schema_errors(bom):
    """CycloneDX 1.6 JSON-schema errors of bom (T-G5); a missing validator is an error, never a pass"""
    try:
        import jsonschema
    except ImportError:
        return ["python3-jsonschema is not installed"]
    store = {}
    for n in ("bom-1.6.schema.json", "spdx.schema.json", "jsf-0.82.schema.json"):
        with open(os.path.join(SCHEMA_DIR, n), encoding="utf-8") as f:
            d = json.load(f)
        store[d["$id"]] = d
        store[n] = d
    main = store["bom-1.6.schema.json"]
    resolver = jsonschema.RefResolver(base_uri=main["$id"], referrer=main, store=store)
    v = jsonschema.Draft7Validator(main, resolver=resolver, format_checker=jsonschema.FormatChecker())
    return sorted("%s: %s" % ("/".join(str(x) for x in e.absolute_path), e.message[:120]) for e in v.iter_errors(bom))


def main():
    if not os.path.isfile(GEN):
        say(False, "generator present", f"{GEN} does not exist")
        print(f"108-GEN cases={len(RESULTS)} fails={RESULTS.count(False)}")
        return 1
    for tool in ("mksquashfs", "unsquashfs", "mkfs.vfat", "mcopy", "mdir"):
        if not shutil.which(tool):
            say(False, "test tools", f"{tool} not on PATH")
            print(f"108-GEN cases={len(RESULTS)} fails={RESULTS.count(False)}")
            return 1

    # ---- G-rc0 / G-out / G-ascii / G-secret: the base fixture -------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        rc, out, err = run(sq, bi, gl)
        if rc != 0:
            say(False, "G-rc0 base fixture rc 0", f"rc {rc}; stderr: {err.strip()[:400]}")
        else:
            say(not clean_err(err, need=False), "G-rc0 base fixture rc 0, stderr clean", clean_err(err, need=False))
            try:
                bom = json.loads(out.decode("ascii"))
            except (UnicodeDecodeError, ValueError) as e:
                bom = None
                say(False, "G-ascii stdout is ASCII JSON", str(e))
            if bom is not None:
                say(True, "G-ascii stdout is ASCII JSON")
                say(bom.get("bomFormat") == "CycloneDX" and bom.get("specVersion") == "1.6",
                    "G-out bomFormat CycloneDX, specVersion 1.6", f"{bom.get('bomFormat')} {bom.get('specVersion')}")
                sn = str(bom.get("serialNumber", ""))
                say(sn.startswith("urn:uuid:") and len(sn) == 45, "G-out serialNumber urn:uuid", sn)
                md = bom.get("metadata", {})
                mc = md.get("component", {})
                say(mc.get("version") == VERSION, "G-out metadata.component.version = BATMAN_VERSION", str(mc.get("version")))
                say(md.get("timestamp") == "2026-12-14T00:00:00Z", "G-out timestamp from BATMAN_BUILD_DATE",
                    str(md.get("timestamp")))
                hs = mc.get("hashes", [])
                say(hs == [{"alg": "SHA-256", "content": sha(sq)}],
                    "G-out metadata.component.hashes = exactly one SHA-256 of the rootfs", json.dumps(hs)[:200])
                if hs == [{"alg": "SHA-256", "content": sha(sq)}] and mc.get("version") == VERSION:
                    GOOD.append(True)  # a real SBOM of this fixture, not just rc 0
                bimg = [c for c in mc.get("components", []) if c.get("name") == "boot.img"]
                say(len(bimg) == 1 and bimg[0].get("hashes") == [{"alg": "SHA-256", "content": sha(bi)}],
                    "G-out exactly one boot.img child with its SHA-256", json.dumps(bimg)[:200])
                tools = [c for c in md.get("tools", {}).get("components", []) if c.get("name") == "image_sbom.py"]
                say(len(tools) == 1 and tools[0].get("version") == COMMIT,
                    "G-out tools: exactly one image_sbom.py, version = --batman-commit", json.dumps(tools)[:200])
                by = {}
                for c in comps(bom):
                    by.setdefault(c.get("name"), []).append(c)
                for name, (ver, _d, _e, _f) in PACKAGES.items():
                    say(any(c.get("version") == ver for c in by.get(name, [])),
                        f"G-out package {name} {ver}", json.dumps(by.get(name))[:200])
                say(any(c.get("cpe") == "cpe:/a:dropbear_ssh_project:dropbear_ssh" for c in by.get("dropbear", [])),
                    "G-out dropbear carries its CPE-ID", json.dumps(by.get("dropbear"))[:200])
                say(any(c.get("version") == "6.6.138" for c in by.get("linux", [])),
                    "G-out linux 6.6.138 from kernel8.img", json.dumps(by.get("linux"))[:200])
                say(any(c.get("version") == GPU_ID for c in by.get("raspberrypi-firmware", [])),
                    "G-out raspberrypi-firmware = VC_BUILD_ID_VERSION", json.dumps(by.get("raspberrypi-firmware"))[:200])
                say(any(c.get("version") == "go1.26.4" for c in by.get("stdlib", [])),
                    "G-out Go stdlib go1.26.4", json.dumps(by.get("stdlib"))[:200])
                say(any(c.get("version") == "v0.1.0" and c.get("purl") == "pkg:golang/example.com/fixdep@v0.1.0"
                        for c in by.get("example.com/fixdep", [])),
                    "G-out Go module example.com/fixdep v0.1.0 with purl", json.dumps(by.get("example.com/fixdep"))[:200])
                refs = {c.get("name"): c.get("bom-ref") for c in comps(bom)}
                deps = {d.get("ref"): set(d.get("dependsOn", [])) for d in bom.get("dependencies", [])}
                say(refs.get("libc") in deps.get(refs.get("dropbear"), set()),
                    "G-out dependencies: dropbear dependsOn libc", json.dumps(bom.get("dependencies", []))[:200])
                say(any(c.get("aggregate") == "incomplete" for c in bom.get("compositions", [])),
                    "G-out compositions marked incomplete", json.dumps(bom.get("compositions"))[:200])
                say(b"PRIVATE KEY" not in out and b"FAKE" not in out, "G-secret (T-S1) no file content in the SBOM",
                    "the host key's content is in the SBOM")
                errs = schema_errors(bom)
                say(not errs, "G-schema (T-G5) the SBOM is valid CycloneDX 1.6 (official JSON schema)", "; ".join(errs[:3]))
                # negative control in the same run: the validator must see a broken document as broken
                broken = json.loads(json.dumps(bom))
                broken["metadata"]["component"]["hashes"][0]["alg"] = "SHA256"
                broken["components"][0]["type"] = "not-a-type"
                say(len(schema_errors(broken)) >= 2, "G-schema the validator refuses a hash alg 'SHA256' and an unknown type",
                    "the schema check passed a broken document: it checks nothing")
                say(out == out.rstrip(b"\n") + b"\n" and json.dumps(bom, sort_keys=True, separators=(",", ":"),
                    ensure_ascii=True).encode() + b"\n" == out,
                    "G-ascii sorted, compact, ASCII, one trailing newline", "output is not the canonical form")

    # ---- G-det (T-G2): another TMPDIR and time zone give the same bytes ---------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        a, b = os.path.join(t, "ta"), os.path.join(t, "tb")
        os.makedirs(a)
        os.makedirs(b)
        r1 = run(sq, bi, gl, env=dict(os.environ, TMPDIR=a, TZ="UTC"))
        r2 = run(sq, bi, gl, env=dict(os.environ, TMPDIR=b, TZ="Asia/Taipei", LC_ALL="zh_TW.UTF-8"))
        say(r1[0] == 0 and r1[1] == r2[1] and r1[1], "G-det (T-G2) same bytes with another TMPDIR, TZ and locale",
            f"rc {r1[0]}/{r2[0]}, equal={r1[1] == r2[1]}")
        say(not os.listdir(a) and not os.listdir(b), "G-det temporary directories removed after a run",
            f"left: {os.listdir(a) + os.listdir(b)}")

    # ---- G-rule1..7 (T-G3) ------------------------------------------------------------------------------------------
    f = Fixture(); f.drop_control.add("dropbear")
    expect_rc("G-rule1 an installed package without its control -> rc 1", f, 1)
    f = Fixture(); f.control_override["dropbear"] = "Package: dropbear\nVersion: 2024.85-r1\nDepends: libc\n"
    expect_rc("G-rule1 control version differs from status -> rc 1", f, 1)
    f = Fixture(); f.status_override = "Package: libc\nVersion: 1.2.5-r4\nStatus: deinstall ok not-installed\n"
    expect_rc("G-rule2 no installed package -> rc 1", f, 1)
    f = Fixture(); v = f.packages["dropbear"]; f.packages["dropbear"] = (v[0], "libc, libmissing", v[2], v[3])
    expect_rc("G-rule3 Depends on a package that is not installed -> rc 1", f, 1)
    f = Fixture(); v = f.packages["busybox"]; f.packages["busybox"] = (v[0], "libc (>= 1.2), libc | busybox", v[2], v[3])
    expect_rc("G-rule3 versioned and alternative Depends that resolve -> rc 0", f, 0)
    f = Fixture(); f.extra_files["usr/bin/stray"] = b"owned by nobody\n"
    expect_rc("G-rule4 a regular file in no .list and not allowed -> rc 1", f, 1)
    f = Fixture(); f.extra_files["usr/share/batman/other.pub"] = b"x\n"
    expect_rc("G-rule4 another file next to the stamped keys is not allowed -> rc 1", f, 1)
    f = Fixture(); f.extra_files["usr/lib/opkg/info/notinstalled.list"] = b"/x\n"
    expect_rc("G-rule4 opkg info of a package that is not installed is not allowed -> rc 1", f, 1)
    f = Fixture(); del f.packages["fixapp"]
    # without --go-list: with it, the list comparison alone would refuse and rule 5 would go untested
    expect_rc("G-rule5 no Go program at all -> rc 1", f, 1, no_go_list=True)
    f = Fixture(); f.allowed["usr/lib/opkg/lists/fixapp2"] = open(FIXAPP, "rb").read()
    expect_rc("G-rule5 a Go program owned by no package (in an allowed path) -> rc 1", f, 1)
    f = Fixture(); data = bytearray(open(FIXAPP, "rb").read())
    i = data.find(b"\xff Go buildinf:")
    if i < 0:
        say(False, "G-rule5 fixture has a Go buildinfo header", "magic not found in fixture/fixapp")
    else:
        data[i + 32:i + 48] = b"\xff" * 16
        f.fixapp_bytes = bytes(data)
        expect_rc("G-rule5 / G-elf (T-SEC1) Go buildinfo with a broken length -> rc 1, no traceback", f, 1)
    f = Fixture(); f.boot["kernel8.img"] = BOOT["kernel8.img"].replace(b"6.6.138", b"6.6.139")
    expect_rc("G-rule6 kernel8.img version differs from /lib/modules -> rc 1", f, 1)
    f = Fixture(); f.boot["start4cd.elf"] = BOOT["start4cd.elf"].replace(GPU_ID.encode(), b"f" * 40)
    expect_rc("G-rule6 the three start4 files disagree -> rc 1", f, 1)
    f = Fixture(); f.boot["weird.bin"] = b"?"
    expect_rc("G-rule6 a boot file of no known kind -> rc 1", f, 1)
    f = Fixture(); f.boot["COPYING.linux"] = f.boot.pop("copying.linux"); f.boot["LICENCE.broadcom"] = f.boot.pop("licence.broadcom")
    expect_rc("G-rule6 license files in upper case (FAT names have no case) -> rc 0", f, 0)
    f = Fixture(); del f.stamp["BATMAN_VERSION"]
    expect_rc("G-rule7 stamp without BATMAN_VERSION -> rc 1", f, 1)
    f = Fixture(); del f.stamp["BATMAN_BUILD_DATE"]
    expect_rc("G-rule7 stamp without BATMAN_BUILD_DATE -> rc 1", f, 1)

    # ---- G-rule8 (T-G3, T-SEC2): names mksquashfs can make -----------------------------------------------------------
    for label, name in (("a wildcard", "usr/share/a*b"), ("' -> '", "usr/share/a -> b"), ("a control character", "usr/share/a\x01b")):
        f = Fixture(); v = f.packages["busybox"]; files = dict(v[3]); files[name] = b"x\n"
        f.packages["busybox"] = (v[0], v[1], v[2], files)
        expect_rc(f"G-rule8 a regular file whose name has {label} -> rc 1", f, 1)
    f = Fixture(); v = f.packages["busybox"]; files = dict(v[3]); files["bin/[["] = ("link", "busybox")
    f.packages["busybox"] = (v[0], v[1], v[2], files)
    expect_rc("G-lstat links with wildcard names are recorded, not extracted -> rc 0", f, 0)
    f = Fixture(); v = f.packages["busybox"]; files = dict(v[3]); files["usr/share/out"] = ("link", "/etc/shadow")
    f.packages["busybox"] = (v[0], v[1], v[2], files)
    expect_rc("G-lstat a link to an absolute path outside the tree is not followed -> rc 0", f, 0)

    # ---- G-rule8 through a stand-in unsquashfs: listings mksquashfs cannot make ---------------------------------------
    crafted = {
        "a duplicate entry": 'L=$("$REAL" "$@" | tail -1); "$REAL" "$@"; echo "$L"',
        "a '..' component": '"$REAL" "$@"; echo "-rw-r--r-- root/root 1 2026-12-14 00:00 squashfs-root/usr/../../etc/x"',
        "more than 20000 entries": '"$REAL" "$@"; for i in $(seq 1 20001); do echo "-rw-r--r-- root/root 0 2026-12-14 00:00 squashfs-root/z/f$i"; done',
        "more than 900 MB of regular files": '"$REAL" "$@"; echo "-rw-r--r-- root/root 943718401 2026-12-14 00:00 squashfs-root/z/big"',
    }
    for label, body in crafted.items():
        with tempfile.TemporaryDirectory() as t:
            sq, bi, gl = Fixture().build(t)
            d = stub_dir(t, 'for a in "$@"; do [ "$a" = -lln ] && { ' + body + '; exit 0; }; done\nexec "$REAL" "$@"\n')
            rc, out, err = run(sq, bi, gl, path_prefix=d)
            ok = bool(GOOD) and rc == 1 and not out.strip() and not clean_err(err)
            say(ok, f"G-rule8 a listing with {label} -> rc 1", f"rc {rc}; {clean_err(err) or err.strip()[:200]}")

    # ---- G-lstat (T-G3 rule 8): what the extraction left must be exactly the listed regular files ----------------------
    for label, extra in (("an extra link", 'ln -s /etc "$d/escape"'), ("an extra regular file", 'echo x > "$d/extra"')):
        with tempfile.TemporaryDirectory() as t:
            sq, bi, gl = Fixture().build(t)
            body = ('d=""; prev=""; for a in "$@"; do [ "$prev" = -d ] && d=$a; prev=$a; done\n'
                    'if [ -n "$d" ]; then "$REAL" "$@" || exit $?; ' + extra + '; exit 0; fi\nexec "$REAL" "$@"\n')
            d = stub_dir(t, body)
            rc, out, err = run(sq, bi, gl, path_prefix=d)
            say(bool(GOOD) and rc == 1 and not out.strip() and not clean_err(err),
                f"G-lstat the extraction holds {label} not in the listing -> rc 1", f"rc {rc}; {clean_err(err) or err.strip()[:200]}")

    # ---- G-rc2 (T-G4): environment ------------------------------------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        for label, kw in (("rootfs missing", {"sq": os.path.join(t, "nope.sqfs")}),
                          ("boot.img missing", {"bi": os.path.join(t, "nope.img")})):
            rc, out, err = run(kw.get("sq", sq), kw.get("bi", bi), gl)
            say(bool(GOOD) and rc == 2 and not out.strip() and not clean_err(err), f"G-rc2 {label} -> rc 2",
                f"rc {rc}; {clean_err(err) or err.strip()[:200]}")
        d = stub_dir(t, 'echo "unsquashfs version 4.5.1 (2022/03/17)"; exit 0\n')
        rc, out, err = run(sq, bi, gl, path_prefix=d)
        say(bool(GOOD) and rc == 2 and not clean_err(err), "G-rc2 unsquashfs older than 4.6 -> rc 2", f"rc {rc}; {err.strip()[:200]}")
        e = dict(os.environ)
        nomt = os.path.join(t, "nomtools")
        os.makedirs(nomt)
        for tool in ("python3", "unsquashfs"):
            os.symlink(shutil.which(tool), os.path.join(nomt, tool))
        e["PATH"] = nomt
        rc, out, err = run(sq, bi, gl, env=e)
        say(bool(GOOD) and rc == 2 and not clean_err(err), "G-rc2 mtools not installed -> rc 2", f"rc {rc}; {err.strip()[:200]}")
        rc, out, err = run(sq, bi, gl, commit="0123456")
        say(bool(GOOD) and rc == 2 and not clean_err(err), "G-rc2 --batman-commit not 40 hex -> rc 2", f"rc {rc}; {err.strip()[:200]}")

    # ---- C11 / CI-go (T-CI2): --go-list --------------------------------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        rc, out, err = run(sq, bi, None)
        say(rc == 0, "CI-go no --go-list (local build) -> rc 0", f"rc {rc}; {err.strip()[:200]}")
        for label, text in (("empty", ""), ("missing the program", "usr/bin/other: go1.26.4\n\tpath\tx\n"),
                            ("an extra program", GO_LIST + "usr/bin/ghost: go1.26.4\n\tpath\tghost\n"),
                            ("another Go version", GO_LIST.replace("go1.26.4", "go1.26.3")),
                            ("malformed", "this is not go version -m output\n")):
            p = os.path.join(t, "gl-" + label.replace(" ", "-"))
            with open(p, "w") as fh:
                fh.write(text)
            rc, out, err = run(sq, bi, p)
            say(bool(GOOD) and rc == 1 and not out.strip() and not clean_err(err), f"CI-go --go-list {label} -> rc 1",
                f"rc {rc}; {clean_err(err) or err.strip()[:200]}")

    # ---- G-boot (T-SEC3): a boot file name outside [A-Za-z0-9._/-] ------------------------------------------------------
    f = Fixture(); f.boot["over lays.txt"] = b"x"
    expect_rc("G-boot a boot.img file name with a space -> rc 1", f, 1)

    # ---- I1 / G-lstat (T-G7): TERM during extraction ---------------------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        victim = os.path.join(t, "victim")
        os.makedirs(victim)
        with open(os.path.join(victim, "keep"), "w") as fh:
            fh.write("must survive\n")
        mark, pidf = os.path.join(t, "mark"), os.path.join(t, "stubpid")
        tmpd = os.path.join(t, "tmp")
        os.makedirs(tmpd)
        body = ('d=""; prev=""; for a in "$@"; do [ "$prev" = -d ] && d=$a; prev=$a; done\n'
                'if [ -n "$d" ]; then mkdir -p "$d"; ln -s ' + victim + ' "$d/escape"; echo $$ > ' + pidf +
                '; touch ' + mark + '; exec sleep 60; fi\nexec "$REAL" "$@"\n')
        d = stub_dir(t, body)
        e = dict(os.environ, TMPDIR=tmpd, PATH=d + os.pathsep + os.environ["PATH"])
        p = subprocess.Popen([sys.executable, GEN, "--rootfs", sq, "--bootimg", bi, "--batman-commit", COMMIT,
                              "--go-list", gl], stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=e)
        t0 = time.time()
        while not os.path.exists(mark) and time.time() - t0 < 60 and p.poll() is None:
            time.sleep(0.1)
        if not os.path.exists(mark):
            p.kill()
            say(False, "I1 TERM during extraction", "the extraction step was never reached")
        else:
            p.send_signal(signal.SIGTERM)
            try:
                out, err = p.communicate(timeout=30)
            except subprocess.TimeoutExpired:
                p.kill()
                out, err = p.communicate()
            err = err.decode("utf-8", "replace")
            stub_alive = False
            try:
                os.kill(int(open(pidf).read().strip()), 0)
                stub_alive = True
            except (OSError, ValueError):
                pass
            say(bool(GOOD) and p.returncode == 1, "I1 TERM -> rc 1", f"rc {p.returncode}; {err.strip()[:200]}")
            say(not clean_err(err), "I1 TERM -> stderr clean, no traceback", clean_err(err))
            say(os.path.exists(os.path.join(victim, "keep")), "I1 / G-lstat cleanup does not follow a link out",
                "the file behind the link was deleted")
            say(not os.listdir(tmpd), "I1 the temporary directory is removed", f"left: {os.listdir(tmpd)}")
            say(not stub_alive, "I1 the child process is gone", "the stand-in unsquashfs is still running")
            say(not out.strip(), "I1 nothing on stdout", "stdout not empty")

    # ---- I2: the reader goes away (PIPE) ---------------------------------------------------------------------------------
    with tempfile.TemporaryDirectory() as t:
        sq, bi, gl = Fixture().build(t)
        r, w = os.pipe()
        os.close(r)
        p = subprocess.run([sys.executable, GEN, "--rootfs", sq, "--bootimg", bi, "--batman-commit", COMMIT,
                            "--go-list", gl], stdout=w, stderr=subprocess.PIPE)
        os.close(w)
        say(bool(GOOD) and p.returncode != 0, "I2 stdout reader gone (EPIPE) -> rc != 0", f"rc {p.returncode}")
        say("Traceback" not in p.stderr.decode("utf-8", "replace"), "I2 no traceback on EPIPE", "traceback")

    print(f"108-GEN cases={len(RESULTS)} fails={RESULTS.count(False)}")
    return 1 if (not RESULTS or False in RESULTS) else 0


if __name__ == "__main__":
    sys.exit(main())
