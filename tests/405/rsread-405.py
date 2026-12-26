#!/usr/bin/env python3
"""tests/405/rsread-405.py — #405 B group: the memory-safe reader scripts/lib/rsread.py (rows B-I1, B-I2, B-I4).

The signing computer reads a few fixed paths out of CI release files (a squashfs rootfs and a FAT16 boot.img). It
must do that without C tools (unsquashfs, mtools) and refuse every ambiguity a crafted image could use to make the
reader see something other than what the node will see. This test builds images with the real tools (mksquashfs,
mkfs.fat, mcopy), uses the real tools as the oracle (unsquashfs -cat, mdir -/ -b, mtype) and patches bytes for the
hostile vectors.

Contract fixed here (written BEFORE the code, global rule):
  import rsread  (scripts/lib/rsread.py; Python standard library only)
  rsread.Refused(Exception)                       — every refusal: format error, limit, ambiguity, unsupported
  rsread.squash_read(image_path, inner_path)      -> bytes of a regular file, or None when the path does not exist;
                                                     Refused when the last component is not a regular file, when an
                                                     intermediate component is not a directory, and for any format
                                                     problem anywhere on the way
  rsread.fat_list(image_path)                     -> list of lines exactly as `mdir -/ -b -i <img> ::` prints them
                                                     (directories end with "/"); Refused for any inconsistency in
                                                     the whole image
  rsread.fat_read(image_path, inner_path)         -> bytes, or None when absent; case-insensitive lookup; Refused for
                                                     any inconsistency in the whole image
  limits: a file over 1 MiB, a block over the superblock block size or over 1 MiB -> Refused (while decompressing)
  never writes to disk, never runs another program
Run in WSL / CI (needs mksquashfs, unsquashfs, mkfs.fat, mcopy, mdir, mtype, mlabel). Zero cases run = FAIL.
RSREAD_REAL_PAYLOAD=<…ab-payload.tar.gz> adds the real-rootfs case (B-I1f); without it that case is a SKIP with
its reason, and a SKIP is never a PASS.
"""
import hashlib
import os
import shutil
import stat
import struct
import subprocess
import sys
import tarfile
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
LIB = os.path.join(ROOT, "scripts", "lib")
results = []   # (row, name, ok, why)
skips = []


def rec(row, name, ok, why=""):
    results.append((row, name, ok, why))


def sh(*a, **kw):
    return subprocess.run(a, check=True, capture_output=True, **kw)


def load():
    sys.path.insert(0, LIB)
    try:
        import rsread  # noqa: F401
        return rsread
    except Exception as x:  # noqa: BLE001 — on main the module does not exist: every case FAILs (negative control)
        return x


R = load()


def call(fn, *a):
    """('ok', value) | ('refused', msg) | ('error', repr) — anything but Refused is an 'error' (a crash is never a
    refusal the design promised)."""
    if isinstance(R, Exception):
        return ("error", "rsread not importable: %r" % R)
    try:
        return ("ok", getattr(R, fn)(*a))
    except getattr(R, "Refused") as x:
        return ("refused", str(x))
    except Exception as x:  # noqa: BLE001
        return ("error", repr(x))


def expect_bytes(row, name, fn, img, path, want):
    k, v = call(fn, img, path)
    rec(row, name, k == "ok" and v == want, "%s %s" % (k, (v[:80] if isinstance(v, (bytes, str)) else v)) if not (k == "ok" and v == want) else "")


def expect_none(row, name, fn, img, path):
    k, v = call(fn, img, path)
    rec(row, name, k == "ok" and v is None, "" if (k == "ok" and v is None) else "%s %r" % (k, v))


def expect_refused(row, name, fn, *a):
    k, v = call(fn, *a)
    rec(row, name, k == "refused", "" if k == "refused" else "%s %r" % (k, v if not isinstance(v, bytes) else v[:40]))


# ---------------------------------------------------------------- squashfs fixtures

SB = struct.Struct("<IIIIIHHHHHHQQQQQQQQ")   # superblock (squashfs 4.0), 96 bytes


