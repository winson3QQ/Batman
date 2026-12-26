"""rsread.py — read a few fixed paths out of a squashfs rootfs or a FAT boot image without C tools (#405 B group).

The signing tool reads the release files CI produced. They are input from outside, and the computer that reads
them holds the release key, so the reading is done here, in Python, never by unsquashfs or mtools (rule of 2:
untrusted input, memory-safe code). Every ambiguity a crafted image could use to make this reader see something other
than what a node sees is a refusal, never a guess. Nothing is written to disk and no other program runs.

  squash_read(image, path) -> bytes | None     regular file contents; None when the path does not exist
  fat_list(image)          -> [str]            lines exactly as `mdir -/ -b -i <image> ::` prints them
  fat_read(image, path)    -> bytes | None     case-insensitive lookup
  Refused                                      every refusal (format, limit, ambiguity, unsupported feature)

Contract and tests: tests/405/rsread-405.py. Decompression is done by the Python bindings of zlib and liblzma; the
caller must only pass bytes whose hashes an attestation already bound (the signing tool's order guarantees it).
"""
import lzma
import struct
import zlib

MAX_FILE = 1 << 20          # one file read from an image, either format
MAX_BLOCK = 1 << 20         # squashfs data block (the format allows up to 1 MiB)
META = 8192                 # squashfs metadata block, decompressed
MAX_LISTING = 1 << 20       # one squashfs directory listing
MAX_DEPTH = 32              # path components / FAT directory depth
MAX_FAT_ENTRIES = 65536     # directory entries walked in a FAT image


class Refused(Exception):
    pass


def _refuse(msg):
    raise Refused(msg)


class _File:
    def __init__(self, path):
        self.f = open(path, "rb")
        self.f.seek(0, 2)
        self.size = self.f.tell()

    def read(self, off, n):
        if off < 0 or n < 0 or off + n > self.size:
            _refuse("read [%d, +%d) is outside the image (%d bytes)" % (off, n, self.size))
        self.f.seek(off)
        b = self.f.read(n)
        if len(b) != n:
            _refuse("short read")
        return b

    def close(self):
        self.f.close()


# ------------------------------------------------------------------------------------------------ squashfs 4.0

_SB = struct.Struct("<IIIIIHHHHHHQQQQQQQQ")
_GZIP, _XZ = 1, 4
_F_COMPRESSOR_OPTIONS = 0x0400
_NONE = 0xFFFFFFFFFFFFFFFF
_DIR, _FILE, _SYMLINK, _LDIR, _LFILE = 1, 2, 3, 8, 9


