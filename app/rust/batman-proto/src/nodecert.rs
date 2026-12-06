//! node_cert verification, done on msg2's payload BEFORE any request is sent (219-protocol.md §3.3, design
//! 254-app-s1 §5.1 / §6; #255: docs/design/255-608b-impl.md §3; reference: tests/vectors/219-protocol/verify_v2.py).
//!
//! node_cert v2 has two forms, told apart by their key sets alone (anything else is refused, the 7-key v1 too):
//!   file form {1: [self-signed dev: certificate], 2: s_node_pub (32), 4: ecdh_pub (65), 6: sig_ecdh (64), 7: sn (9)}
//!   chip form {1: [certificate issued by the dev root], 2: s_node_pub (32), 7: sn (9)}
//! sn is the node id in both: SHA-256(the certificate's subject key, 65 B)[:9]; device_id = hex(sn).
//!
//! Both: cert[2] == the handshake's remote static. File form: the dev rule (CN "dev:<id>", id = the key's hash,
//! self-signed), subject serialNumber == id, sig_ecdh = ES256_cert("batman-node-ecdh-v1" ‖ ecdh_pub). Chip form: the
//! certificate is exactly the profile of feed/batman-prov/src/secert (byte for byte: it is rebuilt from what was read
//! and compared), signed by the dev root; its one extension gives the session key (slot 0), the ECDH key (slot 2) and
//! the chip serial.
//!
//! Neither form proves that the peer holds the key: that is `id/prove`, the first request of every connection
//! (`verify_proof`): ES256("batman-node-session-v1" ‖ h), low-s, by the certificate key (file) or the slot 0 key
//! (chip). Nothing else is sent and nothing is stored before it passed.
//!
//! Then either the certificate equals the one pinned at claim time (a claimed node), or — first contact — device_id
//! equals the QR's and the build's trust policy accepts it: only a dev-trust build accepts either form; a field build
//! has no production root yet and refuses both.

use crate::cbor::{self, Value};
use crate::envelope::Outcome;
use der::{Decode, Encode};
use p256::ecdsa::{signature::Verifier, Signature, VerifyingKey};
use sha2::{Digest, Sha256};
use x509_cert::Certificate;

