//! The owner path for Dart (design v8.5.1 §5.3 login, §5.5 status): one of this phone's nodes, from its sealed node
//! record (Kotlin opens it with the Keystore record key and the AAD from here), over BLE (sans-IO: Dart moves frames,
//! Kotlin signs auth/owner with the owner key). After login: `status` and `settings/get`, answered as display text.
//! The record's secrets (K, owner_tag_key, root password) stay in Rust; only the device id's last 4 go out.
//! Net records (254-app-join2 v7.1): make-network, join a second node, confirm network and forget joining all write
//! `net/<net_id>` by CAS (`store_write_cas` from the generation the record was read at); the plain record goes to
//! Kotlin only to be sealed and is never shown or logged.

use batman_proto::cbor::{self, Value};
use batman_proto::conn::Conn;
use batman_proto::envelope::Outcome;
use batman_proto::flow::{self, JoinReply, JoinState};
use batman_proto::invite::{self, JoinReqFlow, JoinReqInput};
use batman_proto::join2flow::{self, Fail, Join2, Keep, Pre, Revert};
use batman_proto::joinflow::{self, Join};
use batman_proto::loginflow::{Action, End, Login, NodeRecord};
use batman_proto::netrec::{self, Confirm, MemberState, NetRec};
use batman_proto::nodecert::{self, Verified};
use batman_proto::updflow::{self, SendUpdate};
use batman_proto::{sig, status, statuspage, teamview};
use super::clock;
use batman_proto::store;

use super::rekey::{removed_question, update_hint_of, update_text, UpdateHint};
use super::swupdate::{SwAction, SwUpdate};
use batman_proto::swupd::Reply;

/// A sealed record and the AAD Kotlin opens it with.
pub struct SealedRecord {
    pub generation: u64,
    pub sealed: Vec<u8>,
    pub aad: Vec<u8>,
}

pub fn store_read_sealed(dir: String, rel: String) -> Result<Option<SealedRecord>, String> {
    match store::Store::new(dir).read(&rel).map_err(|e| format!("{e:?}"))? {
        None => Ok(None),
        Some(r) => Ok(Some(SealedRecord { generation: r.generation, aad: store::aad(&rel, r.generation), sealed: r.sealed })),
    }
}

fn list_kind(dir: &str, kind: &str) -> Vec<String> {
    let mut v: Vec<String> = std::fs::read_dir(std::path::Path::new(dir).join(kind))
        .map(|d| d.filter_map(|e| e.ok()).map(|e| e.file_name().to_string_lossy().to_string()).filter(|n| !n.starts_with('.')).collect())
        .unwrap_or_default();
    v.sort();
    v
}

/// One of this phone's own nodes and whether its identity keys are in a secure element (#255 impl §10 Q9;
/// owner 2026-12-04: the members list says 「有安全晶片」／「沒有」).
pub struct NodeChip {
    pub device_id: String,
    /// SHA-256(DAC pub), hex: how a net record's members name a node (`MemberView.dac_hash`)
    pub dac_hash: String,
    pub chip: bool,
}

/// Which of THIS PHONE's nodes have their identity keys in a secure element, from the certificate kept in each node
/// record (key 3) and read offline — the certificate's FORM, never a field a node reports (owner, 2026-12-04).
///
/// `records`: the opened node records, the same ones [`AdvResolver::new`] is given, so nothing extra is opened or
/// decrypted for this; they are zeroed here as well. A record that does not decode, has no certificate or whose
/// certificate does not verify is left out — the caller then says nothing about that node rather than 「沒有」.
///
/// This can only ever cover this phone's own nodes: a net record keeps only `dac_pub_hash` for a member
/// (`netrec::Member`), so another phone's node cannot be judged at all, and a list must leave it blank.
#[flutter_rust_bridge::frb(sync)]
pub fn node_chips(mut records: Vec<Vec<u8>>) -> Vec<NodeChip> {
    let mut out = Vec::new();
    for plain in &records {
        // the judgement itself is batman-proto's (nodecert::record_identity): the certificate's form, with the chip
        // root, and its tests are the ones that can reach that root (the bridge crate has no `test-vectors`)
        if let Some((id, hash, chip)) = nodecert::record_identity(plain) {
            out.push(NodeChip { device_id: id, dac_hash: nodecert::hex_lower(&hash), chip });
        }
    }
    for plain in &mut records {
        plain.fill(0);
    }
    out
}

/// The device ids this phone holds a node record for (file names under node/; no record is opened).
pub fn list_nodes(dir: String) -> Vec<String> {
    list_kind(&dir, "node")
}

/// The device ids of unfinished claims (file names under claim-pending/; no record is opened): the start page lists
/// them, labelled as not confirmed, when the records cannot be opened (design s1 §4).
pub fn list_pending(dir: String) -> Vec<String> {
    list_kind(&dir, "claim-pending")
}

/// The net ids (hex) this phone holds a net record for (file names under net/; no record is opened).
pub fn list_nets(dir: String) -> Vec<String> {
    list_kind(&dir, "net")
}

pub(crate) const STALE_RECORD: &str = "紀錄已被別處更新，請重新開啟再試";

/// Write a sealed net record by compare-and-swap (join2 §3.1): only when its generation on disk is still
/// `expected_gen` (the generation it was read at; 0 = new), at `expected_gen + 1` (the generation it was sealed for).
/// Returns the new generation.
pub fn store_write_cas(dir: String, rel: String, expected_gen: u64, sealed: Vec<u8>) -> Result<u64, String> {
    store::Store::new(dir).write_cas(&rel, expected_gen, &sealed).map_err(|e| match e {
        store::Error::Stale { .. } => STALE_RECORD.to_string(),
        e => format!("{e:?}"),
    })
}

/// One member of a net record, for the screen (no secret).
pub struct MemberView {
    pub name: String,
    /// the device id's last 4 ("" when the record does not know it: a node from before join2)
    pub last4: String,
    /// #329 PR 3 §2.6: the whole device id ("" when the record does not know it: a node from before join2, or the
    /// creator while pending), to match a joining member to this phone's node record
    pub device_id: String,
    pub joining: bool,
    /// the node's country before this phone changed it ("" = not changed)
    pub prev_country: String,
    /// SHA-256(DAC pub), hex: what `net_forget_joining` names a member by
    pub dac_hash: String,
    /// the node that made the network (never forgotten)
    pub creator: bool,
    /// a remote member's node this phone approved (member-join §3)
    pub approved: bool,
}

/// A net record, for the screen (no secret: no SAE, net_root or signed objects).
pub struct NetView {
    pub net_id: String,
    pub mesh_id: String,
    /// netcfg key 4 (member-join §8: the status page's network name)
    pub net_name: String,
    pub applied: bool,
    pub country: String,
    pub members: Vec<MemberView>,
    /// #329 PR 5 V-M1 / R19: the record's network version (netcfg key 2); None when its netcfg does not open
    pub version: Option<u32>,
}

/// What an opened net record shows (choosing a network to join / confirm / forget in).
#[flutter_rust_bridge::frb(sync)]
pub fn net_summary(record_plain: Vec<u8>) -> Result<NetView, String> {
    let r = netrec::decode(&record_plain).map_err(|_| NET_DAMAGED.to_string())?;
    let cfg = r.netcfg().ok();
    let version = cfg.as_ref().map(|c| c.version);
    let (country, net_name) = cfg.map(|c| (c.country, c.name)).unwrap_or_default();
    // remove-member §2.1: the creator only while pending (key 8 may be empty / another node once applied)
    let creator = r.pending_creator().ok().flatten();
    let members = r
        .members()
        .map_err(|_| NET_DAMAGED.to_string())?
        .into_iter()
        .map(|m| MemberView {
            last4: m.device_id.as_deref().map(|d| d[d.len().saturating_sub(4)..].to_string()).unwrap_or_default(),
            device_id: m.device_id.clone().unwrap_or_default(),
            name: m.name,
            joining: m.state == MemberState::Joining,
            prev_country: m.prev_country.unwrap_or_default(),
            dac_hash: nodecert::hex_lower(&m.dac_pub_hash),
            creator: creator == Some(m.dac_pub_hash),
            approved: m.state == MemberState::Approved,
        })
        .collect();
    Ok(NetView {
        net_id: nodecert::hex_lower(&r.base.net_id),
        mesh_id: r.base.mesh_id,
        net_name,
        applied: r.state == netrec::APPLIED,
        country,
        members,
        version,
    })
}

/// "Forget joining" (join2 §3.4): the record without that joining member, as a PersistNet step (seal, write by CAS
/// from `record_gen`); its `detail` is the line to show once written.
#[flutter_rust_bridge::frb(sync)]
pub fn net_forget_joining(record_plain: Vec<u8>, record_gen: u64, dac_hash: String) -> Result<OwnerStep, String> {
    let mut r = netrec::decode(&record_plain).map_err(|_| NET_DAMAGED.to_string())?;
    let h: [u8; 32] = (0..dac_hash.len())
        .step_by(2)
        .map(|i| dac_hash.get(i..i + 2).and_then(|x| u8::from_str_radix(x, 16).ok()))
        .collect::<Option<Vec<u8>>>()
        .and_then(|v| v.try_into().ok())
        .ok_or("App 內部錯誤\u{1E}dac_hash is not 32 bytes of hex\u{1F}")?;
    if r.pending_creator().ok().flatten() == Some(h) {
        return Err("建立網路的節點不能忘記".into());
    }
    let entry = r.members().ok().and_then(|l| l.into_iter().find(|m| m.dac_pub_hash == h));
    if entry.as_ref().is_some_and(|m| m.state == MemberState::Approved) {
        // remove-member §3.6: another person's node is removed with the person (forgetting revokes nothing)
        return Err("這是別人的節點，請用「移除這個人」（只從清單忘記不會撤銷他已拿到的網路金鑰）".into());
    }
    let name = entry.map(|m| m.name).unwrap_or_default();
    let gone = netrec::forget_joining(&mut r, &h).map_err(|_| "這台節點不在「加入中」，沒有東西可以忘記".to_string())?;
    let want = r.netcfg().map(|c| c.country).unwrap_or_default();
    let mut st = persist_step(&r.base.net_id, netrec::encode(&r), record_gen);
    st.detail = match (gone.state, gone.prev_country) {
        // member-join §3: forgetting an approved node revokes nothing
        (MemberState::Approved, _) => format!("[JOIN_STATE] 已從本機清單移除 {name}（只從本機清單移除，不會撤銷這台已拿到的網路金鑰）"),
        (_, Some(p)) => format!("[JOIN_STATE] 已忘記加入中的節點 {name}；這台的國家可能仍是 {}（原本是 {}）", invite::display_name(&want), invite::display_name(&p)),
        (_, None) => format!("[JOIN_STATE] 已忘記加入中的節點 {name}"),
    };
    Ok(st)
}

pub(crate) struct Rec {
    pub(crate) device_id: String,
    owner_tag_key: [u8; 32],
    pub(crate) dac_der: Vec<u8>,
}

pub(crate) fn parse_record(plain: &[u8]) -> Result<Rec, String> {
    let v = cbor::decode(plain).map_err(|e| format!("手機裡的節點資料損壞\u{1E}{e}\u{1F}"))?;
    Ok(Rec {
        device_id: v.get(1).and_then(Value::as_text).ok_or("手機裡的節點資料損壞\u{1E}no device id\u{1F}")?.to_string(),
        owner_tag_key: v.get(5).and_then(Value::as_bytes).and_then(|b| b.try_into().ok()).ok_or("手機裡的節點資料損壞\u{1E}no owner_tag_key\u{1F}")?,
        dac_der: v.get(4).and_then(Value::as_bytes).ok_or("手機裡的節點資料損壞\u{1E}no DAC\u{1F}")?.to_vec(),
    })
}

/// #329 rotating identifier (329-rotating-id-plan.md §3.3): which of this phone's nodes an advert's Manufacturer Data
/// belongs to. Holds one key per node record, `adv_owner(key 6, device_id)`; the keys never leave Rust and are zeroed
/// on drop. A match is a hint for the order of login attempts only: the login itself is what verifies a node.
#[flutter_rust_bridge::frb(opaque)]
pub struct AdvResolver {
    keys: Vec<(String, [u8; 32])>,
}

impl AdvResolver {
    fn wipe(&mut self) {
        for (_, k) in &mut self.keys {
            k.fill(0);
        }
    }
}

/// One decoded node record -> (device id, adv_owner key), or none when it has no device id or no 32-byte key 6. The
/// record is wiped on every path before this returns (code review A M-1: the decoded tree holds copies of every
/// field, the keys included).
fn take_adv_key(v: &mut Value) -> Option<(String, [u8; 32])> {
    let k = match (v.get(1).and_then(Value::as_text), v.get(6).and_then(Value::as_bytes)) {
        (Some(id), Some(key)) if key.len() == 32 => Some((id.to_string(), batman_proto::kdf::adv_owner(key, id))),
        _ => None,
    };
    wipe_value(v);
    k
}

/// Zeroes every byte and text string of a decoded CBOR value, nested ones included (a text of zero bytes is valid
/// UTF-8). Used before a decoded record holding secrets is dropped.
fn wipe_value(v: &mut Value) {
    match v {
        Value::Bytes(b) => b.fill(0),
        // SAFETY: only zero bytes are written, which keeps the string valid UTF-8
        Value::Text(t) => unsafe { t.as_bytes_mut().fill(0) },
        Value::Array(a) => a.iter_mut().for_each(wipe_value),
        Value::Map(m) => m.iter_mut().for_each(|(k, x)| {
            wipe_value(k);
            wipe_value(x)
        }),
        Value::Tag(_, x) => wipe_value(x),
        _ => {}
    }
}

impl Drop for AdvResolver {
    fn drop(&mut self) {
        self.wipe();
    }
}

impl AdvResolver {
    /// From the opened node records. A record that does not parse, or has no device id or no 32-byte key 6, is left
    /// out (that node is found the old way).
    #[flutter_rust_bridge::frb(sync)]
    pub fn new(mut records: Vec<Vec<u8>>) -> AdvResolver {
        let mut keys = Vec::new();
        for plain in &records {
            let Ok(mut v) = cbor::decode(plain) else { continue };
            if let Some(k) = take_adv_key(&mut v) {
                keys.push(k);
            }
        }
        for plain in &mut records {
            plain.fill(0);
        }
        AdvResolver { keys }
    }

    /// `mfr`: the Manufacturer Data of one scan result as the BLE plugin gives it (company id, little-endian, then the
    /// data). The device id of the one record whose key gives the tag; none when the length is not 8, the company id
    /// is not ours, no record matches, or more than one does.
    #[flutter_rust_bridge::frb(sync)]
    pub fn resolve(&self, mfr: Vec<u8>) -> Option<String> {
        let m: &[u8; 8] = mfr.as_slice().try_into().ok()?;
        if u16::from_le_bytes([m[0], m[1]]) != batman_proto::kdf::ADV_CID {
            return None;
        }
        let (n, t) = ([m[2], m[3], m[4]], [m[5], m[6], m[7]]);
        let mut hit = None;
        for (id, k) in &self.keys {
            let want = batman_proto::kdf::adv_id_tag(k, &n);
            // all three bytes are compared, whatever the first one is
            if (want[0] ^ t[0]) | (want[1] ^ t[1]) | (want[2] ^ t[2]) == 0 {
                if hit.is_some() {
                    return None;
                }
                hit = Some(id);
            }
        }
        hit.cloned()
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OwnerKind {
    /// write `frames` to RX in order
    Write,
    /// Kotlin signs `sign_input` with the owner key, then `signed(der)`
    Sign,
    /// an owner session: `request_status` / `request_settings` may follow
    LoggedIn,
    /// the answer to a request: `detail` is display text
    Answer,
    /// over: `detail` says why (msg2 undecryptable = not this node / PSK not loaded yet — try the next one)
    Ended,
    /// make-network (§5.4): Kotlin signs `sign_input` (a COSE Sig_structure) with the ADMIN key, then `signed(der)`
    SignAdmin,
    /// make-network / join / confirm: seal `record` with `aad`, write it with store_write_cas(rel, expected_gen) (it
    /// lands at `generation` = expected_gen + 1, fsynced), then `net_persisted()` — or `persist_failed()` when the
    /// write fails. Nothing is sent before (§3: the net record lands before network/join)
    PersistNet,
    /// join (join2 §3.3-3): ask the user the question in `detail`, then `country_confirmed(yes)`
    ConfirmCountry,
    /// a join request (member-join §4 step 4): seal and write `record` at `rel` exactly like PersistNet
    PersistPend,
    /// a member's network record (member-join §4 steps 7c, 8): seal and write `record` at `rel` exactly like PersistNet
    PersistMnet,
    /// 「把新密碼送給節點」(remove-member §3.2): wait `wait_ms`, then `resume_update()`
    Wait,
    /// join a node of this network (remove-member §2.0 rule 2): it was removed before — ask the question in `detail`;
    /// yes = request_join_network again with `removed_confirmed`
    ConfirmRemoved,
}

pub struct OwnerStep {
    pub kind: OwnerKind,
    pub frames: Vec<Vec<u8>>,
    pub sign_input: Vec<u8>,
    pub detail: String,
    /// PersistNet: the plain net record (holds SAE / net_root: sealed by Kotlin, never shown), its path and AAD
    pub record: Vec<u8>,
    pub rel: String,
    pub generation: u64,
    pub aad: Vec<u8>,
    /// PersistNet: the generation the record must still have on disk (store_write_cas)
    pub expected_gen: u64,
    /// an Answer after a join was applied: poll `request_link_check` (join2 §3.3-7)
    pub poll_link: bool,
    /// an Answer carrying a code to hand over (invite / join request / approval, qr-object hex) and its SAS
    pub hex: String,
    pub sas: String,
    /// a join request that replaced an existing one of this network: verify the SAS again (member-join §3)
    pub renewed: bool,
    /// this Write carries network/leave: from here on a lost link means "outcome unknown", not "not sent"
    /// (254-app-leave v4.1 §3; Dart sets its sent mark only from this flag)
    pub sent: bool,
    /// an Answer: network/leave answered 0 (re-read the status page once, §2)
    pub left: bool,
    /// Wait: how long
    pub wait_ms: u64,
    /// an Answer after a join: the node is behind the phone's version — send the new secrets now (request_send_update,
    /// remove-member §3.5)
    pub send_update: bool,
    /// an Answer of `request_info`: the info body (CBOR) for the removal's version check (§2.4)
    pub info: Vec<u8>,
    /// an Answer to `request_sw`: the node answered; `sw_answer` hands it to the update (254-app-update §11). No text.
    pub sw: bool,
    /// 254-app-team-status §4.2: the duplicate-address line of an approval / removal ("" = none), shown in a dialog
    pub note: String,
    /// #329 T8: how the login phase ended, the loginflow `End` passed through unchanged (no decision here):
    /// 0 = not a login end, 1 = LoggedIn, 2 = Msg2Undecryptable, 3 = CertRejected, 4 = AuthRefused, 5 = Broken
    pub login_end: u8,
    /// login_end 4: the node's error code (EForbidden = owner key not accepted; others are not a verdict)
    pub login_code: u64,
    /// #329 PR 4 §2.1: the settings of a `settings/get` or `settings/set` answer that succeeded (None otherwise: an
    /// error answer, any other verb). The phone AP passphrase is never part of it (the node never sends it).
    pub settings: Option<SettingsView>,
    /// #255 owner reset (255-owner-reset.md §3.6): the Answer to `request_reset`. 0 = the record stays, `detail` is the
    /// line to show. Otherwise search for the node as unclaimed for this many seconds (`ResetProbe`); `detail` is the
    /// line to show when the search ends without proof. An OK is never proof by itself.
    pub reset_search_s: u64,
}

impl OwnerStep {
    pub(crate) fn new(kind: OwnerKind) -> OwnerStep {
        OwnerStep {
            kind,
            frames: vec![],
            sign_input: vec![],
            detail: String::new(),
            record: vec![],
            rel: String::new(),
            generation: 0,
            aad: vec![],
            expected_gen: 0,
            poll_link: false,
            hex: String::new(),
            sas: String::new(),
            renewed: false,
            sent: false,
            left: false,
            wait_ms: 0,
            send_update: false,
            info: vec![],
            sw: false,
            note: String::new(),
            login_end: 0,
            login_code: 0,
            settings: None,
            reset_search_s: 0,
        }
    }
    pub(crate) fn text(kind: OwnerKind, d: String) -> OwnerStep {
        OwnerStep { detail: d, ..OwnerStep::new(kind) }
    }
}

enum St {
    Login(Login),
    Conn { conn: Conn, asked: &'static str, op: Option<(&'static str, Value)> },
    /// make-network in flight (§5.4); `rec` once persisted (at generation `gen`); `applied` while the applied record
    /// is written; `resent` after the one NewNonce resend
    Join { join: Join, rec: Option<NetRec>, gen: u64, applied: bool, resent: bool },
    /// a second node joining (join2 §3.3); `mesh_id` for the texts; `member` = a member's own node (member-join §4-8)
    Join2 { flow: Join2, mesh_id: String, member: bool },
    /// 「把新密碼送給節點」 (remove-member §3.2)
    Update { flow: SendUpdate, member: bool },
    /// a software-update request in flight (254-app-update §11): `verb`; an owner-op keeps its `body` until signed
    /// (`nonce`: op/nonce is outstanding)
    SwUpdate { conn: Conn, verb: &'static str, body: Option<Value>, nonce: bool },
    Over,
}

#[flutter_rust_bridge::frb(opaque)]
pub struct OwnerSession {
    st: St,
    last4: String,
    owner_pub: [u8; 65],
    /// the node_cert verified at this login (dac_pub, ecdh_pub)
    node: Option<Verified>,
    /// the net record of the last make-network of this session and its generation on disk (`check_network`)
    made: Option<(NetRec, u64)>,
    /// the record a "confirm network" info read is for, and the generation it was read at
    confirm: Option<(NetRec, u64)>,
    /// a confirm-network write in flight: the record, its new generation and the line to show once written
    persist_then: Option<(NetRec, u64, String)>,
    /// seconds from the join reply to the outstanding link check
    link_secs: u64,
    /// this login's node_cert bytes (only after verify_pinned passed): a join request carries them
    node_cert_raw: Option<Vec<u8>>,
    /// a join request being made (member-join §4 step 4); the connection stays usable meanwhile
    joinreq: Option<JoinReqFlow>,
    /// the status page's two reads (member-join §8; status page v8.1 §2): the status answer or its error code
    page_status: Option<Result<Value, u64>>,
    /// #255 silence: what became of this session's last silence/enter or silence/exit (`silence_result`)
    silence: Option<SilenceLast>,
    /// #463: what the node said to the last `addr/repick`
    repick: Option<RepickResult>,
    /// the last send of new secrets ended with a switch the node answered with a reboot: seconds until it is back
    update_away: Option<u64>,
    page_info: Option<Value>,
    /// the last status-page read produced the shown verdict (false: E_RATE kept the earlier one)
    page_fresh: bool,
    /// the last status-page read was refused with E_RATE
    page_rate: bool,
    /// a leave whose reply was not 0: (sent, code) until its info read answers (254-app-leave v4.1 §3)
    leave: Option<(bool, Option<u64>)>,
    /// network/leave answered 0: the next status-page read cuts the k1 = 1 join sentence once (§2)
    after_left: bool,
    /// the shown status-page read is that one re-read
    page_cut_once: bool,
    /// remove-member §2.0 rule 2: the question for a node removed before (asked when join2 refuses RemovedBefore)
    removed_q: String,
    /// the node's answer to the last software-update request, until `sw_answer` takes it
    sw_reply: Option<Reply>,
    /// 254-app-team-status T-A8: the flow waiting for its fresh status read, and how many reads were made
    addr_pending: Option<(AddrThen, u32)>,
    /// #174 time/set: when its op/nonce went out and how many times it was asked again (round-trip guard, X6)
    ts: Option<(std::time::Instant, u32)>,
    /// tests: the op/nonce round trips (ms) the next time/set nonces take, in order
    #[cfg(test)]
    pub(crate) rtt_for_test: Vec<u64>,
}

/// What waits for the address read (254-app-team-status §4.2).
enum AddrThen {
    MakeNet(joinflow::Input),
    Join2 { inp: join2flow::Input, mesh_id: String, member: bool },
    JoinReq(JoinReqInput),
}

/// A record write step at any record path (PersistNet / PersistPend / PersistMnet): CAS from `expected_gen`, sealed
/// for `expected_gen + 1`.
pub(crate) fn persist_at(kind: OwnerKind, rel: String, record: Vec<u8>, expected_gen: u64) -> OwnerStep {
    let generation = expected_gen + 1;
    OwnerStep { record, aad: store::aad(&rel, generation), rel, generation, expected_gen, ..OwnerStep::new(kind) }
}

/// The status page's team section (254-app-team-status v2.4 §6); `visible` false = not shown (version N, or no read).
pub struct TeamView {
    pub visible: bool,
    pub title: String,
    /// the line above the cards (the one sentence when there are none), else ""
    pub only: String,
    /// one card per entry (a second, small line after a newline)
    pub cards: Vec<String>,
    pub note: String,
    /// address tails for the technical list
    pub tech: Vec<String>,
}

/// The status page (docs/design/254-app-status-page.md v8.1 §2): the verdict of the last status read and the lines
/// under it; every node string already passed through display_name + 64 characters. "" = no line.
pub struct StatusView {
    /// #255 impl §10 Q9 / #255 ⑦ (2026-12-04 owner): whether this node's identity keys are in a secure element,
    /// from the node_cert VERIFIED at this login (its form), never from a field the node reports. None = this phone
    /// has not verified a certificate for it, so it must say nothing rather than 「沒有」 — a net record keeps only
    /// `dac_pub_hash`, so the members list cannot know this about another phone's node.
    pub chip: Option<bool>,
    /// "grey" | "green" | "yellow" | "red"
    pub color: String,
    /// the §3 row label (logs / support)
    pub row: String,
    /// one plain sentence with what to do
    pub sentence: String,
    /// rows 3 / 4: 「隊員剛離開或關機時，這裡最多約 4 分鐘後才會改變」
    pub lag_note: String,
    /// the ⚠️ line
    pub warning: String,
    /// 329-takeover.md §1.3: the node's note (joined but CRIT), never together with [warning]; "" = none
    pub note: String,
    /// status key 1, -1 when unknown (the membership line: `status_membership_line`)
    pub node_state: i64,
    /// info key 10 (lowercase hex): the network the node is in; the app maps it to a local record's name
    pub net_id: String,
    /// info key 4 (our image version)
    pub version: String,
    /// the collapsed technical list
    pub tech: Vec<String>,
    /// false: this read was refused with E_RATE and the earlier verdict (and its read time) is kept
    pub fresh: bool,
    /// 「太快了，請稍等一秒」 after an E_RATE, else ""
    pub rate_note: String,
    /// info key 11 = true: the unfinished-change line (254-app-leave v4.1 §2), and whether it sits right under the
    /// verdict (key 10 absent)
    pub unfinished: String,
    pub unfinished_under_verdict: bool,
    /// the leave button shows (key 10, or status key 1 = 2, or key 11 true)
    pub can_leave: bool,
    /// #255: status key 12 says the node is in maintenance mode — the line the node page shows; "" = not (or not said)
    pub maint_note: String,
    /// #174 D8 (O2): the App sends the phone's time now, by itself (`request_time_set`); false for a node without key 14
    pub time_auto: bool,
    /// #174: the node page's time lines (status key 14 against the phone's clock); empty = nothing to say
    pub time_lines: Vec<String>,
    /// #255 radio silence (status key 16): None = the node did not say (older node, not the owner's session) — no
    /// switch is shown; Some(want) = where the switch stands
    pub silent: Option<bool>,
    /// key 16.2: the silence is not saved on the node (a reboot ends it)
    pub silent_unsaved: bool,
    /// key 16.3: it should be silent and the node cannot show that no radio is up
    pub silent_on_air: bool,
    /// #255 radio owner §8: where the node's last change stands (status key 10, `flow::op_state`): "pending" (it is
    /// being applied), "stuck" (S5′: it failed and so did the reboot that should have recovered it — the node needs a
    /// power cycle), "ok" | "isolated" | "failed", or "" (no such record, or not a fresh status answer).
    pub op: String,
    /// #463 (docs/design/463-address-plan-design-v3.md §4): status key 17, the node's address as its kernel has it
    /// (`statuspage::addr_of`); "" when the node did not say — the page then shows no address line, never a guess.
    pub addr: String,
}

/// What the node said to `addr/repick` (#463, `OwnerSession::repick_result`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RepickResult {
    /// the new node address (a node-zone address); "" = none taken
    pub addr: String,
    /// applied in this boot: the longest to wait for the node's own report, seconds (reply key 8); else -1
    pub apply_s: i64,
    /// applied by a reboot: the node's down window, seconds (`flow::reboot_away_s`); else -1
    pub reboot_s: i64,
}

/// `addr/repick`'s reply -> what the page needs.
fn repick_of(o: &Outcome) -> RepickResult {
    let Outcome::Ok(b) = o else { return RepickResult { addr: String::new(), apply_s: -1, reboot_s: -1 } };
    let addr = batman_proto::addr::repick_answer(b).unwrap_or_default();
    let apply_s = b.get(8).and_then(Value::as_uint).and_then(|v| i64::try_from(v.min(900)).ok()).unwrap_or(-1);
    let reboot_s = if apply_s < 0 { flow::reboot_away_s(b).and_then(|v| i64::try_from(v).ok()).unwrap_or(-1) } else { -1 };
    RepickResult { addr, apply_s, reboot_s }
}

/// The confirm sentence of 「換一個位址」 (#463 design v3 §4).
#[flutter_rust_bridge::frb(sync)]
pub fn repick_confirm() -> String {
    batman_proto::addr::REPICK_CONFIRM.to_string()
}

/// What became of the last `silence/enter` / `silence/exit` of this session (`OwnerSession::silence_result`).
pub struct SilenceResult {
    /// the line under the switch ("" = none), decided with the status read that followed the answer
    pub line: String,
    /// `silence/exit` accepted and applied in place: the longest to wait for its result, seconds; else -1
    pub apply_s: i64,
    /// `silence/exit` accepted and applied by a reboot: the node's down window, seconds; else -1
    pub reboot_s: i64,
    /// `silence/enter` accepted and the last read still says "on air": normal for `limit_s` seconds after the answer
    pub closing: bool,
}

/// The fixed words of the silence switch (batman-proto `silence`), for the page.
pub struct SilenceWords {
    pub confirm_title: String,
    pub confirm_body: String,
    pub confirm_maint: String,
    pub locked: String,
    pub closing: String,
    pub wifi_note: String,
    pub unsure: String,
    pub limit_s: u32,
}

#[flutter_rust_bridge::frb(sync)]
pub fn silence_words() -> SilenceWords {
    use batman_proto::silence as s;
    SilenceWords {
        confirm_title: s::CONFIRM_TITLE.into(),
        confirm_body: s::CONFIRM_BODY.into(),
        confirm_maint: s::CONFIRM_MAINT.into(),
        locked: s::LOCKED.into(),
        closing: s::CLOSING.into(),
        wifi_note: s::WIFI_NOTE.into(),
        unsure: s::UNSURE.into(),
        limit_s: s::ENTER_LIMIT_S as u32,
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum SilenceLast {
    Enter(batman_proto::silence::Enter),
    Exit(batman_proto::silence::Exit),
}

fn silence_last(verb: &str, sent: bool, code: Option<u64>, answer: Option<&Outcome>) -> SilenceLast {
    use batman_proto::silence as s;
    if verb == SILENCE_EXIT {
        SilenceLast::Exit(s::exit_outcome(sent, code, answer))
    } else {
        SilenceLast::Enter(s::enter_outcome(sent, code, answer))
    }
}

/// `fresh` / `st`: the last status-page read (`page_fresh`, `page_status`) — the caller reads the page after the answer.
pub(crate) fn silence_result_of(last: Option<SilenceLast>, fresh: bool, st: Option<&Result<Value, u64>>) -> SilenceResult {
    use batman_proto::silence::{Enter, Exit};
    let now = match (fresh, st) {
        (true, Some(Ok(b))) => statuspage::silence_of(statuspage::Answer::Body(b)),
        _ => None,
    };
    let mut r = SilenceResult { line: String::new(), apply_s: -1, reboot_s: -1, closing: false };
    match last {
        None => {}
        Some(SilenceLast::Enter(e)) => {
            r.line = e.text(now).unwrap_or_default();
            r.closing = matches!(e, Enter::Entered { .. }) && now.is_some_and(|s| s.want && s.on_air);
        }
        Some(SilenceLast::Exit(x)) => {
            r.line = x.text(now).unwrap_or_default();
            match x {
                Exit::Accepted(flow::Applied::InPlace { max_s }) => r.apply_s = i64::try_from(max_s).unwrap_or(-1),
                Exit::Accepted(flow::Applied::Reboot { down_s }) => r.reboot_s = i64::try_from(down_s).unwrap_or(-1),
                _ => {}
            }
        }
    }
    r
}

const LEAVE: &str = "network/leave";
/// #329 PR 4 §2.1: the owner-op whose write is marked `sent` besides the leave
const SETTINGS_SET: &str = "settings/set";
/// #255 owner reset: the owner-op that makes the node forget its owner (255-owner-reset.md)
const RESET: &str = "reset";
/// #174 D5: the phone's time (owner-op {1: unix_ms})
const TIME_SET: &str = "time/set";
const SILENCE_ENTER: &str = "silence/enter";
const SILENCE_EXIT: &str = "silence/exit";
/// #463 (docs/design/463-address-plan-design-v3.md §5.5): the owner re-picks the node's address (BLE only).
const ADDR_REPICK: &str = "addr/repick";

/// The Answer to a `reset`: the line, and how long to search for the node (0 = not at all).
fn reset_step(r: flow::Reset) -> OwnerStep {
    OwnerStep { reset_search_s: r.needs_probe().unwrap_or(0), ..OwnerStep::text(OwnerKind::Answer, r.text()) }
}

/// leave v4.1 §3: the info read after a leave that did not answer 0 (an unwritable request answers right away)
fn leave_info(conn: &mut Conn, asked: &mut &'static str, sent: bool, code: Option<u64>) -> OwnerStep {
    match conn.request("info", Value::Map(vec![])) {
        Ok((_, f)) => {
            *asked = "info-leave";
            OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) }
        }
        Err(_) => OwnerStep::text(OwnerKind::Answer, flow::leave_outcome(sent, code, None).text()),
    }
}

/// The leave dialog (254-app-leave v4.1 §2): [title, body]. `net_id`: the page's last info key 10 ("" = unknown);
/// `admin_applied` / `member_entry`: this phone has `net/<net_id>` APPLIED / `mnet/<net_id>` with its own-node entry.
#[flutter_rust_bridge::frb(sync)]
pub fn leave_confirm_text(last4: String, net_id: String, admin_applied: bool, member_entry: bool) -> Vec<String> {
    let (t, b) = flow::leave_confirm(&last4, !net_id.is_empty(), admin_applied, member_entry);
    vec![t, b]
}

const RATE_NOTE: &str = "太快了，請稍等一秒";

/// §2-3: the membership line for status key 1 (`node_state`, -1 unknown), info key 10 (`net_id`, "" when not read) and
/// the name of this phone's record for that network (None: no record matches).
#[flutter_rust_bridge::frb(sync)]
pub fn status_membership_line(node_state: i64, net_id: String, name: Option<String>) -> String {
    statuspage::membership_line(u64::try_from(node_state).ok(), !net_id.is_empty(), name.as_deref())
}

/// A PersistNet step for the net record (netrec: the plain CBOR holds SAE / net_root; sealed by Kotlin, never shown):
/// written by CAS from `expected_gen`, sealed for `expected_gen + 1`.
fn persist_step(net_id: &[u8; 16], record: Vec<u8>, expected_gen: u64) -> OwnerStep {
    let rel = format!("net/{}", nodecert::hex_lower(net_id));
    let generation = expected_gen + 1;
    OwnerStep { record, aad: store::aad(&rel, generation), rel, generation, expected_gen, ..OwnerStep::new(OwnerKind::PersistNet) }
}

// Display text (#254 app): plain Traditional Chinese for a non-technical user; protocol codes stay in parentheses for
// support. An answer's `detail` may start with one ASCII log marker "[TAG] " (NET_MADE, NET_STATE, SSH_DONE, REQ_FAIL)
// that Dart keeps in logcat and strips from the screen. No text ever carries a secret.

const NOT_LOGGED_IN: &str = "還沒連線到節點";
const NO_NETWORK: &str = "這次連線還沒有建立過網路";
const NET_DAMAGED: &str = "手機裡的網路資料損壞";
/// member-join review A-m3: one thing at a time on a session while a join request is being made
const JOINREQ_BUSY: &str = "申請還在進行中，請等它完成";
/// 254-app-team-status T-A8 (code review A-m1): a flow waits for its address read (an E_RATE wait included)
const ADDR_BUSY: &str = "正在讀這台節點的狀態，請稍等再試";

fn net_made_text(r: &joinflow::NetRecord) -> String {
    format!("[NET_MADE] 網路已建立：網路代號 {}，頻道 {}（{} MHz）", r.mesh_id, r.channel, r.bw)
}

/// Why a login attempt ended (logged; a msg2 that does not decrypt just means "try the next nearby node").
/// #329 T8: the loginflow end as (kind, code) for NodeLink; see OwnerStep::login_end.
fn login_end_kind(e: &End) -> (u8, u64) {
    match e {
        End::LoggedIn => (1, 0),
        End::Msg2Undecryptable => (2, 0),
        End::CertRejected(_) => (3, 0),
        End::AuthRefused(Outcome::Err { code, .. }) => (4, *code),
        End::AuthRefused(Outcome::Ok(_)) => (4, 0),
        // id/prove not answered (busy / quota): a refusal with its code, like auth/owner's — never kind 3
        End::ProveRefused(Outcome::Err { code, .. }) => (4, *code),
        End::ProveRefused(Outcome::Ok(_)) => (4, 0),
        End::Broken(_) => (5, 0),
    }
}

fn login_end_text(e: &End) -> String {
    match e {
        End::LoggedIn => "已登入".into(),
        End::Msg2Undecryptable => "不是這台節點（或節點剛認領完還沒準備好）".into(),
        End::CertRejected(c) => format!("節點的身分證明和手機記錄的不同，已中斷\u{1E}CertRejected: {c:?}\u{1F}"),
        End::AuthRefused(o) => format!("節點拒絕登入\u{1E}AuthRefused: {o:?}\u{1F}"),
        End::ProveRefused(o) => format!("節點現在忙碌，請再試一次\u{1E}ProveRefused: {o:?}\u{1F}"),
        End::Broken(s) => format!("連線出錯\u{1E}{s}\u{1F}"),
    }
}

fn join_state_text(s: &JoinState) -> String {
    match s {
        JoinState::Applied { save_pending: false } => "網路：已套用，節點已加入網路".into(),
        JoinState::Applied { save_pending: true } => "網路：已套用（節點下次重新開機時會完成存檔）".into(),
        JoinState::InProgress => "網路：還在設定中，請一分鐘後再按「檢查網路」".into(),
        JoinState::NotApplied => "網路：沒有套用（或已還原），可以再建立一次同一個網路".into(),
        JoinState::OtherNetwork => "網路：這台節點已經在「另一個」網路裡，已停止".into(),
        JoinState::Unknown => "網路：目前還無法確定，請稍後再按「檢查網路」".into(),
    }
}

fn confirm_text(c: &Confirm) -> String {
    let save = |p: &bool| if *p { "；存檔要等這台節點下次開機才完成" } else { "" };
    match c {
        Confirm::Upgraded { save_pending } => format!("[NET_STATE] 網路已確認：手機紀錄改為「已建立」{}", save(save_pending)),
        Confirm::Already { save_pending } => format!("[NET_STATE] 網路已確認（手機紀錄本來就是「已建立」）{}", save(save_pending)),
        Confirm::OtherVersion => "[NET_STATE] 節點上的網路版本和手機紀錄不同，紀錄沒有改變".into(),
        Confirm::NoChange(s) => format!("[NET_STATE] {}（手機紀錄沒有改變）", join_state_text(s)),
    }
}

fn country_question(have: &str, want: &str) -> String {
    format!("[COUNTRY] 這台的國家是 {}，要改成 {} 才能加入。要改嗎？", invite::display_name(have), invite::display_name(want))
}

const LATER: &str = "稍後在這台按「加入網路」";

/// How a join of this node (join2 §3.3) ended, in words. Never a secret: the inputs are codes, countries and names.
fn join2_text(e: &join2flow::End, mesh_id: &str, last4: &str) -> String {
    use join2flow::End as E;
    let fail = "[REQ_FAIL] 加入網路沒有成功：";
    match e {
        E::Refused(Pre::Record) => format!("{fail}{NET_DAMAGED}"),
        E::Refused(Pre::NotApplied) => format!("{fail}這個網路還沒確認建立完成，請先在建立網路的節點按「檢查網路」"),
        E::Refused(Pre::NotVerified) => format!("{fail}這次連線沒有驗證過節點身分，請重新連線"),
        E::Refused(Pre::NotAdmin) => format!("{fail}這個網路不是這支手機建立的（手機不是它的隊長）"),
        E::Refused(Pre::Full) => format!("{fail}這個網路已經有 {} 台節點（App 目前的上限）", netrec::MAX_MEMBERS),
        E::Refused(Pre::NoEntry) => format!("{fail}需要新的邀請"),
        E::Refused(Pre::NotThisNode) => format!("{fail}這份網路資料是給另一台節點的"),
        E::Refused(Pre::RemovedBefore) => format!("{fail}這台之前被排除過，需要你確認"),
        E::Applied { country_unverified, save_pending } => format!(
            "[JOINED] 已套用：節點 …{last4} 已加入網路 {mesh_id}{}{}",
            if *save_pending { "（存檔要等這台節點下次開機才完成）" } else { "" },
            if *country_unverified { "；國家未驗證（這台節點的軟體還不能回報國家）" } else { "" }
        ),
        E::Declined { have, want } => format!("[COUNTRY] 已取消：這台的國家仍是 {}，沒有加入網路（這個網路用 {}）", invite::display_name(have), invite::display_name(want)),
        E::CountryRefused { code, reason } => {
            let why = reason_text(&Value::Map(vec![(Value::Uint(2), Value::Uint(*reason))])).unwrap_or_default();
            format!("{fail}節點不讓改國家：{why}\u{1E}代碼 {code}，原因 {reason}\u{1F}，沒有改動任何東西")
        }
        E::SettingsError(o) => match o {
            Outcome::Err { code, detail } => {
                let why = reason_text(detail).unwrap_or_else(|| code_text(*code).into());
                let reason = detail.get(2).and_then(Value::as_uint).map(|r| format!("，原因 {r}")).unwrap_or_default();
                format!("{fail}讀不到這台的國家：{why}\u{1E}代碼 {code}{reason}\u{1F}")
            }
            Outcome::Ok(_) => format!("{fail}讀不到這台的國家（節點的設定裡沒有國家）"),
        },
        E::Joining(Keep::Unclear7) => format!("[JOIN_STATE] 結果不明（節點可能正在更新或連線中斷），{LATER}"),
        E::Joining(Keep::Unclear) => format!("[JOIN_STATE] 結果不明（節點可能還在處理），{LATER}"),
        E::Joining(Keep::CountryUnknown) => format!("[COUNTRY] 國家狀態不明，{LATER}"),
        E::Joining(Keep::TwiceRefused) => format!("[JOIN_STATE] 節點連續兩次拒絕\u{1E}代碼 3\u{1F}，不會再送；{LATER}"),
        E::Joining(Keep::NonceRefused(c)) => format!("[JOIN_STATE] 還沒送出：節點拒絕準備操作\u{1E}代碼 {c}\u{1F}，{LATER}"),
        E::Failed(f, r) => {
            let head = match f {
                Fail::Rejected => "節點不接受這份網路設定\u{1E}回覆碼 4\u{1F}".to_string(),
                Fail::OtherNetwork => "這台已在別的網路".to_string(),
                Fail::NotApplied(c) => format!(
                    "節點沒有套用這個網路\u{1E}回覆碼 {c}\u{1F}。常見原因：國家或頻道不合、無線電被關、手動改過網路設定、節點剛更新完還沒穩定"
                ),
                Fail::NotSent(c) => format!("還沒送出：節點拒絕準備操作\u{1E}代碼 {c}\u{1F}"),
            };
            let tail = match r {
                Revert::NoChange => String::new(),
                Revert::Reverted { country } => format!("；國家已改回 {}", invite::display_name(country)),
                Revert::NotReverted { now, was } => {
                    format!("；國家可能仍是 {}，原本是 {}，未能改回；{LATER}或手動改回", invite::display_name(now), invite::display_name(was))
                }
            };
            format!("[JOIN_STATE] {head}{tail}")
        }
        E::AdminSignFailed => format!(
            "{fail}手機的管理者金鑰無法簽章，沒有寫入、沒有改國家、也沒有送出。若 App 重裝過，這支手機不能再加節點；新建網路會讓整隊分成兩個網路，舊節點要重燒"
        ),
        E::PersistFailed { applied: false, error: None } => format!("[REQ_FAIL] {STALE_RECORD}"),
        E::PersistFailed { applied: true, error: None } => {
            format!("[REQ_FAIL] {STALE_RECORD}（節點已套用；重新開啟後在這台按「加入網路」就會補上紀錄）")
        }
        E::PersistFailed { applied: false, error: Some(why) } => format!("[REQ_FAIL] 手機儲存失敗\u{1E}{why}\u{1F}"),
        E::PersistFailed { applied: true, error: Some(why) } => {
            format!("[REQ_FAIL] 節點已套用，手機紀錄沒存好（手機儲存失敗\u{1E}{why}\u{1F}），請在這台按「加入網路」補上紀錄")
        }
        E::Broken(e) => format!("[REQ_FAIL] 加入網路中斷\u{1E}{e}\u{1F}"),
    }
}

/// A member's own node joining (member-join §4 step 8): as join2, except what is only the member's.
fn member_join_text(e: &join2flow::End, mesh_id: &str, last4: &str) -> String {
    use join2flow::End as E;
    let fail = "[REQ_FAIL] 加入網路沒有成功：";
    match e {
        E::Refused(Pre::NoEntry) => format!("{fail}需要新的邀請（手機裡已沒有這台節點的加入資料）"),
        E::Refused(Pre::NotThisNode) => format!("{fail}這份網路資料是給另一台節點的"),
        // a definite failure that dropped key 7 (country back, or never changed): a new invite is needed. NotSent
        // puts the entry back (join2flow after_fail): a plain retry works
        E::Failed(f, r @ (Revert::Reverted { .. } | Revert::NoChange)) if !matches!(f, Fail::NotSent(_)) => {
            let t = join2_text(&E::Failed(f.clone(), r.clone()), mesh_id, last4);
            format!("{t}；需要新的邀請")
        }
        e => join2_text(e, mesh_id, last4),
    }
}

fn link_text(s: &flow::LinkState) -> String {
    match s {
        flow::LinkState::Connected { .. } => "[CONNECTED] 已連上隊伍網路".into(),
        flow::LinkState::NotYet => "[JOINED] 已套用，還沒看到其他隊員（請確認其他節點已開機、在範圍內）".into(),
        flow::LinkState::Unknown => "[JOINED] 已套用，連線狀態未知".into(),
    }
}

fn status_text(b: &Value) -> String {
    match status::decode_owner(b) {
        Ok(t) => t,
        Err(e) => format!("看不懂節點回傳的狀態：{e}"),
    }
}

/// What the user asked for, in words (a wire verb or an internal tag).
fn verb_text(verb: &str) -> String {
    match verb {
        "status" => "查看狀態".into(),
        "settings/get" => "查看設定".into(),
        "settings/set" => "更改設定".into(),
        "ssh_keys/set" => "設定 SSH 金鑰".into(),
        "info" | "info-net" => "檢查網路".into(),
        "info-confirm" => "檢查網路".into(),
        "status-page" | "info-page" => "查看狀態".into(),
        "status-link" => "查看連線狀態".into(),
        "network/leave" => "離開網路".into(),
        "reset" => "恢復出廠".into(),
        "network/join" => "建立網路".into(),
        "op/nonce" => "準備操作".into(),
        "time/set" => "校正時間".into(),
        "silence/enter" | "silence/exit" => "無線電靜默".into(),
        "addr/repick" => "換位址".into(),
        v => format!("操作\u{1E}{v}\u{1F}"),
    }
}

/// An error body's reason-code (CDDL; 254-p3-impl §3.1-8): E_UNSUPPORTED {1: verb, 2: reason} / E_REJECTED {2: reason}.
/// Only the code and its meaning: an error body never echoes the request. None when there is no reason-code.
fn reason_text(detail: &Value) -> Option<String> {
    Some(match detail.get(2).and_then(Value::as_uint)? {
        7 => "這台節點沒有這個設定項目".into(),
        13 => "節點不接受這個值，仍保留原本的設定".into(),
        14 => "要先讓節點離開網路才能改國家".into(),
        20 => "這是舊版節點，它的無線電不由 App 管理".into(),
        r => format!("節點拒絕了\u{1E}原因 {r}\u{1F}"),
    })
}

/// The meaning of a protocol error code (S/provd/session.go:39-50; flow.rs).
fn code_text(code: u64) -> &'static str {
    match code {
        flow::E_FORBIDDEN => "節點拒絕了這個操作",
        flow::E_BAD_OBJECT => "要求的格式不對（App 的問題，請回報）",
        flow::E_UNSUPPORTED => "這台節點的軟體還不支援這個功能",
        flow::E_REJECTED => "節點不接受這個值",
        flow::E_RATE => "嘗試太多次，請稍後再試",
        flow::E_LOCK_INCOMPLETE => "節點還沒準備好，請稍後再試",
        _ => "節點回報錯誤",
    }
}

