#!/usr/bin/env python3
"""Generate test vectors for docs/design/219-protocol.md (v0.6).

Everything is deterministic: keys are derived from fixed seeds and every ECDSA
signature uses RFC 6979 (deterministic_signing=True), so running this script
again produces byte-identical output.

    python gen.py > vectors.json

Requires: cryptography >= 44, cbor2, noiseprotocol (see requirements.txt).
These vectors use the PRODUCTION labels and prologue; they are not secrets
and must never be used as real keys.
"""
import hashlib
import hmac
import json
import sys

import cbor2
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec, x25519
from cryptography.hazmat.primitives.asymmetric.utils import decode_dss_signature
from cryptography.hazmat.primitives.ciphers.aead import ChaCha20Poly1305
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
from cryptography.x509.oid import NameOID
import datetime
from noise.connection import Keypair, NoiseConnection

P256_N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551


# ------------------------------------------------------------------ helpers
def H(b: bytes) -> bytes:
    return hashlib.sha256(b).digest()


def seed(name: str) -> bytes:
    return H(b"batman-test-vector/" + name.encode())


def p256(name: str) -> ec.EllipticCurvePrivateKey:
    d = int.from_bytes(seed(name), "big") % (P256_N - 1) + 1
    return ec.derive_private_key(d, ec.SECP256R1())


def pub65(k) -> bytes:
    pk = k.public_key() if hasattr(k, "public_key") else k
    return pk.public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


def es256(k: ec.EllipticCurvePrivateKey, msg: bytes) -> bytes:
    der = k.sign(msg, ec.ECDSA(hashes.SHA256(), deterministic_signing=True))
    r, s = decode_dss_signature(der)
    if s > P256_N // 2:          # low-s (§7.1): high-s signatures are rejected by receivers
        s = P256_N - s
    return r.to_bytes(32, "big") + s.to_bytes(32, "big")


def x25519_key(name: str):
    sk = x25519.X25519PrivateKey.from_private_bytes(seed(name))
    raw_sk = sk.private_bytes(serialization.Encoding.Raw, serialization.PrivateFormat.Raw,
                              serialization.NoEncryption())
    raw_pk = sk.public_key().public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)
    return raw_sk, raw_pk


def hkdf(ikm: bytes, info: bytes, length: int = 32) -> bytes:
    return HKDF(algorithm=hashes.SHA256(), length=length, salt=None, info=info).derive(ikm)


def _det(o):
    """RFC 8949 §4.2.1 core deterministic encoding: map keys sorted by their encoded bytes (bytewise)."""
    if isinstance(o, dict):
        items = [(cbor2.dumps(_det(k)), _det(k), _det(v)) for k, v in o.items()]
        items.sort(key=lambda t: t[0])
        return {k: v for _, k, v in items}
    if isinstance(o, list):
        return [_det(x) for x in o]
    if isinstance(o, tuple):
        return [_det(x) for x in o]
    if isinstance(o, cbor2.CBORTag):
        return cbor2.CBORTag(o.tag, _det(o.value))
    return o


def det_dumps(o) -> bytes:
    return cbor2.dumps(_det(o))     # cbor2 keeps insertion order when canonical=False; ints are always shortest


def cb(obj) -> bytes:
    """Deterministic CBOR, RFC 8949 bytewise key order (v0.7; v0.6 used cbor2 length-first, identical for these maps)."""
    return det_dumps(obj)


def item(raw: bytes):
    """Embed an already-encoded COSE object as a nested CBOR item (not as a bstr)."""
    return cbor2.loads(raw)


def hx(b: bytes) -> str:
    return b.hex()


def u32be(n: int) -> bytes:
    return n.to_bytes(4, "big")


# ------------------------------------------------------------------ fixed inputs
SN = bytes.fromhex("0123a5f0c3e1b74dee")          # 608B serial (9 B): 01 23 .. EE like a real ATECC608; synthetic (#267: must not contain the lab-key literal the leak canary blocks)
DEVICE_ID = SN.hex()                              # v0.7 §3.3: device_id = lowercase hex(sn), 18 chars
BOOT_ID = seed("boot_id")[:16]
NET_ID = seed("net_id")[:16]
NET_VERSION = 1
CLAIM_SECRET = seed("claim_secret")
OWNER_TAG_KEY = seed("owner_tag_key")
ADV_OWNER_KEY = seed("adv_owner_key")
NET_ROOT = seed("net_root")
OTHER_DATA = bytes([0x08, 0, 0, 0]) + bytes(9)   # §5.4, 13 B

root_key = p256("dev-root-ca")
dac_key = p256("dac")
node_ecdh = p256("node-ecdh")
owner_sign = p256("owner-sign")
owner_enc = p256("owner-enc")
admin_key = p256("admin")
cose_eph = p256("cose-ephemeral")
cose_eph_member = p256("cose-ephemeral-member")

s_node_sk, s_node_pk = x25519_key("s_node")
phone_e_sk, phone_e_pk = x25519_key("phone-ephemeral")
node_e_sk, node_e_pk = x25519_key("node-ephemeral")
fake_e_sk, fake_e_pk = x25519_key("fake-ephemeral")

out = {"meta": {
    "spec": "docs/design/219-protocol.md v0.7",
    "note": "Deterministic test vectors. Keys derive from SHA-256('batman-test-vector/' + name). Not real keys.",
}}

# ------------------------------------------------------------------ certificates (DER)
T0 = datetime.datetime(2026, 1, 1, tzinfo=datetime.timezone.utc)
T1 = datetime.datetime(2046, 1, 1, tzinfo=datetime.timezone.utc)
root_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "Batman Test Root")])
root_cert = (x509.CertificateBuilder()
             .subject_name(root_name).issuer_name(root_name)
             .public_key(root_key.public_key()).serial_number(1)
             .not_valid_before(T0).not_valid_after(T1)
             .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
             .sign(root_key, hashes.SHA256(), ecdsa_deterministic=True))
dac_cert = (x509.CertificateBuilder()
            .subject_name(x509.Name([
                x509.NameAttribute(NameOID.COMMON_NAME, DEVICE_ID),
                x509.NameAttribute(NameOID.SERIAL_NUMBER, SN.hex()),
            ]))
            .issuer_name(root_name)
            .public_key(dac_key.public_key()).serial_number(2)
            .not_valid_before(T0).not_valid_after(T1)
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
            .sign(root_key, hashes.SHA256(), ecdsa_deterministic=True))
ROOT_DER = root_cert.public_bytes(serialization.Encoding.DER)
DAC_DER = dac_cert.public_bytes(serialization.Encoding.DER)
DAC_PUB = pub65(dac_key)
DAC_PUB_HASH = H(DAC_PUB)

