//! What each reply means for the next step (docs/design/254-app-s1.md §5.1, §5.2, §5.4). Pure functions over a parsed
//! response (`envelope::Outcome`) or an info body; the state machine that acts on them keeps the counters and timers.
//! No reply ever means "delete the claim-pending record" (§5.1): only a node record or the user does that.

use crate::cbor::Value;
use crate::envelope::Outcome;

// protocol codes, S/provd/session.go:39-50 (helper codes are mapped onto these, session.go:564-580)
/// a type this provd does not know (session.go route: an older node asked for a newer verb, e.g. #174 time/set)
pub const E_UNKNOWN_TYPE: u64 = 2;
pub const E_FORBIDDEN: u64 = 3;
pub const E_BAD_OBJECT: u64 = 4;
pub const E_UNSUPPORTED: u64 = 6;
/// ops channel busy (session.go:45, 627), a helper time-out, or claim.replay refused on an A/B trial slot (node.go:251-253)
pub const E_BUSY: u64 = 7;
pub const E_CLAIM_FAILED: u64 = 9;
/// storage (session.go:47; passed through by mapHelper)
pub const E_STORAGE: u64 = 10;
pub const E_REJECTED: u64 = 11;
pub const E_RATE: u64 = 12;
pub const E_LOCK_INCOMPLETE: u64 = 13;
/// error-detail reason 10 with capability "claim": a legacy node without an SSH key
pub const REASON_LEGACY_NO_KEY: u64 = 10;

/// claim/finish and claim/replay success body {1: owner_tag_key, 2: adv_owner_key, 3: root_password} (cddl:178-183).
/// Secret: Debug shows no key or password (254-app-replay review B-m4); zeroed on drop.
#[derive(PartialEq, Eq)]
pub struct Creds {
    pub owner_tag_key: [u8; 32],
    pub adv_owner_key: [u8; 32],
    pub root_password: String,
}

impl std::fmt::Debug for Creds {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Creds { .. }")
    }
}

impl Drop for Creds {
    fn drop(&mut self) {
        self.owner_tag_key.fill(0);
        self.adv_owner_key.fill(0);
        // SAFETY: zero bytes are valid UTF-8; the length does not change
        unsafe { self.root_password.as_bytes_mut() }.fill(0);
    }
}

fn creds(body: &Value) -> Option<Creds> {
    Some(Creds {
        owner_tag_key: body.get(1)?.as_bytes()?.try_into().ok()?,
        adv_owner_key: body.get(2)?.as_bytes()?.try_into().ok()?,
        root_password: body.get(3)?.as_text().filter(|p| !p.is_empty())?.to_string(),
    })
}

#[derive(Debug, PartialEq, Eq)]
pub enum ClaimFinish {
    /// write the node record (with K), then delete the pending
    Claimed(Creds),
    /// committed without credentials (13, or a success whose body is unusable): keep the pending, no join -> §5.2 replay
    Committed,
    /// 6 {claim, 10}: a legacy node without an SSH key
    LegacyNoSshKey,
    /// 3: no / expired claim/begin, nothing committed -> claim/begin again with the same pending
    BeginAgain,
    /// 4: malformed request = an app bug -> stop, keep the pending
    AppBug,
    /// 9: K wrong, someone else first, or OUR earlier finish committed and provd's cached state is stale ->
    /// try psk_replay first (254-app-replay §2 T1: wait 15 s, then up to 3 rounds 15 s apart), never a verdict
    TryReplay,
    /// 7, any other code, or no reply -> keep the pending -> §5.2
    Unknown,
    /// 11 (#255 owner reset §5, state R1): the node committed a reset and waits for its reboot; nothing was
    /// committed for this claim -> as Unknown for everything except the words (keep the pending)
    NotReady,
    /// 11 with reason 29 (219-protocol.cddl; #255, a board without a HaLow module, 2026-12-14): the node has no mesh
    /// interface on a HaLow radio; nothing was committed and waiting will not help -> as NotReady except the words
    NoHalow,
}

/// reason 29 (219-protocol.cddl): claim refused — no mesh interface on a HaLow radio
pub const REASON_NO_HALOW: u64 = 29;