/// One error answer as a line: what failed, why, then the codes (and the verb the node named) for support.
fn error_text(asked: &str, code: u64, detail: &Value) -> String {
    // 329-sshkeys-cut §3.4: reason 25 = ssh_keys/set not known to be persisted. Not 「沒有成功」: part of it may already
    // be in place, and sending the same set again finishes it (the node replaces the whole set).
    if asked == "ssh_keys/set" && detail.get(2).and_then(Value::as_uint) == Some(25) {
        return format!("[REQ_FAIL] 設定 SSH 金鑰結果不明 — 可能只套用了一部分，可以再送一次同一組（會整組取代）\u{1E}代碼 {code}，原因 25\u{1F}");
    }
    let why = reason_text(detail).unwrap_or_else(|| code_text(code).into());
    let reason = detail.get(2).and_then(Value::as_uint).map(|r| format!("，原因 {r}")).unwrap_or_default();
    let verb = detail.get(1).and_then(Value::as_text).map(|v| format!("，{}", statuspage::shown(v))).unwrap_or_default();
    // #255 §10b: a settings/set the node refuses because it is busy has its own mark; the page then looks whether the
    // node is applying another change and waits for it without a sentence (`settings_pages.dart` setBusyMark)
    let mark = if asked == SETTINGS_SET && code == flow::E_BUSY { "[SET_BUSY]" } else { "[REQ_FAIL]" };
    format!("{mark} {}沒有成功：{why}\u{1E}代碼 {code}{reason}{verb}\u{1F}", verb_text(asked))
}

/// A whitelist of fields (no passphrase); #329 PR 6 D3: every node string through `statuspage::shown` (a compromised
/// node cannot put line breaks or direction marks on the 「查看節點設定」 page).
fn settings_text(b: &Value) -> String {
    let mut out = vec![];
    let text = |v: Option<&Value>| v.and_then(Value::as_text).map(statuspage::shown);
    if let Some(n) = text(b.get(1)) {
        out.push(format!("名稱 {n}"));
    }
    if let Some(c) = text(b.get(2)) {
        out.push(format!("國家 {c}"));
    }
    if let Some(h) = b.get(10) {
        let ch = h.get(1).and_then(Value::as_uint).map(|c| c.to_string()).unwrap_or("?".into());
        let bw = h.get(2).and_then(Value::as_uint).map(|c| format!("（{c} MHz）")).unwrap_or_default();
        out.push(format!("HaLow 無線電 頻道 {ch}{bw}"));
    }
    if let Some(s) = text(b.get(20).and_then(|a| a.get(1))) {
        out.push(format!("給手機連的 Wi-Fi「{s}」"));
    }
    if out.is_empty() { "（讀不到任何設定）".into() } else { out.join("，") }
}

/// #329 PR 4 §2.1: the settings a page shows as current values. Every string passed through `statuspage::shown`
/// (display_name + 64 characters: a node string, plan §5); a missing value is "" / -1. `read` = false: the answer was an
/// empty map (the node's settings cache was unreadable, settingsset.go settingsAfterSet) or carried no setting at all.
/// No passphrase (the node never sends one, 254-p3-impl §3.3).
/// `reboot_s`: a #255 node writes a settings change to its record and applies it at a reboot; its answer to
/// settings/set is then {4: op, 5: seconds until the reboot, 6: expected downtime} with no setting in it
/// (sl3verbs.go openReply). -1 = the answer announced no reboot. Such an answer is `read` = false: before this, its
/// non-empty map was taken for a read with every value empty (bench, 2026-12-05: 「手機請用新的名稱「」」).
#[derive(Debug, Clone, PartialEq)]
pub struct SettingsView {
    pub read: bool,
    pub reboot_s: i64,
    /// #255 radio owner §10b: the node applies the change in place, no reboot (its answer is {4, 6, 8} without key 5,
    /// `flow::applied`). The seconds a result may take before the node counts as stuck; -1 = not such an answer.
    /// Like the reboot answer it is `read` = false: the page reads the values back once status says it is done.
    pub apply_s: i64,
    /// #255 §10b: the countdown of a reboot. A reboot answer (key 5): seconds until the node is expected back, key 5
    /// + key 6 (`flow::down_window_s`). An in-place answer: the window of the fallback reboot (key 6, bounded), the
    /// last part of `apply_s`. -1 = neither answer.
    pub down_s: i64,
    pub name: String,
    pub country: String,
    pub channel: i64,
    pub bw_mhz: i64,
    pub ap_ssid: String,
}

fn settings_view(b: &Value) -> SettingsView {
    let text = |v: Option<&Value>| v.and_then(Value::as_text).map(statuspage::shown).unwrap_or_default();
    let num = |v: Option<&Value>| v.and_then(Value::as_uint).and_then(|n| i64::try_from(n).ok()).unwrap_or(-1);
    let halow = b.get(10);
    let apply_s = match (b.get(4), flow::applied(b)) {
        (Some(_), flow::Applied::InPlace { max_s }) => i64::try_from(max_s).unwrap_or(-1),
        _ => -1,
    };
    SettingsView {
        read: [1, 2, 10, 20].iter().any(|k| b.get(*k).is_some()),
        reboot_s: if b.get(4).is_some() { num(b.get(5)) } else { -1 },
        apply_s,
        down_s: match (b.get(4), flow::applied(b)) {
            (None, _) => -1,
            // key 5 comes from the node: not a uint -> no countdown (as `reboot_s`); bounded like the window itself,
            // so a wrong or hostile value cannot keep the node's reset closed for hours (at most 2 x 600 s)
            (_, flow::Applied::Reboot { .. }) => flow::reboot_away_s(b).and_then(|s| i64::try_from(s).ok()).unwrap_or(-1),
            (_, flow::Applied::InPlace { max_s }) => i64::try_from(flow::down_window_s(b).min(max_s)).unwrap_or(-1),
        },
        name: text(b.get(1)),
        country: text(b.get(2)),
        channel: num(halow.and_then(|h| h.get(1))),
        bw_mhz: num(halow.and_then(|h| h.get(2))),
        ap_ssid: text(b.get(20).and_then(|a| a.get(1))),
    }
}

