//! Remove a member: 「把新密碼送給節點」 (docs/design/254-app-remove-member.md v6.4 §3.2), sans-IO over an owner
//! session (loginflow::into_conn, DAC pinned) of one of this phone's nodes; the admin's net record or a member's mnet.
//!   0 the target rule (§2.0): admin — the node's entry in key 11 with this phone's owner_pub (its ecdh_pub is the
//!     one used); member — mnet key 7 or key 10 holds its current-version secrets.
//!     A member's phone is on an owner session too (loginflow.rs: psk_owner): it reads what the admin's reads.
//!   1 info -> `join_state`: Unknown -> wait 2 s and read again (3 reads); InProgress / OtherNetwork / NotApplied /
//!     key 11 true -> stop with its line.
//!   2 key 4 must pass the version rule (`version_ok`, fail-closed); key 9 = the phone's version -> already; > -> warn.
//!   3 the chain (key 9, current] from the phone's versions + this node's current net_secrets (admin: made and signed
//!     now; member: as stored); the version after key 9 missing or more than 8 chunks -> too far behind.
//!   4 network/update {1: [{1 netcfg, 2 members}, …, {1, 2, 3 secrets}]} (no owner-op, 219 §5.3) -> whatever the
//!     answer, info again: key 9 = current -> changed; key 11 true -> applying; key 9 unchanged after
//!     E_REJECTED{2: 14} -> an app bug; else not changed.
//!   5 a two-phase (v2.0) node keeps the chain as its pending: network/switch {1: Sign1} makes it current
//!     (255-app-switch-design-v3.md). The admin signs the switch now; a member's phone sends the one its update
//!     brought (mnet key 11, 255-member-switch-design-v3.md §3.4) and sends nothing at all without it.
//! Two callers: the button, and the send after a join that left the node behind (owner.rs `send_update`).

use crate::cbor::Value;
use crate::conn::{Conn, MAX_MESSAGE};
use crate::cose;
use crate::envelope::{self, Outcome};
use crate::flow::{self, JoinState};
use crate::mrec::MNet;
use crate::netrec::{self, Member, NetRec, Version};
use crate::nodecert::Verified;
use crate::rekey;
use crate::sig;

/// the node takes at most this many chunks of one request (provd MaxChunks, R13)
pub const MAX_CHUNKS: usize = 8;
/// the first image with the F10 fix (R30): base version 1.5.14, build counter 25
pub const MIN_BASE: (u64, u64, u64) = (1, 5, 14);
pub const MIN_WSL: u64 = 25;
/// E_REJECTED's reason when the chain did not apply because the country changed (254-p3-impl D9)
pub const REASON_COUNTRY: u64 = 14;
const INFO_READS: u32 = 3;
/// the node's version or its pending does not continue into the chain (node/sl3net.go:75-76, 167-174, 197-198)
const E_STALE_VERSION: u64 = 5;

/// A number of 1 to 9 digits and nothing else (more digits, none, a sign, a letter: not read).
fn num(s: &str) -> Option<u64> {
    (!s.is_empty() && s.len() <= 9 && s.bytes().all(|c| c.is_ascii_digit())).then(|| s.parse().ok()).flatten()
}

/// §3.6 version rule over info key 4, `<major>.<minor>.<patch>-wsl.<n>…`: a base version after `MIN_BASE` passes; at
/// `MIN_BASE` the build counter must be at least `MIN_WSL`; before it, or anything that does not read this way, does
/// not pass (fail-closed). The base version comes first because the build counter starts again when it moves on
/// (2.0.2-wsl.15 is later than 1.5.14-wsl.25; found on the bench 2026-12-12).
pub fn version_ok(k4: Option<&str>) -> bool {
    let Some(s) = k4 else { return false };
    let Some((base, rest)) = s.split_once("-wsl.") else { return false };
    let mut p = base.split('.');
    let (Some(a), Some(b), Some(c), None) = (p.next().and_then(num), p.next().and_then(num), p.next().and_then(num), p.next()) else {
        return false;
    };
    let d: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
    let Some(n) = num(&d) else { return false };
    (a, b, c) > MIN_BASE || ((a, b, c) == MIN_BASE && n >= MIN_WSL)
}

pub struct Input {
    pub record_plain: Vec<u8>,
    /// `record_plain` is a member's mnet
    pub member: bool,
    /// the node_cert verified at this login (None = not verified)
    pub node: Option<Verified>,
    pub owner_pub: [u8; 65],
    pub admin_pub: [u8; 65],
}

