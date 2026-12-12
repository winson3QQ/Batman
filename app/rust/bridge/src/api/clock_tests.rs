// #174 the App side of time/set (docs/design/174-rtc-boot-design-v5.md D6, D8; trace 174-rtc-trace.md I3, I4, I6, X6).
// Pure rules, tested without a node: what status key 14 says, when the App sends the phone's time by itself, the
// round-trip guard on op/nonce, and the lines the node page shows.
// Written before the code: on main 85981b4d `super::clock` does not exist -> this file does not compile.
use super::clock::{auto_send, node_time, rtt_ok, time_lines, view, NodeTime};
use batman_proto::cbor::Value;

fn k14(src: &str, rtc: &str, node_s: u64, ntp: Option<&str>) -> Value {
    let mut m = vec![
        (Value::Uint(1), Value::Text(src.into())),
        (Value::Uint(2), Value::Text(rtc.into())),
        (Value::Uint(3), Value::Uint(node_s)),
    ];
    if let Some(n) = ntp {
        m.push((Value::Uint(5), Value::Text(n.into())));
    }
    Value::Map(vec![(Value::Uint(1), Value::Uint(2)), (Value::Uint(14), Value::Map(m))])
}

const NODE: u64 = 1_790_000_000;
const PHONE_MS: i64 = 1_790_000_000_000;

fn t(src: &str, rtc: &str, ntp: &str) -> NodeTime {
    node_time(&k14(src, rtc, NODE, Some(ntp))).expect("key 14")
}

#[test]
fn an_older_node_has_no_key_14_and_is_never_sent_to() {
    let old = Value::Map(vec![(Value::Uint(1), Value::Uint(2))]);
    assert!(node_time(&old).is_none());
}

#[test]
fn key_14_is_read() {
    let n = t("rtc", "ok", "off");
    assert_eq!((n.source.as_str(), n.rtc.as_str(), n.node_unix_s, n.ntp.as_deref()), ("rtc", "ok", NODE, Some("off")));
    // malformed: a source that is not text -> treated as unknown, never a crash
    let bad = Value::Map(vec![(Value::Uint(14), Value::Map(vec![(Value::Uint(1), Value::Uint(7))]))]);
    let n = node_time(&bad).expect("present but malformed");
    assert_eq!(n.source, "unknown");
}

// D8 (O2): sent by itself, without a tap, when any one holds
#[test]
fn auto_send_rules() {
    for src in ["unknown", "floor", "build"] {
        assert!(auto_send(&t(src, "ok", "off"), PHONE_MS), "source {src}");
    }
    for rtc in ["invalid", "failed", "probe-failed"] {
        assert!(auto_send(&t("rtc", rtc, "off"), PHONE_MS), "rtc {rtc}");
    }
    assert!(auto_send(&t("rtc", "ok", "on"), PHONE_MS), "ntp on: the phone set turns NTP off (O3)");
    assert!(auto_send(&t("rtc", "ok", "off"), PHONE_MS + 121_000), "|delta| > 120 s");
    assert!(auto_send(&t("app", "ok", "off"), PHONE_MS - 121_000), "|delta| > 120 s, phone behind");
    // nothing to fix
    assert!(!auto_send(&t("rtc", "ok", "off"), PHONE_MS + 119_000));
    assert!(!auto_send(&t("app", "ok", "off"), PHONE_MS));
    assert!(!auto_send(&t("app", "none", "off"), PHONE_MS), "no RTC soldered, time already from the phone");
}

// X6: a compromised provd that holds op/nonce must not age the time: > 2 s round trip -> discard and ask again
#[test]
fn the_nonce_round_trip_is_bounded() {
    assert!(rtt_ok(0));
    assert!(rtt_ok(2_000));
    assert!(!rtt_ok(2_001));
}

#[test]
fn node_page_lines() {
    let l = time_lines(&t("rtc", "ok", "on"), PHONE_MS).join("\n");
    assert!(l.contains("NTP"), "ntp on says so: {l}");
    let l = time_lines(&t("rtc", "invalid", "off"), PHONE_MS).join("\n");
    assert!(l.contains("電池"), "invalid RTC points at the battery: {l}");
    let l = time_lines(&t("rtc", "ok", "off"), PHONE_MS + 2 * 86_400_000).join("\n");
    assert!(l.contains("憑證"), "> 1 day: the OTS / TAK certificate line: {l}");
    assert!(time_lines(&t("app", "ok", "off"), PHONE_MS).is_empty(), "nothing to say");
}

