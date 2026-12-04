"""nodecert — check the node_cert carried in Noise msg2 (protocol v2: docs/design/255-608b-impl.md §2.1, §2.6, §3) and
decide whether this connection reached the node the harness meant to reach (docs/design/254-h4-harness.md §4.2).

Every arm checks the node_cert of ITS OWN handshake before it sends any request: the Noise static key s_node is new
at every provd start (memory only, F-H45), so a stored key can never identify a node — its certificate can.

The form is told apart by the KEY SET, with the reference rule of the vectors (verify_v2.classify):
  file form {1, 2, 4, 6, 7}  a self-signed "dev:<node id>" certificate, node id = SHA-256(its key)[:9], sig_ecdh
  chip form {1, 2, 7}        a certificate issued by the dev root (the 65-byte key in BATMAN_DEV_ROOT_PUB, hex or a
                             file holding the hex); without that key a chip node is refused, never taken on trust
  the 7-key v1 form          refused

  check(cert, rs, root=None)                    -> info {form, device_id, proof_pub, ecdh_pub, claim_sn, cert}
  identify(cert, rs, pinned_cert_der, root)     -> device_id (hex); the certificate must be the pinned one
  first_contact(cert, rs, expected_device_id)   -> certificate DER to pin (the unclaimed path): the node id must be
                                                   the one read over ssh from the node
  verify_proof(info, h, body)                   the id/prove answer {1: sig}: ES256, low-s, over
                                                   "batman-node-session-v1" || h, by the key the certificate gives
                                                   (its own key for the file form, slot 0 for the chip form)
node_cert alone no longer shows that the node holds its key (v1's sig_static is gone): only check + verify_proof do.
peer_core.Peer.identify / first_contact run both; no arm may send another request before them.
"""
import os
import pathlib
import sys

import cbor2

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[2] / "vectors" / "219-protocol"))
import verify_v2  # noqa: E402

import netobj  # noqa: E402

LABEL_SESSION = verify_v2.LABEL
P256_N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551


class NotTarget(Exception):
    """This connection did not reach the intended node (or the node_cert / its proof does not hold together)."""


class ProveRefused(Exception):
    """The node answered id/prove with an error code (busy, rate): nothing is known about its identity."""

    def __init__(self, code):
        super().__init__("id/prove refused: code %r" % (code,))
        self.code = code


def dev_root():
    """The dev root public key (65 B) from BATMAN_DEV_ROOT_PUB (hex, or a file holding the hex); None when unset."""
    v = os.environ.get("BATMAN_DEV_ROOT_PUB", "").strip()
    if not v:
        return None
    if os.path.isfile(v):
        v = pathlib.Path(v).read_text().strip()
    b = bytes.fromhex(v)
    if len(b) != 65 or b[0] != 4:
        raise ValueError("BATMAN_DEV_ROOT_PUB is not a 65-byte uncompressed P-256 key")
    return b


def check(cert, rs, root=None):
    """cert = the raw msg2 payload (preferred: its encoding is checked too) or its decoded map."""
    if isinstance(cert, dict):
        raw = cbor2.dumps(cert, canonical=True)
    elif isinstance(cert, (bytes, bytearray)):
        raw = bytes(cert)
    else:
        raise NotTarget("no node_cert (fake path?)")
    try:
        m = cbor2.loads(raw)
    except Exception:  # noqa: BLE001
        raise NotTarget("msg2 payload is not CBOR (fake path?)") from None
    root = root if root is not None else dev_root()
    if isinstance(m, dict) and set(m) == {1, 2, 7} and root is None:
        raise NotTarget("chip form, and no dev root key given (BATMAN_DEV_ROOT_PUB): not taken on trust")
    try:
        r = verify_v2.classify(raw, rs, root, netobj.es256_verify)
    except verify_v2.Refuse as e:
        raise NotTarget("node_cert refused: " + str(e.args[0])) from None
    except Exception as e:  # noqa: BLE001 — a certificate that does not parse
        raise NotTarget("node_cert refused: %s" % type(e).__name__) from None
    if r["form"] == "v1":
        raise NotTarget("a v1 node_cert (7 keys): this node speaks the old protocol")
    return r


def identify(cert, rs, pinned_cert_der, root=None):
    r = check(cert, rs, root)
    if r["cert"] != pinned_cert_der:
        raise NotTarget("the certificate is not the pinned target (device %s)" % r["device_id"])
    return r["device_id"]


def first_contact(cert, rs, expected_device_id, root=None):
    r = check(cert, rs, root)
    if r["device_id"] != expected_device_id:
        raise NotTarget("device_id %s is not the node read over ssh (%s)" % (r["device_id"], expected_device_id))
    return r["cert"]


