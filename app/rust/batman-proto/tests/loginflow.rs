//! loginflow: owner login against a fake claimed dev node: NXpsk0 with psk_owner, the pinned DAC, and auth/owner
//! checked as provd does (owner_key_id match + ES256 over "batman-owner-auth-v1" ‖ h ‖ kid; failure -> 3).
//!
//! Man in the middle (s1 §8 item 6): what the phone does is sign over the h of its own handshake, asserted in `run`.
//! That a node refuses a signature made over another session's h is proven on the node's own code, by the Go tests
//! provd TestAuthOwnerSignedOverAnotherSessionsH, node TestOwnerOpSignedOverAnotherSessionsH and provd
//! TestRealHelperOwnerOpRelayedToAnotherSession — not here, where `Node` is a fake.

use batman_proto::cbor::{self, Value as V};
use batman_proto::envelope::Outcome;
use batman_proto::loginflow::{Action, End, Login, NodeRecord};
use batman_proto::{frame, kdf, nodecert, noise, sig};
use p256::ecdsa::signature::Signer;
use serde_json::Value as J;
use std::path::PathBuf;
#[path = "support/v2node.rs"]
mod v2node;
use v2node::Prove;

const FL: usize = 244;
const OWNER_SIGN_PRIV: [u8; 32] = [0x11; 32];
const TAG: [u8; 32] = [0x5c; 32];

fn vectors() -> J {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/vectors/219-protocol/vectors.json");
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}
fn h(v: &J) -> Vec<u8> {
    hex::decode(v.as_str().unwrap()).unwrap()
}
fn m(pairs: Vec<(u64, V)>) -> V {
    V::Map(pairs.into_iter().map(|(k, v)| (V::Uint(k), v)).collect())
}
fn owner_pub_of(k: &p256::ecdsa::SigningKey) -> [u8; 65] {
    k.verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap()
}
fn owner() -> p256::ecdsa::SigningKey {
    p256::ecdsa::SigningKey::from_slice(&OWNER_SIGN_PRIV).unwrap()
}
fn did(v: &J) -> String {
    v["identity_file"]["device_id"].as_str().unwrap().into()
}

fn dev_node_cert(v: &J) -> Vec<u8> {
    v2node::file_node_cert(v, h(&v["keys"]["s_node_pub"]))
}
fn chip_did(v: &J) -> String {
    v["v2"]["chip"]["device_id"].as_str().unwrap().into()
}

struct Node {
    v: J,
    hs: Option<snow::HandshakeState>,
    t: Option<snow::TransportState>,
    hh: [u8; 32],
    rx: frame::Reassembler,
    owner: bool,
    got: Vec<String>,
    /// a chip node: the chip-form node_cert, its PSK from the chip node id
    chip: bool,
    prove: Prove,
}

impl Node {
    fn new(v: J) -> Node {
        Node::make(v, false)
    }
    fn new_chip(v: J) -> Node {
        Node::make(v, true)
    }
    fn id(&self) -> String {
        if self.chip { chip_did(&self.v) } else { did(&self.v) }
    }
    fn node_cert(&self) -> Vec<u8> {
        if self.chip { v2node::chip_node_cert(&self.v, h(&self.v["keys"]["s_node_pub"])) } else { dev_node_cert(&self.v) }
    }
    fn make(v: J, chip: bool) -> Node {
        let psk = kdf::psk_owner(&TAG, &if chip { chip_did(&v) } else { did(&v) });
        let hs = snow::Builder::new("Noise_NXpsk0_25519_ChaChaPoly_SHA256".parse().unwrap())
            .prologue(&noise::prologue(noise::Mode::NxPsk0, None))
            .unwrap()
            .local_private_key(&h(&v["keys"]["s_node_priv"]))
            .unwrap()
            .psk(0, &psk)
            .unwrap()
            .build_responder()
            .unwrap();
        Node { v, hs: Some(hs), t: None, hh: [0; 32], rx: frame::Reassembler::new(FL, 8192), owner: false, got: vec![], chip, prove: if chip { Prove::Chip } else { Prove::File } }
    }

