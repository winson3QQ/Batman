//! batman-proto against tests/vectors/219-protocol/vectors.json (docs/design/254-app-s1.md §8.1–8.3).
//! Every top-level vector group must be listed in COVERAGE (tested here, or pending with the module that will test
//! it): a group added to the vectors and not listed fails the run.

use batman_proto::{cbor, frame};
use serde_json::Value as J;
use std::path::PathBuf;
#[path = "support/v2node.rs"]
mod v2node;

fn vectors() -> J {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/vectors/219-protocol/vectors.json");
    serde_json::from_str(&std::fs::read_to_string(&p).unwrap_or_else(|e| panic!("{}: {e}", p.display()))).unwrap()
}

fn h(v: &J) -> Vec<u8> {
    hex::decode(v.as_str().unwrap_or_else(|| panic!("not a hex string: {v}"))).unwrap()
}

/// group -> "tested" or "pending: <module>"
const COVERAGE: &[(&str, &str)] = &[
    ("meta", "tested"),
    ("gatt_framing", "tested"),
    ("envelope", "tested"),
    ("chunking", "tested"),
    ("status_public", "tested"),
    ("legacy", "tested"),
    ("keys", "tested"),
    ("node_cert", "tested (v1_node_cert_is_refused: the 7-key form is no longer accepted, #255)"),
    ("identity_file", "tested"),
    ("hkdf", "tested"),
    ("psk_replay", "tested"),
    ("noise_nx", "tested"),
    ("noise_nxpsk0_owner", "tested"),
    ("noise_nxpsk0_replay", "tested"),
    ("fake_msg2_rule", "tested"),
    ("auth_owner", "tested"),
    ("claim_checkmac", "tested"),
    ("owner_enc", "tested"),
    ("owner_op", "tested"),
    ("op_nonce", "tested"),
    ("claim_replay", "tested"),
    ("cose", "tested (net_config, member_list, net_secrets here; invite / join-request / member_secrets / approval / qr objects in tests/member.rs M1)"),
    ("chunk_boundary", "tested"),
    ("peers_challenge", "pending: not in S1 (P2 answers E_UNSUPPORTED; design §1)"),
    ("version_chain", "pending: not in S1 (network/update)"),
    ("network_update", "tested (network_update_body_*: updflow::body rebuilds body_v2 byte for byte from its three objects; the app's cose verifies them as version 2 after cose.net_config; cose::decrypt opens v2's secrets to sae_v2 / net_root_v2; stale_body_v2's version-1 secrets are refused by the app's pre-send filter MNet::secrets_for and do not open as version 2)"),
    ("sas", "tested (tests/member.rs M1)"),
    ("adv_id", "tested"),
    ("v2", "tested (v2_*: both forms, every negative for its reason, id/prove, the first transport message, the claim serial; the chip join request in tests/member.rs; the flows against v2 fake nodes in tests/claimflow.rs, loginflow.rs, replayflow.rs)"),
];

#[test]
fn every_vector_group_is_accounted_for() {
    let v = vectors();
    let groups: Vec<&String> = v.as_object().unwrap().keys().collect();
    for g in &groups {
        assert!(COVERAGE.iter().any(|(n, _)| n == g), "vector group {g} is not in COVERAGE");
    }
    for (n, _) in COVERAGE {
        assert!(groups.iter().any(|g| g == n), "COVERAGE lists {n}, which vectors.json no longer has");
    }
    let pending = COVERAGE.iter().filter(|(_, s)| s.starts_with("pending")).count();
    eprintln!("vector groups: {} tested, {} pending", COVERAGE.len() - pending, pending);
}

/// Every hex CBOR value under `group` decodes strictly and re-encodes to the same bytes.
fn roundtrip_group(v: &J, group: &str, keys: &[&str]) {
    for k in keys {
        let b = h(&v[group][*k]);
        let d = cbor::decode(&b).unwrap_or_else(|e| panic!("{group}.{k}: {e}"));
        assert_eq!(cbor::encode(&d), b, "{group}.{k}: re-encoding differs");
    }
}

#[test]
fn envelope_roundtrips_byte_exact() {
    let v = vectors();
    roundtrip_group(
        &v,
        "envelope",
        &[
            "request_info",
            "response_info",
            "response_error_unsupported",
            "request_reset",
            "negative_reset_with_idem",
            "negative_reset_without_op",
            "negative_reset_with_argument",
            "response_reset",
            "response_error_lock_incomplete",
        ],
    );
    // the request envelope: {0: [1, 0], 1: id, 2: type, 3: body}
    let r = cbor::decode(&h(&v["envelope"]["request_info"])).unwrap();
    assert_eq!(r.get(2).and_then(|t| t.as_text()), Some("info"));
    assert_eq!(r.get(1).and_then(|t| t.as_uint()), Some(1));
    // an error response: {1: id, 4: code, 5: detail}, no key 3
    let e = cbor::decode(&h(&v["envelope"]["response_error_lock_incomplete"])).unwrap();
    assert_eq!(e.get(4).and_then(|c| c.as_uint()), Some(13));
    assert!(e.get(3).is_none());
}

#[test]
fn chunking_roundtrips_and_reassembles() {
    let v = vectors();
    let body = h(&v["chunking"]["body"]);
    let c1 = cbor::decode(&h(&v["chunking"]["chunk1"])).unwrap();
    let c2 = cbor::decode(&h(&v["chunking"]["chunk2"])).unwrap();
    assert_eq!(cbor::encode(&c1), h(&v["chunking"]["chunk1"]));
    assert_eq!(cbor::encode(&c2), h(&v["chunking"]["chunk2"]));
    // chunks share id; key 3 = bstr slice of the encoded body; key 6 = {1: n, 2: total}
    assert_eq!(c1.get(1), c2.get(1));
    let mut joined = c1.get(3).and_then(|x| x.as_bytes()).unwrap().to_vec();
    joined.extend(c2.get(3).and_then(|x| x.as_bytes()).unwrap());
    assert_eq!(joined, body);
    for (c, n) in [(&c1, 1), (&c2, 2)] {
        let m = c.get(6).unwrap();
        assert_eq!(m.get(1).and_then(|x| x.as_uint()), Some(n));
        assert_eq!(m.get(2).and_then(|x| x.as_uint()), Some(2));
    }
}

#[test]
fn status_public_and_legacy_roundtrip() {
    let v = vectors();
    for g in ["status_public", "legacy"] {
        let keys: Vec<String> = v[g].as_object().unwrap().keys().cloned().collect();
        let keys: Vec<&str> = keys.iter().map(|s| s.as_str()).collect();
        roundtrip_group(&v, g, &keys);
    }
}

#[test]
fn gatt_framing_split_and_reassemble() {
    let v = vectors();
    let g = &v["gatt_framing"];
    // the input names another vector, e.g. "noise_nx.msg1"
    let path = g["input"].as_str().unwrap();
    let (grp, key) = path.split_once('.').unwrap();
    let msg = h(&v[grp][key]);
    let limit = g["frame_limit"].as_u64().unwrap() as usize;
    assert_eq!(g["data_per_frame"].as_u64().unwrap() as usize, limit - frame::HEADER);
    let want: Vec<Vec<u8>> = g["frames"].as_array().unwrap().iter().map(h).collect();
    assert_eq!(frame::split(&msg, limit).unwrap(), want, "split differs from the vector frames");
    let mut r = frame::Reassembler::new(limit, 65535);
    let mut got = None;
    for f in &want {
        got = r.push(f).unwrap();
    }
    assert_eq!(got.as_deref(), Some(&msg[..]));
}

#[test]
fn gatt_framing_invalid_cases_abort() {
    let v = vectors();
    let cases: Vec<String> = v["gatt_framing"]["invalid_cases"].as_array().unwrap().iter().map(|c| c.as_str().unwrap().to_string()).collect();
    assert_eq!(cases.len(), 3, "the vectors list 3 invalid framing cases: {cases:?}");
    // "seq jumps (0, 2): abort connection"
    let mut r = frame::Reassembler::new(20, 65535);
    assert_eq!(r.push(&[0x01, 0, 0, 0xaa]), Ok(None));
    assert_eq!(r.push(&[0x02, 0, 2, 0xbb]), Err(frame::Error::SeqJump { want: 1, got: 2 }));
    // "reassembled length > 65535: abort connection"
    let mut r = frame::Reassembler::new(65535 + 3, 65535);
    let mut big = vec![0x01, 0, 0];
    big.extend(vec![0u8; 65535]);
    assert_eq!(r.push(&big), Ok(None));
    assert_eq!(r.push(&[0x02, 0, 1, 0]), Err(frame::Error::MessageTooLong));
    // "frame without start flag while idle: abort connection"
    let mut r = frame::Reassembler::new(20, 65535);
    assert_eq!(r.push(&[0x02, 0, 0, 0xaa]), Err(frame::Error::NoStartFlag));
}

// ---- kdf: inputs recomputed here from gen.py's fixed inputs (seed(name) = SHA-256("batman-test-vector/" + name);
// device_id = hex(sn) = "0123a5f0c3e1b74dee"; net_id = seed("net_id")[:16], version 1), never read from the vectors
const DEVICE_ID: &str = "0123a5f0c3e1b74dee";

fn seed(name: &str) -> Vec<u8> {
    use sha2::{Digest, Sha256};
    Sha256::digest(format!("batman-test-vector/{name}").as_bytes()).to_vec()
}