def verify_proof(info, h, body):
    sig = body.get(1) if isinstance(body, dict) else None
    if not isinstance(sig, bytes) or len(sig) != 64:
        raise NotTarget("id/prove: no 64-byte signature in the answer")
    if int.from_bytes(sig[32:], "big") > P256_N // 2:
        raise NotTarget("id/prove: signature is not low-s")
    if not netobj.es256_verify(info["proof_pub"], LABEL_SESSION + h, sig):
        raise NotTarget("id/prove: the signature is not by this certificate's key for this connection")


def selftest(path=None):
    import json
    p = pathlib.Path(path or pathlib.Path(__file__).resolve().parents[2] / "vectors" / "219-protocol" / "vectors.json")
    v = json.loads(p.read_text())
    k, v2 = v["keys"], v["v2"]
    b = bytes.fromhex
    rs, root = b(k["s_node_pub"]), b(v2["dev_root_pub"])
    fails, n = [], 0

    def chk(name, cond):
        nonlocal n
        n += 1
        if not cond:
            fails.append(name)

    def raises(fn, word=""):
        try:
            fn()
            return False
        except NotTarget as e:
            return word in str(e)

    for tag in ("file", "chip"):
        f = v2[tag]
        raw, der, h, pr = b(f["node_cert"]), b(f["cert_der"]), b(f["handshake_hash"]), f["id_prove"]
        r = check(raw, rs, root)
        chk(tag + ": accepted as its form", r["form"] == tag and r["device_id"] == f["device_id"])
        chk(tag + ": claim_sn and ecdh_pub as the vectors say",
            r["claim_sn"] == b(f["claim"]["claim_sn"]) and r["ecdh_pub"] == b(f["ecdh_pub"]))
        chk(tag + ": identify with its certificate pinned", identify(raw, rs, der, root) == f["device_id"])
        chk(tag + ": the decoded map is accepted too", identify(cbor2.loads(raw), rs, der, root) == f["device_id"])
        chk(tag + ": first_contact returns the certificate to pin", first_contact(raw, rs, f["device_id"], root) == der)
        other = v2["chip" if tag == "file" else "file"]
        chk(tag + ": negative: another pinned certificate", raises(lambda: identify(raw, rs, b(other["cert_der"]), root), "pinned"))
        chk(tag + ": negative: rs of another handshake", raises(lambda: identify(raw, bytes(32), der, root), "static"))
        chk(tag + ": negative: first_contact with another node id", raises(lambda: first_contact(raw, rs, "00" * 9, root), "ssh"))
        verify_proof(r, h, cbor2.loads(b(pr["response_body"])))
        chk(tag + ": the vector's proof verifies", True)
        chk(tag + ": negative: the high-s twin", raises(lambda: verify_proof(r, h, {1: b(pr["negative_high_s"])}), "low-s"))
        chk(tag + ": negative: a proof made for another connection",
            raises(lambda: verify_proof(r, h, {1: b(pr["negative_other_connection"])}), "not by"))
        chk(tag + ": negative: the proof against another handshake hash",
            raises(lambda: verify_proof(r, bytes(32), cbor2.loads(b(pr["response_body"]))), "not by"))
        chk(tag + ": negative: an answer without a signature", raises(lambda: verify_proof(r, h, {}), "no 64-byte"))
    chk("negative: the file node's proof under the chip node's key", raises(
        lambda: verify_proof(check(b(v2["chip"]["node_cert"]), rs, root), b(v2["file"]["handshake_hash"]),
                             cbor2.loads(b(v2["file"]["id_prove"]["response_body"]))), "not by"))
    chk("negative: chip form without a dev root key is not taken on trust",
        raises(lambda: check(b(v2["chip"]["node_cert"]), rs, None), "no dev root"))
    chk("negative: chip form under another root", raises(
        lambda: check(b(v2["chip"]["node_cert"]), rs, b(v2["file"]["dac_pub"])), "root-signature"))
    chk("negative: the v1 node_cert is refused", raises(lambda: check(b(v["node_cert"]["cbor"]), rs, root), "v1"))
    chk("negative: fake path (msg2 that is not a node_cert)", raises(lambda: check(None, rs, root), "fake"))
    refused = 0
    for neg in v2["negative"]:
        try:
            check(b(neg["node_cert"]), rs, root)
        except NotTarget:
            refused += 1
    chk("negative: every one of the vectors' %d bad node_certs is refused" % len(v2["negative"]),
        refused == len(v2["negative"]) >= 20)
    os.environ["BATMAN_DEV_ROOT_PUB"] = v2["dev_root_pub"]
    chk("the dev root is read from BATMAN_DEV_ROOT_PUB", check(b(v2["chip"]["node_cert"]), rs)["form"] == "chip")
    del os.environ["BATMAN_DEV_ROOT_PUB"]

    for f in fails:
        print("FAIL nodecert selftest:", f)
    print("nodecert selftest: %d checks, %d failed" % (n, len(fails)))
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(selftest() if sys.argv[1:2] == ["--selftest"] else 2)