#[derive(Debug, PartialEq, Eq)]
pub enum End {
    Record,
    NotVerified,
    /// §2.0 rule 1: not in key 11 with this phone's owner_pub (excluded / forgotten), or its entry's ecdh_pub is not
    /// the one this login verified: leave only, or join to add back
    NotListed,
    /// the record's admins do not hold this phone's admin key
    NotAdmin,
    /// §2.0 rule 3: this phone has no current secrets for it: 「請隊長重新產生你的更新包」
    NoSecrets,
    /// info unreadable 3 times
    Unknown,
    InProgress,
    OtherNetwork,
    /// not in a network: join instead; `rejoin` false = a member's non-key-7 node (the admin re-invites it)
    NotApplied { rejoin: bool },
    /// key 11 true
    Unfinished,
    /// key 4 does not pass the version rule
    NeedsSoftware,
    AlreadyCurrent,
    /// key 9 > the phone's version
    NodeNewer,
    /// the version after the node's is not kept here, or more than 8 chunks; `rejoin` as for NotApplied
    TooFar { rejoin: bool },
    Updated,
    Applying,
    /// key 9 unchanged after E_REJECTED{2: 14}
    AppBug,
    NotChanged,
    /// the admin key did not sign: nothing sent
    SignFailed,
    Broken(String),
    // ---- #255, a two-phase (v2.0) node: 255-app-switch-design-v3.md §3.2 – §3.4 ----
    /// the switch went out and the node's current version is the phone's (it does not go back; its radio changes
    /// key about 20 s later)
    Switched,
    /// network/update refused with E_STALE_VERSION (5): the node's version or its pending does not continue into
    /// this phone's chain; no switch sent. `rejoin` as for NotApplied
    OtherPending { rejoin: bool },
    /// E_BUSY (7) and the node's version unchanged: it is applying another change
    Busy,
    /// the switch refused with E_STORAGE (10)
    Storage,
    /// the switch refused with E_BAD_OBJECT (4): the signature or the shape
    SwitchRefused,
    /// the switch answered Ok and the node's version could not be read back
    SentUnread,
    /// the admin key did not sign the switch: the update is out, the switch is not
    SwitchSignFailed,
    /// already at the phone's version, by a switch the node says is not signed by an admin of that version; `rejoin`
    /// as for NotApplied
    NotOurs { rejoin: bool },
    /// already at the phone's version, and the node reports that its switch did not come through
    SwitchFailed,
    /// a member's phone holds no switch object for its version (mnet key 11), or one that does not name the chain it
    /// would send: nothing sent (255-member-switch-design-v3.md §3.4). `rejoin` as for NotApplied
    NoSwitch { rejoin: bool },
}

/// Every `End` once (the texts' test walks it). The match below does not compile when a variant is added: add it
/// to the list too.
pub fn all_ends() -> Vec<End> {
    use End::*;
    let all = vec![
        Record, NotVerified, NotListed, NotAdmin, NoSecrets, Unknown, InProgress, OtherNetwork, NotApplied { rejoin: true },
        NotApplied { rejoin: false }, Unfinished, NeedsSoftware, AlreadyCurrent, NodeNewer, TooFar { rejoin: true },
        TooFar { rejoin: false }, Updated, Applying, AppBug, NotChanged, SignFailed, Broken("x".into()), Switched,
        OtherPending { rejoin: true }, OtherPending { rejoin: false }, Busy, Storage, SwitchRefused, SentUnread, SwitchSignFailed,
        NotOurs { rejoin: true }, NotOurs { rejoin: false }, SwitchFailed, NoSwitch { rejoin: true }, NoSwitch { rejoin: false },
    ];
    for e in &all {
        match e {
            Record | NotVerified | NotListed | NotAdmin | NoSecrets | Unknown | InProgress | OtherNetwork | NotApplied { .. }
            | Unfinished | NeedsSoftware | AlreadyCurrent | NodeNewer | TooFar { .. } | Updated | Applying | AppBug | NotChanged
            | SignFailed | Broken(_) | Switched | OtherPending { .. } | Busy | Storage | SwitchRefused | SentUnread
            | SwitchSignFailed | NotOurs { .. } | SwitchFailed | NoSwitch { .. } => {}
        }
    }
    all
}

