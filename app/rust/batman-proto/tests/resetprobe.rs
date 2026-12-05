//! resetprobe: "has this node been reset?" against a fake node (docs/design/255-owner-reset.md §3.6; trace A4).
//! The fake is a snow NX responder that sends a v2 node_cert and answers id/prove, like the real node in the factory
//! state (provd/server.go handshakeParams: prologue = base ‖ full device id). Each negative case is one thing an
//! impostor or a not-yet-reset node can do; the record on the phone may only go when the end is `Proven`.
//!
//! Negative controls (mutants, never committed; run 2026-12-05, see the PR's test results):
//!   MP1 on_msg2 without verify_pinned (the common checks only)      -> another_certificate_is_not_this_node fails
//!   MP2 on_proof without check_proof_answer                         -> a_wrong_proof_is_not_this_node fails
//!   MP3 on_proof treats a refusal as proof                          -> a_refused_proof_is_no_conclusion fails
//!   MP4 the prologue without the device id (Mode::Nx, None)         -> the positive tests fail (msg2 undecryptable)

use batman_proto::cbor::{self, Value as V};
use batman_proto::envelope::Outcome;
use batman_proto::resetprobe::{Action, End, Input, Probe};
use batman_proto::{frame, nodecert, noise};
use serde_json::Value as J;
use std::path::PathBuf;
#[path = "support/v2node.rs"]
mod v2node;
use v2node::Prove;

const FL: usize = 244;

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

struct Node {
    hs: Option<snow::HandshakeState>,
    t: Option<snow::TransportState>,
    hh: [u8; 32],
    rx: frame::Reassembler,
    cert: Vec<u8>,
    chip: bool,
    prove: Prove,
    got: Vec<String>,
}

impl Node {
    /// `prologue_id`: what the node binds into the handshake (None = the empty hint of a claimed node);
    /// `s_priv`: its Noise static key; `cert`: the node_cert it sends in msg2.
    fn new(prologue_id: Option<&str>, s_priv: &[u8], cert: Vec<u8>) -> Node {
        let pro = noise::prologue(noise::Mode::Nx, prologue_id);
        let hs = snow::Builder::new("Noise_NX_25519_ChaChaPoly_SHA256".parse().unwrap())
            .prologue(&pro)
            .unwrap()
            .local_private_key(s_priv)
            .unwrap()
            .build_responder()
            .unwrap();
        Node { hs: Some(hs), t: None, hh: [0; 32], rx: frame::Reassembler::new(FL, 8192), cert, chip: false, prove: Prove::File, got: vec![] }
    }

    /// the real node in the factory state, file form
    fn factory(v: &J) -> Node {
        Node::new(Some(&did(v)), &h(&v["keys"]["s_node_priv"]), v2node::file_node_cert(v, h(&v["keys"]["s_node_pub"])))
    }

    fn on(&mut self, frames: &[Vec<u8>]) -> Vec<Vec<u8>> {
        let mut msg = None;
        for f in frames {
            msg = self.rx.push(f).unwrap();
        }
        let Some(msg) = msg else { return vec![] };
        let mut buf = vec![0u8; 65535];
        if let Some(mut hs) = self.hs.take() {
            hs.read_message(&msg, &mut buf).unwrap();
            let n = hs.write_message(&self.cert, &mut buf).unwrap();
            let out = frame::split(&buf[..n], FL).unwrap();
            self.hh = hs.get_handshake_hash().try_into().unwrap();
            self.t = Some(hs.into_transport_mode().unwrap());
            self.got.push("msg1".into());
            return out;
        }
        let t = self.t.as_mut().unwrap();
        let n = t.read_message(&msg, &mut buf).unwrap();
        let req = cbor::decode(&buf[..n]).unwrap();
        let id = req.get(1).and_then(|x| x.as_uint()).unwrap();
        let verb = req.get(2).and_then(|x| x.as_text()).unwrap().to_string();
        self.got.push(verb.clone());
        let err = |c: u64| m(vec![(1, V::Uint(id)), (4, V::Uint(c)), (5, m(vec![]))]);
        let reply = match verb.as_str() {
            "id/prove" => match v2node::prove_answer(self.prove, self.chip, &self.hh) {
                Ok(b) => m(vec![(1, V::Uint(id)), (3, b), (4, V::Uint(0))]),
                Err(c) => err(c),
            },
            _ => err(2),
        };
        let n = t.write_message(&cbor::encode(&reply), &mut buf).unwrap();
        frame::split(&buf[..n], FL).unwrap()
    }
}

