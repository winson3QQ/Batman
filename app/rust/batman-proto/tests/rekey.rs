//! Remove a member (docs/design/254-app-remove-member.md v6.4 §7): the admin's removal (rekey), the update for a
//! member (UpdateBundle), the member's import (mupdate) and 「把新密碼送給節點」 (updflow) against each other with
//! real keys, and against a fake node that checks a network/update the way node.go netUpdate does (each version
//! signed by the previous admins, version + 1, prev_hash = the stored netcfg's OBJECT_HASH, members signed, secrets in
//! the last step only, decrypted with ITS OWN ECDH key).

use batman_proto::cbor::{self, Value as V};
use batman_proto::conn::Conn;
use batman_proto::flow;
use batman_proto::joinflow::NetRecord;
use batman_proto::mrec::MNet;
use batman_proto::mupdate::{self, OwnNode, Prepared};
use batman_proto::netrec::{self, InviteRec, Member, MemberState, NetRec};
use batman_proto::nodecert::Verified;
use batman_proto::rekey::{self, Action, BundleAction, BundleEnd, BundleRefusal, End, NodeRead, Refusal, Rekey, Target, UpdateBundle};
use batman_proto::updflow::{self, SendUpdate};
use batman_proto::{cose, frame, noise};
use p256::ecdsa::signature::Signer;
use serde_json::Value as J;
use sha2::{Digest, Sha256};
use std::collections::VecDeque;
use std::path::PathBuf;

const FL: usize = 244;
const NET_ID: [u8; 16] = [0x5a; 16];
const SAE1: &str = "Sae0123456789abcdefghijk";
const ROOT1: [u8; 32] = [0x77; 32];

// keys: 0x66 admin; 0x11 / 0x22 this (admin) phone's owner / owner_enc; 0x31 / 0x32 person P; 0x33 / 0x34 person Q
// nodes (DAC / ECDH): A 0x55 / 0x43 (the admin's, the creator), A2 0x56 / 0x47 (the admin's second), B 0x57 / 0x44
// and B2 0x58 / 0x45 (P's), D 0x59 / 0x46 (Q's)
const ADMIN: u8 = 0x66;
const OWNER: u8 = 0x11;
const OWNER_ENC: u8 = 0x22;
const P: u8 = 0x31;
const P_ENC: u8 = 0x32;
const Q: u8 = 0x33;
const Q_ENC: u8 = 0x34;

fn key(b: u8) -> p256::ecdsa::SigningKey {
    p256::ecdsa::SigningKey::from_slice(&[b; 32]).unwrap()
}
fn pk(b: u8) -> [u8; 65] {
    key(b).verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap()
}
fn der(b: u8, tbs: &[u8]) -> Vec<u8> {
    let s: p256::ecdsa::Signature = key(b).sign(tbs);
    s.to_der().as_bytes().to_vec()
}
fn dac(b: u8) -> [u8; 32] {
    netrec::dac_hash(&pk(b))
}
fn ecdh_z(priv_b: u8, peer: &[u8; 65]) -> [u8; 32] {
    let s = p256::SecretKey::from_slice(&[priv_b; 32]).unwrap();
    let z = p256::ecdh::diffie_hellman(s.to_nonzero_scalar(), p256::PublicKey::from_sec1_bytes(peer).unwrap().as_affine());
    z.raw_secret_bytes().as_slice().try_into().unwrap()
}
fn m(pairs: Vec<(u64, V)>) -> V {
    V::Map(pairs.into_iter().map(|(k, v)| (V::Uint(k), v)).collect())
}
fn sign1(by: u8, ct: &str, payload: &[u8]) -> Vec<u8> {
    let label = cose::label_of(ct).unwrap();
    let raw = batman_proto::sig::der_to_raw_low_s(&der(by, &cose::sign1_tbs(ct, label, payload))).unwrap();
    cose::sign1(ct, payload, &raw)
}

#[derive(Clone, Copy)]
struct N {
    dac: u8,
    ecdh: u8,
    owner: u8,
    enc: u8,
}
const A: N = N { dac: 0x55, ecdh: 0x43, owner: OWNER, enc: OWNER_ENC };
const A2: N = N { dac: 0x56, ecdh: 0x47, owner: OWNER, enc: OWNER_ENC };
const B: N = N { dac: 0x57, ecdh: 0x44, owner: P, enc: P_ENC };
const B2: N = N { dac: 0x58, ecdh: 0x45, owner: P, enc: P_ENC };
const D: N = N { dac: 0x59, ecdh: 0x46, owner: Q, enc: Q_ENC };

fn dev(n: N) -> String {
    format!("aabbccddeeff0011{:02x}{:02x}", n.dac, n.ecdh)
}
fn entry(n: N, state: MemberState, known: Option<u32>) -> Member {
    Member {
        dac_pub_hash: dac(n.dac),
        ecdh_pub: pk(n.ecdh),
        name: format!("n{:02x}", n.dac),
        owner_pub: pk(n.owner),
        owner_enc_pub: pk(n.enc),
        device_id: Some(dev(n)),
        state,
        prev_country: None,
        known,
        mesh_addr: None,
    }
}
fn verified(n: N) -> Verified {
    Verified { device_id: dev(n), dac_der: vec![], dac_pub: pk(n.dac), ecdh_pub: pk(n.ecdh), claim_sn: [0; 9], proof_pub: [4; 65], chip: false }
}
fn netcfg_v1() -> Vec<u8> {
    sign1(ADMIN, cose::CT_NETCFG, &cose::net_config_payload(&NET_ID, 1, None, "隊伍", "TW", "bm-5a5a5a5a5a5a", 40, 4, &[pk(ADMIN)]))
}
fn members_v1() -> Vec<u8> {
    let e = entry(A, MemberState::Applied, None);
    let c = cose::Member { dac_pub_hash: &e.dac_pub_hash, ecdh_pub: &e.ecdh_pub, name: &e.name, owner_pub: &e.owner_pub, owner_enc_pub: &e.owner_enc_pub, mesh_addr: None };
    sign1(ADMIN, cose::CT_MEMBERS, &cose::member_list_payload(&NET_ID, 1, None, &[c]))
}
/// an applied v1 record (keys 7 / 8 = v1, no key 13: a record from before this change) with key 11 = `list`
fn record(list: Vec<Member>) -> NetRec {
    let base = NetRecord {
        net_id: NET_ID,
        mesh_id: "bm-5a5a5a5a5a5a".into(),
        channel: 40,
        bw: 4,
        sae: SAE1.into(),
        net_root: ROOT1,
        netcfg: netcfg_v1(),
        members: members_v1(),
        secrets: vec![1, 2, 3],
    };
    NetRec { base, state: "applied".into(), list: Some(list), invites: None, versions: None, departed: None }
}
fn team() -> NetRec {
    record(vec![entry(A, MemberState::Applied, None), entry(B, MemberState::Approved, None), entry(D, MemberState::Approved, None)])
}
fn applied_info(version: u64) -> V {
    m(vec![(4, V::Text("1.5.14-wsl.25+fbc01ae.fw02f0913".into())), (9, V::Uint(version)), (10, V::Bytes(NET_ID.to_vec())), (11, V::Bool(false))])
}
fn reads(pairs: &[(N, Option<V>)]) -> Vec<NodeRead> {
    pairs.iter().map(|(n, i)| NodeRead { dac_hash: dac(n.dac), info: i.clone() }).collect()
}

/// a removal driven to its end: (end, the record after (None = nothing written), admin signatures)
struct Ran {
    end: End,
    rec: Option<NetRec>,
    signs: usize,
}
fn run_rekey(rec: &NetRec, target: Target, r: &[NodeRead], sign_fail_at: Option<usize>, persist_ok: bool) -> Ran {
    let (mut f, mut a) = Rekey::start(&netrec::encode(rec), 1, &pk(ADMIN), &pk(OWNER), &target, r);
    let (mut signs, mut out) = (0, None);
    loop {
        a = match a {
            Action::SignAdmin { tbs } => {
                let d = if sign_fail_at == Some(signs) { vec![] } else { der(ADMIN, &tbs) };
                signs += 1;
                f.signed(&d).unwrap()
            }
            Action::Persist { plain, rel, expected_gen } => {
                assert_eq!((rel.as_str(), expected_gen), ("net/5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a", 1));
                if persist_ok {
                    out = Some(netrec::decode(&plain).unwrap());
                    f.persisted().unwrap()
                } else {
                    f.persist_failed(None).unwrap()
                }
            }
            Action::Done(end) => return Ran { end, rec: out, signs },
        }
    }
}
fn removed(rec: &NetRec, target: Target) -> NetRec {
    let r = run_rekey(rec, target, &[], None, true);
    assert!(matches!(r.end, End::Committed { .. }), "{:?}", r.end);
    r.rec.unwrap()
}
fn bundle(rec: &NetRec, person: u8) -> Result<String, BundleEnd> {
    let (mut b, mut a) = UpdateBundle::start(&netrec::encode(rec), &pk(ADMIN), &pk(OWNER), &pk(person));
    loop {
        a = match a {
            BundleAction::SignAdmin { tbs } => b.signed(&der(ADMIN, &tbs)).unwrap(),
            BundleAction::Done(BundleEnd::Out { hex }) => return Ok(hex),
            BundleAction::Done(e) => return Err(e),
        }
    }
}
fn bundle_signs(rec: &NetRec, person: u8) -> usize {
    let (mut b, mut a) = UpdateBundle::start(&netrec::encode(rec), &pk(ADMIN), &pk(OWNER), &pk(person));
    let mut n = 0;
    while let BundleAction::SignAdmin { tbs } = a {
        n += 1;
        a = b.signed(&der(ADMIN, &tbs)).unwrap();
    }
    n
}

/// net_secrets of `version` for node `n` with these SAE / net_root (what an admin would make)
fn node_secrets(version: u32, sae: &str, root: &[u8; 32], n: N) -> Vec<u8> {
    let plain = cbor::encode(&m(vec![(1, V::Text(sae.into())), (2, V::Bytes(root.to_vec()))]));
    let enc = cose::encrypt_to(&plain, cose::LABEL_SECRETS, &pk(n.ecdh), &dac(n.dac), &NET_ID, version).unwrap();
    sign1(ADMIN, cose::CT_SECRETS, &cose::net_secrets_payload(&NET_ID, version, &dac(n.dac), &enc.object))
}
/// (SAE, net_root) a node decrypts from a net_secrets Sign1 with its own ECDH key
fn open_secrets(s: &[u8], n: N) -> (String, Vec<u8>) {
    let p = netrec::sign1_payload(s).unwrap();
    assert_eq!(p.get(3).and_then(V::as_bytes), Some(&dac(n.dac)[..]), "secrets for this node");
    let ver = p.get(2).and_then(V::as_uint).unwrap() as u32;
    let enc = p.get(4).unwrap();
    let z = ecdh_z(n.ecdh, &cose::recipient_eph(enc).unwrap());
    let pt = cbor::decode(&cose::decrypt(enc, cose::LABEL_SECRETS, &dac(n.dac), &NET_ID, ver, &z).unwrap()).unwrap();
    (pt.get(1).and_then(V::as_text).unwrap().to_string(), pt.get(2).and_then(V::as_bytes).unwrap().to_vec())
}
/// P's phone after importing the v1 approval for node B
fn p_mnet(me: N) -> MNet {
    MNet {
        net_id: NET_ID,
        version: 1,
        netcfg: netcfg_v1(),
        members: members_v1(),
        secrets: node_secrets(1, SAE1, &ROOT1, me),
        net_root: ROOT1,
        me: Some(entry(me, MemberState::Applied, None)),
        invite_hash: [9; 32],
        versions: None,
        node_secrets: vec![],
        switch: None,
    }
}
fn own(ns: &[N]) -> Vec<OwnNode> {
    ns.iter().map(|n| OwnNode { dac_hash: dac(n.dac), device_id: dev(*n) }).collect()
}
#[derive(Debug, PartialEq)]
enum Imp {
    Advanced(u32),
    Added,
    Already,
}
/// the member import, both parts (Kotlin's ECDH = `enc`'s private key); the new mnet when written
fn import_as(x: &MNet, hex: &str, mine: &[N], enc: u8) -> Result<(Imp, MNet), mupdate::Refusal> {
    let plain = x.encode();
    match mupdate::prepare(hex, Some(&plain), 3, &own(mine), &pk(enc))? {
        Prepared::Advance { to, eph_pub, mnet_gen } => {
            let z = ecdh_z(enc, &eph_pub);
            let (p, id, g) = mupdate::import(hex, Some(&plain), 3, mnet_gen, &own(mine), &pk(enc), Some(&z))?;
            assert_eq!((id, g), (NET_ID, 3));
            Ok((Imp::Advanced(to), MNet::decode(&p).unwrap()))
        }
        Prepared::AddSecrets { mnet_gen } => {
            let (p, _, _) = mupdate::import(hex, Some(&plain), 3, mnet_gen, &own(mine), &pk(enc), None)?;
            Ok((Imp::Added, MNet::decode(&p).unwrap()))
        }
        Prepared::AlreadyImported => Ok((Imp::Already, x.clone())),
    }
}
fn import(x: &MNet, hex: &str, mine: &[N]) -> Result<(Imp, MNet), mupdate::Refusal> {
    import_as(x, hex, mine, P_ENC)
}

// ---- the fake node -----------------------------------------------------------------------------------------------

#[derive(Clone)]
enum Ans {
    Info(V),
    Err(u64, V),
}

struct Node {
    t: snow::TransportState,
    rx: frame::Reassembler,
    who: N,
    version: u64,
    cfg_hash: [u8; 32],
    k4: String,
    in_net: bool,
    unfinished: bool,
    /// (SAE, net_root) the node runs with
    keys: (String, Vec<u8>),
    got: Vec<String>,
    /// queued answers to info (None = the node's own state)
    info_q: VecDeque<Option<Ans>>,
    /// the next network/update answer instead of applying (the node's own verdict when None)
    update_q: VecDeque<Ans>,
    chunks: Vec<u8>,
    /// the updates it refused, why
    refused: Vec<String>,
    /// #255 (255-app-switch-design-v3.md A11): a v2.0 node. network/update only stores `pending`
    /// (node/sl3net.go:189-204); network/switch makes it current (:207-258). false = the one-phase node (v1.6).
    two_phase: bool,
    /// (version, OBJECT_HASH of its net_config, the keys it would run with)
    pending: Option<(u64, [u8; 32], (String, Vec<u8>))>,
    /// the next network/switch answer instead of the node's own verdict
    switch_q: VecDeque<Ans>,
    /// queued answers to status (None = the node's own: {10: last_op} when it has one)
    status_q: VecDeque<Option<Ans>>,
    /// status key 10 (node/sl3net.go:266-296): {1 result, 2 kind, 3 gen, 4 signer_hash}
    last_op: Option<V>,
    /// the payload of every switch object it accepted or refused (what the phone signed)
    switches: Vec<V>,
    /// every switch object as it arrived (its bytes)
    switch_raw: Vec<Vec<u8>>,
}

fn sha(b: &[u8]) -> Vec<u8> {
    use sha2::{Digest, Sha256};
    Sha256::digest(b).to_vec()
}
fn last_op(result: &str, kind: &str, signer: &[u8]) -> V {
    m(vec![(1, V::Text(result.into())), (2, V::Text(kind.into())), (3, V::Uint(7)), (4, V::Bytes(signer.to_vec()))])
}

fn vectors() -> J {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/vectors/219-protocol/vectors.json");
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}

