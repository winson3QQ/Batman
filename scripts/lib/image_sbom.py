#!/usr/bin/env python3
"""image_sbom.py — CycloneDX 1.6 SBOM of one Batman image (#108, design v9 §3.1 and §3.3).

  python3 image_sbom.py --rootfs R --bootimg B --batman-commit <40 hex> [--go-list F]

Reads the squashfs rootfs R (through `unsquashfs` >= 4.6) and the FAT boot.img B (through mtools) and writes the
SBOM to stdout: sorted, compact, ASCII JSON plus one newline; the same inputs give the same bytes. Runs in the CI's
SBOM job and in build-board.sh, never on the signing machine (that one only reads the JSON).

Exit codes: 0 the SBOM is on stdout; 1 the image is incomplete or suspicious (§3.3, rules 1-8 below) or the run was
interrupted; 2 the environment is wrong (a file cannot be read, a tool is missing or too old, a bad argument).
Every message on stderr starts with "image_sbom: ".

What it never does: run anything from the image, follow a link of the image, write outside its own temporary
directory, or copy a file's content into the SBOM (only names, versions and hashes).
"""
import hashlib
import json
import os
import re
import shutil
import signal
import stat
import subprocess
import sys
import tempfile

PFX = "image_sbom: "
H40 = re.compile(r"^[0-9a-f]{40}$")
MAX_ENTRIES = 20000
MAX_BYTES = 900 * 1024 * 1024
BOOT_NAME = re.compile(r"^[A-Za-z0-9._/-]+$")
WILDCARD = set("*?[]\\")
STAMP_KEYS = ("BATMAN_VERSION", "BATMAN_BOARD", "BATMAN_CHANNEL", "BATMAN_BUILD_DATE", "BATMAN_BASE",
              "BATMAN_FEED_COMMIT", "BATMAN_FW_COMMIT", "BATMAN_DIRTY")
GO_MAGIC = b"\xff Go buildinf:"
# rule 4 allow list: files no package owns that the build writes itself (firmware scripts/stamp-batman-build.sh
# writes the stamp and the keys a build kind carries; patch-witness.sh the witness; opkg its own status)
STAMPED = frozenset(("etc/batman-build", "etc/batman-patch-witness", "usr/lib/opkg/status",
                     "usr/share/batman/release-root.pub", "usr/share/batman/release-min-serial",
                     "usr/share/batman/lab-authorized-keys"))
ENV = dict(LC_ALL="C", MTOOLS_SKIP_CHECK="1", PATH=os.environ.get("PATH", "/usr/bin:/bin"))
# boot.img files by kind (rule 6: a file of no known kind is refused)
BOOT_KINDS = (
    (re.compile(r"^start4[a-z]*\.elf$"), "gpu-firmware"),
    (re.compile(r"^fixup4[a-z]*\.dat$"), "gpu-firmware"),
    (re.compile(r"^bootcode\.bin$"), "gpu-firmware"),
    (re.compile(r"^kernel8\.img$"), "kernel"),
    (re.compile(r"^[A-Za-z0-9_-]+\.dtb$"), "device-tree"),
    (re.compile(r"^overlays/[A-Za-z0-9._-]+\.dtbo?$"), "device-tree-overlay"),
    (re.compile(r"^overlays/README$", re.I), "documentation"),
    (re.compile(r"^(config|distroconfig)\.txt$"), "configuration"),
    (re.compile(r"^cmdline(-[ab])?\.txt$"), "configuration"),
    # FAT names have no case: the firmware's boot.img lists them as copying.linux, licence.broadcom (mdir -b)
    (re.compile(r"^(COPYING\.linux|LICEN[CS]E\.[A-Za-z0-9_-]+)$", re.I), "license"),
)
LIST_LINE = re.compile(r"^([-dlcbps][-rwxsStT]{9})\s+(\S+)\s+(\d+|\d+,\s*\d+)\s+(\d{4}-\d\d-\d\d)\s+(\d\d:\d\d)\s(.*)$")


class Incomplete(Exception):
    """rc 1: the image does not give a complete, trustworthy SBOM"""


class EnvError(Exception):
    """rc 2: the environment is wrong"""


