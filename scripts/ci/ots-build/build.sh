#!/bin/sh
# scripts/ci/ots-build/build.sh <work dir> — #405 A group, the OTS build job's one step after the floor assertion
# (design docs/design/405-card-ots-design-v8.md §4.1 "build job" 2-7). Runs in a sparse checkout of the floor with .git
# removed; reads only deploy/ots/image/ and this directory; downloads only through fetch-pinned.sh.
#   - starts the pinned dockerd 27.3.1 (static tgz) with its own containerd, data-root, exec-root and socket under the
#     work dir; BuildKit is the one inside that dockerd (buildx docker driver); the runner's own dockerd is never used
#   - pulls postgis and rabbitmq by digest and tags them; builds OTS from deploy/ots/image with the tag set names
#   - writes images/ (three tars, images.sha256, images.size, images.tags, images.source) and sbom/ (CycloneDX 1.6)
# Environment it reads (set by Actions): GITHUB_SHA, GITHUB_RUN_ID, GITHUB_RUN_ATTEMPT, ImageOS, ImageVersion.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
. "$(dirname "$0")/common.sh"
[ "$#" = 1 ] || die "usage: build.sh <work dir>"
W=$1; mkdir -p "$W/dl" "$W/bin" images sbom
IMG=deploy/ots/image
SET=$(cat "$IMG/set")
printf '%s\n' "$SET" | grep -Eq '^ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5}$' || die "set $SET is not ots-<version>-s<k>"
VER=${SET#ots-}; VER=${VER%-s*}; K=${SET##*-s}
grep -q "^ARG OTS_TAG=$VER\$" "$IMG/Dockerfile" || die "set $SET does not match the Dockerfile's OTS_TAG"
OTS_TAG=batman/ots:$VER-arm64-s$K

# ---- the pinned engine
for t in dockerd buildx syft; do sh "$HERE/fetch-pinned.sh" --lock "$IMG/tools.lock" "$t" "$W/dl" > /dev/null; done
tar -xzf "$W/dl/dockerd" -C "$W/bin"
mkdir -p "$W/plugins"; cp "$W/dl/buildx" "$W/plugins/docker-buildx"; chmod 0755 "$W/plugins/docker-buildx"
tar -xzf "$W/dl/syft" -C "$W/bin" syft; chmod 0755 "$W/bin/syft"
E=$W/bin/docker; export PATH="$E:$PATH" DOCKER_CONFIG="$W/dcfg"; mkdir -p "$DOCKER_CONFIG/cli-plugins"
ln -sf "$W/plugins/docker-buildx" "$DOCKER_CONFIG/cli-plugins/docker-buildx"
SOCK=$W/run/docker.sock; CSOCK=$W/run/containerd.sock; mkdir -p "$W/run" "$W/data" "$W/exec" "$W/cdata"
sudo env PATH="$E:/usr/sbin:/usr/bin:/sbin:/bin" "$E/containerd" --address "$CSOCK" --root "$W/cdata" --state "$W/run/cstate" > "$W/containerd.log" 2>&1 &
sudo env PATH="$E:/usr/sbin:/usr/bin:/sbin:/bin" "$E/dockerd" --containerd "$CSOCK" --data-root "$W/data" --exec-root "$W/exec" --pidfile "$W/run/dockerd.pid" \
	-H "unix://$SOCK" --storage-driver overlay2 --bridge=none --iptables=false --ip6tables=false > "$W/dockerd.log" 2>&1 &
export DOCKER_HOST="unix://$SOCK"
i=0; until sudo -E "$E/docker" version > /dev/null 2>&1; do i=$((i + 1)); [ "$i" -lt 60 ] || die "dockerd did not come up"; sleep 1; done
D(){ sudo -E "$E/docker" "$@"; }
ENGINE=$(D version -f '{{.Server.Version}}')
[ "$ENGINE" = "$(awk '$1 == "dockerd" {print $2}' "$IMG/tools.lock")" ] || die "the build engine is $ENGINE, not tools.lock's dockerd"
[ "$(D buildx inspect --builder default | sed -n 's/^Driver: *//p' | head -n 1)" = docker ] || die "buildx default builder is not the docker driver (BuildKit inside the pinned dockerd)"

# ---- the images
while read -r ref dig; do
	case $ref in '#'*|'') continue ;; esac
	D pull -q "${ref%%:*}@$dig" > /dev/null
	D tag "${ref%%:*}@$dig" "$ref"
done < "$IMG/upstream.lock"
# the engine runs with --bridge=none (design §4.1), so RUN steps use the host network (CI 2026-12-19: "network bridge not found")
D buildx build --builder default --network host --platform linux/arm64 --provenance=false --sbom=false --load -t "$OTS_TAG" "$IMG"
TAGS=$( { echo "$OTS_TAG"; grep -v '^#' "$IMG/upstream.lock" | awk 'NF {print $1}'; } | LC_ALL=C sort)
SIZE=0
for t in $TAGS; do
	f=images/$(tarname "$t"); D save -o "$f" "$t"; sudo chown "$(id -u)" "$f"
	SIZE=$((SIZE + $(D image inspect -f '{{.Size}}' "$t")))
done
( cd images && sha256sum *.tar | sed 's/ \*/  /' | LC_ALL=C sort -k2 > images.sha256 )
printf '%s\n' "$SIZE" > images/images.size
printf '%s\n' "$TAGS" > images/images.tags
printf 'set=%s run=%s attempt=%s commit=%s runner=%s engine=%s engine_sha256=%s\n' "$SET" "$GITHUB_RUN_ID" \
	"$GITHUB_RUN_ATTEMPT" "$GITHUB_SHA" "${ImageOS:-unknown}/${ImageVersion:-unknown}" "$ENGINE" \
	"$(awk '$1 == "dockerd" {print $4}' "$IMG/tools.lock")" > images/images.source

# ---- SBOM (CycloneDX 1.6), one per tar
for f in images/*.tar; do
	n=$(basename "$f" .tar)
	"$W/bin/syft" "docker-archive:$f" -q -o "cyclonedx-json@1.6=sbom/sbom-$n.cdx.json"
	python3 -I "$HERE/ots_sbom.py" "sbom/sbom-$n.cdx.json" "$(basename "$f")" "$SET" "$(sha256sum < "$f" | cut -d' ' -f1)"
done
sudo kill "$(sudo cat "$W/run/dockerd.pid")" 2>/dev/null || true
say "images/ and sbom/ written for $SET"