#[test]
fn hkdf_vectors() {
    use batman_proto::kdf;
    let v = vectors();
    let net_id: [u8; 16] = seed("net_id")[..16].try_into().unwrap();
    let net_root = seed("net_root");
    assert_eq!(kdf::psk_owner(&seed("owner_tag_key"), DEVICE_ID).to_vec(), h(&v["hkdf"]["psk_owner"]));
    assert_eq!(kdf::adv_owner(&seed("adv_owner_key"), DEVICE_ID).to_vec(), h(&v["hkdf"]["adv_owner"]));
    assert_eq!(kdf::psk_member(&net_root, &net_id, 1).to_vec(), h(&v["hkdf"]["psk_member"]));
    assert_eq!(kdf::adv_member(&net_root, &net_id, 1).to_vec(), h(&v["hkdf"]["adv_member"]));
    // negative: the owner label on the member inputs (or the wrong device id) must NOT give the vector
    assert_ne!(kdf::hkdf32(&net_root, b"batman-psk-owner-v1").to_vec(), h(&v["hkdf"]["psk_member"]));
    assert_ne!(kdf::psk_owner(&seed("owner_tag_key"), "0123a5f0c3e1b74def").to_vec(), h(&v["hkdf"]["psk_owner"]));
}

// #329 rotating identifier (329-rotating-id-plan.md §8 V1): the tag under adv_owner of the hkdf group, the company id,
// and the whole AD as the node puts it on the air (len, type 0xFF, cid LE, nonce, tag)
#[test]
fn adv_id_vector() {
    use batman_proto::kdf;
    let v = vectors();
    let k = kdf::adv_owner(&seed("adv_owner_key"), DEVICE_ID);
    let n: [u8; 3] = h(&v["adv_id"]["nonce"]).try_into().expect("a 3-byte nonce");
    let t = kdf::adv_id_tag(&k, &n);
    assert_eq!(t.to_vec(), h(&v["adv_id"]["tag"]));
    assert_eq!(u64::from(kdf::ADV_CID), v["adv_id"]["cid"].as_u64().unwrap());
    let mut ad = vec![0x09, 0xff];
    ad.extend(kdf::ADV_CID.to_le_bytes());
    ad.extend(n);
    ad.extend(t);
    assert_eq!(ad, h(&v["adv_id"]["ad"]));
    // negative: another nonce, or another node's key, must NOT give the vector's tag
    assert_ne!(kdf::adv_id_tag(&k, &[n[0], n[1], n[2] ^ 1]).to_vec(), h(&v["adv_id"]["tag"]));
    assert_ne!(kdf::adv_id_tag(&kdf::adv_owner(&seed("adv_owner_key"), "0123a5f0c3e1b74def"), &n).to_vec(), h(&v["adv_id"]["tag"]));
}

#[test]
fn psk_replay_vector() {
    use batman_proto::kdf;
    let v = vectors();
    let z: [u8; 32] = h(&v["psk_replay"]["ecdh_z"]).try_into().unwrap();
    // the vector's info is label ‖ device_id: check our construction gives the same bytes
    let mut info = kdf::LABEL_PSK_REPLAY.to_vec();
    info.extend(DEVICE_ID.as_bytes());
    assert_eq!(info, h(&v["psk_replay"]["info"]));
    assert_eq!(kdf::psk_replay(&z, DEVICE_ID).to_vec(), h(&v["psk_replay"]["psk_replay"]));
    let mut z2 = z;
    z2[31] ^= 1;
    assert_ne!(kdf::psk_replay(&z2, DEVICE_ID).to_vec(), h(&v["psk_replay"]["psk_replay"]));
}

// ---- noise: the phone's ephemeral from keys.phone_ephemeral_priv; msg1 byte-exact, msg2 from the node decrypts to the
// node_cert, the handshake hash and the first transport message match
fn eph(v: &J) -> [u8; 32] {
    h(&v["keys"]["phone_ephemeral_priv"]).try_into().unwrap()
}

/// resolves "group.key" references the vectors use for psk / payload fields
fn by_ref(v: &J, r: &str) -> Vec<u8> {
    let (g, k) = r.split_once('.').unwrap();
    h(&v[g][k])
}

fn run_noise(v: &J, group: &str, mode: noise::Mode, device_id: Option<&str>) {
    let g = &v[group];
    let psk: Option<[u8; 32]> = g.get("psk").map(|r| by_ref(v, r.as_str().unwrap()).try_into().unwrap());
    assert_eq!(noise::prologue(mode, device_id), h(&g["prologue"]), "{group}: prologue");
    let mut ini = noise::Initiator::with_fixed_ephemeral_for_vectors(mode, device_id, psk.as_ref(), &eph(v)).unwrap();
    assert_eq!(ini.msg1().unwrap(), h(&g["msg1"]), "{group}: msg1");
    let (payload, mut s) = ini.read_msg2(&h(&g["msg2"])).unwrap();
    assert_eq!(payload, h(&v["node_cert"]["cbor"]), "{group}: msg2 payload = node_cert");
    assert_eq!(s.h.to_vec(), h(&g["handshake_hash"]), "{group}: handshake hash");
    let req = h(&v["noise_nx"]["first_transport_plaintext"]);
    assert_eq!(s.encrypt(&req).unwrap(), h(&g["first_transport_message"]), "{group}: first transport message");
}

use batman_proto::noise;

#[test]
fn noise_nx_vector() {
    run_noise(&vectors(), "noise_nx", noise::Mode::Nx, Some(DEVICE_ID));
}

#[test]
fn noise_nxpsk0_owner_vector() {
    run_noise(&vectors(), "noise_nxpsk0_owner", noise::Mode::NxPsk0, None);
}

#[test]
fn noise_nxpsk0_replay_vector() {
    run_noise(&vectors(), "noise_nxpsk0_replay", noise::Mode::NxPsk0, None);
}

/// Negatives (design §5.0): a wrong PSK, a mode mismatch or a different device id in the prologue leaves msg2
/// undecryptable — the phone sees Msg2NotDecryptable, never a payload.
#[test]
fn noise_mismatches_do_not_decrypt() {
    let v = vectors();
    let e = eph(&v);
    let owner_psk: [u8; 32] = by_ref(&v, "hkdf.psk_owner").try_into().unwrap();
    let replay_psk: [u8; 32] = by_ref(&v, "psk_replay.psk_replay").try_into().unwrap();
    // owner msg2 read with the replay PSK
    let mut i = noise::Initiator::with_fixed_ephemeral_for_vectors(noise::Mode::NxPsk0, None, Some(&replay_psk), &e).unwrap();
    i.msg1().unwrap();
    assert_eq!(i.read_msg2(&h(&v["noise_nxpsk0_owner"]["msg2"])).err(), Some(noise::Error::Msg2NotDecryptable));
    // NX msg2 read as NXpsk0 (mode mismatch)
    let mut i = noise::Initiator::with_fixed_ephemeral_for_vectors(noise::Mode::NxPsk0, None, Some(&owner_psk), &e).unwrap();
    i.msg1().unwrap();
    assert_eq!(i.read_msg2(&h(&v["noise_nx"]["msg2"])).err(), Some(noise::Error::Msg2NotDecryptable));
    // NX with another device id in the prologue (a neighbour's unclaimed node answers with a real msg2 we cannot read)
    let mut i = noise::Initiator::with_fixed_ephemeral_for_vectors(noise::Mode::Nx, Some("0123a5f0c3e1b74def"), None, &e).unwrap();
    i.msg1().unwrap();
    assert_eq!(i.read_msg2(&h(&v["noise_nx"]["msg2"])).err(), Some(noise::Error::Msg2NotDecryptable));
    // fake msg2 (§fake_msg2_rule): same length as the real one, fresh ephemeral + random bytes -> does not decrypt
    let rule = &v["fake_msg2_rule"];
    let len = rule["length_equals_real_msg2"].as_u64().unwrap() as usize;
    assert_eq!(h(&v["noise_nxpsk0_owner"]["msg2"]).len(), len);
    let mut fake = h(&rule["fake_e_pub"]);
    fake.extend((0..len - fake.len()).map(|i| (i * 31 % 251) as u8));
    let mut i = noise::Initiator::with_fixed_ephemeral_for_vectors(noise::Mode::NxPsk0, None, Some(&owner_psk), &e).unwrap();
    i.msg1().unwrap();
    assert_eq!(i.read_msg2(&fake).err(), Some(noise::Error::Msg2NotDecryptable));
    // msg1 lengths: 32 B NX, 48 B NXpsk0 (what the node's length check keys on, noise.go:84)
    assert_eq!(h(&v["noise_nx"]["msg1"]).len(), 32);
    assert_eq!(h(&v["noise_nxpsk0_owner"]["msg1"]).len(), 48);
}

// ---- nodecert (design §5.1 step 2, §6, §8.2): the vector node_cert (DAC signed by the test root) through the common
// checks and pinning; one mutation per check must be refused with that check's error; the dev TOFU rule on
// identity_file (accepted) and its forged certificate (refused); first contact under both build policies.
use batman_proto::nodecert;

fn rs(v: &J) -> [u8; 32] {
    h(&v["keys"]["s_node_pub"]).try_into().unwrap()
}

// ---- node_cert v2 (#255 impl §3; docs/design/255-proto-v2-trace.md P20-P29) ------------------------------------------

/// the v2 form `tag` ("file" / "chip"): its node_cert and the certificate inside
fn v2nc(v: &J, tag: &str) -> (Vec<u8>, Vec<u8>) {
    (h(&v["v2"][tag]["node_cert"]), h(&v["v2"][tag]["cert_der"]))
}

