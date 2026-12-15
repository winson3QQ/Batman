#!/usr/bin/env python3
"""tests/343/airtime/analyze.py — #343 design v3 §12 (D11): turn capture.sh output into numbers and a verdict.

    python3 -I analyze.py <capture-dir> [<capture-dir> ...]

Per capture directory (one node, one label):
  - voice packets on bat0: pps, size, distinct streams (source IP, SSRC, port)
  - voice frames on the radio: frames/s, re-sends per batman seqno (A8), frames this node transmitted
  - airtime: every voice frame this node heard or sent, priced with scripts/mesh-scale-model.py's multicast
    formula (240 us + bytes*8/1.35 Mb/s); 802.11s+LLC overhead is an estimate (RADIO_OVERHEAD, flagged)
  - ping loss / RTT (M4), and the lowest TQ per originator over the capture (M4: no neighbour may drop to 0 or vanish)
  - the per-collision-domain node limit N for this traffic, using the model's USABLE_US and baseline per-node cost

Pass criteria are the design's draft (§12), to be confirmed by the owner before freeze. A capture with no voice packet
in a label that should carry voice FAILS; an idle label (name starts with m1) passes only with <= 1 pkt/s.
Pure standard library; reads classic pcap (what busybox-era tcpdump -w writes) only.
"""
import importlib.util
import os
import re
import struct
import sys
from collections import defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
MODEL = os.path.join(HERE, '..', '..', '..', 'scripts', 'mesh-scale-model.py')
RADIO_OVERHEAD = 36  # bytes of 802.11s mesh header + LLC/SNAP not seen by tcpdump on the netdev (estimate)


def load_model():
    spec = importlib.util.spec_from_file_location('msm', MODEL)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


def pcap(path):
    """yield (ts_seconds, frame_bytes, orig_len); empty if the file is missing."""
    if not os.path.exists(path):
        return
    with open(path, 'rb') as f:
        hdr = f.read(24)
        if len(hdr) < 24:
            return
        magic = struct.unpack('<I', hdr[:4])[0]
        if magic in (0xa1b2c3d4, 0xa1b23c4d):
            e, nano = '<', magic == 0xa1b23c4d
        elif magic in (0xd4c3b2a1, 0x4d3cb2a1):
            e, nano = '>', magic == 0x4d3cb2a1
        else:
            raise SystemExit(f'{path}: not a classic pcap (magic {magic:#x})')
        while True:
            rh = f.read(16)
            if len(rh) < 16:
                return
            sec, frac, incl, orig = struct.unpack(e + 'IIII', rh)
            data = f.read(incl)
            yield sec + frac / (1e9 if nano else 1e6), data, orig


def rtp_of_ipv4(b, off):
    """(src_ip, dst_port, ssrc, payload_len) of an IPv4/UDP/RTP packet starting at b[off], or None."""
    if len(b) < off + 20 or b[off] >> 4 != 4:
        return None
    ihl = (b[off] & 0x0f) * 4
    if b[off + 9] != 17:
        return None
    src = '.'.join(str(x) for x in b[off + 12:off + 16])
    u = off + ihl
    if len(b) < u + 8 + 12:
        return None
    dport = struct.unpack('>H', b[u + 2:u + 4])[0]
    ulen = struct.unpack('>H', b[u + 4:u + 6])[0]
    ssrc = struct.unpack('>I', b[u + 16:u + 20])[0]
    return src, dport, ssrc, ulen - 8 - 12