fn pair(who: N) -> (Conn, Node) {
    let v = vectors();
    let priv_ = hex::decode(v["keys"]["s_node_priv"].as_str().unwrap()).unwrap();
    let p: snow::params::NoiseParams = "Noise_NX_25519_ChaChaPoly_SHA256".parse().unwrap();
    let pro = noise::prologue(noise::Mode::Nx, Some("x"));
    let mut r = snow::Builder::new(p).prologue(&pro).unwrap().local_private_key(&priv_).unwrap().build_responder().unwrap();
    let mut i = noise::Initiator::new(noise::Mode::Nx, Some("x"), None).unwrap();
    let mut buf = vec![0u8; 65535];
    r.read_message(&i.msg1().unwrap(), &mut buf).unwrap();
    let n = r.write_message(b"cert", &mut buf).unwrap();
    let (_, s) = i.read_msg2(&buf[..n]).unwrap();
    let node = Node {
        t: r.into_transport_mode().unwrap(),
        rx: frame::Reassembler::new(FL, 8192),
        who,
        version: 1,
        cfg_hash: cose::object_hash(&netcfg_v1()).unwrap(),
        k4: "1.5.14-wsl.25+fbc01ae.fw02f0913".into(),
        in_net: true,
        unfinished: false,
        keys: (SAE1.into(), ROOT1.to_vec()),
        got: vec![],
        info_q: VecDeque::new(),
        update_q: VecDeque::new(),
        chunks: vec![],
        refused: vec![],
        two_phase: false,
        pending: None,
        switch_q: VecDeque::new(),
        status_q: VecDeque::new(),
        last_op: None,
        switches: vec![],
        switch_raw: vec![],
    };
    (Conn::new(s, FL), node)
}

impl Node {
    fn info(&self) -> V {
        let mut e = vec![(4, V::Text(self.k4.clone())), (11, V::Bool(self.unfinished))];
        if self.in_net {
            e.push((9, V::Uint(self.version)));
            e.push((10, V::Bytes(NET_ID.to_vec())));
        }
        m(e)
    }

    /// node.go netUpdate's checks, then the change
    fn update(&mut self, body: &V) -> Result<u64, String> {
        let Some(V::Array(chain)) = body.get(1) else { return Err("shape".into()) };
        let (mut ver, mut prev) = (self.version, self.cfg_hash);
        let mut last_sec = None;
        let mut through = self.pending.is_none();
        for (i, s) in chain.iter().enumerate() {
            let last = i + 1 == chain.len();
            if s.get(3).is_some() != last {
                return Err("update shape".into());
            }
            let cfg = cbor::encode(s.get(1).ok_or("1")?);
            let c = cose::verify_sign1(&cfg, cose::CT_NETCFG, cose::LABEL_NETCFG, &[pk(ADMIN)]).map_err(|_| "chain link")?;
            if c.payload.get(2).and_then(V::as_uint) != Some(ver + 1) || c.payload.get(3).and_then(V::as_bytes) != Some(&prev[..]) {
                return Err("chain not contiguous".into());
            }
            if c.payload.get(5).and_then(V::as_text) != Some("TW") {
                return Err("country".into());
            }
            let mem = cbor::encode(s.get(2).ok_or("2")?);
            let mm = cose::verify_sign1(&mem, cose::CT_MEMBERS, cose::LABEL_MEMBERS, &[pk(ADMIN)]).map_err(|_| "member_list")?;
            if mm.payload.get(2).and_then(V::as_uint) != Some(ver + 1) {
                return Err("member_list version".into());
            }
            ver += 1;
            prev = c.hash;
            through = through || self.pending.as_ref().is_some_and(|p| p.1 == c.hash);
            if last {
                last_sec = Some(cbor::encode(s.get(3).unwrap()));
            }
        }
        let sec = last_sec.ok_or("no secrets")?;
        let sp = cose::verify_sign1(&sec, cose::CT_SECRETS, cose::LABEL_SECRETS, &[pk(ADMIN)]).map_err(|_| "secrets signature")?;
        if sp.payload.get(2).and_then(V::as_uint) != Some(ver) || sp.payload.get(3).and_then(V::as_bytes) != Some(&dac(self.who.dac)[..]) {
            return Err("secrets of another version / node".into());
        }
        if self.two_phase {
            // sl3net.go:167-178: a pending waits — only a chain through it; the same object again changes nothing
            if !through {
                return Err("a pending waits".into());
            }
            self.pending = Some((ver, prev, open_secrets(&sec, self.who)));
            return Ok(ver);
        }
        self.keys = open_secrets(&sec, self.who);
        self.version = ver;
        self.cfg_hash = prev;
        Ok(ver)
    }

    /// node/sl3net.go netSwitchR: the signature first (the pending's admins), then net_id / version / hash; the
    /// refusals as provd passes them on (provd/session.go:603-618: EBadObject 4, EState 11, both with an empty body)
    fn switch(&mut self, body: &V) -> Ans {
        let Some(obj) = body.get(1) else { return Ans::Err(4, m(vec![])) };
        let obj = cbor::encode(obj);
        self.switch_raw.push(obj.clone());
        let Some((ver, hash, keys)) = self.pending.clone() else { return Ans::Err(11, m(vec![])) };
        let Ok(sw) = cose::verify_sign1(&obj, cose::CT_SWITCH, cose::LABEL_SWITCH, &[pk(ADMIN)]) else {
            return Ans::Err(4, m(vec![]));
        };
        self.switches.push(sw.payload.clone());
        let p = &sw.payload;
        if p.get(1).and_then(V::as_bytes) != Some(&NET_ID[..]) || p.get(2).and_then(V::as_uint) != Some(ver) || p.get(3).and_then(V::as_bytes) != Some(&hash[..]) {
            return Ans::Err(11, m(vec![]));
        }
        self.version = ver;
        self.cfg_hash = hash;
        self.keys = keys;
        self.pending = None;
        self.last_op = Some(last_op("pending", "switch", &sha(&sw.signer)));
        // sl3verbs.go:208-215, in place: {1 version, 4 op, 6: 150, 8: 350}, no key 5
        Ans::Info(m(vec![(1, V::Uint(ver)), (4, V::Bytes(sw.hash.to_vec())), (6, V::Uint(150)), (8, V::Uint(350))]))
    }

    fn on(&mut self, frames: &[Vec<u8>]) -> Vec<Vec<u8>> {
        let mut out = vec![];
        for f in frames {
            let Some(msg) = self.rx.push(f).unwrap() else { continue };
            let mut buf = vec![0u8; 65535];
            let n = self.t.read_message(&msg, &mut buf).unwrap();
            let req = cbor::decode(&buf[..n]).unwrap();
            let id = req.get(1).and_then(V::as_uint).unwrap();
            let verb = req.get(2).and_then(V::as_text).unwrap().to_string();
            let body = match req.get(6) {
                Some(c) => {
                    self.chunks.extend(req.get(3).and_then(V::as_bytes).unwrap());
                    if c.get(1) != c.get(2) {
                        continue;
                    }
                    let b = cbor::decode(&self.chunks).unwrap();
                    self.chunks.clear();
                    b
                }
                None => req.get(3).unwrap().clone(),
            };
            self.got.push(verb.clone());
            let a = match verb.as_str() {
                "info" => self.info_q.pop_front().flatten().unwrap_or_else(|| Ans::Info(self.info())),
                "network/update" => match self.update_q.pop_front() {
                    Some(x) => x,
                    None => match self.update(&body) {
                        Ok(v) => Ans::Info(m(vec![(1, V::Uint(v))])),
                        Err(why) => {
                            // sl3net.go:75-76, 167-174: not contiguous / a pending waits -> EStaleVersion 5
                            let code = if why.contains("contiguous") || why.contains("pending") { 5 } else { 4 };
                            self.refused.push(why);
                            Ans::Err(if self.two_phase { code } else { 4 }, m(vec![]))
                        }
                    },
                },
                "network/switch" if self.two_phase => match self.switch_q.pop_front() {
                    Some(x) => x,
                    None => self.switch(&body),
                },
                "status" => {
                    self.status_q.pop_front().flatten().unwrap_or_else(|| Ans::Info(m(self.last_op.clone().map(|l| vec![(10, l)]).unwrap_or_default())))
                }
                _ => Ans::Err(2, m(vec![])),
            };
            let reply = match a {
                Ans::Info(b) => m(vec![(1, V::Uint(id)), (3, b), (4, V::Uint(0))]),
                Ans::Err(c, d) => m(vec![(1, V::Uint(id)), (4, V::Uint(c)), (5, d)]),
            };
            let n = self.t.write_message(&cbor::encode(&reply), &mut buf).unwrap();
            out.extend(frame::split(&buf[..n], FL).unwrap());
        }
        out
    }
}

struct Sent {
    end: updflow::End,
    signs: usize,
    waits: usize,
    /// per write: whether it carried a state-changing request (255-app-switch-design-v3.md §3.2, the `sent` contract)
    sent: Vec<bool>,
    /// `SendUpdate::switch_away_s` at the end
    away: Option<u64>,
}
fn send(node: &mut Node, conn: Conn, record_plain: Vec<u8>, member: bool, who: Option<Verified>) -> Sent {
    send_opts(node, conn, record_plain, member, who, None)
}
/// `fail_sign`: the admin key refuses the n-th signature (1-based)
fn send_opts(node: &mut Node, conn: Conn, record_plain: Vec<u8>, member: bool, who: Option<Verified>, fail_sign: Option<usize>) -> Sent {
    let inp = updflow::Input { record_plain, member, node: who, owner_pub: pk(if member { P } else { OWNER }), admin_pub: pk(ADMIN) };
    let (mut f, mut a) = SendUpdate::start(conn, inp);
    let (mut signs, mut waits) = (0, 0);
    let mut sent = vec![];
    loop {
        a = match a {
            updflow::Action::Write(fr) => {
                sent.push(f.wrote_request());
                let mut next = None;
                for r in node.on(&fr) {
                    if let Some(x) = f.on_frame(&r) {
                        next = Some(x);
                    }
                }
                next.expect("the node answered")
            }
            updflow::Action::SignAdmin { tbs } => {
                signs += 1;
                if fail_sign == Some(signs) { f.signed(&[]).unwrap() } else { f.signed(&der(ADMIN, &tbs)).unwrap() }
            }
            updflow::Action::Wait { ms } => {
                assert!(ms == 2000 || ms == 1000, "{ms}");
                waits += 1;
                f.resume().unwrap()
            }
            updflow::Action::Done(end) => return Sent { end, signs, waits, sent, away: f.switch_away_s() },
        }
    }
}

// ---- T1 / T3 / T4: v+1 --------------------------------------------------------------------------------------------

#[test]
fn t1_the_next_version_changes_only_what_it_must() {
    let rec = team();
    let after = removed(&rec, Target::Person(pk(P)));
    let (c1, c2) = (netrec::sign1_payload(&rec.base.netcfg).unwrap(), netrec::sign1_payload(&after.base.netcfg).unwrap());
    let V::Map(e1) = &c1 else { panic!() };
    let V::Map(e2) = &c2 else { panic!() };
    assert_eq!(e1.len(), e2.len(), "the same keys");
    for ((k1, v1), (k2, v2)) in e1.iter().zip(e2) {
        assert_eq!(k1, k2);
        match k1 {
            V::Uint(2) => assert_eq!(v2, &V::Uint(2)),
            V::Uint(3) => assert_eq!(v2.as_bytes(), Some(&cose::object_hash(&rec.base.netcfg).unwrap()[..])),
            _ => assert_eq!(v1, v2, "netcfg key {k1:?} as before"),
        }
    }
    // signed by v1's admins (this phone), the node rule (the fake node below checks the same)
    cose::verify_sign1(&after.base.netcfg, cose::CT_NETCFG, cose::LABEL_NETCFG, &[pk(ADMIN)]).unwrap();
    let mp = cose::verify_sign1(&after.base.members, cose::CT_MEMBERS, cose::LABEL_MEMBERS, &[pk(ADMIN)]).unwrap().payload;
    cose::exact_keys(&mp, &[1, 2, 3, 4, 5, 6, 7], &[]).unwrap();
    assert_eq!(mp.get(2), Some(&V::Uint(2)));
    assert_eq!(mp.get(3).and_then(V::as_bytes), Some(&cose::object_hash(&rec.base.members).unwrap()[..]));
    let V::Array(list) = mp.get(4).unwrap() else { panic!() };
    // key 11's order without B (P's), each entry exactly keys 1-5
    let dacs: Vec<_> = list.iter().map(|x| x.get(1).and_then(V::as_bytes).unwrap().to_vec()).collect();
    assert_eq!(dacs, vec![dac(A.dac).to_vec(), dac(D.dac).to_vec()]);
    for x in list {
        cose::exact_keys(x, &[1, 2, 3, 4, 5], &[]).unwrap();
    }
    assert_eq!(netrec::removed_of(&mp).unwrap(), vec![dac(B.dac)]);
    // the record: key 13 = [v1 (from keys 7 / 8), v2], keys 5-8 new, key 11 without B
    let h = after.versions.as_ref().unwrap();
    assert_eq!(h.iter().map(|x| x.version).collect::<Vec<_>>(), vec![1, 2]);
    assert_eq!((h[0].netcfg.clone(), h[0].members.clone()), (rec.base.netcfg.clone(), rec.base.members.clone()));
    assert_eq!((h[1].netcfg.clone(), h[1].members.clone()), (after.base.netcfg.clone(), after.base.members.clone()));
    assert_ne!(after.base.sae, rec.base.sae);
    assert_ne!(after.base.net_root, rec.base.net_root);
    assert_eq!(after.base.sae.len(), 24);
    let l = after.list.as_ref().unwrap();
    assert_eq!(l.iter().map(|x| x.dac_pub_hash).collect::<Vec<_>>(), vec![dac(A.dac), dac(D.dac)]);
    assert_eq!(after.base.secrets, rec.base.secrets, "key 9 untouched");
}

#[test]
fn t1_removed_lists_the_union_and_drops_a_listed_node() {
    // v2 removes P; P is re-approved (B back in key 11); v3 removes Q -> removed = {D}: B is listed again
    let v2 = removed(&team(), Target::Person(pk(P)));
    let mut back = v2.clone();
    back.list.as_mut().unwrap().push(entry(B, MemberState::Approved, Some(2)));
    let v3 = removed(&back, Target::Person(pk(Q)));
    let mp = netrec::sign1_payload(&v3.base.members).unwrap();
    assert_eq!(netrec::removed_of(&mp).unwrap(), vec![dac(D.dac)]);
    let listed: Vec<_> = match mp.get(4) {
        Some(V::Array(a)) => a.iter().map(|x| x.get(1).and_then(V::as_bytes).unwrap().to_vec()).collect(),
        _ => panic!(),
    };
    assert_eq!(listed, vec![dac(A.dac).to_vec(), dac(B.dac).to_vec()]);
    // "removed before" still knows B (some kept version lists it)
    assert!(v3.removed_ever().unwrap().contains(&dac(B.dac)));
}

#[test]
fn t3_an_older_record_gets_one_version_and_every_member_is_listed() {
    let rec = team();
    assert_eq!(rec.history().unwrap().iter().map(|x| x.version).collect::<Vec<_>>(), vec![1]);
    let e = entry(B, MemberState::Approved, None);
    assert_eq!(rec.known_of(&e).unwrap(), 0, "no key 10 = the oldest version − 1");
    let after = removed(&rec, Target::Person(pk(Q)));
    let r = rekey::recipients(&after, &pk(OWNER)).unwrap();
    assert_eq!(r.iter().map(|x| x.owner_pub).collect::<Vec<_>>(), vec![pk(P)]);
    assert!(!r[0].unknown_before, "oldest kept version is 1: nothing unknown");
    assert!(r[0].old_approval, "B is approved and behind: the paste-order line");
    // a record whose key 7 is already v2 (written back by an older app): the derived version is 2
    let mut old = after.clone();
    old.versions = None;
    assert_eq!(old.history().unwrap()[0].version, 2);
    let r = rekey::recipients(&old, &pk(OWNER)).unwrap();
    assert!(r[0].unknown_before, "after a downgrade: 「升級前的版本不明」");
}