impl OwnerSession {
    /// Login to the node of this (opened) node record; the first step is the msg1 frames.
    #[flutter_rust_bridge::frb(sync)]
    pub fn start(record_plain: Vec<u8>, owner_pub: Vec<u8>, frame_limit: u32) -> Result<(OwnerSession, OwnerStep), String> {
        let r = parse_record(&record_plain)?;
        let op: [u8; 65] = owner_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}owner_pub is not 65 bytes\u{1F}")?;
        let nr = NodeRecord { device_id: &r.device_id, owner_tag_key: &r.owner_tag_key, pinned_dac_der: &r.dac_der, owner_pub: &op };
        let (login, a) = Login::start(&nr, frame_limit as usize);
        let last4 = r.device_id[r.device_id.len().saturating_sub(4)..].to_string();
        let mut s = OwnerSession {
            st: St::Login(login),
            last4,
            owner_pub: op,
            node: None,
            made: None,
            confirm: None,
            persist_then: None,
            link_secs: 0,
            node_cert_raw: None,
            joinreq: None,
            page_status: None,
            silence: None,
            repick: None,
            update_away: None,
            page_info: None,
            page_fresh: false,
            page_rate: false,
            leave: None,
            after_left: false,
            page_cut_once: false,
            removed_q: String::new(),
            addr_pending: None,
            ts: None,
            #[cfg(test)]
            rtt_for_test: vec![],
            sw_reply: None,
        };
        let step = s.login_step(Some(a)).ok_or("App 內部錯誤\u{1E}no first step\u{1F}")?;
        Ok((s, step))
    }

    #[flutter_rust_bridge::frb(sync)]
    pub fn last4(&self) -> String {
        self.last4.clone()
    }

    #[flutter_rust_bridge::frb(sync)]
    pub fn signed(&mut self, der: Vec<u8>) -> Option<OwnerStep> {
        if let Some(f) = &mut self.joinreq {
            let a = f.signed(&der);
            return self.joinreq_step(a);
        }
        if let St::Join { join, .. } = &mut self.st {
            let a = join.signed(&der);
            return self.join_step(a);
        }
        if let St::Join2 { flow, .. } = &mut self.st {
            let a = flow.signed(&der);
            return self.join2_step(a);
        }
        if let St::Update { flow, .. } = &mut self.st {
            let a = flow.signed(&der);
            return self.update_step(a);
        }
        if let St::SwUpdate { .. } = &self.st {
            return Some(self.sw_signed(&der));
        }
        if let St::Conn { conn, asked, op } = &mut self.st {
            // the owner-op signature: the operation goes out with key 31 = {1: verb, 2: sig}
            let (verb, body) = op.take()?;
            let raw = match sig::der_to_raw_low_s(&der) {
                Ok(r) => r,
                // leave v4.1 §3: a signature failure is "not sent" — read info only to pick the wording
                Err(_) if verb == LEAVE => {
                    self.leave = Some((false, None));
                    return Some(leave_info(conn, asked, false, None));
                }
                // owner reset §3.6: a signature failure is "not sent": nothing happened, no search
                Err(_) if verb == RESET => return Some(reset_step(flow::reset_outcome(false, None, None))),
                Err(_) if verb == SILENCE_ENTER || verb == SILENCE_EXIT => {
                    let last = silence_last(verb, false, None, None);
                    self.silence = Some(last);
                    return Some(OwnerStep::text(OwnerKind::Answer, silence_result_of(Some(last), false, None).line));
                }
                Err(e) => return Some(OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] {}沒有成功：手機簽章出錯\u{1E}{e:?}\u{1F}", verb_text(verb)))),
            };
            let req = sig::with_owner_op(&body, verb, &raw).map_err(|e| format!("{e:?}")).and_then(|b| conn.request(verb, b).map_err(|e| format!("{e:?}")));
            return Some(match req {
                Ok((_, f)) => {
                    *asked = verb;
                    // #329 PR 4 §2.1 (a): a settings/set write may change the node too: a lost link after it is "outcome unknown"
                    // owner reset §3.6: after this write a lost link is "no reply" — the node may have committed
                    OwnerStep { frames: f, sent: verb == LEAVE || verb == SETTINGS_SET || verb == RESET || verb == TIME_SET || verb == SILENCE_ENTER || verb == SILENCE_EXIT || verb == ADDR_REPICK, ..OwnerStep::new(OwnerKind::Write) }
                }
                Err(e) => OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] {}沒有成功：送不出去\u{1E}{e}\u{1F}", verb_text(verb))),
            });
        }
        let a = match &mut self.st {
            St::Login(l) => l.signed(&der),
            _ => None,
        };
        self.login_step(a)
    }

    /// `ssh_keys/set` {1: [lines]} (an owner-op; P2): the node keeps every line it did not add for an app, so this adds
    /// (or replaces the app-added) keys. op/nonce goes out first; its answer becomes a Sign step.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_ssh_keys(&mut self, lines: Vec<String>) -> Result<OwnerStep, String> {
        self.owner_op("ssh_keys/set", Value::Map(vec![(Value::Uint(1), Value::Array(lines.into_iter().map(Value::Text).collect()))]))
    }

    /// `settings/set` {2: country} (an owner-op; 254-p3-impl §3.3): only while not in a network (else reason 14).
    /// The answer is the applied settings.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_set_country(&mut self, country: String) -> Result<OwnerStep, String> {
        self.owner_op(SETTINGS_SET, Value::Map(vec![(Value::Uint(2), Value::Text(country))]))
    }

    /// `settings/set` {20: {1: ssid, 2: passphrase}} (an owner-op; §3.3): the phone AP. The passphrase stays in here
    /// and in the encrypted request; it is never part of a step's text.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_set_ap(&mut self, ssid: String, passphrase: String) -> Result<OwnerStep, String> {
        let ap = Value::Map(vec![(Value::Uint(1), Value::Text(ssid)), (Value::Uint(2), Value::Text(passphrase))]);
        self.owner_op(SETTINGS_SET, Value::Map(vec![(Value::Uint(20), ap)]))
    }

    /// 「離開網路」(254-app-leave v4.1 §3): the owner-op `network/leave` {}; a reply other than 0 (and a refused op/nonce or a
    /// failed signature) reads info and answers with `flow::leave_outcome`. Phone records are never written.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_leave_network(&mut self) -> Result<OwnerStep, String> {
        self.leave = None;
        self.owner_op(LEAVE, Value::Map(vec![]))
    }

    /// 「恢復出廠設定」 (255-owner-reset.md §3.6): the owner-op `reset` {}. The Answer carries `reset_search_s`; the
    /// phone's node record is never written or removed here (that happens only after `ResetProbe` proved the node).
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_reset(&mut self) -> Result<OwnerStep, String> {
        self.owner_op(RESET, Value::Map(vec![]))
    }

    /// The silence switch (#255 silence design v3 §5.4, §5.5): the owner-op `silence/enter` (on) or `silence/exit`
    /// (off), no arguments. The Answer's text is only the line known at once; the page reads the status again and then
    /// asks `silence_result`. The switch itself is never set from here: it shows `StatusView.silent`.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_silence(&mut self, silent: bool) -> Result<OwnerStep, String> {
        self.silence = None;
        self.owner_op(if silent { SILENCE_ENTER } else { SILENCE_EXIT }, Value::Map(vec![]))
    }

    /// #255 radio owner design v3 §10b: the last `request_send_update` ended 「已收下新密碼」 and the node said it
    /// reboots to change over — seconds until it is expected back (bounded, `flow::reboot_away_s`), for the countdown.
    /// -1: no reboot was announced (the node changes over in place), or the send did not end that way.
    #[flutter_rust_bridge::frb(sync)]
    pub fn update_away_s(&self) -> i64 {
        self.update_away.and_then(|s| i64::try_from(s).ok()).unwrap_or(-1)
    }

    /// #463 「換一個位址」 (design v3 §5.5): the owner-op `addr/repick`, no arguments, never re-sent. The answer's text
    /// is the line to show; `repick_result` says which address the node took and how long to wait for it. The result
    /// is the status read-back (`StatusView.addr`), never the reply.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_repick(&mut self) -> Result<OwnerStep, String> {
        self.repick = None;
        self.owner_op(ADDR_REPICK, Value::Map(vec![]))
    }

    /// What the node said to the last `request_repick` (empty address = no address taken).
    #[flutter_rust_bridge::frb(sync)]
    pub fn repick_result(&self) -> RepickResult {
        self.repick.clone().unwrap_or(RepickResult { addr: String::new(), apply_s: -1, reboot_s: -1 })
    }

    /// What became of the last `request_silence`, read against the last status-page read (ask for the page first).
    #[flutter_rust_bridge::frb(sync)]
    pub fn silence_result(&self) -> SilenceResult {
        silence_result_of(self.silence, self.page_fresh, self.page_status.as_ref())
    }

    /// 「校正時間」 (#174 D5, D8): the owner-op `time/set` {1: the phone's unix ms}, stamped now (before op/nonce). The App
    /// calls it by itself when `StatusView.time_auto` says so (O2), or on the button. A slow op/nonce is asked again.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_time_set(&mut self) -> Result<OwnerStep, String> {
        self.ts = Some((std::time::Instant::now(), 0));
        self.owner_op(TIME_SET, phone_time_body())
    }

    /// An owner-op: op/nonce goes out first; its answer becomes a Sign step, `signed` sends the operation with key 31.
    fn owner_op(&mut self, verb: &'static str, body: Value) -> Result<OwnerStep, String> {
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        match &mut self.st {
            St::Conn { conn, asked, op } => {
                let (_, f) = conn.request("op/nonce", Value::Map(vec![])).map_err(|e| format!("{e:?}"))?;
                *asked = "op/nonce";
                *op = Some((verb, body));
                Ok(OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) })
            }
            _ => Err(NOT_LOGGED_IN.into()),
        }
    }

    #[flutter_rust_bridge::frb(sync)]
    pub fn on_frame(&mut self, frame: Vec<u8>) -> Option<OwnerStep> {
        if let St::Join { join, .. } = &mut self.st {
            let a = join.on_frame(&frame);
            return self.join_step(a);
        }
        if let St::Join2 { flow, .. } = &mut self.st {
            let a = flow.on_frame(&frame);
            return self.join2_step(a);
        }
        if let St::Update { flow, .. } = &mut self.st {
            let a = flow.on_frame(&frame);
            return self.update_step(a);
        }
        if let St::SwUpdate { .. } = &self.st {
            return self.sw_frame(&frame);
        }
        match &mut self.st {
            St::Login(l) => {
                let a = l.on_frame(&frame);
                self.login_step(a)
            }
            St::Conn { conn, asked, op } => match conn.on_frame(&frame) {
                Ok(None) => None,
                Ok(Some(Outcome::Err { code, .. })) if *asked == "op/nonce" && matches!(op, Some((LEAVE, _))) => {
                    // leave v4.1 §3: refused before network/leave went out — not sent
                    *op = None;
                    self.leave = Some((false, Some(code)));
                    Some(leave_info(conn, asked, false, Some(code)))
                }
                Ok(Some(Outcome::Err { code, .. })) if *asked == "op/nonce" && matches!(op, Some((SILENCE_ENTER | SILENCE_EXIT, _))) => {
                    // refused before the request went out: not sent, nothing happened on the node
                    let verb = op.take().map(|(v, _)| v).unwrap_or(SILENCE_ENTER);
                    *asked = "";
                    let last = silence_last(verb, false, Some(code), None);
                    self.silence = Some(last);
                    Some(OwnerStep::text(OwnerKind::Answer, silence_result_of(Some(last), false, None).line))
                }
                Ok(Some(o)) if *asked == SILENCE_ENTER || *asked == SILENCE_EXIT => {
                    // the answer decides only what was asked; where the node stands is read from the next status page
                    let last = silence_last(*asked, true, None, Some(&o));
                    *asked = "";
                    self.silence = Some(last);
                    Some(OwnerStep::text(OwnerKind::Answer, silence_result_of(Some(last), false, None).line))
                }
                Ok(Some(Outcome::Err { code, .. })) if *asked == "op/nonce" && matches!(op, Some((RESET, _))) => {
                    // owner reset §3.6: refused before `reset` went out — not sent, the record stays, no search
                    *op = None;
                    *asked = "";
                    Some(reset_step(flow::reset_outcome(false, Some(code), None)))
                }
                Ok(Some(o)) if *asked == RESET => {
                    // owner reset §3.6: whatever the answer, the phone's record is not touched here. The step says
                    // whether to search for the node as unclaimed, and for how long.
                    *asked = "";
                    let code = match &o {
                        Outcome::Ok(_) => None,
                        Outcome::Err { code, .. } => Some(*code),
                    };
                    Some(reset_step(flow::reset_outcome(true, code, Some(&o))))
                }
                Ok(Some(o)) if *asked == ADDR_REPICK => {
                    *asked = "";
                    let r = repick_of(&o);
                    let t = match &o {
                        Outcome::Ok(_) if !r.addr.is_empty() => format!("[OK] 節點正在換到新位址 {}", r.addr),
                        Outcome::Ok(_) => "[REQ_FAIL] 節點沒有說換到哪個位址".to_string(),
                        Outcome::Err { code, detail } => error_text(ADDR_REPICK, *code, detail),
                    };
                    self.repick = Some(r);
                    Some(OwnerStep::text(OwnerKind::Answer, t))
                }
                Ok(Some(o)) if *asked == TIME_SET => {
                    *asked = "";
                    self.ts = None;
                    Some(OwnerStep::text(OwnerKind::Answer, clock::reply_text(&o)))
                }
                Ok(Some(o)) if *asked == LEAVE => {
                    *asked = "";
                    match o {
                        Outcome::Ok(_) => {
                            self.after_left = true;
                            Some(OwnerStep { left: true, ..OwnerStep::text(OwnerKind::Answer, flow::Leave::Left.text()) })
                        }
                        Outcome::Err { code, .. } => {
                            self.leave = Some((true, Some(code)));
                            Some(leave_info(conn, asked, true, Some(code)))
                        }
                    }
                }
                Ok(Some(o)) if *asked == "info-leave" => {
                    *asked = "";
                    let (sent, code) = self.leave.take().unwrap_or((true, None));
                    let info = match &o {
                        Outcome::Ok(b) => Some(b),
                        Outcome::Err { .. } => None,
                    };
                    Some(OwnerStep::text(OwnerKind::Answer, flow::leave_outcome(sent, code, info).text()))
                }
                Ok(Some(Outcome::Ok(b))) if *asked == "op/nonce" => {
                    // #174 X6: time/set's time was stamped before op/nonce — a slow round trip would age it
                    if matches!(op, Some((TIME_SET, _))) {
                        #[cfg(test)]
                        let rtt = if self.rtt_for_test.is_empty() { 0 } else { self.rtt_for_test.remove(0) };
                        #[cfg(not(test))]
                        let rtt = self.ts.map(|(t, _)| t.elapsed().as_millis() as u64).unwrap_or(0);
                        if !clock::rtt_ok(rtt) {
                            let tries = self.ts.map(|(_, n)| n).unwrap_or(0);
                            if tries >= clock::NONCE_RETRIES {
                                *op = None;
                                *asked = "";
                                self.ts = None;
                                return Some(OwnerStep::text(OwnerKind::Answer, "[TIME] 連線太慢，這次沒有校正時間，下次連線會再試".into()));
                            }
                            return Some(match conn.request("op/nonce", Value::Map(vec![])) {
                                Ok((_, f)) => {
                                    *op = Some((TIME_SET, phone_time_body()));
                                    self.ts = Some((std::time::Instant::now(), tries + 1));
                                    OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) }
                                }
                                Err(e) => OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] 校正時間沒有成功：{e:?}")),
                            });
                        }
                    }
                    // owner-op (design §5.4 pattern): sign "batman-owner-op-v1" ‖ h ‖ nonce_helper ‖ verb ‖ args_hash
                    let Some((verb, body)) = op.as_ref() else {
                        return Some(OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] 操作沒有成功：App 內部錯誤（op/nonce without an operation）".into()));
                    };
                    let helper: Option<[u8; 32]> = b.get(1).and_then(Value::as_bytes).and_then(|x| x.try_into().ok());
                    // an unusable answer ends the owner-op (op taken, like a refused op/nonce)
                    let Some(helper) = helper else {
                        let t = format!("[REQ_FAIL] {}沒有成功：節點的回應不完整（op/nonce without a 32-byte nonce）", verb_text(verb));
                        *op = None;
                        return Some(OwnerStep::text(OwnerKind::Answer, t));
                    };
                    match sig::owner_op_input(&conn.h(), &helper, verb, body) {
                        Ok(input) => Some(OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) }),
                        Err(e) => {
                            let t = format!("[REQ_FAIL] {}沒有成功：無法準備要求\u{1E}{e:?}\u{1F}", verb_text(verb));
                            *op = None;
                            Some(OwnerStep::text(OwnerKind::Answer, t))
                        }
                    }
                }
                Ok(Some(Outcome::Ok(b))) if *asked == "info-confirm" => {
                    // confirm network (join2 §3.2): the record read before the request, upgraded only on a match
                    *asked = "";
                    let Some((mut rec, g)) = self.confirm.take() else {
                        return Some(OwnerStep::text(OwnerKind::Answer, format!("[NET_STATE] {NO_NETWORK}")));
                    };
                    match netrec::confirm(&mut rec, &b) {
                        Ok(c @ Confirm::Upgraded { .. }) => {
                            let st = persist_step(&rec.base.net_id, netrec::encode(&rec), g);
                            self.persist_then = Some((rec, g + 1, confirm_text(&c)));
                            Some(st)
                        }
                        Ok(c) => Some(OwnerStep::text(OwnerKind::Answer, confirm_text(&c))),
                        Err(_) => Some(OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] {NET_DAMAGED}"))),
                    }
                }
                Ok(Some(o)) if *asked == "status-page" => {
                    // status page §2-5: status, then info, then the page; E_RATE after an earlier read keeps that read
                    *asked = "";
                    match o {
                        Outcome::Err { code: flow::E_RATE, .. } if self.page_status.is_some() => {
                            self.page_fresh = false;
                            self.page_rate = true;
                            return Some(OwnerStep::text(OwnerKind::Answer, format!("[STATUS] {RATE_NOTE}")));
                        }
                        Outcome::Ok(b) => self.page_status = Some(Ok(b)),
                        Outcome::Err { code, .. } => self.page_status = Some(Err(code)),
                    }
                    self.page_fresh = true;
                    self.page_rate = matches!(self.page_status, Some(Err(flow::E_RATE)));
                    // leave v4.1 §2: the one read right after a leave cuts the k1 = 1 join sentence
                    self.page_cut_once = std::mem::take(&mut self.after_left);
                    self.page_info = None;
                    match conn.request("info", Value::Map(vec![])) {
                        Ok((_, f)) => {
                            *asked = "info-page";
                            Some(OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) })
                        }
                        Err(e) => Some(OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] 查看狀態沒有成功：{e:?}"))),
                    }
                }
                Ok(Some(o)) if *asked == "info-page" => {
                    *asked = "";
                    self.page_info = match o {
                        Outcome::Ok(b) => Some(b),
                        Outcome::Err { .. } => None,
                    };
                    Some(OwnerStep::text(OwnerKind::Answer, "[STATUS] 狀態已更新".into()))
                }
                Ok(Some(o)) if *asked == "info-raw" => {
                    // remove-member §2.4: the body as it came (an error / E_RATE = could not be read)
                    *asked = "";
                    let info = match o {
                        Outcome::Ok(b) => cbor::encode(&b),
                        Outcome::Err { .. } => vec![],
                    };
                    Some(OwnerStep { info, ..OwnerStep::text(OwnerKind::Answer, "[INFO] 已讀取".into()) })
                }
                Ok(Some(o)) if *asked == "status-addr" => {
                    *asked = "";
                    let r = match o {
                        Outcome::Ok(b) => Ok(b),
                        Outcome::Err { code, .. } => Err(code),
                    };
                    self.addr_answer(r)
                }
                Ok(Some(o)) if *asked == "status-link" => {
                    *asked = "";
                    let s = match &o {
                        Outcome::Ok(b) => flow::link_state(b, self.link_secs),
                        Outcome::Err { .. } => flow::LinkState::Unknown,
                    };
                    Some(OwnerStep::text(OwnerKind::Answer, link_text(&s)))
                }
                Ok(Some(Outcome::Ok(b))) => {
                    let t = match *asked {
                        "status" => status_text(&b),
                        "settings/get" => format!("目前設定：{}", settings_text(&b)),
                        // a #255 node applies the change at a reboot and answers with that, not with the settings
                        "settings/set" => match settings_view(&b) {
                            v if v.reboot_s >= 0 => format!("設定已送出：節點會在 {} 秒後自己重新開機來套用", v.reboot_s),
                            v if v.apply_s >= 0 => "設定已送出：節點正在套用".to_string(),
                            _ => format!("設定已更新：{}", settings_text(&b)),
                        },
                        "ssh_keys/set" => "[SSH_DONE] SSH 金鑰已設定".into(),
                        v => format!("{}：完成", verb_text(v)),
                    };
                    *op = None;
                    let settings = matches!(*asked, "settings/get" | SETTINGS_SET).then(|| settings_view(&b));
                    Some(OwnerStep { settings, ..OwnerStep::text(OwnerKind::Answer, t) })
                }
                Ok(Some(Outcome::Err { code, detail })) => {
                    // an owner-op refused at op/nonce is reported as the operation the user asked for
                    let what = op.take().map(|(v, _)| v).unwrap_or(*asked);
                    Some(OwnerStep::text(OwnerKind::Answer, error_text(what, code, &detail)))
                }
                Err(e) => {
                    // leave v4.1 §3: a transport error while the leave (or its info read) is outstanding ends with the
                    // leave's own line (Unknown once it was sent), not a bare "the link ended"
                    let d = match (*asked, self.leave.take()) {
                        (LEAVE, _) => flow::Leave::Unknown.text(),
                        // owner reset §3.6: written, no answer — the caller searches (flow::Reset::NoReply)
                        (RESET, _) => flow::reset_outcome(true, None, None).text(),
                        ("info-leave", Some((sent, code))) => flow::leave_outcome(sent, code, None).text(),
                        _ => format!("連線出錯\u{1E}{e:?}\u{1F}"),
                    };
                    self.st = St::Over;
                    Some(OwnerStep::text(OwnerKind::Ended, d))
                }
            },
            St::Join { .. } | St::Join2 { .. } | St::Update { .. } | St::SwUpdate { .. } | St::Over => None,
        }
    }

    /// remove-member §2.4: one info read whose body comes back as is (OwnerStep.info; empty = could not be read).
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_info(&mut self) -> Result<OwnerStep, String> {
        self.request_tagged("info", "info-raw", Value::Map(vec![]))
    }

    /// The SHA-256 of this login's verified DAC (lowercase hex; "" = not verified): which own node this session is.
    #[flutter_rust_bridge::frb(sync)]
    pub fn node_dac_hash(&self) -> String {
        self.node.as_ref().map(|n| nodecert::hex_lower(&netrec::dac_hash(&n.dac_pub))).unwrap_or_default()
    }

    /// 「把新密碼送給節點」(remove-member §3.2) to this (own, verified) node from an opened record: the admin's net
    /// record (`member` false; `admin_pub` signs the node's fresh secrets) or a member's mnet (`member` true). Never
    /// called on its own: only from the button (or right after a join whose node is behind, §3.5).
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_send_update(&mut self, record_plain: Vec<u8>, member: bool, admin_pub: Vec<u8>) -> Result<OwnerStep, String> {
        self.update_away = None;
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        let adm: [u8; 65] = if member { [0; 65] } else { admin_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}admin_pub is not 65 bytes\u{1F}")? };
        let conn = match std::mem::replace(&mut self.st, St::Over) {
            St::Conn { conn, op: None, .. } if !conn.busy() => conn,
            other => {
                self.st = other;
                return Err("還沒連線到節點（或上一個操作還沒結束）".into());
            }
        };
        let inp = updflow::Input { record_plain, member, node: self.node.clone(), owner_pub: self.owner_pub, admin_pub: adm };
        let (flow, a) = SendUpdate::start(conn, inp);
        self.st = St::Update { flow, member };
        self.update_step(Some(a)).ok_or_else(|| "App 內部錯誤\u{1E}no first step\u{1F}".into())
    }

    /// After a Wait step.
    #[flutter_rust_bridge::frb(sync)]
    pub fn resume_update(&mut self) -> Option<OwnerStep> {
        if let Some((then, reads)) = self.addr_pending.take() {
            // T-A8: the Wait after an E_RATE of the address read is over: read again
            return match self.request_tagged("status", "status-addr", Value::Map(vec![(Value::Uint(1), Value::Uint(0))])) {
                Ok(st) => {
                    self.addr_pending = Some((then, reads + 1));
                    Some(st)
                }
                Err(_) => self.start_then(then, None),
            };
        }
        let a = match &mut self.st {
            St::Update { flow, .. } => flow.resume(),
            _ => None,
        };
        self.update_step(a)
    }

    fn update_step(&mut self, a: Option<updflow::Action>) -> Option<OwnerStep> {
        use updflow::Action as U;
        Some(match a? {
            // 255-app-switch-design-v3.md §3.2: a lost answer after network/update / network/switch is 「結果不明」, not
            // 「還沒有寫入或送出」 — Dart tells them apart by `sent`
            U::Write(frames) => OwnerStep { frames, sent: matches!(&self.st, St::Update { flow, .. } if flow.wrote_request()), ..OwnerStep::new(OwnerKind::Write) },
            U::SignAdmin { tbs } => OwnerStep { sign_input: tbs, ..OwnerStep::new(OwnerKind::SignAdmin) },
            U::Wait { ms } => OwnerStep { wait_ms: ms, ..OwnerStep::new(OwnerKind::Wait) },
            U::Done(e) => {
                let member = matches!(self.st, St::Update { member: true, .. });
                if let St::Update { flow, .. } = std::mem::replace(&mut self.st, St::Over) {
                    // only for a switch the node took: a refused or unread one starts no countdown
                    self.update_away = if e == updflow::End::Switched { flow.switch_away_s() } else { None };
                    self.st = St::Conn { conn: flow.into_conn(), asked: "", op: None };
                }
                OwnerStep::text(OwnerKind::Answer, update_text(&e, member, &self.last4))
            }
        })
    }

    /// remove-member §3.5: the status page's line about this node's secrets, from the record of the network info key
    /// 10 names (`record_plain`: net/ when `member` false, mnet/ when true) and the last status-page read. "" = none;
    /// `button` = show 「把新密碼送給節點」.
    #[flutter_rust_bridge::frb(sync)]
    pub fn update_hint(&self, record_plain: Vec<u8>, member: bool) -> UpdateHint {
        update_hint_of(self.page_info.as_ref(), self.node.as_ref(), &self.owner_pub, &record_plain, member)
    }

    /// make-network on this (claimed, not joined) node — design §5.4. The first step is SignAdmin (net_config).
    /// owner_enc_pub / admin_pub: this phone's keys (Kotlin publicKeys). The node's dac_pub / ecdh_pub come from the
    /// node_cert verified at this login, never from the node's word alone.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_make_network(&mut self, net_name: String, channel: u32, owner_enc_pub: Vec<u8>, admin_pub: Vec<u8>) -> Result<OwnerStep, String> {
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        let node = self.node.clone().ok_or("這次連線沒有驗證過節點身分，請重新連線")?;
        let enc: [u8; 65] = owner_enc_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}owner_enc_pub is not 65 bytes\u{1F}")?;
        let adm: [u8; 65] = admin_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}admin_pub is not 65 bytes\u{1F}")?;
        if !matches!(self.st, St::Conn { .. }) {
            return Err("還沒連線到節點（或上一個操作還沒結束）".into());
        }
        let inp = joinflow::Input {
            net_name,
            channel: channel as u64,
            node_name: format!("node-{}", self.last4),
            dac_pub: node.dac_pub,
            ecdh_pub: node.ecdh_pub,
            owner_pub: self.owner_pub,
            owner_enc_pub: enc,
            admin_pub: adm,
            mesh_addr: None, // filled by start_then from the fresh read (254-app-team-status §4.2)
        };
        self.fresh_addr_then(AddrThen::MakeNet(inp))
    }

    /// The net record was sealed and written (fsynced): network/join goes out (op/nonce first), or — after "applied" —
    /// the session is an owner session again.
    #[flutter_rust_bridge::frb(sync)]
    pub fn net_persisted(&mut self) -> Option<OwnerStep> {
        if let St::Join { applied: true, .. } = &self.st {
            let St::Join { join, rec, gen, .. } = std::mem::replace(&mut self.st, St::Over) else { return None };
            self.st = St::Conn { conn: join.into_conn(), asked: "", op: None };
            let t = rec.as_ref().map(|r| net_made_text(&r.base)).unwrap_or_default();
            self.made = rec.map(|r| (r, gen + 1));
            return Some(OwnerStep::text(OwnerKind::Answer, t));
        }
        if let St::Join { rec: Some(r), gen, .. } = &mut self.st {
            // the pending record landed
            *gen += 1;
            self.made = Some((r.clone(), *gen));
        }
        if let (St::Conn { .. }, true) = (&self.st, self.persist_then.is_some()) {
            // a confirm-network write landed
            let (rec, g, t) = self.persist_then.take()?;
            if self.made.as_ref().is_some_and(|(m, _)| m.base.net_id == rec.base.net_id) {
                self.made = Some((rec, g));
            }
            return Some(OwnerStep::text(OwnerKind::Answer, t));
        }
        if let Some(f) = &mut self.joinreq {
            let a = f.persisted();
            return self.joinreq_step(a);
        }
        if let St::Join2 { flow, .. } = &mut self.st {
            let a = flow.net_persisted();
            return self.join2_step(a);
        }
        let a = match &mut self.st {
            St::Join { join, .. } => join.net_persisted(),
            _ => None,
        };
        self.join_step(a)
    }

    /// The last PersistNet failed (sealing or store_write_cas): stop; nothing more is sent (join2 §3.1). `error`: what
    /// failed — exactly store_write_cas's "changed elsewhere" line for a generation mismatch, else the reason.
    #[flutter_rust_bridge::frb(sync)]
    pub fn persist_failed(&mut self, error: String) -> Option<OwnerStep> {
        let stale = error == STALE_RECORD;
        let why = if stale { STALE_RECORD.to_string() } else { format!("手機儲存失敗\u{1E}{error}\u{1F}") };
        if let Some(f) = &mut self.joinreq {
            let a = f.persist_failed((!stale).then_some(error));
            return self.joinreq_step(a);
        }
        if let St::Join2 { flow, .. } = &mut self.st {
            let a = flow.persist_failed((!stale).then_some(error));
            return self.join2_step(a);
        }
        if let St::Join { applied, .. } = &self.st {
            let t = if *applied {
                // the node applied; only the phone's "applied" copy is missing (the record stays pending on disk)
                format!("[REQ_FAIL] 節點已套用，手機紀錄沒存好：{why}。請按「檢查網路」")
            } else {
                format!("[REQ_FAIL] 建立網路沒有成功：{why}")
            };
            self.back_to_conn();
            return Some(OwnerStep::text(OwnerKind::Answer, t));
        }
        self.persist_then.take().map(|_| OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] {why}")))
    }

    /// After an unclear make-network reply: "confirm network" (join2 §3.2) on the record this session made.
    #[flutter_rust_bridge::frb(sync)]
    pub fn check_network(&mut self) -> Result<OwnerStep, String> {
        let made = self.made.clone().ok_or(NO_NETWORK)?;
        self.confirm = Some(made);
        self.request_tagged("info", "info-confirm", Value::Map(vec![]))
    }

    /// "Confirm network" (join2 §3.2) for one of this phone's net records (opened by Kotlin; `record_gen` = the
    /// generation store_read_sealed gave): info key 10 / key 9 against the record; a match makes it applied.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_confirm_network(&mut self, record_plain: Vec<u8>, record_gen: u64) -> Result<OwnerStep, String> {
        let rec = netrec::decode(&record_plain).map_err(|_| NET_DAMAGED.to_string())?;
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        if !matches!(self.st, St::Conn { .. }) {
            return Err(NOT_LOGGED_IN.into());
        }
        self.confirm = Some((rec, record_gen));
        self.request_tagged("info", "info-confirm", Value::Map(vec![]))
    }

    /// Join this (claimed, verified at this login) node to the network of an opened net record (join2 §3.3).
    /// `record_gen`: the generation store_read_sealed gave (every record write of the join is a CAS from it).
    /// admin_pub / owner_enc_pub: this phone's keys (Kotlin publicKeys).
    #[flutter_rust_bridge::frb(sync)]
    /// `removed_confirmed`: the user answered yes to the ConfirmRemoved question (remove-member §2.0 rule 2).
    pub fn request_join_network(&mut self, record_plain: Vec<u8>, record_gen: u64, admin_pub: Vec<u8>, owner_enc_pub: Vec<u8>, removed_confirmed: bool) -> Result<OwnerStep, String> {
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        let adm: [u8; 65] = admin_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}admin_pub is not 65 bytes\u{1F}")?;
        let enc: [u8; 65] = owner_enc_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}owner_enc_pub is not 65 bytes\u{1F}")?;
        if !matches!(self.st, St::Conn { .. }) {
            return Err("還沒連線到節點（或上一個操作還沒結束）".into());
        }
        let mesh_id = netrec::decode(&record_plain).map(|r| r.base.mesh_id).unwrap_or_default();
        self.removed_q = removed_question(&record_plain, self.node.as_ref(), &self.last4);
        let inp = join2flow::Input {
            record_plain,
            record_gen,
            node: self.node.clone(),
            node_name: format!("node-{}", self.last4),
            owner_pub: self.owner_pub,
            owner_enc_pub: enc,
            admin_pub: adm,
            member: false,
            removed_confirmed,
            mesh_addr: None, // filled by start_then from the fresh read (254-app-team-status §4.2)
        };
        self.fresh_addr_then(AddrThen::Join2 { inp, mesh_id, member: false })
    }

    /// member-join §4 step 8: this (own, verified) node joins the network of an imported mnet record (read at
    /// `mnet_gen`; every write is a CAS PersistMnet). Dev only.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_member_join(&mut self, mnet_plain: Vec<u8>, mnet_gen: u64) -> Result<OwnerStep, String> {
        super::member::dev_gate()?;
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        if !matches!(self.st, St::Conn { .. }) {
            return Err("還沒連線到節點（或上一個操作還沒結束）".into());
        }
        let mesh_id = batman_proto::mrec::MNet::decode(&mnet_plain).ok().and_then(|m| m.netcfg().ok()).map(|c| invite::display_name(&c.name)).unwrap_or_default();
        let inp = join2flow::Input {
            record_plain: mnet_plain,
            record_gen: mnet_gen,
            node: self.node.clone(),
            node_name: String::new(),
            owner_pub: self.owner_pub,
            owner_enc_pub: [0; 65],
            admin_pub: [0; 65],
            member: true,
            removed_confirmed: false,
            mesh_addr: None, // filled by start_then from the fresh read (254-app-team-status §4.2)
        };
        self.fresh_addr_then(AddrThen::Join2 { inp, mesh_id, member: true })
    }

    /// member-join §4 step 4: a join request for a pasted invite (`invite_hex`), from this login's verified node.
    /// `pend_gen` / `pend_plain`: `mpend/<net_id>` as read (0 / None = none, or None = does not open: overwritten from
    /// `pend_gen`). `owner_enc_pub`: this phone's key (Kotlin publicKeys). Steps: SignOwner (sig_enc) -> SignOwner
    /// (join request) -> PersistPend -> Answer {hex, sas}; or straight the Answer when the pending one is reused.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_joinreq(&mut self, invite_hex: String, name: String, pend_gen: u64, pend_plain: Option<Vec<u8>>, owner_enc_pub: Vec<u8>) -> Result<OwnerStep, String> {
        super::member::dev_gate()?;
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        match &self.st {
            St::Conn { conn, op: None, .. } if !conn.busy() => {}
            _ => return Err("還沒連線到節點（或上一個操作還沒結束）".into()),
        }
        let enc: [u8; 65] = owner_enc_pub.try_into().map_err(|_| "手機金鑰格式不對\u{1E}owner_enc_pub is not 65 bytes\u{1F}")?;
        let inp = JoinReqInput {
            invite_hex,
            name,
            node: self.node.clone(),
            node_cert_raw: self.node_cert_raw.clone(),
            owner_pub: self.owner_pub,
            owner_enc_pub: enc,
            pend_gen,
            pend_plain,
            mesh_addr: None, // filled by start_then from the fresh read (254-app-team-status §4.2)
        };
        self.fresh_addr_then(AddrThen::JoinReq(inp))
    }

    fn joinreq_step(&mut self, a: Option<invite::Action>) -> Option<OwnerStep> {
        use invite::{Action as A, End as E};
        let st = match a? {
            A::SignOwner { input } => return Some(OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) }),
            A::SignAdmin { .. } => OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] App 內部錯誤".into()),
            A::Persist { rel, plain, expected_gen } => return Some(persist_at(OwnerKind::PersistPend, rel, plain, expected_gen)),
            A::Done(E::Out { hex, sas, name, renewed }) => {
                let t = if renewed {
                    "[JOINREQ] 申請已換新，要重新核對確認碼".to_string()
                } else {
                    format!("[JOINREQ] 申請（名稱「{name}」）")
                };
                OwnerStep { hex, sas, renewed, ..OwnerStep::text(OwnerKind::Answer, t) }
            }
            A::Done(E::Refused(e)) => OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] 申請沒有成功：{}", super::member::invite_err(&e))),
            A::Done(E::PersistFailed(e)) => {
                OwnerStep::text(OwnerKind::Answer, match e {
                    Some(e) => format!("[REQ_FAIL] 申請沒有存好，請再按一次\u{1E}{e}\u{1F}"),
                    None => "[REQ_FAIL] 申請沒有存好（寫入被打斷），請再按一次".into(),
                })
            }
        };
        self.joinreq = None;
        Some(st)
    }

    /// member-join §8: status, then info, then an Answer; `status_view` gives the page.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_status_page(&mut self) -> Result<OwnerStep, String> {
        // the earlier read stays until this one is answered (an E_RATE keeps it: status page §2-5)
        self.request_tagged("status", "status-page", Value::Map(vec![(Value::Uint(1), Value::Uint(0))]))
    }

    /// The last status page read as the page shows it (status page v8.1 §2-§3). `has_net` / `has_mnet`: this phone holds
    /// a net/ (it made a network) / an mnet/ record — the claimed-node sentence names the matching join button.
    #[flutter_rust_bridge::frb(sync)]
    pub fn status_view(&self, has_net: bool, has_mnet: bool) -> StatusView {
        let join = if self.page_cut_once { statuspage::JoinButton::Leaving } else { statuspage::JoinButton::of(has_net, has_mnet) };
        let mut v = status_view_of(self.page_status.as_ref(), self.page_info.as_ref(), self.page_fresh, self.page_rate, join);
        // #255 impl §10 Q9: whether this node's identity keys are in a secure element, from the node_cert verified at
        // this login (its form), shown with the node's other technical lines
        if let Some(n) = &self.node {
            v.chip = Some(n.chip);
            v.tech.insert(0, chip_line(n.chip).to_string());
        }
        // #174 D8: the phone's clock against status key 14 (a fresh read only: a kept E_RATE read is not acted on)
        if let (true, Some(Ok(st))) = (self.page_fresh, self.page_status.as_ref()) {
            let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as i64).unwrap_or(0);
            (v.time_auto, v.time_lines) = clock::view(st, now);
        }
        v
    }

    /// #255 radio owner §10b: where the change the node is applying stands, from the last status-page read:
    /// "pending" | "ok" | "isolated" | "failed" | "stuck", or "" when that read is not a fresh answer (`flow::op_state`).
    #[flutter_rust_bridge::frb(sync)]
    pub fn apply_state(&self) -> String {
        apply_state_of(self.page_fresh, self.page_status.as_ref()).to_string()
    }

    /// The team section of the status page (254-app-team-status v2.4 §6, `team_names`) from the last status-page
    /// read and this node's network record (`record_plain`: net/ (admin) or mnet/ (`member` = true) plaintext; None =
    /// none). Hidden in version N (teamview::WRITE_MESH_ADDR = false).
    #[flutter_rust_bridge::frb(sync)]
    pub fn team_view(&self, record_plain: Option<Vec<u8>>, member: bool, chips: Vec<NodeChip>) -> TeamView {
        let own = self.node.as_ref().map(|n| netrec::dac_hash(&n.dac_pub));
        let st = self.page_status.as_ref().and_then(|r| r.as_ref().ok());
        let (mut names, own_name) = team_names(self.page_info.as_ref(), own.as_ref(), record_plain.as_deref(), member);
        // #255 (owner 2026-12-04): mark the cards of the nodes THIS PHONE holds a record for, from `node_chips`.
        // A member this phone has no record for keeps `chip: None` and its card says nothing — a net record holds
        // only `dac_pub_hash`, so there is nothing to judge.
        if let teamview::Names::List(l) = &mut names {
            for e in l.iter_mut() {
                let h = nodecert::hex_lower(&e.dac_pub_hash);
                e.chip = chips.iter().find(|c| c.dac_hash == h).map(|c| c.chip);
            }
        }
        let v = teamview::team_view(st, &names, own.as_ref(), own_name.as_deref());
        TeamView { visible: v.visible, title: v.title, only: v.only, cards: v.cards, note: v.note, tech: v.tech }
    }

    /// 254-app-team-status §4.2 (one more status read) / T-A8: right before S1 make-network, join2 (and member join)
    /// or a join request builds and signs its object, ONE fresh `status` read gives this node's key 8 (never the status
    /// page's older read). E_RATE -> Wait ADDR_RETRY_MS and read again (ADDR_READ_TRIES reads at most); E_BUSY, any
    /// other failure or no key 8 -> go on without an address (the join is never aborted for it). Only while
    /// teamview::WRITE_MESH_ADDR (N+1): version N starts the flow at once, exactly as before.
    fn fresh_addr_then(&mut self, then: AddrThen) -> Result<OwnerStep, String> {
        if teamview::WRITE_MESH_ADDR {
            let st = self.request_tagged("status", "status-addr", Value::Map(vec![(Value::Uint(1), Value::Uint(0))]))?;
            self.addr_pending = Some((then, 1));
            return Ok(st);
        }
        self.start_then(then, None).ok_or_else(|| "App 內部錯誤\u{1E}no first step\u{1F}".into())
    }

    /// a join request being made, or a flow waiting for its address read: nothing else starts meanwhile (A-m1)
    fn flow_busy(&self) -> Option<&'static str> {
        if self.addr_pending.is_some() {
            Some(ADDR_BUSY)
        } else if self.joinreq.is_some() {
            Some(JOINREQ_BUSY)
        } else {
            None
        }
    }

    /// the answer to the `status-addr` read
    fn addr_answer(&mut self, r: Result<Value, u64>) -> Option<OwnerStep> {
        let (then, reads) = self.addr_pending.take()?;
        match teamview::addr_read(r.as_ref().map_err(|c| *c), reads) {
            teamview::AddrRead::Retry => {
                self.addr_pending = Some((then, reads));
                Some(OwnerStep { wait_ms: teamview::ADDR_RETRY_MS, ..OwnerStep::new(OwnerKind::Wait) })
            }
            teamview::AddrRead::Done(a) => self.start_then(then, a),
        }
    }

    /// the flow the read was for, with the address it gave
    fn start_then(&mut self, then: AddrThen, addr: Option<[u8; 6]>) -> Option<OwnerStep> {
        if let AddrThen::JoinReq(mut inp) = then {
            inp.mesh_addr = addr;
            let (f, a) = JoinReqFlow::start(inp);
            self.joinreq = Some(f);
            return self.joinreq_step(Some(a));
        }
        let conn = match std::mem::replace(&mut self.st, St::Over) {
            St::Conn { conn, .. } => conn,
            other => {
                self.st = other;
                return Some(OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] 還沒連線到節點（或上一個操作還沒結束）".into()));
            }
        };
        match then {
            AddrThen::MakeNet(mut inp) => {
                inp.mesh_addr = addr;
                let (join, a) = Join::start(conn, inp);
                self.st = St::Join { join, rec: None, gen: 0, applied: false, resent: false };
                self.join_step(Some(a))
            }
            AddrThen::Join2 { mut inp, mesh_id, member } => {
                inp.mesh_addr = addr;
                let (flow, a) = Join2::start(conn, inp);
                self.st = St::Join2 { flow, mesh_id, member };
                self.join2_step(Some(a))
            }
            AddrThen::JoinReq(_) => None,
        }
    }

    /// The user's answer to a ConfirmCountry step.
    #[flutter_rust_bridge::frb(sync)]
    pub fn country_confirmed(&mut self, yes: bool) -> Option<OwnerStep> {
        let a = match &mut self.st {
            St::Join2 { flow, .. } => flow.country_confirmed(yes),
            _ => None,
        };
        self.join2_step(a)
    }

    /// After an applied join: one `status` read, answered as connected / not yet / unknown (join2 §3.3-7).
    /// `secs_since_join`: seconds from the join reply to now.
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_link_check(&mut self, secs_since_join: u64) -> Result<OwnerStep, String> {
        self.link_secs = secs_since_join;
        self.request_tagged("status", "status-link", Value::Map(vec![(Value::Uint(1), Value::Uint(0))]))
    }

    fn back_to_conn(&mut self) {
        match std::mem::replace(&mut self.st, St::Over) {
            St::Join { join, .. } => self.st = St::Conn { conn: join.into_conn(), asked: "", op: None },
            St::Join2 { flow, .. } => self.st = St::Conn { conn: flow.into_conn(), asked: "", op: None },
            St::Update { flow, .. } => self.st = St::Conn { conn: flow.into_conn(), asked: "", op: None },
            St::SwUpdate { conn, .. } => self.st = St::Conn { conn, asked: "", op: None },
            other => self.st = other,
        }
    }

    fn join2_step(&mut self, a: Option<join2flow::Action>) -> Option<OwnerStep> {
        use join2flow::Action as A;
        Some(match a? {
            A::SignAdmin { tbs } => OwnerStep { sign_input: tbs, ..OwnerStep::new(OwnerKind::SignAdmin) },
            A::SignOwner { input } => OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) },
            A::Write(frames) => OwnerStep { frames, ..OwnerStep::new(OwnerKind::Write) },
            A::PersistNet { net_id, plain, expected_gen } => persist_step(&net_id, plain, expected_gen),
            A::PersistMnet { net_id, plain, expected_gen } => persist_at(OwnerKind::PersistMnet, batman_proto::mrec::mnet_path(&net_id), plain, expected_gen),
            A::ConfirmCountry { have, want } => OwnerStep::text(OwnerKind::ConfirmCountry, country_question(&have, &want)),
            A::Done(join2flow::End::Refused(Pre::RemovedBefore)) => {
                self.back_to_conn();
                OwnerStep::text(OwnerKind::ConfirmRemoved, std::mem::take(&mut self.removed_q))
            }
            A::Done(e) => {
                let (mesh_id, member, behind) = match &self.st {
                    St::Join2 { mesh_id, member, flow } => (mesh_id.clone(), *member, flow.node_behind()),
                    _ => (String::new(), false, false),
                };
                self.back_to_conn();
                let t = if member { member_join_text(&e, &mesh_id, &self.last4) } else { join2_text(&e, &mesh_id, &self.last4) };
                let mut st = OwnerStep::text(OwnerKind::Answer, t);
                let applied = matches!(e, join2flow::End::Applied { .. });
                // P2 (country not verified) has no status to read: "applied" only
                st.poll_link = matches!(e, join2flow::End::Applied { country_unverified: false, .. }) && !behind;
                // remove-member §3.5: already a member but behind -> the new secrets go out right away
                st.send_update = applied && behind;
                st
            }
        })
    }

    fn join_step(&mut self, a: Option<joinflow::Action>) -> Option<OwnerStep> {
        use joinflow::{Action as J, End as JE};
        Some(match a? {
            J::SignAdmin { tbs } => OwnerStep { sign_input: tbs, ..OwnerStep::new(OwnerKind::SignAdmin) },
            J::SignOwner { input } => OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) },
            J::Write(frames) => OwnerStep { frames, ..OwnerStep::new(OwnerKind::Write) },
            J::PersistNet(rec) => {
                // a new record (CAS from 0); no key 11 while pending (join2 §3.1)
                let r = NetRec::made(rec);
                let st = persist_step(&r.base.net_id, netrec::encode(&r), 0);
                if let St::Join { rec: x, .. } = &mut self.st {
                    *x = Some(r);
                }
                st
            }
            J::Done(JE::Replied(JoinReply::Applied)) => {
                // the applied state lands too, with key 11 = [this node applied] (join2 §3.1), then the session is an
                // owner session again
                let device_id = self.node.as_ref().map(|n| n.device_id.clone());
                let rec = match &mut self.st {
                    St::Join { rec: Some(r), gen, applied, .. } => {
                        *applied = true;
                        r.state = netrec::APPLIED.into();
                        let list = r.members().ok().map(|mut l| {
                            l.iter_mut().for_each(|m| m.device_id = device_id.clone());
                            l
                        });
                        r.list = list;
                        Some((netrec::encode(r), r.base.net_id, *gen))
                    }
                    _ => None,
                };
                match rec {
                    Some((plain, id, g)) => persist_step(&id, plain, g),
                    None => {
                        self.back_to_conn();
                        OwnerStep::text(OwnerKind::Answer, "[NET_MADE] 網路已建立（但手機找不到這個網路的紀錄，請回報）".into())
                    }
                }
            }
            J::Done(JE::Replied(JoinReply::NewNonce)) => {
                // 3 (nonce / signature): a new op/nonce, the same net_id, once (§5.4)
                let again = match std::mem::replace(&mut self.st, St::Over) {
                    St::Join { join, rec: Some(rec), gen, applied, resent: false } => {
                        let (j, a) = Join::resend(join.into_conn(), rec.base.clone());
                        self.st = St::Join { join: j, rec: Some(rec), gen, applied, resent: true };
                        Some(a)
                    }
                    other => {
                        self.st = other;
                        None
                    }
                };
                match again {
                    Some(a) => return self.join_step(Some(a)),
                    None => {
                        self.back_to_conn();
                        OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] 建立網路沒有成功：節點連續兩次拒絕，不會再送第三次\u{1E}代碼 3\u{1F}".into())
                    }
                }
            }
            J::Done(JE::Replied(JoinReply::ReadInfo)) => {
                // 11 / other / lost: the outcome is unclear — "confirm network" on the pending record (join2 §3.2)
                self.back_to_conn();
                match self.check_network() {
                    Ok(st) => st,
                    Err(e) => OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] 建立網路：結果不明，也讀不到節點的網路狀態，請按「檢查網路」\u{1E}{e}\u{1F}")),
                }
            }
            J::Done(JE::Replied(JoinReply::Rejected)) => {
                self.back_to_conn();
                OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] 建立網路沒有成功：節點說要求格式不對（App 的問題，請回報），下次會用新的網路編號".into())
            }
            J::Done(JE::BadChannel) => {
                self.back_to_conn();
                OwnerStep::text(OwnerKind::Answer, "[REQ_FAIL] 建立網路沒有成功：不支援這個頻道（只能選頻道 40 或 42）".into())
            }
            J::Done(e) => {
                self.back_to_conn();
                OwnerStep::text(OwnerKind::Answer, format!("[REQ_FAIL] 建立網路中斷\u{1E}{e:?}\u{1F}"))
            }
        })
    }

    #[flutter_rust_bridge::frb(sync)]
    pub fn request_status(&mut self) -> Result<OwnerStep, String> {
        self.request("status", Value::Map(vec![(Value::Uint(1), Value::Uint(0))]))
    }

    /// `settings/get` {} — 254-p3-impl §3.3
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_settings(&mut self) -> Result<OwnerStep, String> {
        self.request("settings/get", Value::Map(vec![]))
    }

    /// `verb` goes on the wire; `tag` is what the answer is read as (`info` read for make-network = "info-net")
    fn request_tagged(&mut self, verb: &'static str, tag: &'static str, body: Value) -> Result<OwnerStep, String> {
        let st = self.request(verb, body)?;
        if let St::Conn { asked, .. } = &mut self.st {
            *asked = tag;
        }
        Ok(st)
    }

    fn request(&mut self, verb: &'static str, body: Value) -> Result<OwnerStep, String> {
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        match &mut self.st {
            St::Conn { conn, asked, .. } => {
                let (_, f) = conn.request(verb, body).map_err(|e| format!("{e:?}"))?;
                *asked = verb;
                Ok(OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) })
            }
            _ => Err(NOT_LOGGED_IN.into()),
        }
    }

    /// 254-app-update §11: send the update's pending request (the last Send action of `sw`) on this session; owner-ops
    /// go op/nonce -> Sign -> the request with key 31. The answer comes back as an Answer step with `sw` set (then
    /// `sw_answer`), or the session ends (Ended: the caller tells `sw.lost`).
    #[flutter_rust_bridge::frb(sync)]
    pub fn request_sw(&mut self, sw: &mut SwUpdate) -> Result<OwnerStep, String> {
        if let Some(e) = self.flow_busy() {
            return Err(e.into());
        }
        let (verb, body) = sw.next.take().ok_or("App 內部錯誤\u{1E}no update request\u{1F}")?;
        let mut conn = match std::mem::replace(&mut self.st, St::Over) {
            St::Conn { conn, op: None, .. } if !conn.busy() => conn,
            other => {
                self.st = other;
                sw.next = Some((verb, body));
                return Err("還沒連線到節點（或上一個操作還沒結束）".into());
            }
        };
        self.sw_reply = None;
        let w = verb.wire();
        let (sent, body, nonce) = if verb.owner_op() {
            (conn.request("op/nonce", Value::Map(vec![])), Some(body), true)
        } else {
            (conn.request(w, body), None, false)
        };
        match sent {
            Ok((_, f)) => {
                self.st = St::SwUpdate { conn, verb: w, body, nonce };
                Ok(OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) })
            }
            Err(e) => {
                self.st = St::Conn { conn, asked: "", op: None };
                Err(format!("{e:?}"))
            }
        }
    }

    /// The node's answer to `request_sw`, to the update; its next action.
    #[flutter_rust_bridge::frb(sync)]
    pub fn sw_answer(&mut self, sw: &mut SwUpdate, now_ms: u64) -> SwAction {
        let r = self.sw_reply.take().unwrap_or(Reply::Lost);
        let a = sw.flow.on_reply(r, now_ms);
        sw.act(a)
    }

    fn sw_done(&mut self, r: Reply) -> OwnerStep {
        self.sw_reply = Some(r);
        self.back_to_conn();
        OwnerStep { sw: true, ..OwnerStep::new(OwnerKind::Answer) }
    }

    fn sw_signed(&mut self, der: &[u8]) -> OwnerStep {
        let St::SwUpdate { conn, verb, body, nonce: false } = &mut self.st else {
            return self.sw_done(Reply::Lost);
        };
        let Some(b) = body.take() else { return self.sw_done(Reply::Lost) };
        // a signature that fails = not sent: D15 reads the status first
        let Ok(raw) = sig::der_to_raw_low_s(der) else { return self.sw_done(Reply::Lost) };
        let v = *verb;
        match sig::with_owner_op(&b, v, &raw).map_err(|_| ()).and_then(|x| conn.request(v, x).map_err(|_| ())) {
            Ok((_, f)) => OwnerStep { frames: f, ..OwnerStep::new(OwnerKind::Write) },
            Err(()) => self.sw_done(Reply::Lost),
        }
    }

    fn sw_frame(&mut self, frame: &[u8]) -> Option<OwnerStep> {
        let St::SwUpdate { conn, verb, body, nonce } = &mut self.st else { return None };
        let o = match conn.on_frame(frame) {
            Ok(None) => return None,
            Ok(Some(o)) => o,
            Err(e) => {
                self.st = St::Over;
                return Some(OwnerStep::text(OwnerKind::Ended, format!("連線出錯\u{1E}{e:?}\u{1F}")));
            }
        };
        if *nonce {
            // op/nonce: refused = the request was not sent (its code goes to the update as the answer)
            let helper: Option<[u8; 32]> = match &o {
                Outcome::Ok(b) => b.get(1).and_then(Value::as_bytes).and_then(|x| x.try_into().ok()),
                Outcome::Err { .. } => None,
            };
            let input = helper.and_then(|h| body.as_ref().and_then(|b| sig::owner_op_input(&conn.h(), &h, verb, b).ok()));
            return Some(match (input, o) {
                (Some(input), _) => {
                    *nonce = false;
                    OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) }
                }
                (None, Outcome::Err { code, detail }) => self.sw_done(Reply::Err { code, detail }),
                (None, Outcome::Ok(_)) => self.sw_done(Reply::Lost),
            });
        }
        Some(match o {
            Outcome::Ok(b) => self.sw_done(Reply::Ok(b)),
            Outcome::Err { code, detail } => self.sw_done(Reply::Err { code, detail }),
        })
    }

    fn login_step(&mut self, a: Option<Action>) -> Option<OwnerStep> {
        Some(match a? {
            Action::Write(frames) => OwnerStep { frames, ..OwnerStep::new(OwnerKind::Write) },
            Action::Sign { input } => OwnerStep { sign_input: input, ..OwnerStep::new(OwnerKind::Sign) },
            Action::Done(End::LoggedIn) => {
                let login = match std::mem::replace(&mut self.st, St::Over) {
                    St::Login(l) => l,
                    other => {
                        self.st = other;
                        return Some(OwnerStep::text(OwnerKind::Ended, "App 內部錯誤\u{1E}logged in without a login\u{1F}".into()));
                    }
                };
                self.node = login.verified().cloned();
                self.node_cert_raw = login.node_cert_raw().map(<[u8]>::to_vec);
                match login.into_conn() {
                    Some(conn) => {
                        self.st = St::Conn { conn, asked: "", op: None };
                        OwnerStep { login_end: 1, ..OwnerStep::text(OwnerKind::LoggedIn, format!("已連線到節點 …{}（擁有者）", self.last4.to_ascii_uppercase())) }
                    }
                    None => OwnerStep::text(OwnerKind::Ended, "登入後沒有連線\u{1E}no connection after login\u{1F}".into()),
                }
            }
            Action::Done(e) => {
                self.st = St::Over;
                let (login_end, login_code) = login_end_kind(&e);
                OwnerStep { login_end, login_code, ..OwnerStep::text(OwnerKind::Ended, login_end_text(&e)) }
            }
        })
    }
}