    fn on(&mut self, frames: &[Vec<u8>]) -> Vec<Vec<u8>> {
        let mut msg = None;
        for f in frames {
            msg = self.rx.push(f).unwrap();
        }
        let Some(msg) = msg else { return vec![] };
        let mut buf = vec![0u8; 65535];
        if let Some(mut hs) = self.hs.take() {
            self.got.push("msg1".into());
            if hs.read_message(&msg, &mut buf).is_err() {
                return frame::split(&[0x42u8; 600], FL).unwrap(); // the fake msg2
            }
            let n = hs.write_message(&self.node_cert(), &mut buf).unwrap();
            self.hh = hs.get_handshake_hash().try_into().unwrap();
            self.t = Some(hs.into_transport_mode().unwrap());
            return frame::split(&buf[..n], FL).unwrap();
        }
        let t = self.t.as_mut().unwrap();
        let n = t.read_message(&msg, &mut buf).unwrap();
        let req = cbor::decode(&buf[..n]).unwrap();
        let id = req.get(1).and_then(|x| x.as_uint()).unwrap();
        let verb = req.get(2).and_then(|x| x.as_text()).unwrap().to_string();
        let body = req.get(3).unwrap().clone();
        self.got.push(verb.clone());
        let err = |c: u64| m(vec![(1, V::Uint(id)), (4, V::Uint(c)), (5, m(vec![]))]);
        let ok = |b: V| m(vec![(1, V::Uint(id)), (3, b), (4, V::Uint(0))]);
        let reply = match verb.as_str() {
            "id/prove" => match v2node::prove_answer(self.prove, self.chip, &self.hh) {
                Ok(b) => ok(b),
                Err(c) => err(c),
            },
            "auth/owner" => {
                let kid = body.get(1).and_then(|x| x.as_bytes()).unwrap().to_vec();
                let s = body.get(2).and_then(|x| x.as_bytes()).unwrap().to_vec();
                let stored = owner_pub_of(&owner());
                let mut input = b"batman-owner-auth-v1".to_vec();
                input.extend(self.hh);
                input.extend(&kid);
                use p256::ecdsa::signature::Verifier;
                let good = kid == sig::owner_key_id(&stored)
                    && s.len() == 64
                    && sig::is_low_s(&s.clone().try_into().unwrap())
                    && p256::ecdsa::VerifyingKey::from_sec1_bytes(&stored)
                        .unwrap()
                        .verify(&input, &p256::ecdsa::Signature::from_slice(&s).unwrap())
                        .is_ok();
                if good {
                    self.owner = true;
                    ok(m(vec![]))
                } else {
                    err(3)
                }
            }
            // info: 9 / 10 / 11 only for an owner session
            "info" if self.owner => ok(m(vec![(7, V::Uint(1)), (11, V::Bool(false))])),
            "info" => ok(m(vec![(7, V::Uint(1))])),
            _ => err(2),
        };
        let t = self.t.as_mut().unwrap();
        let n = t.write_message(&cbor::encode(&reply), &mut buf).unwrap();
        frame::split(&buf[..n], FL).unwrap()
    }
}

fn high_s_der(s: &p256::ecdsa::Signature) -> Vec<u8> {
    let n = hex::decode("ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551").unwrap();
    let s = s.normalize_s();
    let b = s.to_bytes();
    let (r, lo) = (b[..32].to_vec(), &b[32..]);
    let mut hi = [0u8; 32];
    let mut borrow = 0i16;
    for i in (0..32).rev() {
        let d = n[i] as i16 - lo[i] as i16 - borrow;
        hi[i] = d.rem_euclid(256) as u8;
        borrow = if d < 0 { 1 } else { 0 };
    }
    let int = |x: &[u8]| {
        let mut x = x.to_vec();
        while x.len() > 1 && x[0] == 0 && x[1] < 0x80 {
            x.remove(0);
        }
        if x[0] >= 0x80 {
            x.insert(0, 0);
        }
        let mut o = vec![0x02, x.len() as u8];
        o.extend(x);
        o
    };
    let mut body = int(&r);
    body.extend(int(&hi));
    let mut o = vec![0x30, body.len() as u8];
    o.extend(body);
    o
}

