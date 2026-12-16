#!/usr/bin/env python3
"""test-firmware-ci-watch.py — scripts/check-firmware-ci.py against a fake `gh` (#108).

Each case is a set of GitHub answers and the verdict the check must give, with the reason it must
print. One case changes one thing from the covered case. An answer that is missing, empty, refused or
malformed must end in FAIL, never in OK. Exit 0 = every case behaved and enough cases ran.

#108 SBOM (design 108-sbom-design-v9.md §2a C9a, trace 108-trace.md §7 rows W1-W8): the check lists the newest 100
*completed* runs (a run whose build passed and whose SBOM job failed is not a success run, and must still be found),
finds the build job by its full name "Build ekh-bcm2711 / Build ekh-bcm2711" (a prefix also matches the SBOM job
"Build ekh-bcm2711 / SBOM ekh-bcm2711"), and judges by the C9a table. The fake answers only the URLs it is given, so
a check that still asks for status=success&per_page=50 gets "no answer" and fails as unreadable.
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


def run(run_id, sha, conclusion="success"):
    return {"id": run_id, "head_sha": sha, "event": "pull_request", "status": "completed", "conclusion": conclusion,
            "created_at": "2026-01-02T00:00:00Z"}


def jobs(*pairs):
    return {"jobs": [{"name": n, "conclusion": c} for n, c in pairs]}


BUILD = "Build ekh-bcm2711 / Build ekh-bcm2711"
SBOM = "Build ekh-bcm2711 / SBOM ekh-bcm2711"
CHECKS = "Checks ekh-bcm2711 / Build ekh-bcm2711"
RUNS = f"repos/{R}/actions/workflows/w.yml/runs?status=completed&per_page=100"
NEWEST = f"repos/{R}/actions/runs?per_page=1"


def covered():
    """The covered case: the newest pin is PIN (batman-release.env), run 7 built HEAD, HEAD is after PIN, and both
    the build job and the SBOM job passed (C9a row W1)."""
    return {
        f"repos/{R}/commits?sha=main&path=batman-release.env&per_page=1": commit(PIN, "2026-01-02T00:00:00Z"),
        f"repos/{R}/commits?sha=main&path=feeds.conf.default&per_page=1": commit(OLD, "2026-01-01T00:00:00Z"),
        RUNS: {"total_count": 1, "workflow_runs": [run(7, HEAD)]},
        f"repos/{R}/compare/{PIN}...{HEAD}": {"status": "ahead"},
        f"repos/{R}/actions/runs/7/jobs?per_page=100": jobs(("Pin or not", "success"), (CHECKS, "skipped"),
                                                          (BUILD, "success"), (SBOM, "success")),
        NEWEST: {"workflow_runs": [{"created_at": "2026-01-03T00:00:00Z"}]},
    }


GOOD = []  # W1 (the covered case) passed in this run: a FAIL verdict proves something only then


def case(name, want_rc, want_text, change=None, absent_text=None):
    if want_rc != 0 and not GOOD:
        print(f"BAD  {name} — the covered case did not pass in this run, so a FAIL verdict proves nothing")
        return False
    a = covered()
    if change:
        change(a)
    with tempfile.TemporaryDirectory() as t:
        with open(os.path.join(t, "a.json"), "w", encoding="utf-8") as f:
            json.dump(a, f)
        with open(os.path.join(t, "gh.py"), "w", encoding="utf-8") as f:
            f.write(FAKE_GH)
        gh = f'"{sys.executable}" "{os.path.join(t, "gh.py")}" "{os.path.join(t, "a.json")}"'
        # FW_BUILD_JOB is not set: the check's own default (the full name) is under test (W8)
        env = {k: v for k, v in os.environ.items() if not k.startswith("FW_")}
        env.update(FW_REPO=R, FW_BRANCH="main", FW_WORKFLOW="w.yml", FW_GH=gh.replace("\\", "/"))
        p = subprocess.run([sys.executable, CHECK], capture_output=True, encoding="utf-8", errors="replace", env=env)
    out = p.stdout + p.stderr
    good = (p.returncode == want_rc and want_text in out and ("OK" in out) == (want_rc == 0)
            and "Traceback" not in out and (absent_text is None or absent_text not in out))
    if good and want_rc == 0 and name.startswith("W1 "):
        GOOD.append(True)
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
JOBS8 = f"repos/{R}/actions/runs/8/jobs?per_page=100"
CMP = f"repos/{R}/compare/{PIN}...{HEAD}"
REL = f"repos/{R}/commits?sha=main&path=batman-release.env&per_page=1"


def first_failed_then_covered(a):
    """W5: the newest run's build job failed; the run before it covers the pin."""
    a[RUNS] = {"total_count": 2, "workflow_runs": [run(8, HEAD, "failure"), run(7, HEAD)]}
    a[JOBS8] = jobs(("Pin or not", "success"), (BUILD, "failure"), (SBOM, "skipped"))