pub const LABEL_ECDH: &[u8] = b"batman-node-ecdh-v1";
pub const LABEL_SESSION: &[u8] = b"batman-node-session-v1";
/// The request that proves the node holds its key on THIS connection (§3.2).
pub const PROVE: &str = "id/prove";
const OID_CN: &str = "2.5.4.3";
const OID_SERIAL_NUMBER: &str = "2.5.4.5";
/// slot 8 of the chip
#[cfg(feature = "dev-trust")]
const CHIP_CERT_MAX: usize = 416;

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Error {
    Malformed(&'static str),
    StaticMismatch,
    SigEcdh,
    SnMismatch,
    DeviceIdMismatch,
    NotPinned,
    /// the dev rule failed (CN, id hash, or not self-signed) — e.g. a forged self-signed certificate
    DevRule(&'static str),
    /// a chip-form certificate that is not exactly the profile
    Profile(&'static str),
    /// a chip-form certificate the dev root did not sign
    RootSignature,
    /// id/prove: no signature over this connection by the key the certificate gives
    Proof(&'static str),
    /// this build accepts no such certificate (a field build, or a chip certificate where there is no root to check)
    Untrusted,
}

/// Whether this build accepts bench certificates (a self-signed `dev:` one, or one issued by the dev root) on first
/// contact: the `dev-trust` Cargo feature, fixed at compile time (design §4.1 / §6: no runtime switch, nothing a
/// caller across the Dart bridge can pass).
pub const DEV_TRUST: bool = cfg!(feature = "dev-trust");

#[cfg(feature = "dev-trust")]
const fn hex65(s: &[u8; 130]) -> [u8; 65] {
    const fn nib(c: u8) -> u8 {
        match c {
            b'0'..=b'9' => c - b'0',
            b'a'..=b'f' => c - b'a' + 10,
            _ => panic!("not lower-case hex"),
        }
    }
    let mut out = [0u8; 65];
    let mut i = 0;
    while i < 65 {
        out[i] = nib(s[2 * i]) << 4 | nib(s[2 * i + 1]);
        i += 1;
    }
    out
}

/// The bench dev root's public key (#255 impl §3.2, §10 Q2): compiled into a dev-trust build only. The private key
/// stays on the developer's PC (`se-sign`); it signs the certificates burned into bench chips.
#[cfg(all(feature = "dev-trust", not(feature = "test-vectors")))]
const DEV_ROOT: [u8; 65] = hex65(b"04d0c9f6bce3915aaaf744eb1889893c3c254386fdc0b86acc162b00887676a32ac951be7bae2d350f8ec17d6e3b700ae342825fbde69fa9c25d092dc7b40843f7");
/// Tests: the root of tests/vectors/219-protocol (its private key is public, gen.py) — `test-vectors` is never in an
/// app build (test-all.sh / check-field-build.sh).
#[cfg(all(feature = "dev-trust", feature = "test-vectors"))]
const DEV_ROOT: [u8; 65] = hex65(b"04e1e826f2911ff7fffb1e730f1111a43811b317b9b0319d297dcdff98d559dd931985691988825bca6fd605a0d16d143df4c48c04d04f661095b767a3a459a1a5");

/// The parts of a verified node_cert the caller keeps.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Verified {
    pub device_id: String,
    /// the certificate (key 1's only entry): what a node record pins
    pub dac_der: Vec<u8>,
    /// the certificate's subject key: the identity key (the file DAC key / the chip's slot 1 key)
    pub dac_pub: [u8; 65],
    /// file form: key 4, sig_ecdh-verified; chip form: the slot 2 key from the certificate
    pub ecdh_pub: [u8; 65],
    /// the serial the claim response is computed over: the node id (file) / the chip's own serial (chip)
    pub claim_sn: [u8; 9],
    /// the key that signs id/prove: the certificate key (file) / the slot 0 key (chip)
    pub proof_pub: [u8; 65],
    /// the certificate is the chip form: the identity keys are in a secure element
    pub chip: bool,
}

fn bytes<'a>(m: &'a Value, k: u64, what: &'static str) -> Result<&'a [u8], Error> {
    m.get(k).and_then(|v| v.as_bytes()).ok_or(Error::Malformed(what))
}

fn es256_verify(pub65: &[u8], msg: &[u8], sig64: &[u8]) -> bool {
    let (Ok(vk), Ok(sig)) = (VerifyingKey::from_sec1_bytes(pub65), Signature::from_slice(sig64)) else {
        return false;
    };
    vk.verify(msg, &sig).is_ok()
}

fn subject_attr(c: &Certificate, oid: &str) -> Option<String> {
    // x509-cert 0.3: Name::iter() yields every AttributeTypeAndValue of every RDN
    for atv in c.tbs_certificate().subject().iter() {
        if atv.oid.to_string() == oid {
            // PrintableString / UTF8String / IA5String: the content octets are the text
            return std::str::from_utf8(atv.value.value()).ok().map(str::to_owned);
        }
    }
    None
}

fn dac_pub65(c: &Certificate) -> Result<[u8; 65], Error> {
    let pk = c.tbs_certificate().subject_public_key_info().subject_public_key.raw_bytes();
    pk.try_into().map_err(|_| Error::Malformed("DAC public key is not a 65-byte P-256 point"))
}

/// The public key of a stored certificate (a node record's key 4): which node a record is (remove-member §3.4 rule 4).
pub fn dac_pub_of_der(der: &[u8]) -> Result<[u8; 65], Error> {
    let c = Certificate::from_der(der).map_err(|_| Error::Malformed("DAC is not X.509 DER"))?;
    dac_pub65(&c)
}

// Everything of the chip profile is compiled into a dev-trust build only: a field build has no root to check a chip
// certificate with, refuses the chip form before looking at it, and carries none of this.
// ---- the chip certificate: a fixed DER template --------------------------------------------------------------------

/// One DER element: (tag, content, what follows). Lengths must be the shortest form; nothing longer than 65535.
#[cfg(feature = "dev-trust")]
fn tlv(b: &[u8]) -> Option<(u8, &[u8], &[u8])> {
    let (&tag, r) = b.split_first()?;
    let (&l0, r) = r.split_first()?;
    let (len, r) = match l0 {
        0..=0x7f => (l0 as usize, r),
        0x81 => {
            let (&l, r) = r.split_first()?;
            if l < 0x80 {
                return None;
            }
            (l as usize, r)
        }
        0x82 => {
            if r.len() < 2 {
                return None;
            }
            let l = (r[0] as usize) << 8 | r[1] as usize;
            if l < 0x100 {
                return None;
            }
            (l, &r[2..])
        }
        _ => return None,
    };
    (r.len() >= len).then(|| (tag, &r[..len], &r[len..]))
}

/// The next element of `it`, which must have tag `want`: its content.
#[cfg(feature = "dev-trust")]
fn take<'a>(it: &mut &'a [u8], want: u8) -> Option<&'a [u8]> {
    let (t, c, r) = tlv(it)?;
    *it = r;
    (t == want).then_some(c)
}

#[cfg(feature = "dev-trust")]
fn enc(tag: u8, parts: &[&[u8]]) -> Vec<u8> {
    let len: usize = parts.iter().map(|p| p.len()).sum();
    let mut out = vec![tag];
    match len {
        0..=0x7f => out.push(len as u8),
        0x80..=0xff => out.extend([0x81, len as u8]),
        _ => out.extend([0x82, (len >> 8) as u8, len as u8]),
    }
    for p in parts {
        out.extend_from_slice(p);
    }
    out
}

/// OID ecdsa-with-SHA256 (the content of both AlgorithmIdentifiers)
#[cfg(feature = "dev-trust")]
const DER_ECDSA_SHA256: &[u8] = &[0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x04, 0x03, 0x02];
#[cfg(feature = "dev-trust")]
const DER_OID_CN: &[u8] = &[0x06, 0x03, 0x55, 0x04, 0x03];
/// AlgorithmIdentifier {id-ecPublicKey, prime256v1}
#[cfg(feature = "dev-trust")]
const DER_SPKI_ALG: &[u8] =
    &[0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07];
/// Validity: UTCTime 2020-01-01 00:00:00, GeneralizedTime 9999-12-31 23:59:59 (nobody checks time; the values are fixed)
#[cfg(feature = "dev-trust")]
const DER_VALIDITY: &[u8] = b"\x30\x20\x17\x0d200101000000Z\x18\x0f99991231235959Z";
/// OID 2.999.1: the key extension (an example arc; a registered one comes with the production chip, #426)
#[cfg(feature = "dev-trust")]
const DER_OID_KEYS: &[u8] = &[0x06, 0x03, 0x88, 0x37, 0x01];

#[cfg(feature = "dev-trust")]
fn der_name(cn: &[u8]) -> Vec<u8> {
    enc(0x30, &[&enc(0x31, &[&enc(0x30, &[DER_OID_CN, &enc(0x13, &[cn])])])])
}

/// The to-be-signed part of the chip certificate with these contents: the profile, written down once.
#[cfg(feature = "dev-trust")]
fn chip_tbs(serial: &[u8], issuer_cn: &[u8], subject_pub: &[u8; 65], ext_cbor: &[u8]) -> Vec<u8> {
    let subject_cn = format!("se:{}", hex_lower(&Sha256::digest(subject_pub)[..9]));
    let mut bits = vec![0u8];
    bits.extend_from_slice(subject_pub);
    enc(
        0x30,
        &[
            &[0xa0, 0x03, 0x02, 0x01, 0x02], // [0] version 3
            &enc(0x02, &[serial]),
            &enc(0x30, &[DER_ECDSA_SHA256]),
            &der_name(issuer_cn),
            DER_VALIDITY,
            &der_name(subject_cn.as_bytes()),
            &enc(0x30, &[DER_SPKI_ALG, &enc(0x03, &[&bits])]),
            &enc(0xa3, &[&enc(0x30, &[&enc(0x30, &[DER_OID_KEYS, &enc(0x04, &[ext_cbor])])])]),
        ],
    )
}

#[cfg(feature = "dev-trust")]
struct ChipCert {
    subject_pub: [u8; 65],
    slot0: [u8; 65],
    slot2: [u8; 65],
    chip_sn: [u8; 9],
}

/// What the walk below reads out of the certificate; the template comparison then makes the walk's leniency harmless.
#[cfg(feature = "dev-trust")]
struct ChipRaw<'a> {
    tbs: &'a [u8],
    sig_der: &'a [u8],
    serial: &'a [u8],
    issuer_cn: &'a [u8],
    subject_pub: &'a [u8],
    ext: &'a [u8],
}

