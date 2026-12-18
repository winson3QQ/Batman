//! #587 T1 (docs/design/larchway-app-rebrand.md §11), the Rust half: no string literal of the two crates says
//! "batman" (any case) once the protocol, storage and build names on the shared exempt list
//! (app/test/brand_scan_exempt.txt) are deleted. The Dart and Kotlin half is app/test/brand_scan_test.dart.
//! Literals come from support/say_scan.rs; a sentinel literal appended to each file must come back last, so a string
//! or comment that ran to the end of the file (the scanner lost its place) is a FAIL, not a pass.
#[path = "support/say_scan.rs"]
mod say_scan;

use std::path::{Path, PathBuf};

const SENTINEL: &str = "\u{0}brand-scan-sentinel";

fn exempt() -> Vec<String> {
    let p = concat!(env!("CARGO_MANIFEST_DIR"), "/../../test/brand_scan_exempt.txt");
    let t = std::fs::read_to_string(p).unwrap_or_else(|e| panic!("{p}: {e}"));
    let v: Vec<String> = t.lines().map(str::trim).filter(|l| !l.is_empty() && !l.starts_with('#')).map(String::from).collect();
    assert!(v.len() >= 30, "{p}: only {} tokens", v.len());
    v
}

fn word(c: char) -> bool {
    c.is_ascii_alphanumeric() || c == '_'
}

/// The literal with every exempt token deleted; a token ending in a word character only where the next character
/// does not continue the word (batman-ap is not batman-app).
fn strip(lit: &str, tokens: &[String]) -> String {
    let mut s = lit.to_string();
    for t in tokens {
        let needs_end = t.chars().last().is_some_and(word);
        let mut out = String::new();
        let mut rest = s.as_str();
        while let Some(p) = rest.find(t.as_str()) {
            let after = &rest[p + t.len()..];
            if needs_end && after.chars().next().is_some_and(word) {
                out.push_str(&rest[..p + t.len()]);
            } else {
                out.push_str(&rest[..p]);
            }
            rest = after;
        }
        out.push_str(rest);
        s = out;
    }
    s
}

/// The literals of [src] that still say "batman"; Err when the scan lost its place.
fn hits(src: &str, tokens: &[String]) -> Result<Vec<(usize, String)>, String> {
    let all = say_scan::literals(&format!("{src}\n\"{}\"\n", SENTINEL.escape_default()));
    match all.last() {
        Some((_, s)) if s.as_str() == SENTINEL => {}
        _ => return Err("a string or comment runs to the end of the file".into()),
    }
    Ok(all[..all.len() - 1]
        .iter()
        .filter(|(_, l)| strip(l, tokens).to_lowercase().contains("batman"))
        .cloned()
        .collect())
}

fn rs_files(dir: &Path, out: &mut Vec<PathBuf>) {
    for e in std::fs::read_dir(dir).unwrap_or_else(|e| panic!("{}: {e}", dir.display())) {
        let p = e.unwrap().path();
        if p.is_dir() {
            rs_files(&p, out);
        } else if p.extension().is_some_and(|x| x == "rs") && !p.to_string_lossy().contains("frb_generated") {
            out.push(p);
        }
    }
}

#[test]
fn t1_no_batman_in_a_rust_string_literal() {
    let tokens = exempt();
    let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("..");
    let mut files = vec![];
    rs_files(&root.join("batman-proto/src"), &mut files);
    rs_files(&root.join("bridge/src"), &mut files);
    let names: Vec<String> = files.iter().map(|p| p.to_string_lossy().replace('\\', "/")).collect();
    for must in ["batman-proto/src/swupd.rs", "batman-proto/src/statuspage.rs", "bridge/src/api/owner.rs"] {
        assert!(names.iter().any(|n| n.ends_with(must)), "the scan does not reach {must}");
    }
    assert!(files.len() >= 40, "only {} files: the file set is wrong", files.len()); // 46 on 2026-12-18
    let mut bad = vec![];
    for (f, n) in files.iter().zip(&names) {
        let src = std::fs::read_to_string(f).unwrap();
        match hits(&src, &tokens) {
            Ok(h) => bad.extend(h.into_iter().map(|(l, s)| format!("{n}:{l}: {s}"))),
            Err(e) => bad.push(format!("{n}: {e}")),
        }
    }
    assert!(bad.is_empty(), "\"batman\" in a string the user can see (#587):\n{}", bad.join("\n"));
}

#[test]
fn t1_negative_controls() {
    let t = exempt();
    let one = |src: &str| hits(src, &t).unwrap().len();
    assert_eq!(one(r#"let a = "BATMAN";"#), 1);
    assert_eq!(one("fn f<'a>(x: &'a str) {} let b = \"Batman\";"), 1, "after a lifetime");
    assert_eq!(one("let q = s.find('\"'); let b = \"Batman\";"), 1, "after a char literal");
    assert_eq!(one(r###"let r = r#"Batman"#;"###), 1, "raw string");
    assert_eq!(one(r#"let e = format!("錯誤：Batman {x}");"#), 1);
    assert_eq!(one(r#""Batman，使用 batman-adv""#), 1, "tokens are deleted, not lines");
    assert_eq!(one(r#""batman-x-v1""#), 1, "not on the list");
    assert_eq!(one(r#""batman-app""#), 1, "a token only at a word boundary");
    assert!(hits("let a = \"never closed;", &t).is_err(), "a string to the end of the file");
    assert!(hits("/* never closed \"Batman\"", &t).is_err(), "a comment to the end of the file");
    // no false alarm on names that stay
    assert_eq!(one(r#"const L: &[u8] = b"batman-netcfg-v1"; #[path = "../../batman-proto/tests/support/x.rs"] mod x;"#), 0);
    assert_eq!(one(r#"let h = "X-Batman-Upload: "; let p = "PUT /batman/v1/bulk/0";"#), 0);
}