pub fn claim_finish(o: &Outcome) -> ClaimFinish {
    match o {
        Outcome::Ok(b) => creds(b).map_or(ClaimFinish::Committed, ClaimFinish::Claimed),
        Outcome::Err { code: E_LOCK_INCOMPLETE, .. } => ClaimFinish::Committed,
        Outcome::Err { code: E_UNSUPPORTED, detail }
            if detail.get(1).and_then(Value::as_text) == Some("claim")
                && detail.get(2).and_then(Value::as_uint) == Some(REASON_LEGACY_NO_KEY) =>
        {
            ClaimFinish::LegacyNoSshKey
        }
        Outcome::Err { code: E_FORBIDDEN, .. } => ClaimFinish::BeginAgain,
        Outcome::Err { code: E_BAD_OBJECT, .. } => ClaimFinish::AppBug,
        Outcome::Err { code: E_CLAIM_FAILED, .. } => ClaimFinish::TryReplay,
        Outcome::Err { code: E_REJECTED, detail } if detail.get(2).and_then(Value::as_uint) == Some(REASON_NO_HALOW) => {
            ClaimFinish::NoHalow
        }
        Outcome::Err { code: E_REJECTED, .. } => ClaimFinish::NotReady,
        Outcome::Err { .. } => ClaimFinish::Unknown,
    }
}

#[derive(Debug, PartialEq, Eq)]
pub enum ClaimReplay {
    /// write the node record, overwriting root_password (every replay rotates it), then delete the pending
    Recovered(Creds),
    /// 13: this session already became owner and an owner may not replay -> disconnect, new connection, replay again;
    /// not counted against the node's failures (node.go:661-665; the password may or may not have changed); the app's
    /// own cap: 5 in a row (254-app-replay §4)
    Reconnect,
    /// 12: the node's hourly failure cap
    RateLimited,
    /// 3 (the helper's refusal passed through, session.go:586-600; the third on one connection closes it) or 4:
    /// refused -> stop at the first one (254-app-replay §4: at most one counted failure per 「認領」, no app counter)
    Refused,
    /// 7 (ops busy, a helper time-out = maybe committed, an A/B trial slot) or 10: try this node again next round
    /// (254-app-replay §4)
    Busy,
    /// a success without usable credentials, any other code (6, 11, ...): keep the pending, stop
    Unknown,
}

pub fn claim_replay(o: &Outcome) -> ClaimReplay {
    match o {
        Outcome::Ok(b) => creds(b).map_or(ClaimReplay::Unknown, ClaimReplay::Recovered),
        Outcome::Err { code: E_LOCK_INCOMPLETE, .. } => ClaimReplay::Reconnect,
        Outcome::Err { code: E_RATE, .. } => ClaimReplay::RateLimited,
        Outcome::Err { code: E_BUSY | E_STORAGE, .. } => ClaimReplay::Busy,
        Outcome::Err { code: E_FORBIDDEN | E_BAD_OBJECT, .. } => ClaimReplay::Refused,
        Outcome::Err { .. } => ClaimReplay::Unknown,
    }
}

#[derive(Debug, PartialEq, Eq)]
pub enum JoinReply {
    Applied,
    /// 4: malformed = an app bug; the next attempt uses a new net_id
    Rejected,
    /// 3: nonce / signature -> a new op/nonce, the same net_id once more
    NewNonce,
    /// 11, any other code, a lost reply -> reconnect (auth/owner) and read info, then `join_state`
    ReadInfo,
}

pub fn network_join(o: &Outcome) -> JoinReply {
    match o {
        Outcome::Ok(_) => JoinReply::Applied,
        Outcome::Err { code: E_BAD_OBJECT, .. } => JoinReply::Rejected,
        Outcome::Err { code: E_FORBIDDEN, .. } => JoinReply::NewNonce,
        Outcome::Err { .. } => JoinReply::ReadInfo,
    }
}