#[cfg(feature = "dev-trust")]
fn chip_walk(der: &[u8]) -> Option<ChipRaw<'_>> {
    let (t, body, rest) = tlv(der)?;
    if t != 0x30 || !rest.is_empty() {
        return None;
    }
    let (t, tbs_c, after_tbs) = tlv(body)?;
    if t != 0x30 {
        return None;
    }
    let tbs = &body[..body.len() - after_tbs.len()];
    let mut it = after_tbs;
    if take(&mut it, 0x30)? != DER_ECDSA_SHA256 {
        return None;
    }
    let sigbits = take(&mut it, 0x03)?;
    if !it.is_empty() || sigbits.first() != Some(&0) {
        return None;
    }
    let mut it = tbs_c;
    take(&mut it, 0xa0)?;
    let serial = take(&mut it, 0x02)?;
    take(&mut it, 0x30)?;
    let mut issuer = take(&mut it, 0x30)?;
    take(&mut it, 0x30)?; // validity
    take(&mut it, 0x30)?; // subject: rebuilt from the key
    let mut spki = take(&mut it, 0x30)?;
    let mut exts = take(&mut it, 0xa3)?;
    let mut rdn = take(&mut issuer, 0x31)?;
    let mut atv = take(&mut rdn, 0x30)?;
    take(&mut atv, 0x06)?;
    let issuer_cn = take(&mut atv, 0x13)?;
    take(&mut spki, 0x30)?;
    let bits = take(&mut spki, 0x03)?;
    let (&unused, subject_pub) = bits.split_first()?;
    if unused != 0 {
        return None;
    }
    let mut list = take(&mut exts, 0x30)?;
    let mut ext = take(&mut list, 0x30)?;
    take(&mut ext, 0x06)?;
    let ext = take(&mut ext, 0x04)?;
    Some(ChipRaw { tbs, sig_der: &sigbits[1..], serial, issuer_cn, subject_pub, ext })
}