#[test]
fn t4_updates_after_the_commit_sign_only_secrets_and_carry_the_stored_bytes() {
    let after = removed(&team(), Target::Person(pk(Q)));
    // #255 T-M1: + the switch (255-member-switch-design-v3.md §5.1)
    assert_eq!(bundle_signs(&after, P), 3, "one node + member_secrets + the switch: netcfg / members are never signed again");
    let hex = bundle(&after, P).unwrap();
    let raw = batman_proto::invite::qr_object(&hex, rekey::QR_UPDATE).unwrap();
    let v = cbor::decode(&raw).unwrap();
    let V::Array(steps) = v.get(2).unwrap() else { panic!() };
    // B has no key 10 = the oldest − 1 = 0: start = max(0 + 1, 2 − 15, 1) = 1 -> v1 and v2, the stored bytes
    assert_eq!(steps.len(), 2);
    let h = after.versions.unwrap();
    for (s, x) in steps.iter().zip(&h) {
        assert_eq!((cbor::encode(s.get(1).unwrap()), cbor::encode(s.get(2).unwrap())), (x.netcfg.clone(), x.members.clone()));
    }
}

// ---- T2: nothing written before the commit ------------------------------------------------------------------------

#[test]
fn t2_a_failed_signature_or_write_changes_nothing() {
    for at in [0, 1] {
        let r = run_rekey(&team(), Target::Person(pk(P)), &[], Some(at), true);
        assert_eq!((r.end, r.rec.is_none()), (End::SignFailed, true), "signature {at}");
    }
    let r = run_rekey(&team(), Target::Person(pk(P)), &[], None, false);
    assert_eq!(r.end, End::PersistFailed(None));
    assert!(r.rec.is_none());
}

// ---- §3.1 preconditions, §2.4 version check (T15, T26, T32, T33, T38) ------------------------------------------------

#[test]
fn t38_preconditions() {
    let mut pending = team();
    pending.state = "pending".into();
    assert_eq!(run_rekey(&pending, Target::Person(pk(P)), &[], None, true).end, End::Refused(Refusal::NotApplied));
    // admins != [this phone]
    let mut two = team();
    two.base.netcfg = sign1(ADMIN, cose::CT_NETCFG, &cose::net_config_payload(&NET_ID, 1, None, "隊伍", "TW", "bm-5a5a5a5a5a5a", 40, 4, &[pk(ADMIN), pk(0x67)]));
    let r = run_rekey(&two, Target::Person(pk(P)), &[], None, true);
    assert_eq!((r.end, r.signs), (End::Refused(Refusal::NotSoleAdmin), 0));
    // this phone's own person: never
    assert_eq!(run_rekey(&team(), Target::Person(pk(OWNER)), &[], None, true).end, End::Refused(Refusal::SelfPerson));
    // nobody of that owner_pub / not one of this phone's nodes
    assert_eq!(run_rekey(&team(), Target::Person(pk(0x70)), &[], None, true).end, End::Refused(Refusal::NoTarget));
    assert_eq!(run_rekey(&team(), Target::Node(dac(B.dac)), &[], None, true).end, End::Refused(Refusal::NoTarget));
    // key 11 is written as the list itself: excluding the last own node of a one-node network leaves Some([])
    let solo = record(vec![entry(A, MemberState::Applied, None)]);
    let after = removed(&solo, Target::Node(dac(A.dac)));
    assert_eq!(after.list, Some(vec![]));
    assert_eq!(netrec::decode(&netrec::encode(&after)).unwrap().list, Some(vec![]), "Some(empty) survives the codec");
}

#[test]
fn t32_a_joining_own_node_can_be_excluded_but_another_one_blocks() {
    let rec = record(vec![entry(A, MemberState::Applied, None), entry(A2, MemberState::Joining, None), entry(B, MemberState::Approved, None)]);
    let after = removed(&rec, Target::Node(dac(A2.dac)));
    assert!(after.removed_ever().unwrap().contains(&dac(A2.dac)), "the excluded joining node is in removed");
    // negative control: the joining node is not the one being excluded
    let r = run_rekey(&rec, Target::Person(pk(P)), &[], None, true);
    assert_eq!((r.end, r.signs), (End::Refused(Refusal::Joining(dev(A2)[16..].to_string())), 0));
}

#[test]
fn t15_the_own_nodes_vouch_for_the_record() {
    let rec = record(vec![entry(A, MemberState::Applied, None), entry(A2, MemberState::Applied, None), entry(B, MemberState::Approved, None)]);
    // a node at v + 1: no start, no signature, that node named
    let r = run_rekey(&rec, Target::Person(pk(P)), &reads(&[(A, Some(applied_info(2))), (A2, Some(applied_info(1)))]), None, true);
    assert_eq!((r.end, r.signs), (End::Refused(Refusal::NodeNewer(vec![dev(A)[16..].to_string()])), 0));
    // reachable and at v: vouched
    let p = rekey::precheck(&rec, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &reads(&[(A, Some(applied_info(1)))])).unwrap();
    assert!(!p.unverified);
    // none reachable / a node not applied / no own node left: may start, the dialog says it could not be checked
    for r in [reads(&[(A, None), (A2, None)]), reads(&[(A, Some(m(vec![(11, V::Bool(false))])))]), vec![]] {
        let p = rekey::precheck(&rec, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &r).unwrap();
        assert!(p.unverified);
    }
    // the second removal: the own node still at v1 while the record is v2 -> may start (k9 ≤ v and in key 13)
    let v2 = removed(&rec, Target::Person(pk(P)));
    let mut v2b = v2.clone();
    v2b.list.as_mut().unwrap().push(entry(D, MemberState::Approved, Some(2)));
    let p = rekey::precheck(&v2b, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(Q)), &reads(&[(A, Some(applied_info(1)))])).unwrap();
    assert!(!p.unverified);
    // T38: the target lying about its key 9 does not block (the target is never checked)
    let p = rekey::precheck(&rec, &pk(ADMIN), &pk(OWNER), &Target::Node(dac(A2.dac)), &reads(&[(A2, Some(applied_info(9))), (A, Some(applied_info(1)))])).unwrap();
    assert_eq!(p.excluded.len(), 1);
    // T33: an info with a bad key 4 does not block the start (key 4 is checked only before each send)
    let mut bad = applied_info(1);
    if let V::Map(e) = &mut bad {
        e[0].1 = V::Text("1.5.14-wsl.24".into());
    }
    assert!(rekey::precheck(&rec, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &reads(&[(A, Some(bad))])).is_ok());
}

#[test]
fn t26_the_last_own_node_can_be_excluded_and_the_record_still_works() {
    let solo = record(vec![entry(A, MemberState::Applied, None), entry(B, MemberState::Approved, None)]);
    let p = rekey::precheck(&solo, &pk(ADMIN), &pk(OWNER), &Target::Node(dac(A.dac)), &[]).unwrap();
    assert!(p.unverified, "no own node left to vouch");
    let v2 = removed(&solo, Target::Node(dac(A.dac)));
    // members v2 = [B]: key 8's first entry is now another person's node
    let mut v3in = v2.clone();
    v3in.list = Some(vec![entry(B, MemberState::Approved, Some(2))]);
    let v3 = removed(&v3in, Target::Person(pk(P)));
    // key 8 is empty now: confirm / forget / the next removal never ask for the creator
    let mp = netrec::sign1_payload(&v3.base.members).unwrap();
    assert_eq!(mp.get(4), Some(&V::Array(vec![])));
    let mut c = v3.clone();
    assert_eq!(netrec::confirm(&mut c, &applied_info(3)), Ok(netrec::Confirm::Already { save_pending: false }));
    let mut j = v3.clone();
    j.list = Some(vec![entry(A2, MemberState::Joining, None)]);
    assert_eq!(netrec::forget_joining(&mut j, &dac(A2.dac)).map(|x| x.dac_pub_hash), Ok(dac(A2.dac)));
    assert!(v3.creator().is_err(), "negative control: the creator of an empty key 8 is an error");
    let mut v3j = v3.clone();
    v3j.list = Some(vec![entry(A2, MemberState::Applied, None)]);
    removed(&v3j, Target::Node(dac(A2.dac)));
}

#[test]
fn t38_confirm_on_an_applied_record_never_touches_key_11() {
    // the creator (A) excluded: key 8's first entry is B (another person's approved entry)
    let v2 = removed(&record(vec![entry(A, MemberState::Applied, None), entry(B, MemberState::Approved, None), entry(A2, MemberState::Joining, None)]), Target::Node(dac(A2.dac)));
    let mut v2b = v2.clone();
    let v2c = removed(&v2b, Target::Node(dac(A.dac)));
    v2b = v2c.clone();
    let before = v2b.list.clone();
    assert_eq!(netrec::confirm(&mut v2b, &applied_info(3)), Ok(netrec::Confirm::Already { save_pending: false }));
    assert_eq!(v2b.list, before, "B stays approved");
    // both checks first as ever: another network -> NoChange, another version -> OtherVersion (never Already)
    let other = m(vec![(9, V::Uint(3)), (10, V::Bytes(vec![0x99; 16])), (11, V::Bool(false))]);
    assert_eq!(netrec::confirm(&mut v2b, &other), Ok(netrec::Confirm::NoChange(batman_proto::flow::JoinState::OtherNetwork)));
    assert_eq!(netrec::confirm(&mut v2b, &applied_info(1)), Ok(netrec::Confirm::OtherVersion));
    // the pending path is unchanged: the creator's joining entry becomes applied
    let mut pend = record(vec![entry(A, MemberState::Joining, None)]);
    pend.state = "pending".into();
    assert_eq!(netrec::confirm(&mut pend, &applied_info(1)), Ok(netrec::Confirm::Upgraded { save_pending: false }));
    assert_eq!(pend.list.unwrap()[0].state, MemberState::Applied);
}

#[test]
fn t39_forget_only_joining_and_the_creator_only_while_pending() {
    let mut rec = record(vec![entry(A, MemberState::Joining, None), entry(B, MemberState::Approved, None)]);
    assert!(netrec::forget_joining(&mut rec.clone(), &dac(B.dac)).is_err(), "another person's approved entry: remove the person");
    assert_eq!(netrec::forget_joining(&mut rec, &dac(A.dac)).map(|m| m.dac_pub_hash), Ok(dac(A.dac)), "applied record: the creator's joining entry may go");
    let mut p = record(vec![entry(A, MemberState::Joining, None)]);
    p.state = "pending".into();
    assert!(netrec::forget_joining(&mut p, &dac(A.dac)).is_err(), "pending: the creator never");
}

// ---- T40: the recipient contract -----------------------------------------------------------------------------------

#[test]
fn t40_updates_come_from_the_current_key_11_only() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    // Q removed: an update for Q is refused before any signature (the screen may still show Q)
    let (_, a) = UpdateBundle::start(&netrec::encode(&v2), &pk(ADMIN), &pk(OWNER), &pk(Q));
    assert_eq!(a, BundleAction::Done(BundleEnd::Refused(BundleRefusal::NotRecipient)));
    let (_, a) = UpdateBundle::start(&netrec::encode(&v2), &pk(ADMIN), &pk(OWNER), &pk(OWNER));
    assert_eq!(a, BundleAction::Done(BundleEnd::Refused(BundleRefusal::NotRecipient)));
    // two entries of P disagreeing on owner_enc_pub
    let mut bad = v2.clone();
    let mut b2 = entry(B2, MemberState::Approved, None);
    b2.owner_enc_pub = pk(0x40);
    bad.list.as_mut().unwrap().push(b2);
    let (_, a) = UpdateBundle::start(&netrec::encode(&bad), &pk(ADMIN), &pk(OWNER), &pk(P));
    assert_eq!(a, BundleAction::Done(BundleEnd::Refused(BundleRefusal::Inconsistent)));
    // already current: nothing to hand over
    let mut cur = v2.clone();
    cur.list.as_mut().unwrap().iter_mut().for_each(|m| m.known = Some(2));
    let (_, a) = UpdateBundle::start(&netrec::encode(&cur), &pk(ADMIN), &pk(OWNER), &pk(P));
    assert_eq!(a, BundleAction::Done(BundleEnd::Refused(BundleRefusal::Current)));
    // the update for P carries secrets for P's nodes only and member_secrets for P's owner_enc_pub
    let hex = bundle(&v2, P).unwrap();
    let v = cbor::decode(&batman_proto::invite::qr_object(&hex, 4).unwrap()).unwrap();
    let V::Array(se) = v.get(3).unwrap() else { panic!() };
    assert_eq!(se.len(), 1);
    assert_eq!(netrec::sign1_payload(&cbor::encode(&se[0])).unwrap().get(3).and_then(V::as_bytes), Some(&dac(B.dac)[..]));
    let ms = netrec::sign1_payload(&cbor::encode(v.get(4).unwrap())).unwrap();
    assert_eq!(ms.get(3).and_then(V::as_bytes), Some(&<[u8; 32]>::from(Sha256::digest(pk(P_ENC)))[..]));
}

// ---- the member's import (T6, T8, T8b, T11, T12, T20, T29, T37) ------------------------------------------------------

#[test]
fn t6_two_updates_for_one_person_hold_the_same_keys() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let (h1, h2) = (bundle(&v2, P).unwrap(), bundle(&v2, P).unwrap());
    assert_ne!(h1, h2, "fresh ephemeral keys");
    let s = |hex: &str| {
        let v = cbor::decode(&batman_proto::invite::qr_object(hex, 4).unwrap()).unwrap();
        let V::Array(se) = v.get(3).unwrap() else { panic!() };
        open_secrets(&cbor::encode(&se[0]), B)
    };
    assert_eq!(s(&h1), s(&h2));
    assert_eq!(s(&h1), (v2.base.sae.clone(), v2.base.net_root.to_vec()));
    let (i1, x) = import(&p_mnet(B), &h1, &[B]).unwrap();
    assert_eq!(i1, Imp::Advanced(2));
    assert_eq!((x.version, x.net_root), (2, v2.base.net_root));
    assert_eq!(import(&x, &h2, &[B]).unwrap().0, Imp::Already);
}

#[test]
fn t8_a_member_two_versions_behind_gets_both_and_key_10_never_moves() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let _lost = bundle(&v2, P).unwrap(); // copied, never imported
    assert_eq!(v2.list.as_ref().unwrap().iter().find(|m| m.owner_pub == pk(P)).unwrap().known, None, "copying does not move key 10");
    let mut v2b = v2.clone();
    v2b.list.as_mut().unwrap().push(entry(D, MemberState::Approved, Some(2)));
    let v3 = removed(&v2b, Target::Person(pk(Q)));
    let hex = bundle(&v3, P).unwrap();
    let (i, x) = import(&p_mnet(B), &hex, &[B]).unwrap();
    assert_eq!(i, Imp::Advanced(3));
    assert_eq!(x.history().iter().map(|v| v.version).collect::<Vec<_>>(), vec![1, 2, 3]);
    assert_eq!(open_secrets(&x.secrets, B), (v3.base.sae.clone(), v3.base.net_root.to_vec()), "key 5 = the key 7 node's current secrets");
}

