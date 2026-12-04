//! node_cert v2 fixtures and the node's half of id/prove for tests (#255 impl §3; docs/design/255-proto-v2-trace.md).
//! The keys are the ones tests/vectors/219-protocol/gen.py derives (p256("dev-node"), p256("chip-slot0"),
//! p256("chip-slot1")): `keys_match_the_vectors` in tests/vectors.rs fails if a constant here is wrong.
#![allow(dead_code)]

use batman_proto::cbor::{self, Value as V};
use batman_proto::nodecert;
use p256::ecdsa::signature::Signer;
use serde_json::Value as J;

pub const DEV_NODE_PRIV: &str = "1018ee07c7a494aa6b01e3afc3da234d5f664656dddcbd5f1022c0686f571769";
pub const CHIP_SLOT0_PRIV: &str = "4c4058d48c11e0980a73b1392479dd648100abe3f388d6e36d36656776bc0434";
pub const CHIP_SLOT1_PRIV: &str = "c617b7c79fd287ebb91a1914b8d4e4174a127bcc2476faf335906193a015f337";
const P256_N: &str = "ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551";

fn hx(v: &J) -> Vec<u8> {
    hex::decode(v.as_str().unwrap_or_else(|| panic!("not a hex string: {v}"))).unwrap()
}
fn m(pairs: Vec<(u64, V)>) -> V {
    V::Map(pairs.into_iter().map(|(k, v)| (V::Uint(k), v)).collect())
}
pub fn signing_key(priv_hex: &str) -> p256::ecdsa::SigningKey {
    p256::ecdsa::SigningKey::from_slice(&hex::decode(priv_hex).unwrap()).unwrap()
}
pub fn pub_of(priv_hex: &str) -> Vec<u8> {
    signing_key(priv_hex).verifying_key().to_sec1_point(false).as_bytes().to_vec()
}

/// The file form as a bench node without a chip sends it: {1: [self-signed dev: certificate], 2: s_node, 4: ecdh_pub,
/// 6: sig_ecdh, 7: sn}. With the vector s_node it is v2.file.node_cert byte for byte.
pub fn file_node_cert(v: &J, s_node: Vec<u8>) -> Vec<u8> {
    let ecdh_pub = hx(&v["keys"]["node_ecdh_pub"]);
    let mut msg = nodecert::LABEL_ECDH.to_vec();
    msg.extend(&ecdh_pub);
    let sig_ecdh: p256::ecdsa::Signature = signing_key(DEV_NODE_PRIV).sign(&msg);
    cbor::encode(&m(vec![
        (1, V::Array(vec![V::Bytes(hx(&v["identity_file"]["dev_cert_der"]))])),
        (2, V::Bytes(s_node)),
        (4, V::Bytes(ecdh_pub)),
        (6, V::Bytes(sig_ecdh.to_bytes().to_vec())),
        (7, V::Bytes(hx(&v["identity_file"]["sn"]))),
    ]))
}

/// The chip form: {1: [the certificate the dev root issued], 2: s_node, 7: sn = the node id (not the chip serial)}.
pub fn chip_node_cert(v: &J, s_node: Vec<u8>) -> Vec<u8> {
    let id = hex::decode(v["v2"]["chip"]["device_id"].as_str().unwrap()).unwrap();
    cbor::encode(&m(vec![(1, V::Array(vec![V::Bytes(hx(&v["v2"]["chip"]["cert_der"]))])), (2, V::Bytes(s_node)), (7, V::Bytes(id))]))
}

/// r ‖ s, low-s, over "batman-node-session-v1" ‖ h
pub fn sign_session(priv_hex: &str, h: &[u8; 32]) -> [u8; 64] {
    let mut msg = nodecert::LABEL_SESSION.to_vec();
    msg.extend(h);
    let s: p256::ecdsa::Signature = signing_key(priv_hex).sign(&msg);
    let mut out = [0u8; 64];
    out.copy_from_slice(&s.normalize_s().to_bytes());
    out
}

/// the same signature with s replaced by n - s
pub fn high_s(sig: &[u8; 64]) -> [u8; 64] {
    let n = hex::decode(P256_N).unwrap();
    let mut out = *sig;
    let mut borrow = 0i16;
    for i in (0..32).rev() {
        let d = n[i] as i16 - sig[32 + i] as i16 - borrow;
        out[32 + i] = d.rem_euclid(256) as u8;
        borrow = if d < 0 { 1 } else { 0 };
    }
    out
}

/// How a fake node answers id/prove.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Prove {
    /// the file node: its certificate key signs this connection's h
    File,
    /// the chip node: the session key (slot 0) signs this connection's h
    Chip,
    /// a chip node signing with its identity key (slot 1, the certificate's subject key) instead of slot 0
    ChipIdentityKey,
    /// the right key over ANOTHER connection's h (a relayed proof)
    OtherH,
    /// the right signature in its high-s form
    HighS,
    /// the request is refused with this code
    Refuse(u64),
    /// {1: sig, 2: extra}
    ExtraKey,
    /// {1: 63 bytes}
    Short,
}

/// The body of the node's answer, or the error code. `chip` picks the right key for the variants that sign.
pub fn prove_answer(p: Prove, chip: bool, hh: &[u8; 32]) -> Result<V, u64> {
    let key = if chip { CHIP_SLOT0_PRIV } else { DEV_NODE_PRIV };
    let good = sign_session(key, hh);
    let sig = match p {
        Prove::File => sign_session(DEV_NODE_PRIV, hh).to_vec(),
        Prove::Chip => sign_session(CHIP_SLOT0_PRIV, hh).to_vec(),
        Prove::ChipIdentityKey => sign_session(CHIP_SLOT1_PRIV, hh).to_vec(),
        Prove::OtherH => {
            let mut other = *hh;
            other[0] ^= 1;
            sign_session(key, &other).to_vec()
        }
        Prove::HighS => high_s(&good).to_vec(),
        Prove::Refuse(c) => return Err(c),
        Prove::ExtraKey => return Ok(m(vec![(1, V::Bytes(good.to_vec())), (2, V::Uint(0))])),
        Prove::Short => good[..63].to_vec(),
    };
    Ok(m(vec![(1, V::Bytes(sig))]))
}
