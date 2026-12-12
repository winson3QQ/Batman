//! #255 radio silence in the App (design 255-silence-design-v3; rows T-Q1 – T-Q4).
//!
//! T-Q1  status key 16 -> the row, colour and sentence of the status page; it wins over the fault rows and over a
//!       stale answer; absent or malformed = the page as it was.
//! T-Q2 / T-Q3 / T-Q4  what the answer to `silence/enter` and `silence/exit` means, and every sentence.

use batman_proto::cbor::Value as V;
use batman_proto::envelope::Outcome;
use batman_proto::flow::Applied;
use batman_proto::silence::{self as sl, Enter, Exit};
use batman_proto::statuspage::{self as sp, Answer, Color, Row, Silence};

fn u(k: u64) -> V {
    V::Uint(k)
}
fn m(e: Vec<(V, V)>) -> V {
    V::Map(e)
}
fn t(k: &str) -> V {
    V::Text(k.into())
}

/// key 16 as the node sends it
fn k16(want: bool, unsaved: bool, on_air: bool) -> V {
    let mut e = vec![(u(1), V::Bool(want))];
    if unsaved {
        e.push((u(2), V::Bool(true)));
    }
    if on_air {
        e.push((u(3), V::Bool(true)));
    }
    m(e)
}

/// an owner's status of a node whose radios are down: not JOINED with `code`, CRIT, no plink; `k1` 2 = member
fn radio_down(k1: u64, code: u64, k16: Option<V>) -> V {
    let join = m(vec![(t("plinks"), u(0)), (t("state"), t("NOT_JOINED"))]);
    let f = m(vec![(t("join"), join), (t("uptime_s"), u(4000))]);
    let mut e = vec![(u(1), u(k1)), (u(2), u(2)), (u(5), m(vec![(u(1), u(code)), (u(2), t("radio down"))])), (u(15), f)];
    if let Some(x) = k16 {
        e.push((u(16), x));
    }
    m(e)
}

fn stale(k16: Option<V>) -> V {
    let mut e = vec![(u(1), u(2)), (u(15), m(vec![(t("stale"), V::Bool(true))]))];
    if let Some(x) = k16 {
        e.push((u(16), x));
    }
    m(e)
}

fn verdict(v: &V) -> sp::Verdict {
    sp::link_verdict(Answer::Body(v))
}

#[test]
fn q1_today_a_silenced_node_reads_as_a_fault() {
    // the negative control of the whole row: without key 16 these are the sentences 47ee showed on 2026-12-12
    assert_eq!(verdict(&radio_down(2, 4, None)).row, Row::RadioFault);
    assert_eq!(verdict(&radio_down(2, 3, None)).row, Row::RadioOff);
    assert_eq!(verdict(&stale(None)).row, Row::Unknown);
    assert_eq!(sp::silence_of(Answer::Body(&radio_down(2, 4, None))), None);
}

#[test]
fn q1_silent_wins_over_the_fault_rows_and_over_stale() {
    for (name, v) in [
        ("runtime silence (code 4)", radio_down(2, 4, Some(k16(true, false, false)))),
        ("boot silence (code 3)", radio_down(2, 3, Some(k16(true, false, false)))),
        ("stale answer", stale(Some(k16(true, false, false)))),
        ("claimed, not in a network", radio_down(1, 4, Some(k16(true, false, false)))),
    ] {
        let x = verdict(&v);
        assert_eq!((x.row, x.color, x.sentence.as_str()), (Row::Silent, Color::Yellow, sp::SILENT), "{name}");
        assert_eq!((x.warning, x.note, x.lag_note), (None, None, None), "{name}");
        assert!(!x.sentence.contains("重新開機") && !x.sentence.contains("維修"), "{name}: {}", x.sentence);
    }
}

