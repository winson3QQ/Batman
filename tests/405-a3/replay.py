#!/usr/bin/env python3
"""#405 A3: replay every prefix (and, within one flush epoch, every subset) of the recorded sector writes onto the
pre-image and classify what a power cut at that point leaves in the root directory.

Outcome per state: old (only the source name), new (only the target name), both, neither — plus whether the
surviving name(s) still point at the image's intact cluster chain.
usage: replay.py <scenario dir> [...]
"""
import itertools, os, struct, sys

SECTOR = 512
IMG_BYTES = 48 << 20


def journal(path):
    recs, b = [], open(path, 'rb').read()
    i = 0
    while i < len(b):
        t = b[i:i + 1]; i += 1
        if t == b'F':
            recs.append(('F',))
        elif t == b'W':
            off, n = struct.unpack_from('<QI', b, i); i += 12
            recs.append(('W', off, b[i:i + n])); i += n
        else:
            raise ValueError('bad journal record at %d' % i)
    return recs


def sector_epochs(recs):
    """-> list of epochs; each epoch is a list of (sector_offset, 512 bytes) in issue order."""
    epochs, cur = [], []
    for r in recs:
        if r[0] == 'F':
            if cur:
                epochs.append(cur); cur = []
            continue
        _, off, data = r
        for k in range(0, len(data), SECTOR):
            cur.append((off + k, data[k:k + SECTOR]))
    if cur:
        epochs.append(cur)
    return epochs


class Fat16:
    def __init__(self, img):
        self.b = img
        bps, spc, rsv, nfat, nroot, _, _, fatsz = struct.unpack_from('<HBHBHHBH', img, 11)
        self.bps, self.spc = bps, spc
        self.fat0 = rsv * bps
        self.fatsz = fatsz * bps
        self.root = self.fat0 + nfat * self.fatsz
        self.nroot = nroot
        self.nfat = nfat

    def entries(self):
        out = []
        for i in range(self.nroot):
            e = self.b[self.root + 32 * i:self.root + 32 * i + 32]
            if e[0] == 0:
                break
            if e[0] == 0xE5 or e[11] == 0x0F:
                continue
            name = e[0:8].decode('ascii', 'replace').rstrip() + '.' + e[8:11].decode('ascii', 'replace').rstrip()
            clus = struct.unpack_from('<H', e, 26)[0]
            size = struct.unpack_from('<I', e, 28)[0]
            out.append((name.rstrip('.'), clus, size, i))
        return out

    def fat(self, n, copy=0):
        return struct.unpack_from('<H', self.b, self.fat0 + copy * self.fatsz + 2 * n)[0]

    def chain_ok(self, first, size):
        need = -(-size // (self.bps * self.spc))
        c, seen = first, 0
        while 2 <= c < 0xFFF8 and seen <= need:
            seen += 1
            nxt = self.fat(c)
            if nxt == 0:
                return False
            c = nxt
        return seen == need and c >= 0xFFF8


def classify(img, src, dst):
    f = Fat16(img)
    names = {n: (c, s) for n, c, s, _ in f.entries()}
    has_s, has_d = src in names, dst in names
    kind = {(True, False): 'old', (False, True): 'new', (True, True): 'both', (False, False): 'neither'}[(has_s, has_d)]
    chains = [f.chain_ok(*names[n]) for n in (src, dst) if n in names and names[n][1] == IMG_BYTES]
    intact = all(chains) if chains else False
    return kind, intact


def run(d):
    meta = open(os.path.join(d, 'meta.txt')).read().strip()
    op = 'off' if ' op=off ' in ' ' + meta + ' ' else 'on'
    src, dst = ('BOOT.IMG', 'BOOTOFF.IMG') if op == 'off' else ('BOOTOFF.IMG', 'BOOT.IMG')
    pre = bytearray(open(os.path.join(d, 'pre.img'), 'rb').read())
    epochs = sector_epochs(journal(os.path.join(d, 'journal')))
    f0 = Fat16(pre)
    slot = {n: i for n, _, _, i in f0.entries()}
    old_sector = slot.get(src, -1) * 32 // SECTOR
    results = {}
    states = 0
    base = bytes(pre)
    for ei, ep in enumerate(epochs):
        # every subset of this epoch on top of all earlier epochs (the device may reorder inside an epoch);
        # epochs that are too large fall back to prefixes only, and say so
        idx = range(len(ep))
        if len(ep) <= 14:
            subsets = itertools.chain.from_iterable(itertools.combinations(idx, k) for k in range(len(ep) + 1))
            mode = 'subsets'
        else:
            subsets = (tuple(range(k)) for k in range(len(ep) + 1))
            mode = 'prefixes'
        for sub in subsets:
            img = bytearray(base)
            for k in sub:
                off, data = ep[k]
                img[off:off + len(data)] = data
            r = classify(img, src, dst)
            results[r] = results.get(r, 0) + 1
            states += 1
        for off, data in ep:
            base = base[:off] + data + base[off + len(data):]
        print('  epoch %d: %d sector writes (%s): %s' % (ei, len(ep), mode,
              ', '.join('sector %d' % (o // SECTOR) for o, _ in ep)))
    final = classify(bytearray(base), src, dst)
    new_slot = {n: i for n, _, _, i in Fat16(bytearray(base)).entries()}.get(dst, -1)
    print('%s\n  old entry sector %d, new entry sector %d; %d states replayed; final state %s' %
          (meta, old_sector, new_slot * 32 // SECTOR, states, final))
    for (kind, intact), n in sorted(results.items()):
        print('  %-8s chain %-7s %d' % (kind, 'intact' if intact else 'BROKEN', n))
    return results


if __name__ == '__main__':
    total = {}
    for d in sys.argv[1:]:
        for k, v in run(d).items():
            total[k] = total.get(k, 0) + v
    print('ALL:', ', '.join('%s/%s=%d' % (k, 'intact' if i else 'BROKEN', v) for (k, i), v in sorted(total.items())))