out["keys"] = {
    "root_ca_cert_der": hx(ROOT_DER),
    "dac_cert_der": hx(DAC_DER),
    "dac_pub": hx(DAC_PUB),
    "dac_pub_hash": hx(DAC_PUB_HASH),
    "node_ecdh_pub": hx(pub65(node_ecdh)),
    "owner_sign_pub": hx(pub65(owner_sign)),
    "owner_enc_pub": hx(pub65(owner_enc)),
    "admin_pub": hx(pub65(admin_key)),
    "s_node_priv": hx(s_node_sk), "s_node_pub": hx(s_node_pk),
    "phone_ephemeral_priv": hx(phone_e_sk), "phone_ephemeral_pub": hx(phone_e_pk),
    "node_ephemeral_priv": hx(node_e_sk), "node_ephemeral_pub": hx(node_e_pk),
    "claim_secret": hx(CLAIM_SECRET),
    "owner_tag_key": hx(OWNER_TAG_KEY),
    "adv_owner_key": hx(ADV_OWNER_KEY),
    "net_root": hx(NET_ROOT),
    "net_id": hx(NET_ID),
    "sn": hx(SN),
    "boot_id": hx(BOOT_ID),
    "device_id": DEVICE_ID,
    "p256_private_scalars_note": "d = (int(SHA-256('batman-test-vector/'+name)) mod (n-1)) + 1 for names "
                                 "dev-root-ca, dac, node-ecdh, owner-sign, owner-enc, admin, cose-ephemeral, "
                                 "cose-ephemeral-member, admin2, cose-ephemeral-v2",
}

# ------------------------------------------------------------------ node_cert (§3.3)
sig_static = es256(dac_key, b"batman-node-static-v1" + s_node_pk + BOOT_ID)
sig_ecdh = es256(dac_key, b"batman-node-ecdh-v1" + pub65(node_ecdh))
node_cert = {1: [DAC_DER], 2: s_node_pk, 3: BOOT_ID, 4: pub65(node_ecdh),
             5: sig_static, 6: sig_ecdh, 7: SN}
NODE_CERT = cb(node_cert)
out["node_cert"] = {
    "sig_static_input": hx(b"batman-node-static-v1" + s_node_pk + BOOT_ID),
    "sig_static": hx(sig_static),
    "sig_ecdh_input": hx(b"batman-node-ecdh-v1" + pub65(node_ecdh)),
    "sig_ecdh": hx(sig_ecdh),
    "cbor": hx(NODE_CERT),
}

# ------------------------------------------------------------------ HKDF (§6)
PSK_OWNER = hkdf(OWNER_TAG_KEY, b"batman-psk-owner-v1" + DEVICE_ID.encode())
PSK_MEMBER = hkdf(NET_ROOT, b"batman-psk-member-v1" + NET_ID + u32be(NET_VERSION))
ADV_OWNER = hkdf(ADV_OWNER_KEY, b"batman-adv-owner-v1" + DEVICE_ID.encode())
ADV_MEMBER = hkdf(NET_ROOT, b"batman-adv-member-v1" + NET_ID + u32be(NET_VERSION))
out["hkdf"] = {
    "psk_owner": hx(PSK_OWNER), "psk_member": hx(PSK_MEMBER),
    "adv_owner": hx(ADV_OWNER), "adv_member": hx(ADV_MEMBER),
    "note": "HKDF-SHA256, salt empty, L = 32; info = label || fields (device_id ASCII, last)",
}

# ------------------------------------------------------------------ advert identifier (#329; 219 §4.1, §6)
ADV_CID = 0xFFFF                                  # development images; a Bluetooth SIG company id before v3.0 PROD
ADV_ID_NONCE = seed("adv_id_nonce")[:3]
ADV_ID_TAG = hmac.new(ADV_OWNER, b"batman-adv-id-v1" + ADV_ID_NONCE, hashlib.sha256).digest()[:3]
out["adv_id"] = {
    "cid": ADV_CID, "nonce": hx(ADV_ID_NONCE), "tag": hx(ADV_ID_TAG),
    "ad": hx(bytes([9, 0xFF]) + ADV_CID.to_bytes(2, "little") + ADV_ID_NONCE + ADV_ID_TAG),
    "note": "tag = HMAC-SHA256(adv_owner, 'batman-adv-id-v1' || nonce)[0..3]; ad = len 0x09, type 0xFF, cid LE, nonce, tag",
}


# ------------------------------------------------------------------ Noise (§3)
def noise_run(name: bytes, prologue: bytes, psk: bytes | None, payload2: bytes, first_request: bytes):
    ini = NoiseConnection.from_name(name)
    res = NoiseConnection.from_name(name)
    ini.set_as_initiator()
    res.set_as_responder()
    for c in (ini, res):
        c.set_prologue(prologue)
        if psk is not None:
            c.set_psks(psk)
    ini.set_keypair_from_private_bytes(Keypair.EPHEMERAL, phone_e_sk)
    res.set_keypair_from_private_bytes(Keypair.STATIC, s_node_sk)
    res.set_keypair_from_private_bytes(Keypair.EPHEMERAL, node_e_sk)
    ini.start_handshake()
    res.start_handshake()
    m1 = ini.write_message(b"")
    res.read_message(m1)
    m2 = res.write_message(payload2)
    p2 = ini.read_message(m2)
    assert p2 == payload2 and ini.handshake_finished and res.handshake_finished
    h = ini.get_handshake_hash()
    assert h == res.get_handshake_hash()
    t1 = ini.encrypt(first_request)
    assert res.decrypt(t1) == first_request
    return m1, m2, h, t1


PROLOGUE_UNCLAIMED = b"batman-prov/1\x00ble\x00" + DEVICE_ID.encode()
PROLOGUE_CLAIMED = b"batman-prov/1\x00ble\x00"
REQ_INFO = cb({0: [1, 0], 1: 1, 2: "info", 3: {}})

m1, m2, H_NX, t1 = noise_run(b"Noise_NX_25519_ChaChaPoly_SHA256", PROLOGUE_UNCLAIMED, None, NODE_CERT, REQ_INFO)
out["noise_nx"] = {
    "protocol": "Noise_NX_25519_ChaChaPoly_SHA256",
    "prologue": hx(PROLOGUE_UNCLAIMED),
    "msg1": hx(m1), "msg2": hx(m2),
    "msg2_payload": "node_cert.cbor",
    "handshake_hash": hx(H_NX),
    "first_transport_plaintext": hx(REQ_INFO),
    "first_transport_message": hx(t1),
}

m1p, m2p, H_PSK, t1p = noise_run(b"Noise_NXpsk0_25519_ChaChaPoly_SHA256", PROLOGUE_CLAIMED, PSK_OWNER,
                                 NODE_CERT, REQ_INFO)