#[test]
fn q1_unsaved_and_on_air() {
    let x = verdict(&radio_down(2, 4, Some(k16(true, true, false))));
    assert_eq!((x.row, x.color, x.warning), (Row::Silent, Color::Yellow, Some(sp::SILENT_UNSAVED)));
    let x = verdict(&radio_down(2, 4, Some(k16(true, false, true))));
    assert_eq!((x.row, x.color, x.sentence.as_str()), (Row::SilentOnAir, Color::Red, sp::SILENT_ON_AIR));
    let x = verdict(&stale(Some(k16(true, true, true))));
    assert_eq!((x.row, x.color), (Row::SilentOnAir, Color::Red));
    assert_eq!(x.sentence, format!("{}{}", sp::SILENT_ON_AIR, sp::SILENT_ON_AIR_UNSAVED));
    assert!(x.sentence.contains("再開機會恢復發射"));
}

#[test]
fn q1_not_silent_absent_or_malformed_leave_the_page_alone() {
    let base = verdict(&radio_down(2, 4, None));
    assert_eq!(verdict(&radio_down(2, 4, Some(k16(false, false, false)))), base);
    assert_eq!(sp::silence_of(Answer::Body(&radio_down(2, 4, Some(k16(false, false, false))))), Some(Silence { want: false, unsaved: false, on_air: false }));
    for (name, bad) in [
        ("a bool", V::Bool(true)),
        ("key 1 is text", m(vec![(u(1), t("yes"))])),
        ("key 1 missing", m(vec![(u(3), V::Bool(true))])),
        ("an empty map", m(vec![])),
    ] {
        let v = radio_down(2, 4, Some(bad));
        assert_eq!(sp::silence_of(Answer::Body(&v)), None, "{name}");
        assert_eq!(verdict(&v), base, "{name}");
    }
    assert_eq!(sp::silence_of(Answer::Error(3)), None);
    // code review MINOR-8: a key 2 / 3 that is there but is not a bool is read the careful way — "not saved",
    // "may be on air" — never as "all is well"; only an explicit false (or no key) clears it
    let v = radio_down(2, 4, Some(m(vec![(u(1), V::Bool(true)), (u(2), t("x")), (u(3), u(1))])));
    assert_eq!(sp::silence_of(Answer::Body(&v)), Some(Silence { want: true, unsaved: true, on_air: true }));
    let v = radio_down(2, 4, Some(m(vec![(u(1), V::Bool(true)), (u(2), V::Bool(false)), (u(3), V::Bool(false))])));
    assert_eq!(sp::silence_of(Answer::Body(&v)), Some(Silence { want: true, unsaved: false, on_air: false }));
}

/// T-V1: the App reads the bytes the node's helper sends (the same file is checked against the helper's encoder in
/// feed/batman-prov/src/node/silence_test.go).
#[test]
fn v1_the_shared_vectors_of_key_16() {
    let p = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/vectors/255-silence-status.json");
    let j: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&p).expect("vector file")).expect("json");
    let cases = j["cases"].as_array().expect("cases");
    assert!(cases.len() >= 5, "the vector file lost cases");
    for c in cases {
        let name = c["name"].as_str().unwrap();
        let hex = c["hex"].as_str().unwrap();
        let bytes: Vec<u8> = (0..hex.len()).step_by(2).map(|i| u8::from_str_radix(&hex[i..i + 2], 16).unwrap()).collect();
        let v = batman_proto::cbor::decode(&bytes).unwrap_or_else(|e| panic!("{name}: {e:?}"));
        let want = Silence { want: c["want"].as_bool().unwrap(), unsaved: c["unsaved"].as_bool().unwrap(), on_air: c["on_air"].as_bool().unwrap() };
        assert_eq!(sp::silence_of(Answer::Body(&v)), Some(want), "{name}");
    }
}

fn ok(e: Vec<(V, V)>) -> Outcome {
    Outcome::Ok(m(e))
}
fn err(code: u64) -> Outcome {
    Outcome::Err { code, detail: V::Null }
}
const ON: Option<Silence> = Some(Silence { want: true, unsaved: false, on_air: false });
const ON_UNSAVED: Option<Silence> = Some(Silence { want: true, unsaved: true, on_air: false });
const OFF: Option<Silence> = Some(Silence { want: false, unsaved: false, on_air: false });

