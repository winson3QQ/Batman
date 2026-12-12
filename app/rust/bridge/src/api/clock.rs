//! #174 the App side of time/set (docs/design/174-rtc-boot-design-v5.md D6, D8): what status key 14 says about the
//! node's clock, when the App sends the phone's time by itself (O2: always automatic, no tap), the round-trip guard on
//! op/nonce, and the lines the node page shows. Pure functions: the flow that sends lives in owner.rs.
use batman_proto::cbor::Value;

/// status key 14 (D6)
#[derive(Debug, Clone, PartialEq)]
#[flutter_rust_bridge::frb(ignore)]
pub struct NodeTime {
    /// unknown | rtc | floor | build | app
    pub source: String,
    /// ok | invalid | probe-failed | none | failed | unknown
    pub rtc: String,
    pub node_unix_s: u64,
    /// seconds since the App set the time (absent: not this boot)
    pub age_s: Option<u64>,
    /// "on" | "off" (absent: the node did not say)
    pub ntp: Option<String>,
}

/// |phone - node| above this -> send (漂移實測約 1.3 ppm = 每年約 41 s; 留餘裕)
pub const AUTO_SEND_DELTA_MS: i64 = 120_000;
/// op/nonce round trip above this -> discard and ask again (a held request must not age the time; X6)
pub const MAX_NONCE_RTT_MS: u64 = 2_000;
/// how many times the App asks again before it gives up until the next login
pub const NONCE_RETRIES: u32 = 2;
/// |delta| above this -> the OTS / TAK certificate line
const CERT_WARN_MS: i64 = 86_400_000;

fn get<'a>(m: &'a [(Value, Value)], k: u64) -> Option<&'a Value> {
    m.iter().find(|(kk, _)| matches!(kk, Value::Uint(x) if *x == k)).map(|(_, v)| v)
}

fn text(v: Option<&Value>) -> Option<String> {
    match v {
        Some(Value::Text(s)) => Some(s.clone()),
        _ => None,
    }
}

fn uint(v: Option<&Value>) -> Option<u64> {
    match v {
        Some(Value::Uint(n)) => Some(*n),
        _ => None,
    }
}

/// Key 14 of a status answer; None for a node without it (an older image: the App does not send).
/// A malformed field reads as "unknown" — never a crash, and an unknown source is sent to.
#[flutter_rust_bridge::frb(ignore)]
pub fn node_time(status: &Value) -> Option<NodeTime> {
    let Value::Map(top) = status else { return None };
    let Value::Map(m) = get(top, 14)? else {
        return Some(NodeTime { source: "unknown".into(), rtc: "unknown".into(), node_unix_s: 0, age_s: None, ntp: None });
    };
    let ntp = text(get(m, 5)).filter(|s| s == "on" || s == "off");
    Some(NodeTime {
        source: text(get(m, 1)).unwrap_or_else(|| "unknown".into()),
        rtc: text(get(m, 2)).unwrap_or_else(|| "unknown".into()),
        node_unix_s: uint(get(m, 3)).unwrap_or(0),
        age_s: uint(get(m, 4)),
        ntp,
    })
}

fn delta_ms(t: &NodeTime, phone_unix_ms: i64) -> i64 {
    phone_unix_ms - (t.node_unix_s as i64) * 1000
}

/// D8 (O2): send the phone's time without asking when any one holds — the node does not know its time, its RTC is
/// not usable, NTP is still on (the first phone set turns it off, O3), or the two differ by more than 120 s.
#[flutter_rust_bridge::frb(ignore)]
pub fn auto_send(t: &NodeTime, phone_unix_ms: i64) -> bool {
    matches!(t.source.as_str(), "unknown" | "floor" | "build")
        || matches!(t.rtc.as_str(), "invalid" | "failed" | "probe-failed" | "unknown")
        || t.ntp.as_deref() == Some("on")
        || delta_ms(t, phone_unix_ms).abs() > AUTO_SEND_DELTA_MS
}

/// The op/nonce round trip is short enough to stamp the time before it (X6).
#[flutter_rust_bridge::frb(ignore)]
pub fn rtt_ok(rtt_ms: u64) -> bool {
    rtt_ms <= MAX_NONCE_RTT_MS
}