out["noise_nxpsk0_owner"] = {
    "protocol": "Noise_NXpsk0_25519_ChaChaPoly_SHA256",
    "prologue": hx(PROLOGUE_CLAIMED),
    "psk": "hkdf.psk_owner",
    "msg1": hx(m1p), "msg2": hx(m2p),
    "handshake_hash": hx(H_PSK),
    "first_transport_message": hx(t1p),
}

# ------------------------------------------------------------------ owner auth / claim / peer (§3.5, §5.4)
OWNER_KEY_ID = H(pub65(owner_sign))
auth_input = b"batman-owner-auth-v1" + H_PSK + OWNER_KEY_ID
out["auth_owner"] = {"owner_key_id": hx(OWNER_KEY_ID), "input": hx(auth_input),
                     "sig": hx(es256(owner_sign, auth_input)), "uses": "noise_nxpsk0_owner.handshake_hash"}

CLAIM_NONCE = seed("claim-nonce")
client_chal = H(b"batman-claim-v1" + CLAIM_NONCE + H_NX + H(DAC_DER) + pub65(owner_sign))
od = OTHER_DATA
checkmac_input = (CLAIM_SECRET + client_chal + od[0:4] + bytes(8) + od[4:7] + SN[8:9]
                  + od[7:11] + SN[0:2] + od[11:13])
assert len(checkmac_input) == 88
out["claim_checkmac"] = {
    "nonce": hx(CLAIM_NONCE), "uses": "noise_nx.handshake_hash",
    "client_chal": hx(client_chal), "other_data": hx(od),
    "checkmac_input_88B": hx(checkmac_input), "response": hx(H(checkmac_input)),
}
sig_enc = es256(owner_sign, b"batman-owner-enc-v1" + pub65(owner_enc))
out["owner_enc"] = {"sig_enc_input": hx(b"batman-owner-enc-v1" + pub65(owner_enc)), "sig_enc": hx(sig_enc)}

NONCE_APP, NONCE_NODE = seed("peer-nonce-app"), seed("peer-nonce-node")
peer_input = b"batman-peer-v1" + NONCE_APP + NONCE_NODE + H_PSK
out["peers_challenge"] = {"nonce_app": hx(NONCE_APP), "nonce_node": hx(NONCE_NODE), "input": hx(peer_input),
                          "sig": hx(es256(dac_key, peer_input)), "uses": "noise_nxpsk0_owner.handshake_hash"}


# ------------------------------------------------------------------ COSE (§7)
def sign1(key, payload: bytes, ctype: str, label: bytes):
    protected = cb({1: -7, 3: ctype})
    to_sign = cb(["Signature1", protected, label, payload])
    sig = es256(key, to_sign)
    return cbor2.dumps(cbor2.CBORTag(18, [protected, {}, payload, sig]), canonical=True), to_sign


LABEL_OF = {"batman/netcfg": b"batman-netcfg-v1", "batman/members": b"batman-members-v1",
            "batman/secrets": b"batman-secrets-v1", "batman/msecrets": b"batman-msecrets-v1",
            "batman/invite": b"batman-invite-v1", "batman/joinreq": b"batman-joinreq-v1"}


def object_hash(raw: bytes) -> bytes:
    """§7.1 OBJECT HASH = SHA-256(cbor(Sig_structure)); independent of signature and unprotected header."""
    prot, _unprot, payload, _sig = cbor2.loads(raw).value
    label = LABEL_OF[cbor2.loads(prot)[3]]
    return H(cb(["Signature1", prot, label, payload]))


def encrypt(plain: bytes, label: bytes, target_pub_key, target_hash: bytes, eph_key, iv: bytes, version: int = 1):
    body_prot = cb({1: 24})
    rec_prot = cb({1: -25})
    epk = pub65(eph_key)
    cose_key = {1: 2, -1: 1, -2: epk[1:33], -3: epk[33:65]}
    z = eph_key.exchange(ec.ECDH(), target_pub_key)
    ctx = cb([24, [None, None, None], [target_hash, None, None], [256, rec_prot, NET_ID + u32be(version)]])
    cek = hkdf(z, ctx)
    aad = cb(["Encrypt", body_prot, label])
    ct = ChaCha20Poly1305(cek).encrypt(iv, plain, aad)
    obj = cbor2.CBORTag(96, [body_prot, {5: iv}, ct, [[rec_prot, {-1: cose_key}, b""]]])
    return obj, {"ecdh_z": hx(z), "kdf_context": hx(ctx), "cek": hx(cek), "enc_structure": hx(aad)}


NETCFG_PAYLOAD = cb({1: NET_ID, 2: NET_VERSION, 3: None, 4: "家裡網路", 5: "TW",
                     6: {1: "batman-test", 2: 40, 3: 4}, 8: [pub65(admin_key)]})
NETCFG, netcfg_tbs = sign1(admin_key, NETCFG_PAYLOAD, "batman/netcfg", b"batman-netcfg-v1")

MEMBERS_PAYLOAD = cb({1: NET_ID, 2: NET_VERSION, 3: None,
                      4: [{1: DAC_PUB_HASH, 2: pub65(node_ecdh), 3: "客廳", 4: pub65(owner_sign),
                           5: pub65(owner_enc)}],
                      5: [], 6: [], 7: []})
MEMBERS, members_tbs = sign1(admin_key, MEMBERS_PAYLOAD, "batman/members", b"batman-members-v1")

SECRETS_PLAIN = cb({1: "correct-horse-battery", 2: NET_ROOT, 4: "team-ap-pass"})
enc_obj, enc_detail = encrypt(SECRETS_PLAIN, b"batman-secrets-v1", node_ecdh.public_key(), DAC_PUB_HASH,
                              cose_eph, seed("iv-secrets")[:12])
SECRETS_PAYLOAD = cb({1: NET_ID, 2: NET_VERSION, 3: DAC_PUB_HASH, 4: enc_obj})
SECRETS, _ = sign1(admin_key, SECRETS_PAYLOAD, "batman/secrets", b"batman-secrets-v1")

OWNER_ENC_HASH = H(pub65(owner_enc))
MS_PLAIN = cb({2: NET_ROOT})
ms_enc, ms_detail = encrypt(MS_PLAIN, b"batman-msecrets-v1", owner_enc.public_key(), OWNER_ENC_HASH,
                            cose_eph_member, seed("iv-msecrets")[:12])
MS_PAYLOAD = cb({1: NET_ID, 2: NET_VERSION, 3: OWNER_ENC_HASH, 4: ms_enc})
MSECRETS, _ = sign1(admin_key, MS_PAYLOAD, "batman/msecrets", b"batman-msecrets-v1")