#[test]
fn q2_enter_outcomes_and_sentences() {
    let e = sl::enter_outcome(true, None, Some(&ok(vec![(u(7), V::Bool(true))])));
    assert_eq!(e, Enter::Entered { saved: true });
    assert_eq!(e.text(ON), None, "an accepted, saved silence needs no sentence: the switch shows it");
    let e = sl::enter_outcome(true, None, Some(&ok(vec![(u(7), V::Bool(false))])));
    assert_eq!(e, Enter::Entered { saved: false });
    assert_eq!(e.text(ON_UNSAVED).as_deref(), Some(sl::ENTER_UNSAVED));
    // a reply without a readable key 7 is not "saved"
    assert_eq!(sl::enter_outcome(true, None, Some(&ok(vec![]))), Enter::Entered { saved: false });
    for (code, want, text) in [
        (7, Enter::Busy, sl::BUSY),
        (11, Enter::Rejected, sl::CANNOT),
        (10, Enter::Storage, sl::ENTER_STORAGE),
        (3, Enter::Forbidden, sl::FORBIDDEN),
        (6, Enter::Unsupported, sl::UNSUPPORTED),
        (2, Enter::Unsupported, sl::UNSUPPORTED),
    ] {
        let e = sl::enter_outcome(true, None, Some(&err(code)));
        assert_eq!(e, want, "code {code}");
        assert_eq!(e.text(OFF).as_deref(), Some(text), "code {code}");
    }
    assert_eq!(sl::enter_outcome(true, None, Some(&err(99))).text(OFF), Some(format!("{}\u{1E}代碼 99\u{1F}", sl::CANNOT)));
    assert_eq!(sl::enter_outcome(true, None, None), Enter::NoReply);
    assert_eq!(Enter::NoReply.text(None).as_deref(), Some(sl::UNSURE));
    assert_eq!(sl::enter_outcome(false, Some(7), None), Enter::NotSent { code: Some(7) });
    assert_eq!(Enter::NotSent { code: Some(7) }.text(OFF).as_deref(), Some(sl::NOT_SENT_BUSY));
    assert_eq!(Enter::NotSent { code: None }.text(OFF).as_deref(), Some(sl::NOT_SENT_SIGN));
    assert!(Enter::NotSent { code: Some(12) }.text(OFF).unwrap().starts_with(sl::NOT_SENT));
}

#[test]
fn q3_exit_outcomes() {
    // in place: {4 op, 6, 8}, no key 5
    let e = sl::exit_outcome(true, None, Some(&ok(vec![(u(4), V::Bytes(vec![0; 32])), (u(6), u(150)), (u(8), u(123))])));
    assert_eq!(e, Exit::Accepted(Applied::InPlace { max_s: 273 }));
    assert_eq!(e.text(ON), None);
    // the reboot path (a degraded boot, staged uci): key 5
    let e = sl::exit_outcome(true, None, Some(&ok(vec![(u(4), V::Bytes(vec![0; 32])), (u(5), u(5)), (u(6), u(150))])));
    assert_eq!(e, Exit::Accepted(Applied::Reboot { down_s: 150 }));
    assert_eq!(sl::exit_outcome(true, None, None), Exit::NoReply);
    assert_eq!(Exit::NoReply.text(None).as_deref(), Some(sl::UNSURE));
    assert_eq!(sl::exit_outcome(false, None, None), Exit::NotSent { code: None });
}