#[test]
fn t8b_seventeen_removals() {
    // a member who always imports gets the last 16 at most and keeps up; one who never did is too old
    let mut rec = record(vec![entry(A, MemberState::Applied, None), entry(B, MemberState::Approved, Some(1))]);
    let mut x = p_mnet(B);
    let mut never = p_mnet(B);
    never.invite_hash = [8; 32];
    for i in 0..17u8 {
        let n = N { dac: 0x80 + i, ecdh: 0x43, owner: 0x60 + i, enc: 0x34 };
        rec.list.as_mut().unwrap().push(entry(n, MemberState::Approved, None));
        rec = removed(&rec, Target::Person(pk(0x60 + i)));
        let hex = bundle(&rec, P).unwrap();
        let steps = match cbor::decode(&batman_proto::invite::qr_object(&hex, 4).unwrap()).unwrap().get(2) {
            Some(V::Array(a)) => a.len(),
            _ => panic!(),
        };
        assert!(steps <= 16, "{steps}");
        x = import(&x, &hex, &[B]).unwrap().1;
        assert_eq!(x.version, rec.netcfg().unwrap().version);
    }
    let hex = bundle(&rec, P).unwrap();
    assert_eq!(import(&never, &hex, &[B]).map(|r| r.0), Err(mupdate::Refusal::TooOld));
    // key 13 keeps the last 32 only (here 18: all)
    assert_eq!(rec.versions.as_ref().unwrap().len(), 18);
}

#[test]
fn t11_the_removed_person_gets_nothing_from_another_update() {
    // Q removed; P's update pasted on Q's phone: no secrets for Q's nodes / not for Q's phone
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let q = p_mnet(D);
    assert_eq!(import_as(&q, &hex, &[D], Q_ENC).map(|r| r.0), Err(mupdate::Refusal::NotForMe));
    // even holding B's DAC hash (a lie about the own nodes): member_secrets are for P's phone only
    assert_eq!(import_as(&q, &hex, &[B], Q_ENC).map(|r| r.0), Err(mupdate::Refusal::MissingOwn(dev(D)[16..].to_string())));
    let mut q2 = q.clone();
    q2.me = None;
    assert_eq!(import_as(&q2, &hex, &[B], Q_ENC).map(|r| r.0), Err(mupdate::Refusal::NotForThisPhone));
    // and the node: secrets for B do not decrypt at D (the fake node refuses, see t5)
}

fn edit(hex: &str, f: impl FnOnce(&mut Vec<(V, V)>)) -> String {
    let mut v = cbor::decode(&batman_proto::invite::qr_object(hex, 4).unwrap()).unwrap();
    let V::Map(e) = &mut v else { panic!() };
    f(e);
    batman_proto::invite::qr_hex(4, &cbor::encode(&v))
}
fn set(e: &mut [(V, V)], k: u64, x: V) {
    for (kk, vv) in e.iter_mut() {
        if *kk == V::Uint(k) {
            *vv = x;
            return;
        }
    }
    panic!("no key {k}");
}

#[test]
fn t12_tampered_unsigned_old_and_forged_updates_are_refused_and_nothing_changes() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let x = p_mnet(B);
    // secrets signed by another key
    let s = netrec::sign1_payload(&{
        let v = cbor::decode(&batman_proto::invite::qr_object(&hex, 4).unwrap()).unwrap();
        let V::Array(se) = v.get(3).unwrap().clone() else { panic!() };
        cbor::encode(&se[0])
    })
    .unwrap();
    let forged = sign1(0x67, cose::CT_SECRETS, &cbor::encode(&s));
    let h = edit(&hex, |e| set(e, 3, V::Array(vec![cbor::decode(&forged).unwrap()])));
    assert_eq!(import(&x, &h, &[B]).map(|r| r.0), Err(mupdate::Refusal::Invalid("signature")));
    // a chain step signed by another key (a forged v2)
    let p = netrec::sign1_payload(&v2.base.netcfg).unwrap();
    let fake_cfg = sign1(0x67, cose::CT_NETCFG, &cbor::encode(&p));
    let h = edit(&hex, |e| {
        let V::Array(st) = &mut e.iter_mut().find(|(k, _)| *k == V::Uint(2)).unwrap().1 else { panic!() };
        let last = st.last_mut().unwrap();
        let V::Map(se) = last else { panic!() };
        set(se, 1, cbor::decode(&fake_cfg).unwrap());
    });
    assert_eq!(import(&x, &h, &[B]).map(|r| r.0), Err(mupdate::Refusal::Invalid("signature")));
    // unknown key / too large / another kind
    let h = edit(&hex, |e| e.push((V::Uint(9), V::Uint(1))));
    assert_eq!(import(&x, &h, &[B]).map(|r| r.0), Err(mupdate::Refusal::Format("update keys")));
    let big = batman_proto::invite::qr_hex(4, &vec![0u8; rekey::MAX_BUNDLE + 1]);
    assert_eq!(import(&x, &big, &[B]).map(|r| r.0), Err(mupdate::Refusal::Format("too large")));
    assert!(import(&x, &batman_proto::invite::qr_hex(3, b"x"), &[B]).is_err());
    // an older update than the phone holds
    let (_, x2) = import(&x, &hex, &[B]).unwrap();
    let mut v2b = v2.clone();
    v2b.list.as_mut().unwrap().push(entry(D, MemberState::Approved, Some(2)));
    let v3 = removed(&v2b, Target::Person(pk(Q)));
    let (_, x3) = import(&x2, &bundle(&v3, P).unwrap(), &[B]).unwrap();
    assert_eq!(import(&x3, &hex, &[B]).map(|r| r.0), Err(mupdate::Refusal::Older));
    // a same-numbered other v2 (a fork: other members): refused
    let mut t2 = team();
    t2.list.as_mut().unwrap().push(entry(N { dac: 0x5b, ecdh: 0x48, owner: 0x35, enc: 0x36 }, MemberState::Approved, None));
    let other = removed(&t2, Target::Person(pk(Q)));
    assert_eq!(import(&x2, &bundle(&other, P).unwrap(), &[B]).map(|r| r.0), Err(mupdate::Refusal::Fork));
    // the stale generation between the two parts
    let plain = x.encode();
    let Prepared::Advance { eph_pub, .. } = mupdate::prepare(&hex, Some(&plain), 3, &own(&[B]), &pk(P_ENC)).unwrap() else { panic!() };
    let z = ecdh_z(P_ENC, &eph_pub);
    assert_eq!(mupdate::import(&hex, Some(&plain), 4, 3, &own(&[B]), &pk(P_ENC), Some(&z)).map(|_| ()), Err(mupdate::Refusal::Stale));
    // no mnet: import the approval first
    assert_eq!(mupdate::prepare(&hex, None, 0, &own(&[B]), &pk(P_ENC)), Err(mupdate::Refusal::NoNetwork));
}

#[test]
fn t12_an_own_node_removed_in_that_version_is_refused() {
    // rule 6 (only a crafted update can get here: the admin never lists a removed node): v2's members re-signed with
    // B in removed
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let mut mp = netrec::sign1_payload(&v2.base.members).unwrap();
    if let V::Map(e) = &mut mp {
        set(e, 5, V::Array(vec![V::Bytes(dac(D.dac).to_vec()), V::Bytes(dac(B.dac).to_vec())]));
    }
    let mem = sign1(ADMIN, cose::CT_MEMBERS, &cbor::encode(&mp));
    let h = edit(&hex, |e| {
        let V::Array(st) = &mut e.iter_mut().find(|(k, _)| *k == V::Uint(2)).unwrap().1 else { panic!() };
        let V::Map(se) = st.last_mut().unwrap() else { panic!() };
        set(se, 2, cbor::decode(&mem).unwrap());
    });
    assert_eq!(import(&p_mnet(B), &h, &[B]).map(|r| r.0), Err(mupdate::Refusal::Removed(dev(B)[16..].to_string())));
    // negative control: the update as made imports
    assert!(import(&p_mnet(B), &hex, &[B]).is_ok());
}

#[test]
fn t20_two_removals_in_a_row() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let mut v2b = v2.clone();
    v2b.list.as_mut().unwrap().push(entry(D, MemberState::Approved, Some(2)));
    let v3 = removed(&v2b, Target::Person(pk(Q)));
    let hex = bundle(&v3, P).unwrap();
    let steps = match cbor::decode(&batman_proto::invite::qr_object(&hex, 4).unwrap()).unwrap().get(2) {
        Some(V::Array(a)) => a.len(),
        _ => panic!(),
    };
    assert_eq!(steps, 3, "v1 (P's known 0 -> start 1), v2, v3");
    assert_eq!(import(&p_mnet(B), &hex, &[B]).unwrap().1.version, 3);
}

#[test]
fn t29_t37_one_person_two_nodes() {
    // P has B (key 7) and later B2 approved at v2 (+1 path: key 10 cleared); the update at v3 carries both
    let mut rec = team();
    rec.list.as_mut().unwrap().push(entry(B2, MemberState::Approved, None));
    let v2 = removed(&rec, Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let (_, x) = import(&p_mnet(B), &hex, &[B, B2]).unwrap();
    assert!(x.secrets_for(&dac(B.dac)).is_some() && x.secrets_for(&dac(B2.dac)).is_some(), "key 5 for B, key 10 for B2");
    assert_eq!(open_secrets(&x.secrets_for(&dac(B2.dac)).unwrap(), B2).0, v2.base.sae);
    // T37: an update that only has B's secrets on a phone already at that version and lacking B2's: Already for B;
    // with B2's secrets missing in key 10 the same version adds them (rules 3-6 run)
    let mut x_no_b2 = x.clone();
    x_no_b2.node_secrets.retain(|n| n.dac_hash != dac(B2.dac));
    let (i, y) = import(&x_no_b2, &hex, &[B, B2]).unwrap();
    assert_eq!(i, Imp::Added);
    assert!(y.secrets_for(&dac(B2.dac)).is_some());
    // key 10 of another version counts as none
    let mut stale = x.clone();
    stale.version = 3;
    assert!(stale.secrets_for(&dac(B2.dac)).is_none());
}

// ---- 「把新密碼送給節點」 against the fake node (T5, T9, T19, T27, T30) --------------------------------------------

#[test]
fn t5_the_admin_sends_the_chain_and_the_node_takes_it() {
    let rec = team();
    let v2 = removed(&rec, Target::Person(pk(P)));
    let (conn, mut node) = pair(A);
    let s = send(&mut node, conn, netrec::encode(&v2), false, Some(verified(A)));
    assert_eq!((s.end, s.signs), (updflow::End::Updated, 1));
    assert_eq!(node.version, 2);
    assert_eq!(node.keys, (v2.base.sae.clone(), v2.base.net_root.to_vec()), "the node runs with the new SAE / net_root");
    assert_eq!(node.got, vec!["info", "network/update", "info"]);
    // again: already current, nothing sent
    let (conn, mut n2) = pair(A);
    n2.version = 2;
    let s = send(&mut n2, conn, netrec::encode(&v2), false, Some(verified(A)));
    assert_eq!((s.end, n2.got.clone()), (updflow::End::AlreadyCurrent, vec!["info".to_string(), "status".to_string()]), "#255: the admin's connection reads status; a node without last_op is as before");
}

#[test]
fn t5_every_branch() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    let plain = netrec::encode(&v2);
    let run = |f: &dyn Fn(&mut Node)| {
        let (conn, mut node) = pair(A);
        f(&mut node);
        let s = send(&mut node, conn, plain.clone(), false, Some(verified(A)));
        (s.end, node.got.iter().filter(|v| *v == "network/update").count(), s.waits)
    };
    use updflow::End as E;
    assert_eq!(run(&|n| n.in_net = false), (E::NotApplied { rejoin: true }, 0, 0));
    assert_eq!(run(&|n| n.unfinished = true), (E::Unfinished, 0, 0));
    assert_eq!(run(&|n| {
        n.in_net = false;
        n.unfinished = true;
    }), (E::InProgress, 0, 0));
    assert_eq!(run(&|n| n.info_q.push_back(Some(Ans::Info(m(vec![(9, V::Uint(1)), (10, V::Bytes(vec![0x99; 16])), (11, V::Bool(false))]))))), (E::OtherNetwork, 0, 0));
    // Unknown (E_RATE) twice, then readable: 2 waits of 2 s, then sent
    assert_eq!(run(&|n| {
        n.info_q.push_back(Some(Ans::Err(12, m(vec![]))));
        n.info_q.push_back(Some(Ans::Info(m(vec![]))));
    }), (E::Updated, 1, 2));
    assert_eq!(run(&|n| (0..3).for_each(|_| n.info_q.push_back(Some(Ans::Err(12, m(vec![])))))), (E::Unknown, 0, 2));
    // key 4: old / unparsable / overflowing / absent -> needs software, nothing sent
    for k4 in ["1.5.14-wsl.24+x", "1.5.14+x", "1.5.14-wsl.1234567890", ""] {
        assert_eq!(run(&|n| n.k4 = k4.into()), (E::NeedsSoftware, 0, 0), "{k4}");
    }
    assert_eq!(run(&|n| n.version = 3), (E::NodeNewer, 0, 0));
    // the node answers the update with E_REJECTED{2: 14} and stays at v1: an app bug
    assert_eq!(run(&|n| n.update_q.push_back(Ans::Err(11, m(vec![(2, V::Uint(14))])))), (E::AppBug, 1, 0));
    assert_eq!(run(&|n| n.update_q.push_back(Ans::Err(7, m(vec![])))), (E::Busy, 1, 0)); // #255: busy has its own line
    // the answer is lost but the node applied (info after: v2) -> changed; key 11 true after -> applying
    assert_eq!(run(&|n| {
        n.update_q.push_back(Ans::Err(11, m(vec![])));
        n.info_q.push_back(None);
        n.info_q.push_back(Some(Ans::Info(applied_info(2))));
    }), (E::Updated, 1, 0));
    assert_eq!(run(&|n| {
        n.update_q.push_back(Ans::Err(11, m(vec![])));
        n.info_q.push_back(None);
        n.info_q.push_back(Some(Ans::Info(m(vec![(4, V::Text("1.5.14-wsl.25".into())), (9, V::Uint(1)), (10, V::Bytes(NET_ID.to_vec())), (11, V::Bool(true))]))));
    }), (E::Applying, 1, 0));
    assert!(updflow::version_ok(Some("1.5.14-wsl.25+fbc01ae.fw02f0913")));
    assert!(updflow::version_ok(Some("1.6.0-wsl.100")));
    assert!(!updflow::version_ok(None));
}

// #255 (found on the bench 2026-12-12: both nodes on 2.0.2-wsl.15 / wsl.19 were refused with 「這台要先更新軟體」): the
// build counter starts again when the base version moves on (254-app-remove-member.md §3.6 assumed it does not), so
// the rule is over the base version first. The F10 fix is in 1.5.14-wsl.25 and in every later base version.
#[test]
fn the_version_rule_reads_the_base_version_before_the_build_counter() {
    for ok in ["2.0.2-wsl.15+73ca7ed.fw5ef1a61.bench", "2.0.2-wsl.1", "1.6.0-wsl.3", "1.5.15-wsl.1", "1.5.14-wsl.25", "10.0.0-wsl.1"] {
        assert!(updflow::version_ok(Some(ok)), "{ok} has the fix");
    }
    for no in [
        "1.5.14-wsl.24", "1.5.13-wsl.99", "1.4.0-wsl.100", "0.9.9-wsl.30", // before the fix
        "2.0.2", "2.0.2-rel.1", "wsl.30", "-wsl.30", "2.0-wsl.30", "2.0.2.1-wsl.30", "v2.0.2-wsl.30", "2.x.2-wsl.30", "",
        "2.0.2-wsl.", "2.0.2-wsl.x", "2.0.2-wsl.1234567890", "1234567890.0.0-wsl.30", // not readable: fail-closed
    ] {
        assert!(!updflow::version_ok(Some(no)), "{no:?} must not pass");
    }
}

