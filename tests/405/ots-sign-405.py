#!/usr/bin/env python3
"""tests/405/ots-sign-405.py (OS) — #405 A group PR③: the signing tool's check of the OTS image set (R11-OTS), the
three new R1 sections and the new record fields. Design docs/design/405-card-ots-design-v8.md §4.5, §0000, §6; trace
docs/design/405-card-ots-trace.md rows S1-S16, G6, G8, G9 (T-S1-T-S6). Written BEFORE the code (global rule); the
negative control on the tool without PR③ is recorded in tests/405/ots-sign-405.*.txt.

Each case builds a fresh fixture (tests/405/rs_fixture.py records=git tool_in_pin=1 ots=...; see its OTS knobs) and
runs this tree's scripts/release-sign.sh through tests/405/rs-b-405.py's Case (--signer test). Earlier signings are
seeded into the records repository as T-signed lines (the test signer trusts T; the log is rebuilt from the records).

Contract fixed here (the design gives the rules; the words are fixed by this test):
  refusals    "REFUSE R11: OTS step <n>: …" for steps 1-11 of §4.5 (step 4a: "OTS step 4a"); the size limit of a file
              read from git: "OTS step <n>: … larger than …"; two ots_source_commit for one set in the log: "REFUSE R1"
  flags       --allow-ots-image-change (step 10), --allow-ots-set-downgrade (steps 4 and 10)
  messages    step 10 "downgrade to an older image set" (k smaller); "back to the old WSL-built images" (legacy)
              step 4 / G8: the refusal names the way out ("revert", "next set")
  R1 output   "  OTS inputs <a>..<b>: <n> commits" (first section, from the set's first-signed source commit, or
              "OTS inputs (full history)" when the log has none); "  OTS inputs <commit>..<pin>: <n> commits" (second;
              S': "  OTS inputs <commit>..<pin> (for the next set, not in this version): <n> commits"); third section
              one of the markers "next set in preparation", "set not bumped", "downgrade"; S': "same set as the last
              version, see <v>"
  record      releases/<v>/ots.manifest whenever the rootfs has one; with a set also ots-images.{sha256,size,source,
              tags} and attestation-ots-<file>.json for the four list files and each SBOM; record.json keys ots_set
              ("none" without a set), ots_source_commit, allow_ots_image_change, allow_ots_set_downgrade; record.json
              sha256 gains "ots.manifest", "ots-images.<f>" and "ots/<set>/sbom-<tar>.cdx.json"
Needs: FW_SRC, PYTHON (as RB). Zero cases run = FAIL.
"""
import hashlib
import importlib.util
import json
import os
import shutil
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("rsb", os.path.join(HERE, "rs-b-405.py"))
rsb = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rsb)
Case, rec, run, git, results, BM, PY = rsb.Case, rsb.rec, rsb.run, rsb.git, rsb.results, rsb.BM, rsb.PY

SEED = r"""
import io, json, pathlib, sys, tarfile
sys.path.insert(0, sys.argv[1])
import signrel
rec = pathlib.Path(sys.argv[2])
for e in json.loads(sys.argv[3]):
    ver = e["version"]
    d = rec.parent / ("seed-" + ver); d.mkdir(exist_ok=True)
    p = d / "p.tar.gz"
    with tarfile.open(p, "w:gz") as tf:
        for n, data in [("SHA256SUMS", b"0" * 64 + b"  root.squashfs\n"), ("metadata", ("board=ekh-bcm2711\nrelease=%s\n" % ver).encode())]:
            ti = tarfile.TarInfo(n); ti.size = len(data); tf.addfile(ti, io.BytesIO(data))
    a = signrel.parse([str(p), "--board", "ekh-bcm2711"]); a.allow_no_key = True
    _e, _s, m, _f = signrel.build(a)
    rd = rec / "releases" / ver; rd.mkdir(parents=True)
    (rd / "manifest.cbor").write_bytes(m)
    (rd / "eeprom-verified").write_text("1790164934 e60abc25945403e3337025582c09846647b4bbabc57d59b126dd7f389f2ff22c\n")
    (rd / "release-root.pub").write_text(signrel.pub("T").hex() + "\n")
    for name, text in e.pop("_files", {}).items():
        (rd / name).write_text(text)
    open(rec / "sign-records.jsonl", "a").write(json.dumps(e, sort_keys=True) + "\n")
"""