#[derive(PartialEq)]
pub enum Action {
    Write(Vec<Vec<u8>>),
    SignAdmin { tbs: Vec<u8> },
    /// wait this long, then `resume`
    Wait { ms: u64 },
    Done(End),
}

impl std::fmt::Debug for Action {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Action::Write(fr) => write!(f, "Write({} frames)", fr.len()),
            Action::SignAdmin { tbs } => write!(f, "SignAdmin({} B)", tbs.len()),
            Action::Wait { ms } => write!(f, "Wait({ms} ms)"),
            Action::Done(e) => write!(f, "Done({e:?})"),
        }
    }
}

/// The admin's copy of the record (SAE / net_root inside): cleared when it goes, however the flow ends — also when the
/// caller drops the flow in the middle (a lost link, the session going back to idle). As rekey.rs does for
/// `UpdateBundle`.
struct Held(NetRec);

impl Held {
    fn wipe(&mut self) {
        crate::rekey::clear_secrets(&mut self.0);
    }
}

impl Drop for Held {
    fn drop(&mut self) {
        self.wipe();
    }
}

enum Who {
    Admin { rec: Held, entry: Member },
    /// `switch`: mnet key 11 when it is for mnet's version (MNet::switch_for_current)
    Member { secrets: Option<Vec<u8>>, k7: bool, switch: Option<Vec<u8>> },
}

enum Step {
    Info { reads: u32 },
    /// §3.3: already at the phone's version: the node's last_op
    Status { tries: u32 },
    Sign { chain: Vec<Version>, payload: Vec<u8>, before: u64 },
    Reply { before: u64 },
    After { before: u64, reply: Outcome },
    /// the switch's Sig_structure is with the platform
    SignSwitch { payload: Vec<u8>, before: u64 },
    SwReply { before: u64 },
    SwAfter { before: u64, reply: Outcome, reads: u32 },
    Over,
}

const STATUS_TRIES: u32 = 2;

pub struct SendUpdate {
    conn: Conn,
    who: Option<Who>,
    net_id: [u8; 16],
    version: u32,
    history: Vec<Version>,
    st: Step,
    /// SHA-256 of each admin key of the phone's version (what status key 10 names as a switch's signer)
    admin_hashes: Vec<[u8; 32]>,
    /// the net_config of the last step sent in network/update: the node's pending, whose hash the switch names
    last_cfg: Vec<u8>,
    /// the last Write carried a state-changing request (network/update, network/switch)
    wrote: bool,
    /// the switch's answer announced a reboot: seconds until the node is expected back (`flow::reboot_away_s`)
    away: Option<u64>,
}

impl SendUpdate {
    pub fn start(conn: Conn, inp: Input) -> (SendUpdate, Action) {
        let mut u = SendUpdate { conn, who: None, net_id: [0; 16], version: 0, history: vec![], st: Step::Over, admin_hashes: vec![], last_cfg: vec![], wrote: false, away: None };
        let a = match u.begin(inp) {
            Ok(a) => a,
            Err(e) => Action::Done(e),
        };
        (u, a)
    }

    /// #255 radio owner design v3 §10b: the node answered the switch with a reboot — how long it will be away, for
    /// the pages' countdown. Display only: the result of the send never depends on it (`on_sw_after`).
    pub fn switch_away_s(&self) -> Option<u64> {
        self.away
    }

    pub fn into_conn(self) -> Conn {
        self.conn
    }

    /// Whether the frames of the last `Action::Write` carried a state-changing request. The caller tells "not sent"
    /// from "sent, no answer" by it (255-app-switch-design-v3.md §3.2, the `sent` contract).
    pub fn wrote_request(&self) -> bool {
        self.wrote
    }

