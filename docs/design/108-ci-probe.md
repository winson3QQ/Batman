# #108 CI probe (2026-12-14) — evidence for design v6

A throw-away branch `scratch/108-ci-probe` in winson3QQ/firmware (from origin/main 30c5aec; commits 6fd60aa, 7053217;
only four probe workflow files, no firmware build). The branch was deleted after the runs; the runs stay in Actions.
Caller workflows had top-level `permissions: contents: read`, like every caller of build-firmware.yml (readers.txt §1).

| # | Question | Run | Result (raw) |
|---|---|---|---|
| P1 | Does a called workflow's job output reach the caller through `workflow_call.outputs`? | 49241049967 | `sums output from build job: [aa69d59a…76897  a.bin]` — **yes** |
| P2 | Can a later job in the same run, with only `contents: read`, overwrite another job's artifact (`upload-artifact@cf430e03`, `overwrite: true`)? | 49241049967 | `downloaded out/a.bin: tampered by the sbom job` — **yes** (review H-1 confirmed) |
| P3 | Does comparing against the build job's `sums` output catch it? | 49241049967 | `PROBE: sums MISMATCH -> overwrite happened and the check caught it` — **yes** |
| P4 | Job names the API reports for called-workflow jobs | 49241049967 | `Build probe / Build probe`, `Build probe / SBOM probe` — **"<caller job name> / <called job name>"** (review I-3 / J-6 confirmed) |
| P5 | Can a called job ask for `actions: read` when the caller grants `contents: read`? | 49241174338 | `startup_failure`: "The nested job 'ask' is requesting 'actions: read', but is only allowed 'actions: none'." — **no; the whole run fails to start** (review I-1 / J-5 confirmed) |
| P6 | Can a job download this run's artifacts with only `contents: read`? | 49241049967 (`check` job) | both `download-artifact` steps succeeded — **yes**, `actions: read` is not needed |

Note: run 49241049464 / 49241047752 failed on a YAML error in my first probe file (`run: echo "PROBE: …"`, a colon in a
plain scalar), not on permissions; fixed in 7053217 and re-run as 49241174338.

## P7 (2026-12-14, Batman-P — private) — can a job with no permissions get the SBOMs and nothing else?

Throw-away branch `scratch/108-p7` in winson3QQ/Batman-P (from origin/main 4ba792b; one probe workflow file); deleted
after the run. Run 49252020883: job `collect` (`permissions: contents: read`, checkout pinned to 11bd7190…, sparse,
`persist-credentials: false`) uploads an artifact; job `scan` (`permissions: {}`) downloads it.

| # | Question | Result (raw) |
|---|---|---|
| P7a | Does a `permissions: {}` job get the artifact of a `contents: read` job of the same run? | `PROBE: downloaded: {"probe":"p7"}` — **yes** |
| P7b | Can that job's `GITHUB_TOKEN` read the private repository? | `PROBE: token reading this repo's contents -> HTTP 403` — **no** |
