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
