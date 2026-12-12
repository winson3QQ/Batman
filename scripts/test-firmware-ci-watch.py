#!/usr/bin/env python3
"""test-firmware-ci-watch.py — scripts/check-firmware-ci.py against a fake `gh` (#108).

Each case is a set of GitHub answers and the verdict the check must give, with the reason it must
print. One case changes one thing from the covered case. An answer that is missing, empty, refused or
malformed must end in FAIL, never in OK. Exit 0 = every case behaved and enough cases ran.
"""
import json
import os
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
CHECK = os.environ.get("CHECK", os.path.join(HERE, "check-firmware-ci.py"))
R = "o/fw"
PIN, HEAD, LATER, OLD = "a" * 40, "b" * 40, "c" * 40, "d" * 40

FAKE_GH = r'''
import json, sys
answers = json.load(open(sys.argv[1], encoding="utf-8"))
assert sys.argv[2] == "api", sys.argv
a = answers.get(sys.argv[3])
if a is None:
    sys.stderr.write("fake gh: no answer for " + sys.argv[3] + "\n"); sys.exit(1)
if isinstance(a, dict) and "__rc" in a:
    sys.stderr.write(a.get("__err", "HTTP 500") + "\n"); sys.exit(a["__rc"])
if isinstance(a, dict) and "__raw" in a:
    sys.stdout.write(a["__raw"]); sys.exit(0)
json.dump(a, sys.stdout)
'''


def commit(sha, date):
    return [{"sha": sha, "commit": {"committer": {"date": date}}}]


def run(run_id, sha):
    return {"id": run_id, "head_sha": sha, "event": "pull_request", "created_at": "2026-01-02T00:00:00Z"}


def jobs(*pairs):
    return {"jobs": [{"name": n, "conclusion": c} for n, c in pairs]}


BUILD = "Build ekh-bcm2711 / Build ekh-bcm2711"
CHECKS = "Checks ekh-bcm2711 / Build ekh-bcm2711"
RUNS = f"repos/{R}/actions/workflows/w.yml/runs?status=success&per_page=50"


def covered():
    """The covered case: the newest pin is PIN (batman-release.env), run 7 built HEAD, HEAD is after PIN."""
    return {
        f"repos/{R}/commits?sha=main&path=batman-release.env&per_page=1": commit(PIN, "2026-01-02T00:00:00Z"),
        f"repos/{R}/commits?sha=main&path=feeds.conf.default&per_page=1": commit(OLD, "2026-01-01T00:00:00Z"),
        RUNS: {"total_count": 1, "workflow_runs": [run(7, HEAD)]},
        f"repos/{R}/compare/{PIN}...{HEAD}": {"status": "ahead"},
        f"repos/{R}/actions/runs/7/jobs?per_page=100": jobs(("Pin or not", "success"), (CHECKS, "skipped"), (BUILD, "success")),
        f"repos/{R}/actions/runs?per_page=1": {"workflow_runs": [{"created_at": "2026-01-02T00:00:00Z"}]},
    }


def case(name, want_rc, want_text, change=None):
    a = covered()
    if change:
        change(a)
    with tempfile.TemporaryDirectory() as t:
        with open(os.path.join(t, "a.json"), "w", encoding="utf-8") as f:
            json.dump(a, f)
        with open(os.path.join(t, "gh.py"), "w", encoding="utf-8") as f:
            f.write(FAKE_GH)
        gh = f'"{sys.executable}" "{os.path.join(t, "gh.py")}" "{os.path.join(t, "a.json")}"'
        env = dict(os.environ, FW_REPO=R, FW_BRANCH="main", FW_WORKFLOW="w.yml", FW_BUILD_JOB="Build ekh-bcm2711",
                   FW_GH=gh.replace("\\", "/"))
        p = subprocess.run([sys.executable, CHECK], capture_output=True, encoding="utf-8", errors="replace", env=env)
    out = p.stdout + p.stderr
    good = p.returncode == want_rc and want_text in out and ("OK:" in out) == (want_rc == 0) and "Traceback" not in out
    print(("ok   " if good else "BAD  ") + name + ("" if good else f" — want rc={want_rc} '{want_text}', got rc={p.returncode}\n{out}"))
    return good