    fn begin(&mut self, inp: Input) -> Result<Action, End> {
        let node = inp.node.ok_or(End::NotVerified)?;
        let h = netrec::dac_hash(&node.dac_pub);
        if inp.member {
            let m = MNet::decode(&inp.record_plain).map_err(|_| End::Record)?;
            let k7 = m.me.as_ref().is_some_and(|e| e.dac_pub_hash == h);
            let secrets = m.secrets_for(&h);
            if !k7 && secrets.is_none() {
                return Err(End::NoSecrets);
            }
            let cfg = m.netcfg().map_err(|_| End::Record)?;
            self.admin_hashes = admin_hashes(&cfg.admins);
            self.net_id = m.net_id;
            self.version = m.version;
            self.history = m.history();
            self.who = Some(Who::Member { secrets, k7, switch: m.switch_for_current() });
        } else {
            let rec = netrec::decode(&inp.record_plain).map_err(|_| End::Record)?;
            let cfg = rec.netcfg().map_err(|_| End::Record)?;
            let list = rec.members().map_err(|_| End::Record)?;
            let entry = list.into_iter().find(|m| m.dac_pub_hash == h && m.owner_pub == inp.owner_pub).ok_or(End::NotListed)?;
            // the secrets go to the entry's ecdh_pub (§2.0 rule 1): it must be the key this login's node_cert proved
            if entry.ecdh_pub != node.ecdh_pub {
                return Err(End::NotListed);
            }
            if !cfg.admins.contains(&inp.admin_pub) {
                return Err(End::NotAdmin);
            }
            self.admin_hashes = admin_hashes(&cfg.admins);
            self.net_id = rec.base.net_id;
            self.version = cfg.version;
            self.history = rec.history().map_err(|_| End::Record)?;
            self.who = Some(Who::Admin { rec: Held(rec), entry });
        }
        self.request("info", Value::Map(vec![]), Step::Info { reads: 1 }).ok_or(End::Broken("info".into()))
    }

    fn rejoin(&self) -> bool {
        !matches!(self.who, Some(Who::Member { k7: false, .. }))
    }

    fn end(&mut self, e: End) -> Option<Action> {
        self.st = Step::Over;
        // the admin record copy (SAE / net_root) is not needed any more (code review r2 A-m1)
        if let Some(Who::Admin { rec, .. }) = self.who.as_mut() {
            rec.wipe();
        }
        Some(Action::Done(e))
    }

    fn request(&mut self, verb: &str, body: Value, next: Step) -> Option<Action> {
        match self.conn.request(verb, body) {
            Ok((_, f)) => {
                self.wrote = matches!(verb, "network/update" | "network/switch");
                self.st = next;
                Some(Action::Write(f))
            }
            Err(e) => self.end(End::Broken(format!("{e:?}"))),
        }
    }

    /// After a Wait: read info again.
    pub fn resume(&mut self) -> Option<Action> {
        match std::mem::replace(&mut self.st, Step::Over) {
            Step::Info { reads } => self.request("info", Value::Map(vec![]), Step::Info { reads: reads + 1 }),
            Step::Status { tries } => self.status(tries + 1),
            Step::SwAfter { before, reply, reads } => self.request("info", Value::Map(vec![]), Step::SwAfter { before, reply, reads: reads + 1 }),
            st => {
                self.st = st;
                None
            }
        }
    }

    fn status(&mut self, tries: u32) -> Option<Action> {
        self.request("status", Value::Map(vec![(Value::Uint(1), Value::Uint(0))]), Step::Status { tries })
    }

    pub fn on_frame(&mut self, f: &[u8]) -> Option<Action> {
        if !matches!(self.st, Step::Info { .. } | Step::Status { .. } | Step::Reply { .. } | Step::After { .. } | Step::SwReply { .. } | Step::SwAfter { .. }) {
            return match self.st {
                Step::Over => None,
                _ => self.end(End::Broken("unexpected frame".into())),
            };
        }
        let o = match self.conn.on_frame(f) {
            Ok(None) => return None,
            Ok(Some(o)) => o,
            Err(e) => return self.end(End::Broken(format!("{e:?}"))),
        };
        match std::mem::replace(&mut self.st, Step::Over) {
            Step::Info { reads } => self.on_info(reads, o),
            Step::Reply { before } => self.request("info", Value::Map(vec![]), Step::After { before, reply: o }),
            Step::After { before, reply } => self.on_after(before, reply, o),
            Step::Status { tries } => self.on_status(tries, o),
            Step::SwReply { before } => {
                // for the countdown only (`switch_away_s`); what the send achieved is read from the node below
                if let Outcome::Ok(b) = &o {
                    self.away = flow::reboot_away_s(b);
                }
                self.request("info", Value::Map(vec![]), Step::SwAfter { before, reply: o, reads: 1 })
            }
            Step::SwAfter { before, reply, reads } => self.on_sw_after(before, reply, reads, o),
            _ => None,
        }
    }