def h(text):
    return hashlib.sha256(text.encode()).hexdigest()


def ots_case(t, name, **knobs):
    k = dict({"ots": "set", "n": "3"}, **knobs)
    c = Case(t, name, **k)
    c.fake("gh", "rs-fake-gh.py", RS_ATT=c.x["att"], RS_ATT_OTS=c.x["att_ots"], RS_GH_LOG=c.ghlog)
    return c


def gh_env(c, **env):
    e = {"RS_ATT": c.x["att"], "RS_ATT_OTS": c.x["att_ots"], "RS_GH_LOG": c.ghlog}
    e.update(env)
    c.fake("gh", "rs-fake-gh.py", **e)


def whole(c):
    """the set's identity as a log line carries it: the four list-file hashes"""
    im = c.x["ots_images"]
    return {"ots-images." + f: h(im[f]) for f in ("sha256", "size", "source", "tags")}


def manifest_of(c, tag):
    sys.path.insert(0, HERE)
    import rs_fixture
    return rs_fixture.ots_manifest([tag] + rs_fixture.LEGACY[1:])


def seed(c, lines):
    """earlier signings (rel.1, rel.2, …) pushed to the records as T-signed lines; each dict adds/overrides fields"""
    out = []
    for i, extra in enumerate(lines, 1):
        e = {"version": "2.0.3-rel.%d+%s.fw%s" % (i, (extra.get("feed") or c.x["feed"])[:7], c.x["c0"][:7]),
             "board": "ekh-bcm2711", "fw": c.x["c0"], "feed": c.x["feed"], "run": str(4000 + i), "attempt": "1",
             "sha256": {}, "boot_key": "dev:x", "root": "x", "time": "2026-12-0%dT00:00:00Z" % i}
        for kk, v in extra.items():
            if kk == "sha256":
                e["sha256"].update(v)
            else:
                e[kk] = v
        out.append(e)
    other = os.path.join(c.t, "seeder")
    run("git", "clone", "-q", "-b", "main", c.x["records"] + ".git", other)
    p = run(PY, "-c", SEED, os.path.join(BM, "tests", "tools", "peer"), other, json.dumps(out))
    if p.returncode:
        raise RuntimeError("seed: " + p.stderr[-400:])
    git(other, "add", "-A")
    git(other, "commit", "-q", "-m", "earlier signings")
    git(other, "push", "-q", "origin", "HEAD:main")
    git(c.x["records"], "fetch", "-q", "origin")
    git(c.x["records"], "merge", "-q", "--ff-only", "origin/main")
    return [e["version"] for e in out]


def prev_same_set(c, **over):
    """the last signing carried this very set (S'): same four hashes, same source commit, its manifest recorded"""
    m = manifest_of(c, c.x["ots_tag"])
    line = {"ots_set": c.x["ots_set"], "ots_source_commit": c.x["ots_X"],
            "sha256": dict(whole(c), **{"ots.manifest": h(m)}), "_files": {"ots.manifest": m}}
    line.update(over)
    return line


def signed(r):
    return r[0] == 0


def refused(r, step=None, word="R11"):
    rc, out = r
    return rc == 1 and ("REFUSE %s:" % word) in out and (step is None or ("OTS step %s:" % step) in out)


def tail(r):
    return "rc %d %s" % (r[0], r[1].strip().splitlines()[-2:] if r[1].strip() else "")


def record(c, v=None):
    p = os.path.join(c.x["records"], "releases", v or c.version, "record.json")
    return json.load(open(p)) if os.path.exists(p) else None


