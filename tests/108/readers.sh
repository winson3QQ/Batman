#!/bin/bash
# tests/108/readers.sh — #108: list, from code, the callers and readers of each interface the SBOM design changes,
# searched BY KIND OF READER (review round 6, K-1: a search by name missed readers that read a whole workflow file,
# readers of a run's overall conclusion, implicit `needs` gates and wildcard artifact downloads). The kinds are:
#   K1 by name        a reader that names the interface (artifact, job, file, function)
#   K2 whole-file     a lint or script that reads workflow files as text (any change to the text can change it)
#   K3 conclusion     a reader of a job/run result or status (needs.*.result, conclusion, status=success)
#   K4 needs gate     a job that waits on a job or reusable call the design changes (`needs:`)
#   K5 wildcard       a download or glob that would pick up a NEW artifact or file (pattern:, merge-multiple, *)
#   K6 API job names  a reader of job names from the GitHub API
#   K7 permissions    the permission ceiling of every workflow that calls the changed one
#   K8 stored records a reader of what release_sign writes (sign-records.jsonl, record.json, sign.log, attestation-*,
#                     releases/<v>/), including the private records repo (optional 7th argument: Batman-P clone)
# Known gaps (cannot be found by grep; the design lists them by hand): people and the GitHub UI, the owner's
# Batman-P checkout, readers in other repositories, and anything that builds a name at run time.
#
#   tests/108/readers.sh <Batman clone> <Batman ref> <Batman #405 ref> <firmware clone> <firmware ref> [<firmware #405 ref>] [<Batman-P clone>]
#
# Read-only: `git grep` on the named refs, nothing checked out, nothing written. Every section prints the exact
# command and its full output; an empty result is printed as "(none)" so a missing section cannot look clean.
set -u
export MSYS_NO_PATHCONV=1   # Git Bash: keep "ref:path" arguments as they are
B=${1:?Batman clone}; BR=${2:?Batman ref}; B405=${3:?Batman #405 ref}; F=${4:?firmware clone}; FR=${5:?firmware ref}; F405=${6:-}; BP=${7:-}

sec() { printf '\n## %s\n' "$1"; }
g() { # g <repo> <ref> <grep options and patterns...> -- <paths...>
	local repo=$1 ref=$2; shift 2
	local pat=() paths=()
	while [ $# -gt 0 ] && [ "$1" != -- ]; do pat+=("$1"); shift; done
	[ $# -gt 0 ] && shift; paths=("$@")
	printf '$ git -C %s grep -n %s %s -- %s\n' "$(basename "$repo")" "${pat[*]}" "$ref" "${paths[*]}"
	local out; out=$(git -C "$repo" grep -n "${pat[@]}" "$ref" -- "${paths[@]}" 2>&1)
	if [ -n "$out" ]; then printf '%s\n' "$out"; else echo "(none)"; fi
}
refs_fw() { echo "$FR"; [ -n "$F405" ] && echo "$F405"; }
refs_bm() { echo "$BR"; echo "$B405"; }

sec "1. Callers of the reusable build-firmware.yml (and each caller's permissions and trigger)"
for r in $(refs_fw); do
	g "$F" "$r" -e 'uses: *\./\.github/workflows/build-firmware\.yml' -- .github/workflows
	for wf in $(git -C "$F" grep -l -e 'uses: *\./\.github/workflows/build-firmware\.yml' "$r" -- .github/workflows 2>/dev/null | sed "s|^$r:||"); do
		printf -- '- %s @ %s: ' "$wf" "$r"
		git -C "$F" show "$r:$wf" | awk '/^on:/{o=1} o&&/^[a-z]/&&!/^on:/{o=0} o' | tr -s ' \n' ' ' | cut -c1-200; echo
		printf '  permissions: '; git -C "$F" show "$r:$wf" | grep -n -A3 'permissions:' | tr -s ' \n' ' ' | cut -c1-240; echo
	done
done

sec "2. Readers of the build job's result or name (needs.<job>.result, 'Build ekh-bcm2711', 'Build \${{ inputs.board }}')"
for r in $(refs_fw); do g "$F" "$r" -e 'needs\.[a-z0-9_-]*\.result' -e 'Build [$][{][{] inputs[.]board' -- .github scripts; done
for r in $(refs_bm); do g "$B" "$r" -e 'Build ekh-bcm2711' -e 'FW_BUILD_JOB' -e 'BUILD_JOB' -- .github scripts tests tools; done

sec "3. Producers and readers of the firmware artifact names (firmware-<board>, release-<board>, ab-payload)"
for r in $(refs_fw); do g "$F" "$r" -e 'firmware-[$][{][{]' -e 'firmware-ekh' -e 'release-ekh' -e 'ab-payload' -- .github scripts; done
for r in $(refs_bm); do g "$B" "$r" -e 'firmware-ekh' -e 'release-ekh' -e 'ab-payload-' -- scripts tests tools .github docs/flashing-and-recovery.md; done

sec "4. The release file list (payload.tar.gz boot.img boot.sig root.squashfs kernel.config) and its readers"
for r in $(refs_fw); do g "$F" "$r" -e 'kernel\.config' -- .github; done
for r in $(refs_bm); do g "$B" "$r" -e 'FILES\b' -e '"kernel\.config"' -e 'kernel\.config' -- scripts/lib/release_sign.py scripts/release-sign.sh tests/405; done

sec "5. Readers of the payload's SHA256SUMS member"
for r in $(refs_bm); do g "$B" "$r" -e 'SHA256SUMS' -- scripts feed tests ':!tests/108'; done

sec "7. Uses of release-sign row names R18..R20 (collision check) and of threat-model R18"
for r in $(refs_bm); do g "$B" "$r" -e '"R18"' -e '"R19"' -e '"R20"' -- scripts tests; done

sec "8. Workflow permission ceilings in the firmware repo (top-level permissions of every workflow)"
for r in $(refs_fw); do
	for wf in $(git -C "$F" ls-tree --name-only "$r" .github/workflows/ | grep '\.yml$'); do
		printf -- '- %s @ %s: ' "$wf" "$r"; git -C "$F" show "$r:$wf" | awk '/^permissions:/{p=1;print;next} p&&/^  /{print;next} p{exit}' | tr -s ' \n' ' '; echo
	done
done

sec "9. Batman release-scan.yml and other SBOM producers"
for r in $(refs_bm); do g "$B" "$r" -e 'sbom' -e 'syft' -e 'grype' -- .github; done

sec "K2. Whole-file readers of workflow files (lints and scripts that read .github/workflows as text)"
for r in $(refs_bm); do g "$B" "$r" -e '\.github/workflows' -e 'lint_workflows' -e 'lint-workflows' -- scripts tests tools; done
for r in $(refs_fw); do g "$F" "$r" -e 'lint-workflows' -e '\.github/workflows' -- .github scripts; done

sec "K3. Readers of a job or run conclusion / status"
for r in $(refs_fw); do g "$F" "$r" -e '\.result' -e 'conclusion' -e 'if: *always' -e 'if: *failure' -- .github scripts; done
for r in $(refs_bm); do g "$B" "$r" -e 'conclusion' -e 'status=success' -e '"status"' -- scripts tools .github; done

sec "K4. needs gates on the reusable call (every job that waits on a job named after a build-firmware call)"
for r in $(refs_fw); do g "$F" "$r" -e 'needs:' -- .github/workflows; done

sec "K5. Wildcard readers that a new artifact or file could reach"
for r in $(refs_fw); do g "$F" "$r" -e 'pattern:' -e 'merge-multiple' -e 'download-artifact' -e 'artifacts/\$' -- .github; done
for r in $(refs_bm); do g "$B" "$r" -e 'gh run download' -e 'download-artifact' -e 'pattern:' -- scripts tools .github tests; done

sec "K6. Readers of job names from the GitHub API"
for r in $(refs_bm); do g "$B" "$r" -e '/jobs' -e 'jobs?per_page' -e '\.get("name"' -- scripts tools .github; done

sec "K8. Readers of the stored signing records (sign-records.jsonl, record.json, sign.log, attestation-*, releases/<v>/)"
for r in $(refs_bm); do g "$B" "$r" -e 'sign-records\.jsonl' -e 'record\.json' -e 'sign\.log' -e 'attestation-' -e 'releases/' -- scripts tests tools .github; done
if [ -n "$BP" ]; then g "$BP" origin/main -e 'sign-records' -e 'record\.json' -e 'releases/' -e 'attestation-' -- . ; else echo "(Batman-P clone not given: K8 for the private repo NOT searched)"; fi