#[derive(Debug, PartialEq, Eq)]
pub enum JoinState {
    /// 10 == our net_id; `save_pending` when 11 == true ("saved at the node's next boot")
    Applied { save_pending: bool },
    /// 10 absent, 11 == true: in progress -> poll (≤ 960 s)
    InProgress,
    /// 10 absent, 11 == false: not applied or rolled back -> the same net_id may be sent again
    NotApplied,
    /// 10 present and not ours: the node is in another network -> stop and warn
    OtherNetwork,
    /// 9 / 10 / 11 all absent (info.net hit E_RATE), or malformed -> poll (≤ 960 s)
    Unknown,
}

/// §5.4's table over an info body read in an owner / member session.
pub fn join_state(info: &Value, our_net_id: &[u8; 16]) -> JoinState {
    let unfinished = match info.get(11) {
        None => None,
        Some(Value::Bool(b)) => Some(*b),
        Some(_) => return JoinState::Unknown,
    };
    match info.get(10) {
        Some(v) => match v.as_bytes() {
            Some(id) if id == our_net_id => JoinState::Applied { save_pending: unfinished == Some(true) },
            Some(id) if id.len() == 16 => JoinState::OtherNetwork,
            _ => JoinState::Unknown,
        },
        None => match unfinished {
            Some(true) => JoinState::InProgress,
            Some(false) => JoinState::NotApplied,
            None => JoinState::Unknown,
        },
    }
}

/// The outcome of 「離開網路」 (docs/design/254-app-leave.md v4.1 §3).
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Leave {
    /// network/leave answered 0
    Left,
    /// sent; info: key 10 absent, key 11 false
    AlreadyOut,
    /// not sent (op/nonce refused / the signature failed); `out`: info said key 10 absent, key 11 false
    NotSentBusy { out: bool },
    NotSentAuth { out: bool },
    /// `code` None = the phone's signature failed
    NotSent { code: Option<u64>, out: bool },
    /// sent, 7: key 10 present, key 11 false (the leave may still be running)
    BusyMember,
    /// sent, 7: key 11 true
    BusyChanging,
    /// sent, 11: key 11 true (forget / Finish failed)
    Unfinished,
    /// sent, any other code: key 11 true
    Changing,
    /// sent, 11 / 3 / other: key 10 present, key 11 false
    NotLeft,
    NotLeftAuth,
    NotLeftOther(u64),
    /// info unreadable / key 11 missing / key 10 malformed
    Unknown,
}

/// §3: what a leave that did not answer 0 means. `sent`: network/leave was written (else op/nonce or the signature
/// failed); `code`: the error code (None = signature failure); `info`: the info answer read afterwards (None =
/// unreadable). Only the fresh keys 10 / 11 count (key 7 is provd's 4 s cache).
pub fn leave_outcome(sent: bool, code: Option<u64>, info: Option<&Value>) -> Leave {
    let k11 = match info.and_then(|i| i.get(11)) {
        Some(Value::Bool(b)) => Some(*b),
        _ => None,
    };
    let k10 = match info.and_then(|i| i.get(10)) {
        None => Some(false),
        Some(v) => v.as_bytes().filter(|b| b.len() == 16).map(|_| true),
    };
    if !sent {
        let out = info.is_some() && k10 == Some(false) && k11 == Some(false);
        return match code {
            Some(7) => Leave::NotSentBusy { out },
            Some(3) => Leave::NotSentAuth { out },
            c => Leave::NotSent { code: c, out },
        };
    }
    let (Some(k10), Some(k11), Some(code)) = (k10, k11, code) else { return Leave::Unknown };
    match (k10, k11, code) {
        (false, false, _) => Leave::AlreadyOut,
        (true, false, 7) => Leave::BusyMember,
        (_, true, 7) => Leave::BusyChanging,
        (_, true, 11) => Leave::Unfinished,
        (_, true, _) => Leave::Changing,
        (true, false, 11) => Leave::NotLeft,
        (true, false, 3) => Leave::NotLeftAuth,
        (true, false, c) => Leave::NotLeftOther(c),
    }
}

const STILL_OUT: &str = "（這台目前不在隊伍網路裡）";