// #329 rotating identifier, 329-rotating-id-plan.md §8 R1 / R2
#[cfg(test)]
mod adv_tests {
    use super::*;
    use batman_proto::kdf;

    const Y: &str = "e61551410cfd538e24";
    const Z: &str = "0123a5f0c3e1b74dee";

    /// a node record with the keys claim.rs writes (1-9); `key6`: None = a record without key 6
    fn rec(id: &str, key6: Option<&[u8]>) -> Vec<u8> {
        let mut m = vec![
            (Value::Uint(1), Value::Text(id.into())),
            (Value::Uint(2), Value::Bytes(vec![2; 32])),
            (Value::Uint(3), Value::Bytes(vec![3; 40])),
            (Value::Uint(4), Value::Bytes(vec![4; 40])),
            (Value::Uint(5), Value::Bytes(vec![5; 32])),
        ];
        if let Some(k) = key6 {
            m.push((Value::Uint(6), Value::Bytes(k.to_vec())));
        }
        m.extend([
            (Value::Uint(7), Value::Text("pw".into())),
            (Value::Uint(8), Value::Text("claimed".into())),
            (Value::Uint(9), Value::Bytes(vec![9; 32])),
        ]);
        cbor::encode(&Value::Map(m))
    }

    /// what the node `id` holding `key6` advertises with nonce `n`, as the scan gives it
    fn mfr(id: &str, key6: &[u8], n: [u8; 3]) -> Vec<u8> {
        let mut v = kdf::ADV_CID.to_le_bytes().to_vec();
        v.extend(n);
        v.extend(kdf::adv_id_tag(&kdf::adv_owner(key6, id), &n));
        v
    }

    #[test]
    fn r1_own_payload_resolves_and_nothing_else_does() {
        let (ky, kz) = ([0x61u8; 32], [0x62u8; 32]);
        let r = AdvResolver::new(vec![rec(Y, Some(&ky)), rec(Z, Some(&kz))]);
        for n in [[0, 0, 0], [0x27, 0x9f, 0x48], [0xff, 0xff, 0xff]] {
            assert_eq!(r.resolve(mfr(Y, &ky, n)).as_deref(), Some(Y));
            assert_eq!(r.resolve(mfr(Z, &kz, n)).as_deref(), Some(Z));
        }
        let own = mfr(Y, &ky, [1, 2, 3]);
        assert_eq!(r.resolve(own.clone()).as_deref(), Some(Y));
        // a node this phone does not own (another key), and Y's key on another device id
        assert_eq!(r.resolve(mfr(Y, &[0x63; 32], [1, 2, 3])), None);
        assert_eq!(r.resolve(mfr("e61551410cfd538e25", &ky, [1, 2, 3])), None);
        // another company's data with our bytes after it; one byte of the id wrong
        let mut other = own.clone();
        other[0] = 0x4c;
        other[1] = 0x00;
        assert_eq!(r.resolve(other), None);
        let mut cid_fe = own.clone();
        cid_fe[0] = 0xfe;
        assert_eq!(r.resolve(cid_fe), None);
        // length 7 and 9 (and none at all)
        assert_eq!(r.resolve(own[..7].to_vec()), None);
        let mut nine = own.clone();
        nine.push(0);
        assert_eq!(r.resolve(nine), None);
        assert_eq!(r.resolve(vec![]), None);
        // each single-bit change of the nonce or the tag
        for i in 2..8 {
            for bit in 0..8 {
                let mut m = own.clone();
                m[i] ^= 1 << bit;
                assert_eq!(r.resolve(m), None, "byte {i} bit {bit}");
            }
        }
        assert_eq!(AdvResolver::new(vec![]).resolve(own), None);
    }

    #[test]
    fn r1_a_record_without_key_6_is_skipped() {
        let ky = [0x61u8; 32];
        // no key 6; a 31-byte key 6; bytes that are no record; a record with no device id. Y, last, still resolves
        let no_id = cbor::encode(&Value::Map(vec![(Value::Uint(6), Value::Bytes(vec![7; 32]))]));
        let r = AdvResolver::new(vec![rec(Z, None), rec("aaaaaaaaaaaaaaaaaa", Some(&[1; 31])), vec![0xff, 0x00], no_id, rec(Y, Some(&ky))]);
        assert_eq!(r.keys.len(), 1);
        assert_eq!(r.resolve(mfr(Y, &ky, [9, 9, 9])).as_deref(), Some(Y));
        // Z's advert gives nothing: its record holds no key
        assert_eq!(r.resolve(mfr(Z, &[0x62; 32], [9, 9, 9])), None);
    }

    #[test]
    fn r1_two_own_records_matching_one_payload_give_none() {
        let (ky, kz) = ([0x61u8; 32], [0x62u8; 32]);
        // the same node twice in the list
        let r = AdvResolver::new(vec![rec(Y, Some(&ky)), rec(Z, Some(&kz)), rec(Y, Some(&ky))]);
        assert_eq!(r.resolve(mfr(Y, &ky, [1, 2, 3])), None);
        assert_eq!(r.resolve(mfr(Z, &kz, [1, 2, 3])).as_deref(), Some(Z));
        // two different nodes whose tags are equal for one nonce (keys and nonce found by an offline search: with a
        // 3-byte tag about one nonce in 2^24 does this for a given pair)
        let (kc, n) = ([0x63u8; 32], [0x57, 0xbd, 0x0c]);
        assert_eq!(kdf::adv_id_tag(&kdf::adv_owner(&ky, Y), &n), kdf::adv_id_tag(&kdf::adv_owner(&kc, Z), &n), "the fixture");
        let r = AdvResolver::new(vec![rec(Y, Some(&ky)), rec(Z, Some(&kc))]);
        assert_eq!(r.resolve(mfr(Y, &ky, n)), None);
        // the same payload with only Y on the phone resolves: it was the second match that made it none
        assert_eq!(AdvResolver::new(vec![rec(Y, Some(&ky))]).resolve(mfr(Y, &ky, n)).as_deref(), Some(Y));
    }

    /// The node record of the first claim code (bbd74c6 claim.rs:184-193: keys 1-8, no key 9), as it lies on a phone
    /// that claimed with that version.
    #[test]
    fn r1_a_record_of_the_first_claim_code_resolves() {
        let key = [0x66u8; 32];
        let old = cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Text(Y.into())),
            (Value::Uint(2), Value::Bytes(vec![2; 32])),
            (Value::Uint(3), Value::Bytes(vec![3; 40])),
            (Value::Uint(4), Value::Bytes(vec![4; 40])),
            (Value::Uint(5), Value::Bytes(vec![5; 32])),
            (Value::Uint(6), Value::Bytes(key.to_vec())),
            (Value::Uint(7), Value::Text("pw".into())),
            (Value::Uint(8), Value::Text("claimed".into())),
        ]));
        assert_eq!(AdvResolver::new(vec![old]).resolve(mfr(Y, &key, [4, 5, 6])).as_deref(), Some(Y));
    }

    /// today's writer, not a hand-made map: the record claim.rs builds resolves under its adv_owner_key
    #[test]
    fn r1_the_record_a_claim_writes_resolves() {
        use batman_proto::claimflow::Pending;
        use batman_proto::flow::Creds;
        let p = Pending { device_id: Y.into(), k: [7; 32], node_cert: vec![9; 10], dac_der: vec![8; 5], ecdh_pub: [4; 65], owner_pub: [4; 65], owner_enc_pub: [4; 65] };
        let c = Creds { owner_tag_key: [5; 32], adv_owner_key: [0x6a; 32], root_password: "pw".into() };
        let rec = super::super::claim::node_record(&p, &c, [9; 32], false);
        assert_eq!(AdvResolver::new(vec![rec]).resolve(mfr(Y, &[0x6a; 32], [7, 8, 9])).as_deref(), Some(Y));
    }

    #[test]
    fn r2_after_a_reclaim_the_old_record_does_not_resolve() {
        let (old, new) = ([0x71u8; 32], [0x72u8; 32]);
        // the node was claimed again (the key is new with every claim): its advert is under the new key
        assert_eq!(AdvResolver::new(vec![rec(Y, Some(&old))]).resolve(mfr(Y, &new, [1, 1, 1])), None);
        assert_eq!(AdvResolver::new(vec![rec(Y, Some(&new))]).resolve(mfr(Y, &new, [1, 1, 1])).as_deref(), Some(Y));
    }

    #[test]
    fn the_keys_are_zeroed_when_dropped() {
        let mut r = AdvResolver::new(vec![rec(Y, Some(&[0x61; 32]))]);
        assert_ne!(r.keys[0].1, [0; 32]);
        r.wipe(); // what Drop runs
        assert_eq!(r.keys[0].1, [0; 32]);
    }

    // code review A M-1: the decoded record the build reads keys from is zeroed before it is dropped
    #[test]
    fn a_decoded_record_is_wiped_nested_ones_included() {
        let mut v = Value::Map(vec![
            (Value::Uint(1), Value::Text("e61551410cfd538e24".into())),
            (Value::Uint(6), Value::Bytes(vec![0x61; 32])),
            (Value::Text("k".into()), Value::Array(vec![Value::Bytes(vec![7; 3]), Value::Tag(24, Box::new(Value::Bytes(vec![9; 2])))])),
            (Value::Uint(9), Value::Uint(5)),
        ]);
        wipe_value(&mut v);
        let Value::Map(m) = &v else { panic!() };
        assert_eq!(m[0].1, Value::Text("\0".repeat(18)));
        assert_eq!(m[1].1, Value::Bytes(vec![0; 32]));
        assert_eq!(m[2].0, Value::Text("\0".into()));
        assert_eq!(m[2].1, Value::Array(vec![Value::Bytes(vec![0; 3]), Value::Tag(24, Box::new(Value::Bytes(vec![0; 2])))]));
        assert_eq!(m[3].1, Value::Uint(5), "numbers are not secrets and stay");
    }

    // reviews A MINOR-2 / B MINOR-3: the record is wiped by the step the build runs, with a key, without key 6, and
    // with a key 6 of the wrong length
    #[test]
    fn the_build_step_wipes_every_record() {
        let zeroed = |v: &Value| cbor::encode(v).iter().filter(|b| **b != 0).count() < 12; // only the CBOR heads stay
        let record = |key: Option<Vec<u8>>| {
            let mut m = vec![(Value::Uint(1), Value::Text(Y.into())), (Value::Uint(2), Value::Bytes(vec![0x55; 32]))];
            if let Some(k) = key {
                m.push((Value::Uint(6), Value::Bytes(k)));
            }
            Value::Map(m)
        };
        let mut with = record(Some(vec![0x61; 32]));
        let got = take_adv_key(&mut with);
        assert_eq!(got.map(|(id, k)| (id, k == batman_proto::kdf::adv_owner(&[0x61; 32], Y))), Some((Y.to_string(), true)));
        assert!(zeroed(&with), "{with:?}");
        for key in [None, Some(vec![0x61; 16])] {
            let mut v = record(key);
            assert_eq!(take_adv_key(&mut v), None);
            assert!(zeroed(&v), "{v:?}");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn record_parse_and_texts() {
        let rec = cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Text("e61551410cfd538e24".into())),
            (Value::Uint(2), Value::Bytes(vec![7; 32])),
            (Value::Uint(4), Value::Bytes(vec![8; 5])),
            (Value::Uint(5), Value::Bytes(vec![5; 32])),
        ]));
        let r = parse_record(&rec).unwrap();
        assert_eq!(r.device_id, "e61551410cfd538e24");
        assert_eq!(r.owner_tag_key, [5; 32]);
        assert!(parse_record(&[0xa0]).is_err());
        let s = Value::Map(vec![
            (Value::Uint(1), Value::Text("BCM2711-6c89".into())),
            (Value::Uint(2), Value::Text("US".into())),
            (Value::Uint(10), Value::Map(vec![(Value::Uint(1), Value::Uint(42)), (Value::Uint(2), Value::Uint(2))])),
            (Value::Uint(20), Value::Map(vec![(Value::Uint(1), Value::Text("BCM2711-6c89".into()))])),
        ]);
        assert_eq!(settings_text(&s), "名稱 BCM2711-6c89，國家 US，HaLow 無線電 頻道 42（2 MHz），給手機連的 Wi-Fi「BCM2711-6c89」");
        assert_eq!(settings_text(&Value::Map(vec![])), "（讀不到任何設定）");
        assert_eq!(status_text(&Value::Map(vec![])), "看不懂節點回傳的狀態：缺少節點狀態（欄位 1）");
    }

    /// #329 PR 6 T6-4 (D3): the 「查看節點設定」 text is a whitelist and every node string goes through `shown` — a
    /// passphrase field and control / direction characters from a (compromised) node never reach the page.
    #[test]
    fn settings_text_whitelist_and_shown() {
        let s = Value::Map(vec![
            (Value::Uint(1), Value::Text("node\n假的一行\u{202e}x".into())),
            (Value::Uint(2), Value::Text("U\u{0007}S".into())),
            (
                Value::Uint(20),
                Value::Map(vec![
                    (Value::Uint(1), Value::Text("ap\r\u{2066}name".into())),
                    (Value::Uint(2), Value::Text("SECRET-PASSPHRASE".into())),
                ]),
            ),
        ]);
        let t = settings_text(&s);
        assert!(!t.contains("SECRET-PASSPHRASE"), "{t}");
        for c in ['\n', '\r', '\u{0007}', '\u{202e}', '\u{2066}'] {
            assert!(!t.contains(c), "{c:?} in {t:?}");
        }
        assert!(t.contains("名稱 node") && t.contains("給手機連的 Wi-Fi「ap"), "{t}");
    }

    #[test]
    fn reasons() {
        let m = |kv: Vec<(u64, Value)>| Value::Map(kv.into_iter().map(|(k, v)| (Value::Uint(k), v)).collect());
        assert_eq!(reason_text(&m(vec![(2, Value::Uint(14))])).as_deref(), Some("要先讓節點離開網路才能改國家"));
        assert_eq!(reason_text(&m(vec![(1, Value::Text("status".into()))])), None);
        assert_eq!(reason_text(&m(vec![(1, Value::Text("settings/set".into())), (2, Value::Uint(20))])).as_deref(), Some("這是舊版節點，它的無線電不由 App 管理"));
        assert_eq!(reason_text(&m(vec![(2, Value::Uint(99))])).as_deref(), Some("節點拒絕了\u{1E}原因 99\u{1F}"));
        assert_eq!(reason_text(&Value::Map(vec![])), None);
        // the whole error line: what failed, why, then the codes (#329 PR 6 D7: the codes are the technical part)
        assert_eq!(error_text("settings/set", 11, &m(vec![(2, Value::Uint(14))])), "[REQ_FAIL] 更改設定沒有成功：要先讓節點離開網路才能改國家\u{1E}代碼 11，原因 14\u{1F}");
        assert_eq!(error_text("status", 6, &m(vec![(1, Value::Text("status".into()))])), "[REQ_FAIL] 查看狀態沒有成功：這台節點的軟體還不支援這個功能\u{1E}代碼 6，status\u{1F}");
        assert_eq!(
            error_text("settings/set", 6, &m(vec![(1, Value::Text("settings/set".into())), (2, Value::Uint(20))])),
            "[REQ_FAIL] 更改設定沒有成功：這是舊版節點，它的無線電不由 App 管理\u{1E}代碼 6，原因 20，settings/set\u{1F}"
        );
        assert_eq!(error_text("ssh_keys/set", 12, &Value::Map(vec![])), "[REQ_FAIL] 設定 SSH 金鑰沒有成功：嘗試太多次，請稍後再試\u{1E}代碼 12\u{1F}");
        assert_eq!(
            error_text("ssh_keys/set", 11, &m(vec![(2, Value::Uint(25))])),
            "[REQ_FAIL] 設定 SSH 金鑰結果不明 — 可能只套用了一部分，可以再送一次同一組（會整組取代）\u{1E}代碼 11，原因 25\u{1F}"
        );
        assert_eq!(error_text("x/y", 99, &Value::Map(vec![])),"[REQ_FAIL] 操作\u{1E}x/y\u{1F}沒有成功：節點回報錯誤\u{1E}代碼 99\u{1F}");
    }

    /// #329 PR 6 D7a (2) / T-C4c: the sentence functions of F5 / F6 / E-M1 — the main part has no code and no ASCII word
    /// outside the whitelist, the codes are in the technical part, and a sentence joined after a technical part keeps
    /// its main words (G-M1: owner.rs:543, :602).
    #[test]
    fn d7a_2_owner_sentences() {
        use crate::say_scan::{assert_split, split_code};
        let m = |kv: Vec<(u64, Value)>| Value::Map(kv.into_iter().map(|(k, v)| (Value::Uint(k), v)).collect());
        // error_text / reason_text, including an unknown reason and a node-sent verb
        assert_split(&error_text("settings/set", 11, &m(vec![(2, Value::Uint(14))])), &["\u{1E}代碼 11，原因 14\u{1F}"]);
        assert_split(&error_text("settings/set", 3, &m(vec![(2, Value::Uint(99))])), &["\u{1E}原因 99\u{1F}", "\u{1E}代碼 3\u{1F}"]);
        assert_split(&error_text("op/x", 99, &Value::Map(vec![])), &["\u{1E}op/x\u{1F}", "\u{1E}代碼 99\u{1F}"]);
        // G MINOR-3: the node's verb is cleaned (no control character, no newline) before it reaches the technical part
        let t = error_text("status", 6, &m(vec![(1, Value::Text("x\u{1F}\n\u{202E}y".into()))]));
        let (main, tech) = split_code(&t);
        assert!(!tech.contains('\n') && !tech.contains('\u{202E}') && tech.contains("x\u{FFFD}\u{FFFD}\u{FFFD}y"), "{tech:?}");
        assert_eq!(main, "[REQ_FAIL] 查看狀態沒有成功：這台節點的軟體還不支援這個功能");
        // join2_text: codes and reply codes
        use join2flow::End as E;
        for (e, code) in [
            (E::Joining(Keep::TwiceRefused), "\u{1E}代碼 3\u{1F}"),
            (E::Joining(Keep::NonceRefused(12)), "\u{1E}代碼 12\u{1F}"),
            (E::Failed(Fail::Rejected, Revert::NoChange), "\u{1E}回覆碼 4\u{1F}"),
            (E::Failed(Fail::NotApplied(11), Revert::NoChange), "\u{1E}回覆碼 11\u{1F}"),
            (E::Failed(Fail::NotSent(3), Revert::NoChange), "\u{1E}代碼 3\u{1F}"),
            (E::SettingsError(Outcome::Err { code: 6, detail: m(vec![(2, Value::Uint(7))]) }), "\u{1E}代碼 6，原因 7\u{1F}"),
            (E::PersistFailed { applied: false, error: Some("Io(StorageFull)".into()) }, "\u{1E}Io(StorageFull)\u{1F}"),
            (E::PersistFailed { applied: true, error: Some("Io(StorageFull)".into()) }, "\u{1E}Io(StorageFull)\u{1F}"),
            (E::Broken("Timeout".into()), "\u{1E}Timeout\u{1F}"),
        ] {
            assert_split(&join2_text(&e, "bm-ab", "2233"), &[code]);
            assert_split(&member_join_text(&e, "bm-ab", "2233"), &[code]);
        }
        // G-M1 (owner.rs:543): an unknown reason inside, the words after it stay in the main part
        let t = join2_text(&E::CountryRefused { code: 11, reason: 99 }, "", "");
        assert_split(&t, &["\u{1E}原因 99\u{1F}", "\u{1E}代碼 11，原因 99\u{1F}"]);
        assert!(split_code(&t).0.ends_with("節點拒絕了，沒有改動任何東西"), "{t}");
        // G-M1 (owner.rs:602): 「需要新的邀請」 after a sentence with a reply code
        let t = member_join_text(&E::Failed(Fail::NotApplied(11), Revert::Reverted { country: "TW".into() }), "", "");
        assert_split(&t, &["\u{1E}回覆碼 11\u{1F}"]);
        assert!(split_code(&t).0.ends_with("；國家已改回 TW；需要新的邀請"), "{t}");
        // E-M1 / F6: the login's ends in English
        assert_split(&login_end_text(&End::Broken("Timeout".into())), &["\u{1E}Timeout\u{1F}"]);
        assert_split(&login_end_text(&End::AuthRefused(Outcome::Err { code: 3, detail: Value::Map(vec![]) })), &["AuthRefused"]);
        assert_split(&login_end_text(&End::CertRejected(nodecert::Error::NotPinned)), &["CertRejected"]);
        assert_split(&verb_text("op/zz"), &["\u{1E}op/zz\u{1F}"]);
        assert_eq!(verb_text("ssh_keys/set"), "設定 SSH 金鑰", "plan D2: the success / failure sentence of the SSH page");
        // J MINOR-4: a node-sent country cannot open or close a technical part (display_name)
        let t = join2_text(&E::Declined { have: "U\u{1E}S".into(), want: "U\u{1F}S".into() }, "", "");
        assert_eq!(split_code(&t).0.matches('\u{FFFD}').count(), 2, "{t}");
        let t = join2_text(&E::Failed(Fail::Rejected, Revert::Reverted { country: "\u{1E}J".into() }), "", "");
        assert!(split_code(&t).0.contains("國家已改回 \u{FFFD}J"), "{t}");
        assert_eq!(country_question("\u{1F}JP", "US"), "[COUNTRY] 這台的國家是 \u{FFFD}JP，要改成 US 才能加入。要改嗎？");
    }

    fn base() -> joinflow::NetRecord {
        joinflow::NetRecord {
            net_id: [0xab; 16],
            mesh_id: "bm-abababababab".into(),
            channel: 40,
            bw: 4,
            sae: SAE.into(),
            net_root: [7; 32],
            netcfg: vec![1],
            // a members v1 Sign1 whose creator is [0xa1; 32] (the signature is not checked on the phone's own record)
            members: batman_proto::cose::sign1(
                batman_proto::cose::CT_MEMBERS,
                &batman_proto::cose::member_list_payload(
                    &[0xab; 16],
                    1,
                    None,
                    &[batman_proto::cose::Member { dac_pub_hash: &[0xa1; 32], ecdh_pub: &[4; 65], name: "node-0001", owner_pub: &[4; 65], owner_enc_pub: &[4; 65], mesh_addr: None }],
                ),
                &[1; 64],
            ),
            secrets: vec![3],
        }
    }
    const SAE: &str = "Sae0123456789abcdefghijk";

    #[test]
    fn net_record_persist_steps() {
        let r = base();
        let p = persist_step(&r.net_id, netrec::encode(&NetRec::made(r.clone())), 0);
        assert_eq!(p.kind, OwnerKind::PersistNet);
        assert_eq!(p.rel, format!("net/{}", "ab".repeat(16)));
        assert_eq!((p.expected_gen, p.generation), (0, 1), "a new record: CAS from 0, sealed for 1");
        assert_eq!(p.aad, store::aad(&p.rel, 1)); // the AAD binds path + generation (design §3)
        let v = cbor::decode(&p.record).unwrap();
        assert_eq!(v.get(1).and_then(Value::as_bytes), Some(&[0xab; 16][..]));
        assert_eq!(v.get(5).and_then(Value::as_text), Some(SAE));
        assert_eq!(v.get(10).and_then(Value::as_text), Some("pending"));
        assert!(v.get(11).is_none(), "no member list while pending (join2 §3.1)");
        assert!(p.detail.is_empty(), "the record's secrets never go into display text");
        let a = persist_step(&r.net_id, vec![], 1);
        assert_eq!((a.expected_gen, a.generation, a.aad.clone()), (1, 2, store::aad(&a.rel, 2)));
        assert_eq!(join_state_text(&JoinState::OtherNetwork), "網路：這台節點已經在「另一個」網路裡，已停止");
        assert_eq!(net_made_text(&r), "[NET_MADE] 網路已建立：網路代號 bm-abababababab，頻道 40（4 MHz）");
        assert!(!net_made_text(&r).contains(&r.sae), "the SAE never goes into display text");
    }

    #[test]
    fn join2_texts_carry_no_secret() {
        use join2flow::End as E;
        let r = base();
        let root_hex = nodecert::hex_lower(&r.net_root);
        let ends = [
            E::Refused(Pre::Record),
            E::Refused(Pre::NotApplied),
            E::Refused(Pre::NotVerified),
            E::Refused(Pre::NotAdmin),
            E::Refused(Pre::Full),
            E::Applied { country_unverified: true, save_pending: true },
            E::Applied { country_unverified: false, save_pending: false },
            E::Declined { have: "JP".into(), want: "US".into() },
            E::CountryRefused { code: 11, reason: 14 },
            E::SettingsError(Outcome::Err { code: 12, detail: Value::Map(vec![]) }),
            E::Joining(Keep::Unclear7),
            E::Joining(Keep::Unclear),
            E::Joining(Keep::CountryUnknown),
            E::Joining(Keep::TwiceRefused),
            E::Joining(Keep::NonceRefused(12)),
            E::Failed(Fail::Rejected, Revert::NoChange),
            E::Failed(Fail::OtherNetwork, Revert::Reverted { country: "JP".into() }),
            E::Failed(Fail::NotApplied(11), Revert::NotReverted { now: "US".into(), was: "JP".into() }),
            E::AdminSignFailed,
            E::PersistFailed { applied: false, error: None },
            E::PersistFailed { applied: true, error: None },
            E::PersistFailed { applied: true, error: Some("Io(StorageFull)".into()) },
            E::Failed(Fail::NotSent(12), Revert::NoChange),
            E::Broken("Closed".into()),
        ];
        for e in &ends {
            let t = join2_text(e, &r.mesh_id, "2233");
            assert!(!t.contains(SAE) && !t.contains(&root_hex), "{t}");
            assert!(t.starts_with('['), "a log marker first: {t}");
        }
        assert_eq!(join2_text(&E::Applied { country_unverified: false, save_pending: false }, "bm-ab", "2233"), "[JOINED] 已套用：節點 …2233 已加入網路 bm-ab");
        assert_eq!(
            join2_text(&E::Failed(Fail::NotApplied(11), Revert::NotReverted { now: "US".into(), was: "JP".into() }), "", ""),
            "[JOIN_STATE] 節點沒有套用這個網路\u{1E}回覆碼 11\u{1F}。常見原因：國家或頻道不合、無線電被關、手動改過網路設定、節點剛更新完還沒穩定；國家可能仍是 US，原本是 JP，未能改回；稍後在這台按「加入網路」或手動改回"
        );
        assert_eq!(join2_text(&E::Joining(Keep::Unclear7), "", ""), "[JOIN_STATE] 結果不明（節點可能正在更新或連線中斷），稍後在這台按「加入網路」");
        assert_eq!(join2_text(&E::PersistFailed { applied: false, error: None }, "", ""), "[REQ_FAIL] 紀錄已被別處更新，請重新開啟再試");
        assert_eq!(join2_text(&E::PersistFailed { applied: false, error: Some("seal x".into()) }, "", ""), "[REQ_FAIL] 手機儲存失敗\u{1E}seal x\u{1F}");
        assert_eq!(country_question("JP", "US"), "[COUNTRY] 這台的國家是 JP，要改成 US 才能加入。要改嗎？");
        assert_eq!(link_text(&flow::LinkState::Connected { plinks: 3 }), "[CONNECTED] 已連上隊伍網路", "no station count (status page §3)");
    }

    // #329 PR 5 V-M1 / R19: the leader's 「目前是第 N 版」 is the record's netcfg version, read as is
    #[test]
    fn pr5_net_version_is_the_netcfg_version() {
        let v = net_summary(netrec::encode(&NetRec::made(base()))).unwrap();
        assert_eq!(v.version, None, "a netcfg that does not open: no number");
        let mut b = base();
        b.netcfg = batman_proto::cose::sign1(batman_proto::cose::CT_NETCFG, &batman_proto::cose::net_config_payload(&[0xab; 16], 7, None, "t", "US", "bm-abababababab", 40, 4, &[[4; 65]]), &[1; 64]);
        assert_eq!(net_summary(netrec::encode(&NetRec::made(b))).unwrap().version, Some(7));
    }

    #[test]
    fn summary_and_forget_show_no_secret() {
        let mut r = NetRec::made(base());
        r.state = netrec::APPLIED.into();
        let joining = netrec::Member {
            dac_pub_hash: [0xb2; 32],
            ecdh_pub: [4; 65],
            name: "node-2233".into(),
            owner_pub: [4; 65],
            owner_enc_pub: [4; 65],
            device_id: Some("aabbccddeeff00112233".into()),
            state: MemberState::Joining,
            prev_country: Some("JP".into()),
            known: None,
            mesh_addr: None,
        };
        r.list = Some(vec![joining]);
        let plain = netrec::encode(&r);
        let v = net_summary(plain.clone()).unwrap();
        assert_eq!((v.mesh_id.as_str(), v.applied, v.members.len()), ("bm-abababababab", true, 1));
        assert_eq!((v.members[0].last4.as_str(), v.members[0].joining, v.members[0].prev_country.as_str()), ("2233", true, "JP"));
        // #329 PR 3 §2.6: the whole device id, to match a joining member to the phone's node record
        assert_eq!(v.members[0].device_id, "aabbccddeeff00112233");
        let st = net_forget_joining(plain.clone(), 5, nodecert::hex_lower(&[0xb2; 32])).unwrap();
        assert_eq!((st.kind, st.expected_gen, st.generation), (OwnerKind::PersistNet, 5, 6));
        assert!(st.detail.starts_with("[JOIN_STATE] 已忘記加入中的節點 node-2233；這台的國家可能仍是"), "{}", st.detail);
        assert!(!st.detail.contains(SAE));
        assert!(netrec::decode(&st.record).unwrap().list.unwrap().is_empty());
        assert!(net_forget_joining(plain, 5, "zz".into()).is_err());
    }

    #[test]
    fn store_write_cas_says_stale_in_words() {
        let d = std::env::temp_dir().join(format!("bm-owner-cas-{}", std::process::id()));
        let dir = d.to_string_lossy().to_string();
        assert_eq!(store_write_cas(dir.clone(), "net/ab".into(), 0, vec![1]), Ok(1));
        assert_eq!(store_write_cas(dir.clone(), "net/ab".into(), 0, vec![2]), Err("紀錄已被別處更新，請重新開啟再試".into()));
        assert_eq!(list_nets(dir.clone()), vec!["ab".to_string()]);
        let _ = std::fs::remove_dir_all(d);
    }

    #[test]
    fn make_network_needs_a_login() {
        let rec = cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Text("e61551410cfd538e24".into())),
            (Value::Uint(4), Value::Bytes(vec![8; 5])),
            (Value::Uint(5), Value::Bytes(vec![5; 32])),
        ]));
        let (mut s, _) = OwnerSession::start(rec, vec![4; 65], 244).unwrap();
        assert!(s.request_make_network("n".into(), 40, vec![4; 65], vec![4; 65]).is_err(), "no verified node_cert yet");
        assert!(s.request_join_network(vec![], 1, vec![4; 65], vec![4; 65], false).is_err(), "not logged in yet");
        assert!(s.request_link_check(10).is_err());
        assert_eq!(s.check_network().err().as_deref(), Some("這次連線還沒有建立過網路"));
        assert_eq!(s.request_status().err().as_deref(), Some("還沒連線到節點"));
        assert_eq!(login_end_text(&End::Msg2Undecryptable), "不是這台節點（或節點剛認領完還沒準備好）");
        // #329 T8: the end kinds NodeLink reads, passed through unchanged
        assert_eq!(login_end_kind(&End::LoggedIn), (1, 0));
        assert_eq!(login_end_kind(&End::Msg2Undecryptable), (2, 0));
        // #329 r3 F-m3: the identity alarm (身分不符) must stay its own kind, never folded into 連不到
        assert_eq!(login_end_kind(&End::CertRejected(batman_proto::nodecert::Error::NotPinned)), (3, 0));
        assert_eq!(login_end_kind(&End::AuthRefused(Outcome::Err { code: 13, detail: Value::Null })), (4, 13));
        assert_eq!(login_end_kind(&End::AuthRefused(Outcome::Ok(Value::Null))), (4, 0)); // r4 H-m4
        assert_eq!(login_end_kind(&End::Broken("x".into())), (5, 0));
    }

    #[test]
    fn list_and_read() {
        let d = std::env::temp_dir().join(format!("bm-owner-{}", std::process::id()));
        let dir = d.to_string_lossy().to_string();
        assert!(list_nodes(dir.clone()).is_empty());
        let s = store::Store::new(&d);
        s.write("node/e61551410cfd538e24", 1, &[1, 2, 3]).unwrap();
        assert_eq!(list_nodes(dir.clone()), vec!["e61551410cfd538e24".to_string()]);
        assert!(list_pending(dir.clone()).is_empty(), "a node record is not a pending claim");
        s.write("claim-pending/0000000000000c4f2a", 1, &[4]).unwrap();
        assert_eq!(list_pending(dir.clone()), vec!["0000000000000c4f2a".to_string()]);
        assert_eq!(list_nodes(dir.clone()), vec!["e61551410cfd538e24".to_string()], "a pending claim is not a node");
        let r = store_read_sealed(dir.clone(), "node/e61551410cfd538e24".into()).unwrap().unwrap();
        assert_eq!(r.aad, store::aad("node/e61551410cfd538e24", r.generation));
        assert_eq!(r.sealed, vec![1, 2, 3]);
        assert!(store_read_sealed(dir, "node/nope".into()).unwrap().is_none());
        let _ = std::fs::remove_dir_all(d);
    }

    // ---- make-network: pending (CAS from 0) -> unclear reply -> confirm network (CAS from 1) -> check_network ----

    use batman_proto::{frame, noise};
    use p256::ecdsa::signature::Signer;

    const FL: usize = 244;

    pub(super) struct FakeNode {
        t: snow::TransportState,
        rx: frame::Reassembler,
    }

    impl FakeNode {
        /// the request in `frames`: (id, verb, body)
        pub(super) fn request_body(&mut self, frames: &[Vec<u8>]) -> (u64, String, Value) {
            let mut msg = None;
            for f in frames {
                msg = self.rx.push(f).unwrap();
            }
            let mut buf = vec![0u8; 65535];
            let n = self.t.read_message(&msg.expect("a whole request"), &mut buf).unwrap();
            let req = cbor::decode(&buf[..n]).unwrap();
            let body = req.get(3).cloned().unwrap_or(Value::Null);
            (req.get(1).and_then(Value::as_uint).unwrap(), req.get(2).and_then(Value::as_text).unwrap().to_string(), body)
        }
        /// an answer envelope with any status and body / detail (254-app-update: the captured provd answers)
        pub(super) fn answer_env(&mut self, id: u64, status: u64, body: Value) -> Vec<Vec<u8>> {
            let m = |kv: Vec<(u64, Value)>| Value::Map(kv.into_iter().map(|(k, v)| (Value::Uint(k), v)).collect());
            let env = if status == 0 { m(vec![(1, Value::Uint(id)), (3, body), (4, Value::Uint(0))]) } else { m(vec![(1, Value::Uint(id)), (4, Value::Uint(status)), (5, body)]) };
            let mut buf = vec![0u8; 65535];
            let n = self.t.write_message(&cbor::encode(&env), &mut buf).unwrap();
            frame::split(&buf[..n], FL).unwrap()
        }
        /// the request in `frames`: (id, verb)
        pub(super) fn request(&mut self, frames: &[Vec<u8>]) -> (u64, String) {
            let mut msg = None;
            for f in frames {
                msg = self.rx.push(f).unwrap();
            }
            let mut buf = vec![0u8; 65535];
            let n = self.t.read_message(&msg.expect("a whole request"), &mut buf).unwrap();
            let req = cbor::decode(&buf[..n]).unwrap();
            (req.get(1).and_then(Value::as_uint).unwrap(), req.get(2).and_then(Value::as_text).unwrap().to_string())
        }
        pub(super) fn answer(&mut self, id: u64, r: Result<Value, u64>) -> Vec<Vec<u8>> {
            let m = |kv: Vec<(u64, Value)>| Value::Map(kv.into_iter().map(|(k, v)| (Value::Uint(k), v)).collect());
            let env = match r {
                Ok(b) => m(vec![(1, Value::Uint(id)), (3, b), (4, Value::Uint(0))]),
                Err(c) => m(vec![(1, Value::Uint(id)), (4, Value::Uint(c)), (5, Value::Map(vec![]))]),
            };
            let mut buf = vec![0u8; 65535];
            let n = self.t.write_message(&cbor::encode(&env), &mut buf).unwrap();
            frame::split(&buf[..n], FL).unwrap()
        }
    }

    fn key(b: u8) -> p256::ecdsa::SigningKey {
        p256::ecdsa::SigningKey::from_slice(&[b; 32]).unwrap()
    }
    fn pub65(b: u8) -> [u8; 65] {
        key(b).verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap()
    }
    pub(super) fn der(b: u8, input: &[u8]) -> Vec<u8> {
        let s: p256::ecdsa::Signature = key(b).sign(input);
        s.to_der().as_bytes().to_vec()
    }

    /// 254-app-team-status T-A8 (code review A MAJOR-1): with WRITE_MESH_ADDR on (N+1; feature `team-write` in tests) a
    /// make-network / join / join request first reads `status`; this answers that read (no key 8) so a test holds for
    /// both values of the constant. With the constant off it returns `st` untouched.
    pub(super) fn past_addr_read(s: &mut OwnerSession, n: &mut FakeNode, st: OwnerStep) -> OwnerStep {
        if !teamview::WRITE_MESH_ADDR {
            return st;
        }
        assert_eq!(st.kind, OwnerKind::Write, "the address read comes first");
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "status");
        let mut next = None;
        for f in n.answer(id, Ok(Value::Map(vec![(Value::Uint(1), Value::Uint(1))]))) {
            next = s.on_frame(f).or(next);
        }
        next.expect("the flow's first step")
    }

    pub(super) fn logged_in() -> (OwnerSession, FakeNode) {
        let p: snow::params::NoiseParams = "Noise_NX_25519_ChaChaPoly_SHA256".parse().unwrap();
        let kp = snow::Builder::new(p.clone()).generate_keypair().unwrap();
        let pro = noise::prologue(noise::Mode::Nx, Some("x"));
        let mut r = snow::Builder::new(p).prologue(&pro).unwrap().local_private_key(&kp.private).unwrap().build_responder().unwrap();
        let mut i = noise::Initiator::new(noise::Mode::Nx, Some("x"), None).unwrap();
        let mut buf = vec![0u8; 65535];
        r.read_message(&i.msg1().unwrap(), &mut buf).unwrap();
        let n = r.write_message(b"cert", &mut buf).unwrap();
        let (_, sess) = i.read_msg2(&buf[..n]).unwrap();
        let node = Verified { device_id: "aabbccddeeff00112233".into(), dac_der: vec![], dac_pub: pub65(0x55), ecdh_pub: pub65(0x43), claim_sn: [0; 9], proof_pub: [4; 65], chip: false };
        let s = OwnerSession {
            st: St::Conn { conn: Conn::new(sess, FL), asked: "", op: None },
            last4: "2233".into(),
            owner_pub: pub65(0x11),
            node: Some(node),
            made: None,
            confirm: None,
            persist_then: None,
            link_secs: 0,
            node_cert_raw: None,
            joinreq: None,
            page_status: None,
            silence: None,
            repick: None,
            update_away: None,
            page_info: None,
            page_fresh: false,
            page_rate: false,
            leave: None,
            after_left: false,
            page_cut_once: false,
            removed_q: String::new(),
            addr_pending: None,
            ts: None,
            #[cfg(test)]
            rtt_for_test: vec![],
            sw_reply: None,
        };
        (s, FakeNode { t: r.into_transport_mode().unwrap(), rx: frame::Reassembler::new(FL, 8192) })
    }

    /// drives steps until an Answer; network/join answers `join_code`, info answers ours applied
    fn drive(s: &mut OwnerSession, n: &mut FakeNode, mut st: OwnerStep, verbs: &mut Vec<String>, persists: &mut Vec<(u64, u64)>) -> String {
        loop {
            st = match st.kind {
                OwnerKind::SignAdmin => s.signed(der(0x66, &st.sign_input)).unwrap(),
                OwnerKind::Sign => s.signed(der(0x11, &st.sign_input)).unwrap(),
                OwnerKind::PersistNet => {
                    persists.push((st.expected_gen, st.generation));
                    assert_eq!(st.aad, store::aad(&st.rel, st.generation));
                    s.net_persisted().unwrap()
                }
                OwnerKind::Write => {
                    let (id, verb) = n.request(&st.frames);
                    let net_id = s.made.as_ref().map(|(r, _)| r.base.net_id.to_vec()).unwrap_or_default();
                    let r = match verb.as_str() {
                        "op/nonce" => Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))])),
                        "network/join" => Err(11),
                        "info" => Ok(Value::Map(vec![
                            (Value::Uint(9), Value::Uint(1)),
                            (Value::Uint(10), Value::Bytes(net_id)),
                            (Value::Uint(11), Value::Bool(false)),
                        ])),
                        v => panic!("unexpected {v}"),
                    };
                    verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, r) {
                        next = s.on_frame(f).or(next);
                    }
                    next.expect("a step after the node's answer")
                }
                OwnerKind::Answer => return st.detail,
                k => panic!("unexpected step {k:?}"),
            };
        }
    }

    #[test]
    fn make_network_unclear_reply_confirms_with_chained_generations() {
        let (mut s, mut n) = logged_in();
        let (mut verbs, mut persists) = (vec![], vec![]);
        let st = s.request_make_network("home".into(), 40, pub65(0x22).to_vec(), pub65(0x66).to_vec()).unwrap();
        let st = past_addr_read(&mut s, &mut n, st);
        let t = drive(&mut s, &mut n, st, &mut verbs, &mut persists);
        // pending: a new record (CAS from 0 -> 1); join answers 11 -> confirm network: info -> applied (CAS 1 -> 2)
        assert_eq!(verbs, ["op/nonce", "network/join", "info"]);
        assert_eq!(persists, [(0, 1), (1, 2)]);
        assert_eq!(t, "[NET_STATE] 網路已確認：手機紀錄改為「已建立」");
        let (rec, g) = s.made.clone().unwrap();
        assert_eq!((g, rec.state.as_str()), (2, "applied"));
        assert_eq!(rec.members().unwrap()[0].state, MemberState::Applied);
        // check_network afterwards reads info against the made record at generation 2: nothing more to write
        let (mut verbs, mut persists) = (vec![], vec![]);
        let st = s.check_network().unwrap();
        let t = drive(&mut s, &mut n, st, &mut verbs, &mut persists);
        assert_eq!(verbs, ["info"]);
        assert!(persists.is_empty());
        assert_eq!(t, "[NET_STATE] 網路已確認（手機紀錄本來就是「已建立」）");
        assert_eq!(s.made.as_ref().unwrap().1, 2);
    }

    #[test]
    fn make_network_applied_write_failure_says_confirm_network() {
        let (mut s, mut n) = logged_in();
        let mut st = s.request_make_network("home".into(), 40, pub65(0x22).to_vec(), pub65(0x66).to_vec()).unwrap();
        let mut writes = 0;
        let t = loop {
            st = match st.kind {
                OwnerKind::SignAdmin => s.signed(der(0x66, &st.sign_input)).unwrap(),
                OwnerKind::Sign => s.signed(der(0x11, &st.sign_input)).unwrap(),
                // the pending write lands; the applied write (after the node applied) fails in storage
                OwnerKind::PersistNet if writes == 0 => {
                    writes += 1;
                    s.net_persisted().unwrap()
                }
                OwnerKind::PersistNet => s.persist_failed("Io(StorageFull)".into()).unwrap(),
                OwnerKind::Write => {
                    let (id, verb) = n.request(&st.frames);
                    let r = match verb.as_str() {
                        "op/nonce" => Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))])),
                        _ => Ok(Value::Map(vec![(Value::Uint(1), Value::Uint(0))])),
                    };
                    let mut next = None;
                    for f in n.answer(id, r) {
                        next = s.on_frame(f).or(next);
                    }
                    next.unwrap()
                }
                OwnerKind::Answer => break st.detail,
                k => panic!("unexpected step {k:?}"),
            };
        };
        assert_eq!(t, "[REQ_FAIL] 節點已套用，手機紀錄沒存好：手機儲存失敗\u{1E}Io(StorageFull)\u{1F}。請按「檢查網路」");
        assert_eq!(s.made.as_ref().unwrap().1, 1, "the pending record (generation 1) is what is on disk");
        assert!(matches!(s.st, St::Conn { .. }), "an owner session again");
        assert_eq!(verb_text("info-confirm"), "檢查網路");
    }

    #[test]
    fn join_record_write_failure_says_why() {
        use batman_proto::cose;
        let payload = cose::net_config_payload(&[0x5a; 16], 1, None, "home", "US", "bm-5a5a5a5a5a5a", 40, 4, &[pub65(0x66)]);
        let members = cose::member_list_payload(
            &[0x5a; 16],
            1,
            None,
            &[cose::Member { dac_pub_hash: &[0xa1; 32], ecdh_pub: &pub65(0x43), name: "node-0001", owner_pub: &pub65(0x11), owner_enc_pub: &pub65(0x22), mesh_addr: None }],
        );
        let mut r = NetRec::made(joinflow::NetRecord {
            net_id: [0x5a; 16],
            mesh_id: "bm-5a5a5a5a5a5a".into(),
            channel: 40,
            bw: 4,
            sae: SAE.into(),
            net_root: [7; 32],
            netcfg: cose::sign1(cose::CT_NETCFG, &payload, &[1; 64]),
            members: cose::sign1(cose::CT_MEMBERS, &members, &[1; 64]),
            secrets: vec![3],
        });
        r.state = netrec::APPLIED.into();
        for (error, want) in [
            ("Io(StorageFull)", "[REQ_FAIL] 手機儲存失敗\u{1E}Io(StorageFull)\u{1F}"),
            (STALE_RECORD, "[REQ_FAIL] 紀錄已被別處更新，請重新開啟再試"),
        ] {
            let (mut s, mut n) = logged_in();
            let st = s.request_join_network(netrec::encode(&r), 1, pub65(0x66).to_vec(), pub65(0x22).to_vec(), false).unwrap();
            let mut st = past_addr_read(&mut s, &mut n, st);
            let t = loop {
                st = match st.kind {
                    OwnerKind::SignAdmin => s.signed(der(0x66, &st.sign_input)).unwrap(),
                    OwnerKind::Write => {
                        let (id, verb) = n.request(&st.frames);
                        assert_eq!(verb, "settings/get");
                        let mut next = None;
                        for f in n.answer(id, Ok(Value::Map(vec![(Value::Uint(2), Value::Text("US".into()))]))) {
                            next = s.on_frame(f).or(next);
                        }
                        next.unwrap()
                    }
                    OwnerKind::PersistNet => {
                        assert_eq!((st.expected_gen, st.generation), (1, 2));
                        s.persist_failed(error.into()).unwrap()
                    }
                    OwnerKind::Answer => break st.detail,
                    k => panic!("unexpected step {k:?}"),
                };
            };
            assert_eq!(t, want);
            assert!(matches!(s.st, St::Conn { .. }), "an owner session again");
        }
    }

    #[test]
    fn the_creator_is_marked_and_never_forgotten() {
        let mut r = NetRec::made(base()); // pending: the creator ([0xa1; 32]) is derived as joining
        let v = net_summary(netrec::encode(&r)).unwrap();
        assert_eq!((v.members.len(), v.members[0].joining, v.members[0].creator), (1, true, true));
        assert_eq!(v.members[0].device_id, "", "the pending creator has no device id (joined members only, join2flow.rs:362)");
        assert_eq!(net_forget_joining(netrec::encode(&r), 1, nodecert::hex_lower(&[0xa1; 32])).err().as_deref(), Some("建立網路的節點不能忘記"));
        r.state = netrec::APPLIED.into();
        assert!(!net_summary(netrec::encode(&r)).unwrap().members.iter().any(|m| m.joining));
    }
}