def check(row, name, ok, r, why=""):
    rec(row, name, ok, "" if ok else "%s %s" % (tail(r), why))


# ------------------------------------------------------------------------------------------------ cases

def _good(t):
    # S15 + positive control of everything: a first release carrying a set, every step satisfied -> signs; the record
    # holds the manifest, the four list files, the SBOMs' hashes, the seven attestations and the new keys
    c = ots_case(t, "good")
    r = c.go()
    rj = record(c) or {}
    rd = os.path.join(c.x["records"], "releases", c.version)
    files = sorted(os.listdir(rd)) if os.path.isdir(rd) else []
    want_files = ["ots.manifest"] + ["ots-images." + f for f in ("sha256", "size", "source", "tags")]
    atts = [f for f in files if f.startswith("attestation-ots-")]
    sb = [k for k in rj.get("sha256", {}) if k.startswith("ots/%s/sbom-" % c.x["ots_set"])]
    ok = (signed(r) and all(f in files for f in want_files) and len(atts) == 7 and len(sb) == 3
          and rj.get("ots_set") == c.x["ots_set"] and rj.get("ots_source_commit") == c.x["ots_X"]
          and rj.get("allow_ots_image_change") is False and rj.get("allow_ots_set_downgrade") is False
          and all(k in rj.get("sha256", {}) for k in want_files))
    check("S15", "a first release with a set (every step satisfied) signs; the record has ots.manifest, the four list "
          "files, 7 attestations, 3 SBOM hashes, ots_set / ots_source_commit / both flags false", ok, r,
          "files %s keys %s" % (files, sorted(k for k in rj if k.startswith("ots") or k.startswith("allow"))))
    out = r[1]
    check("S14", "first release: R1 prints the OTS input sections (no earlier set: the full history, > 0 lines)",
          signed(r) and "OTS inputs (full history)" in out, r, out[-600:])


def _none(t):
    # S15 / S13: a rootfs without OTS -> no OTS step, record says ots_set none and has no ots files
    c = ots_case(t, "none", ots="")
    r = c.go()
    rj = record(c) or {}
    rd = os.path.join(c.x["records"], "releases", c.version)
    files = os.listdir(rd) if os.path.isdir(rd) else []
    check("S15", "no OTS in the rootfs -> signs; ots_set none, no ots.manifest or ots-images.* in the record",
          signed(r) and rj.get("ots_set") == "none" and not any(f.startswith("ots") for f in files), r, files)


def _att(t):
    # S1 steps 1-2: each list file without an attestation; a predicate off; the subject is not the rootfs bytes
    for f in ("images.sha256", "images.size", "images.source", "images.tags"):
        c = ots_case(t, "att-" + f.split(".")[1])
        gh_env(c, RS_ATT_OTS_NONE=f)
        r = c.go()
        check("S1", "%s has no attestation -> REFUSE R11 step 2, nothing signed" % f,
              refused(r, 2) and c.piv_calls() == 0 and c.remote_intent() is None, r)
    for i, (key, val) in enumerate((("sourceRepositoryRef", "refs/heads/dev"), ("runnerEnvironment", "self-hosted"),
                     ("buildTrigger", "push"), ("runInvocationURI",
                                                "https://github.com/winson3QQ/Batman/actions/runs/778/attempts/1"),
                     ("buildSignerURI", "https://github.com/winson3QQ/Batman/.github/workflows/other.yml@refs/heads/main"),
                     ("sourceRepositoryDigest", "0" * 40))):
        c = ots_case(t, "pred-%d" % i)
        a = json.load(open(c.x["att_ots"]))
        a[key] = val
        p = os.path.join(c.t, "att-ots-bad.json")
        json.dump(a, open(p, "w"))
        gh_env(c, RS_ATT_OTS=p)
        r = c.go()
        check("S1", "the OTS attestation's %s = %s -> REFUSE R11 step 2" % (key, val[:40]), refused(r, 2), r)
    c = ots_case(t, "crlf", ots_source_crlf="1")
    subj = os.path.join(c.t, "subj.json")
    json.dump({"images.source": h(c.x["ots_images"]["source"])}, open(subj, "w"))
    gh_env(c, RS_ATT_OTS_SUBJ=subj)
    r = c.go()
    check("S1", "the rootfs images.source has CRLF, the attestation is of the LF bytes -> REFUSE R11 (step 2 subject "
          "or a format check)", refused(r), r)


