//! Radio silence from the App (#255, design 255-silence-design-v3 §3.3): what the answers to `silence/enter` and
//! `silence/exit` mean, and every sentence the App shows about them. The switch itself is never set from an answer:
//! it shows status key 16 of a read that started after the request ([`crate::statuspage::silence_of`]).

use crate::envelope::Outcome;
use crate::flow::{applied, Applied, E_BUSY, E_FORBIDDEN, E_REJECTED, E_STORAGE, E_UNKNOWN_TYPE, E_UNSUPPORTED};
use crate::statuspage::Silence;

pub const BUSY: &str = "[REQ_FAIL] 節點正在處理別的變更，等一下再試";
pub const CANNOT: &str = "[REQ_FAIL] 這台現在不能改無線電靜默，請看上面的狀態";
pub const ENTER_UNSAVED: &str = "[REQ_FAIL] 已進入靜默，但這台現在存不下來 — 重新開機後會恢復發射";
pub const ENTER_STORAGE: &str = "[REQ_FAIL] 這台現在存不了設定，沒有進入靜默";
pub const EXIT_STORAGE: &str = "[REQ_FAIL] 這台現在存不了設定，靜默解不開 — 請重新開機";
pub const EXIT_STORAGE_UNSAVED: &str = "；重新開機後靜默會解除";
pub const FORBIDDEN: &str = "[REQ_FAIL] 這支手機不是這台的擁有者";
pub const UNSUPPORTED: &str = "[REQ_FAIL] 這台節點的軟體還不支援無線電靜默，請先更新節點";
pub const UNSURE: &str = "[REQ_FAIL] 結果不明 — 重新連上後會顯示這台現在的狀態";
pub const NOT_SENT_BUSY: &str = "[REQ_FAIL] 節點正在處理別的請求 — 沒有送出，稍後再試";
pub const NOT_SENT_SIGN: &str = "[REQ_FAIL] 沒有送出（手機簽章失敗）— 請再按一次";
pub const NOT_SENT: &str = "[REQ_FAIL] 沒有送出 — 請重新連線後再試";

/// The confirmation before entering (turning it off asks nothing).
pub const CONFIRM_TITLE: &str = "進入無線電靜默？";
pub const CONFIRM_BODY: &str = "這台會停止 HaLow 與手機 Wi-Fi 的發射並離開隊伍網路。藍牙仍開著。要結束靜默，手機必須在這台旁邊。";
/// added while the node is in maintenance mode (status key 12)
pub const CONFIRM_MAINT: &str = "進行中的軟體更新會中止。";
/// the caption of the entries that are closed while the node is silent (join, software update, factory reset)
pub const LOCKED: &str = "先關掉無線電靜默";
/// shown on the switch's row from the answer to `silence/enter` until a read shows the radios down
pub const CLOSING: &str = "正在關閉無線電…";
/// the phone Wi-Fi page while the node is silent
pub const WIFI_NOTE: &str = "無線電靜默中，結束後才會出現";
/// How long after the answer to `silence/enter` a read that still says "on air" is normal (the node takes its radios
/// down 3 s after the answer, then reads the kernel back). To be replaced by the measured figure (design §18 I-k).
pub const ENTER_LIMIT_S: u64 = 15;

/// What became of a `silence/enter`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Enter {
    /// accepted; `saved` = the node's reply key 7 (false: held in memory only, gone after a reboot)
    Entered { saved: bool },
    Busy,
    Rejected,
    Storage,
    Forbidden,
    Unsupported,
    Other(u64),
    /// written, no answer: the node may be silent
    NoReply,
    /// not written: op/nonce was refused (`code`) or the phone's signature failed (None)
    NotSent { code: Option<u64> },
}

/// What became of a `silence/exit`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Exit {
    /// accepted: applied in place or by a reboot ([`applied`])
    Accepted(Applied),
    Busy,
    Rejected,
    Storage,
    Forbidden,
    Unsupported,
    Other(u64),
    NoReply,
    NotSent { code: Option<u64> },
}

