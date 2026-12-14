//! flow: every row of design §5.1 / §5.2 / §5.4 with a fake node reply (design §5.4: "每一列都有 Rust 假回應測項").

use batman_proto::cbor::Value as V;
use batman_proto::envelope::Outcome;
use batman_proto::flow::*;

fn m(pairs: Vec<(u64, V)>) -> V {
    V::Map(pairs.into_iter().map(|(k, v)| (V::Uint(k), v)).collect())
}
fn err(code: u64) -> Outcome {
    Outcome::Err { code, detail: m(vec![]) }
}
fn creds_body() -> V {
    m(vec![(1, V::Bytes(vec![1; 32])), (2, V::Bytes(vec![2; 32])), (3, V::Text("pw-xyz".into()))])
}
fn want_creds() -> Creds {
    Creds { owner_tag_key: [1; 32], adv_owner_key: [2; 32], root_password: "pw-xyz".into() }
}

#[test]
fn claim_finish_rows() {
    assert_eq!(claim_finish(&Outcome::Ok(creds_body())), ClaimFinish::Claimed(want_creds()));
    // a success the app cannot use is still committed on the node: replay, never "nothing happened"
    for bad in [
        m(vec![]),
        m(vec![(1, V::Bytes(vec![1; 31])), (2, V::Bytes(vec![2; 32])), (3, V::Text("p".into()))]),
        m(vec![(1, V::Bytes(vec![1; 32])), (2, V::Bytes(vec![2; 32])), (3, V::Text(String::new()))]),
        m(vec![(1, V::Bytes(vec![1; 32])), (2, V::Bytes(vec![2; 32])), (3, V::Bytes(b"p".to_vec()))]),
    ] {
        assert_eq!(claim_finish(&Outcome::Ok(bad)), ClaimFinish::Committed);
    }
    assert_eq!(claim_finish(&err(13)), ClaimFinish::Committed);
    let legacy = Outcome::Err { code: 6, detail: m(vec![(1, V::Text("claim".into())), (2, V::Uint(10))]) };
    assert_eq!(claim_finish(&legacy), ClaimFinish::LegacyNoSshKey);
    // 6 without reason 10, or for another capability: result unknown
    assert_eq!(claim_finish(&Outcome::Err { code: 6, detail: m(vec![(1, V::Text("claim".into()))]) }), ClaimFinish::Unknown);
    assert_eq!(claim_finish(&Outcome::Err { code: 6, detail: m(vec![(1, V::Text("x".into())), (2, V::Uint(10))]) }), ClaimFinish::Unknown);
    assert_eq!(claim_finish(&err(3)), ClaimFinish::BeginAgain);
    assert_eq!(claim_finish(&err(4)), ClaimFinish::AppBug);
    assert_eq!(claim_finish(&err(9)), ClaimFinish::TryReplay);
    assert_eq!(claim_finish(&err(11)), ClaimFinish::NotReady); // #255 owner reset: a node in R1
    for c in [1, 2, 5, 7, 8, 10, 12, 14, 99] {
        assert_eq!(claim_finish(&err(c)), ClaimFinish::Unknown, "code {c}");
    }
}

#[test]
fn claim_replay_rows() {
    assert_eq!(claim_replay(&Outcome::Ok(creds_body())), ClaimReplay::Recovered(want_creds()));
    assert_eq!(claim_replay(&Outcome::Ok(m(vec![]))), ClaimReplay::Unknown);
    assert_eq!(claim_replay(&err(13)), ClaimReplay::Reconnect);
    assert_eq!(claim_replay(&err(12)), ClaimReplay::RateLimited);
    assert_eq!(claim_replay(&err(3)), ClaimReplay::Refused);
    assert_eq!(claim_replay(&err(4)), ClaimReplay::Refused);
    // 254-app-replay §4 / R2: 7 and 10 are "next round", every other code stops (6 / 11 / unknown codes)
    assert_eq!(claim_replay(&err(7)), ClaimReplay::Busy);
    assert_eq!(claim_replay(&err(10)), ClaimReplay::Busy);
    for c in [1, 2, 5, 6, 8, 9, 11, 14, 99] {
        assert_eq!(claim_replay(&err(c)), ClaimReplay::Unknown, "code {c}");
    }
}

#[test]
fn network_join_rows() {
    assert_eq!(network_join(&Outcome::Ok(m(vec![(1, V::Uint(0))]))), JoinReply::Applied);
    assert_eq!(network_join(&err(4)), JoinReply::Rejected);
    assert_eq!(network_join(&err(3)), JoinReply::NewNonce);
    for c in [5, 6, 7, 10, 11, 12, 13, 99] {
        assert_eq!(network_join(&err(c)), JoinReply::ReadInfo, "code {c}");
    }
}