def _where(t):
    # S2 step 3: the set's source commit is not on Batman main
    c = ots_case(t, "side", ots_src_side="1")
    r = c.go()
    check("S2", "images.source commit is on a side branch, not on Batman main -> REFUSE R11 step 3", refused(r, 3), r)


def _inputs(t):
    # S3 step 4: the floor changed after the set's commit -> refused; a change outside the floor -> signs
    c = ots_case(t, "lock", ots_between="lock")
    r = c.go()
    check("S3", "requirements.lock changed between the set's commit and the pin (not the last version's set) -> "
          "REFUSE R11 step 4", refused(r, 4), r)
    c = ots_case(t, "hard", ots_between="hardening")
    r = c.go()
    check("S3", "ots.hardening.env (outside the floor) changed after the set's commit -> signs", signed(r), r)
    c = ots_case(t, "pr2")
    r = c.go()
    check("S3", "PR② shape (the pin adds images.* and the -s<k> tag after the set's commit, floor unchanged) -> signs",
          signed(r), r)
    c = ots_case(t, "link", ots_floor_link="1")
    r = c.go()
    check("S3", "step 4a: a symbolic link in the floor at the set's commit -> REFUSE R11 step 4a", refused(r, "4a"), r)


def _sprime(t):
    # S4 / G6 / S14: the last version carried this very set; the floor changed since -> still signs (OS fixes go out)
    c = ots_case(t, "sp", ots_between="lock")
    seed(c, [prev_same_set(c)])
    r = c.go(first=False)
    out = r[1]
    check("S4", "the floor changed after the set's commit but the last version carried this whole set -> signs",
          signed(r), r)
    check("S14", "S': R1 shows the change as for the next set and marks 'set not bumped'",
          signed(r) and "(for the next set, not in this version)" in out and "set not bumped" in out, r, out[-500:])
    # same name, other whole set (another run's bytes)
    c = ots_case(t, "sp-other", ots_between="lock")
    seed(c, [prev_same_set(c, sha256=dict(whole(c), **{"ots-images.sha256": "1" * 64}))])
    r = c.go(first=False)
    check("S4", "same set name as the last version but other list-file hashes -> REFUSE R11 (step 4 or 9)", refused(r),
          r)
    # same bytes, other source commit
    c = ots_case(t, "sp-commit", ots_between="lock")
    seed(c, [prev_same_set(c, ots_source_commit=c.x["feed"])])
    r = c.go(first=False)
    check("S4", "same bytes but the last version recorded another ots_source_commit -> REFUSE", refused(r), r)
    # S' does not re-run the lint at the set's commit (it was linted when first signed)
    c = ots_case(t, "sp-lint", ots_wf_bad="1", ots_between="lock")
    seed(c, [prev_same_set(c)])
    r = c.go(first=False)
    check("S6", "S': the set's commit has a workflow today's lint refuses; it was signed before -> not re-linted, signs",
          signed(r), r)


