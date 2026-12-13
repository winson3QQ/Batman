//! #463 address plan in the App (design docs/design/463-address-plan-design-v3.md; trace 463-trace.md §9 A1-A3).
//!
//! Written before the code. The whole file is compiled only with `RUSTFLAGS="--cfg test463"`: the functions it
//! calls do not exist on main 970a2e91 (a plain `cargo test` / the app-tests CI must stay green until they land; the
//! implementation PR removes the two attributes below). With the flag on main: does not build (negative control).
//!
//! The interface fixed here:
//!   - `statuspage::addr_of(Answer) -> Option<String>`: status key 17 (the node's address as its kernel has it); None
//!     when absent, not text, or not a node-zone address (10.41.<1-127>.<1-254>) — the App never shows a guess.
//!   - `addr::REPICK_CONFIRM`: the confirm sentence; it names the TAK-server consequence.
//!   - `addr::repick_answer(&Value) -> Option<String>`: the new address from the reply's key 1 (display only: the
//!     result is the status read-back, `addr::settled(want, read)`).
#![allow(unexpected_cfgs)]
#![cfg(test463)]

use batman_proto::addr;
use batman_proto::cbor::Value as V;
use batman_proto::statuspage::{self as sp, Answer};

fn u(k: u64) -> V {
    V::Uint(k)
}
fn t(s: &str) -> V {
    V::Text(s.into())
}
fn status(k17: Option<V>) -> V {
    let mut e = vec![(u(1), u(1)), (u(2), u(1))];
    if let Some(x) = k17 {
        e.push((u(17), x));
    }
    V::Map(e)
}

#[test]
fn a1_key_17_is_shown_only_when_it_is_a_node_address() {
    assert_eq!(sp::addr_of(Answer::Body(&status(Some(t("10.41.72.239"))))), Some("10.41.72.239".to_string()));
    for (name, v) in [
        ("absent", None),
        ("not text", Some(u(7))),
        ("phone zone", Some(t("10.41.200.5"))),
        ("bootstrap", Some(t("10.41.254.77"))),
        ("other net", Some(t("192.168.1.1"))),
        ("garbage", Some(t("10.41.x.1"))),
    ] {
        assert_eq!(sp::addr_of(Answer::Body(&status(v))), None, "{name}");
    }
    assert_eq!(sp::addr_of(Answer::Error(3)), None);
}

#[test]
fn a2_the_confirm_sentence_names_the_tak_consequence() {
    let c = addr::REPICK_CONFIRM;
    assert!(c.contains("TAK"), "{c}");
    assert!(c.contains("位址"), "{c}");
}

#[test]
fn a3_the_reply_is_shown_the_read_back_decides() {
    assert_eq!(addr::repick_answer(&V::Map(vec![(u(1), t("10.41.72.239"))])), Some("10.41.72.239".to_string()));
    assert_eq!(addr::repick_answer(&V::Map(vec![])), None);
    assert_eq!(addr::repick_answer(&V::Map(vec![(u(1), t("10.41.200.5"))])), None, "not a node address");
    assert!(addr::settled("10.41.72.239", Some("10.41.72.239")));
    assert!(!addr::settled("10.41.72.239", Some("10.41.167.68")), "the old address is still up");
    assert!(!addr::settled("10.41.72.239", None), "nothing read = not settled");
}
