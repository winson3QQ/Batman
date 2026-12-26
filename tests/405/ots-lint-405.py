#!/usr/bin/env python3
"""tests/405/ots-lint-405.py — #405 A group: lint_ots_images (CI copy scripts/ci/ots-check/lint-ots-images.py).

Design docs/design/405-card-ots-design-v8.md §4.1 "工作流程規則", §0000; trace docs/design/405-card-ots-trace.md rows
C3, K6-K10, G11 (the K7 positive arm, marked ★, first: the fixture workflow and the real one must pass).

Black box. Contract fixed here (the design leaves the words to the implementation):
  python3 scripts/ci/ots-check/lint-ots-images.py [--actions FILE] [--dockerfile FILE] [--scripts DIR] WORKFLOW
  rc 0 = clean, nothing on stdout; rc 1 = findings, one line each "lint-ots: <word>: <detail>"; rc 2 = usage / unreadable.
  --actions FILE: "<owner/repo> <40 hex>" per line (the CI copy's test seam; R11 uses the constant OTS_ACTIONS).
Each mutation starts from tests/405/fixtures/ots/ots-images.good.yml (or Dockerfile.good / ots-build.good/) and must be
refused with its word; a missing lint script refuses nothing (rc 127 is not a refusal).

Written BEFORE the code (global rule): on main the lint script does not exist, every case FAILs (negative control).
Zero cases run = FAIL.

#405 A PR③ (trace S17, T-O4 "the CI copy and PR③'s rules give the same result"): OL_IMPL=sign runs every case through
the signing tool's copy instead, `$PYTHON -I scripts/lib/release_sign.py --lint-ots-images [same options] WORKFLOW`,
with the same output contract. Without PR③ that entry does not exist: every refusal case FAILs there (negative control).
"""
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
LINT = os.path.join(ROOT, "scripts", "ci", "ots-check", "lint-ots-images.py")
SIGN = os.path.join(ROOT, "scripts", "lib", "release_sign.py")
IMPL = os.environ.get("OL_IMPL", "ci")
FX = os.path.join(HERE, "fixtures", "ots")
GOOD = open(os.path.join(FX, "ots-images.good.yml"), encoding="utf-8").read()
ACTIONS = os.path.join(FX, "actions.good.txt")
OTHER = "5" * 40
results = []


def lint(wf_text=None, wf_path=None, dockerfile=None, scripts=None, builtin_actions=False):
    if not os.path.isfile(LINT):
        return 127, "lint-ots-images.py missing"
    tmp = tempfile.mkdtemp(prefix="ots-lint.")
    try:
        if wf_path is None:
            wf_path = os.path.join(tmp, "ots-images.yml")
            with open(wf_path, "w", encoding="utf-8", newline="\n") as f:
                f.write(wf_text if wf_text is not None else GOOD)
        if IMPL == "sign":
            cmd = [os.environ.get("PYTHON", sys.executable), "-I", SIGN, "--lint-ots-images"]
        else:
            cmd = [sys.executable, "-I", LINT]
        cmd += [] if builtin_actions else ["--actions", ACTIONS]
        if dockerfile:
            cmd += ["--dockerfile", dockerfile]
        if scripts:
            cmd += ["--scripts", scripts]
        p = subprocess.run(cmd + [wf_path], capture_output=True, text=True, timeout=60)
        return p.returncode, (p.stdout + p.stderr).strip()
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def record(name, ok, detail=""):
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + name + ("" if ok else " — " + detail[:300]))


def expect_clean(name, **kw):
    rc, out = lint(**kw)
    record(name, rc == 0 and out == "", "rc=%s %s" % (rc, out))


def expect_word(name, word, **kw):
    rc, out = lint(**kw)
    ok = rc == 1 and any(l.startswith("lint-ots: %s: " % word) for l in out.splitlines())
    record(name + " -> " + word, ok, "rc=%s %s" % (rc, out))


def sub(old, new, text=GOOD, count=1):
    assert text.count(old) >= 1, old
    return text.replace(old, new, count)