def _down(t):
    # S5 / G9 / S11: going back to a set first signed earlier (not the last version's) -> refused without the flag
    def mk(name):
        c = ots_case(t, name, ots_between="lock")
        m2 = manifest_of(c, "batman/ots:1.7.13-arm64-s2")
        first = prev_same_set(c)
        later = {"ots_set": "ots-1.7.13-s2", "ots_source_commit": c.x["feed"],
                 "sha256": {"ots-images.sha256": "2" * 64, "ots-images.size": "3" * 64, "ots-images.source": "4" * 64,
                            "ots-images.tags": "5" * 64, "ots.manifest": h(m2)}, "_files": {"ots.manifest": m2}}
        seed(c, [first, later])
        return c
    c = mk("down")
    r = c.go(first=False)
    check("S5", "this version carries s1, first signed two versions ago; the last version carried s2 -> REFUSE R11 "
          "(downgrade) without --allow-ots-set-downgrade", refused(r) and "downgrade" in r[1], r)
    c = mk("down-ok")
    r = c.go(first=False, extra=["--allow-ots-set-downgrade", "--allow-ots-image-change"])
    rj = record(c) or {}
    check("S5", "the same with --allow-ots-set-downgrade -> signs; the record says allow_ots_set_downgrade true; R1 "
          "marks 'downgrade'", signed(r) and rj.get("allow_ots_set_downgrade") is True and "downgrade" in r[1], r,
          {k: rj.get(k) for k in ("allow_ots_set_downgrade", "allow_ots_image_change")})


def _g8(t):
    # G8: the pin carries a set never signed (s2, the last version had s1) and the floor moved on to s3 -> refused,
    # the message names the way out
    c = ots_case(t, "g8", ots_k="2", ots_between="bump")
    m1 = manifest_of(c, "batman/ots:1.7.13-arm64-s1")
    seed(c, [{"ots_set": "ots-1.7.13-s1", "ots_source_commit": c.x["feed"],
              "sha256": {"ots-images.sha256": "6" * 64, "ots.manifest": h(m1)}, "_files": {"ots.manifest": m1}}])
    r = c.go(first=False, extra=["--allow-ots-image-change"])
    check("G8", "images bound to an unsigned set (s2) while the floor already moved to s3 -> REFUSE R11 step 4 naming "
          "the way out (revert / next set)", refused(r, 4) and ("revert" in r[1] or "next set" in r[1]), r)


def _lint(t):
    # S6 step 5: the lint runs on the set's commit
    c = ots_case(t, "lint", ots_wf_bad="1")
    r = c.go()
    check("S6", "the set's commit has a top-level env: in ots-images.yml -> REFUSE R11 step 5", refused(r, 5), r)


def _nested(t):
    # S6 (security review 2026-12-21, finding 1): a script in a subdirectory of scripts/ci/ots-build is not skipped
    c = ots_case(t, "nested", ots_nested="1")
    r = c.go()
    check("S6", "the set's commit has scripts/ci/ots-build/lib/fetch.sh (runs curl) -> REFUSE R11 step 5, not skipped",
          refused(r, 5), r)


def _engine(t):
    # S7 step 6
    c = ots_case(t, "eng-lock", tools_dockerd="27.4.0")
    r = c.go()
    check("S7", "tools.lock at the set's commit says dockerd 27.4.0; engine= and the rootfs say 27.3.1 -> REFUSE R11 "
          "step 6", refused(r, 6), r)
    c = ots_case(t, "eng-ctl", dockerd_ctl="")
    r = c.go()
    check("S7", "no usr/lib/opkg/info/dockerd.control in the rootfs -> REFUSE R11 step 6", refused(r, 6), r)
    c = ots_case(t, "eng-ctl2", dockerd_ctl="27.4.0-r1")
    r = c.go()
    check("S7", "dockerd.control says 27.4.0-r1 -> REFUSE R11 step 6", refused(r, 6), r)


def _records(t):
    # S8 step 7: the records' ots/<set>/
    for knob, what in (("none", "no ots/<set>/ in the records"), ("tags", "ots/<set>/images.tags differs"),
                       ("sbom_dup", "two SBOMs name the same tar and one tar has none")):
        c = ots_case(t, "rec-" + knob, ots_records=knob)
        r = c.go()
        check("S8", "%s -> REFUSE R11 step 7" % what, refused(r, 7), r)
    c = ots_case(t, "rec-att")
    gh_env(c, RS_ATT_OTS_NONE="sbom-rabbitmq_4.3.6.cdx.json")
    r = c.go()
    check("S8", "an SBOM in ots/<set>/ has no attestation -> REFUSE R11 step 7", refused(r, 7), r)