/// The status page view (status page v8.1 §2-§3) of the last status read (None: never read -> row 2) and info read.
/// The line of the status page's technical list that says whether the node has a secure element (#255 impl §10 Q9).
pub(crate) fn chip_line(chip: bool) -> &'static str {
    if chip {
        "安全晶片 有"
    } else {
        "安全晶片 沒有"
    }
}

pub(crate) fn apply_state_of(fresh: bool, st: Option<&Result<Value, u64>>) -> &'static str {
    match (fresh, st) {
        (true, Some(Ok(b))) => flow::op_state(b).name(),
        _ => "",
    }
}

pub(crate) fn status_view_of(st: Option<&Result<Value, u64>>, info: Option<&Value>, fresh: bool, rate: bool, join: statuspage::JoinButton) -> StatusView {
    let empty = Value::Map(vec![]);
    let a = match st {
        Some(Ok(b)) => statuspage::Answer::Body(b),
        Some(Err(c)) => statuspage::Answer::Error(*c),
        None => statuspage::Answer::Body(&empty),
    };
    // leave v4.1 §2: key 10 absent with key 11 true -> no invitation to join either
    let unf = statuspage::unfinished_line(info);
    let join = if matches!(unf, Some((_, true))) { statuspage::JoinButton::Leaving } else { join };
    let v = statuspage::link_verdict_for(a, join);
    StatusView {
        chip: None, // only `status_view` knows the node record; a view built without one says nothing
        unfinished: unf.map(|(l, _)| l).unwrap_or("").into(),
        unfinished_under_verdict: unf.is_some_and(|(_, u)| u),
        can_leave: statuspage::can_leave(statuspage::node_state(a), info),
        maint_note: statuspage::maint_line(a),
        color: v.color.name().into(),
        row: v.row.label().into(),
        sentence: v.sentence,
        lag_note: v.lag_note.unwrap_or("").into(),
        warning: v.warning.unwrap_or("").into(),
        note: v.note.unwrap_or("").into(),
        node_state: statuspage::node_state(a).and_then(|n| i64::try_from(n).ok()).unwrap_or(-1),
        net_id: info.and_then(|i| i.get(10)).and_then(Value::as_bytes).filter(|b| b.len() == 16).map(nodecert::hex_lower).unwrap_or_default(),
        version: statuspage::version_line(info),
        tech: statuspage::tech_lines(a),
        fresh,
        rate_note: if rate { RATE_NOTE.into() } else { String::new() },
        time_auto: false, // only `status_view` reads the phone's clock
        time_lines: vec![],
        silent: statuspage::silence_of(a).map(|s| s.want),
        silent_unsaved: statuspage::silence_of(a).is_some_and(|s| s.unsaved),
        silent_on_air: statuspage::silence_of(a).is_some_and(|s| s.on_air),
        op: apply_state_of(fresh, st).into(),
        addr: statuspage::addr_of(a).unwrap_or_default(),
    }
}

/// The team section's name source (254-app-team-status v2.4 §6, §11-6) for the node `own_dac` with info `info` and this
/// phone's record of the node's network (`record_plain`: `net/` (admin) or `mnet/` (`member` = true) plaintext; None =
/// none): the info read failed (`info` None) -> NoInfo (code review A-m2: unknown, never "not in your network");
/// info's network id empty -> NoNet; no record, or one that does not decode -> NoList (fail-closed); an admin ->
/// the signed list ∪ key 11's applied / approved entries (`teamview::admin_names`); a member -> the signed list. Also
/// the title's own name when the record has a better source than the name source: a member's `mnet/` key 7, when
/// it is this node (else the title takes this node's entry in the name source).
pub(crate) fn team_names(info: Option<&Value>, own_dac: Option<&[u8; 32]>, record_plain: Option<&[u8]>, member: bool) -> (teamview::Names, Option<String>) {
    let Some(info) = info else { return (teamview::Names::NoInfo, None) };
    let in_net = info.get(10).and_then(Value::as_bytes).is_some_and(|b| b.len() == 16);
    let mut own_name = None;
    let names = match (in_net, record_plain) {
        (false, _) => teamview::Names::NoNet,
        (true, None) => teamview::Names::NoList,
        (true, Some(p)) if member => match batman_proto::mrec::MNet::decode(p) {
            Ok(m) => match netrec::sign1_payload(&m.members) {
                Ok(signed) => {
                    own_name = m.me.filter(|me| Some(&me.dac_pub_hash) == own_dac).map(|me| me.name);
                    teamview::Names::List(teamview::listed(&signed))
                }
                Err(_) => teamview::Names::NoList,
            },
            Err(_) => teamview::Names::NoList,
        },
        (true, Some(p)) => match netrec::decode(p).ok().and_then(|r| Some((netrec::sign1_payload(&r.base.members).ok()?, r.members().ok()?))) {
            Some((signed, rec)) => teamview::Names::List(teamview::admin_names(&signed, &rec)),
            None => teamview::Names::NoList,
        },
    };
    (names, own_name)
}

#[cfg(test)]
mod team_tests {
    //! 254-app-team-status v2.4 T-A11, the record side (`team_names`): which entries of this phone's record name the
    //! team section, and the title's own name. The rendering is batman-proto tests/teamview.rs.
    use super::*;
    use batman_proto::cose;

    const OWN: [u8; 6] = [0xa8, 0xdd, 0x9f, 0x4d, 0xc6, 0x10];
    const A: [u8; 6] = [0xa8, 0xdd, 0x9f, 0x4d, 0xc6, 0xd3];
    const B: [u8; 6] = [0xa8, 0xdd, 0x9f, 0x4d, 0xc7, 0x60];
    const C: [u8; 6] = [0xa8, 0xdd, 0x9f, 0x4d, 0xc8, 0x01];
    const D: [u8; 6] = [0xa8, 0xdd, 0x9f, 0x4d, 0xc9, 0x02];

    fn member(dac: u8, name: &str, addr: Option<[u8; 6]>, state: MemberState) -> netrec::Member {
        netrec::Member {
            dac_pub_hash: [dac; 32],
            ecdh_pub: [4; 65],
            name: name.into(),
            owner_pub: [4; 65],
            owner_enc_pub: [4; 65],
            device_id: None,
            state,
            prev_country: None,
            known: None,
            mesh_addr: addr,
        }
    }

    /// a members Sign1 (the signature is not checked on the phone's own record)
    fn signed(entries: &[(u8, &str, Option<[u8; 6]>)]) -> Vec<u8> {
        let dacs: Vec<[u8; 32]> = entries.iter().map(|e| [e.0; 32]).collect();
        let ms: Vec<cose::Member> = entries
            .iter()
            .enumerate()
            .map(|(i, e)| cose::Member { dac_pub_hash: &dacs[i], ecdh_pub: &[4; 65], name: e.1, owner_pub: &[4; 65], owner_enc_pub: &[4; 65], mesh_addr: e.2.as_ref() })
            .collect();
        cose::sign1(cose::CT_MEMBERS, &cose::member_list_payload(&[0xab; 16], 1, None, &ms), &[1; 64])
    }

    fn net(signed: Vec<u8>, applied: bool, list: Option<Vec<netrec::Member>>, departed: Option<Vec<netrec::Departed>>) -> NetRec {
        let mut r = NetRec::made(joinflow::NetRecord {
            net_id: [0xab; 16],
            mesh_id: "bm-abababababab".into(),
            channel: 40,
            bw: 4,
            sae: "Sae0123456789abcdefghijk".into(),
            net_root: [7; 32],
            netcfg: cose::sign1(cose::CT_NETCFG, &cose::net_config_payload(&[0xab; 16], 1, None, "t", "US", "bm-abababababab", 40, 4, &[[4; 65]]), &[1; 64]),
            members: signed,
            secrets: vec![3],
        });
        if applied {
            r.state = netrec::APPLIED.into();
        }
        r.list = list;
        r.departed = departed;
        r
    }

    fn info() -> Value {
        Value::Map(vec![(Value::Uint(10), Value::Bytes(vec![0xab; 16]))])
    }

    /// (name, only in key 11) of a name source; "NoNet" / "NoList" / "NoInfo" otherwise
    fn shown(n: &teamview::Names) -> Vec<(String, bool)> {
        match n {
            teamview::Names::List(l) => l.iter().map(|x| (x.name.clone(), x.next)).collect(),
            teamview::Names::NoNet => vec![("NoNet".into(), false)],
            teamview::Names::NoList => vec![("NoList".into(), false)],
            teamview::Names::NoInfo => vec![("NoInfo".into(), false)],
        }
    }

    fn s(v: &[(&str, bool)]) -> Vec<(String, bool)> {
        v.iter().map(|(a, b)| (a.to_string(), *b)).collect()
    }

    // T-A11 (admin, net/): the signed list ∪ key 11's applied (join2) and approved (remote) entries, joining never; a
    // node removed earlier and approved again (in key 14) is named — no removed-list check (v2.3 R5-1b). Old records:
    // no key 11 -> members() from key 8 (applied: its entries; pending: joining -> the signed list only). Key 11 that
    // does not decode -> no list (fail-closed). Negative controls: a removed-list check added -> 「遠端」 missing;
    // applied dropped / joining kept / the union dropped -> FAIL.
    #[test]
    fn t_a11_admin_name_source() {
        use MemberState::*;
        let list = vec![
            member(0xa1, "node-0001", Some(OWN), Applied),
            member(0xa2, "第二台", Some(B), Applied),
            member(0xa3, "遠端", Some(C), Approved),
            member(0xa4, "加入中", Some(D), Joining),
        ];
        let gone = vec![netrec::Departed { dac_hash: [0xa3; 32], owner_pub: [4; 65], name: "遠端".into() }];
        let r = net(signed(&[(0xa1, "node-0001", Some(OWN))]), true, Some(list), Some(gone));
        assert!(r.removed_ever().unwrap().contains(&[0xa3; 32]), "setup: 「遠端」 was removed before");
        let (n, own) = team_names(Some(&info()), Some(&[0xa1; 32]), Some(&netrec::encode(&r)), false);
        assert_eq!(shown(&n), s(&[("node-0001", false), ("第二台", true), ("遠端", true)]));
        assert_eq!(own, None, "an admin's title comes from the name source");
        let v = teamview::team_view_with(true, Some(&Value::Map(vec![(Value::Uint(9), Value::Array(vec![]))])), &n, Some(&[0xa1; 32]), None);
        assert_eq!(v.title, "全隊（僅供參考；由『node-0001』看到）");

        // an old record without key 11
        let old = net(signed(&[(0xa1, "node-0001", Some(OWN)), (0xa2, "客廳", Some(A))]), true, None, None);
        assert_eq!(shown(&team_names(Some(&info()), None, Some(&netrec::encode(&old)), false).0), s(&[("node-0001", false), ("客廳", false)]));
        let pending = net(signed(&[(0xa1, "node-0001", Some(OWN))]), false, None, None);
        assert_eq!(shown(&team_names(Some(&info()), None, Some(&netrec::encode(&pending)), false).0), s(&[("node-0001", false)]));

        // key 11 that does not decode: the whole record fails -> no list
        let Value::Map(mut m) = cbor::decode(&netrec::encode(&r)).unwrap() else { panic!() };
        for e in m.iter_mut().filter(|e| e.0 == Value::Uint(11)) {
            e.1 = Value::Uint(1);
        }
        let bad = cbor::encode(&Value::Map(m));
        assert_eq!(shown(&team_names(Some(&info()), None, Some(&bad), false).0), s(&[("NoList", false)]));
        // no record of this network on the phone; the node in no network (info key 10 absent)
        assert_eq!(shown(&team_names(Some(&info()), None, None, false).0), s(&[("NoList", false)]));
        assert_eq!(shown(&team_names(Some(&Value::Map(vec![])), None, Some(&netrec::encode(&r)), false).0), s(&[("NoNet", false)]));
        // the info read failed: unknown, never 「not in your network」 (code review A-m2)
        assert_eq!(shown(&team_names(None, Some(&[0xa1; 32]), Some(&netrec::encode(&r)), false).0), s(&[("NoInfo", false)]));
        assert_eq!(shown(&team_names(None, None, None, true).0), s(&[("NoInfo", false)]));
    }

    // T-A11 (member, mnet/): the signed list only (a node joined later is not named), and the title's own name from
    // mnet/ key 7 when that is this node — the H5 case 「由『02 的名稱』看到」 for a node not yet in the signed list.
    // Negative control: the title from the signed list only -> 「這台節點」 -> FAIL.
    #[test]
    fn t_a11_member_name_source_and_title() {
        let mnet = batman_proto::mrec::MNet {
            net_id: [0xab; 16],
            version: 1,
            netcfg: vec![1],
            members: signed(&[(0xa2, "客廳", Some(A))]),
            secrets: vec![3],
            net_root: [7; 32],
            me: Some(member(0xa5, "02 的名稱", Some(B), MemberState::Applied)),
            invite_hash: [1; 32],
            versions: None,
            node_secrets: vec![],
            switch: None,
        }
        .encode();
        let (n, own) = team_names(Some(&info()), Some(&[0xa5; 32]), Some(&mnet), true);
        assert_eq!(shown(&n), s(&[("客廳", false)]));
        assert_eq!(own.as_deref(), Some("02 的名稱"));
        let v = teamview::team_view_with(true, Some(&Value::Map(vec![(Value::Uint(9), Value::Array(vec![]))])), &n, Some(&[0xa5; 32]), own.as_deref());
        assert_eq!(v.title, "全隊（僅供參考；由『02 的名稱』看到）");
        // key 7 names another node of this phone: not this one's title
        assert_eq!(team_names(Some(&info()), Some(&[0xa6; 32]), Some(&mnet), true).1, None);
    }
}

#[cfg(test)]
mod member_tests {
    use super::*;