impl Leave {
    /// The answer line (an ASCII log marker first, as every owner answer).
    pub fn text(&self) -> String {
        let tail = |out: bool| if out { STILL_OUT } else { "" };
        match self {
            Leave::Left => "[LEFT] 已離開隊伍網路".into(),
            Leave::AlreadyOut => "[LEFT] 這台已經不在隊伍網路裡".into(),
            Leave::NotSentBusy { out } => format!("[REQ_FAIL] 節點正在處理別的請求（可能正在加入網路或更新）— 沒有送出；等它結束、按「重新整理」看狀態頁後再決定{}", tail(*out)),
            Leave::NotSentAuth { out } => format!("[REQ_FAIL] 沒有送出（這支手機的權限或連線有問題）— 請重新連線；仍然如此請找維修人員{}\u{1E}代碼 3\u{1F}", tail(*out)),
            Leave::NotSent { code: Some(c), out } => format!("[REQ_FAIL] 沒有送出 — 請再按一次；仍然如此請找維修人員{}\u{1E}代碼 {c}\u{1F}", tail(*out)),
            Leave::NotSent { code: None, out } => format!("[REQ_FAIL] 沒有送出（手機簽章失敗）— 請再按一次；仍然如此請找維修人員{}", tail(*out)),
            Leave::BusyMember => "[REQ_FAIL] 節點正在忙，現在還在隊伍網路裡 — 稍後按「重新整理」看狀態；仍在網路裡再按一次「離開網路」".into(),
            Leave::BusyChanging => "[REQ_FAIL] 節點正在處理網路變更 — 稍後按「重新整理」看狀態頁；不要在處理中重新開機".into(),
            Leave::Unfinished => "[REQ_FAIL] 節點上還有沒完成的網路變更（加入中也會這樣）— 等一下再按一次「離開網路」，或重新開機一次；仍然如此請找維修人員。完成之前這台可能還在隊伍網路上".into(),
            Leave::Changing => "[REQ_FAIL] 節點上還有沒完成的網路變更（加入中也會這樣）— 稍後按「重新整理」看狀態頁，仍然如此再按一次「離開網路」；超過 10 分鐘仍如此，重新開機一次；仍然如此請找維修人員".into(),
            Leave::NotLeft => "[REQ_FAIL] 沒有離開網路（節點仍在隊伍網路裡）— 請再按一次，或重新開機一次；仍然如此請找維修人員\u{1E}代碼 11\u{1F}".into(),
            Leave::NotLeftAuth => "[REQ_FAIL] 沒有離開網路（節點仍在隊伍網路裡）— 請再按一次（會重新取得授權）\u{1E}代碼 3\u{1F}".into(),
            Leave::NotLeftOther(c) => format!("[REQ_FAIL] 沒有離開網路（節點仍在隊伍網路裡）— 請再按一次；仍然如此請找維修人員\u{1E}代碼 {c}\u{1F}"),
            Leave::Unknown => "[REQ_FAIL] 結果不明 — 請重新連線後看狀態頁".into(),
        }
    }
}

/// §2: the confirm dialog (title, body). `k10_known`: the page's last info had key 10; `admin_applied`: this phone has
/// net/<k10> in APPLIED; `member_entry`: mnet/<k10> with key 7.
pub fn leave_confirm(last4: &str, k10_known: bool, admin_applied: bool, member_entry: bool) -> (String, String) {
    let rejoin = match (k10_known, admin_applied, member_entry) {
        (false, _, _) => "讀不到這台目前的網路，無法確認這支手機能不能再加入。",
        (true, true, _) => "之後可以按「加入網路」再加入。",
        (true, false, true) => "之後可以按「加入網路」再加入。",
        (true, false, false) => "這支手機沒有這個隊伍網路可用的紀錄：離開後要再加入，需要向隊長要新的邀請。",
    };
    (
        format!("要讓節點 …{last4} 離開隊伍網路嗎？"),
        format!("離開後這台的 HaLow 無線電會關閉，直到再加入網路。其他節點仍留在網路裡；如果有節點靠這台轉送，它們可能會斷線。離開不會把這台從隊長的隊員名單移除，也不會撤銷任何東西；要把節點交給別人是轉賣（另案 #255）。手機裡的網路紀錄不會改變。{rejoin}"),
    )
}