def _tags(t):
    # S9 steps 8 and 11: the rootfs manifest's IMAGE set is not images.tags
    c = ots_case(t, "tags", ots_tag="batman/ots:1.7.13-arm64-s9")
    r = c.go()
    check("S9", "the rootfs ots.manifest names batman/ots:…-s9, images.tags says -s1 -> REFUSE R11 (step 11 or 8)",
          refused(r) and ("OTS step 11:" in r[1] or "OTS step 8:" in r[1]), r)


def _same_name(t):
    # S10 step 9: the log signed this set name with other bytes (not the last version) -> refused
    c = ots_case(t, "s9")
    m = manifest_of(c, c.x["ots_tag"])
    seed(c, [prev_same_set(c, sha256=dict(whole(c), **{"ots-images.sha256": "7" * 64})),
             {"ots_set": "none", "sha256": {"ots.manifest": h(m)}, "_files": {"ots.manifest": m}}])
    r = c.go(first=False)
    check("S10", "an earlier signing (not the last) recorded this set name with other images.sha256 -> REFUSE R11 "
          "step 9", refused(r, 9), r)


def _step10(t):
    # S11 / S13 / S16: the IMAGE set against the last version
    c = ots_case(t, "s10-first", ots_k="1")
    seed(c, [{"feed": c.x["m0"]}])           # an old line: no OTS keys, no manifest hash; its feed has the legacy set
    r = c.go(first=False)
    check("S11", "the first set after a version without OTS keys (legacy set read from its feed) -> REFUSE R11 step 10 "
          "without --allow-ots-image-change", refused(r, 10), r)
    c = ots_case(t, "s10-flag")
    seed(c, [{"feed": c.x["m0"]}])
    r = c.go(first=False, extra=["--allow-ots-image-change"])
    rj = record(c) or {}
    check("S11", "the same with --allow-ots-image-change -> signs; record allow_ots_image_change true",
          signed(r) and rj.get("allow_ots_image_change") is True, r)
    c = ots_case(t, "s10-legacy", ots="legacy")
    seed(c, [{"feed": c.x["m0"]}])
    r = c.go(first=False)
    check("S13", "legacy rootfs after an old line without OTS keys (same legacy set) -> signs (missing keys = none)",
          signed(r), r)
    c = ots_case(t, "s10-missing")
    seed(c, [prev_same_set(c, _files={})])   # the log has the manifest hash, releases/<prev>/ots.manifest is gone
    r = c.go(first=False)
    check("S11", "the log has the last version's ots.manifest hash but the file is missing -> REFUSE R11 step 10",
          refused(r, 10), r)
    c = ots_case(t, "s10-hash")
    seed(c, [prev_same_set(c, sha256=dict(whole(c), **{"ots.manifest": "8" * 64}))])
    r = c.go(first=False)
    check("S11", "releases/<prev>/ots.manifest does not match the log's hash -> REFUSE R11 step 10", refused(r, 10), r)
    c = ots_case(t, "s10-back", ots="legacy")
    m1 = manifest_of(c, "batman/ots:1.7.13-arm64-s1")
    seed(c, [{"ots_set": "ots-1.7.13-s1", "ots_source_commit": c.x["feed"],
              "sha256": {"ots-images.sha256": "9" * 64, "ots.manifest": h(m1)}, "_files": {"ots.manifest": m1}}])
    r = c.go(first=False)
    check("S11", "back from a set to the legacy images -> REFUSE R11 step 10 saying 'back to the old WSL-built images'",
          refused(r, 10) and "back to the old WSL-built images" in r[1], r)
    c = ots_case(t, "s10-noimg", ots="legacy", ots_tag="batman/ots:1.7.13-arm64-s1")
    seed(c, [{"feed": c.x["m0"]}])
    r = c.go(first=False)
    check("S16", "no payload-images/ but an IMAGE set other than the last version's -> step 10 still runs -> REFUSE R11",
          refused(r), r)


