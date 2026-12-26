#!/usr/bin/env python3
"""rs-fake-gh.py — a stand-in for `gh attestation verify` in RS (tests/405/release-sign-405.sh).

It answers `gh attestation verify <file> ... --format json` with the REAL attestation captured on the firmware probe
branch (tests/405/fixtures/att-probe-branch-push.json, run 48946606207), its fields rewritten to what a release run
would carry, and the subject digest set to the file's sha256. RS_ATT (a JSON file) picks the field values; RS_ATT_LIST
(JSON list of such dicts) returns several attestations at once (the "same attestation" rule).

What the real service enforces that this fake does NOT (so RS proves release-sign checks them itself, and the real
gh is a second layer, design §2.7):
  - the Sigstore signature, certificate chain and transparency-log timestamps (gh verifies them; here they are the
    probe's and are never checked);
  - --source-digest / --source-ref / --signer-workflow / --deny-self-hosted-runners as filters: real gh drops
    attestations that do not match and fails with rc 1 when none is left; this fake ignores the flags and returns the
    fields as configured, the worst case of a gh that filters nothing;
  - --repo: real gh looks the attestation up by repository; here there is no lookup.
The flags it is called with are logged to $RS_GH_LOG so RS can assert release-sign passes them.
"""
import hashlib
import shutil
import stat
import time
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def main(argv):
    if os.environ.get("RS_GH_LOG"):
        with open(os.environ["RS_GH_LOG"], "a", encoding="utf-8") as f:
            f.write(" ".join(argv) + "\n")
    # #405 B (tests/405/rs-b-405.py): what a real gh does when it is slow, logged out or answers badly
    if os.environ.get("RS_GH_HANG"):
        time.sleep(float(os.environ["RS_GH_HANG"]))
    if os.environ.get("RS_GH_AUTH") == "1":
        # the real gh's answer to a revoked token (gh 2.x: "HTTP 401: Bad credentials (https://api.github.com/...)")
        print("HTTP 401: Bad credentials (https://api.github.com/graphql)", file=sys.stderr)
        return 1
    if argv[:1] == ["--version"]:   # the real form: "gh version 2.108.0 (2026-11-27)\nhttps://github.com/cli/cli/..."
        print("gh version %s (2026-11-27)\nhttps://github.com/cli/cli/releases/tag/v%s"
              % ((os.environ.get("RS_GH_VERSION") or "2.108.0",) * 2))
        return 0
    # #405 B signing host, TK (tests/405/rs-b-405.py rows TK-1*): the token check asks `gh auth token` and
    # `gh api 'user/repos?visibility=private&per_page=1'` before gh first handles an artifact. RS_GH_TK picks a bad
    # answer: gho (an OAuth token), nonempty (the token sees a private repository), notjson, notlist, rc1 (gh fails
    # for another reason than the network), noauth (no gh configuration: the real "no oauth token found"), net (the
    # real "error connecting to api.github.com"), 401 (an expired token on the API call). Default: a fine-grained
    # token that sees no private repository.
    tk = os.environ.get("RS_GH_TK", "")
    if argv[:2] == ["auth", "token"]:
        if os.environ.get("RS_GH_LOG"):
            # review REV-6 (rs-b-405.py): where the token goes — a pipe read in memory, or a file (a copy on disk)
            m = os.fstat(1).st_mode
            kind = "pipe" if stat.S_ISFIFO(m) else "file" if stat.S_ISREG(m) else "other"
            with open(os.environ["RS_GH_LOG"], "a", encoding="utf-8") as f:
                f.write("token-stdout=%s\n" % kind)
        if tk == "noauth":
            print("no oauth token found for github.com", file=sys.stderr)
            return 1
        if tk == "rc1":
            print("rs-fake-gh: unexpected failure", file=sys.stderr)
            return 1
        print(("gho_" if tk == "gho" else "github_pat_") + "TESTTOKEN0123456789abcdef")
        return 0
    if argv[:1] == ["api"] and len(argv) >= 2 and argv[1].startswith("user/repos"):
        if tk == "net":
            print("error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com",
                  file=sys.stderr)
            return 1
        if tk == "401":
            print("HTTP 401: Bad credentials (https://api.github.com/user/repos?visibility=private&per_page=1)",
                  file=sys.stderr)
            return 1
        if tk == "rc1":
            print("HTTP 500: unexpected (https://api.github.com/user/repos)", file=sys.stderr)
            return 1
        sys.stdout.write({"nonempty": '[{"name":"records","private":true}]', "notjson": "<html>oops</html>",
                          "notlist": '{"name":"records"}'}.get(tk, "[]") + "\n")
        return 0
    if argv[:1] == ["api"] and len(argv) >= 2:
        # release-sign.sh fetch: GET repos/<owner>/<repo>/actions/runs/<id> (the REST workflow-run object; only the
        # fields the tool reads), the content from RS_RUN_JSON
        if not os.environ.get("RS_RUN_JSON"):
            print("rs-fake-gh: RS_RUN_JSON not set", file=sys.stderr)
            return 2
        with open(os.environ["RS_RUN_JSON"], encoding="utf-8") as f:
            sys.stdout.write(f.read())
        return 0
    if argv[:2] == ["run", "download"]:
        # gh run download <id> --repo R -n NAME -D DIR: with -n the artifact's files land directly in DIR (as the
        # real gh does for scripts/ots-images-publish.sh, published 2026-12-20); the files come from RS_DL_DIR
        d = argv[argv.index("-D") + 1]
        os.makedirs(d, exist_ok=True)
        src = os.environ["RS_DL_DIR"]
        for n in os.listdir(src):
            sp, dp = os.path.join(src, n), os.path.join(d, n)
            if os.path.islink(sp):
                os.symlink(os.readlink(sp), dp)
            else:
                shutil.copy2(sp, dp)
        return 0
    if argv[:2] != ["attestation", "verify"] or len(argv) < 3:
        print("rs-fake-gh: only `attestation verify <file>` is faked", file=sys.stderr)
        return 2
    path = argv[2]
    with open(path, "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    with open(os.path.join(HERE, "fixtures", "att-probe-branch-push.json"), encoding="utf-8") as f:
        base = json.load(f)[0]
    base_name = os.path.basename(path)
    ots_file = base_name.startswith("images.") or (base_name.startswith("sbom-") and base_name.endswith(".cdx.json"))
    if ots_file and os.environ.get("RS_ATT_OTS"):
        # #405 A PR③: the OTS set's four list files and its SBOMs are attested by Batman's ots-images.yml
        with open(os.environ["RS_ATT_OTS"], encoding="utf-8") as f:
            wants = [json.load(f)]
        if os.environ.get("RS_ATT_OTS_SUBJ"):   # {basename: sha256}: what CI attested (e.g. the LF bytes)
            with open(os.environ["RS_ATT_OTS_SUBJ"], encoding="utf-8") as f:
                subj = json.load(f).get(base_name)
            if subj:
                wants[0]["subject_sha256"] = subj
        if os.environ.get("RS_ATT_OTS_NONE") == base_name:
            print("Error: no attestations found", file=sys.stderr)
            return 1
    elif os.environ.get("RS_ATT_LIST"):
        with open(os.environ["RS_ATT_LIST"], encoding="utf-8") as f:
            wants = json.load(f)
    else:
        with open(os.environ["RS_ATT"], encoding="utf-8") as f:
            wants = [json.load(f)]
    out = []
    for w in wants:
        a = json.loads(json.dumps(base))
        cert = a["verificationResult"]["signature"]["certificate"]
        for k, v in w.items():
            if k != "subject_sha256":
                cert[k] = v
        subj = w.get("subject_sha256", sha)
        a["verificationResult"]["statement"]["subject"] = [{"name": os.path.basename(path), "digest": {"sha256": subj}}]
        out.append(a)
    if os.environ.get("RS_GH_FAIL") == os.path.basename(path):
        print("Error: no attestations found", file=sys.stderr)
        return 1
    if os.environ.get("RS_GH_OUT") == "big":        # an answer past the tool's 4 MiB bound
        json.dump(out + [{"pad": "x" * (5 << 20)}], sys.stdout)
        return 0
    if os.environ.get("RS_GH_OUT") == "garbage":    # rc 0 but no JSON
        sys.stdout.write("<html>502 Bad Gateway</html>\n")
        return 0
    json.dump(out, sys.stdout)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
