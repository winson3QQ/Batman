//! claimflow: a whole claim attempt against a fake dev node (snow NX responder with the vector node static key, a
//! v2 node_cert in the file form, or the chip form with `chip`) that answers id/prove and checks claim/begin and the
//! CheckMac response as the node does (#255: docs/design/255-proto-v2-trace.md P30-P37).

#![cfg_attr(not(feature = "dev-trust"), allow(unused_imports, dead_code))]
use batman_proto::cbor::{self, Value as V};
use batman_proto::claimflow::{Action, Claim, End, Input};
use batman_proto::envelope::Outcome;
use batman_proto::flow::{self, ClaimFinish};
use batman_proto::{claim, frame, nodecert, noise};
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

fn dev_node_cert(v: &J) -> Vec<u8> {
    v2node::file_node_cert(v, h(&v["keys"]["s_node_pub"]))
}

#[derive(Clone, Copy, PartialEq)]
enum Finish {
    /// check the CheckMac response like the node: right -> creds, wrong -> 9
    Check,
    Code(u64),
}

struct Node {
    v: J,
    hs: Option<snow::HandshakeState>,
    t: Option<snow::TransportState>,
    hh: [u8; 32],
    rx: frame::Reassembler,
    nonce: [u8; 32],
    begin_code: Option<u64>,
    finish: Finish,
    /// what the helper adds to an accepted finish: {4 op, 5 reboot_in_s, 6 expected_down_s} or, applied in place,
    /// {4, 6, 8 apply_max_s} (#255 radio owner §3)
    finish_more: Vec<(u64, V)>,
    k: [u8; 32],
    owner_pub: Vec<u8>,
    got: Vec<String>,
    /// a chip node: the chip-form node_cert, CheckMac over the chip's own serial
    chip: bool,
    prove: Prove,
}

impl Node {
    fn new(v: J, device_id: &str) -> Node {
        let s = h(&v["keys"]["s_node_priv"]);
        Node::with_static(v, device_id, &s)
    }

    /// a node whose Noise static key is `s_priv` (the node_cert it sends still names the vector s_node)
    fn with_static(v: J, device_id: &str, s_priv: &[u8]) -> Node {
        let pro = noise::prologue(noise::Mode::Nx, Some(device_id));
        let hs = snow::Builder::new("Noise_NX_25519_ChaChaPoly_SHA256".parse().unwrap())
            .prologue(&pro)
            .unwrap()
            .local_private_key(s_priv)
            .unwrap()
            .build_responder()
            .unwrap();
        let k: [u8; 32] = h(&v["keys"]["claim_secret"]).try_into().unwrap();
        Node { v, hs: Some(hs), t: None, hh: [0; 32], rx: frame::Reassembler::new(FL, 8192), nonce: [0x4e; 32], begin_code: None, finish: Finish::Check, finish_more: vec![], k, owner_pub: vec![], got: vec![], chip: false, prove: Prove::File }
    }