def setk(key, value):
    return lambda a: a.__setitem__(key, value)


def later_pin(a):
    a[f"repos/{R}/commits?sha=main&path=feeds.conf.default&per_page=1"] = commit(LATER, "2026-01-03T00:00:00Z")
    a[f"repos/{R}/compare/{LATER}...{HEAD}"] = {"status": "behind"}


def two_runs(a):
    a[RUNS] = {"total_count": 2, "workflow_runs": [run(9, OLD), run(7, HEAD)]}
    a[f"repos/{R}/compare/{PIN}...{OLD}"] = {"status": "diverged"}


JOBS7 = f"repos/{R}/actions/runs/7/jobs?per_page=100"
CMP = f"repos/{R}/compare/{PIN}...{HEAD}"
REL = f"repos/{R}/commits?sha=main&path=batman-release.env&per_page=1"
results = [
    case("a passed whole build on a commit after the pin covers it", 0, "OK: run 7"),
    case("a passed whole build on the pin commit itself covers it (no compare needed)", 0, "OK: run 7",
         lambda a: (a.__setitem__(RUNS, {"total_count": 1, "workflow_runs": [run(7, PIN)]}), a.pop(CMP))),
    case("a run that does not contain the pin is passed over, the next one covers it", 0, "OK: run 7", two_runs),
    case("no passed run at all (Actions stopped) is a FAIL", 1, "no passed whole build contains the pin",
         setk(RUNS, {"total_count": 0, "workflow_runs": []})),
    case("a passed run that only made the short checks is a FAIL", 1, "made no whole build",
         setk(JOBS7, jobs(("Pin or not", "success"), (CHECKS, "success"), (BUILD, "skipped")))),
    case("a passed run whose build job failed is a FAIL", 1, "made no whole build",
         setk(JOBS7, jobs(("Pin or not", "success"), (BUILD, "failure")))),
    case("a passed run on a commit before the pin is a FAIL", 1, "no passed whole build contains the pin",
         setk(CMP, {"status": "behind"})),
    case("a passed run on a commit that left the branch is a FAIL", 1, "no passed whole build contains the pin",
         setk(CMP, {"status": "diverged"})),
    case("the newer of the two pin files is the pin: a build of the older one is a FAIL", 1, "c" * 12, later_pin),
    case("no commit changes a pin file: nothing was judged", 1, "nothing was judged", setk(REL, [])),
    case("the list of runs is refused: nothing was judged", 1, "nothing was judged", setk(RUNS, {"__rc": 1})),
    case("the list of runs is not JSON: nothing was judged", 1, "nothing was judged", setk(RUNS, {"__raw": "<html>"})),
    case("the list of runs has no workflow_runs: nothing was judged", 1, "nothing was judged", setk(RUNS, {"total_count": 3})),
    case("the compare is refused: nothing was judged", 1, "nothing was judged", setk(CMP, {"__rc": 1})),
    case("the compare has no status: nothing was judged", 1, "nothing was judged", setk(CMP, {})),
    case("the jobs of the run are refused: nothing was judged", 1, "nothing was judged", setk(JOBS7, {"__rc": 1})),
    case("a run with no head_sha: nothing was judged", 1, "nothing was judged",
         setk(RUNS, {"total_count": 1, "workflow_runs": [{"id": 7}]})),
    case("a pin commit with no date: nothing was judged", 1, "nothing was judged", setk(REL, [{"sha": PIN}])),
]
ok = sum(results)
print(f"firmware-ci-watch: {ok} ok, {len(results) - ok} bad")
if ok != len(results) or len(results) < 18:
    print("FAIL")
    sys.exit(1)
print("PASS")
