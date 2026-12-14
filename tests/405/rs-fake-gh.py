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
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def main(argv):
    if os.environ.get("RS_GH_LOG"):
        with open(os.environ["RS_GH_LOG"], "a", encoding="utf-8") as f:
            f.write(" ".join(argv) + "\n")
    if argv[:2] != ["attestation", "verify"] or len(argv) < 3:
        print("rs-fake-gh: only `attestation verify <file>` is faked", file=sys.stderr)
        return 2
    path = argv[2]
    with open(path, "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    with open(os.path.join(HERE, "fixtures", "att-probe-branch-push.json"), encoding="utf-8") as f:
        base = json.load(f)[0]
    if os.environ.get("RS_ATT_LIST"):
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
    json.dump(out, sys.stdout)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
