//! 「恢復出廠設定」 (docs/design/255-owner-reset.md §3.6, §11; trace 255-owner-reset-trace.md A1, A2):
//! `flow::reset_outcome` over every answer the app can get, and the protocol vectors' `reset` request and response
//! (the same bytes the node side is tested with: provd TestResetProtocolVector).

use batman_proto::cbor::{self, Value as V};
use batman_proto::envelope::Outcome;
use batman_proto::flow::{self, Reset};
use batman_proto::sig;
use p256::ecdsa::signature::Verifier;
use serde_json::Value as J;

fn vectors() -> J {
    let p = concat!(env!("CARGO_MANIFEST_DIR"), "/../../../tests/vectors/219-protocol/vectors.json");
    serde_json::from_str(&std::fs::read_to_string(p).expect("vectors.json")).unwrap()
}

fn h(v: &J) -> Vec<u8> {
    hex::decode(v.as_str().expect("hex string")).unwrap()
}

fn err(code: u64) -> Outcome {
    Outcome::Err { code, detail: V::Map(vec![]) }
}

/// A2: one outcome per code. The three refusals that can only come before the node's commit leave the record alone
/// at once; E_BUSY, E_REJECTED and a code the app does not know search first (the commit may have happened).
#[test]
fn a2_every_code_has_its_outcome() {
    let cases: [(u64, Reset, Option<u64>); 6] = [
        (flow::E_FORBIDDEN, Reset::Forbidden, None),
        (flow::E_STORAGE, Reset::Storage, None),
        (flow::E_UNSUPPORTED, Reset::Unsupported, None),
        (flow::E_BUSY, Reset::Busy, Some(30)),
        (flow::E_REJECTED, Reset::Rejected, Some(30)),
        (99, Reset::Other(99), Some(30)),
    ];
    for (code, want, probe) in cases {
        let r = flow::reset_outcome(true, None, Some(&err(code)));
        assert_eq!(r, want, "code {code}");
        assert_eq!(r.needs_probe(), probe, "code {code}: search");
        assert!(r.text().starts_with("[REQ_FAIL] "), "code {code}: {}", r.text());
    }
    // each sentence is its own
    let texts: Vec<String> =
        [3u64, 10, 6, 7, 11].iter().map(|c| flow::reset_outcome(true, None, Some(&err(*c))).text()).collect();
    for (i, a) in texts.iter().enumerate() {
        for b in &texts[i + 1..] {
            assert_ne!(a, b);
        }
    }
    assert!(texts[0].contains("不是這台的擁有者") && texts[0].contains("還在網路裡"));
    assert!(texts[1].contains("儲存有問題"));
    assert!(texts[2].contains("請先更新"));
    assert!(texts[3].contains("稍後再試"));
    assert!(texts[4].contains("靜默"));
    // an unknown code reads as E_REJECTED does
    assert!(flow::reset_outcome(true, None, Some(&err(99))).text().contains("靜默"));
}

/// A3 (the rule's first half): an OK and a missing answer are both "search, then decide" — never "done".
#[test]
fn a3_ok_and_no_reply_both_search() {
    let ok = |b: Vec<(V, V)>| flow::reset_outcome(true, None, Some(&Outcome::Ok(V::Map(b))));
    assert_eq!(ok(vec![(V::Uint(5), V::Uint(5)), (V::Uint(6), V::Uint(150))]), Reset::Accepted { down_s: 150 });
    assert_eq!(ok(vec![(V::Uint(5), V::Uint(5)), (V::Uint(6), V::Uint(200))]).needs_probe(), Some(200));
    // key 6 missing or not a number: 150
    assert_eq!(ok(vec![]), Reset::Accepted { down_s: 150 });
    assert_eq!(ok(vec![(V::Uint(6), V::Text("soon".into()))]), Reset::Accepted { down_s: 150 });
    // key 6 is the node's: bounded both ways
    assert_eq!(ok(vec![(V::Uint(6), V::Uint(u64::MAX))]), Reset::Accepted { down_s: flow::RESET_DOWN_MAX_S });
    assert_eq!(ok(vec![(V::Uint(6), V::Uint(0))]), Reset::Accepted { down_s: flow::RESET_PROBE_SHORT_S });
    let none = flow::reset_outcome(true, None, None);
    assert_eq!(none, Reset::NoReply);
    assert_eq!(none.needs_probe(), Some(150));
    // what the page says when the search ends without the proof: unsure, and which of the two it was
    let (a, n) = (ok(vec![]).text(), none.text());
    assert!(a.starts_with("[RESET_UNSURE] ") && a.contains("節點回報已恢復出廠"), "{a}");
    assert!(n.starts_with("[RESET_UNSURE] ") && n.contains("不確定有沒有完成"), "{n}");
    assert!(!a.contains("RESET_DONE") && !n.contains("RESET_DONE"));
    assert!(flow::RESET_DONE.contains("拔電再上電"));
}