INVITE_ID = seed("invite-id")[:16]
INVITE_REMOTE_PAYLOAD = cb({1: NET_ID, 2: INVITE_ID, 3: 1, 4: item(NETCFG), 5: pub65(admin_key)})
INVITE_REMOTE, _ = sign1(admin_key, INVITE_REMOTE_PAYLOAD, "batman/invite", b"batman-invite-v1")
INVITE_INPERSON_PAYLOAD = cb({1: NET_ID, 2: seed("invite-id-2")[:16], 3: 0, 4: item(NETCFG), 5: pub65(admin_key),
                              6: "correct-horse-battery"})
INVITE_INPERSON, _ = sign1(admin_key, INVITE_INPERSON_PAYLOAD, "batman/invite",
                           b"batman-invite-v1")

JOINREQ_PAYLOAD = cb({1: object_hash(INVITE_REMOTE), 2: node_cert, 3: pub65(owner_sign), 4: pub65(owner_enc),
                      5: sig_enc, 6: "客廳"})
JOINREQ, _ = sign1(owner_sign, JOINREQ_PAYLOAD, "batman/joinreq", b"batman-joinreq-v1")

APPROVAL = cb({2: item(MEMBERS), 3: item(SECRETS), 4: item(MSECRETS)})   # net_config omitted: the joiner already has it from the invite
QR_INVITE = cb({1: 1, 2: INVITE_REMOTE})
QR_APPROVAL = cb({1: 3, 2: APPROVAL})

SAS_DIGEST = H(b"batman-sas-v1" + object_hash(INVITE_REMOTE) + object_hash(JOINREQ))
SAS = f"{int.from_bytes(SAS_DIGEST, 'big') % 1_000_000:06d}"     # §5.5: big-endian integer mod 10^6, zero-padded

# ------------------------------------------------------------------ version chain (§7.1, §7.5)
admin2 = p256("admin2")
NETCFG_V2_PAYLOAD = cb({1: NET_ID, 2: 2, 3: object_hash(NETCFG), 4: "家裡網路", 5: "TW",
                        6: {1: "batman-test", 2: 40, 3: 4}, 8: [pub65(admin_key), pub65(admin2)]})
NETCFG_V2, _ = sign1(admin_key, NETCFG_V2_PAYLOAD, "batman/netcfg", b"batman-netcfg-v1")   # signed by a v1 admin
NETCFG_V3_PAYLOAD = cb({1: NET_ID, 2: 3, 3: object_hash(NETCFG_V2), 4: "家裡網路", 5: "TW",
                        6: {1: "batman-test", 2: 40, 3: 4}, 8: [pub65(admin2)]})
NETCFG_V3, _ = sign1(admin2, NETCFG_V3_PAYLOAD, "batman/netcfg", b"batman-netcfg-v1")       # admin2 is a v2 admin
out["version_chain"] = {
    "rule": "version v+1 is verified against version v's admins; prev_hash = OBJECT HASH of version v",
    "admin2_pub": hx(pub65(admin2)),
    "v1_object_hash": hx(object_hash(NETCFG)),
    "v2": hx(NETCFG_V2), "v2_object_hash": hx(object_hash(NETCFG_V2)),
    "v3": hx(NETCFG_V3),
    "note": "v3 is valid (admin2 is in v2.admins) but would be INVALID if checked against v1.admins",
}

# ------------------------------------------------------------------ network/update, one step (docs/design/254-net-update-members.md)
MEMBERS_V2_PAYLOAD = cb({1: NET_ID, 2: 2, 3: object_hash(MEMBERS),
                         4: [{1: DAC_PUB_HASH, 2: pub65(node_ecdh), 3: "客廳", 4: pub65(owner_sign),
                              5: pub65(owner_enc)}],
                         5: [], 6: [], 7: []})
MEMBERS_V2, _ = sign1(admin_key, MEMBERS_V2_PAYLOAD, "batman/members", b"batman-members-v1")   # by a v1 admin
SECRETS_V2_PLAIN = cb({1: "correct-horse-battery-v2", 2: seed("net_root_v2"), 4: "team-ap-pass"})
enc_v2, _ = encrypt(SECRETS_V2_PLAIN, b"batman-secrets-v1", node_ecdh.public_key(), DAC_PUB_HASH,
                    p256("cose-ephemeral-v2"), seed("iv-secrets-v2")[:12], version=2)
SECRETS_V2, _ = sign1(admin_key, cb({1: NET_ID, 2: 2, 3: DAC_PUB_HASH, 4: enc_v2}), "batman/secrets", b"batman-secrets-v1")
out["network_update"] = {
    "rule": "network/update body {1: [+ {1: net_config, 2: member_list, ?3: net_secrets}]}; net_secrets in the last "
            "step only, with the net_id / version of that step's net_config; every step's objects verified against "
            "the previous version's admins",
    "applies_after": "network/join with cose.net_config.sign1 + cose.net_secrets.sign1 (version 1)",
    "body_v2": hx(cb({1: [{1: item(NETCFG_V2), 2: item(MEMBERS_V2), 3: item(SECRETS_V2)}]})),
    "stale_body_v2": hx(cb({1: [{1: item(NETCFG_V2), 2: item(MEMBERS_V2), 3: item(SECRETS)}]})),
    "sae_v2": "correct-horse-battery-v2",
    "net_root_v2": hx(seed("net_root_v2")),
    "note": "stale_body_v2 pairs v2's net_config with the version-1 secrets: a node must refuse it (E_BAD_OBJECT)",
}

out["cose"] = {
    "net_config": {"payload": hx(NETCFG_PAYLOAD), "sig_structure": hx(netcfg_tbs), "sign1": hx(NETCFG)},
    "member_list": {"payload": hx(MEMBERS_PAYLOAD), "sig_structure": hx(members_tbs), "sign1": hx(MEMBERS)},
    "net_secrets": {"plaintext": hx(SECRETS_PLAIN), **enc_detail, "sign1": hx(SECRETS)},
    "member_secrets": {"plaintext": hx(MS_PLAIN), **ms_detail, "sign1": hx(MSECRETS)},
    "invite_remote": hx(INVITE_REMOTE),
    "invite_in_person": hx(INVITE_INPERSON),
    "join_request": hx(JOINREQ),
    "approval_bundle": hx(APPROVAL),
    "qr_invite_object": hx(QR_INVITE),
    "qr_approval_object": hx(QR_APPROVAL),
    "qr_sizes_bytes": {"invite": len(QR_INVITE), "join_request": len(cb({1: 2, 2: JOINREQ})),
                       "approval": len(QR_APPROVAL)},
}
out["sas"] = {"digest": hx(SAS_DIGEST), "sas": SAS,
              "rule": "first 6 decimal digits = int(SHA-256('batman-sas-v1'||H(invite)||H(join_request))) mod 10^6"}


