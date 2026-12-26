#!/usr/bin/env python3
"""scripts/lib/ots_lint.py — #405 A group: lint_ots_images. ONE copy of the rules (PR③): the signing tool runs it at
signing on the set's build commit (release_sign.py R11-OTS step 5, pinned with the tool by R0); the CI entry
scripts/ci/ots-check/lint-ots-images.py is a thin wrapper around main() (advisory in CI). Design
docs/design/405-card-ots-design-v8.md §4.1 "工作流程規則", §0000; trace C3, K6-K10, G11; test tests/405/ots-lint-405.py.

  lint-ots-images.py | release_sign.py --lint-ots-images  [--actions FILE] [--dockerfile FILE] [--scripts DIR] WORKFLOW
  rc 0 clean (silent); rc 1 findings "lint-ots: <word>: <detail>"; rc 2 usage / unreadable.

The workflow is read with a strict parser for the YAML subset our workflows use (block mappings and sequences, plain /
quoted scalars, `|` literal blocks, `[a, b]` and `{}`); anything outside it — anchors, aliases, merge keys, tags, flow
mappings, duplicate keys, documents — is a finding ("yaml"), so no rule can be stepped around by a YAML form a regex
would not see. Standard library only.
"""
import argparse
import os
import re
import sys

FLOOR = ["deploy/ots/image", ".github/workflows/ots-images.yml", "scripts/ci/ots-build"]
RUNNER = "ubuntu-24.04-arm"
ATTEST_IF = "github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'"
ASSERT_RUN = ('sh scripts/ci/ots-build/floor-assert.sh "$GITHUB_SHA" ' + " ".join(FLOOR) + " && rm -rf .git")
BUILD_KEYS = {"runs-on", "permissions", "timeout-minutes", "outputs", "steps"}
STEP_KEYS = {"name", "id", "uses", "with", "run", "timeout-minutes"}
ATTEST_KEYS = {"needs", "if", "runs-on", "permissions", "timeout-minutes", "steps"}
ATTEST_STEP_KEYS = {"name", "id", "uses", "with"}
# (owner/repo, 40 hex), owner-held (PR③ moves this into release_sign.py; a change to it shows in R1). Resolved 2026-12-19
# from the release tags; attest-build-provenance is composite and calls actions/attest (second level, listed too).
# --actions overrides it (test seam, CI copy only).
OTS_ACTIONS = [
    ("actions/checkout", "3d3c42e5aac5ba805825da76410c181273ba90b1"),                  # v7.0.1
    ("actions/upload-artifact", "cf430e030ddbb5b0abf93d22962f4752f3646cd9"),           # v7.0.2
    ("actions/download-artifact", "9000827ccba6bdab643e8b6fd33ac0654aef8333"),         # v8.0.2
    ("actions/attest-build-provenance", "4d101475d8b20a2381f78447822ac1eab6504dd8"),   # v4.2.2
    ("actions/attest", "508db95dd578ae2727ebd6217d5ba78e4fbda05d"),       # v4.2.1, called by attest-build-provenance
]
BAD_CMD = re.compile(r"(?<![\w./-])(curl|wget|git|apt-get|apt|pip3?|docker\s+login)(?![\w-])")
BAD_ENV = re.compile(r"GITHUB_EVENT_PATH|GITHUB_ACTOR|github\.event")
# the only two exceptions, by fixed name: the one sanctioned downloader needs curl, the floor assertion needs git (it
# runs before .git is removed). Any other script in the directory may use neither.
ALLOW_CMD = {"fetch-pinned.sh": {"curl"}, "floor-assert.sh": {"git"}}
CACHE = re.compile(r"cache-from|cache-to|type=gha")
EXPR = re.compile(r"\$\{\{\s*(.*?)\s*\}\}")


class YamlError(Exception):
    pass