    #[test]
    fn m18_status_page_view() {
        let t = |k: &str| Value::Text(k.into());
        // a claimed node, not joined (code 7), up 600 s: the verdict, info key 4 as the version (never key 15 image)
        let st = Value::Map(vec![
            (Value::Uint(1), Value::Uint(1)),
            (Value::Uint(2), Value::Uint(2)),
            (Value::Uint(3), Value::Uint(2)),
            (Value::Uint(5), Value::Map(vec![(Value::Uint(1), Value::Uint(7)), (Value::Uint(2), t("NOT_JOINED SEARCHING"))])),
            (Value::Uint(15), Value::Map(vec![(t("image"), t("OpenMANET 1.8.0")), (t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("31")), (t("plinks"), Value::Uint(0))]))])),
        ]);
        let info = Value::Map(vec![(Value::Uint(4), t("fw")), (Value::Uint(10), Value::Bytes(vec![0xab; 16]))]);
        let v = status_view_of(Some(&Ok(st.clone())), Some(&info), true, false, statuspage::JoinButton::Member);
        assert_eq!((v.color.as_str(), v.row.as_str(), v.node_state, v.version.as_str()), ("red", "7", 1, "fw"));
        assert_eq!(v.sentence, "這台還沒加入隊伍網路 — 請按「加入網路」");
        // S20 fix 1: the admin phone's button
        let v = status_view_of(Some(&Ok(st.clone())), Some(&info), true, false, statuspage::JoinButton::of(true, false));
        assert_eq!(v.sentence, "這台還沒加入隊伍網路 — 請按「加入網路」");
        assert_eq!((v.lag_note.as_str(), v.warning.as_str(), v.note.as_str(), v.rate_note.as_str()), ("", "", "", ""));
        // 329-takeover R1: joined (k1 2), CRIT (k2 2), no code, plinks 1 -> the note, no warning
        let joined = Value::Map(vec![
            (Value::Uint(1), Value::Uint(2)),
            (Value::Uint(2), Value::Uint(2)),
            (Value::Uint(3), Value::Uint(1)),
            (Value::Uint(15), Value::Map(vec![(t("join"), Value::Map(vec![(t("snr_db"), t("45")), (t("plinks"), Value::Uint(1))]))])),
        ]);
        let j = status_view_of(Some(&Ok(joined)), Some(&info), true, false, statuspage::JoinButton::Member);
        assert_eq!((j.warning.as_str(), j.note.as_str()), ("", statuspage::NOTE_JOINED_CRIT));
        assert!(!v.sentence.contains("SEARCHING") && !v.sentence.contains("OpenMANET"), "the main screen has no node English");
        assert!(v.tech.iter().any(|l| l.contains("SEARCHING")) && v.tech.iter().any(|l| l.contains("OpenMANET 1.8.0")));
        assert_eq!(v.net_id, "ab".repeat(16));
        // no key 10 (not in a network, or a member-role answer): no network id, so no name can be shown
        let v = status_view_of(Some(&Ok(st)), Some(&Value::Map(vec![(Value::Uint(4), t("fw"))])), true, false, statuspage::JoinButton::Member);
        assert_eq!(v.net_id, "");
        // never read / an error code / E_RATE without an earlier read
        assert_eq!(status_view_of(None, None, true, false, statuspage::JoinButton::Member).row, "2");
        let v = status_view_of(Some(&Err(6)), None, true, false, statuspage::JoinButton::Member);
        assert_eq!((v.row.as_str(), v.node_state, v.color.as_str()), ("1", -1, "grey"));
        let v = status_view_of(Some(&Err(12)), None, true, true, statuspage::JoinButton::Member);
        assert_eq!((v.row.as_str(), v.rate_note.as_str()), ("2'", "太快了，請稍等一秒"));
        // the membership line
        assert_eq!(status_membership_line(2, "ab".repeat(16), Some("家裡網路".into())), "網路：家裡網路（已是隊員）");
        assert_eq!(status_membership_line(2, "ab".repeat(16), None), "網路：別支手機建立的網路");
        assert_eq!(status_membership_line(2, String::new(), None), "網路：（讀不到名稱）");
        assert_eq!(status_membership_line(1, String::new(), None), "已認領，還沒加入網路");
        assert_eq!(status_membership_line(-1, "ab".repeat(16), Some("x".into())), "");
    }

    /// one status-page read on `s`: status answered `st`, info answered (unless the status read ends it); the Answer line
    fn page_read(s: &mut OwnerSession, n: &mut super::tests::FakeNode, st: Result<Value, u64>) -> String {
        let mut step = s.request_status_page().unwrap();
        let mut st = Some(st);
        loop {
            match step.kind {
                OwnerKind::Write => {
                    let (id, verb) = n.request(&step.frames);
                    let r = match verb.as_str() {
                        "status" => st.take().unwrap(),
                        "info" => Ok(Value::Map(vec![(Value::Uint(4), Value::Text("fw".into()))])),
                        v => panic!("unexpected {v}"),
                    };
                    let mut next = None;
                    for f in n.answer(id, r) {
                        next = s.on_frame(f).or(next);
                    }
                    step = next.unwrap();
                }
                OwnerKind::Answer => return step.detail,
                k => panic!("unexpected step {k:?}"),
            }
        }
    }

    /// status page §2-5: a status read refused with E_RATE keeps the earlier verdict; the first read refused with E_RATE
    /// is row 2'.
    #[test]
    fn status_page_rate_limit_keeps_the_earlier_read() {
        let t = |k: &str| Value::Text(k.into());
        let joined = Value::Map(vec![
            (Value::Uint(1), Value::Uint(2)),
            (Value::Uint(2), Value::Uint(0)),
            (Value::Uint(15), Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("31")), (t("plinks"), Value::Uint(1))]))])),
        ]);
        let (mut s, mut n) = super::tests::logged_in();
        // first read refused: row 2' with the note
        assert_eq!(page_read(&mut s, &mut n, Err(12)), "[STATUS] 狀態已更新");
        let v = s.status_view(false, true);
        assert_eq!((v.row.as_str(), v.fresh, v.rate_note.as_str()), ("2'", true, "太快了，請稍等一秒"));
        // a good read, then E_RATE: the good verdict stays, marked not fresh
        assert_eq!(page_read(&mut s, &mut n, Ok(joined)), "[STATUS] 狀態已更新");
        let v = s.status_view(false, true);
        assert_eq!((v.row.as_str(), v.fresh, v.rate_note.as_str(), v.version.as_str()), ("3", true, "", "fw"));
        assert_eq!(page_read(&mut s, &mut n, Err(12)), "[STATUS] 太快了，請稍等一秒");
        let v = s.status_view(false, true);
        assert_eq!((v.row.as_str(), v.fresh, v.rate_note.as_str(), v.version.as_str()), ("3", false, "太快了，請稍等一秒", "fw"));
        // another error code is not kept back: it is shown (row 2')
        assert_eq!(page_read(&mut s, &mut n, Err(3)), "[STATUS] 狀態已更新");
        assert_eq!(s.status_view(false, true).row, "2'");
    }

    /// #329 UX plan §6 (F12): a kept session is read again and again, by the status page and by a console that only
    /// reads. status → settings → status → info → status on one session: each answer is its own request's, each
    /// status page is the read just made and is fresh, and a read in between leaves the page as it was.
    #[test]
    fn a_kept_session_answers_each_read_with_its_own_and_every_status_is_fresh() {
        let t = |k: &str| Value::Text(k.into());
        let m = |kv: Vec<(u64, Value)>| Value::Map(kv.into_iter().map(|(k, v)| (Value::Uint(k), v)).collect());
        let not_joined = m(vec![
            (1, Value::Uint(1)),
            (2, Value::Uint(2)),
            (3, Value::Uint(2)),
            (5, m(vec![(1, Value::Uint(7)), (2, t("NOT_JOINED SEARCHING"))])),
            (15, Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("31")), (t("plinks"), Value::Uint(0))]))])),
        ]);
        let joined = m(vec![
            (1, Value::Uint(2)),
            (2, Value::Uint(0)),
            (15, Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("31")), (t("plinks"), Value::Uint(1))]))])),
        ]);
        // one request: every node request answered from `answers` in order; the verbs the node saw and the Answer step
        fn ask(s: &mut OwnerSession, n: &mut super::tests::FakeNode, mut step: OwnerStep, answers: Vec<Value>) -> (Vec<String>, OwnerStep) {
            let mut verbs = vec![];
            let mut answers = answers.into_iter();
            loop {
                match step.kind {
                    OwnerKind::Write => {
                        let (id, verb) = n.request(&step.frames);
                        verbs.push(verb);
                        let mut next = None;
                        for f in n.answer(id, Ok(answers.next().expect("an answer for each request"))) {
                            next = s.on_frame(f).or(next);
                        }
                        step = next.expect("a step after the node's answer");
                    }
                    OwnerKind::Answer => return (verbs, step),
                    k => panic!("a read asks nothing else: {k:?}"),
                }
            }
        }
        let page = |s: &OwnerSession| {
            let v = s.status_view(false, true);
            (v.row, v.version, v.fresh, v.rate_note)
        };
        let shown = |row: &str, ver: &str| (row.to_string(), ver.to_string(), true, String::new());
        let (mut s, mut n) = super::tests::logged_in();

        // status 1
        let st = s.request_status_page().unwrap();
        let (verbs, a) = ask(&mut s, &mut n, st, vec![not_joined.clone(), m(vec![(4, t("v1"))])]);
        assert_eq!((verbs, a.detail.as_str()), (vec!["status".to_string(), "info".to_string()], "[STATUS] 狀態已更新"));
        assert_eq!(page(&s), shown("7", "v1"));

        // settings: its own answer; the page is still status 1
        let st = s.request_settings().unwrap();
        let (verbs, a) = ask(&mut s, &mut n, st, vec![m(vec![(1, t("BCM2711-6c89")), (2, t("US"))])]);
        assert_eq!(verbs, ["settings/get"]);
        let got = a.settings.clone().expect("the settings answer carries the settings");
        assert_eq!((got.read, got.name.as_str(), got.country.as_str()), (true, "BCM2711-6c89", "US"));
        assert!(a.detail.starts_with("目前設定：") && a.info.is_empty(), "{}", a.detail);
        assert_eq!(page(&s), shown("7", "v1"));

        // status 2: the new read, fresh
        let st = s.request_status_page().unwrap();
        let (verbs, a) = ask(&mut s, &mut n, st, vec![joined, m(vec![(4, t("v2"))])]);
        assert_eq!((verbs, a.detail.as_str()), (vec!["status".to_string(), "info".to_string()], "[STATUS] 狀態已更新"));
        assert_eq!(a.settings, None);
        assert_eq!(page(&s), shown("3", "v2"));

        // info: its own body as it came; the page is still status 2 (its version is not this info's)
        let raw = m(vec![(4, t("raw")), (9, Value::Uint(1))]);
        let st = s.request_info().unwrap();
        let (verbs, a) = ask(&mut s, &mut n, st, vec![raw.clone()]);
        assert_eq!(verbs, ["info"]);
        assert_eq!((a.detail.as_str(), a.info.clone(), a.settings.clone()), ("[INFO] 已讀取", cbor::encode(&raw), None));
        assert_eq!(page(&s), shown("3", "v2"));

        // status 3
        let st = s.request_status_page().unwrap();
        let (verbs, a) = ask(&mut s, &mut n, st, vec![not_joined, m(vec![(4, t("v3"))])]);
        assert_eq!((verbs, a.detail.as_str()), (vec!["status".to_string(), "info".to_string()], "[STATUS] 狀態已更新"));
        assert!(a.info.is_empty());
        assert_eq!(page(&s), shown("7", "v3"));
    }

    #[test]
    fn m10_forgetting_an_approved_node_says_it_revokes_nothing() {
        let mut r = NetRec::made(joinflow::NetRecord {
            net_id: [0xab; 16],
            mesh_id: "bm".into(),
            channel: 40,
            bw: 4,
            sae: "S".repeat(24),
            net_root: [7; 32],
            netcfg: vec![1],
            members: batman_proto::cose::sign1(
                batman_proto::cose::CT_MEMBERS,
                &batman_proto::cose::member_list_payload(&[0xab; 16], 1, None, &[batman_proto::cose::Member { dac_pub_hash: &[0xa1; 32], ecdh_pub: &[4; 65], name: "c", owner_pub: &[4; 65], owner_enc_pub: &[4; 65], mesh_addr: None }]),
                &[1; 64],
            ),
            secrets: vec![3],
        });
        r.state = netrec::APPLIED.into();
        r.list = Some(vec![netrec::Member { known: None, mesh_addr: None, dac_pub_hash: [0xb2; 32], ecdh_pub: [4; 65], name: "隊員".into(), owner_pub: [4; 65], owner_enc_pub: [4; 65], device_id: None, state: MemberState::Approved, prev_country: None }]);
        let v = net_summary(netrec::encode(&r)).unwrap();
        assert!(v.members[0].approved && !v.members[0].joining);
        // remove-member §3.6 (T39): another person's approved node is removed with the person, never forgotten
        let e = net_forget_joining(netrec::encode(&r), 3, nodecert::hex_lower(&[0xb2; 32])).err().unwrap();
        assert!(e.contains("不會撤銷他已拿到的網路金鑰") && e.contains("移除這個人"), "{e}");
        assert!(!e.contains(&"S".repeat(24)));
    }
}

#[cfg(test)]
mod member_review_tests {
    use super::*;

    #[test]
    fn member_mode_any_dropped_entry_needs_a_new_invite() {
        use join2flow::End as E;
        for (f, r) in [
            (Fail::NotApplied(11), Revert::Reverted { country: "JP".into() }),
            (Fail::OtherNetwork, Revert::NoChange),
            (Fail::Rejected, Revert::Reverted { country: "JP".into() }),
        ] {
            let t = member_join_text(&E::Failed(f.clone(), r), "n", "2233");
            assert!(t.ends_with("；需要新的邀請"), "{f:?}: {t}");
        }
        // NotSent puts the entry back (join2flow after_fail): a retry, not a new invite
        let t = member_join_text(&E::Failed(Fail::NotSent(12), Revert::NoChange), "n", "2233");
        assert!(!t.contains("需要新的邀請"), "{t}");
        // the entry stays (the country could not be put back): no new invite yet
        let t = member_join_text(&E::Failed(Fail::Rejected, Revert::NotReverted { now: "US".into(), was: "JP".into() }), "n", "2233");
        assert!(!t.contains("需要新的邀請"), "{t}");
    }

    #[cfg(feature = "dev-trust")]
    #[test]
    fn nothing_else_runs_while_a_join_request_is_made() {
        use batman_proto::{cose, invite as inv, sig as s};
        let k = p256::ecdsa::SigningKey::from_slice(&[0x66; 32]).unwrap();
        let admin: [u8; 65] = k.verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap();
        let sign = |ct: &str, p: &[u8]| {
            use p256::ecdsa::signature::Signer;
            let sg: p256::ecdsa::Signature = k.sign(&cose::sign1_tbs(ct, cose::label_of(ct).unwrap(), p));
            cose::sign1(ct, p, &s::der_to_raw_low_s(sg.to_der().as_bytes()).unwrap())
        };
        let net_id = [0x5a; 16];
        let cfg = sign(cose::CT_NETCFG, &cose::net_config_payload(&net_id, 1, None, "n", "US", "bm-5a", 40, 4, &[admin]));
        let invite = sign(cose::CT_INVITE, &inv::invite_payload(&net_id, &[1; 16], cbor::decode(&cfg).unwrap(), &admin));
        let (mut sess, mut n) = super::tests::logged_in();
        sess.node_cert_raw = Some(vec![0xa0]);
        let st = sess.request_joinreq(inv::qr_hex(inv::QR_INVITE, &invite), "x".into(), 0, None, vec![4; 65]).unwrap();
        let st = super::tests::past_addr_read(&mut sess, &mut n, st);
        assert_eq!(st.kind, OwnerKind::Sign, "sig_enc asked: the request is in flight");
        let busy = |r: Result<OwnerStep, String>, what: &str| assert_eq!(r.err().as_deref(), Some(JOINREQ_BUSY), "{what}");
        busy(sess.request_status(), "status");
        busy(sess.request_settings(), "settings/get");
        busy(sess.request_set_country("JP".into()), "settings/set");
        busy(sess.request_status_page(), "status page");
        busy(sess.request_make_network("n".into(), 40, vec![4; 65], vec![4; 65]), "make network");
        busy(sess.request_join_network(vec![0xa0], 1, vec![4; 65], vec![4; 65], false), "join network");
        busy(sess.request_member_join(vec![0xa0], 1), "member join");
        busy(sess.request_joinreq("a1".into(), "x".into(), 0, None, vec![4; 65]), "a second request");
    }
}

#[cfg(test)]
mod member_review2_tests {
    use super::*;

    #[test]
    fn not_sent_keeps_the_entry_so_no_new_invite() {
        use join2flow::End as E;
        for r in [Revert::NoChange, Revert::Reverted { country: "JP".into() }] {
            let t = member_join_text(&E::Failed(Fail::NotSent(12), r), "n", "2233");
            assert!(!t.contains("需要新的邀請") && t.contains("還沒送出"), "{t}");
        }
        for f in [Fail::Rejected, Fail::OtherNetwork, Fail::NotApplied(11)] {
            assert!(member_join_text(&E::Failed(f.clone(), Revert::NoChange), "n", "2233").ends_with("；需要新的邀請"), "{f:?}");
        }
    }

    /// a logged-in session and a valid invite hex (admin key 0x66, network "n")
    #[cfg(feature = "dev-trust")]
    fn session_and_invite() -> (OwnerSession, String, super::tests::FakeNode) {
        use batman_proto::{cose, invite as inv, sig as s};
        let k = p256::ecdsa::SigningKey::from_slice(&[0x66; 32]).unwrap();
        let admin: [u8; 65] = k.verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap();
        let sign = |ct: &str, p: &[u8]| {
            use p256::ecdsa::signature::Signer;
            let sg: p256::ecdsa::Signature = k.sign(&cose::sign1_tbs(ct, cose::label_of(ct).unwrap(), p));
            cose::sign1(ct, p, &s::der_to_raw_low_s(sg.to_der().as_bytes()).unwrap())
        };
        let net_id = [0x5a; 16];
        let cfg = sign(cose::CT_NETCFG, &cose::net_config_payload(&net_id, 1, None, "n", "US", "bm-5a", 40, 4, &[admin]));
        let invite = sign(cose::CT_INVITE, &inv::invite_payload(&net_id, &[1; 16], cbor::decode(&cfg).unwrap(), &admin));
        let (mut sess, n) = super::tests::logged_in();
        sess.node_cert_raw = Some(vec![0xa0]);
        (sess, inv::qr_hex(inv::QR_INVITE, &invite), n)
    }

    #[cfg(feature = "dev-trust")]
    #[test]
    fn a_failed_owner_signature_ends_the_request() {
        let (mut s, hex, mut n) = session_and_invite();
        let st = s.request_joinreq(hex, "x".into(), 0, None, vec![4; 65]).unwrap();
        assert_eq!(super::tests::past_addr_read(&mut s, &mut n, st).kind, OwnerKind::Sign);
        // the Keystore failed: Dart passes an empty signature
        let st = s.signed(vec![]).unwrap();
        assert!(st.detail.starts_with("[REQ_FAIL] 申請沒有成功"), "{}", st.detail);
        assert!(s.request_status().is_ok(), "the session is usable again");
    }

    #[cfg(feature = "dev-trust")]
    #[test]
    fn no_join_request_while_an_owner_op_or_confirm_is_open() {
        let (mut s, hex, _) = session_and_invite();
        s.request_set_country("JP".into()).unwrap(); // op/nonce outstanding, owner-op pending
        assert!(s.request_joinreq(hex.clone(), "x".into(), 0, None, vec![4; 65]).is_err());
        assert!(s.joinreq.is_none());
        // and a confirm-network refused during a join request leaves nothing behind
        let (mut s, hex, mut n) = session_and_invite();
        let st = s.request_joinreq(hex, "x".into(), 0, None, vec![4; 65]).unwrap();
        super::tests::past_addr_read(&mut s, &mut n, st);
        let rec = netrec::encode(&NetRec::made(joinflow::NetRecord {
            net_id: [1; 16],
            mesh_id: String::new(),
            channel: 40,
            bw: 4,
            sae: String::new(),
            net_root: [0; 32],
            netcfg: vec![],
            members: vec![],
            secrets: vec![],
        }));
        assert_eq!(s.request_confirm_network(rec, 1).err().as_deref(), Some(JOINREQ_BUSY));
        assert!(s.confirm.is_none(), "no stale confirm");
    }
}

#[cfg(test)]
mod member_review3_tests {
    use super::*;

    fn answer_nonce(s: &mut OwnerSession, n: &mut super::tests::FakeNode, st: &OwnerStep, body: Value) -> OwnerStep {
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "op/nonce");
        let mut next = None;
        for f in n.answer(id, Ok(body)) {
            next = s.on_frame(f).or(next);
        }
        next.unwrap()
    }

    #[test]
    fn a_bad_nonce_answer_ends_the_owner_op() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_country("JP".into()).unwrap();
        let a = answer_nonce(&mut s, &mut n, &st, Value::Map(vec![]));
        assert!(a.detail.contains("節點的回應不完整"), "{}", a.detail);
        assert!(matches!(&s.st, St::Conn { op: None, .. }), "the owner-op is over");
    }

    #[cfg(feature = "dev-trust")]
    #[test]
    fn join_request_guards_each_condition() {
        // an owner-op whose nonce came back (connection idle, op still set) -> refused
        let (mut s, mut n) = super::tests::logged_in();
        s.node_cert_raw = Some(vec![0xa0]);
        let st = s.request_set_country("JP".into()).unwrap();
        let a = answer_nonce(&mut s, &mut n, &st, Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))]));
        assert_eq!(a.kind, OwnerKind::Sign);
        assert!(s.request_joinreq("a1".into(), "x".into(), 0, None, vec![4; 65]).err().unwrap().starts_with("還沒連線到節點"), "op set");
        // a plain request outstanding (op None) -> refused
        let (mut s, _n) = super::tests::logged_in();
        s.node_cert_raw = Some(vec![0xa0]);
        s.request_status().unwrap();
        assert!(s.request_joinreq("a1".into(), "x".into(), 0, None, vec![4; 65]).err().unwrap().starts_with("還沒連線到節點"), "outstanding");
        // after a bad nonce answer the request is possible again (the gate passes; this hex is not an invite)
        let (mut s, mut n) = super::tests::logged_in();
        s.node_cert_raw = Some(vec![0xa0]);
        let st = s.request_set_country("JP".into()).unwrap();
        answer_nonce(&mut s, &mut n, &st, Value::Map(vec![]));
        let r = s.request_joinreq("a1".into(), "x".into(), 0, None, vec![4; 65]).unwrap();
        let r = super::tests::past_addr_read(&mut s, &mut n, r);
        assert!(r.detail.starts_with("[REQ_FAIL] 申請沒有成功：這不是正確的碼"), "{}", r.detail);
    }
}

/// 254-app-leave v4.1 §6 T2: the leave flow over a fake node — verbs, the `sent` flag, the info read on every non-zero
/// reply and on a signature failure, no record write ever.
#[cfg(test)]
mod leave_tests {
    use super::*;
    use p256::ecdsa::signature::Signer;

    fn info(k10: bool, k11: Option<bool>) -> Value {
        let mut m = vec![(Value::Uint(7), Value::Uint(2))];
        if k10 {
            m.push((Value::Uint(10), Value::Bytes(vec![0x5a; 16])));
        }
        if let Some(b) = k11 {
            m.push((Value::Uint(11), Value::Bool(b)));
        }
        Value::Map(m)
    }

    struct Run {
        verbs: Vec<String>,
        sent: Vec<bool>,
        answer: String,
        left: bool,
    }

    /// one leave: op/nonce answered `nonce`, the owner key signs (or fails), network/leave answered `leave`, info `inf`
    fn run(nonce: Result<Value, u64>, sign_ok: bool, leave: Result<Value, u64>, inf: Result<Value, u64>) -> (OwnerSession, super::tests::FakeNode, Run) {
        let (mut s, mut n) = super::tests::logged_in();
        let mut r = Run { verbs: vec![], sent: vec![], answer: String::new(), left: false };
        let (mut nonce, mut leave, mut inf) = (Some(nonce), Some(leave), Some(inf));
        let mut st = s.request_leave_network().unwrap();
        loop {
            st = match st.kind {
                OwnerKind::Write => {
                    r.sent.push(st.sent);
                    let (id, verb) = n.request(&st.frames);
                    let a = match verb.as_str() {
                        "op/nonce" => nonce.take().unwrap(),
                        "network/leave" => leave.take().unwrap(),
                        "info" => inf.take().unwrap(),
                        v => panic!("unexpected {v}"),
                    };
                    r.verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.expect("a step after the node's answer")
                }
                OwnerKind::Sign => {
                    let der = if sign_ok {
                        let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
                        let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
                        sg.to_der().as_bytes().to_vec()
                    } else {
                        vec![] // the Keystore failed (nodes.dart passes an empty signature)
                    };
                    s.signed(der).unwrap()
                }
                OwnerKind::Answer => {
                    r.answer = st.detail;
                    r.left = st.left;
                    return (s, n, r);
                }
                k => panic!("a leave never writes a record or asks anything else: {k:?}"),
            };
        }
    }

    fn nonce() -> Result<Value, u64> {
        Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))]))
    }

    #[test]
    fn t2_reply_0_is_left_without_an_info_read() {
        let (_, _, r) = run(nonce(), true, Ok(Value::Map(vec![])), Ok(info(true, Some(false))));
        assert_eq!(r.verbs, ["op/nonce", "network/leave"]);
        assert_eq!(r.sent, [false, true], "only the write carrying network/leave is marked sent");
        assert_eq!((r.answer.as_str(), r.left), ("[LEFT] 已離開隊伍網路", true));
    }

    #[test]
    fn t2_not_sent_reads_info_for_the_wording() {
        // op/nonce 7 (busy): not sent, no reboot, whatever info says
        let (_, _, r) = run(Err(7), true, Ok(Value::Map(vec![])), Ok(info(true, Some(true))));
        assert_eq!(r.verbs, ["op/nonce", "info"]);
        assert_eq!(r.sent, [false, false]);
        assert!(r.answer.contains("沒有送出") && !r.answer.contains("重新開機") && !r.answer.contains("還在隊伍網路上"), "{}", r.answer);
        assert!(!r.left);
        // op/nonce 3
        let (_, _, r) = run(Err(3), true, Ok(Value::Map(vec![])), Ok(info(true, Some(false))));
        assert!(r.answer.contains("\u{1E}代碼 3\u{1F}") && !r.answer.contains("重新開機"), "{}", r.answer);
        // the signature failed: through info and leave_outcome, not a direct answer
        let (_, _, r) = run(nonce(), false, Ok(Value::Map(vec![])), Ok(info(true, Some(false))));
        assert_eq!(r.verbs, ["op/nonce", "info"]);
        assert!(r.answer.contains("手機簽章失敗") && r.answer.contains("沒有送出") && !r.answer.contains("重新開機"), "{}", r.answer);
    }

    #[test]
    fn t2_sent_errors_read_info() {
        // 7 after a commit (key 10 gone, nothing unfinished): already out — not Busy, not Left
        let (_, _, r) = run(nonce(), true, Err(7), Ok(info(false, Some(false))));
        assert_eq!(r.verbs, ["op/nonce", "network/leave", "info"]);
        assert_eq!(r.answer, "[LEFT] 這台已經不在隊伍網路裡");
        assert!(!r.left, "not a reply 0: no re-read");
        // 7 while still a member: what is seen now, never 「沒有離開」
        let (_, _, r) = run(nonce(), true, Err(7), Ok(info(true, Some(false))));
        assert!(r.answer.contains("現在還在隊伍網路裡") && !r.answer.contains("沒有離開"), "{}", r.answer);
        // 11 + unfinished: Unfinished
        let (_, _, r) = run(nonce(), true, Err(11), Ok(info(false, Some(true))));
        assert!(r.answer.contains("等一下再按一次「離開網路」，或重新開機一次"), "{}", r.answer);
        // 3 while a member: press again (re-authorise)
        let (_, _, r) = run(nonce(), true, Err(3), Ok(info(true, Some(false))));
        assert!(r.answer.contains("會重新取得授權"), "{}", r.answer);
        // info refused: unknown
        let (_, _, r) = run(nonce(), true, Err(11), Err(12));
        assert_eq!(r.answer, "[REQ_FAIL] 結果不明 — 請重新連線後看狀態頁");
    }

    /// leave v4.1 §2: the one status-page read right after a reply 0 cuts the k1 = 1 join sentence; the next does not.
    #[test]
    fn the_read_after_left_cuts_once() {
        let t = |k: &str| Value::Text(k.into());
        let claimed = Value::Map(vec![
            (Value::Uint(1), Value::Uint(1)),
            (Value::Uint(5), Value::Map(vec![(Value::Uint(1), Value::Uint(1)), (Value::Uint(2), t("NOT_JOINED"))])),
            (Value::Uint(15), Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("")), (t("plinks"), Value::Uint(0))]))])),
        ]);
        let (mut s, mut n, r) = run(nonce(), true, Ok(Value::Map(vec![])), Ok(info(true, Some(false))));
        assert!(r.left);
        // one status-page read on the same session: status, then info
        let mut page = |s: &mut OwnerSession| -> String {
            let mut step = s.request_status_page().unwrap();
            let mut answers = vec![Ok(info(false, Some(false))), Ok(claimed.clone())];
            loop {
                match step.kind {
                    OwnerKind::Write => {
                        let (id, _) = n.request(&step.frames);
                        let mut next = None;
                        for f in n.answer(id, answers.pop().unwrap()) {
                            next = s.on_frame(f).or(next);
                        }
                        step = next.unwrap();
                    }
                    OwnerKind::Answer => return s.status_view(true, false).sentence,
                    k => panic!("unexpected {k:?}"),
                }
            }
        };
        assert_eq!(page(&mut s), "這台還沒加入隊伍網路", "the read right after leaving: no invitation to join");
        assert_eq!(page(&mut s), "這台還沒加入隊伍網路 — 請按「加入網路」", "the next read: normal again");
    }

    /// a transport error while the leave (or its info read) is outstanding (code review A-m2)
    #[test]
    fn a_broken_link_mid_leave_ends_with_the_leave_line() {
        // the network/leave write went out; the answer arrives corrupted
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_leave_network().unwrap();
        let (id, _) = n.request(&st.frames);
        let mut next = None;
        for f in n.answer(id, nonce()) {
            next = s.on_frame(f).or(next);
        }
        let st = next.unwrap();
        assert_eq!(st.kind, OwnerKind::Sign);
        let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
        let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
        let st = s.signed(sg.to_der().as_bytes().to_vec()).unwrap();
        assert!(st.sent);
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "network/leave");
        let mut frames = n.answer(id, Ok(Value::Map(vec![])));
        let last = frames.last_mut().unwrap();
        let x = last.len() - 1;
        last[x] ^= 0xff; // the AEAD tag no longer matches
        let mut end = None;
        for f in frames {
            end = s.on_frame(f).or(end);
        }
        let end = end.expect("a step");
        assert_eq!((end.kind, end.detail.as_str()), (OwnerKind::Ended, "[REQ_FAIL] 結果不明 — 請重新連線後看狀態頁"));
        // not sent (op/nonce refused) and the info read breaks: still "not sent"
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_leave_network().unwrap();
        let (id, _) = n.request(&st.frames);
        let mut next = None;
        for f in n.answer(id, Err(7)) {
            next = s.on_frame(f).or(next);
        }
        let st = next.unwrap();
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "info");
        let mut frames = n.answer(id, Ok(info(true, Some(false))));
        let last = frames.last_mut().unwrap();
        let x = last.len() - 1;
        last[x] ^= 0xff;
        let mut end = None;
        for f in frames {
            end = s.on_frame(f).or(end);
        }
        let end = end.unwrap();
        assert_eq!(end.kind, OwnerKind::Ended);
        assert!(end.detail.starts_with("[REQ_FAIL] 節點正在處理別的請求") && end.detail.contains("沒有送出"), "{}", end.detail);
        // any other request keeps the plain end
        assert_eq!(verb_text("network/leave"), "離開網路");
    }

    /// S4 §3 / T1 (code review A-m5): through status_view_of — row 6 of a member with info key 11 true: the verdict
    /// sentence has no reboot; the key 11 line (separate) has its 10-minute fallback.
    #[test]
    fn s4_reboot_property_through_the_view() {
        let t = |k: &str| Value::Text(k.into());
        let row6 = Value::Map(vec![
            (Value::Uint(1), Value::Uint(2)),
            (Value::Uint(2), Value::Uint(2)),
            (Value::Uint(5), Value::Map(vec![(Value::Uint(1), Value::Uint(8)), (Value::Uint(2), t("NOT_JOINED"))])),
            (Value::Uint(15), Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("31")), (t("plinks"), Value::Uint(0))]))])),
        ]);
        let v = status_view_of(Some(&Ok(row6)), Some(&info(true, Some(true))), true, false, statuspage::JoinButton::Admin);
        assert_eq!(v.row, "6");
        assert!(!v.sentence.contains("重新開機"), "{}", v.sentence);
        assert!(v.unfinished.contains("重新開機") && !v.unfinished_under_verdict, "{}", v.unfinished);
    }

    #[test]
    fn view_unfinished_and_leave_button() {
        let t = |k: &str| Value::Text(k.into());
        let claimed = Value::Map(vec![
            (Value::Uint(1), Value::Uint(1)),
            (Value::Uint(5), Value::Map(vec![(Value::Uint(1), Value::Uint(1)), (Value::Uint(2), t("NOT_JOINED"))])),
            (Value::Uint(15), Value::Map(vec![(t("uptime_s"), Value::Uint(600)), (t("join"), Value::Map(vec![(t("snr_db"), t("")), (t("plinks"), Value::Uint(0))]))])),
        ]);
        // key 10 absent, key 11 true: the line under the verdict, the join half cut, the button shown
        let v = status_view_of(Some(&Ok(claimed.clone())), Some(&info(false, Some(true))), true, false, statuspage::JoinButton::Admin);
        assert!(v.unfinished_under_verdict && v.unfinished.contains("可以再按「離開網路」"), "{}", v.unfinished);
        assert_eq!(v.sentence, "這台還沒加入隊伍網路");
        assert!(v.can_leave);
        // nothing unfinished, not a member: no line, the full sentence, no button
        let v = status_view_of(Some(&Ok(claimed)), Some(&info(false, Some(false))), true, false, statuspage::JoinButton::Admin);
        assert_eq!((v.unfinished.as_str(), v.can_leave), ("", false));
        assert_eq!(v.sentence, "這台還沒加入隊伍網路 — 請按「加入網路」");
        // the dialog
        let d = leave_confirm_text("2233".into(), String::new(), true, true);
        assert!(d[0].contains("…2233") && d[1].ends_with("讀不到這台目前的網路，無法確認這支手機能不能再加入。"));
    }
}

#[cfg(test)]
mod rm_tests {
    //! remove-member (docs/design/254-app-remove-member.md v6.4) through the bridge: T32 / T39 (forget), T38 A-m2
    //! (net_summary's creator flag), §3.5 (the status line), §2.0 rule 2 (the question), §3.2 (request_send_update
    //! over a session, its Wait step)
    use super::*;
    use batman_proto::cose;
    use batman_proto::rekey::{self, Rekey, Target};
    use p256::ecdsa::signature::Signer;