# ------------------------------------------------------------------ GATT framing (§4.1)
def frames(msg: bytes, frame_limit: int):
    data_max = frame_limit - 3
    chunks = [msg[i:i + data_max] for i in range(0, len(msg), data_max)]
    res = []
    for i, c in enumerate(chunks):
        flags = (1 if i == 0 else 0) | (2 if i == len(chunks) - 1 else 0)
        res.append(bytes([flags]) + (i & 0xFFFF).to_bytes(2, "big") + c)
    return res


fr = frames(m1, 20)
out["gatt_framing"] = {
    "input": "noise_nx.msg1", "frame_limit": 20, "data_per_frame": 17,
    "frames": [hx(f) for f in fr],
    "invalid_cases": [
        "seq jumps (0, 2): abort connection",
        "reassembled length > 65535: abort connection",
        "frame without start flag while idle: abort connection",
    ],
}

# ------------------------------------------------------------------ v0.7 (#254 stage 1)
# file backend identity (§3.3, §9): sn = SHA-256(dac_pub)[:9], device_id = hex(sn), self-signed dev cert
dev_key = p256("dev-node")
SN_FILE = H(pub65(dev_key))[:9]
DEVICE_ID_FILE = SN_FILE.hex()
DEV_T0 = datetime.datetime(2020, 1, 1, tzinfo=datetime.timezone.utc)
DEV_T1 = datetime.datetime(2120, 1, 1, tzinfo=datetime.timezone.utc)
dev_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "dev:" + DEVICE_ID_FILE),
                      x509.NameAttribute(NameOID.SERIAL_NUMBER, SN_FILE.hex())])
dev_cert = (x509.CertificateBuilder()
            .subject_name(dev_name).issuer_name(dev_name)
            .public_key(dev_key.public_key()).serial_number(1)
            .not_valid_before(DEV_T0).not_valid_after(DEV_T1)
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
            .sign(dev_key, hashes.SHA256(), ecdsa_deterministic=True))
forged_key = p256("forged-dev")      # a stranger who saw the QR: same CN / serialNumber, own key
forged_cert = (x509.CertificateBuilder()
               .subject_name(dev_name).issuer_name(dev_name)
               .public_key(forged_key.public_key()).serial_number(1)
               .not_valid_before(DEV_T0).not_valid_after(DEV_T1)
               .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
               .sign(forged_key, hashes.SHA256(), ecdsa_deterministic=True))
out["identity_file"] = {
    "dac_pub": hx(pub65(dev_key)),
    "sn": hx(SN_FILE),
    "device_id": DEVICE_ID_FILE,
    "dev_cert_der": hx(dev_cert.public_bytes(serialization.Encoding.DER)),
    "forged_dev_cert_der": hx(forged_cert.public_bytes(serialization.Encoding.DER)),
    "rule": "sn = SHA-256(SEC1 65 B dac_pub)[:9]; device_id = lowercase hex(sn) (18 chars); "
            "self-signed, CN = 'dev:' + device_id, serialNumber = hex(sn), 2020-01-01 .. 2120-01-01",
}

# psk_replay (§6): HKDF over the P-256 ECDH x-coordinate between the node's ECDH key and the owner's
# encryption key; the app computes the same z from its side
Z_NODE = node_ecdh.exchange(ec.ECDH(), owner_enc.public_key())
Z_APP = owner_enc.exchange(ec.ECDH(), node_ecdh.public_key())
assert Z_NODE == Z_APP
PSK_REPLAY = hkdf(Z_NODE, b"batman-psk-replay-v1" + DEVICE_ID.encode())
out["psk_replay"] = {
    "ecdh_z": hx(Z_NODE),
    "info": hx(b"batman-psk-replay-v1" + DEVICE_ID.encode()),
    "psk_replay": hx(PSK_REPLAY),
    "note": "z = x-coordinate of ECDH(node_ecdh_priv, owner_enc_pub) == ECDH(owner_enc_priv, node ecdh_pub); "
            "HKDF-SHA256, salt empty, L = 32",
}
m1r, m2r, H_REPLAY, t1r = noise_run(b"Noise_NXpsk0_25519_ChaChaPoly_SHA256", PROLOGUE_CLAIMED, PSK_REPLAY,
                                    NODE_CERT, REQ_INFO)
out["noise_nxpsk0_replay"] = {
    "protocol": "Noise_NXpsk0_25519_ChaChaPoly_SHA256",
    "prologue": hx(PROLOGUE_CLAIMED),
    "psk": "psk_replay.psk_replay",
    "msg1": hx(m1r), "msg2": hx(m2r),
    "handshake_hash": hx(H_REPLAY),
    "first_transport_message": hx(t1r),
}


# owner-op (§5.7)
def owner_op(key, h: bytes, nonce_helper: bytes, verb: str, body_wo_op: dict):
    args_hash = H(cb(body_wo_op))
    vb = verb.encode()
    assert 1 <= len(vb) <= 255
    msg = b"batman-owner-op-v1" + h + nonce_helper + bytes([len(vb)]) + vb + args_hash
    return {1: verb, 2: es256(key, msg)}, msg, args_hash


NONCE_HELPER = seed("nonce-helper")
join_body = {1: item(NETCFG), 2: item(MEMBERS), 3: item(SECRETS)}
op_join, op_join_msg, op_join_ah = owner_op(owner_sign, H_PSK, NONCE_HELPER, "network/join", join_body)
REQ_JOIN = cb({0: [1, 0], 1: 3, 2: "network/join", 3: {**join_body, 31: op_join},
               7: seed("idem-join")[:16]})
out["owner_op"] = {
    "uses": "noise_nxpsk0_owner.handshake_hash",
    "nonce_helper": hx(NONCE_HELPER),
    "verb": "network/join",
    "args_hash": hx(op_join_ah),
    "input": hx(op_join_msg),
    "sig": hx(op_join[2]),
    "request_network_join": hx(REQ_JOIN),
    "request_type_mismatch": hx(cb({0: [1, 0], 1: 7, 2: "network/leave", 3: {**join_body, 31: op_join}})),
    "rule": "sig = ES256_owner('batman-owner-op-v1' || h || nonce_helper || u8(len(verb)) || verb || args_hash); "
            "args_hash = SHA-256(deterministic CBOR of the request body without key 31)",
}
out["op_nonce"] = {
    "request": hx(cb({0: [1, 0], 1: 2, 2: "op/nonce", 3: {}})),
    "response": hx(cb({1: 2, 4: 0, 3: {1: NONCE_HELPER}})),
}