/// drives the login; on success sends one info over the handed-back connection
fn run(node: &mut Node, tag: [u8; 32], pinned: Vec<u8>, sign: p256::ecdsa::SigningKey, high_s: bool) -> (End, Option<Outcome>) {
    let d = node.id();
    let op = owner_pub_of(&owner());
    let rec = NodeRecord { device_id: &d, owner_tag_key: &tag, pinned_dac_der: &pinned, owner_pub: &op };
    let (mut l, mut a) = Login::start(&rec, FL);
    let end = loop {
        a = match a {
            Action::Sign { input } => {
                assert_eq!(node.got.last().map(String::as_str), Some("id/prove"), "the owner key signs only after the node proved its key");
                assert!(l.verified().is_some(), "the node_cert is kept once the proof passed");
                assert!(input.starts_with(b"batman-owner-auth-v1"));
                // signed over the h of THIS handshake (s1 §8 item 6): a relay with its own handshake has another h
                assert_eq!(&input[20..52], &node.hh[..], "auth/owner is signed over this session's h");
                let s: p256::ecdsa::Signature = sign.sign(&input);
                let der = if high_s { high_s_der(&s) } else { s.to_der().as_bytes().to_vec() };
                l.signed(&der).unwrap()
            }
            Action::Write(frames) => {
                let back = node.on(&frames);
                let mut next = None;
                for f in &back {
                    next = l.on_frame(f).or(next);
                }
                next.expect("an action after the node's reply")
            }
            Action::Done(e) => break e,
        };
    };
    if end != End::LoggedIn {
        // a cert that did not verify is never kept (§5.4: net_secrets go only to a verified ecdh_pub)
        if matches!(end, End::CertRejected(_) | End::Msg2Undecryptable | End::ProveRefused(_)) {
            assert!(!node.got.iter().any(|x| x == "auth/owner"), "{end:?}: auth/owner was sent");
            assert!(l.verified().is_none(), "{end:?} kept a node_cert");
            // member-join §2 / M4: the raw node_cert is kept only after verify_pinned passed
            assert!(l.node_cert_raw().is_none(), "{end:?} kept the raw node_cert");
        }
        assert!(l.into_conn().is_none());
        return (end, None);
    }
    // the node_cert verified in this login is kept for what follows (make-network): the pinned DAC, a 65-byte ecdh_pub
    let ver = l.verified().expect("a logged-in session keeps its verified node_cert").clone();
    assert_eq!(l.node_cert_raw(), Some(&node.node_cert()[..]), "the raw node_cert of this handshake");
    assert_eq!(ver.chip, node.chip, "whether this node's identity is in a chip");
    assert_eq!(ver.dac_der, pinned);
    assert_eq!(ver.ecdh_pub[0], 0x04);
    let mut c = l.into_conn().expect("the owner session");
    let (_, f) = c.request("info", m(vec![])).unwrap();
    let back = node.on(&f);
    let mut out = None;
    for x in &back {
        out = c.on_frame(x).unwrap().or(out);
    }
    (end, out)
}

#[test]
fn login_then_info_as_owner() {
    let v = vectors();
    let mut n = Node::new(v.clone());
    let (e, info) = run(&mut n, TAG, h(&v["identity_file"]["dev_cert_der"]), owner(), false);
    assert_eq!(e, End::LoggedIn);
    assert_eq!(n.got, ["msg1", "id/prove", "auth/owner", "info"]);
    // the owner-only key 11 is there: the session really is an owner session
    match info {
        Some(Outcome::Ok(b)) => assert_eq!(b.get(11), Some(&V::Bool(false))),
        o => panic!("{o:?}"),
    }
}

#[test]
fn high_s_from_the_keystore_is_normalised() {
    let v = vectors();
    let mut n = Node::new(v.clone());
    assert_eq!(run(&mut n, TAG, h(&v["identity_file"]["dev_cert_der"]), owner(), true).0, End::LoggedIn);
}

#[test]
fn another_owner_tag_key_does_not_decrypt() {
    let v = vectors();
    let mut n = Node::new(v.clone());
    assert_eq!(run(&mut n, [0x5d; 32], h(&v["identity_file"]["dev_cert_der"]), owner(), false).0, End::Msg2Undecryptable);
    assert_eq!(n.got, ["msg1"]);
}

#[test]
fn another_dac_is_refused_before_signing() {
    let v = vectors();
    let mut n = Node::new(v.clone());
    let (e, _) = run(&mut n, TAG, h(&v["keys"]["dac_cert_der"]), owner(), false);
    assert_eq!(e, End::CertRejected(nodecert::Error::NotPinned));
    assert_eq!(n.got, ["msg1"], "no auth/owner to a node whose DAC is not pinned");
}