/// "Connected" after a join (254-app-join2 v7.2 §3.3-7), from ONE `status` answer of the owner session.
#[derive(Debug, PartialEq, Eq)]
pub enum LinkState {
    /// key 15 fresh, sampled after the join reply, and the status page's rows 3 / 4: the node's own JOINED (key 5
    /// absent) with plinks > 0
    Connected { plinks: u64 },
    /// the status is usable but shows no other member yet (any other row, or sampled before the join)
    NotYet,
    /// stale, key 15 / age_s missing, or the status page's rows 1-2: the link state is unknown
    Unknown,
}

fn text_key<'a>(m: &'a Value, k: &str) -> Option<&'a Value> {
    match m {
        Value::Map(e) => e.iter().find(|(key, _)| matches!(key, Value::Text(t) if t == k)).map(|(_, v)| v),
        _ => None,
    }
}

/// `secs_since_join`: seconds from the network/join reply to this status request. The halow-status cache behind the
/// answer must be younger than the join (key 15 age_s); then the verdict is the status page's (statuspage §3): rows
/// 1-2 unknown, rows 3-4 connected, any other row not yet. key 3 is not read (all hardifs, stale entries included).
pub fn link_state(status: &Value, secs_since_join: u64) -> LinkState {
    let Some(f) = status.get(15) else { return LinkState::Unknown };
    if text_key(f, "stale") == Some(&Value::Bool(true)) {
        return LinkState::Unknown;
    }
    let Some(age) = text_key(f, "age_s").and_then(Value::as_uint) else { return LinkState::Unknown };
    if age >= secs_since_join {
        return LinkState::NotYet;
    }
    use crate::statuspage::{self as sp, Row};
    match sp::link_verdict(sp::Answer::Body(status)).row {
        Row::Unsupported | Row::Unknown | Row::Refused => LinkState::Unknown,
        Row::Linked | Row::LinkedWeak => {
            let plinks = text_key(f, "join").and_then(|j| text_key(j, "plinks")).and_then(Value::as_uint).unwrap_or(0);
            LinkState::Connected { plinks }
        }
        _ => LinkState::NotYet,
    }
}

/// How long the node says it is away after an owner-op that reboots it, when the answer does not say (key 6 missing
/// or unreadable): `node/sl3.go` expected_down_s.
pub const RESET_DOWN_DEFAULT_S: u64 = 150;
/// The search after an answer whose outcome is unknown (E_BUSY, E_REJECTED, an unknown code).
pub const RESET_PROBE_SHORT_S: u64 = 30;
/// The longest search an answer may ask for: key 6 comes from the node, and a wrong value must not keep the phone
/// searching for hours.
pub const RESET_DOWN_MAX_S: u64 = 600;

/// How long the node will be away, from the answer of any verb that reboots it: key 6 `expected_down_s`, bounded the
/// same way for every such verb (`node/sl3verbs.go` openReply answers {5: reboot_in_s, 6: expected_down_s}). The
/// claim is one of them — SL-3 S3 made the node answer with these two fields for the human interface, and until
/// 2026-12-06 the app dropped them after a claim and fell back to 「正在找節點…」, which reads like a node that
/// dropped off (owner, same day: a page that said it succeeded must not hand the user back to a searching state).
pub fn down_window_s(body: &Value) -> u64 {
    body.get(6)
        .and_then(Value::as_uint)
        .unwrap_or(RESET_DOWN_DEFAULT_S)
        .clamp(RESET_PROBE_SHORT_S, RESET_DOWN_MAX_S)
}

/// #255 radio owner design v3 §10b: an answer that announces a reboot (key 5 `reboot_in_s`, a number) — seconds until
/// the node is expected back: key 5 + key 6, each bounded (`RESET_DOWN_MAX_S`), so a wrong or hostile value cannot
/// keep the pages counting (and the node's reset closed) for hours. None: the answer announces no reboot.
pub fn reboot_away_s(body: &Value) -> Option<u64> {
    let in_s = body.get(5).and_then(Value::as_uint)?;
    Some(down_window_s(body).saturating_add(in_s.min(RESET_DOWN_MAX_S)))
}