    /// frames in -> frames out (empty when the message is not complete)
    fn on(&mut self, frames: &[Vec<u8>]) -> Vec<Vec<u8>> {
        let mut msg = None;
        for f in frames {
            msg = self.rx.push(f).unwrap();
        }
        let Some(msg) = msg else { return vec![] };
        let mut buf = vec![0u8; 65535];
        if let Some(mut hs) = self.hs.take() {
            hs.read_message(&msg, &mut buf).unwrap();
            let nc = if self.chip { v2node::chip_node_cert(&self.v, h(&self.v["keys"]["s_node_pub"])) } else { dev_node_cert(&self.v) };
            let n = hs.write_message(&nc, &mut buf).unwrap();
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
        let body = req.get(3).unwrap().clone();
        self.got.push(verb.clone());
        let err = |c: u64| m(vec![(1, V::Uint(id)), (4, V::Uint(c)), (5, m(vec![]))]);
        let reply = match verb.as_str() {
            "id/prove" => match v2node::prove_answer(self.prove, self.chip, &self.hh) {
                Ok(b) => m(vec![(1, V::Uint(id)), (3, b), (4, V::Uint(0))]),
                Err(c) => err(c),
            },
            "claim/begin" => {
                self.owner_pub = body.get(1).and_then(|x| x.as_bytes()).unwrap().to_vec();
                assert_eq!(self.owner_pub.len(), 65);
                match self.begin_code {
                    Some(c) => err(c),
                    None => m(vec![(1, V::Uint(id)), (3, m(vec![(1, V::Bytes(self.nonce.to_vec()))])), (4, V::Uint(0))]),
                }
            }
            "claim/finish" => match self.finish {
                Finish::Code(c) => err(c),
                Finish::Check => {
                    // the node's CheckMac: the file helper uses its sn, the chip its own serial (never the node id)
                    let (sn, der) = if self.chip {
                        (h(&self.v["v2"]["chip"]["chip_sn"]), h(&self.v["v2"]["chip"]["cert_der"]))
                    } else {
                        (h(&self.v["identity_file"]["sn"]), h(&self.v["identity_file"]["dev_cert_der"]))
                    };
                    let sn: [u8; 9] = sn.try_into().unwrap();
                    let want = claim::response(&self.k, &self.nonce, &self.hh, &der, &self.owner_pub.clone().try_into().unwrap(), &sn);
                    let got = body.get(1).and_then(|x| x.as_bytes()).unwrap();
                    if got == want {
                        let mut b = vec![(1, V::Bytes(vec![1; 32])), (2, V::Bytes(vec![2; 32])), (3, V::Text("pw".into()))];
                        b.extend(self.finish_more.clone());
                        m(vec![(1, V::Uint(id)), (3, m(b)), (4, V::Uint(0))])
                    } else {
                        err(9)
                    }
                }
            },
            _ => err(2),
        };
        let t = self.t.as_mut().unwrap();
        let n = t.write_message(&cbor::encode(&reply), &mut buf).unwrap();
        frame::split(&buf[..n], FL).unwrap()
    }
}

fn input(v: &J, device_id: &str, k: [u8; 32]) -> Input {
    Input {
        device_id: device_id.into(),
        k,
        owner_pub: h(&v["keys"]["owner_sign_pub"]).try_into().unwrap(),
        owner_enc_pub: h(&v["keys"]["owner_enc_pub"]).try_into().unwrap(),
        sig_enc: [0x51; 64],
        frame_limit: FL,
    }
}

/// drives the attempt to its end; returns the end, whether PersistPending came, and what the node received
fn run(node: &mut Node, inp: Input, persist: bool) -> (End, bool, Vec<String>) {
    let (e, p, got, _) = run_down(node, inp, persist);
    (e, p, got)
}
/// `run`, and how long the claim says the node is away (`Claim::down_s`).
fn run_down(node: &mut Node, inp: Input, persist: bool) -> (End, bool, Vec<String>, u64) {
    let want_k = inp.k;
    let (mut c, mut a) = Claim::start(inp);
    let mut persisted = false;
    loop {
        a = match a {
            Action::Write(frames) => {
                let back = node.on(&frames);
                let mut next = None;
                for f in &back {
                    if let Some(x) = c.on_frame(f) {
                        next = Some(x);
                    }
                }
                next.expect("an action after the node's reply")
            }
            Action::PersistPending(p) => {
                assert_eq!(node.got.last().map(String::as_str), Some("id/prove"), "only id/prove is sent before the pending is on disk");
                assert_eq!(p.k, want_k, "the pending keeps the QR's K");
                let want_ecdh = if node.chip { h(&node.v["v2"]["chip"]["ecdh_pub"]) } else { h(&node.v["keys"]["node_ecdh_pub"]) };
                assert_eq!(p.ecdh_pub.to_vec(), want_ecdh, "the verified ECDH key (file: sig_ecdh; chip: from the certificate)");
                persisted = true;
                if !persist {
                    return (End::Broken("not persisted".into()), true, node.got.clone(), 0);
                }
                c.pending_persisted().expect("claim/begin after persist")
            }
            Action::Done(e) => return (e, persisted, node.got.clone(), c.down_s()),
        };
    }
}

fn did(v: &J) -> String {
    v["identity_file"]["device_id"].as_str().unwrap().to_string()
}
fn k(v: &J) -> [u8; 32] {
    h(&v["keys"]["claim_secret"]).try_into().unwrap()
}

#[cfg(feature = "dev-trust")]
#[test]
fn claim_succeeds_and_the_node_accepts_our_checkmac() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    let (e, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
    assert!(persisted);
    assert_eq!(got, ["msg1", "id/prove", "claim/begin", "claim/finish"]);
    match e {
        End::Finished(ClaimFinish::Claimed(c)) => assert_eq!(c.root_password, "pw"),
        e => panic!("{e:?}"),
    }
    assert_eq!(n.owner_pub, h(&v["keys"]["owner_sign_pub"]));
}

#[cfg(feature = "dev-trust")]
#[test]
fn wrong_k_is_refused_by_the_node_and_means_try_replay() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    let mut bad = k(&v);
    bad[0] ^= 1;
    let (e, persisted, _) = run(&mut n, input(&v, &did(&v), bad), true);
    assert!(persisted, "the pending is written before finish, whatever comes after");
    assert_eq!(e, End::Finished(ClaimFinish::TryReplay));
}

#[cfg(feature = "dev-trust")]
#[test]
fn nothing_is_sent_until_the_pending_is_persisted() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    let (_, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), false);
    assert!(persisted);
    assert_eq!(got, ["msg1", "id/prove"]);
}