/// The test fixtures' keys and builders reproduce the vectors (a wrong constant in support/v2node.rs fails here).
#[test]
fn v2_fixture_keys_match_the_vectors() {
    let v = vectors();
    assert_eq!(v2node::pub_of(v2node::DEV_NODE_PRIV), h(&v["v2"]["file"]["dac_pub"]));
    assert_eq!(v2node::pub_of(v2node::DEV_NODE_PRIV), h(&v["identity_file"]["dac_pub"]));
    assert_eq!(v2node::pub_of(v2node::CHIP_SLOT0_PRIV), h(&v["v2"]["chip"]["slot0_pub"]));
    assert_eq!(v2node::pub_of(v2node::CHIP_SLOT1_PRIV), h(&v["v2"]["chip"]["slot1_pub"]));
    assert_eq!(v2node::file_node_cert(&v, rs(&v).to_vec()), h(&v["v2"]["file"]["node_cert"]));
    assert_eq!(v2node::chip_node_cert(&v, rs(&v).to_vec()), h(&v["v2"]["chip"]["node_cert"]));
    assert_eq!(v["v2"]["file"]["device_id"], v["identity_file"]["device_id"]);
}

/// P20: the file form. Pinned, so it verifies in both builds.
#[test]
fn v2_file_form_verifies() {
    let v = vectors();
    let (nc, der) = v2nc(&v, "file");
    let got = nodecert::verify_pinned(&nc, &rs(&v), &der).expect("the file form verifies against its pinned certificate");
    assert_eq!(got.device_id, v["v2"]["file"]["device_id"].as_str().unwrap());
    assert_eq!(got.dac_der, der);
    assert_eq!(got.dac_pub.to_vec(), h(&v["v2"]["file"]["dac_pub"]));
    assert_eq!(got.ecdh_pub.to_vec(), h(&v["v2"]["file"]["ecdh_pub"]));
    assert_eq!(got.claim_sn.to_vec(), h(&v["v2"]["file"]["claim"]["claim_sn"]));
    assert_eq!(nodecert::hex_lower(&got.claim_sn), got.device_id, "file form: the claim serial is the node id");
    assert_eq!(got.proof_pub.to_vec(), h(&v["v2"]["file"]["id_prove"]["proof_pub"]));
    assert_eq!(got.proof_pub, got.dac_pub, "file form: the certificate key proves");
    assert!(!got.chip);
}

/// P21: the chip form (a dev build has the root). The claim serial is the CHIP's, the proof key is slot 0, the ECDH
/// key slot 2, the identity key slot 1.
#[cfg(feature = "dev-trust")]
#[test]
fn v2_chip_form_verifies() {
    let v = vectors();
    let c = &v["v2"]["chip"];
    let (nc, der) = v2nc(&v, "chip");
    assert!(der.len() <= 416);
    let got = nodecert::verify_pinned(&nc, &rs(&v), &der).expect("the chip form verifies against its pinned certificate");
    assert_eq!(got.device_id, c["device_id"].as_str().unwrap());
    assert_eq!(got.dac_pub.to_vec(), h(&c["slot1_pub"]));
    assert_eq!(got.ecdh_pub.to_vec(), h(&c["slot2_pub"]));
    assert_eq!(got.ecdh_pub.to_vec(), h(&c["ecdh_pub"]));
    assert_eq!(got.proof_pub.to_vec(), h(&c["slot0_pub"]));
    assert_eq!(got.claim_sn.to_vec(), h(&c["chip_sn"]));
    assert_ne!(nodecert::hex_lower(&got.claim_sn), got.device_id, "chip form: the chip serial is not the node id");
    assert!(got.chip);
    let fc = nodecert::verify_first_contact(&nc, &rs(&v), &got.device_id).expect("first contact accepts the dev root's certificate");
    assert_eq!(fc, got);
    assert_eq!(nodecert::verify_offline(&nc), Ok(got));
}

/// which class of refusal an error is (the vectors' `reason`)
fn reason_of(e: &nodecert::Error) -> &'static str {
    use nodecert::Error as E;
    match e {
        E::Malformed(_) => "fields",
        E::StaticMismatch => "static",
        E::SigEcdh => "sig-ecdh",
        E::SnMismatch | E::DevRule("CN is not dev:<device_id>") | E::DevRule("device_id is not SHA-256(DAC pub)[:9]") => "sn",
        E::DevRule(_) | E::RootSignature => "root-signature",
        E::Profile(_) => "profile",
        E::Untrusted => "untrusted",
        E::DeviceIdMismatch | E::NotPinned | E::Proof(_) => "other",
    }
}

/// P22: every node_cert a verifier must refuse is refused, for the reason the vector names. A field build has no
/// root: a chip-form one with the right key set and static is Untrusted there before its certificate is looked at.
/// Negative controls (mutants, never committed): each check removed from nodecert.rs turns its class's vectors into
/// passes (recorded in the PR).
#[test]
fn v2_every_negative_is_refused_for_its_reason() {
    let v = vectors();
    let neg = v["v2"]["negative"].as_array().unwrap();
    assert!(neg.len() >= 22, "only {} negative vectors", neg.len());
    let mut seen = std::collections::BTreeSet::new();
    for n in neg {
        let (name, want) = (n["name"].as_str().unwrap(), n["reason"].as_str().unwrap());
        let nc = h(&n["node_cert"]);
        let m = cbor::decode(&nc).unwrap();
        // pinned to the very certificate it carries: NotPinned can never be the reason
        let der = match m.get(1) {
            Some(cbor::Value::Array(a)) if !a.is_empty() => a[0].as_bytes().unwrap_or_default().to_vec(),
            _ => vec![],
        };
        let chip_form = matches!(&m, cbor::Value::Map(e) if e.len() == 3);
        let got = nodecert::verify_pinned(&nc, &rs(&v), &der).expect_err(name);
        let got = reason_of(&got);
        let field_untrusted = !nodecert::DEV_TRUST && chip_form && matches!(want, "profile" | "root-signature" | "sn") && got == "untrusted";
        assert!(got == want || field_untrusted, "{name}: refused as {got}, the vector says {want}");
        assert!(nodecert::verify_offline(&nc).is_err() || want == "static", "{name}: accepted offline");
        seen.insert(want);
    }
    assert_eq!(seen.into_iter().collect::<Vec<_>>(), ["fields", "profile", "root-signature", "sig-ecdh", "sn", "static"]);
}

/// P23 (trace D7): the 7-key v1 node_cert is refused.
#[test]
fn v1_node_cert_is_refused() {
    let v = vectors();
    let cert = h(&v["node_cert"]["cbor"]);
    let dac = h(&v["keys"]["dac_cert_der"]);
    assert!(matches!(nodecert::verify_pinned(&cert, &rs(&v), &dac), Err(nodecert::Error::Malformed(_))));
    assert!(matches!(nodecert::verify_first_contact(&cert, &rs(&v), DEVICE_ID), Err(nodecert::Error::Malformed(_))));
    assert!(matches!(nodecert::verify_offline(&cert), Err(nodecert::Error::Malformed(_))));
}

/// P26: a valid node_cert that is not the pinned one.
#[test]
fn v2_pinned_refuses_another_certificate() {
    let v = vectors();
    let (file, file_der) = v2nc(&v, "file");
    let (chip, chip_der) = v2nc(&v, "chip");
    assert_eq!(nodecert::verify_pinned(&file, &rs(&v), &chip_der).err(), Some(nodecert::Error::NotPinned));
    assert_eq!(nodecert::verify_pinned(&file, &rs(&v), &h(&v["identity_file"]["forged_dev_cert_der"])).err(), Some(nodecert::Error::NotPinned));
    if nodecert::DEV_TRUST {
        assert_eq!(nodecert::verify_pinned(&chip, &rs(&v), &file_der).err(), Some(nodecert::Error::NotPinned));
    } else {
        // trace D6: no root in a field build -> a chip certificate is Untrusted even when pinned
        assert_eq!(nodecert::verify_pinned(&chip, &rs(&v), &chip_der).err(), Some(nodecert::Error::Untrusted));
    }
}

/// P29: the chip certificate must be the profile byte for byte. Each mutation keeps the structure readable, so only
/// the template comparison (or the outer length) can refuse it. Negative control (mutant, never committed): chip_cert
/// without the `chip_tbs(..) != raw.tbs` comparison -> the string-type and validity cases end as RootSignature.
#[cfg(feature = "dev-trust")]
#[test]
fn v2_chip_cert_must_be_the_profile_byte_for_byte() {
    let v = vectors();
    let (_, der) = v2nc(&v, "chip");
    let nc_with = |d: Vec<u8>| v2node_nc(&v, d);
    let profile = |d: Vec<u8>, what: &str| {
        let e = nodecert::verify_pinned(&nc_with(d.clone()), &rs(&v), &d).expect_err(what);
        assert!(matches!(e, nodecert::Error::Profile(_)), "{what}: {e:?}");
    };
    // a byte after the certificate
    let mut d = der.clone();
    d.push(0);
    profile(d, "trailing byte");
    // the issuer CN as UTF8String instead of PrintableString (offset 46: tag of the issuer's CN value)
    assert_eq!(der[46], 0x13);
    let mut d = der.clone();
    d[46] = 0x0c;
    profile(d, "issuer CN as UTF8String");
    // notAfter one second earlier: ...235958Z (the last digit before 'Z' of the GeneralizedTime at offset 66)
    assert_eq!(&der[68..83], b"99991231235959Z");
    let mut d = der.clone();
    d[81] = b'8';
    profile(d, "another notAfter");
    // the subject CN names another id (one hex digit changed)
    assert_eq!(&der[96..99], b"se:");
    let mut d = der.clone();
    d[99] = if d[99] == b'0' { b'1' } else { b'0' };
    profile(d, "subject CN of another id");
    // version 2 instead of 3
    assert_eq!(&der[8..13], &[0xa0, 0x03, 0x02, 0x01, 0x02]);
    let mut d = der.clone();
    d[12] = 1;
    profile(d, "not version 3");
    // 417 bytes: longer than the chip's slot
    profile(vec![0x30; 417], "longer than slot 8");
}