/// The longest an in-place apply is waited for: key 8 comes from the node (333 / 350 s today, plus key 6).
pub const APPLY_MAX_S: u64 = 900;

/// What the node does after it accepted a change (#255 radio owner design v3 §3, §10b).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Applied {
    /// it reboots to apply it; `down_s` as `down_window_s`
    Reboot { down_s: u64 },
    /// it applies it now, no reboot; after `max_s` seconds with no result the node is stuck (S5′: power-cycle it)
    InPlace { max_s: u64 },
}

/// Key 5 `reboot_in_s` is the only field that announces a reboot. A node that applies the change in place answers
/// {4 op, 6 expected_down_s, 8 apply_max_s} without key 5 (`rwrite.Reply.ApplyMax`, `node/sl3verbs.go`): its key 6 is
/// the window of the fallback reboot, and key 8 + key 6 is how long a result can take. Everything else — key 5
/// present, key 8 missing or unreadable, an older node — reads as a reboot, which is what the app did before.
pub fn applied(body: &Value) -> Applied {
    match (body.get(5), body.get(8).and_then(Value::as_uint)) {
        (None, Some(a)) => Applied::InPlace { max_s: a.saturating_add(down_window_s_raw(body)).clamp(RESET_PROBE_SHORT_S, APPLY_MAX_S) },
        _ => Applied::Reboot { down_s: down_window_s(body) },
    }
}

fn down_window_s_raw(body: &Value) -> u64 {
    body.get(6).and_then(Value::as_uint).unwrap_or(RESET_DOWN_DEFAULT_S).min(RESET_DOWN_MAX_S)
}

/// Where a change the node accepted stands, from status key 10 `last_op` {1 result, 2 kind, 3 gen, 4 signer}
/// (`node/sl3net.go` sl3Status). A change applied in place leaves `pending` within the boot that committed it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OpState {
    /// no last_op, or a result this app does not know: not a result
    Unknown,
    Pending,
    Ok,
    /// applied; no other member in reach (not a failure)
    Isolated,
    /// the node reported a failure after it applied the change at a reboot
    Failed,
    /// `failed(reboot)`: the apply failed and the reboot did too (S5′) — the node needs a power cycle
    Stuck,
}

impl OpState {
    pub fn name(self) -> &'static str {
        match self {
            OpState::Unknown => "",
            OpState::Pending => "pending",
            OpState::Ok => "ok",
            OpState::Isolated => "isolated",
            OpState::Failed => "failed",
            OpState::Stuck => "stuck",
        }
    }
}

pub fn op_state(status: &Value) -> OpState {
    match status.get(10).and_then(|l| l.get(1)).and_then(Value::as_text) {
        Some("pending") => OpState::Pending,
        // ok(silent): applied while the node keeps radio silence (cmd/batman-provhelper/sl3.go:81-84)
        Some("ok" | "ok(silent)") => OpState::Ok,
        Some("isolated") => OpState::Isolated,
        Some("failed(reboot)") => OpState::Stuck,
        Some(r) if r.starts_with("failed(") => OpState::Failed,
        _ => OpState::Unknown,
    }
}

/// The outcome of 「恢復出廠設定」 — the owner-op `reset` (docs/design/255-owner-reset.md §3.6, §11). An OK is NOT
/// proof that the node forgot its owner: the phone's record goes only when the node itself is found unclaimed and
/// proves it is the same node (`needs_probe`). The refusals that leave the record alone can only come before the
/// node's commit; E_BUSY / E_REJECTED / an unknown code may come after it (provd answers E_BUSY by itself when the
/// helper's connection ends), so those search first.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Reset {
    /// answered 0; `down_s`: how long to look for the node (key 6, bounded; 150 when missing)
    Accepted { down_s: u64 },
    /// the request was written and no answer came (the link ended, a time-out)
    NoReply,
    /// E_FORBIDDEN: not this node's owner, or the node is in a network
    Forbidden,
    /// E_STORAGE
    Storage,
    /// E_UNSUPPORTED: an image without the owner reset
    Unsupported,
    /// E_BUSY: outcome unknown until the search ends
    Busy,
    /// E_REJECTED: outcome unknown until the search ends
    Rejected,
    /// any other code: outcome unknown until the search ends
    Other(u64),
    /// not written: op/nonce was refused (`code`) or the phone's signature failed (None). Nothing happened.
    NotSent { code: Option<u64> },
}