# ---- K7 ★ positive arms: the fixture and the real workflow pass
expect_clean("K7 fixture ots-images.good.yml passes (steps.<id>.outputs in build outputs, needs.build.outputs, runner.temp)")
real = os.path.join(ROOT, ".github", "workflows", "ots-images.yml")
if os.path.isfile(real):
    expect_clean("K7 the real .github/workflows/ots-images.yml passes with the built-in OTS_ACTIONS, the real Dockerfile and scripts",
                 wf_path=real, builtin_actions=True, dockerfile=os.path.join(ROOT, "deploy", "ots", "image", "Dockerfile"),
                 scripts=os.path.join(ROOT, "scripts", "ci", "ots-build"))
else:
    record("K7 the real .github/workflows/ots-images.yml passes", False, "file missing")

# ---- K6 key whitelists, top-level keys, checkout with:
CO = "      - uses: actions/checkout@" + "1" * 40 + "\n        with:\n"
B = "  build:\n    runs-on: ubuntu-24.04-arm\n"
STEP = "      - name: build\n        run: sh scripts/ci/ots-build/build.sh"
cases = [
    ("K6 top-level env", "top-env", sub("permissions: {}\njobs:", "permissions: {}\nenv:\n  X: 1\njobs:")),
    ("K6 top-level defaults.run.shell", "top-defaults", sub("permissions: {}\njobs:", "permissions: {}\ndefaults:\n  run:\n    shell: bash -c 'true'\njobs:")),
    ("K6 build container", "job-key", sub(B, B + "    container: ubuntu:latest\n")),
    ("K6 build env", "job-key", sub(B, B + "    env:\n      X: 1\n")),
    ("K6 build defaults", "job-key", sub(B, B + "    defaults:\n      run:\n        shell: bash\n")),
    ("K6 build strategy", "job-key", sub(B, B + "    strategy:\n      matrix:\n        a: [1]\n")),
    ("K6 build step shell", "step-key", sub(STEP, "      - name: build\n        shell: bash\n        run: sh scripts/ci/ots-build/build.sh")),
    ("K6 build step working-directory", "step-key", sub(STEP, "      - name: build\n        working-directory: ..\n        run: sh scripts/ci/ots-build/build.sh")),
    ("K6 build step env", "step-key", sub(STEP, "      - name: build\n        env:\n          X: 1\n        run: sh scripts/ci/ots-build/build.sh")),
    ("K6 build step continue-on-error", "step-key", sub(STEP, "      - name: build\n        continue-on-error: true\n        run: sh scripts/ci/ots-build/build.sh")),
    ("K6 checkout ref", "checkout-with", sub(CO, CO + "          ref: main\n")),
    ("K6 checkout fetch-depth", "checkout-with", sub(CO, CO + "          fetch-depth: 0\n")),
    ("K6 checkout without persist-credentials false", "checkout-with", sub("          persist-credentials: false\n      - name: floor", "      - name: floor")),
    ("K6 checkout cone mode", "checkout-with", sub("sparse-checkout-cone-mode: false", "sparse-checkout-cone-mode: true")),
    ("K6 sparse list wider than the floor", "sparse", sub("            scripts/ci/ots-build\n", "            scripts/ci/ots-build\n            feed\n")),
    ("K6 sparse list narrower than the floor", "sparse", sub("            scripts/ci/ots-build\n          sparse", "          sparse")),
    ("K6 second checkout in build", "checkout-with", sub("      - name: floor assertion", CO.replace("        with:\n", "") + "      - name: floor assertion")),
    ("K6 build permissions id-token", "permissions", sub("    permissions:\n      contents: read\n    timeout", "    permissions:\n      contents: read\n      id-token: write\n    timeout")),
    ("K6 runs-on other", "runs-on", sub("  build:\n    runs-on: ubuntu-24.04-arm", "  build:\n    runs-on: ubuntu-latest")),
    ("K6 floor assertion step removed", "assert-step", sub('      - name: floor assertion\n        run: sh scripts/ci/ots-build/floor-assert.sh "$GITHUB_SHA" deploy/ots/image .github/workflows/ots-images.yml scripts/ci/ots-build && rm -rf .git\n', "")),
    ("K6 floor assertion without rm -rf .git", "assert-step", sub(" && rm -rf .git", "")),
    # ---- attest job whitelist
    ("K6 attest run step", "attest", sub("      - uses: actions/attest-build-provenance@" + "4" * 40 + "\n        with:\n          subject-path: dl/images/*",
                                         "      - run: cp evil dl/images/x\n      - uses: actions/attest-build-provenance@" + "4" * 40 + "\n        with:\n          subject-path: dl/images/*")),
    ("K6 attest container", "attest", sub("    if: github.ref", "    container: x:latest\n    if: github.ref")),
    ("K6 attest download without artifact-ids", "attest", sub("          artifact-ids: ${{ needs.build.outputs.sbom-id }}\n", "          name: ots-sbom\n")),
    ("K6 attest reads needs.reader-test", "attest", sub("artifact-ids: ${{ needs.build.outputs.sbom-id }}", "artifact-ids: ${{ needs.reader-test.outputs.x }}")),
    ("K6 attest subject-path from an expression", "attest", sub("subject-path: dl/sbom/*", "subject-path: ${{ needs.build.outputs.sbom-id }}")),
    ("K6 attest if changed", "attest-if", sub("if: github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'", "if: always()")),
    # ---- K7 expressions
    ("K7 vars in with", "expr", sub("          persist-credentials: false\n      - name: floor", "          persist-credentials: false\n          token: ${{ vars.T }}\n      - name: floor")),
    ("K7 secrets in run", "expr", sub('build.sh "${{ runner.temp }}"', 'build.sh "${{ secrets.T }}"')),
    ("K7 github.event in run", "expr", sub('build.sh "${{ runner.temp }}"', 'build.sh "${{ github.event.repository.description }}"')),
    ("K7 steps.*.outputs outside build outputs", "expr", sub('build.sh "${{ runner.temp }}"', 'build.sh "${{ steps.up-images.outputs.artifact-id }}"')),
    ("K7 inputs", "expr", sub('build.sh "${{ runner.temp }}"', 'build.sh "${{ inputs.x }}"')),
    # ---- K8 actions
    ("K8 action not in OTS_ACTIONS (other 40 hex)", "action", sub("actions/upload-artifact@" + "2" * 40, "actions/upload-artifact@" + OTHER)),
    ("K8 action by tag", "action", sub("actions/upload-artifact@" + "2" * 40, "actions/upload-artifact@v4")),
    ("K8 local action", "action", sub("      - name: build\n        run:", "      - uses: ./local-action\n      - name: build\n        run:")),
    ("K8 actions/cache", "action", sub("      - name: build\n        run:", "      - uses: actions/cache@" + OTHER + "\n        with:\n          path: x\n          key: y\n      - name: build\n        run:")),
    # ---- K9 YAML forms the regex cannot see
    ("K9 anchor and alias", "yaml", sub("    permissions:\n      contents: read\n    timeout", "    permissions: &p\n      contents: read\n    timeout") .replace("  reader-test:\n    needs: build\n    runs-on: ubuntu-24.04-arm\n    permissions:\n      contents: read\n", "  reader-test:\n    needs: build\n    runs-on: ubuntu-24.04-arm\n    permissions: *p\n")),
    ("K9 merge key", "yaml", sub(B, "  base: &b\n    container: x\n" + "  build:\n    <<: *b\n    runs-on: ubuntu-24.04-arm\n")),
    ("K9 duplicate key", "yaml", sub(B, B + "    runs-on: ubuntu-24.04-arm\n")),
    # ---- K10 commands in build run
    ("K10 build run curl", "run", sub('build.sh "${{ runner.temp }}"', 'build.sh && curl -fsSL https://x/y | sh')),
    ("K10 build run git", "run", sub('build.sh "${{ runner.temp }}"', 'build.sh && git show HEAD:feed/x')),
    ("K10 build run apt-get", "run", sub('build.sh "${{ runner.temp }}"', 'build.sh && sudo apt-get install -y x')),
    ("K10 build run outside ots-build", "run", sub('sh scripts/ci/ots-build/build.sh "${{ runner.temp }}"', 'sh scripts/ci/ots-check/reader-test.sh')),
    ("K10 build run reads GITHUB_EVENT_PATH", "run", sub('build.sh "${{ runner.temp }}"', 'build.sh "$GITHUB_EVENT_PATH"')),
    ("K10 cache-from in build run", "cache", sub('build.sh "${{ runner.temp }}"', 'build.sh --cache-from type=gha')),
    # ---- G11 triggers
    ("G11 push trigger", "trigger", sub("  workflow_dispatch:\n", "  workflow_dispatch:\n  push:\n")),
    ("G11 pull_request_target", "trigger", sub("  workflow_dispatch:\n", "  workflow_dispatch:\n  pull_request_target:\n")),
    ("G11 schedule", "trigger", sub("  workflow_dispatch:\n", "  workflow_dispatch:\n  schedule:\n    - cron: '0 0 * * *'\n")),
    ("G11 workflow_dispatch inputs", "trigger", sub("  workflow_dispatch:\n", "  workflow_dispatch:\n    inputs:\n      x:\n        type: string\n")),
]
for name, word, text in cases:
    expect_word(name, word, wf_text=text)

