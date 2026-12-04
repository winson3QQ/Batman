"""verify_v2 — the #255 v2 part of the vectors (docs/design/255-608b-impl.md §3), checked independently of gen.py:
node_cert v2 in its two forms, id/prove, the claim response of a chip node, and every node_cert a verifier must
refuse. Called by verify.py; every check name starts with "v2: " (ci-check.sh counts them on their own).

classify() is the reference rule: a node_cert is told apart by its KEY SET (v1 = keys 1-7, file = 1 2 4 6 7,
chip = 1 2 7), then checked for that form; anything else is refused with one of the reason classes of the vectors.
"""
import hashlib

import cbor2
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.name import _ASN1Type

LABEL = b"batman-node-session-v1"
OID_KEYS = "2.999.1"
T0 = (2020, 1, 1, 0, 0, 0)
T1 = (9999, 12, 31, 23, 59, 59)


class Refuse(Exception):
    """A node_cert that is not accepted; args[0] is the reason class."""


def _pub65(c):
    return c.public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


def _point(b33):
    try:
        k = ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), b33)   # checks the point is on the curve
    except Exception:  # noqa: BLE001
        raise Refuse("profile") from None
    return k.public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


def _one_cn(name):
    a = list(name)
    if len(a) != 1 or a[0].oid != x509.oid.NameOID.COMMON_NAME or a[0]._type != _ASN1Type.PrintableString:
        raise Refuse("profile")
    return a[0].value


def _signed_by(c, pub65):
    try:
        ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), pub65).verify(
            c.signature, c.tbs_certificate_bytes, ec.ECDSA(hashes.SHA256()))
        return True
    except Exception:  # noqa: BLE001
        return False


def chip_cert(der, root_pub65):
    """-> (subject key 65 B, slot 0 key 65 B, slot 2 key 65 B, chip serial); Refuse("profile" / "root-signature")."""
    if len(der) > 416:
        raise Refuse("profile")
    try:
        c = x509.load_der_x509_certificate(der)
        pub = _pub65(c)
        exts = list(c.extensions)
    except Exception:  # noqa: BLE001
        raise Refuse("profile") from None
    if c.version != x509.Version.v3 or len(pub) != 65 or not isinstance(c.public_key().curve, ec.SECP256R1):
        raise Refuse("profile")
    if _one_cn(c.subject) != "se:" + hashlib.sha256(pub).digest()[:9].hex():
        raise Refuse("profile")
    if not 1 <= len(_one_cn(c.issuer)) <= 2:
        raise Refuse("profile")
    if len(exts) != 1 or exts[0].oid.dotted_string != OID_KEYS or exts[0].critical:
        raise Refuse("profile")
    raw = exts[0].value.value
    try:
        m = cbor2.loads(raw)
    except Exception:  # noqa: BLE001
        raise Refuse("profile") from None
    if not isinstance(m, dict) or set(m) != {0, 2, 7} or cbor2.dumps(m, canonical=True) != raw:
        raise Refuse("profile")
    if not all(isinstance(m[k], bytes) for k in m) or (len(m[0]), len(m[2]), len(m[7])) != (33, 33, 9):
        raise Refuse("profile")
    s0, s2 = _point(m[0]), _point(m[2])
    nb, na = c.not_valid_before_utc, c.not_valid_after_utc
    if (nb.year, nb.month, nb.day, nb.hour, nb.minute, nb.second) != T0 or \
            (na.year, na.month, na.day, na.hour, na.minute, na.second) != T1:
        raise Refuse("profile")
    if not 0 < c.serial_number < 1 << 63:
        raise Refuse("profile")
    if not _signed_by(c, root_pub65):
        raise Refuse("root-signature")
    return pub, s0, s2, m[7]


def classify(nc_raw, rs, root_pub65, es256_ok):
    """-> dict(form, device_id, proof_pub, ecdh_pub, claim_sn, cert). rs = this handshake's remote static, None offline."""
    try:
        m = cbor2.loads(nc_raw)
    except Exception:  # noqa: BLE001
        raise Refuse("fields") from None
    if not isinstance(m, dict) or cbor2.dumps(m, canonical=True) != nc_raw:
        raise Refuse("fields")
    keys = set(m)
    if keys == {1, 2, 3, 4, 5, 6, 7}:
        return {"form": "v1"}
    if keys not in ({1, 2, 4, 6, 7}, {1, 2, 7}):
        raise Refuse("fields")
    if not isinstance(m[1], list) or len(m[1]) != 1 or not isinstance(m[1][0], bytes) or len(m[7]) != 9:
        raise Refuse("fields")
    if rs is not None and m[2] != rs:
        raise Refuse("static")
    der = m[1][0]
    if keys == {1, 2, 7}:
        pub, s0, s2, chip_sn = chip_cert(der, root_pub65)
        if m[7] != hashlib.sha256(pub).digest()[:9]:
            raise Refuse("sn")
        return {"form": "chip", "device_id": m[7].hex(), "proof_pub": s0, "ecdh_pub": s2, "claim_sn": chip_sn, "cert": der}
    c = x509.load_der_x509_certificate(der)
    pub = _pub65(c)
    cn = c.subject.get_attributes_for_oid(x509.oid.NameOID.COMMON_NAME)
    if m[7] != hashlib.sha256(pub).digest()[:9] or not cn or cn[0].value != "dev:" + m[7].hex():
        raise Refuse("sn")
    if not _signed_by(c, pub):
        raise Refuse("root-signature")
    if not es256_ok(pub, b"batman-node-ecdh-v1" + m[4], m[6]):
        raise Refuse("sig-ecdh")
    return {"form": "file", "device_id": m[7].hex(), "proof_pub": pub, "ecdh_pub": m[4], "claim_sn": m[7], "cert": der}


