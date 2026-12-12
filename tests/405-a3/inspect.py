#!/usr/bin/env python3
"""Show, for one scenario, the root directory layout before and after, and what each recorded write changed."""
import sys, os
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from replay import journal, sector_epochs, Fat16, SECTOR

d = sys.argv[1]
pre = bytearray(open(os.path.join(d, 'pre.img'), 'rb').read())
f = Fat16(pre)
root_sec = f.root // SECTOR
print('root dir starts at sector %d (byte %d); FAT0 at sector %d, %d sectors per FAT' % (root_sec, f.root, f.fat0 // SECTOR, f.fatsz // SECTOR))
print('before:', [(n, c, s, 'slot %d sector %d' % (i, root_sec + i * 32 // SECTOR)) for n, c, s, i in f.entries()])
img = bytearray(pre)
for ei, ep in enumerate(sector_epochs(journal(os.path.join(d, 'journal')))):
    for k, (off, data) in enumerate(ep):
        old = img[off:off + SECTOR]
        img[off:off + SECTOR] = data
        changed = [i for i in range(0, SECTOR, 32) if old[i:i + 32] != data[i:i + 32]]
        desc = []
        for i in changed:
            e = data[i:i + 32]
            if off >= f.root:
                slot = (off - f.root + i) // 32
                if e[0] == 0xE5:
                    desc.append('slot %d deleted' % slot)
                elif e[11] == 0x0F:
                    desc.append('slot %d LFN' % slot)
                else:
                    import struct
                    desc.append('slot %d = %s clus %d size %d' % (slot, e[0:11].decode('ascii', 'replace'),
                                struct.unpack_from('<H', e, 26)[0], struct.unpack_from('<I', e, 28)[0]))
            else:
                desc.append('non-directory bytes %d..%d' % (i, i + 31))
        print('epoch %d write %d: sector %d: %s' % (ei, k, off // SECTOR, '; '.join(desc) or 'no change'))
print('after:', [(n, c, s, 'slot %d' % i) for n, c, s, i in Fat16(img).entries()])