#[test]
fn t9_too_far_behind_is_never_sent() {
    // 16 members with 32-byte names over 17 versions: more than 8 chunks (NU §3: 14 steps of 16 members = 8 chunks)
    let long = |n: N| Member { name: format!("{:0>32}", n.dac), ..entry(n, MemberState::Approved, Some(1)) };
    let mut rec = record(vec![Member { name: "a".repeat(32), ..entry(A, MemberState::Applied, None) }]);
    for i in 0..15u8 {
        rec.list.as_mut().unwrap().push(long(N { dac: 0xa0 + i, ecdh: 0x44, owner: 0x40 + i, enc: 0x34 }));
    }
    for i in 0..17u8 {
        rec.list.as_mut().unwrap().push(long(N { dac: 0xc0 + i, ecdh: 0x44, owner: 0x90 + i, enc: 0x34 }));
        rec = removed(&rec, Target::Person(pk(0x90 + i)));
    }
    assert_eq!(rec.netcfg().unwrap().version, 18);
    let (conn, mut node) = pair(A);
    let s = send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A)));
    assert_eq!((s.end, node.got.clone()), (updflow::End::TooFar { rejoin: true }, vec!["info".to_string()]));
    // older than the kept versions
    let mut cut = rec.clone();
    cut.versions.as_mut().unwrap().remove(0);
    let (conn, mut node) = pair(A);
    let s = send(&mut node, conn, netrec::encode(&cut), false, Some(verified(A)));
    assert_eq!(s.end, updflow::End::TooFar { rejoin: true });
    // a node 6 versions behind gets the chain in several chunks and takes it
    let (conn, mut node) = pair(A);
    node.version = 12;
    node.cfg_hash = cose::object_hash(&rec.versions.as_ref().unwrap()[11].netcfg).unwrap();
    let body = updflow::body(&rec.versions.as_ref().unwrap()[12..], &[0xa0]).map(|b| cbor::encode(&b).len());
    assert!(body.unwrap() > 8192, "chunked");
    let s = send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A)));
    assert_eq!(s.end, updflow::End::Updated);
    assert_eq!(node.version, 18);
}

#[test]
fn t27_the_target_rule() {
    // rule 1: the excluded own node is not in key 11 -> nothing sent, nothing signed
    let rec = record(vec![entry(A, MemberState::Applied, None), entry(A2, MemberState::Applied, None)]);
    let v2 = removed(&rec, Target::Node(dac(A2.dac)));
    let (conn, mut node) = pair(A2);
    let s = send(&mut node, conn, netrec::encode(&v2), false, Some(verified(A2)));
    assert_eq!((s.end, s.signs, node.got.len()), (updflow::End::NotListed, 0, 0));
    // negative control: the record before the exclusion (A2 listed) sends
    let (conn, mut node) = pair(A2);
    node.version = 0;
    node.in_net = true;
    let s = send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A2)));
    assert_ne!(s.end, updflow::End::NotListed);
    // rule 3: a member phone without B2's current secrets
    let mut x = p_mnet(B);
    x.version = 2;
    let (conn, mut node) = pair(B2);
    let s = send(&mut node, conn, x.encode(), true, Some(verified(B2)));
    assert_eq!((s.end, node.got.len()), (updflow::End::NoSecrets, 0));
    // not verified at login
    let (conn, mut node) = pair(A);
    assert_eq!(send(&mut node, conn, netrec::encode(&v2), false, None).end, updflow::End::NotVerified);
}

// #255 T-M8 (255-member-switch-design-v3.md §4b): a one-phase node changes at the update and gets no switch — but the
// member's phone still asks for its stored switch first (before the update it cannot tell which kind the node is).
#[test]
fn t30_m8_the_member_and_a_one_phase_node() {
    let (v2, _, x) = mteam();
    let mut lost = x.clone();
    lost.switch = None;
    for n in [B, B2] {
        let (conn, mut node) = pair(n);
        let s = msend(&mut node, conn, &x);
        assert_eq!((s.end, s.signs), (updflow::End::Updated, 0), "member: nothing signed");
        assert_eq!(node.got, vec!["info", "network/update", "info"], "no switch to a one-phase node");
        assert_eq!(node.keys, (v2.base.sae.clone(), v2.base.net_root.to_vec()));
        // no switch for this version in mnet: nothing is sent, the node keeps its key
        let (conn, mut node) = pair(n);
        let s = msend(&mut node, conn, &lost);
        assert_eq!(s.end, updflow::End::NoSwitch { rejoin: n.dac == B.dac });
        assert_eq!(node.got, vec!["info"], "nothing state-changing is sent");
        assert_eq!(node.keys, (SAE1.to_string(), ROOT1.to_vec()), "the node keeps its key");
        // already at the phone's version: the owner session reads status; a one-phase node has no key 10
        let (conn, mut cur) = pair(n);
        cur.version = 2;
        assert_eq!(msend(&mut cur, conn, &x).end, updflow::End::AlreadyCurrent);
        assert_eq!(cur.got, vec!["info", "status"]);
    }
    // the member's non-key-7 node out of the network: the admin re-invites it
    let (conn, mut node) = pair(B2);
    node.in_net = false;
    assert_eq!(send(&mut node, conn, x.encode(), true, Some(verified(B2))).end, updflow::End::NotApplied { rejoin: false });
    // T29 negative control: the old secrets (v1) for B sent with the v2 chain -> the node refuses them
    let mut old = x.clone();
    old.secrets = node_secrets(1, SAE1, &ROOT1, B);
    old.node_secrets.clear();
    old.me = None;
    old.node_secrets.push(batman_proto::mrec::NodeSecrets { dac_hash: dac(B.dac), secrets: node_secrets(1, SAE1, &ROOT1, B) });
    let (conn, mut node) = pair(B);
    assert_eq!(send(&mut node, conn, old.encode(), true, Some(verified(B))).end, updflow::End::NoSecrets, "secrets of another version count as none");
}

// ---- T16 / T18 / T38: the other flows after a removal (T17b: tests/join2flow.rs rm_t17b_*; T17: tests/member.rs) ----------

#[test]
fn t16_invites_from_before_are_used() {
    let mut rec = team();
    rec.invites = Some(vec![InviteRec { hash: [1; 32], kind: 1, used: false }, InviteRec { hash: [2; 32], kind: 1, used: true }]);
    let after = removed(&rec, Target::Person(pk(Q)));
    assert!(after.invites.unwrap().iter().all(|i| i.used));
}

#[test]
fn t18_other_writers_keep_key_13_and_key_10() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let mut a = v2.clone();
    a.list.as_mut().unwrap()[1].known = Some(2);
    let back = netrec::decode(&netrec::encode(&a)).unwrap();
    assert!(back == a, "key 13 and key 10 survive the codec");
    // an invite (decode -> change -> encode) keeps them
    let (mut f, act) = batman_proto::invite::InviteFlow::start(&netrec::encode(&a), 1, &pk(ADMIN));
    let batman_proto::invite::Action::SignAdmin { tbs } = act else { panic!("{act:?}") };
    let Some(batman_proto::invite::Action::Persist { plain, .. }) = f.signed(&der(ADMIN, &tbs)) else { panic!() };
    let r = netrec::decode(&plain).unwrap();
    assert_eq!((r.versions.clone(), r.list.unwrap()[1].known), (a.versions.clone(), Some(2)));
    // forget keeps them
    let mut j = a.clone();
    j.list.as_mut().unwrap().push(entry(A2, MemberState::Joining, None));
    netrec::forget_joining(&mut j, &dac(A2.dac)).unwrap();
    let r = netrec::decode(&netrec::encode(&j)).unwrap();
    assert_eq!((r.versions, r.list.unwrap()[1].known), (a.versions, Some(2)));
    // key 10 is not written into a member's mnet key 7
    let mut x = p_mnet(B);
    x.me.as_mut().unwrap().known = Some(5);
    assert_eq!(MNet::decode(&x.encode()).unwrap().me.unwrap().known, None);
}

#[test]
fn t24_no_secret_in_any_debug_text() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    let root = hex::encode(v2.base.net_root);
    let (_, a) = Rekey::start(&netrec::encode(&team()), 1, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &[]);
    let p = Action::Persist { rel: "net/x".into(), plain: netrec::encode(&v2), expected_gen: 1 };
    let i = batman_proto::invite::Action::Persist { rel: "net/x".into(), plain: netrec::encode(&v2), expected_gen: 1 };
    for t in [format!("{a:?}"), format!("{p:?}"), format!("{i:?}"), format!("{:?}", v2.base)] {
        assert!(!t.contains(&root) && !t.contains(&v2.base.sae), "{t}");
        let bytes = format!("{:?}", v2.base.net_root);
        assert!(!t.contains(&bytes[1..40]), "{t}");
    }
}

/// the last step's netcfg (1) or members (2) replaced by `by`'s signature over the edited payload
fn edit_step(hex: &str, k: u64, by: u8, ct: &str, f: impl FnOnce(&mut Vec<(V, V)>)) -> String {
    let v = cbor::decode(&batman_proto::invite::qr_object(hex, 4).unwrap()).unwrap();
    let V::Array(st) = v.get(2).unwrap() else { panic!() };
    let mut p = netrec::sign1_payload(&cbor::encode(st.last().unwrap().get(k).unwrap())).unwrap();
    let V::Map(e) = &mut p else { panic!() };
    f(e);
    let obj = sign1(by, ct, &cbor::encode(&p));
    edit(hex, |e| {
        let V::Array(st) = &mut e.iter_mut().find(|(kk, _)| *kk == V::Uint(2)).unwrap().1 else { panic!() };
        let V::Map(se) = st.last_mut().unwrap() else { panic!() };
        set(se, k, cbor::decode(&obj).unwrap());
    })
}

/// mutation negative controls R03-R06, R08 (each check of §3.4 rules 2 / 3 on its own; nothing written)
#[test]
fn t12_every_chain_check_on_its_own() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let x = p_mnet(B);
    let r = |h: &str| import(&x, h, &[B]).map(|r| r.0);
    assert!(r(&hex).is_ok(), "the update as made imports");
    // R03: a v2 that names its own signer as admin and is signed by it (not by v1 admins)
    let h = edit_step(&hex, 1, 0x67, cose::CT_NETCFG, |e| set(e, 8, V::Array(vec![V::Bytes(pk(0x67).to_vec())])));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("signature")));
    // R04: prev_hash not v1's
    let h = edit_step(&hex, 1, ADMIN, cose::CT_NETCFG, |e| set(e, 3, V::Bytes(vec![9; 32])));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("not the next version")));
    // R05: the country changed in the chain
    let h = edit_step(&hex, 1, ADMIN, cose::CT_NETCFG, |e| set(e, 5, V::Text("US".into())));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("country changed")));
    // R06: members not chained to v1's
    let h = edit_step(&hex, 2, ADMIN, cose::CT_MEMBERS, |e| set(e, 3, V::Bytes(vec![9; 32])));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("members prev_hash")));
    // R08: the node's secrets of v1 (signed by the admin) in a v2 update
    let old = node_secrets(1, SAE1, &ROOT1, B);
    let h = edit(&hex, |e| set(e, 3, V::Array(vec![cbor::decode(&old).unwrap()])));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("secrets net_id / version")));
}

/// code review r1 F2 / B MAJOR-2: the remaining chain / secrets checks, each on its own
#[test]
fn t12_more_checks_on_their_own() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let x = p_mnet(B);
    let r = |h: &str| import(&x, h, &[B]).map(|r| r.0);
    // members of v2 signed by another key
    let h = edit_step(&hex, 2, 0x67, cose::CT_MEMBERS, |_| {});
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("signature")));
    // members naming another version
    let h = edit_step(&hex, 2, ADMIN, cose::CT_MEMBERS, |e| set(e, 2, V::Uint(3)));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("members net_id / version")));
    // a netcfg of another net_id (signed by the admin, chained)
    let h = edit_step(&hex, 1, ADMIN, cose::CT_NETCFG, |e| set(e, 1, V::Bytes(vec![0x99; 16])));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("not the next version")));
    // member_secrets signed by another key (ECDH-ES does not name the sender: only the signature does)
    let ms = {
        let v = cbor::decode(&batman_proto::invite::qr_object(&hex, 4).unwrap()).unwrap();
        netrec::sign1_payload(&cbor::encode(v.get(4).unwrap())).unwrap()
    };
    let forged = sign1(0x67, cose::CT_MSECRETS, &cbor::encode(&ms));
    let h = edit(&hex, |e| set(e, 4, cbor::decode(&forged).unwrap()));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("signature")));
    // member_secrets of v1
    let mut ms1 = ms.clone();
    if let V::Map(e) = &mut ms1 {
        set(e, 2, V::Uint(1));
    }
    let old = sign1(ADMIN, cose::CT_MSECRETS, &cbor::encode(&ms1));
    let h = edit(&hex, |e| set(e, 4, cbor::decode(&old).unwrap()));
    assert_eq!(r(&h), Err(mupdate::Refusal::Invalid("secrets net_id / version")));
    // an UNSIGNED edit of a version the phone holds is invalid, not "another history" (B-m3)
    let (_, x2) = import(&x, &hex, &[B]).unwrap();
    let h = edit_step(&hex, 1, 0x67, cose::CT_NETCFG, |e| set(e, 4, V::Text("x".into())));
    assert_eq!(import(&x2, &h, &[B]).map(|r| r.0), Err(mupdate::Refusal::Invalid("signature")));
    // the size limit on the pasted text, before any decoding (B-m4)
    let huge = "a".repeat(2 * (rekey::MAX_BUNDLE + 16) + 2);
    assert_eq!(mupdate::update_net_id(&huge), Err(mupdate::Refusal::Format("too large")));
}

/// T37 core (code review r1 F3): the same version, an update with only the second node secrets: rule 4 does not
/// ask for the key 7 node (it is not advancing)
#[test]
fn t37_the_same_version_does_not_need_the_key_7_node() {
    let mut rec = team();
    rec.list.as_mut().unwrap().push(entry(B2, MemberState::Approved, None));
    let v2 = removed(&rec, Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let (_, x) = import(&p_mnet(B), &hex, &[B, B2]).unwrap();
    let only_b2 = edit(&hex, |e| {
        let V::Array(se) = e.iter().find(|(k, _)| *k == V::Uint(3)).unwrap().1.clone() else { panic!() };
        let keep: Vec<V> = se.into_iter().filter(|s| netrec::sign1_payload(&cbor::encode(s)).unwrap().get(3).and_then(V::as_bytes) == Some(&dac(B2.dac)[..])).collect();
        set(e, 3, V::Array(keep));
    });
    let mut lacking = x.clone();
    lacking.node_secrets.clear();
    assert_eq!(import(&lacking, &only_b2, &[B, B2]).map(|r| r.0), Ok(Imp::Added));
    // advancing with only the B2 secrets: the key 7 node secrets are required
    assert_eq!(import(&p_mnet(B), &only_b2, &[B, B2]).map(|r| r.0), Err(mupdate::Refusal::MissingOwn(dev(B)[16..].to_string())));
}

/// code review r1 F4: an own node at a key 9 older than every kept version does not vouch (§2.4)
#[test]
fn t15_a_node_older_than_the_kept_versions_does_not_vouch() {
    let rec = record(vec![entry(A, MemberState::Applied, None), entry(B, MemberState::Approved, None), entry(D, MemberState::Approved, None)]);
    let v2 = removed(&rec, Target::Person(pk(Q)));
    let mut cut = v2.clone();
    cut.versions.as_mut().unwrap().remove(0); // keeps v2 only
    let p = rekey::precheck(&cut, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &reads(&[(A, Some(applied_info(1)))])).unwrap();
    assert!(p.unverified, "k9 = 1 is not kept: not vouched");
    let p = rekey::precheck(&v2, &pk(ADMIN), &pk(OWNER), &Target::Person(pk(P)), &reads(&[(A, Some(applied_info(1)))])).unwrap();
    assert!(!p.unverified, "negative control: kept -> vouched");
}

/// code review r1 F4 / B-m5: rule 1 needs this phone owner_pub and the ecdh_pub the login verified
#[test]
fn t27_rule1_owner_and_ecdh() {
    let mut other = entry(A, MemberState::Applied, None);
    other.owner_pub = pk(P);
    let rec = record(vec![other]);
    let (conn, mut node) = pair(A);
    assert_eq!(send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A))).end, updflow::End::NotListed);
    let mut wrong = entry(A, MemberState::Applied, None);
    wrong.ecdh_pub = pk(0x48);
    let rec = record(vec![wrong]);
    let (conn, mut node) = pair(A);
    let s = send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A)));
    assert_eq!((s.end, s.signs, node.got.len()), (updflow::End::NotListed, 0, 0));
}