def _strip_comment(s):
    q = None
    for i, ch in enumerate(s):
        if q:
            if ch == q:
                q = None
        elif ch in "'\"":
            q = ch
        elif ch == "#" and (i == 0 or s[i - 1] in " \t"):
            return s[:i].rstrip()
    return s.rstrip()


def _scalar(v, where):
    v = v.strip()
    if v == "":
        return None
    if v[0] in "&*!" or v.startswith("<<") or v.startswith("? "):
        raise YamlError("%s: anchors, aliases, tags and complex keys are not accepted (%r)" % (where, v[:40]))
    if v == "{}":
        return {}
    if v[0] == "{":
        raise YamlError("%s: flow mappings are not accepted" % where)
    if v[0] == "[":
        if not v.endswith("]"):
            raise YamlError("%s: unterminated flow sequence" % where)
        inner = v[1:-1].strip()
        return [_scalar(x, where) for x in inner.split(",")] if inner else []
    if v[0] in "'\"":
        if len(v) < 2 or v[-1] != v[0]:
            raise YamlError("%s: unterminated quote" % where)
        return v[1:-1]
    if v in ("true", "false"):
        return v == "true"
    return v


def parse_yaml(text):
    raw = text.split("\n")
    if any("\t" in l[: len(l) - len(l.lstrip())] for l in raw):
        raise YamlError("tab indentation")
    lines = []   # (indent, content, lineno)
    i = 0
    while i < len(raw):
        l = raw[i]
        if l.strip() in ("---", "..."):
            raise YamlError("line %d: document markers are not accepted" % (i + 1))
        c = _strip_comment(l)
        if c.strip():
            lines.append((len(c) - len(c.lstrip()), c.strip(), i + 1, i))
        i += 1

    pos = [0]

    def block_literal(indent_parent, start_raw):
        out, j = [], start_raw + 1
        ind = None
        while j < len(raw):
            l = raw[j]
            if l.strip() == "":
                out.append(""); j += 1; continue
            k = len(l) - len(l.lstrip())
            if k <= indent_parent:
                break
            ind = k if ind is None else ind
            out.append(l[ind:]); j += 1
        while pos[0] < len(lines) and lines[pos[0]][3] < j:
            pos[0] += 1
        return "\n".join(out).rstrip("\n") + "\n"

    def node(indent):
        if pos[0] >= len(lines):
            return None
        ind, c, ln, _ = lines[pos[0]]
        if ind < indent:
            return None
        if c.startswith("- ") or c == "-":
            return seq(ind)
        return mapping(ind)

    def seq(indent):
        out = []
        while pos[0] < len(lines):
            ind, c, ln, ri = lines[pos[0]]
            if ind != indent or not (c.startswith("- ") or c == "-"):
                if ind > indent:
                    raise YamlError("line %d: bad indentation" % ln)
                break
            rest = c[2:].strip() if c != "-" else ""
            if rest == "":
                pos[0] += 1
                out.append(node(indent + 1))
            elif re.match(r"^[^'\"\[{][^:]*:(\s|$)", rest):
                # "- key: value" starts a mapping whose keys sit at indent + 2
                lines[pos[0]] = (indent + 2, rest, ln, ri)
                out.append(mapping(indent + 2))
            else:
                pos[0] += 1
                out.append(_scalar(rest, "line %d" % ln))
        return out

    def mapping(indent):
        out = {}
        while pos[0] < len(lines):
            ind, c, ln, ri = lines[pos[0]]
            if ind < indent:
                break
            if ind > indent:
                raise YamlError("line %d: bad indentation" % ln)
            if c.startswith("- "):
                break
            m = re.match(r"^([^'\"\s][^:]*?|'[^']*'|\"[^\"]*\"):(?:\s+(.*))?$", c)
            if not m:
                raise YamlError("line %d: not a key: value line (%r)" % (ln, c[:40]))
            key = m.group(1).strip("'\"")
            if key == "<<" or key.startswith(("&", "*", "!", "?")):
                raise YamlError("line %d: merge keys / anchors are not accepted" % ln)
            if key in out:
                raise YamlError("line %d: duplicate key %s" % (ln, key))
            val = (m.group(2) or "").strip()
            pos[0] += 1
            if val in ("|", "|-", ">", ">-"):
                if val.startswith(">"):
                    raise YamlError("line %d: folded blocks are not accepted" % ln)
                out[key] = block_literal(indent, ri)
            elif val == "":
                out[key] = node(indent + 1)
            else:
                if val[0] in "&*!":
                    raise YamlError("line %d: anchors / aliases / tags are not accepted" % ln)
                out[key] = _scalar(val, "line %d" % ln)
        return out

    doc = node(0)
    if pos[0] != len(lines):
        raise YamlError("line %d: unexpected content" % lines[pos[0]][2])
    return doc