def tree(t):
    """The source tree every squashfs fixture is made from."""
    d = os.path.join(t, "src")
    os.makedirs(os.path.join(d, "etc"))
    os.makedirs(os.path.join(d, "usr/share/batman"))
    os.makedirs(os.path.join(d, "a/b/c"))
    os.makedirs(os.path.join(d, "big"))
    os.makedirs(os.path.join(d, "zz"))
    w = lambda p, b: open(os.path.join(d, p), "wb").write(b)  # noqa: E731
    w("etc/batman-build", b"BATMAN_VERSION=2.0.2-rel.1+aaaaaaa.fwbbbbbbb\nBATMAN_CHANNEL=rel\n")
    w("usr/share/batman/release-root.pub", b"04" + b"ab" * 64 + b"\n")
    w("usr/share/batman/empty", b"")
    w("a/b/c/deep.txt", b"deep\n")
    rnd = hashlib.sha256(b"seed").digest()
    blob = b"".join(hashlib.sha256(rnd + i.to_bytes(4, "big")).digest() for i in range(9600))   # 300 KiB, random
    w("multi.bin", blob[:300 * 1024 + 123])                     # several 128 KiB blocks + a fragment tail
    w("sparse.bin", b"\0" * (256 * 1024) + b"tail\n")            # whole zero blocks -> sparse
    w("toolarge.bin", (b"0123456789abcdef" * 65537)[: 1024 * 1024 + 1])
    for i in range(600):                                          # a large directory -> extended dir inode, index
        w("big/entry-%04d-padding-padding" % i, b"%d\n" % i)
    w("zz/zzentry1", b"one\n")
    w("zz/zzentry2", b"two\n")
    os.symlink("deep.txt", os.path.join(d, "a/b/c/link"))
    os.symlink("a", os.path.join(d, "dlink"))
    os.mkfifo(os.path.join(d, "a/fifo"))
    return d


def mksq(t, src, name, *opts):
    out = os.path.join(t, name)
    sh("mksquashfs", src, out, "-noappend", "-quiet", "-all-root", "-no-xattrs", "-b", "131072",
       "-p", "a/dev c 644 0 0 1 3", *opts)
    return out


def oracle_cat(img, path):
    p = subprocess.run(["unsquashfs", "-cat", img, path], capture_output=True)
    return p.stdout if p.returncode == 0 else None


FILES = ["etc/batman-build", "usr/share/batman/release-root.pub", "usr/share/batman/empty", "a/b/c/deep.txt",
         "multi.bin", "sparse.bin", "big/entry-0599-padding-padding", "zz/zzentry1"]


