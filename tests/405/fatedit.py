#!/usr/bin/env python3
"""tests/405/fatedit.py — hand-made FAT16 states for the #405 slot tests (trace rows S9, S10, S11, W2, W9, W6).

Works on an UNMOUNTED FAT16 partition or image, root directory only, 8.3 names (the names #405 uses are upper-case
8.3: BOOT.IMG, BOOTOFF.IMG, BOOT.SIG, CONFIG.TXT; Linux vfat stores those as a short entry only).

  fatedit.py <dev> info <NAME.EXT>            -> "cluster=<n> size=<bytes>" or "absent"
  fatedit.py <dev> dup <SRC.EXT> <DST.EXT>    -> a second directory entry DST pointing at SRC's cluster chain
                                                 (A3's "both names" outcome)
  fatedit.py <dev> zerosize <NAME.EXT>        -> the entry keeps its name, size 0, first cluster 0; the old chain
                                                 stays allocated and unreachable (A3's fifth outcome)
  fatedit.py <dev> drop <NAME.EXT>            -> the entry is marked deleted, its chain stays allocated
                                                 (A3's "neither name" outcome: 48 MiB lost)
  fatedit.py <dev> regions                    -> sha256 of the FAT area and of the root directory area

Exit 1 with a message on anything unexpected (no FAT16, name absent, no free entry): a test helper that cannot do
its job must make the test FAIL, never pass silently.
"""
import hashlib
import struct
import sys


def die(msg):
    print("fatedit: " + msg, file=sys.stderr)
    sys.exit(1)


def name83(n):
    n = n.upper()
    base, _, ext = n.partition(".")
    if not base or len(base) > 8 or len(ext) > 3:
        die("not an 8.3 name: " + n)
    return (base.ljust(8) + ext.ljust(3)).encode("ascii")


def geometry(f):
    f.seek(0)
    bs = f.read(512)
    if len(bs) < 512 or bs[510:512] != b"\x55\xaa":
        die("no boot sector signature")
    bps, spc, res, nfats, rootents, tot16, _media, fatsz = struct.unpack_from("<HBHBHHBH", bs, 11)
    if bps != 512 or nfats < 1 or rootents == 0 or fatsz == 0:
        die("not a FAT12/16 layout this tool understands (bps=%d nfats=%d rootents=%d fatsz=%d)" % (bps, nfats, rootents, fatsz))
    fat_off = res * bps
    root_off = (res + nfats * fatsz) * bps
    return {"fat_off": fat_off, "fat_len": nfats * fatsz * bps, "root_off": root_off, "root_len": rootents * 32}


def entries(f, g):
    f.seek(g["root_off"])
    raw = bytearray(f.read(g["root_len"]))
    for i in range(0, len(raw), 32):
        yield i, raw[i:i + 32]


def find(f, g, n):
    want = name83(n)
    for i, e in entries(f, g):
        if e[0] == 0:
            break
        if e[0] == 0xE5 or e[11] == 0x0F:
            continue
        if bytes(e[0:11]) == want:
            return i, e
    return None, None


def put(f, g, off, e):
    f.seek(g["root_off"] + off)
    f.write(bytes(e))
    f.flush()


def main():
    if len(sys.argv) < 3:
        die("usage: fatedit.py <dev> info|dup|zerosize|drop|regions ...")
    dev, op = sys.argv[1], sys.argv[2]
    with open(dev, "r+b") as f:
        g = geometry(f)
        if op == "regions":
            f.seek(g["fat_off"])
            fat = f.read(g["fat_len"])
            f.seek(g["root_off"])
            root = f.read(g["root_len"])
            print("fat=%s root=%s" % (hashlib.sha256(fat).hexdigest(), hashlib.sha256(root).hexdigest()))
            return
        if len(sys.argv) < 4:
            die("missing name")
        off, e = find(f, g, sys.argv[3])
        if op == "info":
            if e is None:
                print("absent")
            else:
                print("cluster=%d size=%d" % struct.unpack_from("<HI", e, 26))
            return
        if e is None:
            die(sys.argv[3] + " absent")
        if op == "dup":
            if len(sys.argv) < 5:
                die("dup needs a destination name")
            if find(f, g, sys.argv[4])[1] is not None:
                die(sys.argv[4] + " already present")
            free = None
            for i, x in entries(f, g):
                if x[0] in (0, 0xE5):
                    free = i
                    break
            if free is None:
                die("no free root directory entry")
            d = bytearray(e)
            d[0:11] = name83(sys.argv[4])
            put(f, g, free, d)
        elif op == "zerosize":
            struct.pack_into("<HI", e, 26, 0, 0)
            put(f, g, off, e)
        elif op == "drop":
            e[0] = 0xE5
            put(f, g, off, e)
        else:
            die("unknown op " + op)


if __name__ == "__main__":
    main()