    fn key(b: u8) -> p256::ecdsa::SigningKey {
        p256::ecdsa::SigningKey::from_slice(&[b; 32]).unwrap()
    }
    fn pub65(b: u8) -> [u8; 65] {
        key(b).verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap()
    }
    fn der(b: u8, input: &[u8]) -> Vec<u8> {
        let s: p256::ecdsa::Signature = key(b).sign(input);
        s.to_der().as_bytes().to_vec()
    }
    fn sign1(ct: &str, p: &[u8]) -> Vec<u8> {
        cose::sign1(ct, p, &sig::der_to_raw_low_s(&der(0x66, &cose::sign1_tbs(ct, cose::label_of(ct).unwrap(), p))).unwrap())
    }
    fn entry(dac: u8, ecdh: u8, owner: u8, state: MemberState) -> netrec::Member {
        netrec::Member {
            dac_pub_hash: netrec::dac_hash(&pub65(dac)),
            ecdh_pub: pub65(ecdh),
            name: format!("n{dac:02x}"),
            owner_pub: pub65(owner),
            owner_enc_pub: pub65(0x22),
            device_id: Some(format!("aabbccddeeff00{dac:02x}{ecdh:02x}")),
            state,
            prev_country: None,
            known: None,
            mesh_addr: None,
        }
    }
    /// v1 (the session's node 0x55 / 0x43 the creator, this phone's owner 0x11, admin 0x66) with key 11 = `list`
    fn record(list: Vec<netrec::Member>, state: &str) -> NetRec {
        let id = [0x5a; 16];
        let c = entry(0x55, 0x43, 0x11, MemberState::Applied);
        let m = cose::Member { dac_pub_hash: &c.dac_pub_hash, ecdh_pub: &c.ecdh_pub, name: &c.name, owner_pub: &c.owner_pub, owner_enc_pub: &c.owner_enc_pub, mesh_addr: None };
        let base = joinflow::NetRecord {
            net_id: id,
            mesh_id: "bm-5a5a5a5a5a5a".into(),
            channel: 40,
            bw: 4,
            sae: "S".repeat(24),
            net_root: [7; 32],
            netcfg: sign1(cose::CT_NETCFG, &cose::net_config_payload(&id, 1, None, "t", "US", "bm-5a5a5a5a5a5a", 40, 4, &[pub65(0x66)])),
            members: sign1(cose::CT_MEMBERS, &cose::member_list_payload(&id, 1, None, &[m])),
            secrets: vec![3],
        };
        NetRec { base, state: state.into(), list: Some(list), invites: None, versions: None, departed: None }
    }
    fn rekeyed(r: &NetRec, t: Target) -> NetRec {
        let (mut f, mut a) = Rekey::start(&netrec::encode(r), 1, &pub65(0x66), &pub65(0x11), &t, &[]);
        loop {
            a = match a {
                rekey::Action::SignAdmin { tbs } => f.signed(&der(0x66, &tbs)).unwrap(),
                rekey::Action::Persist { plain, .. } => return netrec::decode(&plain).unwrap(),
                rekey::Action::Done(e) => panic!("{e:?}"),
            }
        }
    }

    #[test]
    fn t39_another_persons_approved_node_is_never_forgotten() {
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied), entry(0x57, 0x44, 0x31, MemberState::Approved)], "applied");
        let e = net_forget_joining(netrec::encode(&r), 1, nodecert::hex_lower(&netrec::dac_hash(&pub65(0x57)))).err().unwrap();
        assert!(e.contains("移除這個人"), "{e}");
    }

    #[test]
    fn t32_the_creators_joining_entry_is_forgotten_only_once_applied() {
        let h = nodecert::hex_lower(&netrec::dac_hash(&pub65(0x55)));
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Joining)], "applied");
        assert!(net_forget_joining(netrec::encode(&r), 1, h.clone()).is_ok());
        let p = record(vec![entry(0x55, 0x43, 0x11, MemberState::Joining)], "pending");
        assert_eq!(net_forget_joining(netrec::encode(&p), 1, h).err().unwrap(), "建立網路的節點不能忘記");
    }

    #[test]
    fn t38_net_summary_names_the_creator_only_while_pending_and_never_fails_on_an_empty_key_8() {
        let p = record(vec![entry(0x55, 0x43, 0x11, MemberState::Joining)], "pending");
        assert!(net_summary(netrec::encode(&p)).unwrap().members[0].creator, "pending: the forget button is withheld");
        let a = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied)], "applied");
        assert!(!net_summary(netrec::encode(&a)).unwrap().members[0].creator);
        // the last own node excluded: key 8 empty, the summary still opens
        let gone = rekeyed(&a, Target::Node(netrec::dac_hash(&pub65(0x55))));
        assert!(gone.creator().is_err(), "negative control: creator() fails on it");
        assert!(net_summary(netrec::encode(&gone)).unwrap().members.is_empty());
    }

    fn info(ver: u64, id: [u8; 16]) -> Value {
        Value::Map(vec![
            (Value::Uint(4), Value::Text("1.5.14-wsl.25+x".into())),
            (Value::Uint(9), Value::Uint(ver)),
            (Value::Uint(10), Value::Bytes(id.to_vec())),
            (Value::Uint(11), Value::Bool(false)),
        ])
    }
    fn node() -> Verified {
        Verified { device_id: "aabbccddeeff00112233".into(), dac_der: vec![], dac_pub: pub65(0x55), ecdh_pub: pub65(0x43), claim_sn: [0; 9], proof_pub: [4; 65], chip: false }
    }

    #[test]
    fn status_line_rules() {
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied), entry(0x57, 0x44, 0x31, MemberState::Approved)], "applied");
        let v2 = rekeyed(&r, Target::Person(pub65(0x31)));
        let plain = netrec::encode(&v2);
        // the admin: listed and behind -> the button
        let h = update_hint_of(Some(&info(1, [0x5a; 16])), Some(&node()), &pub65(0x11), &plain, false);
        assert!(h.button && h.line.contains("把新密碼送給節點"));
        // current -> nothing; another network -> nothing
        assert!(update_hint_of(Some(&info(2, [0x5a; 16])), Some(&node()), &pub65(0x11), &plain, false).line.is_empty());
        assert!(update_hint_of(Some(&info(1, [0x99; 16])), Some(&node()), &pub65(0x11), &plain, false).line.is_empty());
        // excluded (not in key 11) -> rule 1's sentence, no button
        let v3 = rekeyed(&v2, Target::Node(netrec::dac_hash(&pub65(0x55))));
        let h = update_hint_of(Some(&info(2, [0x5a; 16])), Some(&node()), &pub65(0x11), &netrec::encode(&v3), false);
        assert_eq!((h.line.as_str(), h.button), (super::super::rekey::NOT_LISTED, false));
        // a member phone without this node's current secrets -> the "ask the admin" line, no button (T37)
        let m = batman_proto::mrec::MNet {
            net_id: [0x5a; 16],
            version: 2,
            netcfg: v2.base.netcfg.clone(),
            members: v2.base.members.clone(),
            secrets: vec![],
            net_root: [7; 32],
            me: None,
            invite_hash: [0; 32],
            versions: None,
            node_secrets: vec![],
            switch: None,
        };
        let h = update_hint_of(Some(&info(1, [0x5a; 16])), Some(&node()), &pub65(0x31), &m.encode(), true);
        assert!(!h.button && h.line.contains("請隊長重新產生你的更新包"), "{}", h.line);
        // negative control: the admin phone never shows the member line for an excluded node
        assert!(!update_hint_of(Some(&info(2, [0x5a; 16])), Some(&node()), &pub65(0x11), &netrec::encode(&v3), false).line.contains("請隊長"));
    }

    // #255 T-M6 (255-member-switch-design-v3.md §5.4): the member's hint card, four cells. The card and the send's own
    // sentence (update_text NoSwitch) point the same way out. On the code before this change: cells 2 and 3 show the
    // button (and pressing it ends in NoSwitch).
    #[test]
    fn m6_the_members_hint_card_asks_for_the_switch_too() {
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied), entry(0x57, 0x44, 0x31, MemberState::Approved)], "applied");
        let v2 = rekeyed(&r, Target::Person(pub65(0x31)));
        let id = [0x5a; 16];
        let dac = netrec::dac_hash(&pub65(0x55));
        let sec = sign1(cose::CT_SECRETS, &cose::net_secrets_payload(&id, 2, &dac, &Value::Map(vec![])));
        let hash = cose::object_hash(&v2.base.netcfg).unwrap();
        let sw = |ver: u64| {
            let p = cbor::encode(&Value::Map(vec![(Value::Uint(1), Value::Bytes(id.to_vec())), (Value::Uint(2), Value::Uint(ver)), (Value::Uint(3), Value::Bytes(hash.to_vec()))]));
            sign1(cose::CT_SWITCH, &p)
        };
        let mnet = |k7: bool, secrets: bool, switch: Option<Vec<u8>>| batman_proto::mrec::MNet {
            net_id: id,
            version: 2,
            netcfg: v2.base.netcfg.clone(),
            members: v2.base.members.clone(),
            secrets: if k7 && secrets { sec.clone() } else { vec![] },
            net_root: [7; 32],
            me: k7.then(|| entry(0x55, 0x43, 0x31, MemberState::Applied)),
            invite_hash: [0; 32],
            versions: None,
            node_secrets: if !k7 && secrets { vec![batman_proto::mrec::NodeSecrets { dac_hash: dac, secrets: sec.clone() }] } else { vec![] },
            switch,
        };
        let hint = |m: &batman_proto::mrec::MNet| update_hint_of(Some(&info(1, id)), Some(&node()), &pub65(0x31), &m.encode(), true);
        let long = "這台還在舊密碼，這支手機少了這一版的切換指令 — 請隊長重新產生你的更新包；隊長那邊若顯示你已經是目前的版本，請讓這台離開網路再重新加入";
        let short = "這台還在舊密碼，這支手機少了這一版的切換指令 — 請隊長重新產生你的更新包";
        for k7 in [true, false] {
            // 1: the secrets and this version's switch -> the button
            let h = hint(&mnet(k7, true, Some(sw(2))));
            assert_eq!((h.line.as_str(), h.button), ("這台還在舊密碼 — 把新密碼送給節點", true), "k7 {k7}");
            // 2 / 3: the secrets, no switch (none, or another version's) -> no button, the way out by the kind of node
            for s in [None, Some(sw(1)), Some(vec![1, 2, 3])] {
                let h = hint(&mnet(k7, true, s));
                assert_eq!((h.line.as_str(), h.button), (if k7 { long } else { short }, false), "k7 {k7}");
            }
        }
        // 4: the key 7 node without secrets -> as before (the button; the send says NoSecrets)
        for s in [None, Some(sw(2))] {
            let h = hint(&mnet(true, false, s));
            assert_eq!((h.line.as_str(), h.button), ("這台還在舊密碼 — 把新密碼送給節點", true));
        }
        // not this phone's node at all -> as before
        let h = hint(&mnet(false, false, Some(sw(2))));
        assert!(!h.button && h.line.contains("沒有它的新密碼"), "{}", h.line);
    }

    #[test]
    fn t35_the_removed_before_question() {
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied), entry(0x57, 0x44, 0x31, MemberState::Approved)], "applied");
        let v2 = rekeyed(&r, Target::Person(pub65(0x31)));
        let b = Verified { dac_pub: pub65(0x57), ecdh_pub: pub65(0x44), ..node() };
        // B was approved after v1 and removed at v2 (in no members list): named from key 14 (v6.5)
        let q = removed_question(&netrec::encode(&v2), Some(&b), "4457");
        assert!(q.contains("…4457") && q.contains("之前被排除") && q.contains(&super::super::rekey::fpr(&pub65(0x31))), "{q}");
        // negative control: the same record written back by an older app (no key 14) -> 「不明」
        let mut old = v2.clone();
        old.departed = None;
        assert!(removed_question(&netrec::encode(&old), Some(&b), "4457").ends_with("不明"));
        // listed by some version (D approved, then another person removed: v3 lists D; v4 removes D): named
        let mut v2d = v2.clone();
        v2d.list.as_mut().unwrap().push(entry(0x59, 0x46, 0x33, MemberState::Approved));
        v2d.list.as_mut().unwrap().push(entry(0x5b, 0x48, 0x35, MemberState::Approved));
        let v3 = rekeyed(&v2d, Target::Person(pub65(0x35)));
        let v4 = rekeyed(&v3, Target::Person(pub65(0x33)));
        let d = Verified { dac_pub: pub65(0x59), ecdh_pub: pub65(0x46), ..node() };
        let q = removed_question(&netrec::encode(&v4), Some(&d), "5946");
        assert!(q.contains(&super::super::rekey::fpr(&pub65(0x33))), "{q}");
        assert!(removed_question(&netrec::encode(&v2), Some(&node()), "2233").is_empty(), "never removed: no question");
    }

    #[test]
    fn send_update_over_a_session_waits_and_sends() {
        let r = record(vec![entry(0x55, 0x43, 0x11, MemberState::Applied), entry(0x57, 0x44, 0x31, MemberState::Approved)], "applied");
        let v2 = rekeyed(&r, Target::Person(pub65(0x31)));
        let (mut s, mut n) = tests::logged_in();
        let mut st = s.request_send_update(netrec::encode(&v2), false, pub65(0x66).to_vec()).unwrap();
        let (mut verbs, mut waits, mut infos) = (vec![], 0, 0);
        let mut sent = vec![];
        let t = loop {
            st = match st.kind {
                OwnerKind::SignAdmin => s.signed(der(0x66, &st.sign_input)).unwrap(),
                OwnerKind::Wait => {
                    assert_eq!(st.wait_ms, 2000);
                    waits += 1;
                    s.resume_update().unwrap()
                }
                OwnerKind::Write => {
                    sent.push(st.sent);
                    let (id, verb) = n.request(&st.frames);
                    let a = match verb.as_str() {
                        // the first info is rate-limited (empty body = Unknown), then v1, after the update v2
                        "info" => {
                            infos += 1;
                            Ok(match infos {
                                1 => Value::Map(vec![]),
                                2 => info(1, [0x5a; 16]),
                                _ => info(2, [0x5a; 16]),
                            })
                        }
                        "network/update" => Ok(Value::Map(vec![(Value::Uint(1), Value::Uint(2))])),
                        v => panic!("unexpected {v}"),
                    };
                    verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.unwrap()
                }
                OwnerKind::Answer => break st.detail,
                k => panic!("unexpected {k:?}"),
            };
        };
        assert_eq!(verbs, ["info", "info", "network/update", "info"]);
        // #255 T-X4 (255-app-switch-design-v3.md §3.2): only the write that carries a state-changing request is `sent`
        // — Dart shows 「結果不明」 for a lost answer after it and 「還沒有寫入或送出」 before. Before #255: all false.
        assert_eq!(sent, [false, false, true, false]);
        assert_eq!(waits, 1);
        assert_eq!(t, "[UPDATED] 節點 …2233 已換成新密碼");
        assert!(!t.contains(&"S".repeat(24)));
        // the session is an owner session again
        assert!(s.request_status().is_ok());
    }
}

#[cfg(test)]
mod sw_tests {
    //! 254-app-update §8 T4 through the bridge: the update's requests on a real Noise owner session against a fake node
    //! that answers with the envelopes the node's Go code produced (batman-proto tests/testdata/swupd/provd-wire.json);
    //! owner-ops go op/nonce -> owner signature -> key 31. No step text carries the AP passphrase or the bearer.
    use super::super::swupdate::{SwButton, SwFile, SwKind, SwPut, SwUpdate};
    use super::tests::{der, logged_in, FakeNode};
    use super::*;
    use std::collections::{HashMap, VecDeque};

    fn data(name: &str) -> serde_json::Value {
        let p = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../batman-proto/tests/testdata/swupd").join(name);
        serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
    }

    fn wire() -> HashMap<String, (u64, Value)> {
        let d = data("provd-wire.json");
        d["cases"]
            .as_array()
            .unwrap()
            .iter()
            .map(|c| {
                let body = cbor::decode(&hex::decode(c["body"].as_str().unwrap()).unwrap()).unwrap();
                (c["name"].as_str().unwrap().to_string(), (c["status"].as_u64().unwrap(), body))
            })
            .collect()
    }

    fn files() -> Vec<SwFile> {
        let d = data("node-helper.json");
        let mf = hex::decode(d["manifest"].as_str().unwrap()).unwrap();
        vec![
            SwFile { size: mf.len() as i64, head: mf[..2].to_vec(), data: mf.clone() },
            SwFile { size: d["size"].as_i64().unwrap(), head: vec![0x1f, 0x8b], data: vec![] },
        ]
    }

    struct Seen {
        verbs: Vec<String>,
        texts: Vec<String>,
        owner_ops: Vec<String>,
        bearer: String,
    }

    /// Drives one update: each BLE request answered from `script` (by verb, in order); op/nonce by the fake node; the
    /// PUT answers 200; the screens pressed in `presses` order; waits pass at once.
    fn drive(s: &mut OwnerSession, n: &mut FakeNode, sw: &mut SwUpdate, script: &[(&str, &str)], presses: &[SwButton]) -> (Seen, String) {
        let w = wire();
        let mut script: VecDeque<(String, (u64, Value))> = script.iter().map(|(v, name)| (v.to_string(), w[*name].clone())).collect();
        let mut presses: VecDeque<SwButton> = presses.iter().copied().collect();
        let mut seen = Seen { verbs: vec![], texts: vec![], owner_ops: vec![], bearer: String::new() };
        let mut now = 1000u64;
        let mut a = sw.start();
        let status = || {
            let k15 = Value::Map(vec![(Value::Text("trust".into()), Value::Text("0123456789abcdef".into()))]);
            Value::Map(vec![(Value::Uint(1), Value::Uint(2)), (Value::Uint(15), k15)])
        };
        loop {
            seen.texts.extend([a.note.clone(), a.text.clone(), a.tech.clone()]);
            a = match a.kind {
                SwKind::Send => {
                    let mut st = s.request_sw(sw).unwrap();
                    loop {
                        seen.texts.push(st.detail.clone());
                        st = match st.kind {
                            OwnerKind::Sign => s.signed(der(0x11, &st.sign_input)).unwrap(),
                            OwnerKind::Write => {
                                let (id, verb, body) = n.request_body(&st.frames);
                                seen.verbs.push(verb.clone());
                                let (status_code, b) = match verb.as_str() {
                                    "op/nonce" => (0, Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))])),
                                    "status" => (0, status()),
                                    "info" => (0, Value::Map(vec![(Value::Uint(4), Value::Text("1.5.14-wsl.25".into()))])),
                                    v => {
                                        if body.get(31).is_some() {
                                            seen.owner_ops.push(v.to_string());
                                        }
                                        let (want, r) = script.pop_front().unwrap_or_else(|| panic!("no answer scripted for {v}"));
                                        assert_eq!(want, v, "the update sent {v}, the script expected {want}");
                                        r
                                    }
                                };
                                let mut next = None;
                                for f in n.answer_env(id, status_code, b) {
                                    next = s.on_frame(f).or(next);
                                }
                                next.expect("a step after the answer")
                            }
                            OwnerKind::Answer => {
                                assert!(st.sw, "an update answer is marked");
                                break;
                            }
                            k => panic!("unexpected step {k:?}"),
                        };
                    }
                    now += 1;
                    s.sw_answer(sw, now)
                }
                SwKind::Wait => {
                    now += a.wait_ms;
                    sw.resume()
                }
                SwKind::Upload => {
                    assert_eq!((a.ip.as_str(), a.port, a.payload), ("10.41.80.13", 8095, 1));
                    seen.bearer = a.bearer_hex.clone();
                    assert_eq!(sw.ap_credentials(), vec!["batman-ap".to_string(), "ap-pass-1".to_string()]);
                    sw.uploaded(SwPut::Ok200)
                }
                SwKind::Show => {
                    let Some(b) = presses.pop_front() else { return (seen, a.text) };
                    assert!(a.buttons.contains(&b) || b == SwButton::Pick, "{b:?} not on {:?}", a.buttons);
                    if b == SwButton::Pick {
                        sw.picked(files())
                    } else {
                        sw.press(b, now)
                    }
                }
                SwKind::Done => return (seen, a.text),
                SwKind::Nothing => panic!("nothing to do"),
            };
        }
    }

    #[test]
    fn t4_the_path_through_the_owner_session() {
        let (mut s, mut n) = logged_in();
        let mut sw = SwUpdate::with_trust(true);
        let script = [
            ("update/status", "status-idle"),
            ("update/check", "check-ok"),
            ("bulk/open", "bulk-open-ok"),
            ("update/prepare", "prepare-ok"),
            ("update/status", "status-working"),
            ("update/status", "status-written"),
            ("update/apply", "apply-ok"),
            ("update/status", "status-trial"),
            ("update/status", "status-committed"),
        ];
        let (seen, end) = drive(&mut s, &mut n, &mut sw, &script, &[SwButton::Pick, SwButton::Start, SwButton::Apply]);
        assert_eq!(end, "更新完成：1.5.14-wsl.30+abcdef1.fw0123456");
        assert_eq!(
            seen.verbs,
            [
                "status", "info", "update/status", "update/check", "op/nonce", "bulk/open", "op/nonce", "update/prepare", "update/status",
                "update/status", "op/nonce", "update/apply", "update/status", "update/status"
            ]
        );
        assert_eq!(seen.owner_ops, ["bulk/open", "update/prepare", "update/apply"], "the owner-ops carry key 31");
        assert_eq!(seen.bearer.len(), 32);
        for t in &seen.texts {
            assert!(!t.contains("ap-pass-1") && !t.contains(&seen.bearer) && !t.contains(&seen.bearer.to_uppercase()), "a secret in {t:?}");
        }
        // the session is an owner session again
        assert!(s.request_status().is_ok());
    }

    #[test]
    fn a_refused_op_nonce_is_the_answer_and_nothing_is_signed() {
        let (mut s, mut n) = logged_in();
        let mut sw = SwUpdate::with_trust(true);
        // to U3 by hand, then Start: op/nonce answered E_BUSY -> the update reads status (D15)
        let w = wire();
        let mut a = sw.start();
        for (verb, r) in [("status", None), ("info", None), ("update/status", Some("status-idle"))] {
            let st = s.request_sw(&mut sw).unwrap();
            let (id, v, _) = n.request_body(&st.frames);
            assert_eq!(v, verb);
            let (c, b) = match r {
                Some(x) => w[x].clone(),
                None => (0, Value::Map(vec![(Value::Uint(1), Value::Uint(2)), (Value::Uint(15), Value::Map(vec![(Value::Text("trust".into()), Value::Text("0123456789abcdef".into()))]))])),
            };
            let mut next = None;
            for f in n.answer_env(id, c, b) {
                next = s.on_frame(f).or(next);
            }
            assert!(next.unwrap().sw);
            a = s.sw_answer(&mut sw, 1);
        }
        assert_eq!(a.kind, SwKind::Show);
        a = sw.picked(files());
        assert_eq!(a.kind, SwKind::Send);
        let st = s.request_sw(&mut sw).unwrap();
        let (id, _, _) = n.request_body(&st.frames);
        let (c, b) = w["check-ok"].clone();
        let mut next = None;
        for f in n.answer_env(id, c, b) {
            next = s.on_frame(f).or(next);
        }
        assert!(next.unwrap().sw);
        assert_eq!(s.sw_answer(&mut sw, 2).buttons, vec![SwButton::Start, SwButton::Cancel]);
        assert_eq!(sw.press(SwButton::Start, 3).kind, SwKind::Send);
        let st = s.request_sw(&mut sw).unwrap();
        let (id, v, _) = n.request_body(&st.frames);
        assert_eq!(v, "op/nonce");
        let mut next = None;
        for f in n.answer_env(id, 7, Value::Map(vec![])) {
            next = s.on_frame(f).or(next);
        }
        let st = next.unwrap();
        assert_eq!((st.kind, st.sw), (OwnerKind::Answer, true), "no Sign step after a refused op/nonce");
        let a = s.sw_answer(&mut sw, 4);
        assert_eq!(a.kind, SwKind::Send, "D15: the status is read");
        // a request while another is in flight is refused, and the update keeps its request
        let _ = s.request_sw(&mut sw).unwrap();
        let mut other = SwUpdate::with_trust(true);
        let _ = other.start();
        assert!(s.request_sw(&mut other).is_err());
        assert_eq!(other.start().kind, SwKind::Send);
    }
}

/// 254-app-team-status T-A8 (design §4.2, one more status read): with the constant forced on (feature `team-write`,
/// tests only), S1 make-network, join2 and the join request read `status` once right before building / signing, retry
/// E_RATE a bounded number of times, and go on without an address on any other failure. Negative control: the stale
/// status-page key 8 used instead of the fresh read -> t_a8_fresh_read_beats_the_stale_page FAILS.
#[cfg(all(test, feature = "team-write"))]
mod team_addr_tests {
    use super::tests::{der, logged_in};
    use super::*;

    const OLD: [u8; 6] = [0x02, 0, 0, 0, 0, 0x01];
    const NEW: [u8; 6] = [0x02, 0, 0, 0, 0, 0x02];
    fn pub65(b: u8) -> [u8; 65] {
        p256::ecdsa::SigningKey::from_slice(&[b; 32]).unwrap().verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap()
    }
    fn st8(a: [u8; 6]) -> Value {
        Value::Map(vec![(Value::Uint(1), Value::Uint(1)), (Value::Uint(8), Value::Bytes(a.to_vec()))])
    }
    fn has(h: &[u8], a: &[u8; 6]) -> bool {
        h.windows(6).any(|w| w == a)
    }

    /// a make-network until its members SignAdmin; `status` answers in order; (status reads, waits, members tbs)
    fn make(answers: Vec<Result<Value, u64>>) -> (usize, Vec<u64>, Vec<u8>) {
        let (mut s, mut n) = logged_in();
        s.page_status = Some(Ok(st8(OLD))); // the status page read earlier: stale
        let mut answers = answers.into_iter();
        let (mut reads, mut waits, mut signs) = (0, vec![], 0);
        let mut st = s.request_make_network("home".into(), 40, pub65(0x22).to_vec(), pub65(0x66).to_vec()).unwrap();
        loop {
            st = match st.kind {
                OwnerKind::Write => {
                    let (id, verb) = n.request(&st.frames);
                    assert_eq!(verb, "status", "only status reads before the first signature");
                    reads += 1;
                    let mut next = None;
                    for f in n.answer(id, answers.next().expect("an answer for each read")) {
                        next = s.on_frame(f).or(next);
                    }
                    next.unwrap()
                }
                OwnerKind::Wait => {
                    waits.push(st.wait_ms);
                    s.resume_update().unwrap()
                }
                OwnerKind::SignAdmin => {
                    signs += 1;
                    if signs == 2 {
                        return (reads, waits, st.sign_input);
                    }
                    s.signed(der(0x66, &st.sign_input)).unwrap()
                }
                k => panic!("unexpected step {k:?}"),
            };
        }
    }

    /// code review A-m1: while a flow waits for its address read (here: in its E_RATE wait) nothing else may start —
    /// a second make-network / join / status read would overwrite the pending one. Negative control: flow_busy not
    /// counting addr_pending -> FAIL.
    #[test]
    fn t_a8_nothing_else_starts_during_the_address_read() {
        let (mut s, mut n) = logged_in();
        let st = s.request_make_network("home".into(), 40, pub65(0x22).to_vec(), pub65(0x66).to_vec()).unwrap();
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "status");
        let mut next = None;
        for f in n.answer(id, Err(flow::E_RATE)) {
            next = s.on_frame(f).or(next);
        }
        assert_eq!(next.unwrap().kind, OwnerKind::Wait);
        let busy = |r: Result<OwnerStep, String>, what: &str| assert_eq!(r.err().as_deref(), Some(ADDR_BUSY), "{what}");
        busy(s.request_make_network("x".into(), 40, pub65(0x22).to_vec(), pub65(0x66).to_vec()), "a second make-network");
        busy(s.request_join_network(vec![0xa0], 1, pub65(0x66).to_vec(), pub65(0x22).to_vec(), false), "a join");
        busy(s.request_status(), "a status read");
        busy(s.request_status_page(), "the status page");
        // the wait ends: the same flow reads again and goes on
        let st = s.resume_update().unwrap();
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "status");
        let mut next = None;
        for f in n.answer(id, Ok(st8(NEW))) {
            next = s.on_frame(f).or(next);
        }
        assert_eq!(next.unwrap().kind, OwnerKind::SignAdmin, "the first make-network goes on");
    }

    #[test]
    fn t_a8_fresh_read_beats_the_stale_page() {
        let (reads, waits, tbs) = make(vec![Ok(st8(NEW))]);
        assert_eq!((reads, waits.len()), (1, 0));
        assert!(has(&tbs, &NEW) && !has(&tbs, &OLD), "members v1 must carry the FRESH key 8");
    }

    #[test]
    fn t_a8_e_rate_is_retried_a_bounded_number_of_times() {
        let (reads, waits, tbs) = make(vec![Err(flow::E_RATE), Ok(st8(NEW))]);
        assert_eq!((reads, waits.clone()), (2, vec![teamview::ADDR_RETRY_MS]));
        assert!(waits.iter().all(|w| *w >= 1000) && has(&tbs, &NEW));
        let (reads, waits, tbs) = make(vec![Err(flow::E_RATE); 2]);
        assert_eq!((reads, waits.len()), (2, 1), "one retry (design §4.2), then on without an address");
        assert!(!has(&tbs, &NEW) && !has(&tbs, &OLD));
    }

    #[test]
    fn t_a8_busy_or_failure_goes_on_without_key7() {
        for code in [7, 6, 4] {
            let (reads, waits, tbs) = make(vec![Err(code)]);
            assert_eq!((reads, waits.len()), (1, 0), "code {code}");
            assert!(!has(&tbs, &NEW) && !has(&tbs, &OLD), "code {code}: no address, and the flow went on to sign");
        }
        let (_, _, tbs) = make(vec![Ok(Value::Map(vec![(Value::Uint(1), Value::Uint(1))]))]);
        assert!(!has(&tbs, &OLD), "no key 8 in the fresh answer: none, never the stale one");
    }

    #[test]
    fn t_a8_join2_stores_the_fresh_address() {
        use batman_proto::cose;
        let payload = cose::net_config_payload(&[0x5a; 16], 1, None, "home", "US", "bm-5a5a5a5a5a5a", 40, 4, &[pub65(0x66)]);
        let members = cose::member_list_payload(
            &[0x5a; 16],
            1,
            None,
            &[cose::Member { dac_pub_hash: &[0xa1; 32], ecdh_pub: &pub65(0x43), name: "node-0001", owner_pub: &pub65(0x11), owner_enc_pub: &pub65(0x22), mesh_addr: None }],
        );
        let mut r = NetRec::made(joinflow::NetRecord {
            net_id: [0x5a; 16],
            mesh_id: "bm-5a5a5a5a5a5a".into(),
            channel: 40,
            bw: 4,
            sae: "A".repeat(24),
            net_root: [7; 32],
            netcfg: cose::sign1(cose::CT_NETCFG, &payload, &[1; 64]),
            members: cose::sign1(cose::CT_MEMBERS, &members, &[1; 64]),
            secrets: vec![3],
        });
        r.state = netrec::APPLIED.into();
        let (mut s, mut n) = logged_in();
        s.page_status = Some(Ok(st8(OLD)));
        let mut st = s.request_join_network(netrec::encode(&r), 1, pub65(0x66).to_vec(), pub65(0x22).to_vec(), false).unwrap();
        let mut first = true;
        loop {
            st = match st.kind {
                OwnerKind::SignAdmin => s.signed(der(0x66, &st.sign_input)).unwrap(),
                OwnerKind::Write => {
                    let (id, verb) = n.request(&st.frames);
                    assert_eq!(verb == "status", first, "the status read comes first, and only once");
                    first = false;
                    let a = if verb == "status" { Ok(st8(NEW)) } else { Ok(Value::Map(vec![(Value::Uint(2), Value::Text("US".into()))])) };
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.unwrap()
                }
                OwnerKind::PersistNet => {
                    let list = netrec::decode(&st.record).unwrap().members().unwrap();
                    let me = list.iter().find(|m| m.dac_pub_hash == netrec::dac_hash(&pub65(0x55))).expect("the joining entry");
                    assert_eq!(me.mesh_addr, Some(NEW));
                    return;
                }
                k => panic!("unexpected step {k:?}"),
            };
        }
    }

    #[cfg(feature = "dev-trust")]
    #[test]
    fn t_a8_join_request_is_built_with_the_fresh_address() {
        use batman_proto::{cose, invite as inv, sig as sg};
        let k = p256::ecdsa::SigningKey::from_slice(&[0x66; 32]).unwrap();
        let admin: [u8; 65] = k.verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap();
        let sign = |ct: &str, p: &[u8]| {
            use p256::ecdsa::signature::Signer;
            let x: p256::ecdsa::Signature = k.sign(&cose::sign1_tbs(ct, cose::label_of(ct).unwrap(), p));
            cose::sign1(ct, p, &sg::der_to_raw_low_s(x.to_der().as_bytes()).unwrap())
        };
        let net_id = [0x5a; 16];
        let cfg = sign(cose::CT_NETCFG, &cose::net_config_payload(&net_id, 1, None, "n", "US", "bm-5a", 40, 4, &[admin]));
        let invite = sign(cose::CT_INVITE, &inv::invite_payload(&net_id, &[1; 16], cbor::decode(&cfg).unwrap(), &admin));
        let (mut s, mut n) = logged_in();
        s.node_cert_raw = Some(vec![0xa0]);
        s.page_status = Some(Ok(st8(OLD)));
        let st = s.request_joinreq(inv::qr_hex(inv::QR_INVITE, &invite), "x".into(), 0, None, vec![4; 65]).unwrap();
        assert_eq!(st.kind, OwnerKind::Write);
        let (id, verb) = n.request(&st.frames);
        assert_eq!(verb, "status");
        let mut next = None;
        for f in n.answer(id, Ok(st8(NEW))) {
            next = s.on_frame(f).or(next);
        }
        assert_eq!(next.unwrap().kind, OwnerKind::Sign, "then the request is built (sig_enc first)");
        assert_eq!(s.joinreq.as_ref().unwrap().offered_addr(), Some(NEW));
    }
}

/// #329 PR 4 §2.1: settings/set marks its signed write `sent` (a lost link after it = outcome unknown); a settings/get
/// or settings/set answer that succeeded carries `SettingsView`, an error answer or another verb does not.
#[cfg(test)]
mod settings_tests {
    use super::*;
    use p256::ecdsa::signature::Signer;

    /// one request: every node request answered from `answers` by verb; returns the `sent` flag of each write and the
    /// final answer step
    fn run(s: &mut OwnerSession, n: &mut super::tests::FakeNode, mut st: OwnerStep, answers: &[(&str, Result<Value, u64>)]) -> (Vec<bool>, Vec<String>, OwnerStep) {
        let (mut sent, mut verbs) = (vec![], vec![]);
        loop {
            st = match st.kind {
                OwnerKind::Write => {
                    sent.push(st.sent);
                    let (id, verb) = n.request(&st.frames);
                    let a = answers.iter().find(|(v, _)| *v == verb).unwrap_or_else(|| panic!("unexpected {verb}")).1.clone();
                    verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.expect("a step after the node's answer")
                }
                OwnerKind::Sign => {
                    let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
                    let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
                    s.signed(sg.to_der().as_bytes().to_vec()).unwrap()
                }
                OwnerKind::Answer => return (sent, verbs, st),
                k => panic!("a settings request asks nothing else: {k:?}"),
            };
        }
    }