/// a chip-form node_cert around the certificate `der` (the vector's s_node and node id)
#[cfg(feature = "dev-trust")]
fn v2node_nc(v: &J, der: Vec<u8>) -> Vec<u8> {
    use cbor::Value as V;
    cbor::encode(&V::Map(vec![
        (V::Uint(1), V::Array(vec![V::Bytes(der)])),
        (V::Uint(2), V::Bytes(rs(v).to_vec())),
        (V::Uint(7), V::Bytes(hex::decode(v["v2"]["chip"]["device_id"].as_str().unwrap()).unwrap())),
    ]))
}

/// id/prove at the verifier (P32-P35): the vector signature verifies over the vector connection's h under the key the
/// certificate gives; the high-s form, a signature of another connection, the other form's signature, a short one and
/// an answer with another shape are refused. Negative controls: verify_proof without the low-s check accepts
/// `negative_high_s`; with proof_pub = dac_pub for the chip form it refuses the chip vector.
#[test]
fn v2_id_prove_vectors() {
    use batman_proto::envelope::Outcome;
    use cbor::Value as V;
    let v = vectors();
    let forms: &[&str] = if nodecert::DEV_TRUST { &["file", "chip"] } else { &["file"] };
    for tag in forms {
        let f = &v["v2"][*tag];
        let (nc, der) = v2nc(&v, tag);
        let ver = nodecert::verify_pinned(&nc, &rs(&v), &der).unwrap();
        let hh: [u8; 32] = h(&f["handshake_hash"]).try_into().unwrap();
        let p = &f["id_prove"];
        let mut input = nodecert::LABEL_SESSION.to_vec();
        input.extend(hh);
        assert_eq!(input, h(&p["sig_input"]), "{tag}: the signed bytes");
        assert_eq!(v["v2"]["label_session"].as_str().unwrap().as_bytes(), nodecert::LABEL_SESSION);
        assert_eq!(nodecert::verify_proof(&ver, &hh, &h(&p["sig"])), Ok(()), "{tag}");
        let body = cbor::decode(&h(&p["response_body"])).unwrap();
        assert_eq!(nodecert::check_proof_answer(&ver, &hh, &Outcome::Ok(body.clone())), Ok(()), "{tag}");
        let bad = |sig: Vec<u8>, what: &str| assert!(matches!(nodecert::verify_proof(&ver, &hh, &sig), Err(nodecert::Error::Proof(_))), "{tag}: {what}");
        bad(h(&p["negative_high_s"]), "high-s");
        bad(h(&p["negative_other_connection"]), "another connection's signature");
        bad(h(&p["sig"])[..63].to_vec(), "63 bytes");
        bad(vec![0; 64], "zeros");
        let other = if *tag == "file" { "chip" } else { "file" };
        bad(h(&v["v2"][other]["id_prove"]["sig"]), "the other form's signature");
        let mut other_h = hh;
        other_h[31] ^= 1;
        assert!(nodecert::verify_proof(&ver, &other_h, &h(&p["sig"])).is_err(), "{tag}: another h");
        // the answer's shape
        let sig = V::Bytes(h(&p["sig"]));
        for (b, what) in [
            (V::Map(vec![(V::Uint(2), sig.clone())]), "another key"),
            (V::Map(vec![]), "empty"),
        ] {
            assert!(matches!(nodecert::check_proof_answer(&ver, &hh, &Outcome::Ok(b)), Err(nodecert::Error::Proof(_))), "{tag}: {what}");
        }
        // a response map may grow (CDDL `* uint => any`): an extra key is not looked at
        let more = V::Map(vec![(V::Uint(1), sig.clone()), (V::Uint(2), V::Uint(0))]);
        assert_eq!(nodecert::check_proof_answer(&ver, &hh, &Outcome::Ok(more)), Ok(()), "{tag}: an extra key");
        let refused = Outcome::Err { code: 3, detail: V::Map(vec![]) };
        assert!(matches!(nodecert::check_proof_answer(&ver, &hh, &refused), Err(nodecert::Error::Proof(_))), "{tag}: refused");
    }
}

/// P30: after msg2 the first transport message is the id/prove request, byte for byte (the Noise ephemeral is fixed
/// in tests), and it is request 1 of the connection — what all three flows send first (their own tests show the node
/// receives id/prove before anything else).
#[test]
fn v2_first_transport_message_is_id_prove() {
    use batman_proto::conn::Conn;
    let v = vectors();
    let e = eph(&v);
    for tag in ["file", "chip"] {
        let f = &v["v2"][tag];
        let id = f["device_id"].as_str().unwrap();
        let mut i = noise::Initiator::with_fixed_ephemeral_for_vectors(noise::Mode::Nx, Some(id), None, &e).unwrap();
        assert_eq!(i.msg1().unwrap(), h(&f["msg1"]), "{tag}: msg1");
        let msg2 = h(&f["msg2"]);
        assert_eq!(msg2.len() as u64, f["msg2_len"].as_u64().unwrap());
        assert_eq!(msg2.len() as u64, v["v2"]["fake_msg2_len"][tag].as_u64().unwrap(), "{tag}: the fake msg2 has this length");
        let (payload, s) = i.read_msg2(&msg2).unwrap();
        assert_eq!(payload, h(&f["node_cert"]), "{tag}: msg2's payload is the node_cert");
        assert_eq!(s.rs, rs(&v));
        let mut c = Conn::new(s, 4096);
        assert_eq!(c.h().to_vec(), h(&f["handshake_hash"]), "{tag}: h");
        assert_eq!(sig::request(1, nodecert::PROVE, cbor::Value::Map(vec![])), h(&f["id_prove"]["request"]), "{tag}: the request");
        let (n, frames) = c.request(nodecert::PROVE, cbor::Value::Map(vec![])).unwrap();
        assert_eq!(n, 1, "{tag}: the connection's first request");
        let mut rx = frame::Reassembler::new(4096, 8192);
        let mut msg = None;
        for fr in &frames {
            msg = rx.push(fr).unwrap().or(msg);
        }
        assert_eq!(msg.unwrap(), h(&f["id_prove"]["first_transport_message"]), "{tag}: the first transport message");
    }
}

/// P36 / P37: the claim response is over `claim_sn` — the node id for a file node, the CHIP's serial for a chip node
/// (the node id there gives another response, which a chip refuses).
#[test]
fn v2_claim_response_uses_the_claim_serial() {
    let v = vectors();
    let k: [u8; 32] = h(&v["keys"]["claim_secret"]).try_into().unwrap();
    let owner: [u8; 65] = h(&v["keys"]["owner_sign_pub"]).try_into().unwrap();
    let forms: &[&str] = if nodecert::DEV_TRUST { &["file", "chip"] } else { &["file"] };
    for tag in forms {
        let f = &v["v2"][*tag];
        let (nc, der) = v2nc(&v, tag);
        let ver = nodecert::verify_pinned(&nc, &rs(&v), &der).unwrap();
        let nonce: [u8; 32] = h(&f["claim"]["nonce"]).try_into().unwrap();
        let hh: [u8; 32] = h(&f["handshake_hash"]).try_into().unwrap();
        assert_eq!(claim::response(&k, &nonce, &hh, &ver.dac_der, &owner, &ver.claim_sn).to_vec(), h(&f["claim"]["response"]), "{tag}");
        if *tag == "chip" {
            let id: [u8; 9] = hex::decode(&ver.device_id).unwrap().try_into().unwrap();
            let over_id = claim::response(&k, &nonce, &hh, &ver.dac_der, &owner, &id).to_vec();
            assert_eq!(over_id, h(&f["claim"]["negative_response_over_node_id"]));
            assert_ne!(over_id, h(&f["claim"]["response"]));
        }
    }
}

/// first contact (claim path): a node_cert whose s_node is not the handshake's remote static is refused with
/// StaticMismatch in both builds and for both forms — the static check comes before the form's, the device_id and the
/// trust checks. Negative control (mutant, never committed): verify_first_contact calling `common(node_cert, None)`
/// -> Untrusted (field build) / Ok (dev build) instead.
#[test]
fn node_cert_first_contact_other_static_is_refused() {
    let v = vectors();
    let mut other_rs = rs(&v);
    other_rs[0] ^= 1;
    for tag in ["file", "chip"] {
        let id = v["v2"][tag]["device_id"].as_str().unwrap();
        assert_eq!(nodecert::verify_first_contact(&v2nc(&v, tag).0, &other_rs, id).err(), Some(nodecert::Error::StaticMismatch), "{tag}");
    }
}

/// a node_cert as a bench node without a chip sends it (v2 file form: self-signed dev: certificate)
#[cfg(feature = "dev-trust")]
fn dev_node_cert(v: &J) -> Vec<u8> {
    v2node::file_node_cert(v, rs(v).to_vec())
}