#[cfg(feature = "dev-trust")]
fn decompress(c33: &[u8]) -> Option<[u8; 65]> {
    if c33.len() != 33 || !matches!(c33[0], 2 | 3) {
        return None;
    }
    let vk = VerifyingKey::from_sec1_bytes(c33).ok()?; // refuses a point that is not on the curve
    vk.to_sec1_point(false).as_bytes().try_into().ok()
}

/// The chip-form certificate: exactly the profile (secert.Parse), then the root's signature.
#[cfg(feature = "dev-trust")]
fn chip_cert(der: &[u8], root: &[u8; 65]) -> Result<ChipCert, Error> {
    if der.len() > CHIP_CERT_MAX {
        return Err(Error::Profile("longer than the chip's certificate slot"));
    }
    let raw = chip_walk(der).ok_or(Error::Profile("not the structure of the chip certificate"))?;
    let s = raw.serial;
    if s.is_empty() || s.len() > 8 || s[0] & 0x80 != 0 || (s[0] == 0 && s.len() > 1) {
        return Err(Error::Profile("serial is not 1-8 bytes, positive, minimal"));
    }
    if raw.issuer_cn.is_empty() || raw.issuer_cn.len() > 2 || !raw.issuer_cn.iter().all(u8::is_ascii_alphanumeric) {
        return Err(Error::Profile("issuer is not a 1-2 character CN"));
    }
    let subject_pub: [u8; 65] = raw.subject_pub.try_into().map_err(|_| Error::Profile("subject key is not a 65-byte P-256 point"))?;
    if subject_pub[0] != 4 || VerifyingKey::from_sec1_bytes(&subject_pub).is_err() {
        return Err(Error::Profile("subject key is not a P-256 point"));
    }
    let m = cbor::decode(raw.ext).map_err(|_| Error::Profile("key extension is not deterministic CBOR"))?;
    let Value::Map(e) = &m else { return Err(Error::Profile("key extension is not a map")) };
    let part = |k: u64, n: usize| m.get(k).and_then(Value::as_bytes).filter(|b| b.len() == n);
    let (Some(s0), Some(s2), Some(sn), 3) = (part(0, 33), part(2, 33), part(7, 9), e.len()) else {
        return Err(Error::Profile("key extension is not exactly {0: 33 B, 2: 33 B, 7: 9 B}"));
    };
    let slot0 = decompress(s0).ok_or(Error::Profile("slot 0 key is not a compressed P-256 point"))?;
    let slot2 = decompress(s2).ok_or(Error::Profile("slot 2 key is not a compressed P-256 point"))?;
    // the profile, rebuilt from what was read: another string type, a second extension, a critical flag, a subject
    // that is not CN = se:<id of the subject key>, other validity, unique IDs — none of them survives this
    if chip_tbs(s, raw.issuer_cn, &subject_pub, raw.ext) != raw.tbs {
        return Err(Error::Profile("not the canonical encoding of the profile"));
    }
    let sig = Signature::from_der(raw.sig_der).map_err(|_| Error::RootSignature)?;
    let vk = VerifyingKey::from_sec1_bytes(root).map_err(|_| Error::RootSignature)?;
    vk.verify(raw.tbs, &sig).map_err(|_| Error::RootSignature)?;
    Ok(ChipCert { subject_pub, slot0, slot2, chip_sn: sn.try_into().expect("9 bytes checked") })
}