/// `sent`: the request was written (else op/nonce or the signature failed, `code`); `answer`: its response.
pub fn enter_outcome(sent: bool, code: Option<u64>, answer: Option<&Outcome>) -> Enter {
    if !sent {
        return Enter::NotSent { code };
    }
    match answer {
        None => Enter::NoReply,
        Some(Outcome::Ok(b)) => Enter::Entered { saved: b.get(7) == Some(&crate::cbor::Value::Bool(true)) },
        Some(Outcome::Err { code, .. }) => match *code {
            E_BUSY => Enter::Busy,
            E_REJECTED => Enter::Rejected,
            E_STORAGE => Enter::Storage,
            E_FORBIDDEN => Enter::Forbidden,
            E_UNSUPPORTED | E_UNKNOWN_TYPE => Enter::Unsupported,
            c => Enter::Other(c),
        },
    }
}

pub fn exit_outcome(sent: bool, code: Option<u64>, answer: Option<&Outcome>) -> Exit {
    if !sent {
        return Exit::NotSent { code };
    }
    match answer {
        None => Exit::NoReply,
        Some(Outcome::Ok(b)) => Exit::Accepted(applied(b)),
        Some(Outcome::Err { code, .. }) => match *code {
            E_BUSY => Exit::Busy,
            E_REJECTED => Exit::Rejected,
            E_STORAGE => Exit::Storage,
            E_FORBIDDEN => Exit::Forbidden,
            E_UNSUPPORTED | E_UNKNOWN_TYPE => Exit::Unsupported,
            c => Exit::Other(c),
        },
    }
}

fn not_sent(code: Option<u64>) -> String {
    match code {
        Some(E_BUSY) => NOT_SENT_BUSY.into(),
        Some(c) => format!("{NOT_SENT}\u{1E}代碼 {c}\u{1F}"),
        None => NOT_SENT_SIGN.into(),
    }
}

impl Enter {
    /// The line under the switch, if any. `now` is key 16 of a read that started after the answer (None: no such read).
    pub fn text(&self, _now: Option<Silence>) -> Option<String> {
        Some(match self {
            Enter::Entered { saved: true } => return None,
            Enter::Entered { saved: false } => ENTER_UNSAVED.into(),
            Enter::Busy => BUSY.into(),
            Enter::Rejected => CANNOT.into(),
            Enter::Storage => ENTER_STORAGE.into(),
            Enter::Forbidden => FORBIDDEN.into(),
            Enter::Unsupported => UNSUPPORTED.into(),
            Enter::Other(c) => format!("{CANNOT}\u{1E}代碼 {c}\u{1F}"),
            Enter::NoReply => UNSURE.into(),
            Enter::NotSent { code } => not_sent(*code),
        })
    }
}

impl Exit {
    /// As [`Enter::text`]. The node answers 11 both for "not silenced" and for a state that takes no change
    /// (`EState`): only a fresh read that shows it not silenced makes the refusal a non-event.
    pub fn text(&self, now: Option<Silence>) -> Option<String> {
        Some(match self {
            Exit::Accepted(_) => return None,
            Exit::Rejected if now.is_some_and(|s| !s.want) => return None,
            Exit::Rejected => CANNOT.into(),
            Exit::Busy => BUSY.into(),
            Exit::Storage if now.is_some_and(|s| s.unsaved) => format!("{EXIT_STORAGE}{EXIT_STORAGE_UNSAVED}"),
            Exit::Storage => EXIT_STORAGE.into(),
            Exit::Forbidden => FORBIDDEN.into(),
            Exit::Unsupported => UNSUPPORTED.into(),
            Exit::Other(c) => format!("{CANNOT}\u{1E}代碼 {c}\u{1F}"),
            Exit::NoReply => UNSURE.into(),
            Exit::NotSent { code } => not_sent(*code),
        })
    }
}