#[test]
fn identity_file_dev_rule() {
    let v = vectors();
    let id = v["identity_file"]["device_id"].as_str().unwrap();
    let pub65: [u8; 65] = h(&v["identity_file"]["dac_pub"]).try_into().unwrap();
    let good = nodecert::parse(&h(&v["identity_file"]["dev_cert_der"])).unwrap();
    assert_eq!(nodecert::dev_rule(&good, &pub65, id), Ok(()));
    // the forged certificate: same CN / serialNumber, the stranger's own key -> its key does not hash to the id
    let forged = nodecert::parse(&h(&v["identity_file"]["forged_dev_cert_der"])).unwrap();
    let forged_pub: [u8; 65] = forged
        .tbs_certificate()
        .subject_public_key_info()
        .subject_public_key
        .raw_bytes()
        .try_into()
        .unwrap();
    assert!(matches!(nodecert::dev_rule(&forged, &forged_pub, id), Err(nodecert::Error::DevRule(_))));
    // the right key but the forged certificate's signature (not self-signed by that key)
    assert!(matches!(nodecert::dev_rule(&forged, &pub65, id), Err(nodecert::Error::DevRule(_))));
}

/// dev build (`--features dev-trust`): first contact accepts a bench node of either form, refuses the forged
/// certificate and the wrong QR
#[cfg(feature = "dev-trust")]
#[test]
fn first_contact_dev_build_accepts_dev_tofu() {
    assert!(nodecert::DEV_TRUST);
    let v = vectors();
    let id = v["identity_file"]["device_id"].as_str().unwrap();
    let cert = dev_node_cert(&v);
    let ok = nodecert::verify_first_contact(&cert, &rs(&v), id).expect("dev TOFU accepts");
    assert_eq!(ok.device_id, id);
    assert_eq!(nodecert::verify_offline(&cert), Ok(ok));
    // the forged certificate in the chain (same name, stranger's key): its key does not hash to the id
    let mut m = cbor::decode(&cert).unwrap();
    if let cbor::Value::Map(entries) = &mut m {
        entries[0].1 = cbor::Value::Array(vec![cbor::Value::Bytes(h(&v["identity_file"]["forged_dev_cert_der"]))]);
    }
    let forged = cbor::encode(&m);
    assert!(matches!(nodecert::verify_first_contact(&forged, &rs(&v), id), Err(nodecert::Error::DevRule(_))));
    // the wrong QR, for both forms
    assert_eq!(nodecert::verify_first_contact(&cert, &rs(&v), DEVICE_ID).err(), Some(nodecert::Error::DeviceIdMismatch));
    let chip = h(&v["v2"]["chip"]["node_cert"]);
    assert_eq!(nodecert::verify_first_contact(&chip, &rs(&v), id).err(), Some(nodecert::Error::DeviceIdMismatch));
}

/// field build (default features): both forms are refused on first contact and offline — the build cannot be told
/// otherwise (P24)
#[cfg(not(feature = "dev-trust"))]
#[test]
fn first_contact_field_build_refuses_dev_certificates() {
    assert!(!nodecert::DEV_TRUST);
    let v = vectors();
    for tag in ["file", "chip"] {
        let id = v["v2"][tag]["device_id"].as_str().unwrap();
        let nc = h(&v["v2"][tag]["node_cert"]);
        assert_eq!(nodecert::verify_first_contact(&nc, &rs(&v), id).err(), Some(nodecert::Error::Untrusted), "{tag}");
        assert_eq!(nodecert::verify_offline(&nc).err(), Some(nodecert::Error::Untrusted), "{tag}");
    }
}

// ---- claim / signature inputs: built byte-exact; the vectors' signatures verify under the vector public keys over the
// bytes WE built (so the input really is what the owner key signs); low-s / DER handling for the Keystore's output
use batman_proto::{claim, sig};

fn a32(v: &J) -> [u8; 32] {
    h(v).try_into().unwrap()
}
fn a65(v: &J) -> [u8; 65] {
    h(v).try_into().unwrap()
}
fn sn() -> [u8; 9] {
    hex::decode(DEVICE_ID).unwrap().try_into().unwrap()
}
fn es256_ok(pub65: &[u8], msg: &[u8], sig64: &[u8]) -> bool {
    use p256::ecdsa::signature::Verifier;
    let vk = p256::ecdsa::VerifyingKey::from_sec1_bytes(pub65).unwrap();
    vk.verify(msg, &p256::ecdsa::Signature::from_slice(sig64).unwrap()).is_ok()
}

#[test]
fn claim_checkmac_vector() {
    let v = vectors();
    let c = &v["claim_checkmac"];
    let k: [u8; 32] = seed("claim_secret").try_into().unwrap();
    let hh = a32(&v["noise_nx"]["handshake_hash"]);
    let dac = h(&v["keys"]["dac_cert_der"]);
    let owner = a65(&v["keys"]["owner_sign_pub"]);
    let chal = claim::client_chal(&a32(&c["nonce"]), &hh, &dac, &owner);
    assert_eq!(chal.to_vec(), h(&c["client_chal"]));
    assert_eq!(claim::OTHER_DATA.to_vec(), h(&c["other_data"]));
    assert_eq!(claim::checkmac_input(&k, &chal, &sn()).to_vec(), h(&c["checkmac_input_88B"]));
    assert_eq!(claim::response(&k, &a32(&c["nonce"]), &hh, &dac, &owner, &sn()).to_vec(), h(&c["response"]));
    // negatives: another session's h, another K, another owner key -> another response
    let other_h = a32(&v["noise_nxpsk0_owner"]["handshake_hash"]);
    assert_ne!(claim::response(&k, &a32(&c["nonce"]), &other_h, &dac, &owner, &sn()).to_vec(), h(&c["response"]));
    let mut k2 = k;
    k2[0] ^= 1;
    assert_ne!(claim::response(&k2, &a32(&c["nonce"]), &hh, &dac, &owner, &sn()).to_vec(), h(&c["response"]));
    assert_ne!(
        claim::response(&k, &a32(&c["nonce"]), &hh, &dac, &a65(&v["keys"]["admin_pub"]), &sn()).to_vec(),
        h(&c["response"])
    );
}

#[test]
fn owner_enc_and_auth_owner_vectors() {
    let v = vectors();
    let owner = a65(&v["keys"]["owner_sign_pub"]);
    let enc_in = sig::owner_enc_input(&a65(&v["keys"]["owner_enc_pub"]));
    assert_eq!(enc_in, h(&v["owner_enc"]["sig_enc_input"]));
    assert!(es256_ok(&owner, &enc_in, &h(&v["owner_enc"]["sig_enc"])));
    let a = &v["auth_owner"];
    assert_eq!(sig::owner_key_id(&owner).to_vec(), h(&a["owner_key_id"]));
    let hh = a32(&v["noise_nxpsk0_owner"]["handshake_hash"]);
    let ai = sig::auth_owner_input(&hh, &owner);
    assert_eq!(ai, h(&a["input"]));
    assert!(es256_ok(&owner, &ai, &h(&a["sig"])));
    // the auth signature does not verify over another session's h (channel binding)
    let other = sig::auth_owner_input(&a32(&v["noise_nx"]["handshake_hash"]), &owner);
    assert!(!es256_ok(&owner, &other, &h(&a["sig"])));
}

#[test]
fn op_nonce_vector() {
    let v = vectors();
    assert_eq!(sig::request(2, "op/nonce", cbor::Value::Map(vec![])), h(&v["op_nonce"]["request"]));
    let r = cbor::decode(&h(&v["op_nonce"]["response"])).unwrap();
    let nonce = r.get(3).and_then(|b| b.get(1)).and_then(|n| n.as_bytes()).unwrap();
    assert_eq!(nonce.to_vec(), h(&v["owner_op"]["nonce_helper"]));
}

#[test]
fn owner_op_network_join_vector() {
    let v = vectors();
    let o = &v["owner_op"];
    let req = cbor::decode(&h(&o["request_network_join"])).unwrap();
    assert_eq!(req.get(2).and_then(|t| t.as_text()), Some("network/join"));
    // the body without key 31, re-encoded deterministically, gives the vector's args_hash
    let body = req.get(3).unwrap();
    let cbor::Value::Map(entries) = body else { panic!("body is not a map") };
    let without: Vec<_> = entries.iter().filter(|(k, _)| *k != cbor::Value::Uint(31)).cloned().collect();
    let body_wo = cbor::Value::Map(without);
    assert_eq!(sig::args_hash(&body_wo).unwrap().to_vec(), h(&o["args_hash"]));
    let hh = a32(&v["noise_nxpsk0_owner"]["handshake_hash"]);
    let input = sig::owner_op_input(&hh, &a32(&o["nonce_helper"]), "network/join", &body_wo).unwrap();
    assert_eq!(input, h(&o["input"]));
    assert!(es256_ok(&h(&v["keys"]["owner_sign_pub"]), &input, &h(&o["sig"])));
    // the vector request's key 31 is exactly {1: verb, 2: sig}
    let op = body.get(31).unwrap();
    assert_eq!(op.get(1).and_then(|t| t.as_text()), Some("network/join"));
    assert_eq!(op.get(2).and_then(|s| s.as_bytes()).map(|s| s.to_vec()), Some(h(&o["sig"])));
    // the type-mismatch vector cannot be produced by owner_op_request: there, type != op verb
    let mm = cbor::decode(&h(&o["request_type_mismatch"])).unwrap();
    let mm_type = mm.get(2).and_then(|t| t.as_text()).unwrap();
    let mm_verb = mm.get(3).and_then(|b| b.get(31)).and_then(|op| op.get(1)).and_then(|t| t.as_text()).unwrap();
    assert_ne!(mm_type, mm_verb);
    // a body that already has key 31 is refused
    assert_eq!(sig::args_hash(body).err(), Some(sig::Error::BodyHasOwnerOp));
}

