#!/usr/bin/env python3
"""rs-fake-piv.py — a stand-in for `yubico-piv-tool` in the #405 B group tests (tests/405/rs-b-405.py).

  yubico-piv-tool -a verify-pin -a sign -s 9c -A ECCP256 -H SHA256 -i <in> -o <out>
signs <in> (SHA-256, ECDSA P-256, DER signature to <out>) with the deterministic test key named by RS_PIV_KEY
(a label for tests/tools/peer/netobj._vector_key, e.g. release-key-K_prod). RS_PIV_RC=<n> makes it fail with rc n
(a wrong PIN, no touch, the key pulled out) without signing. Every call is appended to RS_PIV_LOG.

What the real tool and card enforce that this fake does NOT (covered on the owner's computer, B-P2): the PIN and its
retry counter, the touch policy and its timeout, the slot's key being non-exportable, and any slot other than 9c.
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "tools", "peer"))


def main(argv):
    if os.environ.get("RS_PIV_LOG"):
        with open(os.environ["RS_PIV_LOG"], "a", encoding="utf-8") as f:
            f.write(" ".join(argv) + "\n")
    rc = int(os.environ.get("RS_PIV_RC", "0") or "0")
    if rc:
        print("fake-piv: refused (rc %d)" % rc, file=sys.stderr)
        return rc
    if "-i" not in argv or "-o" not in argv or "sign" not in argv:
        print("fake-piv: only sign is faked", file=sys.stderr)
        return 2
    import netobj
    from cryptography.hazmat.primitives import hashes
    from cryptography.hazmat.primitives.asymmetric import ec
    key = netobj._vector_key(os.environ["RS_PIV_KEY"])
    msg = open(argv[argv.index("-i") + 1], "rb").read()
    open(argv[argv.index("-o") + 1], "wb").write(key.sign(msg, ec.ECDSA(hashes.SHA256())))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