#[test]
fn q4_exit_refusals_read_the_state_after_the_answer() {
    // 11 covers "not silenced" and "the verdict is not valid" alike: the re-read tells them apart
    let e = sl::exit_outcome(true, None, Some(&err(11)));
    assert_eq!(e, Exit::Rejected);
    assert_eq!(e.text(OFF), None, "it is not silenced: nothing to say, the switch shows off");
    assert_eq!(e.text(ON).as_deref(), Some(sl::CANNOT));
    assert_eq!(e.text(None).as_deref(), Some(sl::CANNOT), "no fresh read: do not claim it worked");
    let e = sl::exit_outcome(true, None, Some(&err(10)));
    assert_eq!(e, Exit::Storage);
    assert_eq!(e.text(ON).as_deref(), Some(sl::EXIT_STORAGE));
    assert_eq!(e.text(ON_UNSAVED), Some(format!("{}{}", sl::EXIT_STORAGE, sl::EXIT_STORAGE_UNSAVED)));
    assert_eq!(sl::exit_outcome(true, None, Some(&err(7))).text(ON).as_deref(), Some(sl::BUSY));
    assert_eq!(sl::exit_outcome(true, None, Some(&err(3))).text(ON).as_deref(), Some(sl::FORBIDDEN));
    assert_eq!(sl::exit_outcome(true, None, Some(&err(6))).text(ON).as_deref(), Some(sl::UNSUPPORTED));
}

#[test]
fn q4_the_sentences_are_pinned() {
    assert_eq!(sp::SILENT, "無線電靜默中");
    assert_eq!(sp::SILENT_ON_AIR, "這台應該靜默，但無線電仍在發射 — 請關掉這台的電源");
    assert_eq!(sp::SILENT_ON_AIR_UNSAVED, "（這台的靜默還沒存下來，再開機會恢復發射）");
    assert_eq!(sp::SILENT_UNSAVED, "靜默還沒存下來，重新開機後會恢復發射");
    assert_eq!(sl::BUSY, "[REQ_FAIL] 節點正在處理別的變更，等一下再試");
    assert_eq!(sl::CANNOT, "[REQ_FAIL] 這台現在不能改無線電靜默，請看上面的狀態");
    assert_eq!(sl::ENTER_UNSAVED, "[REQ_FAIL] 已進入靜默，但這台現在存不下來 — 重新開機後會恢復發射");
    assert_eq!(sl::ENTER_STORAGE, "[REQ_FAIL] 這台現在存不了設定，沒有進入靜默");
    assert_eq!(sl::EXIT_STORAGE, "[REQ_FAIL] 這台現在存不了設定，靜默解不開 — 請重新開機");
    assert_eq!(sl::EXIT_STORAGE_UNSAVED, "；重新開機後靜默會解除");
    assert_eq!(sl::FORBIDDEN, "[REQ_FAIL] 這支手機不是這台的擁有者");
    assert_eq!(sl::UNSUPPORTED, "[REQ_FAIL] 這台節點的軟體還不支援無線電靜默，請先更新節點");
    assert_eq!(sl::UNSURE, "[REQ_FAIL] 結果不明 — 重新連上後會顯示這台現在的狀態");
    assert_eq!(sl::NOT_SENT_BUSY, "[REQ_FAIL] 節點正在處理別的請求 — 沒有送出，稍後再試");
    assert_eq!(sl::NOT_SENT_SIGN, "[REQ_FAIL] 沒有送出（手機簽章失敗）— 請再按一次");
    assert_eq!(sl::NOT_SENT, "[REQ_FAIL] 沒有送出 — 請重新連線後再試");
    assert_eq!(sl::CONFIRM_TITLE, "進入無線電靜默？");
    assert_eq!(sl::CONFIRM_BODY, "這台會停止 HaLow 與手機 Wi-Fi 的發射並離開隊伍網路。藍牙仍開著。要結束靜默，手機必須在這台旁邊。");
    assert_eq!(sl::CONFIRM_MAINT, "進行中的軟體更新會中止。");
    assert_eq!(sl::LOCKED, "先關掉無線電靜默");
    assert_eq!(sl::CLOSING, "正在關閉無線電…");
    assert_eq!(sl::WIFI_NOTE, "無線電靜默中，結束後才會出現");
    assert_eq!(sl::ENTER_LIMIT_S, 15);
}