def squash_cases(t, src):
    imgs = {
        "B-I1a": ("xz", mksq(t, src, "xz.sq", "-comp", "xz")),
        "B-I1b": ("gzip", mksq(t, src, "gz.sq", "-comp", "gzip")),
        "B-I1c": ("uncompressed", mksq(t, src, "raw.sq", "-noI", "-noD", "-noF", "-noX")),
    }
    for row, (lab, img) in imgs.items():
        for f in FILES:
            want = oracle_cat(img, f)
            if want is None:
                rec(row, "%s oracle reads %s" % (lab, f), False, "unsquashfs -cat failed: fixture broken")
                continue
            expect_bytes(row if f not in ("sparse.bin",) else "B-I1d", "%s %s = unsquashfs -cat" % (lab, f),
                         "squash_read", img, f, want)
    xz = imgs["B-I1a"][1]
    expect_bytes("B-I1e", "xz: last entry of a 600-entry directory (extended dir inode)", "squash_read", xz,
                 "big/entry-0599-padding-padding", b"599\n")
    expect_bytes("B-I1e", "xz: first entry of the same directory", "squash_read", xz,
                 "big/entry-0000-padding-padding", b"0\n")
    # not found vs refused
    expect_none("B-I2a", "missing file -> None", "squash_read", xz, "etc/no-such-file")
    expect_none("B-I2a", "missing directory on the way -> None", "squash_read", xz, "nodir/file")
    expect_refused("B-I2b", "last component a symlink -> refused", "squash_read", xz, "a/b/c/link")
    expect_refused("B-I2b", "last component a directory -> refused", "squash_read", xz, "a/b")
    expect_refused("B-I2b", "last component a fifo -> refused", "squash_read", xz, "a/fifo")
    expect_refused("B-I2b", "last component a device -> refused", "squash_read", xz, "a/dev")
    expect_refused("B-I2c", "intermediate symlink (dlink/b/c/deep.txt) -> refused, not None", "squash_read", xz,
                   "dlink/b/c/deep.txt")
    expect_refused("B-I2c", "intermediate regular file (etc/batman-build/x) -> refused", "squash_read", xz,
                   "etc/batman-build/x")
    expect_refused("B-I2h", "file over 1 MiB -> refused", "squash_read", xz, "toolarge.bin")
    # compressor options and unsupported compressors
    bcj = mksq(t, src, "bcj.sq", "-comp", "xz", "-Xbcj", "x86")
    expect_refused("B-I2d", "xz with compressor options (-Xbcj x86) -> refused", "squash_read", bcj, "etc/batman-build")
    for comp in ("lz4", "zstd", "lzo"):
        try:
            img = mksq(t, src, comp + ".sq", "-comp", comp)
        except subprocess.CalledProcessError:
            skips.append(("B-I2e", "mksquashfs here has no %s" % comp))
            continue
        expect_refused("B-I2e", "%s compression -> refused" % comp, "squash_read", img, "etc/batman-build")
    # superblock lies
    raw = open(xz, "rb").read()
    sb = list(SB.unpack_from(raw, 0))

    def patched(name, idx, val):
        b = bytearray(raw)
        s = list(sb)
        s[idx] = val
        SB.pack_into(b, 0, *s)
        p = os.path.join(t, name)
        open(p, "wb").write(bytes(b))
        return p
    expect_refused("B-I2f", "inode table start beyond the file -> refused", "squash_read",
                   patched("sb-inode.sq", 15, len(raw) + 4096), "etc/batman-build")
    expect_refused("B-I2f", "directory table start beyond the file -> refused", "squash_read",
                   patched("sb-dir.sq", 16, len(raw) + 4096), "etc/batman-build")
    expect_refused("B-I2f", "block size not a power of two -> refused", "squash_read",
                   patched("sb-bs3.sq", 3, 131072 + 4096), "multi.bin")
    expect_refused("B-I2f", "block size 2 MiB (over 1 MiB) -> refused", "squash_read",
                   patched("sb-bs2m.sq", 3, 2 * 1024 * 1024), "multi.bin")
    expect_refused("B-I2f", "bad magic -> refused", "squash_read", patched("sb-magic.sq", 0, 0x12345678),
                   "etc/batman-build")
    # unsorted / duplicate directory entries: patch names in the uncompressed image's directory table
    rawimg = imgs["B-I1c"][1]
    rb = open(rawimg, "rb").read()
    s2 = SB.unpack_from(rb, 0)
    lo, hi = s2[16], s2[17] if s2[17] != 0xFFFFFFFFFFFFFFFF else len(rb)   # directory table .. fragment table
    region = rb[lo:hi]
    i1, i2 = region.find(b"zzentry1"), region.find(b"zzentry2")
    if i1 < 0 or i2 < 0 or region.count(b"zzentry1") != 1 or region.count(b"zzentry2") != 1:
        rec("B-I2g", "fixture: both names found once in the uncompressed directory table", False,
            "found %d / %d" % (region.count(b"zzentry1"), region.count(b"zzentry2")))
    else:
        uns = bytearray(rb)
        uns[lo + i1:lo + i1 + 8], uns[lo + i2:lo + i2 + 8] = b"zzentry2", b"zzentry1"
        p = os.path.join(t, "unsorted.sq")
        open(p, "wb").write(bytes(uns))
        expect_refused("B-I2g", "directory entries out of order -> refused", "squash_read", p, "zz/zzentry1")
        dup = bytearray(rb)
        dup[lo + i2:lo + i2 + 8] = b"zzentry1"
        p = os.path.join(t, "dup.sq")
        open(p, "wb").write(bytes(dup))
        expect_refused("B-I2g", "duplicate directory entry names -> refused", "squash_read", p, "zz/zzentry1")
    # decompression bomb: a block whose xz stream decompresses past the block size
    bomb_case(t)


