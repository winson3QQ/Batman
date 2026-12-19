# Batman payload: OpenTAKServer (TAK server) — arm64, non-root by design. #405 A group (design
# docs/design/405-card-ots-design-v8.md §4.1): built by .github/workflows/ots-images.yml from THIS directory only (its
# .dockerignore lets in the Dockerfile and the two locks); every input is pinned:
#   base   python:3.13 (Debian trixie) by its linux/arm64 manifest digest
#   apt    one Debian snapshot (apt --snapshot)
#   OTS    tag 1.7.13 == commit 67903c26d95552738d85be4bc3c3ff3321378dbe (checked), patched (ots-1.7.13-pypi-removed.patch:
#          two dependencies gone from PyPI, as upstream did in 1.7.14), built into a wheel with the hashed
#          build requirements and --no-build-isolation, installed with the hashed runtime lock (--require-hashes)
# One image serves all four OTS service roles via command override (ots / cot_parser / eud_handler / eud_handler --ssl).
# CA + DB schema are created at deploy time by the app on first boot (not baked in).
FROM python:3.13@sha256:ff193a07a7f08027463353cfe9a00e8decf42ce0cac54bc4b6f51d51f70c5a1f

ARG DEBIAN_SNAPSHOT=20261219T000000Z
ARG OTS_TAG=1.7.13
ARG OTS_COMMIT=67903c26d95552738d85be4bc3c3ff3321378dbe

RUN addgroup --gid 1024 ots \
 && adduser --home /app --disabled-password --gecos "" --force-badname --gid 1024 ots \
 && apt-get update --snapshot "$DEBIAN_SNAPSHOT" \
 && apt-get install -y --no-install-recommends ffmpeg git \
 && rm -rf /var/lib/apt/lists/*

USER ots
WORKDIR /app
COPY --chown=ots:ots build-requirements.lock requirements.lock ots-1.7.13-pypi-removed.patch /app/locks/
# a lock without hashes would install nothing in hash mode and ship an image without its dependencies: refuse it
RUN grep -q -- '--hash=sha256:' /app/locks/build-requirements.lock \
 && grep -q -- '--hash=sha256:' /app/locks/requirements.lock \
 && python -m venv /app/build-venv \
 && /app/build-venv/bin/pip install --no-cache-dir --require-hashes --no-deps -r /app/locks/build-requirements.lock
RUN git clone --no-checkout https://github.com/brian7704/OpenTAKServer.git /app/src \
 && cd /app/src && git checkout -q "$OTS_COMMIT" \
 && [ "$(git rev-parse "refs/tags/$OTS_TAG^{commit}")" = "$OTS_COMMIT" ] \
 && git apply /app/locks/ots-1.7.13-pypi-removed.patch \
 && /app/build-venv/bin/pip wheel --no-cache-dir --no-deps --no-build-isolation -w /app/wheel . \
 && rm -rf /app/src /app/build-venv
RUN python -m venv /app/venv \
 && /app/venv/bin/pip install --no-cache-dir --require-hashes -r /app/locks/requirements.lock \
 && /app/venv/bin/pip install --no-cache-dir --no-deps /app/wheel/*.whl \
 && rm -rf /app/wheel
ENV PATH="/app/venv/bin:$PATH"
WORKDIR /app/opentakserver

EXPOSE 8081
ENTRYPOINT ["opentakserver"]
STOPSIGNAL SIGINT
HEALTHCHECK --interval=1m CMD curl --fail http://localhost:8081/api/health || exit 1