// ---- node_cert -----------------------------------------------------------------------------------------------------

/// Common checks; `remote_static` is the handshake's rs (32 B), None offline (verify_offline: no handshake).
fn common(node_cert: &[u8], remote_static: Option<&[u8; 32]>) -> Result<Verified, Error> {
    let m = cbor::decode(node_cert).map_err(|_| Error::Malformed("node_cert is not deterministic CBOR"))?;
    let Value::Map(e) = &m else { return Err(Error::Malformed("node_cert is not a map")) };
    let has = |ks: &[u64]| ks.iter().all(|k| m.get(*k).is_some());
    let chip = match e.len() {
        3 if has(&[1, 2, 7]) => true,
        5 if has(&[1, 2, 4, 6, 7]) => false,
        _ => return Err(Error::Malformed("node_cert keys are neither 1, 2, 4, 6, 7 (file) nor 1, 2, 7 (chip)")),
    };
    let dac_der = match m.get(1) {
        Some(Value::Array(a)) if a.len() == 1 => a[0].as_bytes().ok_or(Error::Malformed("certificate is not a byte string"))?.to_vec(),
        _ => return Err(Error::Malformed("key 1 is not one certificate")),
    };
    let s_node = bytes(&m, 2, "s_node")?;
    let sn: [u8; 9] = bytes(&m, 7, "sn")?.try_into().map_err(|_| Error::Malformed("sn is not 9 B"))?;
    if remote_static.is_some_and(|rs| s_node != rs) {
        return Err(Error::StaticMismatch);
    }
    let device_id = hex_lower(&sn);
    if chip {
        return chip_form(device_id, dac_der, &sn);
    }
    let c = Certificate::from_der(&dac_der).map_err(|_| Error::Malformed("DAC is not X.509 DER"))?;
    let dac_pub = dac_pub65(&c)?;
    let ecdh_pub: [u8; 65] = bytes(&m, 4, "ecdh_pub")?.try_into().map_err(|_| Error::Malformed("ecdh_pub is not 65 B"))?;
    let sig_ecdh = bytes(&m, 6, "sig_ecdh")?;
    dev_rule(&c, &dac_pub, &device_id)?;
    if subject_attr(&c, OID_SERIAL_NUMBER).as_deref() != Some(device_id.as_str()) {
        return Err(Error::SnMismatch);
    }
    let mut msg = LABEL_ECDH.to_vec();
    msg.extend(ecdh_pub);
    if !es256_verify(&dac_pub, &msg, sig_ecdh) {
        return Err(Error::SigEcdh);
    }
    Ok(Verified { device_id, dac_der, dac_pub, ecdh_pub, claim_sn: sn, proof_pub: dac_pub, chip: false })
}