    fn on_info(&mut self, reads: u32, o: Outcome) -> Option<Action> {
        let s = match &o {
            Outcome::Ok(b) => flow::join_state(b, &self.net_id),
            Outcome::Err { .. } => JoinState::Unknown,
        };
        let b = match (s, o) {
            (JoinState::Unknown, _) if reads < INFO_READS => {
                self.st = Step::Info { reads };
                return Some(Action::Wait { ms: 2000 });
            }
            (JoinState::Unknown, _) => return self.end(End::Unknown),
            (JoinState::InProgress, _) => return self.end(End::InProgress),
            (JoinState::OtherNetwork, _) => return self.end(End::OtherNetwork),
            (JoinState::NotApplied, _) => {
                let rejoin = self.rejoin();
                return self.end(End::NotApplied { rejoin });
            }
            (JoinState::Applied { save_pending: true }, _) => return self.end(End::Unfinished),
            (JoinState::Applied { .. }, Outcome::Ok(b)) => b,
            (JoinState::Applied { .. }, Outcome::Err { .. }) => return self.end(End::Unknown),
        };
        if !version_ok(b.get(4).and_then(Value::as_text)) {
            return self.end(End::NeedsSoftware);
        }
        let Some(k9) = b.get(9).and_then(Value::as_uint) else { return self.end(End::Unknown) };
        let cur = self.version as u64;
        if k9 == cur {
            // §3.3: the owner session sees the node's last_op (kind and signer) — the member's phone too
            return self.status(1);
        }
        if k9 > cur {
            return self.end(End::NodeNewer);
        }
        let chain: Vec<Version> = self.history.iter().filter(|x| x.version as u64 > k9).cloned().collect();
        if chain.first().map(|x| x.version as u64) != Some(k9 + 1) {
            let rejoin = self.rejoin();
            return self.end(End::TooFar { rejoin });
        }
        match self.who.as_ref() {
            Some(Who::Admin { rec, entry }) => match rekey::secrets_payload(&rec.0, self.version, &entry.ecdh_pub, &entry.dac_pub_hash, false) {
                Ok(payload) => {
                    let tbs = cose::sign1_tbs(cose::CT_SECRETS, cose::LABEL_SECRETS, &payload);
                    self.st = Step::Sign { chain, payload, before: k9 };
                    Some(Action::SignAdmin { tbs })
                }
                Err(e) => self.end(End::Broken(e)),
            },
            Some(Who::Member { secrets: None, .. }) => self.end(End::NoSecrets),
            // member-switch §3.4: without the switch for this version the first phase alone would leave the new key
            // on a node that cannot change to it. The switch names mnet key 3; the chain comes from key 9: it must be
            // the switch for the net_config that is sent, or the node refuses it after it took the update.
            Some(Who::Member { secrets: Some(s), switch, .. }) => {
                let sent = chain.last().and_then(|x| cose::object_hash(&x.netcfg).ok());
                let named = switch.as_ref().and_then(|o| cose::payload_of(o, cose::CT_SWITCH)).and_then(|p| p.get(3).and_then(Value::as_bytes).map(<[u8]>::to_vec));
                if named.is_none() || named.as_deref() != sent.as_ref().map(|h| &h[..]) {
                    let rejoin = self.rejoin();
                    return self.end(End::NoSwitch { rejoin });
                }
                let s = s.clone();
                self.send(chain, &s, k9)
            }
            None => self.end(End::Broken("no record".into())),
        }
    }

    /// The platform's DER signature for the admin's fresh net_secrets (empty / bad = it failed: nothing sent).
    pub fn signed(&mut self, der: &[u8]) -> Option<Action> {
        match std::mem::replace(&mut self.st, Step::Over) {
            Step::Sign { chain, payload, before } => {
                let Ok(s) = sig::der_to_raw_low_s(der) else { return self.end(End::SignFailed) };
                let secrets = cose::sign1(cose::CT_SECRETS, &payload, &s);
                self.send(chain, &secrets, before)
            }
            Step::SignSwitch { payload, before } => {
                let Ok(s) = sig::der_to_raw_low_s(der) else { return self.end(End::SwitchSignFailed) };
                let obj = cose::sign1(cose::CT_SWITCH, &payload, &s);
                let Ok(obj) = crate::cbor::decode(&obj) else { return self.end(End::Broken("switch object".into())) };
                self.request("network/switch", Value::Map(vec![(Value::Uint(1), obj)]), Step::SwReply { before })
            }
            st => {
                self.st = st;
                None
            }
        }
    }