/// v6.5 (code review r1 MAJOR): key 14 keeps who left; the real path approve -> remove -> come back
#[test]
fn t38_removed_before_on_the_real_path() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    let d = v2.departed.clone().unwrap();
    assert_eq!(d.iter().map(|x| (x.dac_hash, x.owner_pub, x.name.clone())).collect::<Vec<_>>(), vec![(dac(B.dac), pk(P), "n57".to_string())]);
    // the same person with a brand-new node: asked, named
    let p = batman_proto::approve::previous_of(&v2, &[0xee; 32], &pk(P)).unwrap().expect("asked");
    assert_eq!((p.node, p.owner_name.as_deref(), p.owner_pub), (false, Some("n57"), Some(pk(P))));
    // the removed node itself (under anyone): asked, the previous owner named
    let p = batman_proto::approve::previous_of(&v2, &dac(B.dac), &pk(0x70)).unwrap().expect("asked");
    assert_eq!((p.node, p.owner_name.as_deref()), (true, Some("n57")));
    // an own node excluded: its name too
    let mut r = team();
    r.list.as_mut().unwrap().push(entry(A2, MemberState::Applied, None));
    let v2b = removed(&r, Target::Node(dac(A2.dac)));
    assert_eq!(v2b.last_listed(|m| m.dac_pub_hash == dac(A2.dac)).unwrap().map(|m| m.name), Some("n56".into()));
    // removed twice: one entry per node, the newest
    let mut back = v2.clone();
    back.list.as_mut().unwrap().push(entry(B, MemberState::Approved, Some(2)));
    let v3 = removed(&back, Target::Person(pk(P)));
    assert_eq!(v3.departed.unwrap().len(), 1);
    // negative control: an older app wrote the record back without key 14 -> the members lists only
    let mut old = v2.clone();
    old.departed = None;
    assert_eq!(batman_proto::approve::previous_of(&old, &[0xee; 32], &pk(P)).unwrap(), None);
    // key 14 survives the codec
    assert_eq!(netrec::decode(&netrec::encode(&v2)).unwrap().departed, v2.departed);
}

/// T10 (code review r1 F5): an older app write drops keys 13 / 14 / 10; the record still opens and the next update
/// starts from what is left
#[test]
fn t10_after_a_downgrade_and_upgrade() {
    let v2 = removed(&team(), Target::Person(pk(Q)));
    let mut old = v2.clone();
    old.versions = None;
    old.departed = None;
    old.list.as_mut().unwrap().iter_mut().for_each(|m| m.known = None);
    let back = netrec::decode(&netrec::encode(&old)).unwrap();
    assert_eq!(back.history().unwrap().iter().map(|x| x.version).collect::<Vec<_>>(), vec![2]);
    let r = rekey::recipients(&back, &pk(OWNER)).unwrap();
    assert!(r[0].unknown_before, "the unknown-before line");
    let hex = bundle(&back, P).unwrap();
    // P still at v1: the update has only v2 and imports (exactly one behind)
    assert_eq!(import(&p_mnet(B), &hex, &[B]).map(|r| r.0), Ok(Imp::Advanced(2)));
}

/// T24 negative control: a derived Debug over the same bytes would show them
#[test]
fn t24_a_derived_debug_would_leak() {
    #[derive(Debug)]
    #[allow(dead_code)]
    struct Leaky {
        net_root: [u8; 32],
    }
    let t = format!("{:?}", Leaky { net_root: [0xab; 32] });
    assert!(t.contains("171, 171"), "{t}");
    assert!(!format!("{:?}", team().base).contains("119, 119"), "the redacted Debug of the record (net_root 0x77)");
}

/// key 14 keeps "removed before" after the members lists that said so are gone (key 13 pruned past 32 versions):
/// mutation R37
#[test]
fn t38_key_14_outlives_the_pruned_versions() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    let mut pruned = v2.clone();
    pruned.versions = None;
    pruned.base.members = members_v1(); // what is left lists nobody as removed
    assert!(pruned.removed_ever().unwrap().contains(&dac(B.dac)));
    pruned.departed = None;
    assert!(!pruned.removed_ever().unwrap().contains(&dac(B.dac)), "negative control: without key 14");
}

/// T18 (code review r2 A-m2): the other writers keep key 14
#[test]
fn t18_other_writers_keep_key_14() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    assert!(v2.departed.is_some());
    let (mut f, act) = batman_proto::invite::InviteFlow::start(&netrec::encode(&v2), 1, &pk(ADMIN));
    let batman_proto::invite::Action::SignAdmin { tbs } = act else { panic!("{act:?}") };
    let Some(batman_proto::invite::Action::Persist { plain, .. }) = f.signed(&der(ADMIN, &tbs)) else { panic!() };
    assert_eq!(netrec::decode(&plain).unwrap().departed, v2.departed, "invite");
    let mut j = v2.clone();
    j.list.as_mut().unwrap().push(entry(A2, MemberState::Joining, None));
    netrec::forget_joining(&mut j, &dac(A2.dac)).unwrap();
    assert_eq!(netrec::decode(&netrec::encode(&j)).unwrap().departed, v2.departed, "forget");
    let mut c = v2.clone();
    netrec::confirm(&mut c, &applied_info(2)).unwrap();
    assert_eq!(c.departed, v2.departed, "confirm");
}

/// code review r2 B-m1: the record's admins without this phone's key -> NotAdmin, nothing signed or sent
#[test]
fn t27_not_the_admin_sends_nothing() {
    let mut rec = record(vec![entry(A, MemberState::Applied, None)]);
    rec.base.netcfg = sign1(0x67, cose::CT_NETCFG, &cose::net_config_payload(&NET_ID, 1, None, "t", "TW", "bm-5a5a5a5a5a5a", 40, 4, &[pk(0x67)]));
    let (conn, mut node) = pair(A);
    let s = send(&mut node, conn, netrec::encode(&rec), false, Some(verified(A)));
    assert_eq!((s.end, s.signs, node.got.len()), (updflow::End::NotAdmin, 0, 0));
}

/// code review r2 B-m2: a malformed key 14 makes the whole record refuse to open (fail-closed: the confirmation can
/// never silently vanish); unknown keys inside an entry are ignored
#[test]
fn t38_a_malformed_key_14_is_fail_closed() {
    let v2 = removed(&team(), Target::Person(pk(P)));
    let plain = netrec::encode(&v2);
    let mut v = cbor::decode(&plain).unwrap();
    let V::Map(e) = &mut v else { panic!() };
    for bad in [V::Uint(1), V::Array(vec![m(vec![(1, V::Bytes(vec![1; 31])), (2, V::Bytes(pk(P).to_vec())), (3, V::Text("x".into()))])]), V::Array(vec![m(vec![(1, V::Bytes(dac(B.dac).to_vec())), (2, V::Bytes(pk(P).to_vec()))])])] {
        let mut e2 = e.clone();
        set(&mut e2, 14, bad);
        assert!(netrec::decode(&cbor::encode(&V::Map(e2))).is_err());
    }
    let mut e3 = e.clone();
    set(&mut e3, 14, V::Array(vec![m(vec![(1, V::Bytes(dac(B.dac).to_vec())), (2, V::Bytes(pk(P).to_vec())), (3, V::Text("n57".into())), (9, V::Uint(1))])]));
    assert_eq!(netrec::decode(&cbor::encode(&V::Map(e3))).unwrap().departed, v2.departed);
}

/// 254-app-team-status §4.2 (B-M2) with the N+1 behaviour (feature `team-write`, tests only): two kept entries share
/// a mesh address -> the removal's new list carries it for NEITHER, and the end names both (the hint line). Distinct
/// addresses are written. Negative control: dedup_for_signing not applied -> FAIL.
#[cfg(feature = "team-write")]
#[test]
fn t_a2_rekey_drops_a_duplicated_address_from_both() {
    let x = [0x02, 1, 2, 3, 4, 5];
    let with = |n: N, st: MemberState, a: [u8; 6]| Member { mesh_addr: Some(a), ..entry(n, st, None) };
    let rec = record(vec![with(A, MemberState::Applied, x), with(B, MemberState::Approved, x), entry(D, MemberState::Approved, None)]);
    let r = run_rekey(&rec, Target::Person(pk(Q)), &[], None, true);
    let End::Committed { dup, .. } = &r.end else { panic!("{:?}", r.end) };
    assert_eq!(dup, &vec![format!("n{:02x}", A.dac), format!("n{:02x}", B.dac)]);
    let p = netrec::sign1_payload(&r.rec.unwrap().base.members).unwrap();
    let V::Array(list) = p.get(4).unwrap() else { panic!() };
    assert!(list.iter().all(|m| m.get(7).is_none()), "a duplicated address was signed: {list:?}");
    let rec = record(vec![with(A, MemberState::Applied, x), with(B, MemberState::Approved, [0x02, 9, 9, 9, 9, 9]), entry(D, MemberState::Approved, None)]);
    let r = run_rekey(&rec, Target::Person(pk(Q)), &[], None, true);
    let End::Committed { dup, .. } = &r.end else { panic!("{:?}", r.end) };
    assert!(dup.is_empty());
    let p = netrec::sign1_payload(&r.rec.unwrap().base.members).unwrap();
    let V::Array(list) = p.get(4).unwrap() else { panic!() };
    assert_eq!(list.iter().filter(|m| m.get(7).is_some()).count(), 2, "distinct addresses are written (N+1)");
}


// ---- #255: the second phase, network/switch (docs/design/255-app-switch-design-v3.md §16) --------------------------

fn v2rec() -> NetRec {
    removed(&team(), Target::Person(pk(P)))
}
/// a v2.0 node at version 1
fn node2() -> (Conn, Node) {
    let (c, mut n) = pair(A);
    n.two_phase = true;
    n.k4 = "2.0.2-wsl.25+73ca7ed.fw5ef1a61.bench".into(); // passes the version rule before and after #538
    (c, n)
}
fn go(n: &mut Node, c: Conn) -> Sent {
    send(n, c, netrec::encode(&v2rec()), false, Some(verified(A)))
}
fn admin_hash() -> Vec<u8> {
    sha(&pk(ADMIN))
}

// #255 radio owner design v3 §10b (the countdown only at a reboot): a node that takes the switch and reboots to apply
// it says so in its answer ({4, 5 reboot_in_s, 6 expected_down_s}); the flow keeps how long it will be away, for the
// pages' countdown. The RESULT still comes only from the node's own version (T-S8). In place ({4, 6, 8}): nothing.
// The seconds are the node's: bounded.
#[test]
fn a_switch_answered_with_a_reboot_says_how_long_the_node_is_away() {
    let op = |rest: Vec<(u64, u64)>| {
        let mut e = vec![(1, V::Uint(2)), (4, V::Bytes(vec![1; 32]))];
        e.extend(rest.into_iter().map(|(k, v)| (k, V::Uint(v))));
        m(e)
    };
    for (body, want) in [
        (op(vec![(5, 20), (6, 150)]), Some(170)),
        (op(vec![(5, 0), (6, 150)]), Some(150)),
        (op(vec![(5, 20)]), Some(20 + flow::RESET_DOWN_DEFAULT_S)),
        (op(vec![(5, u64::MAX), (6, u64::MAX)]), Some(2 * flow::RESET_DOWN_MAX_S)),
        (op(vec![(6, 150), (8, 350)]), None),
        (m(vec![(1, V::Uint(77)), (8, V::Uint(4_000_000_000))]), None),
        (m(vec![]), None),
    ] {
        let (c, mut n) = node2();
        n.switch_q.push_back(Ans::Info(body.clone()));
        n.info_q.extend([None, None, Some(Ans::Info(applied_info2(2)))]);
        let s = go(&mut n, c);
        assert_eq!((s.end, s.away), (updflow::End::Switched, want), "{body:?}");
    }
    // a refused switch, and a send that never reached the switch: nothing
    let (c, mut n) = node2();
    n.switch_q.push_back(Ans::Err(7, m(vec![])));
    assert_eq!(go(&mut n, c).away, None);
    // the node's own answer in this fake (no key 5): nothing
    let (c, mut n) = node2();
    assert_eq!(go(&mut n, c).away, None);
}

// T-S1 / T-X4 (Rust half) / A5: the whole exchange against a node that verifies the switch as the real one does.
// On the code before this change: NotChanged, no switch.
#[test]
fn s1_the_leader_sends_both_phases_and_the_node_switches() {
    let v2 = v2rec();
    let (c, mut n) = node2();
    let s = send(&mut n, c, netrec::encode(&v2), false, Some(verified(A)));
    assert_eq!(n.got, vec!["info", "network/update", "info", "network/switch", "info"]);
    assert_eq!((s.end, s.signs, s.waits), (updflow::End::Switched, 2, 0));
    assert_eq!(s.sent, vec![false, true, false, true, false], "only the two state-changing requests are marked sent");
    assert_eq!((n.version, n.pending.is_none()), (2, true));
    assert_eq!(n.keys, (v2.base.sae.clone(), v2.base.net_root.to_vec()));
    // what the phone signed: its own net_id, version and the hash of the net_config it sent (A5)
    let want = m(vec![(1, V::Bytes(NET_ID.to_vec())), (2, V::Uint(2)), (3, V::Bytes(cose::object_hash(&v2.base.netcfg).unwrap().to_vec()))]);
    assert_eq!(n.switches, vec![want]);
}

// T-S9: a one-phase node (v1.6) changes at the update; no switch is ever sent to it.
// Negative control: without the info between update and switch -> "network/switch" in `got`.
#[test]
fn s9_a_one_phase_node_gets_no_switch() {
    let (c, mut n) = pair(A);
    let s = go(&mut n, c);
    assert_eq!((s.end, s.signs), (updflow::End::Updated, 1));
    assert_eq!(n.got, vec!["info", "network/update", "info"]);
}

// T-S6: the node already holds the pending (the App was closed after the update, or an older App sent it).
#[test]
fn s6_a_node_left_with_the_pending_is_finished_by_the_next_send() {
    let (c, mut n) = node2();
    n.switch_q.push_back(Ans::Err(11, m(vec![]))); // the first try ends before the switch counts
    let s = go(&mut n, c);
    assert_eq!((s.end, n.version, n.pending.is_some()), (updflow::End::NotChanged, 1, true));
    let (c2, mut n2) = node2();
    n2.pending = n.pending.clone();
    let s = go(&mut n2, c2);
    assert_eq!((s.end, n2.version), (updflow::End::Switched, 2), "the same object again, then the switch");
    assert_eq!(n2.refused, Vec::<String>::new());
}