def walk_strings(x, path=()):
    if isinstance(x, dict):
        for k, v in x.items():
            yield from walk_strings(v, path + (k,))
    elif isinstance(x, list):
        for i, v in enumerate(x):
            yield from walk_strings(v, path + (i,))
    elif isinstance(x, str):
        yield path, x


def lint_workflow(doc, actions):
    bad = []
    add = lambda w, d: bad.append((w, d))
    if not isinstance(doc, dict):
        return [("yaml", "the workflow is not a mapping")]
    for k in doc:
        if k == "env":
            add("top-env", "workflow-level env: applies to every job")
        elif k == "defaults":
            add("top-defaults", "workflow-level defaults: (defaults.run.shell can skip the floor assertion)")
        elif k not in ("name", "on", "permissions", "jobs"):
            add("top-key", "top-level key %s" % k)
    on = doc.get("on")
    if not isinstance(on, dict) or not set(on) <= {"pull_request", "workflow_dispatch"} or "workflow_dispatch" not in on:
        add("trigger", "triggers must be pull_request and workflow_dispatch only (got %s)" % (sorted(on) if isinstance(on, dict) else on))
    elif on.get("workflow_dispatch") not in (None, {}):
        add("trigger", "workflow_dispatch takes no inputs")
    if doc.get("permissions") != {}:
        add("permissions", "top-level permissions must be {}")
    jobs = doc.get("jobs") or {}
    if not isinstance(jobs, dict) or "build" not in jobs or "attest" not in jobs:
        add("job-key", "jobs build and attest are required")
        return bad
    for name, job in jobs.items():
        if not isinstance(job, dict):
            add("job-key", "job %s is not a mapping" % name); continue
        if job.get("runs-on") != RUNNER:
            add("runs-on", "job %s runs on %s, not %s" % (name, job.get("runs-on"), RUNNER))
        for step in job.get("steps") or []:
            u = step.get("uses") if isinstance(step, dict) else None
            if u is None:
                continue
            m = re.fullmatch(r"([\w.-]+/[\w.-]+)@([0-9a-f]{40})", u)
            if not m or (m.group(1), m.group(2)) not in actions:
                add("action", "job %s uses %s, not in OTS_ACTIONS" % (name, u))
    # expressions: only needs.build.outputs.*, runner.temp; steps.<id>.outputs.* only in build.outputs
    for path, s in walk_strings(doc):
        for e in EXPR.findall(s):
            in_outputs = path[:3] == ("jobs", "build", "outputs")
            if re.fullmatch(r"needs\.build\.outputs\.[\w-]+", e) or e == "runner.temp":
                continue
            if in_outputs and re.fullmatch(r"steps\.[\w-]+\.outputs\.[\w-]+", e):
                continue
            add("expr", "%s: ${{ %s }} is not allowed" % ("/".join(map(str, path)), e))
    b = jobs["build"]
    for k in b:
        if k not in BUILD_KEYS:
            add("job-key", "build job key %s" % k)
    if b.get("permissions") != {"contents": "read"}:
        add("permissions", "build job permissions must be exactly contents: read")
    steps = b.get("steps") or []
    for st in steps:
        for k in (st if isinstance(st, dict) else {}):
            if k not in STEP_KEYS:
                add("step-key", "build step key %s" % k)
    cos = [st for st in steps if isinstance(st, dict) and str(st.get("uses", "")).startswith("actions/checkout@")]
    if len(cos) != 1 or not steps or steps[0] is not cos[0]:
        add("checkout-with", "build must have exactly one checkout, as its first step")
    if cos:
        w = cos[0].get("with") or {}
        if set(w) != {"sparse-checkout", "sparse-checkout-cone-mode", "persist-credentials"} \
                or w.get("sparse-checkout-cone-mode") is not False or w.get("persist-credentials") is not False:
            add("checkout-with", "checkout with: must be exactly sparse-checkout, sparse-checkout-cone-mode: false, persist-credentials: false")
        sp = [l.strip() for l in str(w.get("sparse-checkout") or "").splitlines() if l.strip()]
        if sp != FLOOR:
            add("sparse", "sparse-checkout %s is not the floor %s" % (sp, FLOOR))
    if len(steps) < 2 or not isinstance(steps[1], dict) or steps[1].get("run", "").strip() != ASSERT_RUN:
        add("assert-step", "the step after checkout must be exactly: %s" % ASSERT_RUN)
    for st in steps[2:]:
        r = st.get("run") if isinstance(st, dict) else None
        if r is None:
            continue
        for cmdline in [x.strip() for x in re.split(r"&&|\|\||;|\n|\|", r) if x.strip()]:
            if not re.match(r"^sh scripts/ci/ots-build/[\w.-]+\.sh(\s|$)", cmdline):
                add("run", "build run %r does not call a script in scripts/ci/ots-build/" % cmdline[:80])
        if BAD_CMD.search(r) or BAD_ENV.search(r):
            add("run", "build run uses a forbidden command or reads the event / actor: %r" % r[:80])
        if CACHE.search(r):
            add("cache", "build run uses a build cache: %r" % r[:80])
    a = jobs["attest"]
    for k in a:
        if k not in ATTEST_KEYS:
            add("attest", "attest job key %s" % k)
    if a.get("if") != ATTEST_IF:
        add("attest-if", "attest if: must be exactly %s" % ATTEST_IF)
    if a.get("permissions") != {"id-token": "write", "attestations": "write", "actions": "read"}:
        add("attest", "attest permissions must be exactly id-token: write, attestations: write, actions: read")
    for st in a.get("steps") or []:
        if not isinstance(st, dict):
            continue
        for k in st:
            if k not in ATTEST_STEP_KEYS:
                add("attest", "attest step key %s (no run:, no shell)" % k)
        u, w = str(st.get("uses", "")), st.get("with") or {}
        if u.startswith("actions/download-artifact@"):
            if not re.fullmatch(r"\$\{\{\s*needs\.build\.outputs\.[\w-]+\s*\}\}", str(w.get("artifact-ids", ""))):
                add("attest", "attest download must use artifact-ids: ${{ needs.build.outputs.<id> }}")
        elif u.startswith("actions/attest-build-provenance@"):
            sp = str(w.get("subject-path", ""))
            if not sp or "${{" in sp:
                add("attest", "subject-path must be a fixed path")
        else:
            add("attest", "attest step uses %s (only download-artifact and attest-build-provenance)" % u)
    for path, s in walk_strings(a):
        if "needs.reader-test" in s:
            add("attest", "attest reads needs.reader-test")
    return bad


