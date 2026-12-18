# Development guide

Beluga is one repository: a shared app protocol, two nodes that speak it (Go on go-libp2p, Python on raw sockets, ADR
0004), and the apps on top. This page says where a change belongs, how to check it, and the rules every change follows.
[CONTRIBUTING.md](../CONTRIBUTING.md) says how it gets in.

## Where to work

| Change touches | Go to | Read first |
|----------------|-------|------------|
| Go node, CLI, terminal app | `beluga-go/` | [`beluga-go/DEVELOPMENT.md`](../beluga-go/DEVELOPMENT.md) |
| Desktop app (Wails, Svelte) | `beluga-go/desktop/`, `beluga-go/internal/{client,desktop}` | the same |
| Android app (Compose, gomobile) | `beluga-android/`, `beluga-go/mobile/` | [`beluga-android/README.md`](../beluga-android/README.md) |
| Python node | `beluga-py/` | [`beluga-py/DEVELOPMENT.md`](../beluga-py/DEVELOPMENT.md) |
| App protocol (messages, invites, identity) | `spec/` **and both nodes** | [`spec/README.md`](../spec/README.md) |
| Local control API (apps and CLI to node) | `spec/local-api.md` **and both nodes** | [`spec/local-api.md`](../spec/local-api.md) |
| Security and privacy claims | `docs/threat-model.md`, `PRIVACY.md` | keep both in sync with the code (in place or planned) |
| Design system (type, spacing, colour roles) | `assets/brand/` | [`assets/brand/design-system.md`](../assets/brand/design-system.md) |
| Landing page and docs site | `beluga-web/` | [`beluga-web/README.md`](../beluga-web/README.md) (the spec, privacy and threat-model pages are synced: never edit them there) |
| Multi-node tests | `testbed/` | [`testbed/README.md`](../testbed/README.md) |

## Commands

```sh
make setup && make check         # everything: every linter, every test, the desktop e2e
make container-check             # the same inside the test container (.devcontainer/), nothing else installed
make test e2e JUNIT=test-results COVER=test-results/coverage   # JUnit XML + coverage reports, as CI keeps them
cd beluga-go && make test        # go test -race ./...
cd beluga-py && uv run pytest    # never bare pytest, python or pip
cd beluga-py && uv run scripts/gen_vectors.py   # regenerate spec/vectors after an app-protocol change
cd beluga-web && pnpm build                     # docs site (syncs spec/, PRIVACY.md and the threat model first)
uv run --script assets/tools/draw_portraits.py assets    # redraw the app icon and the contact portraits
```

## Guardrails

- **App-protocol changes are atomic:** `spec/app-protocol.md` + `spec/vectors/` + `beluga-go` + `beluga-py` in the same change.
- **No dedicated infrastructure** (§1.3): no servers, no default third-party relays. Relays are contacts (ADR 0005).
  The one outside network allowed is Tor, as an untrusted transport for reaching people on other networks (ADR 0018).
- **Users configure nothing; ease of use, privacy and security come first:** [`docs/standards/product.md`](standards/product.md).
- **No custom crypto, no telemetry.**
- **tailcat** is a benchmark baseline only (`-tags tailcat`), never part of a node. See ADR 0002.
- Never log keys, plaintext, invites or peer IPs.
- Don't hand-edit generated `assets/` files: change the tool in `assets/tools/` and run it again. Ask before adding dependencies.

## Releasing

The notes users see come from `CHANGELOG.md`, so they stay hand-written under `[Unreleased]` as changes land.

1. On an up-to-date `main`: `make release VERSION=0.1.0-alpha.8 PR=1`. `scripts/release.sh` gives the notes their
   version heading, sets the version in `beluga-py`, checks the notes that `release.yml` will publish, and opens the
   release PR (`release: <version>`). Leave out `PR=1` to look at the commit first.
2. Once that PR is merged, tag `main`: `git tag -a v<version> -m "Beluga <version>" && git push origin v<version>`.
   `release.yml` builds, signs and publishes everything; approve its `pypi` job under Review deployments.

## Repo hygiene