// T-S2 / T-N5 / T-N9: an update that is refused never leads to a switch.
#[test]
fn s2_n9_no_switch_after_a_refused_update() {
    use updflow::End as E;
    // a pending this phone's chain does not pass through (node/sl3net.go:167-174) -> 5
    let (c, mut n) = node2();
    n.pending = Some((2, [0x99; 32], n.keys.clone()));
    let s = go(&mut n, c);
    assert_eq!(s.end, E::OtherPending { rejoin: true });
    assert!(!n.got.iter().any(|v| v == "network/switch"), "{:?}", n.got);
    for (code, detail, want) in [(4, m(vec![]), E::NotChanged), (7, m(vec![]), E::Busy), (11, m(vec![]), E::NotChanged), (11, m(vec![(2, V::Uint(14))]), E::AppBug), (5, m(vec![]), E::OtherPending { rejoin: true })] {
        let (c, mut n) = node2();
        n.update_q.push_back(Ans::Err(code, detail));
        let s = go(&mut n, c);
        assert_eq!(s.end, want, "update refused with {code}");
        assert_eq!(n.got, vec!["info", "network/update", "info"], "code {code}: no switch");
        assert_eq!(s.signs, 1, "code {code}: the switch is not even signed");
    }
}

// T-S3 / T-S4 / T-S10 / T-N2 / T-S8: every answer to the switch; the result is the node's key 9, never the answer.
#[test]
fn s3_s4_s10_the_switch_answers() {
    use updflow::End as E;
    // refused, key 9 unchanged
    for (code, want) in [(7, E::Busy), (11, E::NotChanged), (4, E::SwitchRefused), (10, E::Storage), (99, E::NotChanged)] {
        let (c, mut n) = node2();
        n.switch_q.push_back(Ans::Err(code, m(vec![])));
        assert_eq!(go(&mut n, c).end, want, "switch refused with {code}");
    }
    // refused, but key 9 already says the phone's version (an earlier switch is being applied / was taken)
    for code in [7, 11] {
        let (c, mut n) = node2();
        n.switch_q.push_back(Ans::Err(code, m(vec![])));
        n.info_q.extend([None, None, Some(Ans::Info(applied_info2(2)))]);
        assert_eq!(go(&mut n, c).end, E::Switched, "code {code}, key 9 == V");
    }
    // T-N2: the node says Ok and did not change -> no tick
    let (c, mut n) = node2();
    n.switch_q.push_back(Ans::Info(m(vec![(1, V::Uint(2)), (8, V::Uint(350))])));
    assert_eq!(go(&mut n, c).end, E::NotChanged);
    // T-S8: the three Ok shapes and a hostile one — none of their keys decides the result, no wait
    for body in [
        m(vec![(1, V::Uint(2)), (4, V::Bytes(vec![1; 32])), (6, V::Uint(150)), (8, V::Uint(350))]),
        m(vec![(1, V::Uint(2)), (4, V::Bytes(vec![1; 32])), (5, V::Uint(20)), (6, V::Uint(150))]),
        m(vec![(1, V::Uint(2)), (4, V::Bytes(vec![1; 32])), (5, V::Uint(0)), (6, V::Uint(150))]),
        m(vec![(1, V::Uint(77)), (8, V::Uint(4_000_000_000))]),
        m(vec![]),
    ] {
        let (c, mut n) = node2();
        n.switch_q.push_back(Ans::Info(body));
        n.info_q.extend([None, None, Some(Ans::Info(applied_info2(2)))]);
        let s = go(&mut n, c);
        assert_eq!((s.end, s.waits), (E::Switched, 0));
    }
    // T-N10: after the switch key 9 is above the phone's version, or key 10 names another network -> no tick
    for after in [applied_info2(3), m(vec![(4, V::Text("2.0.2-wsl.15".into())), (9, V::Uint(2)), (10, V::Bytes(vec![0x99; 16])), (11, V::Bool(false))])] {
        let (c, mut n) = node2();
        n.switch_q.push_back(Ans::Info(m(vec![(1, V::Uint(2))])));
        n.info_q.extend([None, None, Some(Ans::Info(after))]);
        assert_eq!(go(&mut n, c).end, E::NotChanged);
    }
}
fn applied_info2(version: u64) -> V {
    m(vec![(4, V::Text("2.0.2-wsl.15+x".into())), (9, V::Uint(version)), (10, V::Bytes(NET_ID.to_vec())), (11, V::Bool(false))])
}

// T-X5: the switch went out and the node's version cannot be read back (provd/server.go:637-641 drops keys 9-11 when
// info.net fails) -> said as it is, never 「沒有送出」; a one-phase node whose update timed out as 7 but did change.
#[test]
fn x5_read_back_and_the_second_signature() {
    use updflow::End as E;
    let (c, mut n) = node2();
    n.info_q.extend([None, None, Some(Ans::Info(m(vec![]))), Some(Ans::Info(m(vec![]))), Some(Ans::Info(m(vec![])))]);
    let s = go(&mut n, c);
    assert_eq!((s.end, s.waits, n.version), (E::SentUnread, 2, 2));
    // readable at the second try
    let (c, mut n) = node2();
    n.info_q.extend([None, None, Some(Ans::Err(12, m(vec![])))]);
    let s = go(&mut n, c);
    assert_eq!((s.end, s.waits), (E::Switched, 1));
    // the admin key refuses the second signature: the update is out, no switch
    let (c, mut n) = node2();
    let s = send_opts(&mut n, c, netrec::encode(&v2rec()), false, Some(verified(A)), Some(2));
    assert_eq!(s.end, E::SwitchSignFailed);
    assert_eq!((n.got.iter().filter(|v| *v == "network/switch").count(), n.pending.is_some()), (0, true));
    // one-phase node: the update answers 7 (provd's helper wait ran out) and key 9 is the phone's version
    let (c, mut n) = pair(A);
    n.update_q.push_back(Ans::Err(7, m(vec![])));
    n.info_q.extend([None, Some(Ans::Info(applied_info(2)))]);
    assert_eq!(go(&mut n, c).end, E::Updated);
}

// T-S7 / T-N3 / T-N4 / T-N7 / T-N8: the node is already at the phone's version: nothing state-changing is sent, and
// the owner's connection looks at status key 10 before it says 「已是新密碼」.
#[test]
fn s7_already_current_reads_the_nodes_last_op() {
    use updflow::End as E;
    let run = |f: &dyn Fn(&mut Node)| {
        let (c, mut n) = node2();
        n.version = 2;
        f(&mut n);
        let s = go(&mut n, c);
        assert!(n.got.iter().all(|v| v == "info" || v == "status"), "{:?}", n.got);
        assert_eq!(s.signs, 0);
        (s.end, s.waits, n.got.iter().filter(|v| *v == "status").count())
    };
    let me = admin_hash();
    for r in ["ok", "isolated", "ok(silent)"] {
        assert_eq!(run(&|n| n.last_op = Some(last_op(r, "switch", &me))), (E::AlreadyCurrent, 0, 1), "{r}");
    }
    // security review 2026-12-12 (member path): the node took the switch and has not applied it yet (the 20 s before
    // its radio changes) — pressing again says 「已收下」 again, not 「已是新密碼」
    assert_eq!(run(&|n| n.last_op = Some(last_op("pending", "switch", &me))), (E::Switched, 0, 1));
    assert_eq!(run(&|n| n.last_op = Some(last_op("pending", "join", &me))).0, E::AlreadyCurrent, "another kind: as before");
    // T-N7: the node took the switch and reports that it did not come through
    for r in ["failed(reboot)", "failed(radio)", "failed(converge)"] {
        assert_eq!(run(&|n| n.last_op = Some(last_op(r, "switch", &me))).0, E::SwitchFailed, "{r}");
    }
    // T-N3: a switch signed by a key that is not an admin of the phone's version
    assert_eq!(run(&|n| n.last_op = Some(last_op("ok", "switch", &sha(&pk(Q))))).0, E::NotOurs { rejoin: true });
    assert_eq!(run(&|n| n.last_op = Some(last_op("ok", "switch", &[]))).0, E::NotOurs { rejoin: true });
    // another kind, or a node without key 10 (one-phase): as before
    assert_eq!(run(&|n| n.last_op = Some(last_op("ok", "settings", &[]))).0, E::AlreadyCurrent);
    assert_eq!(run(&|n| n.last_op = Some(last_op("failed(radio)", "join", &me))).0, E::AlreadyCurrent);
    assert_eq!(run(&|_| {}).0, E::AlreadyCurrent);
    // T-N8: key 10 of the wrong shape -> not known, no tick
    for bad in [V::Uint(1), m(vec![(1, V::Text("ok".into()))]), m(vec![(1, V::Text("ok".into())), (2, V::Uint(3))]), m(vec![(1, V::Text("ok".into())), (2, V::Text("switch".into())), (4, V::Text("x".into()))]), m(vec![(2, V::Text("switch".into())), (4, V::Bytes(admin_hash()))])] {
        assert_eq!(run(&|n| n.last_op = Some(bad.clone())).0, E::Unknown, "{bad:?}");
    }
    // provd answers one status a second (provd/session.go:941-949): once -> ask again after 1 s; twice -> not known
    assert_eq!(run(&|n| {
        n.last_op = Some(last_op("ok", "switch", &me));
        n.status_q.push_back(Some(Ans::Err(12, m(vec![]))));
    }), (E::AlreadyCurrent, 1, 2));
    assert_eq!(run(&|n| n.status_q.extend([Some(Ans::Err(12, m(vec![]))), Some(Ans::Err(12, m(vec![])))])), (E::Unknown, 1, 2));
    // T-N4: status not readable
    assert_eq!(run(&|n| n.status_q.push_back(Some(Ans::Err(3, m(vec![]))))).0, E::Unknown);
}

// T-N11: a taken-over node answers the update with another version — what gets signed is still the phone's.
#[test]
fn n11_the_switch_is_built_from_the_phones_own_chain() {
    let v2 = v2rec();
    let (c, mut n) = node2();
    n.update_q.push_back(Ans::Info(m(vec![(1, V::Uint(9))])));
    n.pending = Some((2, cose::object_hash(&v2.base.netcfg).unwrap(), n.keys.clone()));
    let _ = go(&mut n, c);
    assert_eq!(n.switches.len(), 1);
    assert_eq!(n.switches[0].get(2).and_then(V::as_uint), Some(2));
    assert_eq!(n.switches[0].get(3).and_then(V::as_bytes), Some(&cose::object_hash(&v2.base.netcfg).unwrap()[..]));
}

// ---- #255: the member's phone (docs/design/255-member-switch-design-v3.md §16) --------------------------------------

/// P has B (mnet key 7) and B2; Q is removed -> v2; P's phone imported its update.
/// (the admin's v2 record, the update, P's mnet)
fn mteam() -> (NetRec, String, MNet) {
    let mut rec = team();
    rec.list.as_mut().unwrap().push(entry(B2, MemberState::Approved, None));
    let v2 = removed(&rec, Target::Person(pk(Q)));
    let hex = bundle(&v2, P).unwrap();
    let (i, x) = import(&p_mnet(B), &hex, &[B, B2]).unwrap();
    assert_eq!(i, Imp::Advanced(2));
    (v2, hex, x)
}
/// a v2.0 node of P's at version 1
fn mnode(n: N) -> (Conn, Node) {
    let (c, mut x) = pair(n);
    x.two_phase = true;
    x.k4 = "2.0.2-wsl.25+73ca7ed.fw5ef1a61.bench".into();
    (c, x)
}
fn msend(node: &mut Node, c: Conn, x: &MNet) -> Sent {
    let who = node.who;
    send(node, c, x.encode(), true, Some(verified(who)))
}
/// the update's key 5 as bytes (None = it has none)
fn key5(hex: &str) -> Option<Vec<u8>> {
    cbor::decode(&batman_proto::invite::qr_object(hex, 4).unwrap()).unwrap().get(5).map(cbor::encode)
}
fn last_cfg(hex: &str) -> Vec<u8> {
    let v = cbor::decode(&batman_proto::invite::qr_object(hex, 4).unwrap()).unwrap();
    let V::Array(st) = v.get(2).unwrap() else { panic!() };
    cbor::encode(st.last().unwrap().get(1).unwrap())
}
fn sw_payload(net: &[u8], ver: u64, hash: &[u8]) -> Vec<u8> {
    cbor::encode(&m(vec![(1, V::Bytes(net.to_vec())), (2, V::Uint(ver)), (3, V::Bytes(hash.to_vec()))]))
}
/// a network-switch object signed by `by`
fn sw_obj(by: u8, net: &[u8], ver: u64, hash: &[u8]) -> Vec<u8> {
    sign1(by, cose::CT_SWITCH, &sw_payload(net, ver, hash))
}
/// the update with its key 5 replaced
fn with_switch(hex: &str, obj: &[u8]) -> String {
    edit(hex, |e| set(e, 5, cbor::decode(obj).unwrap()))
}

// T-M1: the admin signs one more object, last; it is the object the admin's own phone sends (updflow.rs sign_switch).
// On the code before this change: 2 signatures, no key 5.
#[test]
fn m1_the_update_carries_the_switch_signed_last() {
    let after = removed(&team(), Target::Person(pk(Q)));
    let (mut b, mut a) = UpdateBundle::start(&netrec::encode(&after), &pk(ADMIN), &pk(OWNER), &pk(P));
    let mut tbs_all = vec![];
    let hex = loop {
        a = match a {
            BundleAction::SignAdmin { tbs } => {
                // the record copy (SAE / net_root) is not kept through the switch's signature
                assert_eq!(b.holds_record(), tbs_all.len() < 2, "signature {}", tbs_all.len() + 1);
                tbs_all.push(tbs.clone());
                b.signed(&der(ADMIN, &tbs)).unwrap()
            }
            BundleAction::Done(BundleEnd::Out { hex }) => break hex,
            BundleAction::Done(e) => panic!("{e:?}"),
        }
    };
    let want = sw_payload(&NET_ID, 2, &cose::object_hash(&after.base.netcfg).unwrap());
    assert_eq!(tbs_all.len(), 3);
    assert_eq!(tbs_all[2], cose::sign1_tbs(cose::CT_SWITCH, cose::LABEL_SWITCH, &want), "the third signature is the switch");
    let k5 = key5(&hex).expect("key 5");
    let s = cose::verify_sign1(&k5, cose::CT_SWITCH, cose::LABEL_SWITCH, &[pk(ADMIN)]).unwrap();
    assert_eq!(cbor::encode(&s.payload), want);
    assert_eq!(cose::object_hash(&last_cfg(&hex)).unwrap().to_vec(), s.payload.get(3).and_then(V::as_bytes).unwrap(), "the hash of the net_config the update carries");
    // the admin key refuses the third signature: no update at all
    let (mut b, mut a) = UpdateBundle::start(&netrec::encode(&after), &pk(ADMIN), &pk(OWNER), &pk(P));
    let mut n = 0;
    let end = loop {
        a = match a {
            BundleAction::SignAdmin { tbs } => {
                n += 1;
                b.signed(&if n == 3 { vec![] } else { der(ADMIN, &tbs) }).unwrap()
            }
            BundleAction::Done(e) => break e,
        }
    };
    assert!(matches!(end, BundleEnd::SignFailed), "{end:?}");
}

// T-M2 / T-N5: the whole member path. The object is the same bytes from the update to the node (it is decoded and
// encoded again on the way: mupdate.rs sign1_item), so the leader path's device runs speak for it too.
// On the code before this change: MemberCannot.
#[test]
fn m2_n5_the_member_imports_and_sends_both_phases() {
    let (v2, hex, x) = mteam();
    let k5 = key5(&hex).expect("key 5");
    assert_eq!(x.switch.as_deref(), Some(&k5[..]), "mnet key 11 = the update's key 5");
    assert_eq!(x.switch_for_current(), Some(k5.clone()));
    assert!(MNet::decode(&x.encode()).unwrap() == x, "key 11 is written and read back");
    for n in [B, B2] {
        let (c, mut node) = mnode(n);
        let s = msend(&mut node, c, &x);
        assert_eq!(node.got, vec!["info", "network/update", "info", "network/switch", "info"]);
        assert_eq!((s.end, s.signs, s.waits), (updflow::End::Switched, 0, 0), "a member's phone signs nothing");
        assert_eq!(s.sent, vec![false, true, false, true, false]);
        assert_eq!((node.version, node.pending.is_none()), (2, true));
        assert_eq!(node.keys, (v2.base.sae.clone(), v2.base.net_root.to_vec()));
        assert_eq!(node.switch_raw, vec![k5.clone()], "byte for byte what the admin signed");
    }
}