#[cfg(feature = "dev-trust")]
#[test]
fn another_nodes_qr_does_not_decrypt() {
    // the phone binds the QR id in the NX prologue; the node uses its own: msg2 does not decrypt (§5.0 row 2)
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    let (e, persisted, _) = run(&mut n, input(&v, "0123a5f0c3e1b74def", k(&v)), true);
    assert_eq!(e, End::Msg2Undecryptable);
    assert!(!persisted);
}

#[cfg(not(feature = "dev-trust"))]
#[test]
fn field_build_refuses_a_dev_node_before_writing_anything() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    let (e, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
    assert_eq!(e, End::CertRejected(nodecert::Error::Untrusted));
    assert!(!persisted);
    assert_eq!(got, ["msg1"]);
}

#[cfg(feature = "dev-trust")]
#[test]
fn begin_refused_and_finish_codes() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    n.begin_code = Some(7);
    let (e, _, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
    assert!(matches!(e, End::BeginRefused(Outcome::Err { code: 7, .. })));
    assert_eq!(got, ["msg1", "id/prove", "claim/begin"], "no finish after a refused begin");
    for (code, want) in [(13, ClaimFinish::Committed), (3, ClaimFinish::BeginAgain), (7, ClaimFinish::Unknown)] {
        let mut n = Node::new(v.clone(), &did(&v));
        n.finish = Finish::Code(code);
        let (e, _, _) = run(&mut n, input(&v, &did(&v), k(&v)), true);
        assert_eq!(e, End::Finished(want), "finish code {code}");
    }
}

