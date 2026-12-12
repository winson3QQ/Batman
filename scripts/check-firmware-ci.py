#!/usr/bin/env python3
"""check-firmware-ci.py — does the firmware repository's newest pin have a whole build that passed? (#108)

The firmware repository is a fork, and GitHub has stopped its Actions twice for the scale of its usage
(2026-10-08, 2026-11-18). Each time the API still said the workflows were active, pull requests merged
with no check at all, and nobody saw it for weeks. This check runs from this repository (not a fork),
once a day, and is red when the newest pin on the firmware main branch has no passed whole build.

A pin is the newest commit on the branch that changes batman-release.env or feeds.conf.default. It is
covered when one run of the PR workflow
  * finished with success,
  * was made on a commit that is the pin or comes after it (so the build contains the pin), and
  * has a job whose name starts with the build job's name and that itself succeeded (a run that only
    made the short checks has that job skipped, and does not count).

Exit 0 = covered. Exit 1 = not covered, or anything could not be read: an answer that is missing,
empty or malformed is never a pass.

Reads GitHub through `gh api`. Environment: FW_REPO, FW_BRANCH, FW_WORKFLOW, FW_BUILD_JOB; FW_GH is
the gh command (scripts/test-firmware-ci-watch.py puts a fake there).
"""
import json
import os
import shlex
import subprocess
import sys

REPO = os.environ.get("FW_REPO", "winson3QQ/firmware")
BRANCH = os.environ.get("FW_BRANCH", "main")
WORKFLOW = os.environ.get("FW_WORKFLOW", "build-pr-bcm2711.yml")
BUILD_JOB = os.environ.get("FW_BUILD_JOB", "Build ekh-bcm2711")
GH = shlex.split(os.environ.get("FW_GH", "gh"))  # the test puts a fake here
PIN_FILES = ("batman-release.env", "feeds.conf.default")
RUNS = 50  # how many of the newest passed runs to look through


class Unreadable(Exception):
    pass


def api(path):
    """One GET. Anything but a JSON answer is Unreadable."""
    try:
        p = subprocess.run([*GH, "api", path], capture_output=True, encoding="utf-8", errors="replace", timeout=120)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Unreadable(f"gh api {path}: {e}") from e
    if p.returncode != 0:
        raise Unreadable(f"gh api {path}: rc={p.returncode} {p.stderr.strip()[:200]}")
    try:
        return json.loads(p.stdout)
    except (ValueError, TypeError) as e:
        raise Unreadable(f"gh api {path}: not JSON") from e


def field(obj, *keys):
    """obj[k1][k2]... or Unreadable — a missing field is never a default."""
    for k in keys:
        if not isinstance(obj, dict) or k not in obj or obj[k] in (None, ""):
            raise Unreadable(f"answer has no '{'.'.join(keys)}'")
        obj = obj[k]
    return obj


def newest_pin():
    """(sha, date, file) of the newest commit on the branch that changes a pin file."""
    best = None
    for f in PIN_FILES:
        commits = api(f"repos/{REPO}/commits?sha={BRANCH}&path={f}&per_page=1")
        if not isinstance(commits, list) or not commits:
            raise Unreadable(f"no commit on {BRANCH} changes {f}")
        c = commits[0]
        got = (field(c, "commit", "committer", "date"), field(c, "sha"), f)
        if best is None or got[0] > best[0]:
            best = got
    return best[1], best[0], best[2]


def contains(pin, sha):
    """True when the commit sha is the pin or comes after it."""
    if sha == pin:
        return True
    status = field(api(f"repos/{REPO}/compare/{pin}...{sha}"), "status")
    return status in ("ahead", "identical")


def build_job_passed(run_id):
    jobs = field(api(f"repos/{REPO}/actions/runs/{run_id}/jobs?per_page=100"), "jobs")
    if not isinstance(jobs, list):
        raise Unreadable(f"run {run_id}: jobs is not a list")
    return any(
        str(j.get("name", "")).startswith(BUILD_JOB) and j.get("conclusion") == "success" for j in jobs
    )


def main():
    pin, date, pin_file = newest_pin()
    print(f"newest pin on {REPO} {BRANCH}: {pin} ({date}, {pin_file})")
    answer = api(f"repos/{REPO}/actions/workflows/{WORKFLOW}/runs?status=success&per_page={RUNS}")
    if not isinstance(answer, dict) or not isinstance(answer.get("workflow_runs"), list):
        raise Unreadable("the list of runs has no 'workflow_runs'")
    runs = answer["workflow_runs"]
    print(f"passed runs of {WORKFLOW}: {answer.get('total_count')} (looking at the newest {len(runs)})")
    for r in runs:
        run_id, sha = field(r, "id"), field(r, "head_sha")
        if not contains(pin, sha):
            continue
        if not build_job_passed(run_id):
            print(f"  run {run_id} on {sha[:12]} contains the pin but made no whole build")
            continue
        print(f"OK: run {run_id} ({r.get('event')}, {r.get('created_at')}) built {sha[:12]}, which contains the pin")
        return 0
    newest = api(f"repos/{REPO}/actions/runs?per_page=1")
    last = "none"
    if isinstance(newest, dict) and newest.get("workflow_runs"):
        last = str(newest["workflow_runs"][0].get("created_at"))
    print(f"FAIL: no passed whole build contains the pin {pin[:12]}.")
    print(f"      The newest run of any workflow in {REPO} is from: {last}.")
    print("      If that is older than the pin, GitHub may have stopped the fork's Actions: look for the")
    print(f"      banner on https://github.com/{REPO}/actions (the API does not show it).")
    return 1


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Unreadable as e:
        print(f"FAIL: could not read GitHub, so nothing was judged: {e}")
        sys.exit(1)