#[test]
fn claim_replay_vector_byte_exact() {
    let v = vectors();
    let c = &v["claim_replay"];
    let k: [u8; 32] = seed("claim_secret").try_into().unwrap();
    let hh = a32(&v["noise_nxpsk0_replay"]["handshake_hash"]);
    let dac = h(&v["keys"]["dac_cert_der"]);
    let owner = a65(&v["keys"]["owner_sign_pub"]);
    assert_eq!(claim::client_chal(&a32(&c["nonce"]), &hh, &dac, &owner).to_vec(), h(&c["client_chal"]));
    let resp = claim::response(&k, &a32(&c["nonce"]), &hh, &dac, &owner, &sn());
    assert_eq!(resp.to_vec(), h(&c["response"]));
    let body = cbor::Value::Map(vec![(cbor::Value::Uint(1), cbor::Value::Bytes(resp.to_vec()))]);
    let input = sig::owner_op_input(&hh, &a32(&c["nonce_helper"]), "claim/replay", &body).unwrap();
    assert_eq!(input, h(&c["owner_op_input"]));
    assert!(es256_ok(&owner, &input, &h(&c["owner_op_sig"])));
    let sig64: [u8; 64] = h(&c["owner_op_sig"]).try_into().unwrap();
    assert_eq!(sig::owner_op_request(4, "claim/replay", &body, &sig64).unwrap(), h(&c["request"]));
    // the response: {1: id, 3: {1: owner_tag_key, 2: adv_owner_key, 3: root_password}, 4: 0}
    let r = cbor::decode(&h(&c["response_envelope"])).unwrap();
    assert_eq!(r.get(4).and_then(|x| x.as_uint()), Some(0));
    assert_eq!(r.get(3).and_then(|b| b.get(1)).and_then(|x| x.as_bytes()).map(|x| x.to_vec()), Some(seed("owner_tag_key")));
}

/// n - s for a 32-byte big-endian s (the high-s twin of a low-s signature)
fn n_minus(s: &[u8]) -> [u8; 32] {
    let n = hex::decode("ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551").unwrap();
    let mut out = [0u8; 32];
    let mut borrow = 0i16;
    for i in (0..32).rev() {
        let d = n[i] as i16 - s[i] as i16 - borrow;
        borrow = if d < 0 { 1 } else { 0 };
        out[i] = (d + 256 * borrow) as u8;
    }
    out
}

#[test]
fn low_s_and_der_handling() {
    let v = vectors();
    let low: [u8; 64] = h(&v["auth_owner"]["sig"]).try_into().unwrap();
    assert!(sig::is_low_s(&low), "the vector signature is low-s");
    let mut high = low;
    high[32..].copy_from_slice(&n_minus(&low[32..]));
    assert!(!sig::is_low_s(&high));
    assert_eq!(sig::normalize_raw(&high).unwrap(), low);
    // a DER signature (what Keystore returns), in both forms, comes out as the same raw low-s
    for raw in [low, high] {
        let der = p256::ecdsa::Signature::from_slice(&raw).unwrap().to_der();
        assert_eq!(sig::der_to_raw_low_s(der.as_bytes()).unwrap(), low);
    }
    assert_eq!(sig::der_to_raw_low_s(&[0x30, 0x02, 0x02, 0x00]).err(), Some(sig::Error::BadDer));
}

// ---- cose: payloads built here from gen.py's inputs equal the vector payloads; the Sig_structure we build verifies with
// the vector signature under admin_pub; the assembled Sign1 is byte-exact; net_secrets' ECDH-ES with the fixed ephemeral
// / IV gives the vector z, KDF context, CEK and Enc_structure; the random path decrypts with the node's ECDH key.
use batman_proto::cose;

/// gen.py fixtures (int(seed) mod (n-1) + 1), checked against the vector public keys / z below
const COSE_EPH_PRIV: &str = "9c6f293ecdd80a1d07769a04ee80140c13f73d0c874a0463670881cc1da442ff";
const NODE_ECDH_PRIV: &str = "5fc9a2c8dc0c10edeec4d50654765f2d4aee146880e072d036f584e55bbf3764";

/// the signature inside a vector Sign1 (tag 18 [prot, {}, payload, sig])
fn sign1_sig(raw: &[u8]) -> [u8; 64] {
    match cbor::decode(raw).unwrap() {
        cbor::Value::Tag(18, a) => match *a {
            cbor::Value::Array(x) => x[3].as_bytes().unwrap().try_into().unwrap(),
            _ => panic!("Sign1 is not an array"),
        },
        _ => panic!("not tag 18"),
    }
}

fn net_id() -> [u8; 16] {
    seed("net_id")[..16].try_into().unwrap()
}

#[test]
fn cose_net_config_vector() {
    let v = vectors();
    let c = &v["cose"]["net_config"];
    let admin = a65(&v["keys"]["admin_pub"]);
    let p = cose::net_config_payload(&net_id(), 1, None, "家裡網路", "TW", "batman-test", 40, 4, &[admin]);
    assert_eq!(p, h(&c["payload"]));
    let tbs = cose::sign1_tbs(cose::CT_NETCFG, cose::LABEL_NETCFG, &p);
    assert_eq!(tbs, h(&c["sig_structure"]));
    let s = sign1_sig(&h(&c["sign1"]));
    assert!(es256_ok(&admin, &tbs, &s), "the vector signature verifies over our Sig_structure under admin_pub");
    assert_eq!(cose::sign1(cose::CT_NETCFG, &p, &s), h(&c["sign1"]));
    // another content type / label is another Sig_structure (the admin signature does not carry over)
    assert!(!es256_ok(&admin, &cose::sign1_tbs(cose::CT_MEMBERS, cose::LABEL_MEMBERS, &p), &s));
}

#[test]
fn cose_member_list_vector() {
    let v = vectors();
    let c = &v["cose"]["member_list"];
    let m = cose::Member {
        dac_pub_hash: &a32(&v["keys"]["dac_pub_hash"]),
        ecdh_pub: &a65(&v["keys"]["node_ecdh_pub"]),
        name: "客廳",
        owner_pub: &a65(&v["keys"]["owner_sign_pub"]),
        owner_enc_pub: &a65(&v["keys"]["owner_enc_pub"]),
        mesh_addr: None,
    };
    let p = cose::member_list_payload(&net_id(), 1, None, &[m]);
    assert_eq!(p, h(&c["payload"]));
    let tbs = cose::sign1_tbs(cose::CT_MEMBERS, cose::LABEL_MEMBERS, &p);
    assert_eq!(tbs, h(&c["sig_structure"]));
    let s = sign1_sig(&h(&c["sign1"]));
    assert!(es256_ok(&h(&v["keys"]["admin_pub"]), &tbs, &s));
    assert_eq!(cose::sign1(cose::CT_MEMBERS, &p, &s), h(&c["sign1"]));
}

#[test]
fn cose_net_secrets_vector() {
    let v = vectors();
    let c = &v["cose"]["net_secrets"];
    let node_ecdh = a65(&v["keys"]["node_ecdh_pub"]);
    let dac_hash = a32(&v["keys"]["dac_pub_hash"]);
    let eph: [u8; 32] = hex::decode(COSE_EPH_PRIV).unwrap().try_into().unwrap();
    let iv: [u8; 12] = seed("iv-secrets")[..12].try_into().unwrap();
    let e = cose::encrypt_with_fixed_for_vectors(&h(&c["plaintext"]), cose::LABEL_SECRETS, &node_ecdh, &dac_hash, &net_id(), 1, &eph, &iv)
        .unwrap();
    assert_eq!(e.z.to_vec(), h(&c["ecdh_z"]), "ECDH z (also checks the ephemeral fixture)");
    assert_eq!(e.kdf_context, h(&c["kdf_context"]));
    assert_eq!(e.cek.to_vec(), h(&c["cek"]));
    assert_eq!(e.enc_structure, h(&c["enc_structure"]));
    let p = cose::net_secrets_payload(&net_id(), 1, &dac_hash, &e.object);
    let s = sign1_sig(&h(&c["sign1"]));
    let tbs = cose::sign1_tbs(cose::CT_SECRETS, cose::LABEL_SECRETS, &p);
    assert!(es256_ok(&h(&v["keys"]["admin_pub"]), &tbs, &s));
    assert_eq!(cose::sign1(cose::CT_SECRETS, &p, &s), h(&c["sign1"]), "net_secrets Sign1 byte-exact");
    // another target hash -> another KDF context -> another CEK
    let mut other = dac_hash;
    other[0] ^= 1;
    let e2 = cose::encrypt_with_fixed_for_vectors(&h(&c["plaintext"]), cose::LABEL_SECRETS, &node_ecdh, &other, &net_id(), 1, &eph, &iv)
        .unwrap();
    assert_ne!(e2.cek.to_vec(), h(&c["cek"]));
}