fn did(v: &J) -> String {
    v["identity_file"]["device_id"].as_str().unwrap().to_string()
}
fn pinned(v: &J) -> Vec<u8> {
    h(&v["identity_file"]["dev_cert_der"])
}
fn input(v: &J) -> Input {
    Input { device_id: did(v), pinned_dac_der: pinned(v), frame_limit: FL }
}

/// drives the probe to its end; returns the end and what the node received
fn run(node: &mut Node, inp: Input) -> (End, Vec<String>) {
    let (mut p, mut a) = Probe::start(inp);
    loop {
        a = match a {
            Action::Write(frames) => {
                let back = node.on(&frames);
                let mut next = None;
                for f in &back {
                    if let Some(x) = p.on_frame(f) {
                        next = Some(x);
                    }
                }
                next.expect("an action after the node's reply")
            }
            Action::Done(e) => return (e, node.got.clone()),
        };
    }
}

/// A4 positive: the node in the factory state proves itself; only the handshake and id/prove were sent.
#[test]
fn the_reset_node_is_proven() {
    let v = vectors();
    let mut n = Node::factory(&v);
    let (e, got) = run(&mut n, input(&v));
    assert_eq!(e, End::Proven);
    assert_eq!(got, ["msg1", "id/prove"], "the probe asks nothing else");
}

/// A4 positive, chip form (the pinned certificate is the one the dev root issued; the session key signs).
#[cfg(feature = "dev-trust")]
#[test]
fn the_reset_chip_node_is_proven() {
    let v = vectors();
    let id = v["v2"]["chip"]["device_id"].as_str().unwrap().to_string();
    let mut n = Node::new(Some(&id), &h(&v["keys"]["s_node_priv"]), v2node::chip_node_cert(&v, h(&v["keys"]["s_node_pub"])));
    n.chip = true;
    n.prove = Prove::Chip;
    let inp = Input { device_id: id, pinned_dac_der: h(&v["v2"]["chip"]["cert_der"]), frame_limit: FL };
    assert_eq!(run(&mut n, inp).0, End::Proven);
}

/// A4 negative "only the last four characters are the same": another node (another full id, same suffix) answers as
/// unclaimed. Its handshake binds ITS id, so msg2 does not decrypt — whatever certificate and proof it would send.
#[test]
fn another_node_with_the_same_last_four_is_not_proven() {
    let v = vectors();
    let mine = did(&v);
    let mut other = mine.clone().into_bytes();
    other[0] = if other[0] == b'0' { b'1' } else { b'0' };
    let other = String::from_utf8(other).unwrap();
    assert_eq!(other[other.len() - 4..], mine[mine.len() - 4..]);
    let mut n = Node::new(Some(&other), &h(&v["keys"]["s_node_priv"]), v2node::file_node_cert(&v, h(&v["keys"]["s_node_pub"])));
    let (e, got) = run(&mut n, input(&v));
    assert_eq!(e, End::Msg2Undecryptable);
    assert_eq!(got, ["msg1"], "nothing is asked of a node whose handshake did not hold");
}

/// A4 negative "still answering as claimed": a claimed node binds the empty hint, not its id (and a pre-shared key),
/// so the unclaimed handshake does not complete. The reset has not happened (or not yet).
#[test]
fn a_node_still_claimed_is_not_proven() {
    let v = vectors();
    let mut n = Node::new(None, &h(&v["keys"]["s_node_priv"]), v2node::file_node_cert(&v, h(&v["keys"]["s_node_pub"])));
    let (e, got) = run(&mut n, input(&v));
    assert_eq!(e, End::Msg2Undecryptable);
    assert_eq!(got, ["msg1"]);
}