def lint_dockerfile(text):
    bad = []
    for ln, l in enumerate(text.splitlines(), 1):
        s = l.strip()
        if re.match(r"^#\s*syntax\s*=", s, re.I) and "@sha256:" not in s:
            bad.append(("syntax", "line %d: # syntax= without a digest" % ln))
        if re.match(r"^FROM\s", s, re.I):
            img = s.split()[1]
            if img != "scratch" and not re.search(r"@sha256:[0-9a-f]{64}$", img):
                bad.append(("from", "line %d: FROM %s without a digest" % (ln, img)))
        for f in re.findall(r"from=([^,\s]+)", s):
            if not re.search(r"@sha256:[0-9a-f]{64}$", f):
                bad.append(("from", "line %d: --mount from=%s without a digest" % (ln, f)))
        if re.match(r"^ADD\s", s, re.I) and re.search(r"https?://|git@|\.git(\s|$)|git://", s):
            bad.append(("add", "line %d: ADD from a remote source" % ln))
        if "BUILDKIT_SYNTAX" in s or re.search(r"--build-arg\s+BUILDKIT_", s):
            bad.append(("buildkit", "line %d: BUILDKIT_* is not allowed" % ln))
    return bad


def lint_scripts(d):
    bad = []
    names = sorted(os.listdir(d))
    mods = {n[:-3] for n in names if n.endswith(".py")}
    stdlib = set(getattr(sys, "stdlib_module_names", ()))
    for n in names:
        p = os.path.join(d, n)
        if os.path.islink(p) or not os.path.isfile(p):
            bad.append(("source", "%s is not a regular file" % n)); continue
        text = open(p, encoding="utf-8", errors="replace").read()
        if n.endswith(".py"):
            if re.search(r"sys\.path|importlib|__import__|runpy", text):
                bad.append(("import", "%s changes the import path or imports dynamically" % n))
            for m in re.finditer(r"^\s*(?:from\s+([\w.]+)\s+import|import\s+([\w., ]+))", text, re.M):
                for mod in (m.group(1) or m.group(2)).replace(" ", "").split(","):
                    top = mod.split(".")[0]
                    if top and top not in stdlib and top not in mods:
                        bad.append(("import", "%s imports %s (not stdlib, not in this directory)" % (n, top)))
            if BAD_ENV.search(text):
                bad.append(("run", "%s reads the event / actor" % n))
        else:
            for m in re.finditer(r"^\s*(?:\.|source)\s+(.+?)\s*$", text, re.M):
                t = m.group(1).replace('"', "").replace("'", "")
                if not re.fullmatch(r"\$\(dirname \$0\)/[\w.-]+", t) or ".." in t:
                    bad.append(("source", "%s sources %s (only files of this directory)" % (n, m.group(1))))
            code = "\n".join(l for l in text.splitlines() if not l.lstrip().startswith("#"))
            used = {m.group(1) for m in BAD_CMD.finditer(code)} - ALLOW_CMD.get(n, set())
            if used or BAD_ENV.search(code):
                bad.append(("run", "%s uses a forbidden command or reads the event / actor" % n))
    return bad


def main(argv=None):
    ap = argparse.ArgumentParser(prog="lint-ots-images")
    ap.add_argument("--actions")
    ap.add_argument("--dockerfile")
    ap.add_argument("--scripts")
    ap.add_argument("workflow")
    a = ap.parse_args(argv)
    actions = set(OTS_ACTIONS)
    try:
        if a.actions:
            actions = set()
            for l in open(a.actions, encoding="utf-8"):
                if l.strip() and not l.startswith("#"):
                    repo, sha = l.split()
                    actions.add((repo, sha))
        text = open(a.workflow, encoding="utf-8").read()
    except (OSError, ValueError) as e:
        print("lint-ots: usage: %s" % e, file=sys.stderr)
        return 2
    bad = []
    try:
        doc = parse_yaml(text)
    except YamlError as e:
        bad.append(("yaml", str(e)))
        doc = None
    if doc is not None:
        bad += lint_workflow(doc, actions)
    if a.dockerfile:
        bad += lint_dockerfile(open(a.dockerfile, encoding="utf-8").read())
    if a.scripts:
        bad += lint_scripts(a.scripts)
    for w, d in bad:
        print("lint-ots: %s: %s" % (w, d))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