class Interrupted(Exception):
    """rc 1: a signal ended the run"""


CHILD = []


def on_signal(signum, _frame):
    raise Interrupted("interrupted by signal %d" % signum)


def tool(args, what, stdout=subprocess.PIPE):
    """Run a tool with the fixed environment; the child is remembered so an interruption can stop it."""
    try:
        p = subprocess.Popen(args, stdout=stdout, stderr=subprocess.PIPE, env=ENV)
    except OSError as e:
        raise EnvError("%s: cannot run %s (%s)" % (what, args[0], e.strerror))
    CHILD.append(p)
    try:
        out, err = p.communicate()
    finally:
        stop_children()   # interrupted in communicate(): the child must not outlive us
        CHILD.remove(p)
    return p.returncode, out, err.decode("utf-8", "replace")


def stop_children():
    for p in list(CHILD):
        if p.poll() is None:
            p.terminate()
            try:
                p.wait(5)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()


def sha_file(path):
    h = hashlib.sha256()
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    except OSError as e:
        raise EnvError("cannot read %s (%s)" % (path, e.strerror))
    with os.fdopen(fd, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def read_nofollow(path):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as f:
        return f.read()


# ---- arguments and environment -------------------------------------------------------------------------------------

def parse_args(argv):
    a, i = {}, 0
    while i < len(argv):
        k = argv[i]
        if k not in ("--rootfs", "--bootimg", "--batman-commit", "--go-list") or i + 1 >= len(argv) or k in a:
            raise EnvError("usage: image_sbom.py --rootfs R --bootimg B --batman-commit <40 hex> [--go-list F]")
        a[k] = argv[i + 1]
        i += 2
    for k in ("--rootfs", "--bootimg", "--batman-commit"):
        if k not in a:
            raise EnvError("missing %s" % k)
    if not H40.match(a["--batman-commit"]):
        raise EnvError("--batman-commit is not 40 lowercase hex")
    for k in ("--rootfs", "--bootimg", "--go-list"):
        if k in a and not os.path.isfile(a[k]):
            raise EnvError("%s %s is not a readable file" % (k, a[k]))
    return a


def check_tools():
    if not shutil.which("unsquashfs", path=ENV["PATH"]):
        raise EnvError("unsquashfs not found (squashfs-tools >= 4.6)")
    rc, out, _ = tool(["unsquashfs", "-version"], "unsquashfs version")
    m = re.search(rb"unsquashfs version (\d+)\.(\d+)", out)
    if not m or (int(m.group(1)), int(m.group(2))) < (4, 6):
        raise EnvError("unsquashfs is older than 4.6 or did not report its version")
    for t in ("mdir", "mcopy"):
        if not shutil.which(t, path=ENV["PATH"]):
            raise EnvError("%s not found (mtools)" % t)


# ---- rootfs: list, check, extract the regular files ----------------------------------------------------------------

def list_rootfs(sq):
    rc, out, err = tool(["unsquashfs", "-lln", "-no-xattrs", sq], "listing the rootfs")
    if rc != 0:
        raise EnvError("unsquashfs could not list %s: %s" % (sq, err.strip()[:200]))
    try:
        text = out.decode("utf-8")
    except UnicodeDecodeError:
        raise Incomplete("the rootfs listing is not UTF-8")
    files, links, dirs, seen, total = {}, {}, set(), set(), 0
    lines = [l for l in text.split("\n") if l]
    if len(lines) > MAX_ENTRIES:
        raise Incomplete("the rootfs has %d entries (limit %d)" % (len(lines), MAX_ENTRIES))
    for line in lines:
        m = LIST_LINE.match(line)
        if not m:
            raise Incomplete("rootfs listing line not understood: %r" % line[:120])
        mode, size, rest = m.group(1), m.group(3), m.group(6)
        name = rest
        if mode[0] == "l":
            if rest.count(" -> ") != 1:
                raise Incomplete("a link whose name or target holds ' -> ': %r" % rest[:120])
            name, target = rest.split(" -> ")
        elif " -> " in rest:
            raise Incomplete("a name holding ' -> ': %r" % rest[:120])
        if any(ord(c) < 32 or ord(c) == 127 for c in name):
            raise Incomplete("a name with a control character: %r" % name[:120])
        if name == "squashfs-root":
            continue
        if not name.startswith("squashfs-root/"):
            raise Incomplete("a path outside the image root: %r" % name[:120])
        rel = name[len("squashfs-root/"):]
        parts = rel.split("/")
        if rel.startswith("/") or any(p in ("", ".", "..") for p in parts):
            raise Incomplete("a path with an empty, '.' or '..' component: %r" % rel[:120])
        if rel in seen:
            raise Incomplete("a duplicate entry: %r" % rel[:120])
        seen.add(rel)
        if mode[0] == "-":
            if WILDCARD & set(rel):
                raise Incomplete("a regular file whose name has a wildcard: %r" % rel[:120])
            files[rel] = int(size)
            total += int(size)
        elif mode[0] == "l":
            links[rel] = target
        elif mode[0] == "d":
            dirs.add(rel)
    if total > MAX_BYTES:
        raise Incomplete("the rootfs regular files total %d bytes (limit %d)" % (total, MAX_BYTES))
    return files, links


def extract_rootfs(sq, files, work):
    ef = os.path.join(work, "extract-list")
    with open(ef, "w", encoding="utf-8") as f:
        for rel in sorted(files):
            f.write(rel + "\n")
    dest = os.path.join(work, "r")
    rc, _, err = tool(["unsquashfs", "-no-xattrs", "-no-wildcards", "-no-progress", "-q", "-d", dest, "-ef", ef, sq],
                      "extracting the rootfs")
    if rc != 0:
        raise EnvError("unsquashfs could not extract %s (out of space?): %s" % (sq, err.strip()[:200]))
    # what came out must be exactly the listed regular files, with the listed sizes (no link, no extra file)
    found = {}
    for top, dnames, fnames in os.walk(dest, followlinks=False):
        for n in dnames + fnames:
            p = os.path.join(top, n)
            st = os.lstat(p)
            rel = os.path.relpath(p, dest).replace(os.sep, "/")
            if stat.S_ISDIR(st.st_mode):
                continue
            if not stat.S_ISREG(st.st_mode):
                raise Incomplete("the extraction holds something that is not a regular file: %r" % rel[:120])
            found[rel] = st.st_size
    if found != files:
        extra = sorted(set(found) - set(files))[:3]
        missing = sorted(set(files) - set(found))[:3]
        raise Incomplete("the extraction does not match the listing (extra %s, missing %s)" % (extra, missing))
    return dest


# ---- opkg ------------------------------------------------------------------------------------------------------------

def paragraphs(text):
    out, cur, key = [], {}, None
    for line in text.split("\n"):
        if line[:1] in (" ", "\t") and key:   # a continuation, also one that holds only spaces
            cur[key] += "\n" + line.strip()
            continue
        if not line:
            if cur:
                out.append(cur)
            cur, key = {}, None
            continue
        if ":" not in line:
            raise Incomplete("opkg text line not understood: %r" % line[:120])
        key, val = line.split(":", 1)
        key = key.strip()
        cur[key] = val.strip()
    if cur:
        out.append(cur)
    return out


def read_text(root, rel):
    p = os.path.join(root, rel)
    try:
        return read_nofollow(p).decode("utf-8")
    except FileNotFoundError:
        return None
    except UnicodeDecodeError:
        raise Incomplete("%s is not UTF-8" % rel)


def dep_names(field):
    """'a, b (>= 1) | c' -> [['a'], ['b', 'c']]"""
    out = []
    for part in field.split(","):
        part = part.strip()
        if not part:
            continue
        alts = []
        for alt in part.split("|"):
            n = re.sub(r"\(.*?\)", "", alt).strip()
            if not n:
                raise Incomplete("a Depends entry not understood: %r" % part)
            alts.append(n)
        out.append(alts)
    return out


def read_opkg(root):
    st = read_text(root, "usr/lib/opkg/status")
    if st is None:
        raise Incomplete("no usr/lib/opkg/status")
    inst = {}
    for p in paragraphs(st):
        st = p.get("Status", "").split()   # "<want> <flag> <state>": hold, user, ok are flags; the state decides
        if len(st) == 3 and st[2] == "installed" and p.get("Package"):
            inst[p["Package"]] = p
    if not inst:
        raise Incomplete("no installed package in usr/lib/opkg/status")   # rule 2
    pkgs, provides = {}, {}
    for name, sp in sorted(inst.items()):
        ctl = read_text(root, "usr/lib/opkg/info/%s.control" % name)
        if ctl is None:
            raise Incomplete("installed package %s has no control file" % name)   # rule 1
        cp = paragraphs(ctl)
        if len(cp) != 1 or cp[0].get("Package") != name:
            raise Incomplete("control file of %s not understood" % name)
        cp = cp[0]
        if cp.get("Version") != sp.get("Version"):
            raise Incomplete("%s: control Version %r differs from status %r" % (name, cp.get("Version"), sp.get("Version")))
        lst = read_text(root, "usr/lib/opkg/info/%s.list" % name) or ""
        owned = set()
        for l in lst.split("\n"):
            l = l.strip()
            if l:
                owned.add(l.lstrip("/").split("\t")[0])
        pkgs[name] = {"version": sp["Version"], "depends": dep_names(sp.get("Depends", "")),
                      "cpe": cp.get("CPE-ID", ""), "license": cp.get("License", ""), "owned": owned}
        for pv in dep_names(sp.get("Provides", "")):
            for n in pv:
                provides.setdefault(n, set()).add(name)
    for name, p in pkgs.items():
        res = set()
        for alts in p["depends"]:
            hit = [a for a in alts if a in pkgs] + sorted(x for a in alts for x in provides.get(a, ()))
            if not hit:
                raise Incomplete("%s Depends on %s, which is not installed" % (name, " | ".join(alts)))   # rule 3
            res.add(hit[0])
        p["resolved"] = sorted(res)
    return pkgs


# ---- Go buildinfo ----------------------------------------------------------------------------------------------------

def uvarint(b, i):
    x, s = 0, 0
    for _ in range(10):
        if i >= len(b):
            raise Incomplete("Go buildinfo truncated")
        c = b[i]
        i += 1
        x |= (c & 0x7F) << s
        if c < 0x80:
            return x, i
        s += 7
    raise Incomplete("Go buildinfo length does not end")


def go_buildinfo(data, rel):
    """(go version, modinfo lines) of a Go 1.18+ program, or Incomplete"""
    i = data.find(GO_MAGIC)
    if i < 0 or i % 16:
        raise Incomplete("%s: Go buildinfo header not aligned" % rel)
    if len(data) < i + 32 or not data[i + 15] & 2:
        raise Incomplete("%s: Go buildinfo is not the inline (Go 1.18+) form" % rel)
    p = i + 32
    n, p = uvarint(data, p)
    if n > 64 or p + n > len(data):
        raise Incomplete("%s: Go version string length %d not plausible" % (rel, n))
    ver = data[p:p + n]
    p += n
    n, p = uvarint(data, p)
    if n > 1 << 20 or p + n > len(data):
        raise Incomplete("%s: Go module info length %d not plausible" % (rel, n))
    mod = data[p:p + n]
    if len(mod) >= 33:
        mod = mod[16:-16]   # the module info sits between two 16-byte binary markers
    try:
        ver = ver.decode("ascii")
        mod = mod.decode("utf-8")
    except UnicodeDecodeError:
        raise Incomplete("%s: Go buildinfo not text" % rel)
    if not re.match(r"^go1\.\d+(\.\d+)?$", ver):
        raise Incomplete("%s: Go version %r not understood" % (rel, ver))
    lines = [l for l in mod.split("\n") if l]
    return ver, lines


def mod_lines(lines):
    """the module part (path, mod, dep, =>) as tuples, trailing empty fields dropped"""
    out = []
    for l in lines:
        f = l.split("\t")
        if f[0] in ("path", "mod", "dep", "=>"):
            while f and f[-1] == "":
                f.pop()
            out.append(tuple(f))
    return out


def go_modules(lines, rel):
    mods, last = [], None
    for f in mod_lines(lines):
        if f[0] == "dep":
            if len(f) < 3:
                raise Incomplete("%s: Go dep line not understood" % rel)
            last = {"path": f[1], "version": f[2]}
            mods.append(last)
        elif f[0] == "=>" and last is not None:
            last["replace"] = "\t".join(f[1:])
    return mods


def read_go_list(path):
    progs, cur = {}, None
    with open(path, "rb") as fh:
        raw = fh.read()
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        raise Incomplete("--go-list is not UTF-8")
    for line in text.split("\n"):
        if not line:
            continue
        if line.startswith("\t"):
            if cur is None:
                raise Incomplete("--go-list: a module line before any program")
            progs[cur][1].append(line[1:])
            continue
        m = re.match(r"^(\S.*): (go1\.\d+(?:\.\d+)?)$", line)
        if not m:
            raise Incomplete("--go-list line not understood: %r" % line[:120])
        cur = m.group(1).lstrip("/")
        if cur in progs:
            raise Incomplete("--go-list names %s twice" % cur)
        progs[cur] = (m.group(2), [])
    if not progs:
        raise Incomplete("--go-list is empty")
    return {k: (v, mod_lines(l)) for k, (v, l) in progs.items()}


# ---- boot.img --------------------------------------------------------------------------------------------------------

def read_boot(bi):
    rc, out, err = tool(["mdir", "-/", "-b", "-i", bi, "::"], "listing boot.img")
    if rc != 0:
        raise EnvError("mdir could not list %s: %s" % (bi, err.strip()[:200]))
    try:
        text = out.decode("utf-8")
    except UnicodeDecodeError:
        raise Incomplete("the boot.img listing is not UTF-8")
    files = []
    for line in text.split("\n"):
        if not line:
            continue
        if not line.startswith("::/"):
            raise Incomplete("boot.img listing line not understood: %r" % line[:120])
        name = line[3:]
        if name.endswith("/"):
            continue
        if not BOOT_NAME.match(name) or ".." in name.split("/"):
            raise Incomplete("a boot.img file name outside [A-Za-z0-9._/-]: %r" % name[:120])
        files.append(name)
    out = {}
    for name in sorted(files):
        kind = next((k for rx, k in BOOT_KINDS if rx.match(name)), None)
        if kind is None:
            raise Incomplete("boot.img file %s is of no known kind" % name)   # rule 6
        rc, data, err = tool(["mcopy", "-n", "-i", bi, "::/" + name, "-"], "reading boot.img")
        if rc != 0:
            raise EnvError("mcopy could not read %s from boot.img: %s" % (name, err.strip()[:200]))
        out[name] = (kind, data)
    return out


# ---- the SBOM --------------------------------------------------------------------------------------------------------

def build(a, work):
    sq, bi = a["--rootfs"], a["--bootimg"]
    files, links = list_rootfs(sq)
    root = extract_rootfs(sq, files, work)
    # stamp (rule 7)
    stamp = {}
    st = read_text(root, "etc/batman-build")
    if st is None:
        raise Incomplete("no etc/batman-build")
    for line in st.split("\n"):
        if "=" in line:
            k, v = line.split("=", 1)
            stamp[k.strip()] = v.strip()
    for k in STAMP_KEYS:
        if not stamp.get(k):
            raise Incomplete("etc/batman-build has no %s" % k)
    if not re.match(r"^\d{4}-\d\d-\d\d$", stamp["BATMAN_BUILD_DATE"]):
        raise Incomplete("BATMAN_BUILD_DATE %r is not YYYY-MM-DD" % stamp["BATMAN_BUILD_DATE"])
    pkgs = read_opkg(root)
    owner = {}
    for name, p in pkgs.items():
        for f in p["owned"]:
            owner.setdefault(f, name)
    # rule 4: every regular file is owned by a package or on the allow list
    for rel in files:
        if rel in owner or rel in STAMPED:
            continue
        if rel.startswith("usr/lib/opkg/lists/") and "/" not in rel[len("usr/lib/opkg/lists/"):]:
            continue
        m = re.match(r"^usr/lib/opkg/info/([^/]+)\.[^./]+$", rel)
        if m and m.group(1) in pkgs:
            continue
        raise Incomplete("regular file %s belongs to no package and is not on the allow list" % rel)
    # rule 5: Go programs
    goprogs = {}
    for rel in sorted(files):
        data = read_nofollow(os.path.join(root, rel))
        if data[:4] != b"\x7fELF" or GO_MAGIC not in data:
            continue
        if rel not in owner:
            raise Incomplete("Go program %s belongs to no package" % rel)
        ver, lines = go_buildinfo(data, rel)
        goprogs[rel] = (ver, lines, owner[rel])
    if not goprogs:
        raise Incomplete("no Go program in the image")
    if "--go-list" in a:
        gl = read_go_list(a["--go-list"])
        mine = {k: (v[0], mod_lines(v[1])) for k, v in goprogs.items()}
        if set(gl) != set(mine):
            raise Incomplete("--go-list names other programs (only there: %s; only in the image: %s)"
                             % (sorted(set(gl) - set(mine))[:3], sorted(set(mine) - set(gl))[:3]))
        for k in sorted(mine):
            if gl[k] != mine[k]:
                raise Incomplete("--go-list disagrees with the image about %s" % k)
    # boot.img (rule 6)
    boot = read_boot(bi)
    kver = None
    for name, (kind, data) in boot.items():
        if name == "kernel8.img":
            m = re.search(rb"Linux version (\d+\.\d+\.\d+)", data)
            if not m:
                raise Incomplete("kernel8.img carries no 'Linux version'")
            kver = m.group(1).decode()
    if kver is None:
        raise Incomplete("boot.img has no kernel8.img")
    moddirs = {rel.split("/")[2] for rel in files if rel.startswith("lib/modules/") and rel.count("/") >= 3}
    if moddirs != {kver}:
        raise Incomplete("kernel8.img is Linux %s but the rootfs has lib/modules/%s" % (kver, sorted(moddirs)))
    gpu = set()
    for name, (kind, data) in boot.items():
        if re.match(r"^start4[a-z]*\.elf$", name):
            m = re.search(rb"VC_BUILD_ID_VERSION: ([0-9a-f]{40})", data)
            if not m:
                raise Incomplete("%s carries no VC_BUILD_ID_VERSION" % name)
            gpu.add(m.group(1).decode())
    if len(gpu) != 1:
        raise Incomplete("the start4 files carry %d different GPU firmware versions" % len(gpu))
    gpu = gpu.pop()

    sq_sha, bi_sha = sha_file(sq), sha_file(bi)
    comps, deps = [], []
    for name, p in sorted(pkgs.items()):
        c = {"type": "library", "bom-ref": "opkg:" + name, "name": name, "version": p["version"],
             "purl": "pkg:generic/openwrt/%s@%s" % (name, p["version"])}
        if p["cpe"]:
            c["cpe"] = p["cpe"]
        if p["license"]:
            c["licenses"] = [{"expression": p["license"]}] if re.match(r"^[A-Za-z0-9.+ ()-]+$", p["license"]) else \
                [{"license": {"name": p["license"]}}]
        comps.append(c)
        deps.append({"ref": "opkg:" + name, "dependsOn": ["opkg:" + d for d in p["resolved"]]})
    comps.append({"type": "operating-system", "bom-ref": "linux", "name": "linux", "version": kver,
                  "cpe": "cpe:2.3:o:linux:linux_kernel:%s:*:*:*:*:*:*:*" % kver})
    comps.append({"type": "firmware", "bom-ref": "raspberrypi-firmware", "name": "raspberrypi-firmware",
                  "version": gpu})
    gover = set()
    modrefs = {}
    for rel, (ver, lines, own) in sorted(goprogs.items()):
        gover.add(ver)
        ref = "go-program:" + rel
        mods = go_modules(lines, rel)
        on = ["golang:stdlib@" + ver]
        for m in mods:
            r = "golang:%s@%s" % (m["path"], m["version"])
            modrefs[r] = m
            on.append(r)
        comps.append({"type": "application", "bom-ref": ref, "name": rel, "version": ver,
                      "properties": [{"name": "batman:opkg-package", "value": own}]})
        deps.append({"ref": ref, "dependsOn": sorted(set(on))})
    for ver in sorted(gover):
        comps.append({"type": "library", "bom-ref": "golang:stdlib@" + ver, "name": "stdlib", "version": ver,
                      "purl": "pkg:golang/stdlib@" + ver})
    for r, m in sorted(modrefs.items()):
        c = {"type": "library", "bom-ref": r, "name": m["path"], "version": m["version"],
             "purl": "pkg:golang/%s@%s" % (m["path"], m["version"])}
        if "replace" in m:
            c["properties"] = [{"name": "batman:go-replace", "value": m["replace"]}]
        comps.append(c)
    for name, (kind, data) in sorted(boot.items()):
        comps.append({"type": "file", "bom-ref": "boot:" + name, "name": "boot:" + name,
                      "hashes": [{"alg": "SHA-256", "content": hashlib.sha256(data).hexdigest()}],
                      "properties": [{"name": "batman:boot-kind", "value": kind}]})
    for rel, target in sorted(links.items()):
        if WILDCARD & set(rel):
            comps.append({"type": "file", "bom-ref": "link:" + rel, "name": rel,
                          "properties": [{"name": "batman:link-target", "value": target}]})
    deps.sort(key=lambda d: d["ref"])
    comps.sort(key=lambda c: c["bom-ref"])
    seed = hashlib.sha256(("%s\n%s\n%s\n" % (sq_sha, bi_sha, a["--batman-commit"])).encode()).hexdigest()
    serial = "urn:uuid:%s-%s-5%s-8%s-%s" % (seed[:8], seed[8:12], seed[13:16], seed[17:20], seed[20:32])
    bom = {
        "bomFormat": "CycloneDX", "specVersion": "1.6", "serialNumber": serial, "version": 1,
        "metadata": {
            "timestamp": stamp["BATMAN_BUILD_DATE"] + "T00:00:00Z",
            "tools": {"components": [{"type": "application", "name": "image_sbom.py",
                                      "version": a["--batman-commit"]}]},
            "component": {
                "type": "firmware", "bom-ref": "image", "name": "batman-" + stamp["BATMAN_BOARD"],
                "version": stamp["BATMAN_VERSION"], "hashes": [{"alg": "SHA-256", "content": sq_sha}],
                "properties": [{"name": "batman:" + k[len("BATMAN_"):].lower(), "value": stamp[k]}
                               for k in sorted(stamp) if k.startswith("BATMAN_")],
                "components": [{"type": "file", "bom-ref": "boot.img", "name": "boot.img",
                                "hashes": [{"alg": "SHA-256", "content": bi_sha}]}],
            },
        },
        "components": comps,
        "dependencies": [{"ref": "image", "dependsOn": sorted(c["bom-ref"] for c in comps
                                                              if c["bom-ref"].startswith(("opkg:", "linux", "raspberrypi")))}] + deps,
        "compositions": [{"aggregate": "incomplete", "assemblies": ["image"]}],
    }
    return (json.dumps(bom, sort_keys=True, separators=(",", ":"), ensure_ascii=True) + "\n").encode("ascii")


def main(argv):
    for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
        signal.signal(s, on_signal)
    work = None
    try:
        a = parse_args(argv)
        check_tools()
        work = tempfile.mkdtemp(prefix="image-sbom-")
        out = build(a, work)
        try:
            sys.stdout.buffer.write(out)
            sys.stdout.buffer.flush()
        except BrokenPipeError:
            raise Incomplete("stdout was closed before the SBOM was written")
        return 0
    except EnvError as e:
        sys.stderr.write(PFX + str(e) + "\n")
        return 2
    except (Incomplete, Interrupted) as e:
        sys.stderr.write(PFX + str(e) + "\n")
        return 1
    except Exception as e:   # never a traceback: an unexpected state is a refusal, not a pass
        sys.stderr.write(PFX + "unexpected %s: %s\n" % (e.__class__.__name__, str(e)[:200]))
        return 1
    finally:
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        stop_children()
        if work:
            shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    rc = main(sys.argv[1:])
    try:
        sys.stdout.flush()
    except BrokenPipeError:
        pass
    # a closed stdout must not turn into a traceback at interpreter exit
    try:
        os.dup2(os.open(os.devnull, os.O_WRONLY), 1)
    except OSError:
        pass
    sys.exit(rc)