def bomb_case(t):
    import lzma
    d = os.path.join(t, "bombsrc")
    os.makedirs(d)
    pat = (b"compressible-but-not-trivially-%04d\n" % 7) * 200
    open(os.path.join(d, "f"), "wb").write(pat[:4096])
    img = os.path.join(t, "bomb.sq")
    sh("mksquashfs", d, img, "-noappend", "-quiet", "-all-root", "-no-xattrs", "-b", "4096", "-comp", "xz",
       "-no-fragments")
    raw = bytearray(open(img, "rb").read())
    # the data block is the first xz stream after the superblock
    at = raw.find(b"\xfd7zXZ\x00", 96)
    end = raw.find(b"YZ", at) + 2 if at >= 0 else -1
    if at < 0 or end <= at:
        rec("B-I2h", "fixture: data block found", False, "no xz stream")
        return
    n = end - at
    big = lzma.compress(b"\0" * 8192, format=lzma.FORMAT_XZ, check=lzma.CHECK_CRC32)
    if len(big) > n:
        rec("B-I2h", "fixture: bomb stream fits the original block", False, "%d > %d" % (len(big), n))
        return
    pad = n - len(big)
    if pad % 4:
        rec("B-I2h", "fixture: padding is a multiple of 4", False, "pad %d" % pad)
        return
    raw[at:end] = big + b"\0" * pad     # xz stream padding (null bytes, multiple of 4) keeps the stored size
    p = os.path.join(t, "bomb2.sq")
    open(p, "wb").write(bytes(raw))
    expect_refused("B-I2h", "a 4096-byte block that decompresses to 8192 bytes -> refused", "squash_read", p, "f")


# ---------------------------------------------------------------- FAT fixtures

def mkfat(t, name):
    src = os.path.join(t, name + "-src")
    os.makedirs(os.path.join(src, "overlays"))
    w = lambda p, b: open(os.path.join(src, p), "wb").write(b)  # noqa: E731
    w("config.txt", b"[boot_partition=1]\ncmdline=cmdline-a.txt\n")
    w("cmdline-a.txt", b"console=tty1 root=PARTUUID=x batman_slot=A\n")
    w("cmdline-b.txt", b"console=tty1 root=PARTUUID=y batman_slot=B\n")
    w("bcm2711-rpi-4-b.dtb", os.urandom(40000))
    w("kernel8.img", os.urandom(300000))             # many clusters
    w("a.txt", b"a\n")
    w("b.txt", b"b\n")
    w("overlays/README", b"readme\n")
    w("overlays/disable-bt.dtbo", os.urandom(3000))
    img = os.path.join(t, name + ".img")
    sh("mkfs.fat", "-C", "-F", "16", "-S", "512", "-s", "4", "-n", "BOOTIMG", img, str(48 * 1024))
    env = dict(os.environ, MTOOLS_SKIP_CHECK="1")
    subprocess.run(["mcopy", "-s", "-i", img] + [os.path.join(src, x) for x in sorted(os.listdir(src))] + ["::/"],
                   check=True, capture_output=True, env=env)
    return img


def mdir_lines(img):
    p = subprocess.run(["mdir", "-/", "-b", "-i", img, "::"], capture_output=True,
                       env=dict(os.environ, MTOOLS_SKIP_CHECK="1"))
    return p.stdout.decode().splitlines() if p.returncode == 0 else None


def mtype(img, path):
    p = subprocess.run(["mtype", "-i", img, "::/" + path], capture_output=True,
                       env=dict(os.environ, MTOOLS_SKIP_CHECK="1"))
    return p.stdout if p.returncode == 0 else None


class Fat:
    """Just enough FAT16 layout to place the hostile patches (the test's own parser; the reader under test must
    not share it)."""
    def __init__(self, raw):
        self.raw = bytearray(raw)
        bps, spc, rsv, nfat, nroot = struct.unpack_from("<HBHBH", raw, 11)
        spf = struct.unpack_from("<H", raw, 22)[0]
        self.bps, self.spc, self.rsv, self.nfat, self.nroot, self.spf = bps, spc, rsv, nfat, nroot, spf
        self.fat0 = rsv * bps
        self.fatlen = spf * bps
        self.root = self.fat0 + nfat * self.fatlen
        self.data = self.root + nroot * 32

    def entries(self):
        for i in range(self.nroot):
            off = self.root + 32 * i
            e = self.raw[off:off + 32]
            if e[0] == 0:
                break
            yield off, e

    def sfn(self, name83):
        for off, e in self.entries():
            if e[11] != 0x0F and bytes(e[0:11]) == name83:
                return off
        raise KeyError(name83)

    def lfn_before(self, sfn_off):
        off = sfn_off - 32
        return off if self.raw[off + 11] == 0x0F else None

    def fat_entry(self, n, val=None, which=0):
        o = self.fat0 + which * self.fatlen + 2 * n
        if val is None:
            return struct.unpack_from("<H", self.raw, o)[0]
        struct.pack_into("<H", self.raw, o, val)

    def both(self, n, val):
        for k in range(self.nfat):
            self.fat_entry(n, val, k)