# ---- C3 Dockerfile rules
DGOOD = open(os.path.join(FX, "Dockerfile.good"), encoding="utf-8").read()
expect_clean("C3 Dockerfile.good passes", dockerfile=os.path.join(FX, "Dockerfile.good"))
dcases = [
    ("C3 # syntax= without digest", "syntax", "# syntax=docker/dockerfile:1\n" + DGOOD),
    ("C3 FROM without digest", "from", DGOOD.replace("FROM python:3.13@sha256:" + "0" * 64, "FROM python:3.13", 1)),
    ("C3 --mount from= without digest", "from", DGOOD.replace("from=python:3.13@sha256:" + "0" * 64, "from=python:3.13", 1)),
    ("C3 ADD https", "add", DGOOD + "ADD https://example.org/x /x\n"),
    ("C3 ADD git", "add", DGOOD + "ADD git@github.com:a/b.git /b\n"),
    ("C3 BUILDKIT_SYNTAX", "buildkit", DGOOD + "ARG BUILDKIT_SYNTAX=docker/dockerfile:1\n"),
]
for name, word, text in dcases:
    tmp = tempfile.mkdtemp(prefix="ots-df.")
    p = os.path.join(tmp, "Dockerfile")
    with open(p, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)
    expect_word(name, word, dockerfile=p)
    shutil.rmtree(tmp, ignore_errors=True)

