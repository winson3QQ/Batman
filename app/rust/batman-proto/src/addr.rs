//! #463 address plan in the App (docs/design/463-address-plan-design-v3.md; trace 463-trace.md §9 A1-A3).
//!
//! The node's own address (status key 17) is shown as the node reports it; the owner's `addr/repick` gets a confirm
//! sentence that names its consequence, and its result is what the next status read shows — the reply's address is
//! display only.

use crate::cbor::Value;

/// The confirm sentence of `addr/repick` (design §4: the ATAK clients that use this node as their TAK server keep the
/// old address).
pub const REPICK_CONFIRM: &str =
    "這台節點會換一個新的位址，連著它的手機會短暫斷線。如果這台跑著 TAK 伺服器，隊員的 TAK 要改成新的位址。";

/// A node-zone address (10.41.<1-127>.<1-254>, design §5.1) in its one canonical text form; anything else = None.
pub fn node_addr(s: &str) -> Option<String> {
    let p: Vec<&str> = s.split('.').collect();
    if p.len() != 4 || p[0] != "10" || p[1] != "41" {
        return None;
    }
    let num = |x: &str| -> Option<u32> {
        if x.is_empty() || x.len() > 3 || !x.bytes().all(|b| b.is_ascii_digit()) || (x.len() > 1 && x.starts_with('0')) {
            return None;
        }
        x.parse().ok()
    };
    let (t, f) = (num(p[2])?, num(p[3])?);
    if !(1..=127).contains(&t) || !(1..=254).contains(&f) {
        return None;
    }
    Some(format!("10.41.{t}.{f}"))
}

/// The new address in the reply to `addr/repick` (key 1); None when absent or not a node-zone address.
pub fn repick_answer(v: &Value) -> Option<String> {
    match v.get(1)? {
        Value::Text(s) => node_addr(s),
        _ => None,
    }
}

/// The re-pick is in place: the node's own status read (key 17) shows the new address.
pub fn settled(want: &str, read: Option<&str>) -> bool {
    read.is_some_and(|r| r == want)
}