def fat_cases(t):
    img = mkfat(t, "boot")
    want = mdir_lines(img)
    if not want:
        rec("B-I4a", "fixture: mdir lists the image", False, "mdir failed")
        return
    k, v = call("fat_list", img)
    rec("B-I4a", "fat_list = mdir -/ -b (%d lines)" % len(want), k == "ok" and v == want,
        "" if (k == "ok" and v == want) else "%s %r" % (k, v if k != "ok" else [x for x in v if x not in want][:3]))
    for f in ("config.txt", "cmdline-a.txt", "kernel8.img", "overlays/README", "overlays/disable-bt.dtbo"):
        m = mtype(img, f)
        expect_bytes("B-I4b", "fat_read %s = mtype" % f, "fat_read", img, f, m)
    expect_bytes("B-I4b", "fat_read is case-insensitive (CONFIG.TXT)", "fat_read", img, "CONFIG.TXT",
                 mtype(img, "config.txt"))
    expect_none("B-I4b", "fat_read of a missing file -> None", "fat_read", img, "no-such.txt")
    raw = open(img, "rb").read()

    def vec(name, fn):
        f = Fat(raw)
        why = fn(f)
        p = os.path.join(t, name + ".img")
        open(p, "wb").write(bytes(f.raw))
        if bytes(f.raw) == raw:
            rec("B-I4c", "fixture %s changed the image" % name, False, "no change")
            return
        expect_refused("B-I4c", "%s -> fat_list refused" % why, "fat_list", p)
        expect_refused("B-I4c", "%s -> fat_read refused" % why, "fat_read", p, "config.txt")

    def fat2_differs(f):
        o = f.fat0 + f.fatlen + 2 * 3
        f.raw[o] ^= 0xFF
        return "the two FATs differ"

    def dup_sfn(f):
        o = f.sfn(b"B       TXT")
        f.raw[o:o + 11] = b"A       TXT"
        return "two entries with the same 8.3 name"

    def lfn_checksum(f):
        o = f.lfn_before(f.sfn(b"CMDLIN~1TXT"))
        f.raw[o + 13] ^= 0x5A
        return "LFN checksum does not match its 8.3 entry"

    def orphan_lfn(f):
        o = f.sfn(b"CMDLIN~1TXT")
        f.raw[o] = 0xE5                    # the 8.3 entry deleted, its LFN entries left
        return "orphan LFN entries"

    def loop(f):
        o = f.sfn(b"KERNEL8 IMG")
        first = struct.unpack_from("<H", f.raw, o + 26)[0]
        n = first
        while f.fat_entry(n) < 0xFFF8:
            n = f.fat_entry(n)
        f.both(n, first)
        return "cluster chain loops"

    def cross(f):
        a = f.sfn(b"A       TXT")
        b = f.sfn(b"B       TXT")
        f.raw[b + 26:b + 28] = f.raw[a + 26:a + 28]
        return "two files share a cluster (cross-link)"

    def size_mismatch(f):
        o = f.sfn(b"KERNEL8 IMG")
        size = struct.unpack_from("<I", f.raw, o + 28)[0]
        struct.pack_into("<I", f.raw, o + 28, size + 64 * 1024)
        return "file size longer than its cluster chain"

    def out_of_range(f):
        o = f.sfn(b"A       TXT")
        struct.pack_into("<H", f.raw, o + 26, 0xFFF0)
        return "first cluster out of range"

    def past_last(f):
        tot = struct.unpack_from("<H", f.raw, 19)[0] or struct.unpack_from("<I", f.raw, 32)[0]
        nclus = (tot * f.bps - f.data) // (f.bps * f.spc)
        if (nclus + 2) * 2 + 2 > f.fatlen:
            raise KeyError("FAT has no slack past the last cluster")
        o = f.sfn(b"A       TXT")
        struct.pack_into("<H", f.raw, o + 26, nclus + 2)   # inside the FAT table, past the last data cluster
        return "first cluster just past the last data cluster"

    for name, fn in (("pastlast", past_last), ("fat2", fat2_differs), ("dupsfn", dup_sfn), ("lfncsum", lfn_checksum),
                     ("orphan", orphan_lfn), ("loop", loop), ("cross", cross), ("size", size_mismatch),
                     ("oor", out_of_range)):
        try:
            vec(name, fn)
        except KeyError as x:
            rec("B-I4c", "fixture %s finds its entry" % name, False, "missing %r" % (x,))