    fn send(&mut self, chain: Vec<Version>, secrets: &[u8], before: u64) -> Option<Action> {
        let body = match body(&chain, secrets) {
            Ok(b) => b,
            Err(e) => return self.end(End::Broken(e)),
        };
        // R13: the app's chunker against the node's 8 (the largest id: the count never grows with the real one)
        match envelope::split_request(u32::MAX as u64, "network/update", body.clone(), MAX_MESSAGE) {
            Ok(m) if m.len() <= MAX_CHUNKS => {}
            _ => {
                let rejoin = self.rejoin();
                return self.end(End::TooFar { rejoin });
            }
        }
        self.last_cfg = chain.last().map(|x| x.netcfg.clone()).unwrap_or_default();
        // the record's secrets (SAE / net_root) are in the body now and not needed for the switch: do not keep them
        // through the second signature and the reads after it
        if let Some(Who::Admin { rec, .. }) = self.who.as_mut() {
            rec.wipe();
        }
        self.request("network/update", body, Step::Reply { before })
    }

    fn on_after(&mut self, before: u64, reply: Outcome, o: Outcome) -> Option<Action> {
        let Outcome::Ok(b) = o else { return self.end(End::Unknown) };
        let state = flow::join_state(&b, &self.net_id);
        let k9 = b.get(9).and_then(Value::as_uint);
        let e = match state {
            JoinState::Applied { save_pending: true } => End::Applying,
            // a one-phase node changed at the update, whatever it answered
            JoinState::Applied { .. } if k9 == Some(self.version as u64) => End::Updated,
            JoinState::Applied { .. } if k9 == Some(before) => match reply {
                // a two-phase node keeps the new version as its pending: the second phase
                Outcome::Ok(_) => {
                    return match self.who.as_ref() {
                        Some(Who::Member { switch, .. }) => {
                            let obj = switch.clone();
                            self.send_switch(obj, before)
                        }
                        _ => self.sign_switch(before),
                    }
                }
                Outcome::Err { code: flow::E_REJECTED, detail } if detail.get(2).and_then(Value::as_uint) == Some(REASON_COUNTRY) => End::AppBug,
                Outcome::Err { code: E_STALE_VERSION, .. } => End::OtherPending { rejoin: self.rejoin() },
                Outcome::Err { code: flow::E_BUSY, .. } => End::Busy,
                _ => End::NotChanged,
            },
            JoinState::Unknown => End::Unknown,
            _ => End::NotChanged,
        };
        self.end(e)
    }