def sbom_failed(a):
    a[RUNS] = {"total_count": 1, "workflow_runs": [run(7, HEAD, "failure")]}
    a[JOBS7] = jobs(("Pin or not", "success"), (BUILD, "success"), (SBOM, "failure"))


def old_newest(a):
    a[RUNS] = {"total_count": 0, "workflow_runs": []}
    a[NEWEST] = {"workflow_runs": [{"created_at": "2026-01-01T00:00:00Z"}]}


results = [
    # ---- C9a, the table (W1-W8) ----
    case("W1 build success, SBOM success: covered", 0, "OK: run 7"),
    case("W2 build success, no SBOM job (a run from between ② and ③): covered, said so", 0, "no SBOM job in this run",
         setk(JOBS7, jobs(("Pin or not", "success"), (BUILD, "success")))),
    case("W3/T-CI7 build success, SBOM failure (the run is a failure): build passed, SBOM failed", 1,
         "build passed but the SBOM job", sbom_failed),
    case("W3 build success, SBOM cancelled: not covered", 1, "build passed but the SBOM job",
         lambda a: (sbom_failed(a), a.__setitem__(JOBS7, jobs((BUILD, "success"), (SBOM, "cancelled"))))),
    case("W4 build success, SBOM skipped on a whole build: not covered", 1, "SBOM job skipped on a whole build",
         setk(JOBS7, jobs((BUILD, "success"), (SBOM, "skipped")))),
    case("W5 the newest run's build failed, the one before covers it: covered by the older run", 0, "OK: run 7",
         first_failed_then_covered),
    case("W6 no run in the list: not covered, no Actions hint when the newest run is newer than the pin", 1,
         "no passed whole build contains the pin", setk(RUNS, {"total_count": 0, "workflow_runs": []}),
         absent_text="may have stopped"),
    case("W6 no run, and the newest run of any workflow is older than the pin: the Actions hint", 1,
         "may have stopped", old_newest),
    case("W8 a passed job named 'Build ekh-bcm2711 / SBOM …' is not the build job (full-name match)", 1,
         "no passed whole build contains the pin",
         setk(JOBS7, jobs(("Pin or not", "success"), (BUILD, "failure"), (SBOM, "success")))),
    case("W8 the short checks alone (build job skipped) are not a whole build", 1,
         "no passed whole build contains the pin",
         setk(JOBS7, jobs(("Pin or not", "success"), (CHECKS, "success"), (BUILD, "skipped"), (SBOM, "skipped")))),
    # ---- the pin and the runs that contain it (kept from before #108) ----
    case("a passed whole build on the pin commit itself covers it (no compare needed)", 0, "OK: run 7",
         lambda a: (a.__setitem__(RUNS, {"total_count": 1, "workflow_runs": [run(7, PIN)]}), a.pop(CMP))),
    case("a run that does not contain the pin is passed over, the next one covers it", 0, "OK: run 7", two_runs),
    case("a passed run on a commit before the pin is a FAIL", 1, "no passed whole build contains the pin",
         setk(CMP, {"status": "behind"})),
    case("a passed run on a commit that left the branch is a FAIL", 1, "no passed whole build contains the pin",
         setk(CMP, {"status": "diverged"})),
    case("the newer of the two pin files is the pin: a build of the older one is a FAIL", 1, "c" * 12, later_pin),
    # ---- W7: unreadable answers ----
    case("W7 no commit changes a pin file: nothing was judged", 1, "nothing was judged", setk(REL, [])),
    case("W7 the list of runs is refused: nothing was judged", 1, "nothing was judged", setk(RUNS, {"__rc": 1})),
    case("W7 the list of runs is not JSON: nothing was judged", 1, "nothing was judged", setk(RUNS, {"__raw": "<html>"})),
    case("W7 the list of runs has no workflow_runs: nothing was judged", 1, "nothing was judged", setk(RUNS, {"total_count": 3})),
    case("W7 the compare is refused: nothing was judged", 1, "nothing was judged", setk(CMP, {"__rc": 1})),
    case("W7 the compare has no status: nothing was judged", 1, "nothing was judged", setk(CMP, {})),
    case("W7 the jobs of the run are refused: nothing was judged", 1, "nothing was judged", setk(JOBS7, {"__rc": 1})),
    case("W7 a run with no head_sha: nothing was judged", 1, "nothing was judged",
         setk(RUNS, {"total_count": 1, "workflow_runs": [{"id": 7}]})),
    case("W7 a pin commit with no date: nothing was judged", 1, "nothing was judged", setk(REL, [{"sha": PIN}])),
    case("W7 a job with no conclusion: nothing was judged", 1, "nothing was judged",
         setk(JOBS7, {"jobs": [{"name": BUILD}]})),
]
ok = sum(results)
print(f"firmware-ci-watch: {ok} ok, {len(results) - ok} bad")
if ok != len(results) or len(results) < 25:
    print("FAIL")
    sys.exit(1)
print("PASS")