    fn nonce() -> Result<Value, u64> {
        Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))]))
    }

    fn body() -> Value {
        Value::Map(vec![
            (Value::Uint(1), Value::Text("BCM2711-6c89".into())),
            (Value::Uint(2), Value::Text("US".into())),
            (Value::Uint(10), Value::Map(vec![(Value::Uint(1), Value::Uint(42)), (Value::Uint(2), Value::Uint(2))])),
            (Value::Uint(20), Value::Map(vec![(Value::Uint(1), Value::Text("node-ap".into()))])),
        ])
    }

    fn view(name: &str, country: &str, channel: i64, bw: i64, ssid: &str) -> SettingsView {
        SettingsView { read: true, reboot_s: -1, apply_s: -1, down_s: -1, name: name.into(), country: country.into(), channel, bw_mhz: bw, ap_ssid: ssid.into() }
    }

    #[test]
    fn set_ap_marks_its_signed_write_sent_and_answers_the_settings() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_ap("node-ap".into(), "correct-horse-1".into()).unwrap();
        let (sent, verbs, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Ok(body()))]);
        assert_eq!(verbs, ["op/nonce", "settings/set"]);
        assert_eq!(sent, [false, true], "op/nonce changes nothing; the signed settings/set may");
        assert_eq!(a.settings, Some(view("BCM2711-6c89", "US", 42, 2, "node-ap")));
        assert!(!a.detail.contains("correct-horse-1"), "the passphrase is never in a step's text");
    }

    #[test]
    fn set_country_marks_its_signed_write_sent() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_country("TW".into()).unwrap();
        let (sent, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Ok(body()))]);
        assert_eq!(sent, [false, true]);
        assert!(a.settings.is_some());
    }

    #[test]
    fn ssh_keys_and_leave_keep_their_sent_flags() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_ssh_keys(vec!["ssh-ed25519 AAAA x".into()]).unwrap();
        let (sent, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("ssh_keys/set", Ok(Value::Map(vec![])))]);
        assert_eq!(sent, [false, false], "only leave and settings/set are marked");
        assert_eq!(a.settings, None);
    }

    #[test]
    fn get_answers_the_settings_and_an_empty_map_is_not_read() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_settings().unwrap();
        let (sent, _, a) = run(&mut s, &mut n, st, &[("settings/get", Ok(body()))]);
        assert_eq!(sent, [false]);
        assert_eq!(a.settings, Some(view("BCM2711-6c89", "US", 42, 2, "node-ap")));
        let st = s.request_set_country("US".into()).unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Ok(Value::Map(vec![])))]);
        let v = a.settings.expect("a set that succeeded with an unreadable cache still succeeded");
        assert_eq!((v.read, v.name.as_str(), v.channel, v.ap_ssid.as_str()), (false, "", -1, ""));
        assert_eq!(v.reboot_s, -1);
    }

    #[test]
    fn a_255_node_answers_a_set_with_its_reboot_and_no_setting() {
        // sl3verbs.go openReply: {4: op hash, 5: reboot in s, 6: expected downtime s}. Not a read: nothing in it is a
        // current value, and the page must not show (or remember) empty ones
        let open = Value::Map(vec![(Value::Uint(4), Value::Bytes(vec![7; 32])), (Value::Uint(5), Value::Uint(5)), (Value::Uint(6), Value::Uint(90))]);
        let v = settings_view(&open);
        assert_eq!((v.read, v.reboot_s, v.ap_ssid.as_str(), v.channel), (false, 5, "", -1));
        // the same answer through a session: the text says the reboot, not 「讀不到任何設定」
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_country("US".into()).unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Ok(open.clone()))]);
        assert_eq!(a.detail, "設定已送出：節點會在 5 秒後自己重新開機來套用");
        assert_eq!(a.settings.map(|v| (v.read, v.reboot_s)), Some((false, 5)));
        // a read carries no reboot
        assert_eq!((settings_view(&body()).read, settings_view(&body()).reboot_s), (true, -1));
        // key 5 without the op hash is not that answer
        assert_eq!(settings_view(&Value::Map(vec![(Value::Uint(5), Value::Uint(5))])).reboot_s, -1);
    }

    /// #255 radio owner §10b (trace T9, the phone Wi-Fi and country rows): a node that applies the change in place
    /// answers {4, 6, 8} without key 5. That is neither a reboot nor a read; `apply_s` is how long a result may take.
    #[test]
    fn a_node_that_applies_in_place_answers_a_set_with_neither_a_reboot_nor_a_setting() {
        let live = Value::Map(vec![(Value::Uint(4), Value::Bytes(vec![7; 32])), (Value::Uint(6), Value::Uint(150)), (Value::Uint(8), Value::Uint(333))]);
        let v = settings_view(&live);
        assert_eq!((v.read, v.reboot_s, v.apply_s), (false, -1, 483));
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_country("US".into()).unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Ok(live.clone()))]);
        assert_eq!(a.detail, "設定已送出：節點正在套用");
        assert_eq!(a.settings.map(|v| (v.read, v.reboot_s, v.apply_s)), Some((false, -1, 483)));
        // a reboot answer and a read are not in place
        let open = Value::Map(vec![(Value::Uint(4), Value::Bytes(vec![7; 32])), (Value::Uint(5), Value::Uint(5)), (Value::Uint(6), Value::Uint(90))]);
        assert_eq!((settings_view(&open).reboot_s, settings_view(&open).apply_s), (5, -1));
        assert_eq!(settings_view(&body()).apply_s, -1);
        // key 8 without the op hash is not that answer
        assert_eq!(settings_view(&Value::Map(vec![(Value::Uint(8), Value::Uint(333))])).apply_s, -1);
    }

    /// #255 §10b (the countdown only at a reboot): `down_s` is when the node is expected back after a reboot answer
    /// (key 5 + key 6), and the fallback reboot's window of an in-place answer (key 6); a read has none.
    #[test]
    fn a_set_answer_says_how_long_a_reboot_keeps_the_node_away() {
        let op = |rest: Vec<(u64, u64)>| {
            let mut m = vec![(Value::Uint(4), Value::Bytes(vec![7; 32]))];
            m.extend(rest.into_iter().map(|(k, v)| (Value::Uint(k), Value::Uint(v))));
            Value::Map(m)
        };
        assert_eq!(settings_view(&op(vec![(5, 5), (6, 90)])).down_s, 95);
        assert_eq!(settings_view(&op(vec![(5, 20), (6, 150)])).down_s, 170);
        // key 6 missing or absurd: bounded like every reboot window (flow::down_window_s)
        assert_eq!(settings_view(&op(vec![(5, 5)])).down_s, 5 + flow::RESET_DOWN_DEFAULT_S as i64);
        assert_eq!(settings_view(&op(vec![(5, 5), (6, 999_999)])).down_s, 5 + flow::RESET_DOWN_MAX_S as i64);
        // in place: the fallback reboot's window, never more than the whole wait
        let v = settings_view(&op(vec![(6, 150), (8, 333)]));
        assert_eq!((v.apply_s, v.down_s), (483, 150));
        let v = settings_view(&op(vec![(6, 600), (8, 800)]));
        assert_eq!((v.apply_s, v.down_s), (900, 600));
        // key 5 is the node's: bounded, never an overflow (review: a value like 10^12 closed the reset for ever)
        for huge in [1_000_000_000_000, u64::MAX / 2, u64::MAX] {
            assert_eq!(settings_view(&op(vec![(5, huge), (6, 90)])).down_s, flow::RESET_DOWN_MAX_S as i64 + 90, "{huge}");
            assert_eq!(settings_view(&op(vec![(5, huge), (6, huge)])).down_s, 2 * flow::RESET_DOWN_MAX_S as i64, "{huge}");
        }
        // key 5 that is not a number announces no reboot the app can count: no countdown, like `reboot_s`
        let odd = Value::Map(vec![(Value::Uint(4), Value::Bytes(vec![7; 32])), (Value::Uint(5), Value::Text("soon".into())), (Value::Uint(6), Value::Uint(90))]);
        assert_eq!((settings_view(&odd).reboot_s, settings_view(&odd).down_s), (-1, -1));
        // neither answer
        assert_eq!(settings_view(&body()).down_s, -1);
        assert_eq!(settings_view(&Value::Map(vec![(Value::Uint(5), Value::Uint(5)), (Value::Uint(6), Value::Uint(90))])).down_s, -1);
    }

    /// #255 radio owner §8: the status view carries where the node's last change stands. `failed(reboot)` in a fresh
    /// answer is the one result that means "power-cycle it" (S5′); a stale answer and an error say nothing.
    #[test]
    fn the_status_view_says_where_the_last_change_stands() {
        let st = |r: &str| Value::Map(vec![(Value::Uint(10), Value::Map(vec![(Value::Uint(1), Value::Text(r.into()))]))]);
        let view = |b: Option<&Result<Value, u64>>, fresh: bool| status_view_of(b, None, fresh, false, statuspage::JoinButton::NoRecord).op;
        assert_eq!(view(Some(&Ok(st("failed(reboot)"))), true), "stuck");
        for (r, want) in [("pending", "pending"), ("ok", "ok"), ("ok(silent)", "ok"), ("isolated", "isolated"), ("failed(apply)", "failed"), ("", "")] {
            assert_eq!(view(Some(&Ok(st(r))), true), want, "{r}");
        }
        assert_eq!(view(Some(&Ok(st("failed(reboot)"))), false), "", "a stale answer is not the node's state now");
        assert_eq!(view(Some(&Err(7)), true), "");
        assert_eq!(view(None, true), "");
    }

    /// The apply's state comes from a FRESH status read only: a read refused with E_RATE keeps the earlier body, and
    /// an earlier body must not end the wait.
    // #255 §10b: settings/set refused with E_BUSY carries its own mark (the page waits instead of showing a line);
    // every other refusal, and E_BUSY for another verb, keeps [REQ_FAIL].
    #[test]
    fn a_busy_settings_set_is_marked() {
        assert!(error_text(SETTINGS_SET, flow::E_BUSY, &Value::Null).starts_with("[SET_BUSY] "));
        assert!(error_text(SETTINGS_SET, flow::E_REJECTED, &Value::Null).starts_with("[REQ_FAIL] "));
        assert!(error_text("ssh_keys/set", flow::E_BUSY, &Value::Null).starts_with("[REQ_FAIL] "));
    }

    #[test]
    fn the_apply_state_is_read_from_a_fresh_status_only() {
        let st = |r: &str| Value::Map(vec![(Value::Uint(10), Value::Map(vec![(Value::Uint(1), Value::Text(r.into()))]))]);
        assert_eq!(apply_state_of(true, Some(&Ok(st("ok")))), "ok");
        assert_eq!(apply_state_of(true, Some(&Ok(st("pending")))), "pending");
        assert_eq!(apply_state_of(true, Some(&Ok(st("failed(reboot)")))), "stuck");
        assert_eq!(apply_state_of(false, Some(&Ok(st("ok")))), "", "a kept read is not a result");
        assert_eq!(apply_state_of(true, Some(&Err(12))), "");
        assert_eq!(apply_state_of(true, None), "");
    }

    #[test]
    fn the_maintenance_line_follows_status_key_12() {
        let st = |k12: Option<Value>| {
            let mut m = vec![(Value::Uint(1), Value::Uint(2))];
            if let Some(v) = k12 {
                m.push((Value::Uint(12), v));
            }
            Ok(Value::Map(m))
        };
        let note = |s: Result<Value, u64>| status_view_of(Some(&s), None, true, false, statuspage::JoinButton::of(false, false)).maint_note;
        let on = Value::Map(vec![(Value::Uint(1), Value::Bool(true)), (Value::Uint(2), Value::Uint(23 * 3600)), (Value::Uint(3), Value::Bytes(vec![1; 32]))]);
        let n = note(st(Some(on)));
        assert!(n.starts_with("維護模式開著") && n.contains("23 小時"), "{n}");
        assert_eq!(note(st(Some(Value::Map(vec![(Value::Uint(1), Value::Bool(false))])))), "");
        assert_eq!(note(st(None)), "", "an older image / a member's status says nothing");
        assert_eq!(note(Err(12)), "");
        // on, without the time left: still said
        assert!(note(st(Some(Value::Map(vec![(Value::Uint(1), Value::Bool(true))])))).starts_with("維護模式開著"));
    }

    #[test]
    fn an_error_answer_or_another_verb_has_no_settings() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_set_country("TW".into()).unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("op/nonce", nonce()), ("settings/set", Err(11))]);
        assert!(a.detail.starts_with("[REQ_FAIL]"), "{}", a.detail);
        assert_eq!(a.settings, None, "an error answer is never a success");
        let st = s.request_settings().unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("settings/get", Err(7))]);
        assert_eq!(a.settings, None);
        let st = s.request_status().unwrap();
        let (_, _, a) = run(&mut s, &mut n, st, &[("status", Ok(body()))]);
        assert_eq!(a.settings, None, "another verb's answer");
    }

    #[test]
    fn a_node_string_is_shown_as_node_text() {
        let long = format!("ap\u{202e}{}", "x".repeat(80));
        let b = Value::Map(vec![(Value::Uint(20), Value::Map(vec![(Value::Uint(1), Value::Text(long.clone()))]))]);
        let v = settings_view(&b);
        assert_eq!(v.ap_ssid, statuspage::shown(&long));
        assert!(!v.ap_ssid.contains('\u{202e}') && v.ap_ssid.chars().count() <= 64, "{:?}", v.ap_ssid);
    }
}

#[cfg(test)]
mod chip_line_tests {
    use super::tests::logged_in;

    /// #255 trace P38: the status page's technical list says whether the node logged in to has a secure element —
    /// from the verified node_cert's form — and says nothing when no node_cert was verified.
    #[test]
    fn the_status_page_says_whether_the_node_has_a_chip() {
        let (mut s, _) = logged_in();
        assert_eq!(s.status_view(false, false).tech.first().map(String::as_str), Some("安全晶片 沒有"));
        s.node.as_mut().unwrap().chip = true;
        assert_eq!(s.status_view(false, false).tech.first().map(String::as_str), Some("安全晶片 有"));
        s.node = None;
        assert!(!s.status_view(false, false).tech.iter().any(|l| l.contains("安全晶片")));
    }
}

/// #255 owner reset (255-owner-reset.md §3.6; trace A2, A3): `request_reset` through the session against the fake node.
/// The answer never removes anything: it is a line and a number of seconds to search for the node as unclaimed.
/// Negative controls (mutants, never committed; v20/state-layout/probes/fr-mutations-app.py MB1-MB4).
#[cfg(test)]
mod reset_tests {
    use super::*;
    use p256::ecdsa::signature::Signer;

    struct Run {
        verbs: Vec<String>,
        sent: Vec<bool>,
        answer: String,
        search_s: u64,
    }

    /// one reset: op/nonce answered `nonce`, the owner key signs (or fails), `reset` answered `reset`
    fn run(nonce: Result<Value, u64>, sign_ok: bool, reset: Result<Value, u64>) -> Run {
        let (mut s, mut n) = super::tests::logged_in();
        let mut r = Run { verbs: vec![], sent: vec![], answer: String::new(), search_s: 0 };
        let (mut nonce, mut reset) = (Some(nonce), Some(reset));
        let mut st = s.request_reset().unwrap();
        loop {
            st = match st.kind {
                OwnerKind::Write => {
                    r.sent.push(st.sent);
                    let (id, verb) = n.request(&st.frames);
                    let a = match verb.as_str() {
                        "op/nonce" => nonce.take().unwrap(),
                        "reset" => reset.take().unwrap(),
                        v => panic!("a reset asks nothing else: {v}"),
                    };
                    r.verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.expect("a step after the node's answer")
                }
                OwnerKind::Sign => {
                    let der = if sign_ok {
                        let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
                        let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
                        sg.to_der().as_bytes().to_vec()
                    } else {
                        vec![]
                    };
                    s.signed(der).unwrap()
                }
                OwnerKind::Answer => {
                    r.answer = st.detail;
                    r.search_s = st.reset_search_s;
                    return r;
                }
                k => panic!("a reset never writes a record or asks anything else: {k:?}"),
            };
        }
    }

    fn nonce() -> Result<Value, u64> {
        Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))]))
    }
    fn ok(down: Option<u64>) -> Result<Value, u64> {
        let mut m = vec![(Value::Uint(5), Value::Uint(5))];
        if let Some(d) = down {
            m.push((Value::Uint(6), Value::Uint(d)));
        }
        Ok(Value::Map(m))
    }

    /// A3: an OK is "go and look for the node", for as long as the node says (bounded); only the write carrying
    /// `reset` is marked sent.
    #[test]
    fn a3_ok_is_a_search_never_a_removal() {
        let r = run(nonce(), true, ok(Some(90)));
        assert_eq!(r.verbs, ["op/nonce", "reset"]);
        assert_eq!(r.sent, [false, true]);
        assert_eq!(r.search_s, 90);
        assert!(r.answer.starts_with("[RESET_UNSURE]") && r.answer.contains("還沒確認到"), "{}", r.answer);
        assert_eq!(run(nonce(), true, ok(None)).search_s, flow::RESET_DOWN_DEFAULT_S, "no key 6: 150 s");
        assert_eq!(run(nonce(), true, ok(Some(1_000_000))).search_s, flow::RESET_DOWN_MAX_S, "the node cannot ask for hours");
        assert_eq!(run(nonce(), true, ok(Some(0))).search_s, flow::RESET_PROBE_SHORT_S);
    }

    /// A2: the three refusals that can only come before the commit leave the record alone at once; E_BUSY, E_REJECTED
    /// and an unknown code search first (30 s), each with its own line for when nothing is found.
    #[test]
    fn a2_codes() {
        for (code, search, words) in [
            (flow::E_FORBIDDEN, 0, "不是這台的擁有者，或節點還在網路裡"),
            (flow::E_STORAGE, 0, "節點的儲存有問題"),
            (flow::E_UNSUPPORTED, 0, "請先更新"),
            (flow::E_BUSY, flow::RESET_PROBE_SHORT_S, "節點正在更新或有變更等重開，稍後再試"),
            (flow::E_REJECTED, flow::RESET_PROBE_SHORT_S, "節點現在不能恢復出廠"),
            (99, flow::RESET_PROBE_SHORT_S, "節點現在不能恢復出廠"),
        ] {
            let r = run(nonce(), true, Err(code));
            assert_eq!(r.verbs, ["op/nonce", "reset"], "{code}");
            assert_eq!(r.search_s, search, "{code}");
            assert!(r.answer.contains(words), "{code}: {}", r.answer);
        }
    }

    /// Not sent (op/nonce refused, the phone's signature failed): nothing happened, no search.
    #[test]
    fn not_sent_never_searches() {
        for code in [3u64, 7, 11, 12] {
            let r = run(Err(code), true, ok(None));
            assert_eq!(r.verbs, ["op/nonce"], "{code}");
            assert_eq!(r.sent, [false]);
            assert_eq!(r.search_s, 0, "{code}");
            assert!(r.answer.contains("沒有送出"), "{code}: {}", r.answer);
        }
        let r = run(nonce(), false, ok(None));
        assert_eq!(r.verbs, ["op/nonce"]);
        assert_eq!(r.search_s, 0);
        assert!(r.answer.contains("沒有送出") && r.answer.contains("簽章"), "{}", r.answer);
    }

    /// A broken link while `reset` is outstanding ends the session with the "not sure" line (the caller searches).
    #[test]
    fn a_broken_link_after_the_write_is_no_reply() {
        let (mut s, mut n) = super::tests::logged_in();
        let st = s.request_reset().unwrap();
        let (id, _) = n.request(&st.frames);
        let mut next = None;
        for f in n.answer(id, nonce()) {
            next = s.on_frame(f).or(next);
        }
        let st = next.unwrap();
        assert_eq!(st.kind, OwnerKind::Sign);
        let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
        let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
        let st = s.signed(sg.to_der().as_bytes().to_vec()).unwrap();
        assert!(st.sent && st.kind == OwnerKind::Write);
        // a frame that is not a frame of this connection
        let end = s.on_frame(vec![0xff; 40]).expect("the session ends");
        assert_eq!(end.kind, OwnerKind::Ended);
        assert!(end.detail.starts_with("[RESET_UNSURE]") && end.detail.contains("不確定有沒有完成"), "{}", end.detail);
    }

    /// #255 (owner 2026-12-04): the members list says whether a node has a secure element, from the certificate the
    /// node record keeps (its FORM), never from a field the node reports. Only this phone's own nodes can be
    /// judged at all — a net record keeps only a member's `dac_pub_hash`.
    #[cfg(feature = "dev-trust")]
    #[test]
    fn node_chips_reads_the_form_of_each_kept_certificate() {
        use crate::replay_node::vectors;
        use crate::v2node;
        let v = vectors();
        let s_node = vec![9u8; 32];
        let rec = |id: &str, cert: Option<Vec<u8>>| {
            let mut m = vec![(Value::Uint(1), Value::Text(id.into())), (Value::Uint(2), Value::Bytes(vec![1; 32]))];
            if let Some(c) = cert {
                m.push((Value::Uint(3), Value::Bytes(c)));
            }
            cbor::encode(&Value::Map(m))
        };
        let file = rec("aaaaaaaaaaaaaaaaaa", Some(v2node::file_node_cert(&v, s_node.clone())));
        // the chip form needs the chip root, which only batman-proto's tests can reach (`test-vectors`): its own
        // row is nodecert's `record_identity_rows`
        let out = node_chips(vec![file.clone()]);
        assert_eq!(out.len(), 1, "the file record is judged");
        assert_eq!((out[0].device_id.as_str(), out[0].chip), ("aaaaaaaaaaaaaaaaaa", false), "the file form has no chip");
        assert_eq!(out[0].dac_hash.len(), 64, "the hash a net record names a member by");
        // nothing is said about a record that cannot be judged: no certificate, not a record, a certificate that
        // does not verify. Saying 「沒有」 for any of these would be a claim this phone cannot make.
        assert!(node_chips(vec![rec("cccccccccccccccccc", None)]).is_empty(), "no certificate: left out");
        assert!(node_chips(vec![vec![0xff; 9]]).is_empty(), "not a record: left out");
        assert!(node_chips(vec![rec("dddddddddddddddddd", Some(vec![0x55; 40]))]).is_empty(), "a certificate that does not verify: left out");
        // the caller's copies are zeroed, as AdvResolver::new does
        let mut given = vec![file.clone()];
        let _ = node_chips(std::mem::take(&mut given));
        let mut one = vec![file];
        node_chips(one.clone());
        one[0].fill(0);
        assert!(one[0].iter().all(|b| *b == 0));
    }

    /// The same records in a FIELD build: it has no dev root, so `verify_offline` refuses the certificate and
    /// nothing is claimed about the node — the members list leaves those cards blank rather than guessing
    /// 「沒有安全晶片」. Found by CI on 2026-12-06: the dev-build row above was written without this one and the
    /// field run failed on it.
    #[cfg(not(feature = "dev-trust"))]
    #[test]
    fn node_chips_claims_nothing_in_a_field_build() {
        use crate::v2node;
        let v = crate::replay_node::vectors();
        let rec = cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Text("aaaaaaaaaaaaaaaaaa".into())),
            (Value::Uint(3), Value::Bytes(v2node::file_node_cert(&v, vec![9u8; 32]))),
        ]));
        assert!(node_chips(vec![rec]).is_empty(), "a field build trusts no dev certificate, so it says nothing");
    }
}

/// #174 time/set (docs/design/174-rtc-boot-design-v5.md D5, D8; trace 174-rtc-trace.md I6, I7, X6): the phone's time
/// goes out as an owner-op {1: unix_ms}; the signed write is `sent` (a lost link after it = outcome unknown); a slow
/// op/nonce (> 2 s, a held request) is discarded and asked again, at most twice, with a fresh time; the answer says
/// what the node did. Written before the code.
#[cfg(test)]
mod time_set_tests {
    use super::*;
    use p256::ecdsa::signature::Signer;

    fn nonce() -> Result<Value, u64> {
        Ok(Value::Map(vec![(Value::Uint(1), Value::Bytes(vec![0x6d; 32]))]))
    }
    fn reply(applied: bool, rtc: &str, ntp: &str) -> Value {
        Value::Map(vec![
            (Value::Uint(1), Value::Bool(applied)),
            (Value::Uint(2), Value::Text("build".into())),
            (Value::Uint(3), Value::Nint(4999)), // -5000
            (Value::Uint(4), Value::Text(rtc.into())),
            (Value::Uint(5), Value::Bool(true)),
            (Value::Uint(6), Value::Bool(true)),
            (Value::Uint(7), Value::Text(ntp.into())),
        ])
    }

    /// drive one time/set; `rtts` = the op/nonce round trips the session will see, in order
    fn run(rtts: &[u64], answer: Result<Value, u64>) -> (Vec<String>, Vec<bool>, Option<Value>, OwnerStep) {
        let (mut s, mut n) = super::tests::logged_in();
        s.rtt_for_test = rtts.to_vec();
        let mut st = s.request_time_set().unwrap();
        let (mut verbs, mut sent, mut body) = (vec![], vec![], None);
        loop {
            st = match st.kind {
                OwnerKind::Write => {
                    sent.push(st.sent);
                    let (id, verb, b) = n.request_body(&st.frames);
                    let a = match verb.as_str() {
                        "op/nonce" => nonce(),
                        "time/set" => {
                            body = Some(b);
                            answer.clone()
                        }
                        v => panic!("unexpected {v}"),
                    };
                    verbs.push(verb);
                    let mut next = None;
                    for f in n.answer(id, a) {
                        next = s.on_frame(f).or(next);
                    }
                    next.expect("a step after the node's answer")
                }
                OwnerKind::Sign => {
                    let k = p256::ecdsa::SigningKey::from_slice(&[0x11; 32]).unwrap();
                    let sg: p256::ecdsa::Signature = k.sign(&st.sign_input);
                    s.signed(sg.to_der().as_bytes().to_vec()).unwrap()
                }
                OwnerKind::Answer => return (verbs, sent, body, st),
                k => panic!("time/set asks nothing else: {k:?}"),
            };
        }
    }

    #[test]
    fn the_phone_time_goes_out_and_the_write_is_sent() {
        let before = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_millis() as u64;
        let (verbs, sent, body, a) = run(&[100], Ok(reply(true, "ok", "persisted")));
        assert_eq!(verbs, ["op/nonce", "time/set"]);
        assert_eq!(sent, [false, true], "the signed time/set is a write whose loss is outcome unknown");
        let ms = body.unwrap().get(1).and_then(Value::as_uint).expect("key 1 unix_ms");
        assert!(ms >= before && ms < before + 10_000, "{ms} vs {before}");
        assert!(a.detail.starts_with("[TIME]"), "{}", a.detail);
    }

    #[test]
    fn a_slow_nonce_is_asked_again_then_given_up() {
        let (verbs, _, body, _) = run(&[2500, 300], Ok(reply(true, "ok", "persisted")));
        assert_eq!(verbs, ["op/nonce", "op/nonce", "time/set"], "one slow round trip: asked again");
        assert!(body.is_some());
        let (verbs, _, body, a) = run(&[2500, 2500, 2500], Ok(reply(true, "ok", "persisted")));
        assert_eq!(verbs, ["op/nonce", "op/nonce", "op/nonce"], "three slow ones: nothing sent");
        assert!(body.is_none());
        assert!(a.detail.contains("連線太慢"), "{}", a.detail);
    }

    #[test]
    fn the_answer_says_what_the_node_did() {
        let (_, _, _, a) = run(&[10], Ok(reply(true, "failed", "persisted")));
        assert!(a.detail.contains("時鐘寫入失敗"), "{}", a.detail);
        let (_, _, _, a) = run(&[10], Ok(reply(false, "ok", "persisted")));
        assert!(a.detail.contains("已經一致"), "{}", a.detail);
        let (_, _, _, a) = run(&[10], Err(12));
        assert!(a.detail.starts_with("[REQ_FAIL]"), "{}", a.detail);
    }
}

/// time/set's body: {1: the phone's clock, unix ms}
fn phone_time_body() -> Value {
    let ms = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0);
    Value::Map(vec![(Value::Uint(1), Value::Uint(ms))])
}

#[cfg(test)]
mod silence_tests {
    //! #255 silence design v3 §3.3 / §3.4 (T-Q1, T-Q4): the status view's switch fields and the result line decided
    //! with the read that followed the answer.
    use super::*;
    use batman_proto::flow::Applied;
    use batman_proto::silence::{self as sl, Enter, Exit};
    use batman_proto::statuspage::JoinButton;

    fn st(k16: Option<Vec<(Value, Value)>>) -> Result<Value, u64> {
        let mut e = vec![(Value::Uint(1), Value::Uint(2)), (Value::Uint(15), Value::Map(vec![(Value::Text("stale".into()), Value::Bool(true))]))];
        if let Some(x) = k16 {
            e.push((Value::Uint(16), Value::Map(x)));
        }
        Ok(Value::Map(e))
    }
    fn k(n: u64) -> (Value, Value) {
        (Value::Uint(n), Value::Bool(true))
    }
    fn want(w: bool) -> (Value, Value) {
        (Value::Uint(1), Value::Bool(w))
    }

    #[test]
    fn the_view_carries_the_switch() {
        let v = status_view_of(Some(&st(None)), None, true, false, JoinButton::Member);
        assert_eq!((v.silent, v.silent_unsaved, v.silent_on_air), (None, false, false), "no key 16: no switch");
        let v = status_view_of(Some(&st(Some(vec![want(false)]))), None, true, false, JoinButton::Member);
        assert_eq!(v.silent, Some(false));
        let v = status_view_of(Some(&st(Some(vec![want(true), k(2)]))), None, true, false, JoinButton::Member);
        assert_eq!((v.silent, v.silent_unsaved, v.silent_on_air, v.color.as_str(), v.sentence.as_str()), (Some(true), true, false, "yellow", "無線電靜默中"));
        let v = status_view_of(Some(&st(Some(vec![want(true), k(3)]))), None, true, false, JoinButton::Member);
        assert_eq!((v.silent, v.silent_on_air, v.color.as_str()), (Some(true), true, "red"));
        let v = status_view_of(Some(&Err(3)), None, true, false, JoinButton::Member);
        assert_eq!(v.silent, None);
    }

    #[test]
    fn the_result_reads_the_state_after_the_answer() {
        let on = st(Some(vec![want(true)]));
        let on_air = st(Some(vec![want(true), k(3)]));
        let off = st(Some(vec![want(false)]));
        let r = silence_result_of(None, true, Some(&on));
        assert_eq!((r.line.as_str(), r.apply_s, r.reboot_s, r.closing), ("", -1, -1, false));
        // enter accepted: no line; "closing" while the node still says on air
        let e = Some(SilenceLast::Enter(Enter::Entered { saved: true }));
        let r = silence_result_of(e, true, Some(&on_air));
        assert_eq!((r.line.as_str(), r.closing), ("", true));
        assert!(!silence_result_of(e, true, Some(&on)).closing);
        assert!(!silence_result_of(e, false, Some(&on_air)).closing, "a read that is not fresh decides nothing");
        let r = silence_result_of(Some(SilenceLast::Enter(Enter::Entered { saved: false })), true, Some(&on));
        assert_eq!(r.line, sl::ENTER_UNSAVED);
        // exit refused with 11: silent or unknown -> the sentence; not silent -> nothing
        let x = Some(SilenceLast::Exit(Exit::Rejected));
        assert_eq!(silence_result_of(x, true, Some(&on)).line, sl::CANNOT);
        assert_eq!(silence_result_of(x, true, Some(&off)).line, "");
        assert_eq!(silence_result_of(x, false, Some(&off)).line, sl::CANNOT, "not a fresh read: do not claim it is off");
        assert_eq!(silence_result_of(x, true, None).line, sl::CANNOT);
        // exit accepted
        let r = silence_result_of(Some(SilenceLast::Exit(Exit::Accepted(Applied::InPlace { max_s: 273 }))), true, Some(&on));
        assert_eq!((r.line.as_str(), r.apply_s, r.reboot_s), ("", 273, -1));
        let r = silence_result_of(Some(SilenceLast::Exit(Exit::Accepted(Applied::Reboot { down_s: 150 }))), true, Some(&off));
        assert_eq!((r.apply_s, r.reboot_s), (-1, 150));
        assert_eq!(silence_result_of(Some(SilenceLast::Exit(Exit::NoReply)), false, None).line, sl::UNSURE);
    }

    // #463 trace A3: what addr/repick's reply gives the page — the new address (node zone only), and how long to wait:
    // apply_max_s when applied in this boot, else the reboot window; a refusal gives nothing
    #[test]
    fn repick_reply_gives_the_address_and_the_wait() {
        let u = Value::Uint;
        let t = |s: &str| Value::Text(s.into());
        let ok = |e: Vec<(Value, Value)>| Outcome::Ok(Value::Map(e));
        let r = repick_of(&ok(vec![(u(1), t("10.41.72.239")), (u(4), Value::Bytes(vec![1; 32])), (u(6), u(150)), (u(8), u(330))]));
        assert_eq!(r, RepickResult { addr: "10.41.72.239".into(), apply_s: 330, reboot_s: -1 });
        let r = repick_of(&ok(vec![(u(1), t("10.41.72.239")), (u(4), Value::Bytes(vec![1; 32])), (u(5), u(5)), (u(6), u(150))]));
        assert_eq!((r.addr.as_str(), r.apply_s), ("10.41.72.239", -1));
        assert!(r.reboot_s > 0, "a reboot announced: its window counts down");
        assert_eq!(repick_of(&ok(vec![(u(1), t("10.41.200.5"))])).addr, "", "not a node-zone address");
        assert_eq!(repick_of(&ok(vec![(u(1), u(5))])).addr, "", "not text");
        assert_eq!(repick_of(&Outcome::Err { code: 9, detail: Value::Map(vec![]) }), RepickResult { addr: String::new(), apply_s: -1, reboot_s: -1 });
        assert!(repick_confirm().contains("TAK"));
    }

    // which verb was asked decides which outcome is kept: an exit must never be read as an enter (its line and its
    // apply window differ), sent or not
    #[test]
    fn the_verb_picks_the_outcome() {
        let ok = Outcome::Ok(Value::Map(vec![(Value::Uint(7), Value::Bool(true))]));
        assert_eq!(silence_last(SILENCE_ENTER, true, None, Some(&ok)), SilenceLast::Enter(Enter::Entered { saved: true }));
        let ok = Outcome::Ok(Value::Map(vec![(Value::Uint(4), Value::Bytes(vec![0; 32])), (Value::Uint(6), Value::Uint(150)), (Value::Uint(8), Value::Uint(123))]));
        assert_eq!(silence_last(SILENCE_EXIT, true, None, Some(&ok)), SilenceLast::Exit(Exit::Accepted(Applied::InPlace { max_s: 273 })));
        assert_eq!(silence_last(SILENCE_EXIT, false, Some(7), None), SilenceLast::Exit(Exit::NotSent { code: Some(7) }));
        assert_eq!(silence_last(SILENCE_ENTER, false, None, None), SilenceLast::Enter(Enter::NotSent { code: None }));
        assert_eq!(silence_last(SILENCE_ENTER, true, None, None), SilenceLast::Enter(Enter::NoReply));
        let refused = Outcome::Err { code: 11, detail: Value::Null };
        assert_eq!(silence_last(SILENCE_EXIT, true, None, Some(&refused)), SilenceLast::Exit(Exit::Rejected));
    }

    #[test]
    fn the_words_come_from_the_one_table() {
        let w = silence_words();
        assert_eq!((w.confirm_title.as_str(), w.locked.as_str(), w.closing.as_str(), w.limit_s), (sl::CONFIRM_TITLE, sl::LOCKED, sl::CLOSING, 15));
        assert_eq!((w.confirm_body.as_str(), w.confirm_maint.as_str(), w.wifi_note.as_str(), w.unsure.as_str()), (sl::CONFIRM_BODY, sl::CONFIRM_MAINT, sl::WIFI_NOTE, sl::UNSURE));
    }
}