/// Not written (op/nonce refused, the signature failed): nothing happened on the node — no search.
#[test]
fn not_sent_never_searches() {
    for code in [Some(flow::E_BUSY), Some(flow::E_FORBIDDEN), Some(flow::E_RATE), None] {
        let r = flow::reset_outcome(false, code, None);
        assert_eq!(r, Reset::NotSent { code });
        assert_eq!(r.needs_probe(), None);
        assert!(r.text().contains("沒有送出"), "{}", r.text());
    }
    // even with an answer in hand, "not sent" wins
    assert_eq!(flow::reset_outcome(false, Some(7), Some(&Outcome::Ok(V::Map(vec![])))), Reset::NotSent { code: Some(7) });
}

/// A1: the vectors' `reset`. The request is the envelope the app builds (type `reset`, a body that is only the
/// owner-op) byte for byte; its signature verifies over the input the app computes for an empty body; the response
/// reads as accepted, 150 s.
#[test]
fn a1_protocol_vector() {
    let v = vectors();
    let env = &v["envelope"];
    let want = h(&env["request_reset"]);
    let req = cbor::decode(&want).unwrap();
    assert_eq!(req.get(2).and_then(|t| t.as_text()), Some("reset"));
    let id = req.get(1).and_then(|t| t.as_uint()).unwrap();
    let op = req.get(3).and_then(|b| b.get(31)).expect("key 31");
    let sigb: [u8; 64] = op.get(2).and_then(|s| s.as_bytes()).unwrap().try_into().unwrap();
    let empty = V::Map(vec![]);
    // the app's own construction gives the vector's bytes
    let body = sig::with_owner_op(&empty, "reset", &sigb).unwrap();
    assert_eq!(sig::request(id, "reset", body), want);
    // the signature is over the app's input for (h, nonce_helper, "reset", {})
    let hh: [u8; 32] = h(&v["noise_nxpsk0_owner"]["handshake_hash"]).try_into().unwrap();
    let nonce: [u8; 32] = h(&v["owner_op"]["nonce_helper"]).try_into().unwrap();
    let input = sig::owner_op_input(&hh, &nonce, "reset", &empty).unwrap();
    let vk = p256::ecdsa::VerifyingKey::from_sec1_bytes(&h(&v["keys"]["owner_sign_pub"])).unwrap();
    let s = p256::ecdsa::Signature::from_slice(&sigb).unwrap();
    assert!(vk.verify(&input, &s).is_ok(), "the vector's reset signature does not verify over the app's input");
    // the two negatives are not what the app builds
    assert_ne!(h(&env["negative_reset_without_op"]), want);
    assert_ne!(h(&env["negative_reset_with_argument"]), want);
    // the response: {1: id, 4: 0, 3: {5: 5, 6: 150}}
    let resp = batman_proto::envelope::parse_response(&h(&env["response_reset"]), id).unwrap();
    let r = flow::reset_outcome(true, None, Some(&resp));
    assert_eq!(r, Reset::Accepted { down_s: 150 });
    let Outcome::Ok(b) = resp else { panic!("not OK") };
    assert_eq!(b.get(5).and_then(V::as_uint), Some(5));
}