/// The node page's time lines (empty: nothing to say).
#[flutter_rust_bridge::frb(ignore)]
pub fn time_lines(t: &NodeTime, phone_unix_ms: i64) -> Vec<String> {
    let mut out = Vec::new();
    if t.ntp.as_deref() == Some("on") {
        out.push("節點目前用出廠的 NTP 對時（未驗證）；用手機校正後改以手機時間為準".to_string());
    }
    match t.rtc.as_str() {
        "invalid" => out.push("節點的時鐘停過（時鐘電池可能沒電），已改用手機時間".to_string()),
        "probe-failed" => out.push("讀不到節點的時鐘（時鐘電池可能沒裝）".to_string()),
        "failed" => out.push("節點的時鐘寫入失敗，下次連線會再試".to_string()),
        _ => {}
    }
    if delta_ms(t, phone_unix_ms).abs() > CERT_WARN_MS {
        out.push("節點時間變動超過一天：OTS／TAK 憑證可能要重新產生".to_string());
    }
    out
}

/// The mark on the line for E_BUSY (#255: the node is applying a change). The App reads it to send the time again
/// later and shows no sentence meanwhile (`lib/src/flows/time_set.dart` `timeBusyMark`).
#[flutter_rust_bridge::frb(ignore)]
pub const TIME_BUSY: &str = "[TIME_BUSY]";

/// The line the App shows for a time/set answer (D5 reply {1 applied, 2 source, 3 delta_ms, 4 rtc, 5 floor_saved,
/// 6 logged, 7 ntp}). A field the node did not send reads as not done.
#[flutter_rust_bridge::frb(ignore)]
pub fn reply_text(o: &batman_proto::envelope::Outcome) -> String {
    use batman_proto::envelope::Outcome;
    let b = match o {
        Outcome::Ok(b) => b,
        Outcome::Err { code, .. } => {
            // the protocol table (219 §5.2), never literals: 47ee T6 found 3 / 12 crossed and 7 unnamed
            use batman_proto::flow::{E_BUSY, E_FORBIDDEN, E_RATE, E_REJECTED, E_UNKNOWN_TYPE, E_UNSUPPORTED};
            let why = match *code {
                // an older node (before #174): its provd does not know time/set (6c89 wsl.10: E_UNKNOWN_TYPE)
                E_UNKNOWN_TYPE | E_UNSUPPORTED => "這台節點的軟體還不支援校正時間，請先更新節點",
                E_FORBIDDEN => "沒有權限：只有擁有者可以校正時間",
                E_BUSY => "節點忙碌中（正在更新或處理別的變更），請稍後再試",
                E_REJECTED => "節點現在不接受變更（狀態不明）",
                E_RATE => "太頻繁了，請稍等再試",
                _ => "節點拒絕了",
            };
            let mark = if *code == E_BUSY { TIME_BUSY } else { "[REQ_FAIL]" };
            return format!("{mark} 校正時間沒有成功：{why}\u{1E}code {code}\u{1F}");
        }
    };
    let Value::Map(m) = b else { return "[REQ_FAIL] 校正時間沒有成功：節點的回應不完整".into() };
    let applied = matches!(get(m, 1), Some(Value::Bool(true)));
    if !applied {
        return "[TIME] 節點時間和手機已經一致，不需要校正".into();
    }
    let delta_s = match get(m, 3) {
        Some(Value::Nint(n)) => -(((*n as f64) + 1.0) / 1000.0).round() as i64, // CBOR major type 1: -1 - n
        Some(Value::Uint(d)) => (*d as f64 / 1000.0).round() as i64,
        _ => 0,
    };
    // the seconds are for the user: never inside the \u{1E}..\u{1F} technical-detail markers (47ee T5, 2026-12-11)
    let mut out = format!("[TIME] 已用手機時間校正（調整 {delta_s} 秒）");
    match text(get(m, 4)).as_deref() {
        Some("failed") => out.push_str("；節點的時鐘寫入失敗，下次連線會再試"),
        Some("none") | Some("probe-failed") => out.push_str("；節點沒有可用的時鐘，重開機後會再請手機校正"),
        _ => {}
    }
    if !matches!(get(m, 6), Some(Value::Bool(true))) {
        out.push_str("；這次沒有寫進節點紀錄");
    }
    if text(get(m, 7)).as_deref() == Some("failed") {
        out.push_str("；節點的 NTP 沒有關掉，下次連線會再試");
    }
    out
}

/// The status page's time part: (send now by itself, the lines). A node without key 14: (false, []).
#[flutter_rust_bridge::frb(ignore)]
pub fn view(status: &Value, phone_unix_ms: i64) -> (bool, Vec<String>) {
    match node_time(status) {
        Some(t) => (auto_send(&t, phone_unix_ms), time_lines(&t, phone_unix_ms)),
        None => (false, vec![]),
    }
}