def _two_sources(t):
    # S14: the log has one set with two different ots_source_commit -> REFUSE R1
    c = ots_case(t, "two-src", ots_between="lock")
    seed(c, [prev_same_set(c, ots_source_commit=c.x["feed"]), prev_same_set(c)])
    r = c.go(first=False)
    check("S14", "the log records one set with two ots_source_commit -> REFUSE (R1 or R11)",
          refused(r, word="R1") or refused(r), r)


def _sections(t):
    # S14: the second section uses --full-history (a flip / flop on a merged side branch shows); next set marker
    c = ots_case(t, "rev", ots_between="revert", ots_side="1")
    seed(c, [prev_same_set(c)])
    r = c.go(first=False)
    out = r[1]
    check("S14", "a change and its revert on a merged side branch -> both commits listed in the second section "
          "(--full-history)", signed(r) and "lock flip" in out and "lock flop" in out, r, out[-600:])
    c = ots_case(t, "bump", ots_between="bump")
    seed(c, [prev_same_set(c)])
    r = c.go(first=False)
    check("S14", "the pin's set is the next one and this version carries the last version's -> 'next set in "
          "preparation'", signed(r) and "next set in preparation" in r[1], r, r[1][-400:])


def _limit(t):
    # S12: a file read from git past its limit
    c = ots_case(t, "big", ots_lock_big="1")
    r = c.go()
    check("S12", "tools.lock at the set's commit is past 64 KiB -> REFUSE R11 (… larger than …)",
          refused(r) and "larger than" in r[1], r)


def _records_line(t):
    # S10: a records line deleted -> refused (the log and the records must agree, #405 B)
    c = ots_case(t, "del", ots_between="lock")
    seed(c, [prev_same_set(c), prev_same_set(c)])
    rc = c.go(first=False)                          # rebuilds the log from the records
    jf = os.path.join(c.x["records"], "sign-records.jsonl")
    lines = open(jf).read().splitlines()
    open(jf, "w").write("\n".join(lines[1:]) + "\n")
    c.push_records()
    r = c.go(first=False)
    check("S10", "an earlier records line deleted after the log has it -> refused (any word)", r[0] == 1, r,
          "first run %s" % tail(rc))


CASES = [_good, _none, _att, _where, _inputs, _sprime, _down, _g8, _lint, _nested, _engine, _records, _tags, _same_name,
         _step10, _two_sources, _sections, _limit, _records_line]


def main():
    if not rsb.FWSRC or not os.path.isfile(os.path.join(rsb.FWSRC, "scripts", "check-boot-img-405.sh")):
        print("ots-sign-405: NOTHING TO CHECK: FW_SRC must name a firmware checkout with the two gates")
        sys.exit(2)
    t = tempfile.mkdtemp(prefix="ots-sign-405.")
    pick = [n for n in os.environ.get("OS_CASES", "").split(",") if n]
    try:
        for fn in CASES:
            if pick and fn.__name__ not in pick:
                continue
            try:
                fn(t)
            except Exception as x:  # noqa: BLE001 — a harness error is a FAIL of that block, never a pass
                rec("HARNESS", "%s ran to the end" % fn.__name__, False, repr(x)[:300])
    finally:
        for root, dirs, files in os.walk(t):
            for d in dirs:
                try:
                    os.chmod(os.path.join(root, d), 0o700)
                except OSError:
                    pass
        shutil.rmtree(t, ignore_errors=True)
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    print("ots-sign-405: %d pass, %d fail, %d run%s" % (len(results) - len(bad), len(bad), len(results),
                                                        " (subset OS_CASES=%s)" % os.environ["OS_CASES"]
                                                        if os.environ.get("OS_CASES") else ""))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