/// The release path (fresh ephemeral + IV): two encryptions differ, and the node's ECDH key decrypts both to the
/// plaintext — the recipient side recomputed here independently of encrypt_inner's code path.
#[test]
fn cose_random_path_decrypts_at_the_node() {
    use chacha20poly1305::aead::{Aead, KeyInit, Payload};
    let v = vectors();
    let node_ecdh = a65(&v["keys"]["node_ecdh_pub"]);
    let node_priv = p256::SecretKey::from_slice(&hex::decode(NODE_ECDH_PRIV).unwrap()).unwrap();
    {
        use p256::elliptic_curve::sec1::ToSec1Point;
        assert_eq!(node_priv.public_key().to_sec1_point(false).as_bytes().to_vec(), node_ecdh.to_vec(), "node-ecdh fixture");
    }
    let dac_hash = a32(&v["keys"]["dac_pub_hash"]);
    let plain = b"{1: sae, 2: net_root} stand-in";
    let mut cts = vec![];
    for _ in 0..2 {
        let e = cose::encrypt_to(plain, cose::LABEL_SECRETS, &node_ecdh, &dac_hash, &net_id(), 1).unwrap();
        let cbor::Value::Tag(96, arr) = &e.object else { panic!("not tag 96") };
        let cbor::Value::Array(a) = arr.as_ref() else { panic!() };
        let iv = a[1].get(5).unwrap().as_bytes().unwrap().to_vec();
        let ct = a[2].as_bytes().unwrap().to_vec();
        // recipient: rebuild the ephemeral public key from the COSE_Key and do ECDH with the node's key
        let cbor::Value::Array(rec) = &a[3] else { panic!() };
        let cbor::Value::Array(r0) = &rec[0] else { panic!() };
        let ck = r0[1].get(0).or_else(|| {
            // the unprotected header key is -1 (Nint(0)); get() only looks up uint keys
            if let cbor::Value::Map(m) = &r0[1] { m.iter().find(|(k, _)| *k == cbor::Value::Nint(0)).map(|(_, v)| v) } else { None }
        });
        let cbor::Value::Map(ckm) = ck.unwrap() else { panic!() };
        let coord = |n: u64| ckm.iter().find(|(k, _)| *k == cbor::Value::Nint(n)).unwrap().1.as_bytes().unwrap().to_vec();
        let mut epk = vec![4u8];
        epk.extend(coord(1));
        epk.extend(coord(2));
        let eph_pub = p256::PublicKey::from_sec1_bytes(&epk).unwrap();
        let z = p256::ecdh::diffie_hellman(node_priv.to_nonzero_scalar(), eph_pub.as_affine());
        assert_eq!(z.raw_secret_bytes().as_slice(), &e.z[..]);
        let cek = batman_proto::kdf::hkdf32(&e.z, &e.kdf_context);
        let pt = chacha20poly1305::ChaCha20Poly1305::new(chacha20poly1305::Key::from_slice(&cek))
            .decrypt(chacha20poly1305::Nonce::from_slice(&iv), Payload { msg: &ct, aad: &e.enc_structure })
            .expect("the node decrypts the release-path ciphertext");
        assert_eq!(pt, plain);
        cts.push((iv, ct));
    }
    assert_ne!(cts[0].1, cts[1].1, "fresh ephemeral each time (different ciphertext)");
    // the IV itself must be fresh too (design §2): a fixed IV would hide behind the fresh ephemeral above
    assert_ne!(cts[0].0, cts[1].0, "fresh IV each time");
    assert_ne!(cts[0].0, vec![0u8; 12]);
}

/// Negative controls (design §8.2 / §8.3): mutated vector encodings must be rejected by the strict decoder.
#[test]
fn mutated_envelopes_are_rejected() {
    let v = vectors();
    let good = h(&v["envelope"]["request_info"]); // a4 00 ... : a 4-entry map
    // non-shortest map head (0xb8 0x04 instead of 0xa4)
    let mut m = vec![0xb8, 0x04];
    m.extend(&good[1..]);
    assert_eq!(cbor::decode(&m), Err(cbor::Error::NotShortest));
    // swap the first two map entries -> unsorted keys: {1: 1, 0: [1, 0], ...}
    let d = cbor::decode(&good).unwrap();
    if let cbor::Value::Map(entries) = d {
        let mut raw = vec![0xa4];
        let enc: Vec<(Vec<u8>, Vec<u8>)> = entries.iter().map(|(k, v)| (cbor::encode(k), cbor::encode(v))).collect();
        for i in [1usize, 0, 2, 3] {
            raw.extend(&enc[i].0);
            raw.extend(&enc[i].1);
        }
        assert_eq!(cbor::decode(&raw), Err(cbor::Error::UnsortedOrDuplicateKey));
    } else {
        panic!("request_info is not a map");
    }
    // trailing byte
    let mut t = good.clone();
    t.push(0x00);
    assert_eq!(cbor::decode(&t), Err(cbor::Error::TrailingBytes));
}

// ---- envelope: chunk_boundary, chunk building, response reader ------------------------------------------------------
use batman_proto::envelope::{self, Outcome};

#[test]
fn chunk_boundary_vector() {
    let v = vectors();
    let c = &v["chunk_boundary"];
    let limit = c["limit_plaintext"].as_u64().unwrap() as usize;
    assert_eq!(limit, c["max_msg"].as_u64().unwrap() as usize - 16);
    // worst case: id 2^32-1, part 65535/65535, an idem key, type network/update
    let (id, verb, idem) = (u32::MAX as u64, "network/update", [0xa5u8; 16]);
    let s = envelope::max_slice(limit, id, verb, Some(&idem), 65535, 65535).unwrap();
    assert_eq!(s as u64, c["max_body_slice"].as_u64().unwrap());
    let at = envelope::chunk_request(id, verb, Some(&idem), &vec![0u8; s], 65535, 65535);
    let over = envelope::chunk_request(id, verb, Some(&idem), &vec![0u8; s + 1], 65535, 65535);
    assert_eq!(at.len() as u64, c["envelope_len_at_max"].as_u64().unwrap());
    assert_eq!(over.len() as u64, c["envelope_len_at_max_plus_1"].as_u64().unwrap());
}

#[test]
fn chunking_vector_rebuilt_byte_exact() {
    let v = vectors();
    for k in ["chunk1", "chunk2"] {
        let b = h(&v["chunking"][k]);
        let c = cbor::decode(&b).unwrap();
        let idem: Option<[u8; 16]> = c.get(7).map(|x| x.as_bytes().unwrap().try_into().unwrap());
        let part = c.get(6).unwrap();
        let rebuilt = envelope::chunk_request(
            c.get(1).and_then(|x| x.as_uint()).unwrap(),
            c.get(2).and_then(|x| x.as_text()).unwrap(),
            idem.as_ref(),
            c.get(3).and_then(|x| x.as_bytes()).unwrap(),
            part.get(1).and_then(|x| x.as_uint()).unwrap(),
            part.get(2).and_then(|x| x.as_uint()).unwrap(),
        );
        assert_eq!(rebuilt, b, "{k}");
    }
}

#[test]
fn split_request_whole_or_chunks_within_limit() {
    let v = vectors();
    let body = cbor::decode(&h(&v["chunking"]["body"])).unwrap();
    let enc = h(&v["chunking"]["body"]);
    // fits: one whole envelope, the same bytes as sig::request
    let one = envelope::split_request(9, "network/join", body.clone(), 65535).unwrap();
    assert_eq!(one, vec![batman_proto::sig::request(9, "network/join", body.clone())]);
    // does not fit: every chunk within max_msg - 16, same id, n = 1..total, the slices join to the encoded body
    for max_msg in [200usize, 256, 300, 512, 700] {
        let cs = envelope::split_request(9, "network/join", body.clone(), max_msg).unwrap();
        assert!(cs.len() >= 2, "{max_msg}");
        let mut joined: Vec<u8> = Vec::new();
        for (i, c) in cs.iter().enumerate() {
            assert!(c.len() <= max_msg - 16, "{max_msg}: chunk {} is {} B", i + 1, c.len());
            let d = cbor::decode(c).unwrap();
            assert_eq!(d.get(1).and_then(|x| x.as_uint()), Some(9));
            assert_eq!(d.get(6).unwrap().get(1).and_then(|x| x.as_uint()), Some(i as u64 + 1));
            assert_eq!(d.get(6).unwrap().get(2).and_then(|x| x.as_uint()), Some(cs.len() as u64));
            assert!(d.get(7).is_none(), "no idem key on P2");
            joined.extend(d.get(3).and_then(|x| x.as_bytes()).unwrap());
        }
        assert_eq!(joined, enc, "{max_msg}");
    }
    assert_eq!(envelope::split_request(9, "network/join", body, 40), Err(envelope::Error::LimitTooSmall));
}

fn resp(pairs: Vec<(u64, cbor::Value)>) -> Vec<u8> {
    cbor::encode(&cbor::Value::Map(pairs.into_iter().map(|(k, v)| (cbor::Value::Uint(k), v)).collect()))
}