/// a relay in the middle: the genuine node's node_cert (its s_node, its dev-DAC signatures) replayed by a responder
/// whose own Noise static key is another one. s_node != rs -> refused before anything is written or sent, in both
/// builds (the static check comes before the trust policy). Negative control (mutant, never committed):
/// verify_first_contact without the s_node == rs check -> the dev build persists and sends claim/begin; the field
/// build ends with Untrusted instead of StaticMismatch.
#[test]
fn a_node_with_another_static_key_is_refused_before_anything_is_sent() {
    let v = vectors();
    let other = [0x33u8; 32];
    assert_ne!(other.to_vec(), h(&v["keys"]["s_node_priv"]));
    let mut n = Node::with_static(v.clone(), &did(&v), &other);
    let (e, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
    assert_eq!(e, End::CertRejected(nodecert::Error::StaticMismatch));
    assert!(!persisted, "nothing persisted for a node whose static key the node_cert does not name");
    assert_eq!(got, ["msg1"], "nothing sent after msg1");
}

// ---- #255 protocol v2: id/prove and the chip form (trace P31-P37) ---------------------------------------------------

fn chip_did(v: &J) -> String {
    v["v2"]["chip"]["device_id"].as_str().unwrap().to_string()
}
fn chip_node(v: &J) -> Node {
    let mut n = Node::new(v.clone(), &chip_did(v));
    n.chip = true;
    n.prove = Prove::Chip;
    n
}

/// P31 / P32 / P33 / P35: whatever is wrong with the proof, the attempt ends before anything is stored and before
/// claim/begin. Negative control (mutant, never committed): on_proof without check_proof_answer -> every case here
/// persists and sends claim/begin.
#[cfg(feature = "dev-trust")]
#[test]
fn a_bad_proof_ends_the_claim_before_anything_is_stored() {
    let v = vectors();
    for p in [Prove::OtherH, Prove::HighS, Prove::Short] {
        let mut n = Node::new(v.clone(), &did(&v));
        n.prove = p;
        let (e, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
        assert!(matches!(e, End::CertRejected(nodecert::Error::Proof(_))), "{p:?}: {e:?}");
        assert!(!persisted, "{p:?}: nothing is stored for a node that did not prove its key");
        assert_eq!(got, ["msg1", "id/prove"], "{p:?}: nothing after id/prove");
    }
}

/// P21 / P36: a chip node is claimed; the node accepts our CheckMac, which is over the CHIP's serial (the node id is
/// another value), and the pending keeps the slot 2 key. Negative control: `sn = v.claim_sn` replaced by the node id
/// (key 7) -> the fake node answers 9 (TryReplay).
#[cfg(feature = "dev-trust")]
#[test]
fn a_chip_node_is_claimed_with_the_chip_serial() {
    let v = vectors();
    assert_ne!(v["v2"]["chip"]["chip_sn"], v["v2"]["chip"]["device_id"]);
    let mut n = chip_node(&v);
    let (e, persisted, got) = run(&mut n, input(&v, &chip_did(&v), k(&v)), true);
    assert!(persisted);
    assert_eq!(got, ["msg1", "id/prove", "claim/begin", "claim/finish"]);
    assert!(matches!(e, End::Finished(ClaimFinish::Claimed(_))), "{e:?}");
}

/// P34: the chip's proof is by the session key (slot 0). One made by the identity key (slot 1, the certificate's
/// subject key), by the file key, or relayed from another connection is refused.
#[cfg(feature = "dev-trust")]
#[test]
fn a_chip_proof_by_another_key_is_refused() {
    let v = vectors();
    for p in [Prove::ChipIdentityKey, Prove::File, Prove::OtherH, Prove::HighS] {
        let mut n = chip_node(&v);
        n.prove = p;
        let (e, persisted, got) = run(&mut n, input(&v, &chip_did(&v), k(&v)), true);
        assert!(matches!(e, End::CertRejected(nodecert::Error::Proof(_))), "{p:?}: {e:?}");
        assert!(!persisted && got == ["msg1", "id/prove"], "{p:?}");
    }
}

/// P24: a field build refuses a chip node too, before id/prove.
#[cfg(not(feature = "dev-trust"))]
#[test]
fn field_build_refuses_a_chip_node_before_writing_anything() {
    let v = vectors();
    let mut n = chip_node(&v);
    let (e, persisted, got) = run(&mut n, input(&v, &chip_did(&v), k(&v)), true);
    assert_eq!(e, End::CertRejected(nodecert::Error::Untrusted));
    assert!(!persisted);
    assert_eq!(got, ["msg1"]);
}

/// P35: a response map may grow — an extra key beside the signature is not looked at and the claim goes on.
#[cfg(feature = "dev-trust")]
#[test]
fn an_extra_key_in_the_proof_answer_is_ignored() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    n.prove = Prove::ExtraKey;
    let (e, persisted, _) = run(&mut n, input(&v, &did(&v), k(&v)), true);
    assert!(persisted && matches!(e, End::Finished(ClaimFinish::Claimed(_))), "{e:?}");
}

/// D3 (security review 2026-12-05, finding 1): a node that answers id/prove with an error (busy: 7, over its quota:
/// 12) said nothing about its identity — the attempt ends as ProveRefused, never as a rejected certificate, and
/// nothing is stored or asked. Negative control: without the Outcome::Err branch these end as CertRejected(Proof).
#[cfg(feature = "dev-trust")]
#[test]
fn a_refused_proof_is_not_a_rejected_certificate() {
    let v = vectors();
    for code in [7, 12, 3] {
        let mut n = Node::new(v.clone(), &did(&v));
        n.prove = Prove::Refuse(code);
        let (e, persisted, got) = run(&mut n, input(&v, &did(&v), k(&v)), true);
        assert!(matches!(e, End::ProveRefused(Outcome::Err { code: c, .. }) if c == code), "{code}: {e:?}");
        assert!(!persisted && got == ["msg1", "id/prove"], "{code}");
    }
}

/// #255 radio owner §10b (trace T9, the claim row): a node that reboots to apply the claim answers {5, 6} and the
/// claim reports that window; a node that applies it in place answers {6, 8} WITHOUT key 5, and the claim reports no
/// window at all — the naming page then has no 「節點正在重開」 line to show (6c89, 2026-12-11: it said 150 s after a
/// claim that never rebooted).
// the vectors' node carries a dev certificate: the dev build only (a field build refuses it before any claim)
#[cfg(feature = "dev-trust")]
#[test]
fn a_claim_applied_in_place_reports_no_reboot_window() {
    let v = vectors();
    let mut n = Node::new(v.clone(), &did(&v));
    n.finish_more = vec![(4, V::Bytes(vec![7; 16])), (5, V::Uint(5)), (6, V::Uint(150))];
    let (e, _, _, down) = run_down(&mut n, input(&v, &did(&v), k(&v)), true);
    assert!(matches!(e, End::Finished(ClaimFinish::Claimed(_))), "{e:?}");
    assert_eq!(down, 150, "a rebooting claim: the node's own window");

    let mut n = Node::new(v.clone(), &did(&v));
    n.finish_more = vec![(4, V::Bytes(vec![7; 16])), (6, V::Uint(150)), (8, V::Uint(333))];
    let (e, _, _, down) = run_down(&mut n, input(&v, &did(&v), k(&v)), true);
    assert!(matches!(e, End::Finished(ClaimFinish::Claimed(_))), "{e:?}");
    assert_eq!(down, 0, "applied in place: nothing is away");

    // an older node (no key 4/5/6/8 at all): unchanged, the default window
    let mut n = Node::new(v.clone(), &did(&v));
    let (_, _, _, down) = run_down(&mut n, input(&v, &did(&v), k(&v)), true);
    assert_eq!(down, flow::RESET_DOWN_DEFAULT_S);
}