class _Squash:
    def __init__(self, path):
        self.io = _File(path)
        if self.io.size < _SB.size:
            _refuse("not a squashfs image (too short)")
        (magic, self.inodes, _mt, bs, self.frag_count, comp, blog, flags, _nids, major, minor, self.root,
         used, _idt, _xt, self.inode_t, self.dir_t, self.frag_t, _et) = _SB.unpack(self.io.read(0, _SB.size))
        if magic != 0x73717368:
            _refuse("bad squashfs magic")
        if (major, minor) != (4, 0):
            _refuse("squashfs %d.%d, only 4.0 is read" % (major, minor))
        if comp not in (_GZIP, _XZ):
            _refuse("compression %d is not read here (gzip and xz only)" % comp)
        if flags & _F_COMPRESSOR_OPTIONS:
            _refuse("compressor options are present (e.g. a BCJ filter): not read here")
        if bs < 4096 or bs > MAX_BLOCK or bs & (bs - 1) or (1 << blog) != bs:
            _refuse("block size %d / log %d is not a power of two in [4 KiB, 1 MiB]" % (bs, blog))
        if used > self.io.size:
            _refuse("bytes_used %d is past the end of the image" % used)
        for name, t in (("inode", self.inode_t), ("directory", self.dir_t)):
            if t < _SB.size or t >= used:
                _refuse("%s table start %d is outside the image" % (name, t))
        if self.frag_t != _NONE and (self.frag_t < _SB.size or self.frag_t >= used):
            _refuse("fragment table start %d is outside the image" % self.frag_t)
        self.used, self.bs, self.comp = used, bs, comp

    def _inflate(self, data, limit):
        try:
            if self.comp == _XZ:
                d = lzma.LZMADecompressor(format=lzma.FORMAT_XZ)
                out = d.decompress(data, max_length=limit + 1)
                if len(out) > limit:
                    _refuse("a block decompresses past %d bytes" % limit)
                if not d.eof:
                    _refuse("truncated xz block")
                rest = d.unused_data
            else:
                d = zlib.decompressobj()
                out = d.decompress(data, limit + 1)
                if len(out) > limit:
                    _refuse("a block decompresses past %d bytes" % limit)
                if not d.eof:
                    _refuse("truncated gzip block")
                rest = d.unused_data
        except (lzma.LZMAError, zlib.error) as x:
            _refuse("block does not decompress: %s" % x)
        if rest.strip(b"\0"):
            _refuse("data after the compressed block")
        return out

    def _meta_block(self, off):
        """One metadata block at absolute offset off -> (decompressed bytes, offset of the next block)."""
        (h,) = struct.unpack("<H", self.io.read(off, 2))
        n = h & 0x7FFF
        if n == 0 or n > META:
            _refuse("metadata block size %d" % n)
        raw = self.io.read(off + 2, n)
        out = raw if h & 0x8000 else self._inflate(raw, META)
        if len(out) > META:
            _refuse("metadata block over 8 KiB")
        return out, off + 2 + n

    def _meta(self, table, block, offset, length):
        if length > MAX_LISTING:
            _refuse("metadata read of %d bytes" % length)
        off = table + block
        buf = b""
        while len(buf) < offset + length:
            if off >= self.used:
                _refuse("metadata runs past the image")
            b, off = self._meta_block(off)
            buf += b
        if offset > len(buf):
            _refuse("metadata offset outside its block")
        return buf[offset:offset + length]

    def _inode(self, ref):
        block, offset = ref >> 16, ref & 0xFFFF
        if offset >= META:
            _refuse("inode offset %d" % offset)
        head = self._meta(self.inode_t, block, offset, 16)
        (itype,) = struct.unpack("<H", head[:2])
        if itype == _DIR:
            b = self._meta(self.inode_t, block, offset, 32)
            start, _nl, size, boff, _par = struct.unpack("<IIHHI", b[16:32])
            return itype, {"start": start, "size": size, "off": boff}
        if itype == _LDIR:
            b = self._meta(self.inode_t, block, offset, 40)
            _nl, size, start, _par, _ic, boff, _x = struct.unpack("<IIIIHHI", b[16:40])
            return itype, {"start": start, "size": size, "off": boff}
        if itype in (_FILE, _LFILE):
            if itype == _FILE:
                b = self._meta(self.inode_t, block, offset, 32)
                start, frag, foff, size = struct.unpack("<IIII", b[16:32])
                hdr = 32
            else:
                b = self._meta(self.inode_t, block, offset, 56)
                start, size, _sp, _nl, frag, foff, _x = struct.unpack("<QQQIIII", b[16:56])
                hdr = 56
            if size > MAX_FILE:
                _refuse("file of %d bytes is over the %d-byte limit" % (size, MAX_FILE))
            nblk = (size + self.bs - 1) // self.bs if frag == 0xFFFFFFFF else size // self.bs
            sizes = struct.unpack("<%dI" % nblk, self._meta(self.inode_t, block, offset + hdr, 4 * nblk)[0:4 * nblk]) \
                if nblk else ()
            return itype, {"start": start, "size": size, "frag": frag, "foff": foff, "blocks": sizes}
        return itype, None

    def _listing(self, info):
        size = info["size"]
        if size < 3:
            _refuse("directory size %d" % size)
        if size == 3:
            return []
        data = self._meta(self.dir_t, info["start"], info["off"], size - 3)
        out, i, prev = [], 0, None
        while i < len(data):
            if i + 12 > len(data):
                _refuse("directory header runs past the listing")
            count, start, _ino = struct.unpack_from("<III", data, i)
            i += 12
            if count >= 256:
                _refuse("directory header with %d entries" % (count + 1))
            for _ in range(count + 1):
                if i + 8 > len(data):
                    _refuse("directory entry runs past the listing")
                off, _delta, typ, nsz = struct.unpack_from("<HhHH", data, i)
                i += 8
                name = data[i:i + nsz + 1]
                i += nsz + 1
                if len(name) != nsz + 1:
                    _refuse("directory name runs past the listing")
                if b"/" in name or b"\0" in name or name in (b".", b".."):
                    _refuse("bad directory entry name %r" % name)
                if prev is not None and not prev < name:
                    _refuse("directory entries are not strictly sorted (%r after %r)" % (name, prev))
                prev = name
                out.append((name, (start << 16) | off, typ))
        return out

    def _data(self, info):
        size, out, pos = info["size"], bytearray(), info["start"]
        for i, v in enumerate(info["blocks"]):
            want = min(self.bs, size - i * self.bs)
            n = v & 0xFFFFFF
            if n == 0:
                out += b"\0" * want
                continue
            if n > self.bs:
                _refuse("stored block of %d bytes" % n)
            raw = self.io.read(pos, n)
            pos += n
            b = raw if v & 0x1000000 else self._inflate(raw, self.bs)
            if len(b) != want:
                _refuse("data block holds %d bytes, %d expected" % (len(b), want))
            out += b
        if info["frag"] != 0xFFFFFFFF:
            tail = size - len(out)
            if self.frag_t == _NONE or info["frag"] >= self.frag_count:
                _refuse("fragment %d does not exist" % info["frag"])
            idx = info["frag"]
            (ptr,) = struct.unpack("<Q", self.io.read(self.frag_t + 8 * (idx // 512), 8))
            if ptr < _SB.size or ptr >= self.used:
                _refuse("fragment index block outside the image")
            ent = self._meta(ptr, 0, (idx % 512) * 16, 16)
            fstart, fsz, _u = struct.unpack("<QII", ent)
            n = fsz & 0xFFFFFF
            if n == 0 or n > self.bs:
                _refuse("fragment block of %d bytes" % n)
            raw = self.io.read(fstart, n)
            fb = raw if fsz & 0x1000000 else self._inflate(raw, self.bs)
            if info["foff"] + tail > len(fb):
                _refuse("file tail runs past its fragment block")
            out += fb[info["foff"]:info["foff"] + tail]
        if len(out) != size:
            _refuse("file holds %d bytes, %d expected" % (len(out), size))
        return bytes(out)

    def read(self, path):
        parts = [p.encode() for p in path.strip("/").split("/")]
        if not parts or len(parts) > MAX_DEPTH or any(p in (b"", b".", b"..") for p in parts):
            _refuse("bad path %r" % path)
        ref = self.root
        for k, name in enumerate(parts):
            itype, info = self._inode(ref)
            if itype not in (_DIR, _LDIR):
                _refuse("%s is not a directory" % b"/".join(parts[:k]).decode(errors="replace"))
            hit = [e for e in self._listing(info) if e[0] == name]
            if not hit:
                return None
            ref = hit[0][1]
        itype, info = self._inode(ref)
        if itype not in (_FILE, _LFILE):
            _refuse("%s is not a regular file (inode type %d)" % (path, itype))
        return self._data(info)


def squash_read(image, path):
    s = _Squash(image)
    try:
        return s.read(path)
    except struct.error as x:
        _refuse("malformed squashfs structure: %s" % x)
    finally:
        s.io.close()


# ------------------------------------------------------------------------------------------------ FAT12/16

def _lfn_checksum(sfn):
    s = 0
    for c in sfn:
        s = (((s & 1) << 7) + (s >> 1) + c) & 0xFF
    return s


class _Fat:
    def __init__(self, path):
        self.io = _File(path)
        b = self.io.read(0, 512)
        bps, spc, rsv, nfat, nroot, tot16, _media, spf = struct.unpack_from("<HBHBHHBH", b, 11)
        (tot32,) = struct.unpack_from("<I", b, 32)
        if bps not in (512, 1024, 2048, 4096) or spc == 0 or spc & (spc - 1) or rsv == 0 or nfat not in (1, 2):
            _refuse("not a FAT12/16 boot sector")
        if spf == 0 or nroot == 0 or (nroot * 32) % bps:
            _refuse("FAT32 or a malformed FAT boot sector")
        total = tot16 or tot32
        self.bps, self.spc, self.cb = bps, spc, bps * spc
        self.fat0 = rsv * bps
        fatlen = spf * bps
        self.root = self.fat0 + nfat * fatlen
        self.nroot = nroot
        self.data = self.root + nroot * 32
        if total * bps > self.io.size or self.data >= total * bps:
            _refuse("FAT layout is larger than the image")
        self.nclus = (total * bps - self.data) // self.cb
        if self.nclus < 1 or self.nclus >= 65525:
            _refuse("cluster count %d is not FAT12/16" % self.nclus)
        self.fat12 = self.nclus < 4085
        fats = [self.io.read(self.fat0 + k * fatlen, fatlen) for k in range(nfat)]
        if nfat == 2 and fats[0] != fats[1]:
            _refuse("the two FATs differ")
        self.fat = fats[0]
        need = (self.nclus + 2) * (3 if self.fat12 else 4) // 2
        if need > fatlen:
            _refuse("the FAT is too short for %d clusters" % self.nclus)
        self.used = set()

    def _next(self, n):
        if self.fat12:
            o = n + n // 2
            v = struct.unpack_from("<H", self.fat, o)[0]
            v = v >> 4 if n & 1 else v & 0xFFF
            eoc, bad = v >= 0xFF8, v == 0xFF7
        else:
            v = struct.unpack_from("<H", self.fat, 2 * n)[0]
            eoc, bad = v >= 0xFFF8, v == 0xFFF7
        if bad:
            _refuse("bad-cluster mark in a chain")
        return None if eoc else v

    def _chain(self, first):
        out, n = [], first
        while n is not None:
            if n < 2 or n >= self.nclus + 2:
                _refuse("cluster %d is out of range" % n)
            if n in self.used:
                _refuse("cluster %d is used twice (loop or cross-link)" % n)
            self.used.add(n)
            out.append(n)
            if len(out) > self.nclus:
                _refuse("cluster chain longer than the volume")
            n = self._next(n)
        return out

    def _cluster_bytes(self, chain):
        return b"".join(self.io.read(self.data + (c - 2) * self.cb, self.cb) for c in chain)

    def _entries(self, raw, is_root):
        """-> [(name, is_dir, first_cluster, size)] in directory order; refuses every ambiguity."""
        out, lfn, seen = [], None, set()
        for i in range(0, len(raw), 32):
            e = raw[i:i + 32]
            if e[0] == 0x00:
                break
            attr = e[11]
            if attr == 0x0F:
                if e[0] == 0xE5:
                    continue
                seq, csum = e[0], e[13]
                if seq & 0x40:
                    if lfn is not None:
                        _refuse("a long-name entry starts before the previous one ended")
                    lfn = {"n": seq & 0x1F, "next": seq & 0x1F, "csum": csum, "parts": {}}
                    if lfn["n"] == 0:
                        _refuse("long-name sequence 0")
                elif lfn is None or (seq & 0x1F) != lfn["next"]:
                    _refuse("orphan or out-of-order long-name entry")
                if lfn["csum"] != csum or (seq & 0x1F) != lfn["next"]:
                    _refuse("long-name entries disagree")
                lfn["parts"][seq & 0x1F] = e[1:11] + e[14:26] + e[28:32]
                lfn["next"] = (seq & 0x1F) - 1
                continue
            if e[0] == 0xE5:
                if lfn is not None:
                    _refuse("long-name entries before a deleted entry (orphan long name)")
                continue
            if attr & 0x08:
                if lfn is not None or not is_root or attr != 0x08:
                    _refuse("unexpected volume-label entry")
                continue
            sfn = bytes(e[0:11])
            if sfn in (b".          ", b"..         "):
                if is_root or lfn is not None:
                    _refuse("dot entry in the wrong place")
                continue
            if lfn is not None:
                if lfn["next"] != 0 or _lfn_checksum(sfn) != lfn["csum"]:
                    _refuse("long-name checksum does not match its 8.3 entry")
                u = b"".join(lfn["parts"][k] for k in range(1, lfn["n"] + 1))
                name = u.decode("utf-16-le", errors="strict").split("\0", 1)[0]
                lfn = None
            else:
                base, ext = sfn[:8].rstrip(b" ").decode("ascii"), sfn[8:].rstrip(b" ").decode("ascii")
                if e[12] & 0x08:
                    base = base.lower()
                if e[12] & 0x10:
                    ext = ext.lower()
                name = base + ("." + ext if ext else "")
            if not name or "/" in name or name in (".", ".."):
                _refuse("bad file name %r" % name)
            for key in (name.casefold(), sfn):
                if key in seen:
                    _refuse("two entries with the same name %r" % name)
                seen.add(key)
            first = struct.unpack_from("<H", e, 26)[0]
            size = struct.unpack_from("<I", e, 28)[0]
            out.append((name, bool(attr & 0x10), first, size))
            if len(out) > MAX_FAT_ENTRIES:
                _refuse("too many directory entries")
        if lfn is not None:
            _refuse("long-name entries at the end of a directory (orphan long name)")
        return out

    def walk(self):
        """-> (mdir lines, {casefolded path: (first, size)}) after checking every chain in the image."""
        lines, files = [], {}

        def visit(prefix, raw, is_root, depth):
            if depth > MAX_DEPTH:
                _refuse("directories nested too deep")
            ents = self._entries(raw, is_root)
            subs = []
            for name, is_dir, first, size in ents:
                p = prefix + name
                if is_dir:
                    lines.append("::/" + p + "/")
                    if first == 0:
                        _refuse("directory %s has no cluster" % p)
                    subs.append((p, self._cluster_bytes(self._chain(first))))
                else:
                    lines.append("::/" + p)
                    chain = self._chain(first) if first else []
                    if len(chain) != (size + self.cb - 1) // self.cb or (size and not first):
                        _refuse("%s: size %d does not match its %d clusters" % (p, size, len(chain)))
                    files[p.casefold()] = (chain, size)
            for p, raw2 in subs:
                visit(p + "/", raw2, False, depth + 1)

        visit("", self.io.read(self.root, self.nroot * 32), True, 0)
        return lines, files


def fat_list(image):
    f = _Fat(image)
    try:
        return f.walk()[0]
    except (struct.error, UnicodeDecodeError) as x:
        _refuse("malformed FAT structure: %s" % x)
    finally:
        f.io.close()


def fat_read(image, path):
    f = _Fat(image)
    try:
        _, files = f.walk()
        hit = files.get(path.strip("/").casefold())
        if hit is None:
            return None
        chain, size = hit
        if size > MAX_FILE:
            _refuse("file of %d bytes is over the %d-byte limit" % (size, MAX_FILE))
        return f._cluster_bytes(chain)[:size]
    except (struct.error, UnicodeDecodeError) as x:
        _refuse("malformed FAT structure: %s" % x)
    finally:
        f.io.close()