- **Branch for every change.** `main` gets no direct commits. Branch from an
  up-to-date `main` as `<type>/<topic>`: `feat/desktop-files`, `fix/py-slot-wait`, `docs/nat-guide`, `test/…`,
  `chore/…`, `refactor/…`.
- **Commits:** [Conventional Commits](https://www.conventionalcommits.org/) with the area as scope
  (`feat(desktop): …`, `fix(py): …`, `docs(spec): …`); imperative subject ≤ 72 characters; the body says why. One
  logical change per commit; app-protocol changes stay atomic (Guardrails) in one commit or one PR.
- **Pull request for every change into `main`:** what and why, how it was tested (commands and results), and the
  checklist: protocol atomic, docs and `PRIVACY.md`/threat model in sync, `CHANGELOG.md` under `[Unreleased]` for
  anything a user would notice. Squash or rebase merge (linear history); delete the branch after.
- **Optimization and security are requirements, not extras.** Every change weighs what it costs (download and binary
  size, speed, memory, battery) and what it exposes (keys, permissions, signing, network surface, new dependencies).
  The pull request says what was measured and checked for both. Never trade security for size or speed.
- **Lint and tests before every commit** for what you touched, all green (`make lint test` at the root runs them
  all; `make check` adds the desktop e2e):

  | Touched | Run |
  |---------|-----|
  | `beluga-go/` | `make vet lint test` (+ `make integration` for node, API or client changes) |
  | `beluga-go/desktop/` | `pnpm run check && pnpm test` in `frontend/`, golangci-lint with `--build-tags server`, `bash frontend/e2e/run.sh` |
  | `beluga-py/` | `uv run ruff check . && uv run ruff format --check . && uv run mypy && uv run pytest` |
  | `beluga-web/` | `pnpm check && pnpm build` |
  | `spec/` | `uv run scripts/gen_vectors.py`, then both implementations' tests |

- **Shell scripts** are POSIX sh code (`shellcheck --shell=sh` in `make lint-repo`, whatever the shebang says)
  with `#!/usr/bin/env bash` as the shebang. Use `#!/bin/sh` only where bash may be missing (package install hooks,
  minimal containers). The testbed's evaluation scripts are the one exception: Bash, checked as Bash, converted when
  each is next re-run.

  ```sh
  Bad:  #!/bin/bash                     Good: #!/usr/bin/env bash
        pids+=($!); [[ -S $sock ]]            pids="$pids $!"; [ -S "$sock" ]
        port=$((34200 + RANDOM % 700))        port=$((34200 + $(od -An -N2 -tu2 /dev/urandom | tr -d ' ') % 700))
  ```
- **CI is mandatory:** a PR merges only when every job in `.github/workflows/ci.yml` is green. Never skip, disable or
  weaken a check (`--no-verify`, `t.Skip`, `xfail`, lowering lint rules) to get green; fix the cause. Never force-push
  `main`.
- **Workflows:** every action is pinned to a commit with its version in a comment (`@<sha> # v7.0.1`), so
  Dependabot can update it and nobody can move it under us; checkouts keep no credentials; release builds use no
  caches; permissions are read-only unless a job needs more, and then only that job. `make lint-repo` checks all of
  it (zizmor) next to actionlint.
- **Flaky tests:** a test that passes and fails on the same code is a bug, in the test or in the code, and is fixed
  at the cause. Never retry in CI, never skip or delete it, never just raise a timeout until it passes.
  - Wait for the outcome, not for the clock: poll for the state with a generous ceiling (`patience` in the node
    tests), or wait for the event. A ceiling ends a broken test; it never delays a working one.
  - Assert the property, not a speed: "the small file arrives while the offers are still unanswered", not "within
    2 s". A real speed requirement belongs in a benchmark.
  - Timers, backoff and retries: `testing/synctest` (fake clock) where no real network is involved.
  - CI keeps every run's JUnit results (job summary + artifacts). `nightly.yml` repeats every suite on all three
    systems and fuzzes the parsers; a failure there opens an issue labelled `flaky`. Fix it within a week; until
    then it stays in the issue, not in a skip.
- Check `git status` before each commit: no secrets, no build output or caches (add them to `.gitignore` instead).