# claim/replay (§5.3, §5.4): psk_replay session; ClientChal with this session's h and the STORED owner_pub
REPLAY_NONCE = seed("replay-claim-nonce")
NONCE_HELPER_R = seed("nonce-helper-replay")
chal_r = H(b"batman-claim-v1" + REPLAY_NONCE + H_REPLAY + H(DAC_DER) + pub65(owner_sign))
inp_r = (CLAIM_SECRET + chal_r + od[0:4] + bytes(8) + od[4:7] + SN[8:9] + od[7:11] + SN[0:2] + od[11:13])
RESP_R = H(inp_r)
op_r, op_r_msg, op_r_ah = owner_op(owner_sign, H_REPLAY, NONCE_HELPER_R, "claim/replay", {1: RESP_R})
out["claim_replay"] = {
    "uses": "noise_nxpsk0_replay.handshake_hash",
    "nonce": hx(REPLAY_NONCE),
    "client_chal": hx(chal_r),
    "response": hx(RESP_R),
    "nonce_helper": hx(NONCE_HELPER_R),
    "owner_op_input": hx(op_r_msg),
    "owner_op_sig": hx(op_r[2]),
    "request": hx(cb({0: [1, 0], 1: 4, 2: "claim/replay", 3: {1: RESP_R, 31: op_r}})),
    "response_envelope": hx(cb({1: 4, 4: 0, 3: {1: OWNER_TAG_KEY, 2: ADV_OWNER_KEY, 3: "Vq3x-8RtL2-mN7c-Hy4p-Zk9w"[:24]}})),
}
out["status_public"] = {
    "unclaimed": hx(cb({1: [1, 0], 2: ["halow", "gps"], 3: 0, 4: False, 5: DEVICE_ID[-4:]})),
    "member_updating": hx(cb({1: [1, 0], 2: ["halow", "gps"], 3: 2, 4: True})),
    "bad_member_with_tail": hx(cb({1: [1, 0], 2: ["halow"], 3: 2, 4: False, 5: DEVICE_ID[-4:]})),
    "bad_member_with_device_id": hx(cb({1: [1, 0], 2: ["halow"], 3: 2, 4: False, 6: DEVICE_ID})),
}
out["legacy"] = {
    "response_info_legacy": hx(cb({1: 1, 4: 0, 3: {1: DEVICE_ID, 2: "C3", 3: "bcm2711", 4: "1.5.12", 5: [1, 0],
                                                   6: ["halow"], 7: 3, 8: True}})),
    "response_error_no_ssh_key": hx(cb({1: 3, 4: 6, 5: {1: "claim", 2: 10}})),
}


# ------------------------------------------------------------------ envelope examples (§5.1)
_upd_body = cb({1: [{1: item(NETCFG), 2: item(MEMBERS), 3: item(SECRETS)}]})
_half = len(_upd_body) // 2
# chunk sizing (§5.1, v0.7): every chunk ENVELOPE (keys 0/1/2/3/6/7 included) must encode to <= max_msg - 16
def _chunk_env(n_body: int) -> bytes:
    return cb({0: [1, 0], 1: 4294967295, 2: "network/update", 3: bytes(n_body), 6: {1: 65535, 2: 65535},
               7: seed("idem-upd")[:16]})
_MAXMSG = 8192
_n = _MAXMSG - 16
while len(_chunk_env(_n)) > _MAXMSG - 16:
    _n -= 1
out["chunk_boundary"] = {
    "max_msg": _MAXMSG, "limit_plaintext": _MAXMSG - 16,
    "max_body_slice": _n, "envelope_len_at_max": len(_chunk_env(_n)), "envelope_len_at_max_plus_1": len(_chunk_env(_n + 1)),
    "rule": "worst-case envelope (id 2^32-1, part 65535/65535, idem key, type network/update)",
}
out["chunking"] = {
    "rule": "chunks share id; 3 = bstr slice of the encoded body; 6 = {1: n, 2: total}",
    "body": hx(_upd_body),
    "chunk1": hx(cb({0: [1, 0], 1: 5, 2: "network/update", 3: _upd_body[:_half], 6: {1: 1, 2: 2},
                     7: seed("idem-upd")[:16]})),
    "chunk2": hx(cb({0: [1, 0], 1: 5, 2: "network/update", 3: _upd_body[_half:], 6: {1: 2, 2: 2},
                     7: seed("idem-upd")[:16]})),
}
op_reset, _, _ = owner_op(owner_sign, H_PSK, NONCE_HELPER, "reset", {})
out["envelope"] = {
    "request_info": hx(REQ_INFO),
    "response_info": hx(cb({1: 1, 4: 0, 3: {1: DEVICE_ID, 2: "C3", 3: "bcm2710", 4: "1.6.0", 5: [1, 0],
                                            6: ["halow", "gps", "ptt", "lora", "se"], 7: 0, 8: True}})),
    "response_error_unsupported": hx(cb({1: 7, 4: 6, 5: {1: "lora", 2: 7}})),
    # #255 owner reset (docs/design/255-owner-reset.md §11): an owner-op with no arguments; the OK carries when the
    # node reboots and how long to show it as rebooting. The node forgets its owner; nothing else.
    "request_reset": hx(cb({0: [1, 0], 1: 9, 2: "reset", 3: {31: op_reset}})),
    "negative_reset_with_idem": hx(cb({0: [1, 0], 1: 9, 2: "reset", 3: {31: op_reset}, 7: seed("idem")[:16]})),
    "negative_reset_without_op": hx(cb({0: [1, 0], 1: 9, 2: "reset", 3: {}})),
    "negative_reset_with_argument": hx(cb({0: [1, 0], 1: 9, 2: "reset", 3: {1: 1, 31: op_reset}})),
    "response_reset": hx(cb({1: 9, 4: 0, 3: {5: 5, 6: 150}})),
    "response_error_lock_incomplete": hx(cb({1: 5, 4: 13, 5: {}})),
}

# fake msg2 for a failed PSK (§3.4): same length, real ephemeral, random payload
out["fake_msg2_rule"] = {
    "length_equals_real_msg2": len(m2p),
    "note": "Real fresh ephemeral (e.g. fake_e_pub) || random bytes; responder performs the same DH count and "
            "waits for the session timeout before closing.",
    "fake_e_pub": hx(fake_e_pk),
}

# ------------------------------------------------------------------ v2 (#255: docs/design/255-608b-impl.md §3)
# node_cert v2 in its two forms, the per-connection proof id/prove, the claim response of a chip node, and the
# node_certs a verifier must refuse. Nothing above this line changes: v1 readers keep reading what they read.
#   file form: {1: [self-signed dev: certificate], 2: s_node, 4: ecdh_pub, 6: sig_ecdh, 7: sn}
#   chip form: {1: [certificate issued by the dev root], 2: s_node, 7: sn}     (sn = the node id, NOT the chip serial)
# The chip certificate is the profile of feed/batman-prov/src/secert (X.509 v3, subject CN se:<node id> only, issuer
# CN of 1-2 characters, one non-critical extension 2.999.1 = CBOR {0: slot 0 key, 2: slot 2 key, 7: chip serial},
# keys compressed, 2020-01-01 .. 9999-12-31 23:59:59); it is built here a second way, with Python cryptography.
from cryptography.x509.name import _ASN1Type          # noqa: E402  (PrintableString names, as Go writes them)
from cryptography.x509.oid import ObjectIdentifier    # noqa: E402