#[test]
fn the_status_page_part() {
    let (auto, lines) = view(&k14("build", "invalid", NODE, Some("on")), PHONE_MS);
    assert!(auto && !lines.is_empty());
    let old = Value::Map(vec![(Value::Uint(1), Value::Uint(2))]);
    assert_eq!(view(&old, PHONE_MS), (false, vec![]), "an older node: nothing sent, nothing said");
}

// Found on 47ee 2026-12-11 (T5): the App showed 「已用手機時間校正（調整  秒）」 — the delta sat inside the
// \u{1E}..\u{1F} technical-detail markers (lib/say.dart techOpen), so the main line lost its number.
fn reply(delta: Value) -> String {
    use batman_proto::envelope::Outcome;
    super::clock::reply_text(&Outcome::Ok(Value::Map(vec![
        (Value::Uint(1), Value::Bool(true)),
        (Value::Uint(2), Value::Text("app".into())),
        (Value::Uint(3), delta),
        (Value::Uint(4), Value::Text("ok".into())),
        (Value::Uint(5), Value::Bool(true)),
        (Value::Uint(6), Value::Bool(true)),
        (Value::Uint(7), Value::Text("persisted".into())),
    ])))
}

#[test]
fn the_applied_line_shows_its_seconds_outside_the_technical_detail() {
    for (delta, want) in [(Value::Uint(0), "調整 0 秒"), (Value::Uint(31_400), "調整 31 秒"), (Value::Nint(4_999), "調整 -5 秒")] {
        let s = reply(delta);
        assert!(s.contains(want), "{s:?} should contain {want:?}");
        assert!(!s.contains('\u{1E}') && !s.contains('\u{1F}'), "{s:?}: the seconds are for the user, not technical detail");
    }
}

// Found on 47ee 2026-12-11 (T6, trial slot): reply_text read the codes by hand and had them crossed — 3 (E_FORBIDDEN)
// said "busy", 12 (E_RATE) said "no permission", and 7 (E_BUSY, what the helper answers in a trial slot and what
// #255's apply window answers) fell to the generic line. The protocol table is batman_proto::flow (219 §5.2).
fn refused(code: u64) -> String {
    use batman_proto::envelope::Outcome;
    super::clock::reply_text(&Outcome::Err { code, detail: Value::Null })
}

#[test]
fn a_refused_time_set_names_the_protocol_reason() {
    use batman_proto::flow::{E_BUSY, E_FORBIDDEN, E_RATE, E_REJECTED};
    for (code, want) in [(E_FORBIDDEN, "沒有權限"), (E_BUSY, "忙碌"), (E_REJECTED, "不接受變更"), (E_RATE, "太頻繁")] {
        let s = refused(code);
        assert!(s.contains(want), "code {code}: {s:?} should say {want:?}");
    }
    assert!(!refused(E_FORBIDDEN).contains("忙碌"), "E_FORBIDDEN is not busy");
}

// #255 (moved from #174): E_BUSY is what the node answers while it applies a change in place. Its line carries its
// own mark, which the App reads to send the time again later without showing a sentence; no other refusal has it.
#[test]
fn a_busy_time_set_is_marked_for_the_silent_resend() {
    use batman_proto::flow::{E_BUSY, E_FORBIDDEN, E_RATE, E_REJECTED};
    assert!(refused(E_BUSY).starts_with(super::clock::TIME_BUSY), "{:?}", refused(E_BUSY));
    for code in [E_FORBIDDEN, E_RATE, E_REJECTED, 99] {
        assert!(refused(code).starts_with("[REQ_FAIL] "), "code {code}: {:?}", refused(code));
    }
}

// Found on 6c89 (wsl.10, no time/set) 2026-12-11 (T9 / T14 "time/set gone -> the App says unsupported"): the manual
// 「校正時間」 is always on the page, and an older provd answers an unknown type with E_UNKNOWN_TYPE 2 (session.go:646);
// a node that knows the type but not the op answers E_UNSUPPORTED 6. Both must read "not supported", not "refused".
#[test]
fn an_older_node_says_time_set_is_not_supported() {
    use batman_proto::flow::{E_UNKNOWN_TYPE, E_UNSUPPORTED};
    for code in [E_UNKNOWN_TYPE, E_UNSUPPORTED] {
        let s = refused(code);
        assert!(s.contains("不支援"), "code {code}: {s:?}");
    }
}
