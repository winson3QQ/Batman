//! #405 reason 29 on the app side (design 405-signed-boot-design-v3.md §6a, §8 "原因碼 29 的狀態"; trace
//! docs/design/405-trace.md rows C10, D7). Written before the code: every test is `#[ignore]` so `cargo test` and the
//! app-tests CI stay green until the code lands; tests/405/reason29-405.sh runs them with `--ignored`. Interface
//! shown to the #255 session (owner of the app) on 2026-12-13 (no objection). The harness is a copy of the few helpers
//! of tests/swupd.rs this needs (that file is not edited); the node answers are the same captured ones.

use batman_proto::cbor::{self, Value as V};
use batman_proto::swupd::{self as su, Action, Button, Ctx, Flow, Picked, Reply, Verb};
use serde_json::Value as J;

/// the sentence of design §6a
const T29: &str = "這台需要維護者處理（開機程式或卡），不能經 App 更新";

fn data(name: &str) -> J {
    let p = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/testdata/swupd").join(name);
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}

fn w(name: &str) -> Reply {
    let d = data("provd-wire.json");
    for c in d["cases"].as_array().unwrap() {
        if c["name"].as_str() == Some(name) {
            let body = cbor::decode(&hex::decode(c["body"].as_str().unwrap()).unwrap()).unwrap();
            let st = c["status"].as_u64().unwrap();
            return if st == 0 { Reply::Ok(body) } else { Reply::Err { code: st, detail: body } };
        }
    }
    panic!("no captured answer {name}")
}

fn files() -> Vec<Picked> {
    let d = data("node-helper.json");
    let mf = hex::decode(d["manifest"].as_str().unwrap()).unwrap();
    let size = d["size"].as_u64().unwrap();
    vec![
        Picked { size: mf.len() as i64, head: mf[..2].to_vec(), data: mf.clone() },
        Picked { size: size as i64, head: vec![0x1f, 0x8b], data: vec![] },
    ]
}

fn m(kv: Vec<(u64, V)>) -> V {
    V::Map(kv.into_iter().map(|(k, v)| (V::Uint(k), v)).collect())
}

fn status15() -> Reply {
    Reply::Ok(m(vec![(1, V::Uint(2)), (15, V::Map(vec![(V::Text("trust".into()), V::Text("0123456789abcdef".into()))]))]))
}

fn check_no(reason: u64) -> Reply {
    Reply::Ok(m(vec![(1, V::Bool(false)), (2, V::Uint(reason))]))
}

struct Run {
    f: Flow,
    verbs: Vec<&'static str>,
}

impl Run {
    fn new() -> Run {
        Run { f: Flow::new(true), verbs: vec![] }
    }
    fn see(&mut self, a: Action) -> Action {
        match &a {
            Action::Send { verb, .. } => self.verbs.push(verb.wire()),
            Action::Upload { .. } => self.verbs.push("PUT"),
            _ => {}
        }
        a
    }
    fn reply(&mut self, r: Reply) -> Action {
        let a = self.f.on_reply(r, 1_000).expect("an action after the answer");
        self.see(a)
    }
    fn pick(&mut self) -> Action {
        let a = self.f.picked(&files()).expect("a screen was up");
        self.see(a)
    }
    /// entry: status -> info -> update/status idle -> the two files -> update/check
    fn to_check(&mut self) {
        let a = self.f.start();
        assert!(matches!(self.see(a), Action::Send { verb: Verb::Status, .. }));
        assert!(matches!(self.reply(status15()), Action::Send { verb: Verb::Info, .. }));
        assert!(matches!(self.reply(Reply::Ok(m(vec![(4, V::Text("1.5.14-wsl.25+fbc01ae".into()))]))), Action::Send { verb: Verb::UpdStatus, .. }));
        self.reply(w("status-idle"));
        assert!(matches!(self.pick(), Action::Send { verb: Verb::Check, .. }));
    }
}

fn screen(a: &Action) -> (String, String, Vec<Button>) {
    match a {
        Action::Show(s) | Action::Done(s) => (s.text.clone(), s.tech.clone(), s.buttons.clone()),
        _ => panic!("not a screen: {a:?}"),
    }
}

#[test]
#[ignore = "#405: reason 29 is not in the app yet; run by tests/405/reason29-405.sh"]
fn r29_the_text_in_every_context() {
    for status in [false, true] {
        for written in [false, true] {
            for manifest in [false, true] {
                let c = Ctx { status, written, manifest };
                assert_eq!(su::reason_text(29, c), T29, "{c:?}");
            }
        }
    }
    // an error answer E_REJECTED with reason 29 reads the same
    let d = m(vec![(2, V::Uint(29))]);
    assert_eq!(su::error_text(batman_proto::flow::E_REJECTED, &d, Ctx { status: false, written: false, manifest: true }), T29);
}

#[test]
#[ignore = "#405: reason 29 is not in the app yet; run by tests/405/reason29-405.sh"]
fn r29_check_shows_it_and_does_not_retry_or_enter_maintenance() {
    let mut r = Run::new();
    r.to_check();
    let a = r.reply(check_no(29));
    let (text, tech, _) = screen(&a);
    assert_eq!(text, T29);
    assert!(tech.contains("原因 29"), "technical line: {tech}");
    assert_eq!(r.verbs, vec!["status", "info", "update/status", "update/check"], "nothing sent after the 29");
    assert!(r.f.resume().is_none(), "no wait to retry");
}

#[test]
#[ignore = "#405: reason 29 is not in the app yet; run by tests/405/reason29-405.sh"]
fn r29_a_new_try_checks_again_and_shows_it_again() {
    let mut r = Run::new();
    r.to_check();
    r.reply(check_no(29));
    assert!(matches!(r.pick(), Action::Send { verb: Verb::Check, .. }), "picking again is a new check");
    let (text, _, _) = screen(&r.reply(check_no(29)));
    assert_eq!(text, T29);
    assert_eq!(r.verbs.iter().filter(|v| **v == "update/check").count(), 2);
    assert!(!r.verbs.iter().any(|v| v.starts_with("maint/")), "{:?}", r.verbs);
}

/// the stated fallback: an app without reason 29 shows OTHER_TEXT — this is what main does today, and what an older
/// app keeps doing after the node is updated. Kept as a guard of the fallback (passes on main).
#[test]
fn r29_fallback_of_an_unknown_reason_is_the_generic_text() {
    assert_eq!(su::reason_text(99, Ctx { status: false, written: false, manifest: true }), su::OTHER_TEXT);
}