#[test]
fn parse_response_vectors_and_negatives() {
    use cbor::Value as V;
    use envelope::{parse_response as p, Error as E};
    let v = vectors();
    let ok = h(&v["envelope"]["response_info"]);
    let id = cbor::decode(&ok).unwrap().get(1).and_then(|x| x.as_uint()).unwrap();
    assert!(matches!(p(&ok, id), Ok(Outcome::Ok(V::Map(_)))));
    let er = h(&v["envelope"]["response_error_lock_incomplete"]);
    let eid = cbor::decode(&er).unwrap().get(1).and_then(|x| x.as_uint()).unwrap();
    assert!(matches!(p(&er, eid), Ok(Outcome::Err { code: 13, .. })));
    let ru = h(&v["envelope"]["response_error_unsupported"]);
    let uid = cbor::decode(&ru).unwrap().get(1).and_then(|x| x.as_uint()).unwrap();
    assert!(matches!(p(&ru, uid), Ok(Outcome::Err { .. })));
    // the response to another request
    assert_eq!(p(&ok, id + 1), Err(E::WrongId { want: id + 1, got: id }));
    // a request-shaped message (key 0) is not a response
    assert_eq!(p(&h(&v["envelope"]["request_info"]), 1), Err(E::UnknownKey(0)));
    let det = V::Map(vec![(V::Uint(2), V::Uint(1))]);
    let empty = V::Map(vec![]);
    let one = |x: Vec<(u64, V)>| p(&resp(x), 1);
    // an error with a body / a success with an error detail / a non-map body / a non-map detail / no status
    assert_eq!(one(vec![(1, V::Uint(1)), (3, empty.clone()), (4, V::Uint(5)), (5, det.clone())]), Err(E::BadStatus));
    assert_eq!(one(vec![(1, V::Uint(1)), (3, empty.clone()), (4, V::Uint(0)), (5, det.clone())]), Err(E::BadStatus));
    assert_eq!(one(vec![(1, V::Uint(1)), (3, V::Bytes(vec![0xa0])), (4, V::Uint(0))]), Err(E::BadStatus));
    assert_eq!(one(vec![(1, V::Uint(1)), (4, V::Uint(5)), (5, V::Uint(1))]), Err(E::BadStatus));
    assert_eq!(one(vec![(1, V::Uint(1)), (3, empty.clone())]), Err(E::BadStatus));
    assert_eq!(one(vec![(1, V::Uint(1)), (4, V::Uint(0))]), Err(E::BadStatus));
    // a chunked response is refused (design §5.5), the vector chunk too
    let part = V::Map(vec![(V::Uint(1), V::Uint(1)), (V::Uint(2), V::Uint(2))]);
    assert_eq!(one(vec![(1, V::Uint(1)), (3, V::Bytes(vec![0xa0])), (4, V::Uint(0)), (6, part)]), Err(E::Chunked));
    // unknown key
    assert_eq!(one(vec![(1, V::Uint(1)), (3, empty), (4, V::Uint(0)), (9, V::Uint(0))]), Err(E::UnknownKey(9)));
}

// ---- network_update (main 508dcb6, #325): the network/update body the node consumes (TestUpdateProtocolVector) ------
// The app builds this body in updflow::body (「把新密碼送給節點」, remove-member §3.2) from objects it holds; it never
// signs anything here. Compared: the whole body byte for byte (the signed objects are the vector's; the app only wraps
// them), each object's signature / version / prev_hash with the app's cose, and the secrets' plaintext with the app's
// cose::decrypt (the node's ECDH key is the vector's documented test key). The stale body cannot be byte-compared to
// anything the app would send: the app's pre-send filter (MNet::secrets_for: the current version's secrets only)
// keeps it from being built — that filter is what is tested on it.

use batman_proto::mrec::MNet;
use batman_proto::netrec::{self, Member, MemberState, Version};
use batman_proto::updflow;


fn body_steps(b: &[u8]) -> Vec<cbor::Value> {
    let v = cbor::decode(b).unwrap();
    match v.get(1) {
        Some(cbor::Value::Array(a)) => a.clone(),
        x => panic!("body key 1 is not an array: {x:?}"),
    }
}

fn obj(step: &cbor::Value, k: u64) -> Vec<u8> {
    cbor::encode(step.get(k).unwrap_or_else(|| panic!("step key {k} missing")))
}

fn key65(v: &J, k: &str) -> [u8; 65] {
    h(&v["keys"][k]).try_into().unwrap()
}

#[test]
fn network_update_body_v2_is_what_updflow_builds() {
    let v = vectors();
    let body = h(&v["network_update"]["body_v2"]);
    let steps = body_steps(&body);
    assert_eq!(steps.len(), 1, "one step: version 2");
    let (netcfg, members, secrets) = (obj(&steps[0], 1), obj(&steps[0], 2), obj(&steps[0], 3));
    let built = updflow::body(&[Version { version: 2, netcfg, members }], &secrets).unwrap();
    assert_eq!(hex::encode(cbor::encode(&built)), hex::encode(&body), "the app's network/update body differs from the node's vector");
}

#[test]
fn network_update_body_v2_objects_are_version_2_after_the_v1_config() {
    let v = vectors();
    let steps = body_steps(&h(&v["network_update"]["body_v2"]));
    let admins = [key65(&v, "admin_pub"), key65(&v, "owner_sign_pub")];
    let v1 = h(&v["cose"]["net_config"]["sign1"]);
    let cfg = cose::verify_sign1(&obj(&steps[0], 1), cose::CT_NETCFG, cose::LABEL_NETCFG, &admins).unwrap();
    let net_id = h(&v["keys"]["net_id"]);
    assert_eq!(cfg.payload.get(1).and_then(cbor::Value::as_bytes), Some(&net_id[..]));
    assert_eq!(cfg.payload.get(2).and_then(cbor::Value::as_uint), Some(2), "net_config version 2");
    assert_eq!(cfg.payload.get(3).and_then(cbor::Value::as_bytes), Some(&cose::object_hash(&v1).unwrap()[..]), "prev_hash = OBJECT_HASH(v1 net_config)");
    let mem = cose::verify_sign1(&obj(&steps[0], 2), cose::CT_MEMBERS, cose::LABEL_MEMBERS, &admins).unwrap();
    assert_eq!(mem.payload.get(2).and_then(cbor::Value::as_uint), Some(2), "member_list version 2");
    let sec = cose::verify_sign1(&obj(&steps[0], 3), cose::CT_SECRETS, cose::LABEL_SECRETS, &admins).unwrap();
    assert_eq!(sec.payload.get(2).and_then(cbor::Value::as_uint), Some(2), "net_secrets version 2");
    assert_eq!(sec.payload.get(3).and_then(cbor::Value::as_bytes), Some(&h(&v["keys"]["dac_pub_hash"])[..]), "for this node");
}

fn open_secrets(v: &J, secrets: &[u8], version: u32) -> Result<Vec<u8>, cose::Error> {
    let p = netrec::sign1_payload(secrets).unwrap();
    let enc = p.get(4).unwrap();
    let eph = cose::recipient_eph(enc).unwrap();
    let sk = p256::SecretKey::from_slice(&hex::decode(NODE_ECDH_PRIV).unwrap()).unwrap();
    let pk: [u8; 65] = p256::ecdsa::SigningKey::from(sk.clone()).verifying_key().to_sec1_point(false).as_bytes().try_into().unwrap();
    assert_eq!(pk, key65(v, "node_ecdh_pub"), "the documented node-ecdh test key");
    let z = p256::ecdh::diffie_hellman(sk.to_nonzero_scalar(), p256::PublicKey::from_sec1_bytes(&eph).unwrap().as_affine());
    let z: [u8; 32] = z.raw_secret_bytes().as_slice().try_into().unwrap();
    let net_id: [u8; 16] = h(&v["keys"]["net_id"]).try_into().unwrap();
    let target: [u8; 32] = h(&v["keys"]["dac_pub_hash"]).try_into().unwrap();
    cose::decrypt(enc, cose::LABEL_SECRETS, &target, &net_id, version, &z)
}

#[test]
fn network_update_body_v2_secrets_open_to_the_v2_network_and_the_stale_ones_do_not() {
    let v = vectors();
    let nu = &v["network_update"];
    let good = obj(&body_steps(&h(&nu["body_v2"]))[0], 3);
    let pt = cbor::decode(&open_secrets(&v, &good, 2).unwrap()).unwrap();
    assert_eq!(pt.get(1).and_then(cbor::Value::as_text), nu["sae_v2"].as_str(), "sae_v2");
    assert_eq!(pt.get(2).and_then(cbor::Value::as_bytes), Some(&h(&nu["net_root_v2"])[..]), "net_root_v2");
    // stale_body_v2: v2's net_config with the version-1 secrets — they do not open as version 2 (what the node checks)
    let stale = obj(&body_steps(&h(&nu["stale_body_v2"]))[0], 3);
    assert!(open_secrets(&v, &stale, 2).is_err(), "version-1 secrets opened as version 2");
    assert_eq!(netrec::sign1_payload(&stale).unwrap().get(2).and_then(cbor::Value::as_uint), Some(1));
}

#[test]
fn network_update_stale_secrets_are_never_sent_by_the_app() {
    // the member path of 「把新密碼送給節點」 sends MNet::secrets_for(node) (updflow: None -> End::NoSecrets, nothing
    // sent): only the current version's secrets for that node pass. An mnet at version 2 holding v1's secrets (what
    // stale_body_v2 would carry) has none to send; with v2's it has.
    let v = vectors();
    let nu = &v["network_update"];
    let step = |k: &str| body_steps(&h(&nu[k]))[0].clone();
    let dac_hash: [u8; 32] = h(&v["keys"]["dac_pub_hash"]).try_into().unwrap();
    let me = Member {
        dac_pub_hash: dac_hash,
        ecdh_pub: key65(&v, "node_ecdh_pub"),
        name: "n".into(),
        owner_pub: key65(&v, "owner_sign_pub"),
        owner_enc_pub: key65(&v, "owner_enc_pub"),
        device_id: None,
        state: MemberState::Applied,
        prev_country: None,
        known: None,
        mesh_addr: None,
    };
    let mnet = |secrets: Vec<u8>| MNet {
        net_id: h(&v["keys"]["net_id"]).try_into().unwrap(),
        version: 2,
        netcfg: obj(&step("body_v2"), 1),
        members: obj(&step("body_v2"), 2),
        secrets,
        net_root: [0; 32],
        me: Some(me.clone()),
        invite_hash: [0; 32],
        versions: None,
        node_secrets: vec![],
        switch: None,
    };
    assert!(mnet(obj(&step("stale_body_v2"), 3)).secrets_for(&dac_hash).is_none(), "the stale (version-1) secrets would be sent");
    assert_eq!(mnet(obj(&step("body_v2"), 3)).secrets_for(&dac_hash), Some(obj(&step("body_v2"), 3)));
}