/// `sent`: the `reset` request was written (else op/nonce or the signature failed, `code`); `answer`: its response
/// (None = none came).
pub fn reset_outcome(sent: bool, code: Option<u64>, answer: Option<&Outcome>) -> Reset {
    if !sent {
        return Reset::NotSent { code };
    }
    match answer {
        None => Reset::NoReply,
        Some(Outcome::Ok(b)) => {
            Reset::Accepted { down_s: down_window_s(b) }
        }
        Some(Outcome::Err { code, .. }) => match *code {
            E_FORBIDDEN => Reset::Forbidden,
            E_STORAGE => Reset::Storage,
            E_UNSUPPORTED => Reset::Unsupported,
            E_BUSY => Reset::Busy,
            E_REJECTED => Reset::Rejected,
            c => Reset::Other(c),
        },
    }
}

impl Reset {
    /// Seconds to look for the node unclaimed before deciding (None = no search: nothing was committed).
    pub fn needs_probe(&self) -> Option<u64> {
        match self {
            Reset::Accepted { down_s } => Some(*down_s),
            Reset::NoReply => Some(RESET_DOWN_DEFAULT_S),
            Reset::Busy | Reset::Rejected | Reset::Other(_) => Some(RESET_PROBE_SHORT_S),
            Reset::Forbidden | Reset::Storage | Reset::Unsupported | Reset::NotSent { .. } => None,
        }
    }

    /// The line shown when the phone's record stays: at once for the outcomes without a search, and after a search
    /// that did not find the node unclaimed for the others.
    pub fn text(&self) -> String {
        match self {
            Reset::Accepted { .. } => "[RESET_UNSURE] 節點回報已恢復出廠，但還沒確認到，請靠近節點再確認一次".into(),
            Reset::NoReply => "[RESET_UNSURE] 不確定有沒有完成，請靠近節點再確認一次".into(),
            Reset::Forbidden => "[REQ_FAIL] 恢復出廠沒有成功：這支手機不是這台的擁有者，或節點還在網路裡\u{1E}代碼 3\u{1F}".into(),
            Reset::Storage => "[REQ_FAIL] 恢復出廠沒有成功：節點的儲存有問題\u{1E}代碼 10\u{1F}".into(),
            Reset::Unsupported => "[REQ_FAIL] 這台節點的版本還沒有恢復出廠，請先更新\u{1E}代碼 6\u{1F}".into(),
            Reset::Busy => "[REQ_FAIL] 恢復出廠沒有成功：節點正在更新或有變更等重開，稍後再試\u{1E}代碼 7\u{1F}".into(),
            Reset::Rejected => "[REQ_FAIL] 節點現在不能恢復出廠（例如靜默中）\u{1E}代碼 11\u{1F}".into(),
            Reset::Other(c) => format!("[REQ_FAIL] 節點現在不能恢復出廠（例如靜默中）\u{1E}代碼 {c}\u{1F}"),
            Reset::NotSent { code: Some(E_BUSY) } => "[REQ_FAIL] 節點正在處理別的請求 — 沒有送出，稍後再試".into(),
            Reset::NotSent { code: Some(c) } => format!("[REQ_FAIL] 沒有送出 — 請重新連線後再試\u{1E}代碼 {c}\u{1F}"),
            Reset::NotSent { code: None } => "[REQ_FAIL] 沒有送出（手機簽章失敗）— 請再按一次".into(),
        }
    }
}

/// The line when the search found the node unclaimed and it proved to be the same node: the record is removed.
pub const RESET_DONE: &str = "[RESET_DONE] 這台節點已恢復出廠，不再屬於這支手機。燈號沒有變化的話請拔電再上電";