LABEL_SESSION = b"batman-node-session-v1"
OID_SE_KEYS = ObjectIdentifier("2.999.1")
SE_T0 = datetime.datetime(2020, 1, 1, tzinfo=datetime.timezone.utc)
SE_T1 = datetime.datetime(9999, 12, 31, 23, 59, 59, tzinfo=datetime.timezone.utc)
dev_root = p256("dev-root-v2")
slot0, slot1, slot2 = p256("chip-slot0"), p256("chip-slot1"), p256("chip-slot2")
CHIP_SN = bytes.fromhex("0123c15a7e60d4b9ee")          # the chip's serial: 9 B, synthetic, and never the node id
CHIP_ID = H(pub65(slot1))[:9]                          # the node id of a chip node: SHA-256(slot 1 key, 65 B)[:9]
CHIP_DEVICE_ID = CHIP_ID.hex()
assert CHIP_SN != CHIP_ID


def comp(k) -> bytes:
    pk = k.public_key() if hasattr(k, "public_key") else k
    return pk.public_bytes(serialization.Encoding.X962, serialization.PublicFormat.CompressedPoint)


def pname(cn: str) -> x509.Name:
    return x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, cn, _type=_ASN1Type.PrintableString)])


def se_ext(m: dict) -> bytes:
    return cb(m)


def se_cert(signer, cn: str, ext: bytes | None, *, subject_key=None, issuer_cn: str = "D",
            serial: int = 0x0123456789ABCDEF, more=(), critical=False) -> bytes:
    b = (x509.CertificateBuilder()
         .subject_name(pname(cn)).issuer_name(pname(issuer_cn))
         .public_key((subject_key or slot1).public_key()).serial_number(serial)
         .not_valid_before(SE_T0).not_valid_after(SE_T1))
    if ext is not None:
        b = b.add_extension(x509.UnrecognizedExtension(OID_SE_KEYS, ext), critical=critical)
    for e, crit in more:
        b = b.add_extension(e, critical=crit)
    return b.sign(signer, hashes.SHA256(), ecdsa_deterministic=True).public_bytes(serialization.Encoding.DER)


SE_EXT = se_ext({0: comp(slot0), 2: comp(slot2), 7: CHIP_SN})
SE_CN = "se:" + CHIP_DEVICE_ID
CHIP_CERT = se_cert(dev_root, SE_CN, SE_EXT)
assert len(CHIP_CERT) <= 416, len(CHIP_CERT)           # slot 8
DEV_CERT_DER = dev_cert.public_bytes(serialization.Encoding.DER)
SIG_ECDH_FILE = es256(dev_key, b"batman-node-ecdh-v1" + pub65(node_ecdh))

nc2_file = {1: [DEV_CERT_DER], 2: s_node_pk, 4: pub65(node_ecdh), 6: SIG_ECDH_FILE, 7: SN_FILE}
nc2_chip = {1: [CHIP_CERT], 2: s_node_pk, 7: CHIP_ID}
NC2_FILE, NC2_CHIP = cb(nc2_file), cb(nc2_chip)
REQ_PROVE = cb({0: [1, 0], 1: 1, 2: "id/prove", 3: {}})


def high_s(sig: bytes) -> bytes:
    r, s_ = sig[:32], int.from_bytes(sig[32:], "big")
    return r + (P256_N - s_).to_bytes(32, "big")


def v2_form(nc_raw: bytes, device_id: str, proof_key, claim_sn: bytes, cert_der: bytes) -> dict:
    prologue = b"batman-prov/1\x00ble\x00" + device_id.encode()
    a1, a2, h, t = noise_run(b"Noise_NX_25519_ChaChaPoly_SHA256", prologue, None, nc_raw, REQ_PROVE)
    sig = es256(proof_key, LABEL_SESSION + h)
    chal = H(b"batman-claim-v1" + CLAIM_NONCE + h + H(cert_der) + pub65(owner_sign))
    mac_in = CLAIM_SECRET + chal + od[0:4] + bytes(8) + od[4:7] + claim_sn[8:9] + od[7:11] + claim_sn[0:2] + od[11:13]
    return {
        "node_cert": hx(nc_raw), "device_id": device_id, "prologue": hx(prologue),
        "msg1": hx(a1), "msg2": hx(a2), "msg2_len": len(a2), "handshake_hash": hx(h),
        "id_prove": {
            "request": hx(REQ_PROVE), "first_transport_message": hx(t),
            "sig_input": hx(LABEL_SESSION + h), "sig": hx(sig), "response_body": hx(cb({1: sig})),
            "proof_pub": hx(pub65(proof_key)),
            "negative_high_s": hx(high_s(sig)),
            "negative_other_connection": hx(es256(proof_key, LABEL_SESSION + H_NX)),
        },
        "claim": {"nonce": hx(CLAIM_NONCE), "claim_sn": hx(claim_sn), "client_chal": hx(chal),
                  "checkmac_input_88B": hx(mac_in), "response": hx(H(mac_in))},
    }


V2_FILE = v2_form(NC2_FILE, DEVICE_ID_FILE, dev_key, SN_FILE, DEV_CERT_DER)
V2_CHIP = v2_form(NC2_CHIP, CHIP_DEVICE_ID, slot0, CHIP_SN, CHIP_CERT)
V2_FILE["ecdh_pub"] = hx(pub65(node_ecdh))
V2_CHIP["ecdh_pub"] = hx(pub65(slot2))                 # from the certificate's extension, never from a field
# the mistake the chip form invites: the claim response made over the NODE ID instead of the chip serial
_wrong = (CLAIM_SECRET + bytes.fromhex(V2_CHIP["claim"]["client_chal"]) + od[0:4] + bytes(8) + od[4:7] + CHIP_ID[8:9]
          + od[7:11] + CHIP_ID[0:2] + od[11:13])
V2_CHIP["claim"]["negative_response_over_node_id"] = hx(H(_wrong))

# a join request carrying the chip form (254-app-member-join; verify_offline: certificate and field set only)
JOINREQ2_PAYLOAD = cb({1: object_hash(INVITE_REMOTE), 2: nc2_chip, 3: pub65(owner_sign), 4: pub65(owner_enc),
                       5: sig_enc, 6: "客廳"})
JOINREQ2, _ = sign1(owner_sign, JOINREQ2_PAYLOAD, "batman/joinreq", b"batman-joinreq-v1")