# ---------------------------------------------------------------- no disk writes, no programs

def isolation_case(t, img):
    """B-I2i: run the reader in a child with a PATH whose only `unsquashfs` leaves a mark, and an empty TMPDIR."""
    fake = os.path.join(t, "fakebin")
    os.makedirs(fake)
    mark = os.path.join(t, "MARK")
    for tool in ("unsquashfs", "mdir", "mcopy", "mtype", "sh", "bash"):
        p = os.path.join(fake, tool)
        open(p, "w").write("#!/bin/sh\ntouch %s\nexit 1\n" % mark)
        os.chmod(p, 0o755)
    tmp = os.path.join(t, "emptytmp")
    os.makedirs(tmp)
    code = ("import sys; sys.path.insert(0, %r); import rsread; "
            "print(rsread.squash_read(%r, 'etc/batman-build') is not None)") % (LIB, img)
    p = subprocess.run([sys.executable, "-I", "-c", code], capture_output=True,
                       env={"PATH": fake, "TMPDIR": tmp, "HOME": tmp})
    ok = p.returncode == 0 and p.stdout.strip() == b"True" and not os.path.exists(mark) and not os.listdir(tmp)
    rec("B-I2i", "reads with no other program and no temp file", ok,
        "" if ok else "rc %d out %r err %r mark %s tmp %r" % (p.returncode, p.stdout[:60], p.stderr[-200:],
                                                              os.path.exists(mark), os.listdir(tmp)))


def real_case(t):
    pl = os.environ.get("RSREAD_REAL_PAYLOAD", "")
    if not pl or not os.path.isfile(pl):
        skips.append(("B-I1f", "no real release payload (RSREAD_REAL_PAYLOAD); the real-rootfs case did not run"))
        return
    d = os.path.join(t, "real")
    os.makedirs(d)
    with tarfile.open(pl, "r:gz") as tf:
        m = tf.getmember("root.squashfs")
        if not m.isfile():
            rec("B-I1f", "payload holds a regular root.squashfs", False, "not a file")
            return
        with open(os.path.join(d, "root.squashfs"), "wb") as fo:
            shutil.copyfileobj(tf.extractfile(m), fo)
    img = os.path.join(d, "root.squashfs")
    for f in ("etc/batman-build", "usr/share/batman/eeprom-verified", "usr/share/batman/ab-layout",
              "usr/lib/opkg/info/dockerd.control"):
        want = oracle_cat(img, f)
        if want is None:
            skips.append(("B-I1f", "%s not in this rootfs" % f))
            continue
        expect_bytes("B-I1f", "real rootfs %s = unsquashfs -cat" % f, "squash_read", img, f, want)


def main():
    for tool in ("mksquashfs", "unsquashfs", "mkfs.fat", "mcopy", "mdir", "mtype"):
        if not shutil.which(tool):
            print("rsread-405: NOTHING TO CHECK: %s missing" % tool)
            sys.exit(2)
    t = tempfile.mkdtemp(prefix="rsread-405.")
    try:
        src = tree(t)
        squash_cases(t, src)
        fat_cases(t)
        isolation_case(t, os.path.join(t, "xz.sq"))
        real_case(t)
    finally:
        shutil.rmtree(t, ignore_errors=True)
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    for row, why in skips:
        print("SKIP %s %s" % (row, why))
    if skips:
        print("SKIP-REASON: %d case(s) not run (see the SKIP lines); a SKIP is not a PASS" % len(skips))
    print("rsread-405: %d pass, %d fail, %d run, %d skipped" % (len(results) - len(bad), len(bad), len(results),
                                                                len(skips)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