def run(v, check, env):
    """env: b, H, es256_ok, deterministic, cddl_ok, noise_initiator, N, K, sign1_payload_ok."""
    b, H, es256_ok, N = env["b"], env["H"], env["es256_ok"], env["N"]
    v2 = v.get("v2")
    check("v2: the vectors carry a v2 section", isinstance(v2, dict))
    if not isinstance(v2, dict):
        return
    root = b(v2["dev_root_pub"])
    rs = b(env["K"]["s_node_pub"])
    chip, filef = v2["chip"], v2["file"]

    # --- the chip certificate, field by field
    der = b(chip["cert_der"])
    c = x509.load_der_x509_certificate(der)
    check("v2: chip certificate fits slot 8 (<= 416 B)", len(der) == chip["cert_len"] <= chip["cert_max"] == 416)
    try:
        pub, s0, s2, csn = chip_cert(der, root)
        ok = True
    except Refuse as e:
        ok, pub, s0, s2, csn = False, b"", b"", b"", b""
        print("    (chip certificate refused: %s)" % e.args[0])
    check("v2: chip certificate is the profile and is signed by the dev root", ok)
    check("v2: its subject key is the slot 1 key", pub == b(chip["slot1_pub"]))
    check("v2: its extension names the slot 0 and slot 2 keys (compressed, on the curve)",
          s0 == b(chip["slot0_pub"]) and s2 == b(chip["slot2_pub"]))
    check("v2: its extension names the chip serial", csn == b(chip["chip_sn"]))
    check("v2: node id = SHA-256(slot 1 key)[:9], and is not the chip serial",
          H(b(chip["slot1_pub"]))[:9].hex() == chip["device_id"] != chip["chip_sn"])
    check("v2: subject is exactly CN se:<node id>, issuer exactly CN D, both PrintableString",
          _one_cn(c.subject) == "se:" + chip["device_id"] and _one_cn(c.issuer) == v2["dev_root_cn"] == "D")
    check("v2: the extension value is deterministic CBOR and equals ext_cbor",
          env["deterministic"](b(chip["ext_cbor"])) and list(c.extensions)[0].value.value == b(chip["ext_cbor"]))

    # --- the two forms: fields, CDDL, Noise, id/prove, claim
    for tag, f, want in (("chip", chip, {1, 2, 7}), ("file", filef, {1, 2, 4, 6, 7})):
        raw = b(f["node_cert"])
        check(f"v2: {tag} node_cert is deterministic CBOR with exactly the keys {sorted(want)}",
              env["deterministic"](raw) and set(cbor2.loads(raw)) == want)
        check(f"v2: {tag} node_cert CDDL (node-cert-v2, and its own form)",
              env["cddl_ok"]("node-cert-v2", raw) and env["cddl_ok"]("node-cert-" + tag, raw))
        check(f"v2: {tag} node_cert is not a v1 node-cert", not env["cddl_ok"]("node-cert", raw))
        try:
            r = classify(raw, rs, root, es256_ok)
        except Refuse as e:
            r = {"form": "refused:" + e.args[0]}
        check(f"v2: {tag} node_cert is accepted as the {tag} form", r.get("form") == tag)
        check(f"v2: {tag} device_id, ecdh_pub and claim_sn come out as the vectors say",
              r.get("device_id") == f["device_id"] and r.get("ecdh_pub") == b(f["ecdh_pub"])
              and r.get("claim_sn") == b(f["claim"]["claim_sn"]))
        st = env["noise_initiator"](b(f["prologue"]), None)
        buf = bytearray()
        st.write_message(b"", buf)
        check(f"v2: {tag} Noise msg1 identical", bytes(buf) == b(f["msg1"]))
        payload = bytearray()
        try:
            cs = st.read_message(b(f["msg2"]), payload)
            h = st.symmetricstate.get_handshake_hash()
        except Exception:  # noqa: BLE001
            cs, h = None, b""
        check(f"v2: {tag} msg2 decrypts, its payload is the node_cert, the handshake hash is identical",
              cs is not None and bytes(payload) == raw and h == b(f["handshake_hash"]))
        check(f"v2: {tag} msg2 length, and the fake msg2 of that form has the same length",
              len(b(f["msg2"])) == f["msg2_len"] == v2["fake_msg2_len"][tag] == 32 + 48 + len(raw) + 16)
        p = f["id_prove"]
        check(f"v2: {tag} id/prove request is valid CDDL and is the first transport message",
              env["cddl_ok"]("request", b(p["request"])) and cs is not None
              and cs[0].encrypt_with_ad(b"", b(p["request"])) == b(p["first_transport_message"]))
        sig = b(p["sig"])
        check(f"v2: {tag} id/prove input is the label followed by this connection's handshake hash",
              b(p["sig_input"]) == LABEL + b(f["handshake_hash"]) and v2["label_session"] == LABEL.decode())
        check(f"v2: {tag} id/prove signature verifies (low-s) under the key the certificate gives",
              es256_ok(r.get("proof_pub", b"\x04" + bytes(64)), b(p["sig_input"]), sig) and r.get("proof_pub") == b(p["proof_pub"]))
        check(f"v2: {tag} id/prove response body is {{1: sig}} and valid CDDL",
              cbor2.loads(b(p["response_body"])) == {1: sig} and env["cddl_ok"]("id-prove-resp", b(p["response_body"])))
        hs = b(p["negative_high_s"])
        check(f"v2: {tag} the high-s twin of that signature is refused",
              hs[:32] == sig[:32] and int.from_bytes(hs[32:], "big") == N - int.from_bytes(sig[32:], "big")
              and not es256_ok(b(p["proof_pub"]), b(p["sig_input"]), hs))
        check(f"v2: {tag} a signature made for another connection is refused",
              not es256_ok(b(p["proof_pub"]), b(p["sig_input"]), b(p["negative_other_connection"])))
        cl = f["claim"]
        chal = H(b"batman-claim-v1" + b(cl["nonce"]) + b(f["handshake_hash"]) + H(r.get("cert", b"")) + b(env["K"]["owner_sign_pub"]))
        od = b(v["claim_checkmac"]["other_data"])
        sn = b(cl["claim_sn"])
        inp = b(env["K"]["claim_secret"]) + chal + od[0:4] + bytes(8) + od[4:7] + sn[8:9] + od[7:11] + sn[0:2] + od[11:13]
        check(f"v2: {tag} ClientChal binds the certificate, and the claim response is over claim_sn",
              chal == b(cl["client_chal"]) and inp == b(cl["checkmac_input_88B"]) and H(inp) == b(cl["response"]))
    cid = b(chip["device_id"])
    od = b(v["claim_checkmac"]["other_data"])
    wrong = b(env["K"]["claim_secret"]) + b(chip["claim"]["client_chal"]) + od[0:4] + bytes(8) + od[4:7] + cid[8:9] + od[7:11] + cid[0:2] + od[11:13]
    check("v2: chip claim response made over the node id is another value (the chip compares with its serial)",
          H(wrong) == b(chip["claim"]["negative_response_over_node_id"]) != b(chip["claim"]["response"]))
    check("v2: file claim_sn is the node id; chip claim_sn is the chip serial",
          filef["claim"]["claim_sn"] == filef["device_id"] and chip["claim"]["claim_sn"] == chip["chip_sn"])
    check("v2: the proof of one form does not verify under the other form's key",
          not es256_ok(b(filef["id_prove"]["proof_pub"]), b(chip["id_prove"]["sig_input"]), b(chip["id_prove"]["sig"])))

    # --- v1 is told apart by its key set
    check("v2: the v1 node_cert (keys 1-7) is classified as v1, not refused, not v2",
          classify(b(v["node_cert"]["cbor"]), rs, root, es256_ok) == {"form": "v1"}
          and not env["cddl_ok"]("node-cert-v2", b(v["node_cert"]["cbor"])))

    # --- every negative is refused, for the reason class the vectors name
    seen = {}
    for e in v2["negative"]:
        try:
            got = "accepted as " + classify(b(e["node_cert"]), rs, root, es256_ok)["form"]
        except Refuse as x:
            got = x.args[0]
        check(f"v2: refused ({e['reason']}): {e['name']}", got == e["reason"])
        seen[e["reason"]] = seen.get(e["reason"], 0) + 1
    check("v2: every reason class has at least one negative",
          set(seen) == {"fields", "sn", "profile", "root-signature", "sig-ecdh", "static"})

    # --- a join request carrying the chip form (offline: no handshake, so no key 2 check and no proof)
    j = v2["join_request_chip"]
    t = cbor2.loads(b(j["object"]))
    payload = cbor2.loads(t.value[2])
    nc = cbor2.dumps(payload[2], canonical=True)
    try:
        r = classify(nc, None, root, es256_ok)
    except Refuse as x:
        r = {"form": "refused:" + x.args[0]}
    check("v2: join request with the chip form: signed by the owner key, node_cert accepted offline",
          env["sign1_quiet"](b(j["object"]), b(env["K"]["owner_sign_pub"])) and r.get("form") == "chip")
    check("v2: join request: device_id, ecdh_pub (slot 2) and claim_sn (chip serial) from the certificate",
          r.get("device_id") == j["device_id"] and r.get("ecdh_pub") == b(j["ecdh_pub"]) and r.get("claim_sn") == b(j["claim_sn"]))