def analyze(d, m):
    meta = open(os.path.join(d, 'meta.txt'), encoding='utf-8', errors='replace').read()
    label = re.search(r'label=(\S+)', meta).group(1)
    secs = float(re.search(r'secs=(\d+)', meta).group(1))
    mac = (re.search(r'hif_mac=([0-9a-f:]+)', meta) or [None, ''])[1] if re.search(r'hif_mac=([0-9a-f:]+)', meta) else ''
    out, fails = [f'== {d} ({label}, {secs:.0f} s, hif mac {mac or "?"})'], []

    # bat0: decapsulated voice
    streams, n_bat, sizes = defaultdict(int), 0, []
    for _, b, orig in pcap(os.path.join(d, 'bat0.pcap')):
        n_bat += 1
        sizes.append(orig)
        r = rtp_of_ipv4(b, 14)
        if r:
            streams[(r[0], r[1], f'{r[2]:08x}')] += 1
    out.append(f'bat0 voice: {n_bat} pkts = {n_bat / secs:.1f} pkt/s; size max {max(sizes) if sizes else 0} B')
    for (src, port, ssrc), n in sorted(streams.items()):
        out.append(f'  stream {src} port {port} ssrc {ssrc}: {n} pkts ({n / secs:.1f}/s)')

    # radio: batman broadcast frames carrying voice
    per_seq, n_rad, n_tx, air_us, tx_air_us = defaultdict(int), 0, 0, 0.0, 0.0
    for _, b, orig in pcap(os.path.join(d, 'radio.pcap')):
        n_rad += 1
        t = m.t_bcast(orig + RADIO_OVERHEAD, m.RATE_MCAST_MBPS, m.PRE_MCAST_US)
        air_us += t
        src_mac = ':'.join(f'{x:02x}' for x in b[6:12])
        if mac and src_mac == mac:
            n_tx += 1
            tx_air_us += t
        if len(b) >= 28:
            per_seq[(b[22:28].hex(), struct.unpack('>I', b[18:22])[0])] += 1
    resend = (sum(per_seq.values()) / len(per_seq)) if per_seq else 0.0
    out.append(f'radio voice: {n_rad} frames = {n_rad / secs:.1f}/s; this node sent {n_tx / secs:.1f}/s; '
               f'frames per batman seqno heard here: {resend:.2f} (A8 says up to 3 per transmitting node)')
    air_frac = air_us / (secs * 1e6)
    tx_frac = tx_air_us / (secs * 1e6)
    out.append(f'airtime of voice heard/sent here: {air_frac * 100:.1f} % of the channel; '
               f'sent by this node: {tx_frac * 100:.1f} %  (RADIO_OVERHEAD {RADIO_OVERHEAD} B is an estimate)')

    # node limit for this traffic (every node forwards the flood, as this node did)
    base = m.per_node_us(10, 1000, None, False, False)  # beacon + ELP + OGM baseline per node
    per_node = base + tx_air_us / secs
    nmax = int(m.USABLE_US // per_node) if per_node > 0 else 0
    out.append(f'model: per-node cost {per_node / 1000:.1f} ms/s (baseline {base / 1000:.1f}) -> '
               f'at most {nmax} nodes per collision domain carrying this traffic')

    # ping (M4)
    pt = os.path.join(d, 'ping.txt')
    if os.path.exists(pt):
        s = open(pt, encoding='utf-8', errors='replace').read()
        lm = re.search(r'(\d+) packets transmitted, (\d+) (?:packets )?received', s)
        if lm:
            tx, rx = int(lm.group(1)), int(lm.group(2))
            loss = 100.0 * (tx - rx) / tx if tx else 100.0
            rtt = re.search(r'= [\d.]+/([\d.]+)/([\d.]+)', s)
            out.append(f'ping: {tx} sent, loss {loss:.1f} %' + (f', rtt avg {rtt.group(1)} max {rtt.group(2)} ms' if rtt else ''))
            if loss > 2.0:
                fails.append(f'ping loss {loss:.1f} % > 2 %')
        else:
            fails.append('ping output has no summary line')

    # originators (M4): lowest TQ seen per originator, and originators that vanished
    seen, low = defaultdict(int), {}
    files = sorted(f for f in os.listdir(d) if f.startswith('orig-'))
    for f in files:
        for line in open(os.path.join(d, f), encoding='utf-8', errors='replace'):
            mm = re.match(r'\s*\*?\s*([0-9a-f:]{17})\s+[\d.]+s\s+\(\s*(\d+)\)', line)
            if mm:
                o, tq = mm.group(1), int(mm.group(2))
                seen[o] += 1
                low[o] = min(low.get(o, 255), tq)
    if files:
        for o in sorted(seen):
            out.append(f'originator {o}: lowest TQ {low[o]}, present in {seen[o]}/{len(files)} snapshots')
            if low[o] == 0 or seen[o] < len(files):
                fails.append(f'originator {o} dropped (TQ low {low[o]}, {seen[o]}/{len(files)})')

    # verdict per label
    if label.startswith('m1'):
        if n_bat / secs > 1.0:
            fails.append(f'idle voice traffic {n_bat / secs:.2f} pkt/s > 1')
        if n_bat == 0 and 'listening on' not in meta:
            fails.append('tcpdump did not start (no "listening on" in meta) — empty capture is not a pass')
    else:
        if n_bat == 0 or n_rad == 0:
            fails.append('no voice captured on bat0 or radio — empty capture is not a pass')
    out.append('RESULT: ' + ('PASS' if not fails else 'FAIL — ' + '; '.join(fails)))
    return '\n'.join(out), not fails


def main(argv):
    if len(argv) < 2:
        raise SystemExit(__doc__)
    m = load_model()
    ok = True
    for d in argv[1:]:
        text, good = analyze(d, m)
        print(text)
        ok &= good
    return 0 if ok else 1


if __name__ == '__main__':
    sys.exit(main(sys.argv))