// T-M3 / T-N1 / T-N8: key 5 is required. An update without it is told apart (the admin's App is older); any other
// key set is the old answer.
#[test]
fn m3_n1_n8_the_updates_keys() {
    use mupdate::Refusal as R;
    let (_, hex, _) = mteam();
    let x = p_mnet(B);
    let r = |h: &str| import(&x, h, &[B, B2]).map(|r| r.0);
    assert_eq!(r(&hex), Ok(Imp::Advanced(2)), "the update as made imports");
    let old = edit(&hex, |e| e.retain(|(k, _)| *k != V::Uint(5)));
    assert_eq!(r(&old), Err(R::Format("no switch")));
    assert_eq!(mupdate::update_net_id(&old), Err(R::Format("no switch")));
    assert_eq!(r(&edit(&hex, |e| e.push((V::Uint(6), V::Uint(1))))), Err(R::Format("update keys")));
    assert_eq!(r(&edit(&old, |e| e.push((V::Uint(6), V::Uint(1))))), Err(R::Format("update keys")), "key 6 instead of key 5");
    // key 5 is not a COSE_Sign1 item
    let k5 = key5(&hex).expect("key 5");
    for bad in [V::Bytes(k5.clone()), V::Uint(1), V::Array(vec![])] {
        assert_eq!(r(&edit(&hex, |e| set(e, 5, bad.clone()))), Err(R::Format("an item is not a COSE_Sign1")), "{bad:?}");
    }
}

// T-M4 / T-M5: the same version again. An mnet an older App wrote again has no key 11: nothing is sent, and the same
// update pasted again brings it back (no ECDH). On the code before this change: AlreadyImported.
#[test]
fn m4_m5_the_same_update_again_brings_the_switch_back() {
    let (_, hex, x) = mteam();
    assert_eq!(import(&x, &hex, &[B, B2]).unwrap().0, Imp::Already, "nothing missing: nothing written");
    let mut lost = x.clone();
    lost.switch = None;
    for n in [B, B2] {
        let (c, mut node) = mnode(n);
        let s = msend(&mut node, c, &lost);
        assert_eq!((s.end, s.signs), (updflow::End::NoSwitch { rejoin: n.dac == B.dac }, 0));
        assert_eq!(node.got, vec!["info"], "no update without the switch: the new key would stay on a node that cannot change");
    }
    // the record changed between the two parts
    let plain = lost.encode();
    let Prepared::AddSecrets { mnet_gen } = mupdate::prepare(&hex, Some(&plain), 3, &own(&[B, B2]), &pk(P_ENC)).unwrap() else { panic!("not AddSecrets") };
    assert_eq!(mupdate::import(&hex, Some(&plain), 4, mnet_gen, &own(&[B, B2]), &pk(P_ENC), None).map(|_| ()), Err(mupdate::Refusal::Stale));
    let (i, back) = import(&lost, &hex, &[B, B2]).unwrap();
    assert_eq!(i, Imp::Added);
    assert!(back == x, "only key 11 came back");
    let (c, mut node) = mnode(B);
    assert_eq!(msend(&mut node, c, &back).end, updflow::End::Switched);
    assert_eq!(import(&back, &hex, &[B, B2]).unwrap().0, Imp::Already);
}

// T-M9 / T-N6 / T-M12: the node is already at the phone's version. The member's phone is on an owner session too
// (loginflow.rs:66), so it reads status key 10 like the leader's; the admins are mnet's net_config's.
// On the code before this change: AlreadyCurrent without reading status.
#[test]
fn m9_n6_m12_already_current_on_the_members_phone() {
    use updflow::End as E;
    let (_, _, x) = mteam();
    let run = |n: N, f: &dyn Fn(&mut Node)| {
        let (c, mut node) = mnode(n);
        node.version = 2;
        f(&mut node);
        let s = msend(&mut node, c, &x);
        assert!(node.got.iter().all(|v| v == "info" || v == "status"), "{:?}", node.got);
        assert_eq!(s.signs, 0);
        (s.end, node.got.iter().filter(|v| *v == "status").count())
    };
    let me = admin_hash();
    for n in [B, B2] {
        assert_eq!(run(n, &|x| x.last_op = Some(last_op("ok", "switch", &me))), (E::AlreadyCurrent, 1));
        assert_eq!(run(n, &|x| x.last_op = Some(last_op("pending", "switch", &me))), (E::Switched, 1), "taken, not applied yet");
        assert_eq!(run(n, &|x| x.last_op = Some(last_op("failed(radio)", "switch", &me))), (E::SwitchFailed, 1));
        assert_eq!(run(n, &|_| {}), (E::AlreadyCurrent, 1), "no key 10");
        // T-N6: the switch it took is not signed by an admin of mnet's net_config (P's own key is not one)
        for signer in [sha(&pk(Q)), sha(&pk(P)), vec![]] {
            assert_eq!(run(n, &|x| x.last_op = Some(last_op("ok", "switch", &signer))).0, E::NotOurs { rejoin: n.dac == B.dac });
        }
    }
    // T-M12: a pending this phone's chain does not pass through
    for n in [B, B2] {
        let (c, mut node) = mnode(n);
        node.pending = Some((2, [0x99; 32], node.keys.clone()));
        let s = msend(&mut node, c, &x);
        assert_eq!(s.end, E::OtherPending { rejoin: n.dac == B.dac });
        assert!(!node.got.iter().any(|v| v == "network/switch"), "{:?}", node.got);
    }
}

// T-N2: rule 7 verifies with the LAST version's own admins (the node does: sl3net.go:233), not with the ones that
// signed the secrets (the version before). Advancing: a v2 that hands the network to another key — the previous
// admin's switch is refused (a wrong list takes it), the new admin's is taken. The same version: the rule runs there
// too (there is one list only).
#[test]
fn n2_the_switch_is_checked_with_the_last_versions_own_admins() {
    use mupdate::Refusal as R;
    const NEW: u8 = 0x68;
    let (_, hex, x2) = mteam();
    let h2 = edit_step(&hex, 1, ADMIN, cose::CT_NETCFG, |e| set(e, 8, V::Array(vec![V::Bytes(pk(NEW).to_vec())])));
    let hash = cose::object_hash(&last_cfg(&h2)).unwrap();
    let x = p_mnet(B);
    let by_old = sw_obj(ADMIN, &NET_ID, 2, &hash);
    assert_eq!(import(&x, &with_switch(&h2, &by_old), &[B, B2]).map(|r| r.0), Err(R::Invalid("switch signature")));
    let by_new = sw_obj(NEW, &NET_ID, 2, &hash);
    let (i, y) = import(&x, &with_switch(&h2, &by_new), &[B, B2]).unwrap();
    assert_eq!((i, y.switch.as_deref()), (Imp::Advanced(2), Some(&by_new[..])));
    // the same version, mnet lacking key 11
    let mut lost = x2.clone();
    lost.switch = None;
    let hash = cose::object_hash(&x2.netcfg).unwrap();
    assert_eq!(import(&lost, &with_switch(&hex, &sw_obj(0x67, &NET_ID, 2, &hash)), &[B, B2]).map(|r| r.0), Err(R::Invalid("switch signature")));
    let good = sw_obj(ADMIN, &NET_ID, 2, &hash);
    let (i, y) = import(&lost, &with_switch(&hex, &good), &[B, B2]).unwrap();
    assert_eq!((i, y.switch.as_deref()), (Imp::Added, Some(&good[..])));
}

// T-N3: each field of the switch on its own, advancing and at the same version. Nothing is written (import fails).
#[test]
fn n3_each_field_of_the_switch_on_its_own() {
    use mupdate::Refusal as R;
    let (_, hex, x2) = mteam();
    let hash = cose::object_hash(&x2.netcfg).unwrap();
    let mut lost = x2.clone();
    lost.switch = None;
    for (path, start) in [("advancing", p_mnet(B)), ("the same version", lost)] {
        let r = |obj: &[u8]| import(&start, &with_switch(&hex, obj), &[B, B2]).map(|r| r.0);
        assert!(r(&sw_obj(ADMIN, &NET_ID, 2, &hash)).is_ok(), "{path}: negative control");
        let wrong = Err(R::Invalid("switch net_id / version / hash"));
        assert_eq!(r(&sw_obj(ADMIN, &[0x99; 16], 2, &hash)), wrong, "{path}: net_id");
        assert_eq!(r(&sw_obj(ADMIN, &NET_ID, 1, &hash)), wrong, "{path}: version");
        assert_eq!(r(&sw_obj(ADMIN, &NET_ID, 3, &hash)), wrong, "{path}: version");
        assert_eq!(r(&sw_obj(ADMIN, &NET_ID, 2, &cose::object_hash(&netcfg_v1()).unwrap())), wrong, "{path}: the hash of v1");
        let extra = cbor::encode(&m(vec![(1, V::Bytes(NET_ID.to_vec())), (2, V::Uint(2)), (3, V::Bytes(hash.to_vec())), (4, V::Uint(1))]));
        assert_eq!(r(&sign1(ADMIN, cose::CT_SWITCH, &extra)), Err(R::Invalid("switch keys")), "{path}");
        // another content type: a real secrets object, and one with the switch's payload
        assert_eq!(r(&node_secrets(2, SAE1, &ROOT1, B)), Err(R::Invalid("switch signature")), "{path}");
        assert_eq!(r(&sign1(ADMIN, cose::CT_SECRETS, &sw_payload(&NET_ID, 2, &hash))), Err(R::Invalid("switch signature")), "{path}");
        // the parts of the object no signature covers (key 5's bytes are stored as they are): an unprotected header
        // that is not empty, a signature that is not the admin's
        let parts = |f: &dyn Fn(&mut Vec<V>)| {
            let V::Tag(18, a) = cbor::decode(&sw_obj(ADMIN, &NET_ID, 2, &hash)).unwrap() else { panic!() };
            let V::Array(mut a) = *a else { panic!() };
            f(&mut a);
            cbor::encode(&V::Tag(18, Box::new(V::Array(a))))
        };
        assert!(r(&parts(&|_| {})).is_ok(), "{path}: negative control");
        assert_eq!(r(&parts(&|a| a[1] = m(vec![(99, V::Uint(1))]))), Err(R::Invalid("switch signature")), "{path}: unprotected");
        assert_eq!(r(&parts(&|a| a.push(V::Uint(1)))), Err(R::Invalid("switch signature")), "{path}: a fifth element");
        assert_eq!(
            r(&parts(&|a| {
                let V::Bytes(sig) = &mut a[3] else { panic!() };
                sig[40] ^= 1;
            })),
            Err(R::Invalid("switch signature")),
            "{path}: the signature"
        );
    }
}

// T-N4a-d: mnet key 11 counts only when it names this mnet's net_id, version and net_config, as a switch object —
// judged when it is read, so no writer has to remember to clear it. Whatever key 11 holds, mnet still opens.
#[test]
fn n4_the_stored_switch_counts_only_for_this_version() {
    let (_, _, x) = mteam();
    let hash = cose::object_hash(&x.netcfg).unwrap();
    let with = |obj: Vec<u8>| {
        let mut y = x.clone();
        y.switch = Some(obj);
        MNet::decode(&y.encode()).unwrap_or_else(|_| panic!("mnet must open"))
    };
    let nothing_sent = |plain: Vec<u8>, why: &str| {
        let (c, mut node) = mnode(B);
        let s = send(&mut node, c, plain, true, Some(verified(B)));
        assert_eq!((s.end, node.got.clone()), (updflow::End::NoSwitch { rejoin: true }, vec!["info".to_string()]), "{why}");
    };
    assert!(with(sw_obj(ADMIN, &NET_ID, 2, &hash)).switch_for_current().is_some(), "negative control");
    for (why, obj) in [
        ("a: the version before", sw_obj(ADMIN, &NET_ID, 1, &hash)),
        ("b: another net_config", sw_obj(ADMIN, &NET_ID, 2, &cose::object_hash(&netcfg_v1()).unwrap())),
        ("c: another network", sw_obj(ADMIN, &[0x99; 16], 2, &hash)),
        ("d: not a Sign1", vec![1, 2, 3]),
        ("d: empty", vec![]),
        ("d: another content type, the right payload", sign1(ADMIN, cose::CT_SECRETS, &sw_payload(&NET_ID, 2, &hash))),
        ("d: one more payload key", sign1(ADMIN, cose::CT_SWITCH, &cbor::encode(&m(vec![(1, V::Bytes(NET_ID.to_vec())), (2, V::Uint(2)), (3, V::Bytes(hash.to_vec())), (4, V::Uint(1))])))),
    ] {
        let y = with(obj);
        assert!(y.switch_for_current().is_none(), "{why}");
        nothing_sent(y.encode(), why);
    }
    // key 11 that is not a byte string: mnet opens, no switch
    let mut none = x.clone();
    none.switch = None;
    let mut v = cbor::decode(&none.encode()).unwrap();
    let V::Map(e) = &mut v else { panic!() };
    e.push((V::Uint(11), V::Uint(5)));
    let plain = cbor::encode(&v);
    let y = MNet::decode(&plain).unwrap_or_else(|_| panic!("mnet must open"));
    assert!(y.switch_for_current().is_none());
    nothing_sent(plain, "d: not a byte string");
}

// T-N7: the switch names mnet's key 3; the chain that is sent comes from key 9. When they differ nothing is sent
// (without the check: the update goes out, the node refuses the switch, the new key stays in its pending).
#[test]
fn n7_the_switch_must_name_the_chain_that_is_sent() {
    let (_, hex, mut x) = mteam();
    let other = last_cfg(&edit_step(&hex, 1, ADMIN, cose::CT_NETCFG, |e| set(e, 4, V::Text("another".into()))));
    x.versions.as_mut().unwrap().last_mut().unwrap().netcfg = other;
    assert!(x.switch_for_current().is_some(), "key 11 still names key 3");
    let (c, mut node) = mnode(B);
    let s = msend(&mut node, c, &x);
    assert_eq!((s.end, node.got), (updflow::End::NoSwitch { rejoin: true }, vec!["info".to_string()]));
}

// T-M11 / T-N4a as it happens: an approval moved P's phone to v3 (approve.rs Path::Next: version, key 3, key 5 new;
// key 10 cleared; key 11 carried as it was) — the v2 switch is not sent to a node behind.
#[test]
fn m11_a_switch_of_the_version_before_is_not_sent() {
    let (v2, _, x2) = mteam();
    let mut v2b = v2.clone();
    v2b.list.as_mut().unwrap().push(entry(D, MemberState::Approved, Some(2)));
    let v3 = removed(&v2b, Target::Person(pk(Q)));
    let (_, x3) = import(&x2, &bundle(&v3, P).unwrap(), &[B, B2]).unwrap();
    let at_v2 = || {
        let (c, mut node) = mnode(B);
        node.version = 2;
        node.cfg_hash = cose::object_hash(&v2.base.netcfg).unwrap();
        (c, node)
    };
    let mut y = x3.clone();
    y.node_secrets.clear();
    y.switch = x2.switch.clone();
    assert!(y.switch.is_some() && y.switch_for_current().is_none());
    let (c, mut node) = at_v2();
    let s = msend(&mut node, c, &y);
    assert_eq!((s.end, node.got), (updflow::End::NoSwitch { rejoin: true }, vec!["info".to_string()]));
    // negative control: with v3's own switch the same node changes
    let (c, mut node) = at_v2();
    assert_eq!((msend(&mut node, c, &x3).end, node.version), (updflow::End::Switched, 3));
}
