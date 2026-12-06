//! nodecert::verify_offline's trust gate in BOTH builds (254-app-member-join M4): a join request's node_cert with a
//! non-dev DAC is Untrusted (no production root yet); a dev: DAC passes only a dev-trust build.

use batman_proto::nodecert;
use serde_json::Value as J;
use std::path::PathBuf;
#[path = "support/v2node.rs"]
mod v2node;


fn vectors() -> J {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../../tests/vectors/219-protocol/vectors.json");
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}
fn h(v: &J) -> Vec<u8> {
    hex::decode(v.as_str().unwrap()).unwrap()
}

fn dev_node_cert(v: &J) -> Vec<u8> {
    v2node::file_node_cert(v, h(&v["keys"]["s_node_pub"]))
}

#[test]
fn verify_offline_trust_gate_in_this_build() {
    let v = vectors();
    assert!(matches!(nodecert::verify_offline(&h(&v["node_cert"]["cbor"])), Err(nodecert::Error::Malformed(_))), "the v1 form");
    let chip = nodecert::verify_offline(&h(&v["v2"]["chip"]["node_cert"]));
    if nodecert::DEV_TRUST {
        assert!(chip.unwrap().chip);
    } else {
        assert_eq!(chip, Err(nodecert::Error::Untrusted), "a field build has no root for a chip certificate");
    }
    let r = nodecert::verify_offline(&dev_node_cert(&v));
    if nodecert::DEV_TRUST {
        assert_eq!(r.unwrap().device_id, v["identity_file"]["device_id"].as_str().unwrap());
    } else {
        assert_eq!(r, Err(nodecert::Error::Untrusted), "a field build refuses every dev: DAC");
    }
}

/// #255 (owner 2026-12-04): the members list says whether a node has a secure element, read from the certificate
/// the node record keeps — its FORM, never a field the node reports. Both forms are checked here because only this
/// crate's tests reach the chip root (`test-vectors`); the bridge's own test covers the file form and the records
/// that must be left out.
#[cfg(feature = "dev-trust")]
#[test]
fn record_identity_rows() {
    use batman_proto::cbor::{self, Value as V};
    let v = vectors();
    let s_node = h(&v["keys"]["s_node_pub"]);
    let rec = |id: &str, cert: Option<Vec<u8>>| {
        let mut m = vec![(V::Uint(1), V::Text(id.into())), (V::Uint(2), V::Bytes(vec![1; 32]))];
        if let Some(c) = cert {
            m.push((V::Uint(3), V::Bytes(c)));
        }
        cbor::encode(&V::Map(m))
    };
    // the file form: identity keys on the card
    let (id, hash, chip) = nodecert::record_identity(&rec("aaaaaaaaaaaaaaaaaa", Some(v2node::file_node_cert(&v, s_node.clone()))))
        .expect("a file record is judged");
    assert_eq!((id.as_str(), chip), ("aaaaaaaaaaaaaaaaaa", false));
    // the chip form: identity keys in the secure element
    let (_, hash2, chip2) = nodecert::record_identity(&rec("bbbbbbbbbbbbbbbbbb", Some(v2node::chip_node_cert(&v, s_node))))
        .expect("a chip record is judged");
    assert!(chip2, "the chip form says so");
    assert_ne!(hash, hash2, "each node is named by its own DAC hash");
    // nothing is said about what cannot be judged: saying 「沒有」 for any of these would be a claim the phone
    // cannot make from what it holds
    assert!(nodecert::record_identity(&rec("cccccccccccccccccc", None)).is_none(), "no certificate in the record");
    assert!(nodecert::record_identity(&[0xff; 9]).is_none(), "not a record");
    assert!(nodecert::record_identity(&rec("dddddddddddddddddd", Some(vec![0x55; 40]))).is_none(), "a certificate that does not verify");
}