#[test]
fn join_state_table() {
    let ours = [7u8; 16];
    let info = |extra: Vec<(u64, V)>| {
        let mut p = vec![(1, V::Text("abc".into())), (7, V::Uint(1))];
        p.extend(extra);
        m(p)
    };
    let id = |b: u8| V::Bytes(vec![b; 16]);
    assert_eq!(join_state(&info(vec![(9, V::Uint(1)), (10, id(7)), (11, V::Bool(false))]), &ours), JoinState::Applied { save_pending: false });
    assert_eq!(join_state(&info(vec![(9, V::Uint(1)), (10, id(7)), (11, V::Bool(true))]), &ours), JoinState::Applied { save_pending: true });
    assert_eq!(join_state(&info(vec![(10, id(7))]), &ours), JoinState::Applied { save_pending: false });
    assert_eq!(join_state(&info(vec![(11, V::Bool(true))]), &ours), JoinState::InProgress);
    assert_eq!(join_state(&info(vec![(11, V::Bool(false))]), &ours), JoinState::NotApplied);
    assert_eq!(join_state(&info(vec![(9, V::Uint(1)), (10, id(8)), (11, V::Bool(false))]), &ours), JoinState::OtherNetwork);
    assert_eq!(join_state(&info(vec![(10, id(8)), (11, V::Bool(true))]), &ours), JoinState::OtherNetwork);
    assert_eq!(join_state(&info(vec![]), &ours), JoinState::Unknown);
    // malformed: never Applied / NotApplied (NotApplied would re-send)
    assert_eq!(join_state(&info(vec![(10, V::Bytes(vec![7; 15]))]), &ours), JoinState::Unknown);
    assert_eq!(join_state(&info(vec![(10, V::Text("x".into()))]), &ours), JoinState::Unknown);
    assert_eq!(join_state(&info(vec![(11, V::Uint(0))]), &ours), JoinState::Unknown);
    assert_eq!(join_state(&info(vec![(10, id(7)), (11, V::Uint(1))]), &ours), JoinState::Unknown);
}

/// `down_window_s`: how long the node says it will be away after a verb that reboots it (key 6). The claim answers
/// with the same two fields as every other rebooting verb (`node/sl3verbs.go` openReply {5, 6}); until 2026-12-06
/// the app dropped them after a claim and fell back to 「正在找節點…」, which reads like a node that dropped off.
#[test]
fn down_window_rows() {
    // what the bench saw on a real claim: 150 s
    assert_eq!(down_window_s(&m(vec![(5, V::Uint(5)), (6, V::Uint(150))])), 150);
    // missing (an older node, or a body without it): the default, never 0 — 0 would mean "look once and give up"
    assert_eq!(down_window_s(&m(vec![(5, V::Uint(5))])), RESET_DOWN_DEFAULT_S);
    assert_eq!(down_window_s(&m(vec![])), RESET_DOWN_DEFAULT_S);
    // unreadable (wrong type) is treated as missing
    assert_eq!(down_window_s(&m(vec![(6, V::Text("150".into()))])), RESET_DOWN_DEFAULT_S);
    // the node's number is bounded both ways: a tiny one must still give the phone time to look, and a wrong big
    // one must not keep it searching for hours
    assert_eq!(down_window_s(&m(vec![(6, V::Uint(1))])), RESET_PROBE_SHORT_S);
    assert_eq!(down_window_s(&m(vec![(6, V::Uint(86_400))])), RESET_DOWN_MAX_S);
    // the reset path answers the same way, through the same helper
    assert_eq!(reset_outcome(true, None, Some(&Outcome::Ok(m(vec![(6, V::Uint(150))])))), Reset::Accepted { down_s: 150 });
}