#[test]
fn another_owner_key_is_refused() {
    let v = vectors();
    let mut n = Node::new(v.clone());
    let other = p256::ecdsa::SigningKey::from_slice(&[0x44; 32]).unwrap();
    let (e, _) = run(&mut n, TAG, h(&v["identity_file"]["dev_cert_der"]), other, false);
    assert!(matches!(e, End::AuthRefused(Outcome::Err { code: 3, .. })));
}

// ---- #255 protocol v2: id/prove and the chip form (trace P31-P35, P38) ----------------------------------------------

/// P31 / P32 / P33 / P35: a node that holds the pinned certificate but cannot prove its key on this connection is not
/// logged in to: no auth/owner (the owner key signs nothing), no verified node_cert kept (`run` asserts both).
/// Negative control (mutant, never committed): State::Prove without check_proof_answer -> every case logs in.
#[test]
fn a_bad_proof_ends_the_login_before_the_owner_signs() {
    let v = vectors();
    for p in [Prove::OtherH, Prove::HighS, Prove::Short] {
        let mut n = Node::new(v.clone());
        n.prove = p;
        let (e, _) = run(&mut n, TAG, h(&v["identity_file"]["dev_cert_der"]), owner(), false);
        assert!(matches!(e, End::CertRejected(nodecert::Error::Proof(_))), "{p:?}: {e:?}");
        assert_eq!(n.got, ["msg1", "id/prove"], "{p:?}");
    }
}

/// P21 / P38: login to a chip node (a dev build has the root to check its certificate with): the session is an owner
/// session and the verified node_cert says "chip" and carries the slot 2 key.
#[cfg(feature = "dev-trust")]
#[test]
fn login_to_a_chip_node() {
    let v = vectors();
    let mut n = Node::new_chip(v.clone());
    let (e, info) = run(&mut n, TAG, h(&v["v2"]["chip"]["cert_der"]), owner(), false);
    assert_eq!(e, End::LoggedIn);
    assert_eq!(n.got, ["msg1", "id/prove", "auth/owner", "info"]);
    assert!(matches!(info, Some(Outcome::Ok(_))));
}

/// P34: a chip node whose proof is by its identity key (slot 1), or relayed, is refused.
#[cfg(feature = "dev-trust")]
#[test]
fn a_chip_login_proof_by_another_key_is_refused() {
    let v = vectors();
    for p in [Prove::ChipIdentityKey, Prove::File, Prove::OtherH] {
        let mut n = Node::new_chip(v.clone());
        n.prove = p;
        let (e, _) = run(&mut n, TAG, h(&v["v2"]["chip"]["cert_der"]), owner(), false);
        assert!(matches!(e, End::CertRejected(nodecert::Error::Proof(_))), "{p:?}: {e:?}");
        assert_eq!(n.got, ["msg1", "id/prove"], "{p:?}");
    }
}

/// D6: a field build has no root to check a chip certificate with: Untrusted even when it is the pinned one.
#[cfg(not(feature = "dev-trust"))]
#[test]
fn field_build_refuses_a_pinned_chip_node() {
    let v = vectors();
    let mut n = Node::new_chip(v.clone());
    let (e, _) = run(&mut n, TAG, h(&v["v2"]["chip"]["cert_der"]), owner(), false);
    assert_eq!(e, End::CertRejected(nodecert::Error::Untrusted));
    assert_eq!(n.got, ["msg1"]);
}

/// D3 (security review 2026-12-05, finding 1): id/prove answered with an error (busy, over the quota) is not a
/// verdict on the node: ProveRefused, no auth/owner, nothing kept (`run` asserts both).
#[test]
fn a_refused_proof_is_not_a_rejected_certificate() {
    let v = vectors();
    for code in [7, 12, 3] {
        let mut n = Node::new(v.clone());
        n.prove = Prove::Refuse(code);
        let (e, _) = run(&mut n, TAG, h(&v["identity_file"]["dev_cert_der"]), owner(), false);
        assert!(matches!(e, End::ProveRefused(Outcome::Err { code: c, .. }) if c == code), "{code}: {e:?}");
        assert_eq!(n.got, ["msg1", "id/prove"], "{code}");
    }
}