other_key = p256("chip-other")
_bc = (x509.BasicConstraints(ca=False, path_length=None), True)
NEG = [
    ("chip form with key 4 (ecdh_pub)", {**nc2_chip, 4: pub65(slot2)}, "fields"),
    ("chip form with key 6 (sig_ecdh)", {**nc2_chip, 6: es256(slot0, b"batman-node-ecdh-v1" + pub65(slot2))}, "fields"),
    ("chip form with the v1 keys 3 and 5", {**nc2_chip, 3: BOOT_ID, 5: es256(slot0, b"x")}, "fields"),
    ("file form without key 6", {k: v for k, v in nc2_file.items() if k != 6}, "fields"),
    ("file form without key 4", {k: v for k, v in nc2_file.items() if k != 4}, "fields"),
    ("an unknown key 8", {**nc2_chip, 8: b"\x00"}, "fields"),
    ("key 7 is the chip serial, not the node id", {**nc2_chip, 7: CHIP_SN}, "sn"),
    ("slot 0 key in the extension replaced, certificate not re-signed",
     {**nc2_chip, 1: [CHIP_CERT.replace(comp(slot0), comp(other_key))]}, "root-signature"),
    ("extension with a fourth entry",
     {**nc2_chip, 1: [se_cert(dev_root, SE_CN, se_ext({0: comp(slot0), 2: comp(slot2), 7: CHIP_SN, 9: b"\x01"}))]}, "profile"),
    ("extension without the slot 2 key",
     {**nc2_chip, 1: [se_cert(dev_root, SE_CN, se_ext({0: comp(slot0), 7: CHIP_SN}))]}, "profile"),
    ("the key extension marked critical",
     {**nc2_chip, 1: [se_cert(dev_root, SE_CN, SE_EXT, critical=True)]}, "profile"),
    ("a second, critical extension (BasicConstraints)",
     {**nc2_chip, 1: [se_cert(dev_root, SE_CN, SE_EXT, more=[_bc])]}, "profile"),
    ("CN names another node id than the subject key's",
     {**nc2_chip, 1: [se_cert(dev_root, "se:" + "00" * 9, SE_EXT)]}, "profile"),
    ("issued by the dev root but CN is dev:",
     {**nc2_chip, 1: [se_cert(dev_root, "dev:" + CHIP_DEVICE_ID, SE_EXT)]}, "profile"),
    ("se: certificate signed by its own subject key, not by the dev root",
     {**nc2_chip, 1: [se_cert(slot1, SE_CN, SE_EXT)]}, "root-signature"),
    ("se: certificate signed by another root",
     {**nc2_chip, 1: [se_cert(other_key, SE_CN, SE_EXT)]}, "root-signature"),
    ("key 2 is not the handshake's remote static", {**nc2_chip, 2: fake_e_pk}, "static"),
    ("file form: dev: certificate with the node's key but signed by another key (not self-signed)",
     {**nc2_file, 1: [(x509.CertificateBuilder().subject_name(dev_name).issuer_name(dev_name)
                       .public_key(dev_key.public_key()).serial_number(1)
                       .not_valid_before(DEV_T0).not_valid_after(DEV_T1)
                       .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
                       .sign(other_key, hashes.SHA256(), ecdsa_deterministic=True)
                       .public_bytes(serialization.Encoding.DER))]}, "root-signature"),
    ("file form: dev: certificate of another key under the same name (the forged one)",
     {**nc2_file, 1: [forged_cert.public_bytes(serialization.Encoding.DER)]}, "sn"),
    ("file form: self-signed dev: certificate whose CN names another node id",
     {**nc2_file, 1: [(lambda nm: x509.CertificateBuilder().subject_name(nm).issuer_name(nm)
                       .public_key(dev_key.public_key()).serial_number(1)
                       .not_valid_before(DEV_T0).not_valid_after(DEV_T1)
                       .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
                       .sign(dev_key, hashes.SHA256(), ecdsa_deterministic=True)
                       .public_bytes(serialization.Encoding.DER))(
                           x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "dev:" + "00" * 9),
                                      x509.NameAttribute(NameOID.SERIAL_NUMBER, SN_FILE.hex())]))]}, "sn"),
    ("file form: sig_ecdh made by another key",
     {**nc2_file, 6: es256(other_key, b"batman-node-ecdh-v1" + pub65(node_ecdh))}, "sig-ecdh"),
    ("file form: ecdh_pub replaced, sig_ecdh kept", {**nc2_file, 4: pub65(other_key)}, "sig-ecdh"),
]
assert CHIP_CERT.count(comp(slot0)) == 1

out["v2"] = {
    "note": "#255 node_cert v2 and id/prove (docs/design/255-608b-impl.md §3). 'file' and 'chip' are the two valid "
            "forms; every entry of 'negative' must be refused for the reason class it names (fields = the key set "
            "of neither form; sn = key 7 is not the node id; profile = the certificate is outside the chip "
            "profile; root-signature = not signed by the dev root (chip form) or not self-signed (file form); "
            "sig-ecdh = key 6 is not the certificate key's signature over key 4; static = key 2 is not this "
            "handshake's).",
    "label_session": LABEL_SESSION.decode(),
    "dev_root_pub": hx(pub65(dev_root)), "dev_root_cn": "D",
    "chip": {"slot0_pub": hx(pub65(slot0)), "slot1_pub": hx(pub65(slot1)), "slot2_pub": hx(pub65(slot2)),
             "chip_sn": hx(CHIP_SN), "cert_der": hx(CHIP_CERT), "cert_len": len(CHIP_CERT), "cert_max": 416,
             "ext_oid": "2.999.1", "ext_cbor": hx(SE_EXT), **V2_CHIP},
    "file": {"dac_pub": hx(pub65(dev_key)), "cert_der": hx(DEV_CERT_DER), "sig_ecdh": hx(SIG_ECDH_FILE), **V2_FILE},
    "join_request_chip": {"object": hx(JOINREQ2), "device_id": CHIP_DEVICE_ID, "ecdh_pub": hx(pub65(slot2)),
                          "claim_sn": hx(CHIP_SN)},
    "fake_msg2_len": {"chip": 32 + 48 + len(NC2_CHIP) + 16, "file": 32 + 48 + len(NC2_FILE) + 16,
                      "rule": "e' (32) || random (48 + len(node_cert) + 16): equal to the real msg2 of that form"},
    "negative": [{"name": n, "node_cert": hx(cb(m)), "reason": r} for n, m, r in NEG],
}

sys.stdout.reconfigure(encoding="utf-8", newline="\n")   # identical bytes on every OS
json.dump(out, sys.stdout, ensure_ascii=False, indent=2)
sys.stdout.write("\n")