#[cfg(feature = "dev-trust")]
fn chip_form(device_id: String, dac_der: Vec<u8>, sn: &[u8; 9]) -> Result<Verified, Error> {
    let c = chip_cert(&dac_der, &DEV_ROOT)?;
    if Sha256::digest(c.subject_pub)[..9] != sn[..] {
        return Err(Error::SnMismatch);
    }
    Ok(Verified { device_id, dac_der, dac_pub: c.subject_pub, ecdh_pub: c.slot2, claim_sn: c.chip_sn, proof_pub: c.slot0, chip: true })
}

/// A field build has no root: a chip certificate is refused before it is looked at.
// security review 2026-12-05: with `test-vectors` the root above is one whose private key is public. It is for
// `cargo test` only (the self dev-dependency in Cargo.toml); a release build with it does not compile.
#[cfg(all(feature = "test-vectors", not(debug_assertions)))]
compile_error!("the test-vectors feature is tests-only: it makes the app trust the public test root (nodecert.rs DEV_ROOT)");

#[cfg(not(feature = "dev-trust"))]
fn chip_form(_: String, _: Vec<u8>, _: &[u8; 9]) -> Result<Verified, Error> {
    Err(Error::Untrusted)
}

/// A claimed node: the common checks and the certificate equal to the one pinned at claim time.
pub fn verify_pinned(node_cert: &[u8], remote_static: &[u8; 32], pinned_dac_der: &[u8]) -> Result<Verified, Error> {
    let v = common(node_cert, Some(remote_static))?;
    if v.dac_der != pinned_dac_der {
        return Err(Error::NotPinned);
    }
    Ok(v)
}

/// First contact (claim): the common checks, device_id == the QR's, and the build's trust policy (`DEV_TRUST`).
pub fn verify_first_contact(node_cert: &[u8], remote_static: &[u8; 32], qr_device_id: &str) -> Result<Verified, Error> {
    let v = common(node_cert, Some(remote_static))?;
    if v.device_id != qr_device_id {
        return Err(Error::DeviceIdMismatch);
    }
    trust_gate()?;
    Ok(v)
}

/// The build's trust policy, shared by first contact and offline checks: both forms are bench certificates, accepted
/// by a dev-trust build only. A production certificate needs the production root, which does not exist yet.
fn trust_gate() -> Result<(), Error> {
    if DEV_TRUST {
        Ok(())
    } else {
        Err(Error::Untrusted)
    }
}

/// A node_cert met outside a handshake (a join request, 254-app-member-join §2): the same checks as first contact
/// but s_node == rs, and no proof of possession (there is no connection: #255 impl §10 Q4).
pub fn verify_offline(node_cert: &[u8]) -> Result<Verified, Error> {
    let v = common(node_cert, None)?;
    trust_gate()?;
    Ok(v)
}