/// A4 negative "another certificate": an unclaimed node that binds the right id but is not the node that was claimed
/// (re-flashed with a new identity, or an impostor with its own key). The certificate is well-formed and would pass
/// first contact; it is not the pinned one.
#[test]
fn another_certificate_is_not_this_node() {
    let v = vectors();
    let mut n = Node::factory(&v);
    let mut inp = input(&v);
    // the phone pinned another certificate at claim time (the chip one: a valid DER, another key)
    inp.pinned_dac_der = h(&v["v2"]["chip"]["cert_der"]);
    let (e, got) = run(&mut n, inp);
    assert_eq!(e, End::CertRejected(nodecert::Error::NotPinned));
    assert_eq!(got, ["msg1"], "id/prove is not asked of a node with another certificate");
}

/// A4 negative: the pinned certificate with a Noise key that is not the one the node_cert names (an impostor
/// replaying the node_cert it once saw).
#[test]
fn a_replayed_node_cert_with_another_static_key_is_not_this_node() {
    let v = vectors();
    let other_static = [0x33u8; 32];
    let mut n = Node::new(Some(&did(&v)), &other_static, v2node::file_node_cert(&v, h(&v["keys"]["s_node_pub"])));
    let (e, _) = run(&mut n, input(&v));
    assert_eq!(e, End::CertRejected(nodecert::Error::StaticMismatch));
}

/// A4 negative "id/prove is wrong": the impostor sends the pinned certificate naming ITS OWN Noise key (nothing in the
/// file form signs key 2), so the certificate checks pass; it cannot sign this connection with the node's key.
#[test]
fn a_wrong_proof_is_not_this_node() {
    let v = vectors();
    let s_priv = [0x33u8; 32];
    let kp = x25519_pub(&s_priv);
    // Prove::Chip on a file certificate = a signature by a key that is not the certificate's
    for p in [Prove::OtherH, Prove::HighS, Prove::Short, Prove::Chip] {
        let mut n = Node::new(Some(&did(&v)), &s_priv, v2node::file_node_cert(&v, kp.to_vec()));
        n.prove = p;
        let (e, got) = run(&mut n, input(&v));
        assert!(matches!(e, End::CertRejected(nodecert::Error::Proof(_))), "{p:?}: {e:?}");
        assert_eq!(got, ["msg1", "id/prove"], "{p:?}");
    }
}

/// A refusal of id/prove (busy, over its quota) is no conclusion either way: never `Proven`.
#[test]
fn a_refused_proof_is_no_conclusion() {
    let v = vectors();
    for c in [8u64, 9, 12] {
        let mut n = Node::factory(&v);
        n.prove = Prove::Refuse(c);
        let (e, _) = run(&mut n, input(&v));
        assert!(matches!(e, End::ProveRefused(Outcome::Err { code, .. }) if code == c), "{c}: {e:?}");
    }
}

/// A frame after the end is ignored, and a garbage frame instead of msg2 ends the probe without a conclusion.
#[test]
fn garbage_ends_without_proof() {
    let v = vectors();
    let (mut p, a) = Probe::start(input(&v));
    assert!(matches!(a, Action::Write(_)));
    let bad = frame::split(&[0u8; 40], FL).unwrap();
    let mut end = None;
    for f in &bad {
        if let Some(x) = p.on_frame(f) {
            end = Some(x);
        }
    }
    assert!(matches!(end, Some(Action::Done(End::Msg2Undecryptable | End::Broken(_)))), "{end:?}");
    assert_eq!(p.on_frame(&bad[0]), None, "nothing after the end");
}

/// the X25519 public key of a private key (through a throw-away handshake state, the crate has no direct call)
fn x25519_pub(s_priv: &[u8; 32]) -> [u8; 32] {
    // an NX responder sends its static key in msg2: complete a local handshake and read it back
    let params: snow::params::NoiseParams = "Noise_NX_25519_ChaChaPoly_SHA256".parse().unwrap();
    let mut r = snow::Builder::new(params.clone()).local_private_key(s_priv).unwrap().build_responder().unwrap();
    let mut i = snow::Builder::new(params).build_initiator().unwrap();
    let (mut a, mut b) = (vec![0u8; 1024], vec![0u8; 1024]);
    let n = i.write_message(&[], &mut a).unwrap();
    r.read_message(&a[..n], &mut b).unwrap();
    let n = r.write_message(&[], &mut a).unwrap();
    i.read_message(&a[..n], &mut b).unwrap();
    i.get_remote_static().unwrap().try_into().unwrap()
}