    /// The switch names the pending by the hash of the net_config this phone just sent (the node offers no hash).
    /// Only an admin's phone gets here.
    fn sign_switch(&mut self, before: u64) -> Option<Action> {
        let Ok(h) = cose::object_hash(&self.last_cfg) else { return self.end(End::Broken("pending hash".into())) };
        let payload = crate::cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Bytes(self.net_id.to_vec())),
            (Value::Uint(2), Value::Uint(self.version as u64)),
            (Value::Uint(3), Value::Bytes(h.to_vec())),
        ]));
        let tbs = cose::sign1_tbs(cose::CT_SWITCH, cose::LABEL_SWITCH, &payload);
        self.st = Step::SignSwitch { payload, before };
        Some(Action::SignAdmin { tbs })
    }

    /// A member's phone: the admin's object as the update brought it (checked at the import and again in `on_info`),
    /// never signed here.
    fn send_switch(&mut self, obj: Option<Vec<u8>>, before: u64) -> Option<Action> {
        let Some(obj) = obj.and_then(|o| crate::cbor::decode(&o).ok()) else { return self.end(End::Broken("switch object".into())) };
        self.request("network/switch", Value::Map(vec![(Value::Uint(1), obj)]), Step::SwReply { before })
    }

    /// The result is the node's own current version, never the switch's answer (none of its keys decides it; keys
    /// 5 / 6 only feed the countdown, `switch_away_s`).
    fn on_sw_after(&mut self, before: u64, reply: Outcome, reads: u32, o: Outcome) -> Option<Action> {
        let (state, k9) = match &o {
            Outcome::Ok(b) => (flow::join_state(b, &self.net_id), b.get(9).and_then(Value::as_uint)),
            Outcome::Err { .. } => (JoinState::Unknown, None),
        };
        let e = match state {
            JoinState::Applied { .. } if k9 == Some(self.version as u64) => End::Switched,
            JoinState::Applied { .. } if k9 == Some(before) => match reply {
                Outcome::Err { code: flow::E_BUSY, .. } => End::Busy,
                Outcome::Err { code: flow::E_BAD_OBJECT, .. } => End::SwitchRefused,
                Outcome::Err { code: flow::E_STORAGE, .. } => End::Storage,
                _ => End::NotChanged,
            },
            JoinState::Unknown if reads < INFO_READS => {
                self.st = Step::SwAfter { before, reply, reads };
                return Some(Action::Wait { ms: 2000 });
            }
            // the switch went out; what the node did with it could not be read
            JoinState::Unknown => End::SentUnread,
            _ => End::NotChanged,
        };
        self.end(e)
    }

    /// §3.3. Status key 10 `last_op` = {1 result, 2 kind, 3 gen, 4 signer_hash} (node/sl3net.go:266-296).
    fn on_status(&mut self, tries: u32, o: Outcome) -> Option<Action> {
        let b = match o {
            Outcome::Ok(b) => b,
            Outcome::Err { code: flow::E_RATE, .. } if tries < STATUS_TRIES => {
                self.st = Step::Status { tries };
                return Some(Action::Wait { ms: 1000 });
            }
            Outcome::Err { .. } => return self.end(End::Unknown),
        };
        // no key 10: a node that keeps no last_op (one-phase)
        let Some(op) = b.get(10) else { return self.end(End::AlreadyCurrent) };
        let (Value::Map(_), Some(result), Some(kind)) = (op, op.get(1).and_then(Value::as_text), op.get(2).and_then(Value::as_text)) else {
            return self.end(End::Unknown);
        };
        if kind != "switch" {
            return self.end(End::AlreadyCurrent);
        }
        let Some(signer) = op.get(4).and_then(Value::as_bytes) else { return self.end(End::Unknown) };
        if !self.admin_hashes.iter().any(|h| h[..] == *signer) {
            let rejoin = self.rejoin();
            return self.end(End::NotOurs { rejoin });
        }
        // "pending": the node took the switch and has not applied it yet (its radio changes about 20 s after the
        // commit) — the same words as right after the switch, not 「已是新密碼」
        self.end(match result {
            r if r.starts_with("failed(") => End::SwitchFailed,
            "pending" => End::Switched,
            _ => End::AlreadyCurrent,
        })
    }
}

fn admin_hashes(admins: &[[u8; 65]]) -> Vec<[u8; 32]> {
    use sha2::{Digest, Sha256};
    admins.iter().map(|a| Sha256::digest(a).into()).collect()
}

/// {1: [{1 netcfg, 2 members}, …, {1, 2, 3 secrets}]} (219-protocol.cddl update-step: secrets in the last step only)
pub fn body(chain: &[Version], secrets: &[u8]) -> Result<Value, String> {
    let item = |b: &[u8]| crate::cbor::decode(b).map_err(|e| format!("{e:?}"));
    let n = chain.len();
    let steps = chain
        .iter()
        .enumerate()
        .map(|(i, x)| {
            let mut s = vec![(Value::Uint(1), item(&x.netcfg)?), (Value::Uint(2), item(&x.members)?)];
            if i + 1 == n {
                s.push((Value::Uint(3), item(secrets)?));
            }
            Ok(Value::Map(s))
        })
        .collect::<Result<Vec<_>, String>>()?;
    Ok(Value::Map(vec![(Value::Uint(1), Value::Array(steps))]))
}

#[cfg(test)]
mod held_tests {
    use super::*;

    // security review 2026-12-12 (pre-existing): a flow the caller drops in the middle (owner.rs back_to_conn, a lost
    // link) never reached `end`, so the record copy kept SAE / net_root until the allocator reused it. `Held` clears
    // on drop. Negative control: `wipe` doing nothing -> FAIL.
    #[test]
    fn the_record_copy_is_wiped() {
        let base = crate::joinflow::NetRecord {
            net_id: [1; 16],
            mesh_id: "m".into(),
            channel: 1,
            bw: 1,
            sae: "Sae0123456789abcdefghijk".into(),
            net_root: [7; 32],
            netcfg: vec![],
            members: vec![],
            secrets: vec![],
        };
        let mut h = Held(NetRec::made(base));
        h.wipe();
        assert_eq!((h.0.base.net_root, h.0.base.sae.as_str()), ([0; 32], ""));
    }
}