/// #255 radio owner §3 / §10b: what a committed change's answer says the node does next. Key 5 (`reboot_in_s`) is the
/// only thing that means a reboot; key 8 (`apply_max_s`) without key 5 means the node applies it in place and the
/// answer's key 6 is only the window of the fallback reboot. Anything else reads as a reboot (the old behaviour).
#[test]
fn applied_rows() {
    let op = || V::Bytes(vec![7; 16]);
    // a node that reboots (SL-3 openReply), and an older answer without the fields
    assert_eq!(applied(&m(vec![(4, op()), (5, V::Uint(5)), (6, V::Uint(150))])), Applied::Reboot { down_s: 150 });
    assert_eq!(applied(&m(vec![])), Applied::Reboot { down_s: RESET_DOWN_DEFAULT_S });
    assert_eq!(applied(&m(vec![(6, V::Uint(150))])), Applied::Reboot { down_s: 150 });
    // in place: what 6c89 answered on 2026-12-11 ({4, 6: 150, 8: 333}); the wait is key 8 + key 6
    assert_eq!(applied(&m(vec![(4, op()), (6, V::Uint(150)), (8, V::Uint(333))])), Applied::InPlace { max_s: 483 });
    assert_eq!(applied(&m(vec![(8, V::Uint(350))])), Applied::InPlace { max_s: 350 + RESET_DOWN_DEFAULT_S });
    // key 5 wins over key 8, whatever its type: a reboot was announced
    assert_eq!(applied(&m(vec![(5, V::Uint(5)), (6, V::Uint(150)), (8, V::Uint(333))])), Applied::Reboot { down_s: 150 });
    assert_eq!(applied(&m(vec![(5, V::Text("x".into())), (8, V::Uint(333))])), Applied::Reboot { down_s: RESET_DOWN_DEFAULT_S });
    // an unreadable key 8 is not an in-place answer
    assert_eq!(applied(&m(vec![(6, V::Uint(150)), (8, V::Text("333".into()))])), Applied::Reboot { down_s: 150 });
    // the node's number is bounded: a wrong big one must not keep a row spinning for hours
    assert_eq!(applied(&m(vec![(8, V::Uint(u64::MAX))])), Applied::InPlace { max_s: APPLY_MAX_S });
    assert_eq!(applied(&m(vec![(6, V::Uint(1)), (8, V::Uint(0))])), Applied::InPlace { max_s: RESET_PROBE_SHORT_S });
}

/// #255 radio owner §3: status key 10 `last_op` {1 result, ...} is how the app learns that a change applied in place
/// has ended (`node/sl3net.go` sl3Status; the results are `cmd/batman-provhelper/sl3.go` and `rwrite.go:486`).
#[test]
fn op_state_rows() {
    let st = |r: &str| m(vec![(1, V::Uint(2)), (10, m(vec![(1, V::Text(r.into())), (2, V::Text("settings".into())), (3, V::Uint(63))]))]);
    assert_eq!(op_state(&st("pending")), OpState::Pending);
    assert_eq!(op_state(&st("ok")), OpState::Ok);
    // #255 T-X2: a silenced node reports ok(silent); read as Unknown the page spun to 「請將節點斷電重開」
    assert_eq!(op_state(&st("ok(silent)")), OpState::Ok);
    assert_eq!(op_state(&st("ok(other)")), OpState::Unknown);
    // joined, nobody near: not a failure (§10b)
    assert_eq!(op_state(&st("isolated")), OpState::Isolated);
    for r in ["failed(radio)", "failed(converge)", "failed(services)", "failed(unchecked)"] {
        assert_eq!(op_state(&st(r)), OpState::Failed, "{r}");
    }
    // S5′: the apply failed and so did the reboot — only a power cycle ends it
    assert_eq!(op_state(&st("failed(reboot)")), OpState::Stuck);
    // no last_op, a member's view without it, a wrong type, a word this app does not know: not a result
    assert_eq!(op_state(&m(vec![(1, V::Uint(2))])), OpState::Unknown);
    assert_eq!(op_state(&m(vec![(10, V::Text("ok".into()))])), OpState::Unknown);
    assert_eq!(op_state(&m(vec![(10, m(vec![(1, V::Uint(0))]))])), OpState::Unknown);
    assert_eq!(op_state(&st("done")), OpState::Unknown);
    assert_eq!([OpState::Unknown, OpState::Pending, OpState::Ok, OpState::Isolated, OpState::Failed, OpState::Stuck].map(OpState::name), ["", "pending", "ok", "isolated", "failed", "stuck"]);
}

/// #255 (45d7, 2026-12-14: a board without a HaLow module; the App said 「約一分鐘後再試」): claim/finish refused with
/// E_REJECTED{2: 29} (219-protocol.cddl: no mesh interface on a HaLow radio) is its own end; E_REJECTED without a
/// reason, or with another, stays NotReady. Negative control: the 29 arm removed -> the first assert FAILS.
#[test]
fn claim_finish_no_halow() {
    let rej = |d: Vec<(u64, V)>| Outcome::Err { code: 11, detail: m(d) };
    assert_eq!(claim_finish(&rej(vec![(2, V::Uint(29))])), ClaimFinish::NoHalow);
    assert_eq!(claim_finish(&rej(vec![])), ClaimFinish::NotReady);
    assert_eq!(claim_finish(&rej(vec![(2, V::Uint(13))])), ClaimFinish::NotReady);
    assert_eq!(claim_finish(&rej(vec![(2, V::Text("29".into()))])), ClaimFinish::NotReady, "not a uint: no reason");
}
