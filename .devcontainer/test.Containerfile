# Beluga test container: the repository copied into the dev image, dependencies installed, then `make check`
# (every linter, every test, the desktop end-to-end run). `make container-check` builds and runs it.
# Build context: the repository root (.containerignore keeps local build output and localspace/ out).
ARG BASE=localhost/beluga-dev
FROM ${BASE}
COPY --chown=dev:dev . /work
RUN make setup
ENV BELUGA_PASSPHRASE="test container, not a secret" BELUGA_KEYRING=off
CMD ["make", "check"]