/// The dev rule on a file-form certificate: CN == "dev:<device_id>", device_id == hex(SHA-256(key)[:9]), self-signed.
pub fn dev_rule(c: &Certificate, dac_pub: &[u8; 65], device_id: &str) -> Result<(), Error> {
    if subject_attr(c, OID_CN).as_deref() != Some(format!("dev:{device_id}").as_str()) {
        return Err(Error::DevRule("CN is not dev:<device_id>"));
    }
    if hex_lower(&Sha256::digest(dac_pub)[..9]) != device_id {
        return Err(Error::DevRule("device_id is not SHA-256(DAC pub)[:9]"));
    }
    let tbs = c.tbs_certificate().to_der().map_err(|_| Error::Malformed("tbsCertificate"))?;
    let sig = Signature::from_der(c.signature().raw_bytes()).map_err(|_| Error::DevRule("signature is not ECDSA DER"))?;
    let vk = VerifyingKey::from_sec1_bytes(dac_pub).map_err(|_| Error::Malformed("DAC public key"))?;
    vk.verify(&tbs, &sig).map_err(|_| Error::DevRule("not self-signed"))
}

/// id/prove: `sig` is the 64-byte r ‖ s over "batman-node-session-v1" ‖ h, low-s, by the key this certificate gives.
pub fn verify_proof(v: &Verified, h: &[u8; 32], sig: &[u8]) -> Result<(), Error> {
    let raw: &[u8; 64] = sig.try_into().map_err(|_| Error::Proof("signature is not 64 bytes"))?;
    if !crate::sig::is_low_s(raw) {
        return Err(Error::Proof("signature is not low-s"));
    }
    let mut msg = LABEL_SESSION.to_vec();
    msg.extend(h);
    if !es256_verify(&v.proof_pub, &msg, raw) {
        return Err(Error::Proof("not signed by the certificate's key over this connection"));
    }
    Ok(())
}

/// The node's answer to id/prove on the connection whose handshake hash is `h`: {1: sig}. Other keys are not looked
/// at (CDDL id-prove-resp: a response map may grow).
pub fn check_proof_answer(v: &Verified, h: &[u8; 32], o: &Outcome) -> Result<(), Error> {
    let Outcome::Ok(b) = o else { return Err(Error::Proof("the node refused id/prove")) };
    match b.get(1).and_then(Value::as_bytes) {
        Some(sig) => verify_proof(v, h, sig),
        None => Err(Error::Proof("answer has no signature (key 1)")),
    }
}

/// Parses a DER certificate (for callers that hold one outside a node_cert, e.g. a pinned DAC or a test fixture).
pub fn parse(der: &[u8]) -> Result<Certificate, Error> {
    Certificate::from_der(der).map_err(|_| Error::Malformed("not X.509 DER"))
}

pub fn hex_lower(b: &[u8]) -> String {
    b.iter().map(|x| format!("{x:02x}")).collect()
}

/// What one of this phone's own node records says about the node's identity keys: its device id, the hash a net
/// record names it by, and whether the certificate it keeps is the chip form (#255 impl §10 Q9; owner 2026-12-04:
/// the members list shows 「有安全晶片」／「沒有」).
///
/// The answer comes from the certificate's FORM, never from a field the node reports. None when the record does not
/// decode, keeps no certificate (key 3), or keeps one that does not verify — the caller must then say nothing about
/// that node rather than 「沒有」. A node of another phone cannot be judged at all: a net record keeps only a
/// member's `dac_pub_hash`.
pub fn record_identity(plain: &[u8]) -> Option<(String, [u8; 32], bool)> {
    let v = crate::cbor::decode(plain).ok()?;
    let id = v.get(1).and_then(crate::cbor::Value::as_text)?.to_string();
    let cert = v.get(3).and_then(crate::cbor::Value::as_bytes)?;
    let ver = verify_offline(cert).ok()?;
    Some((id, crate::netrec::dac_hash(&ver.dac_pub), ver.chip))
}