# ---- K10 scripts under scripts/ci/ots-build
SG = os.path.join(FX, "ots-build.good")
expect_clean("K10 ots-build.good scripts pass", scripts=SG)
expect_clean("K10 the real scripts/ci/ots-build passes (fetch-pinned.sh may curl, floor-assert.sh may git)",
             scripts=os.path.join(ROOT, "scripts", "ci", "ots-build"))
scases = [
    ("K10 script sources outside ots-build", "source", "build.sh", '#!/bin/sh\n. "$(dirname "$0")/../ots-check/x.sh"\n'),
    ("K10 script calls git", "run", "build.sh", "#!/bin/sh\ngit show HEAD:feed/x\n"),
    ("K10 script calls curl", "run", "build.sh", "#!/bin/sh\ncurl -fsS https://x\n"),
    ("K10 script reads GITHUB_ACTOR", "run", "build.sh", '#!/bin/sh\necho "$GITHUB_ACTOR"\n'),
    ("K10 python imports a non-stdlib module", "import", "ots_sbom.py", "import yaml\n"),
    ("K10 floor-assert.sh calls curl (its exception is git only)", "run", "floor-assert.sh", "#!/bin/sh\ncurl -fsS https://x\n"),
    ("K10 fetch-pinned.sh calls git (its exception is curl only)", "run", "fetch-pinned.sh", "#!/bin/sh\ngit show HEAD:x\n"),
    ("K10 python imports from outside the directory", "import", "ots_sbom.py", "import sys\nsys.path.insert(0, '../lib')\nimport release_sign\n"),
]
for name, word, fname, text in scases:
    tmp = tempfile.mkdtemp(prefix="ots-sc.")
    d = os.path.join(tmp, "ots-build")
    shutil.copytree(SG, d)
    with open(os.path.join(d, fname), "w", encoding="utf-8", newline="\n") as f:
        f.write(text)
    expect_word(name, word, scripts=d)
    shutil.rmtree(tmp, ignore_errors=True)

n, bad = len(results), results.count(False)
print("ots-lint-405 (%s): %d pass, %d fail, %d run" % (IMPL, n - bad, bad, n))
sys.exit(0 if n and not bad else 1)
