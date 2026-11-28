# AGENTS.md — Beluga (monorepo router)

Privacy-preserving, server-less P2P chat + file exchange. One shared app protocol, two implementations: Go on go-libp2p, Python on raw sockets (ADR 0004).
Mascot: **Balu**.

## Where to work

| Task touches… | Go to | Read first |
|---------------|-------|------------|
| Go node | `beluga-go/` | [`beluga-go/AGENTS.md`](beluga-go/AGENTS.md) |
| Desktop app (Wails) | `beluga-go/desktop/` + `beluga-go/internal/{client,desktop}` | `localspace/plans/gui-research-and-plan.md` |
| Android app (Compose + gomobile) | `beluga-android/` + `beluga-go/mobile/` | [`beluga-android/README.md`](beluga-android/README.md) |
| Design system (type, spacing, colour roles) | `assets/brand/system.css` + `design-system.md` | [`assets/brand/design-system.md`](assets/brand/design-system.md) |
| Python prototype | `beluga-py/` | [`beluga-py/AGENTS.md`](beluga-py/AGENTS.md) |
| App protocol (messages, invites, identity) | `spec/` **+ both impls** | [`spec/README.md`](spec/README.md) |
| Local control API (CLI ↔ node) | `spec/local-api.md` **+ both impls** | [`spec/local-api.md`](spec/local-api.md) |
| Security / privacy claims | `docs/threat-model.md` + `PRIVACY.md` | keep both in sync with the code (in place vs planned) |
| Landing page + docs | `beluga-web/` | [`beluga-web/README.md`](beluga-web/README.md) (Astro + Starlight, pnpm; spec/privacy pages are synced, never edit them there) |
| Multi-node tests | `testbed/` | `bash testbed/demo.sh` (Go pair + Python pair, same scenario, comparison table) |

## Commands (quick)

```sh
make setup && make check         # everything: every linter, every test, the desktop e2e (root Makefile)
make container-check             # the same inside the test container (.devcontainer/), nothing else installed
cd beluga-go && make test        # go test -race ./...
cd beluga-py && uv run pytest    # never bare pytest/python/pip
cd beluga-py && uv run scripts/gen_vectors.py   # regenerate spec/vectors after an app-protocol change
cd beluga-web && pnpm build                     # docs site (syncs spec/, PRIVACY.md, threat model first)
uv run --script assets/tools/slice_sheet.py localspace/brand-source/beluga-emotes-sheet.jpg assets  # regenerate brand assets (needs potrace)
```

## Layout

```
beluga/
├── spec/          # wire protocol + vectors/ (source of truth)
├── beluga-go/     # cmd/, internal/<layer>/
├── beluga-py/     # src/beluga/<layer>/, tests/
├── beluga-android/ # Compose app; the Go core is beluga-go/mobile (gomobile AAR, built by build-core.sh)
├── beluga-web/    # landing + docs site (Astro + Starlight)
├── docs/          # architecture, adr/, standards/ (design docs only)
├── assets/        # brand/, emotes/, icons/, fonts/, glyphs/, tools/ (generated)
├── testbed/       # container compose for N-node evaluation
├── .devcontainer/ # dev container + test container (make container-check)
├── .github/       # CI, release, labels, templates, Dependabot
└── localspace/    # notes and local files (private, git-ignored)
```

## Handoff (session continuity)

`localspace/HANDOFF.md` is the only file to read at session start. It is git-ignored, and the next agent continues from it.

- **Start:** read `HANDOFF.md` only. Open `localspace/handoff/log-*.md` only if the user asks or HANDOFF links a specific entry.
- **End of every task:** update HANDOFF in place:
  - rewrite **Now** and **Next**
  - prepend one line to **Recent** (`YYYY-MM-DD · what · where`)
  - move items in or out of **Blocked**
- **Hard cap: 60 lines.** Keep at most 5 lines in Recent. When a sixth is added, move the oldest to `localspace/handoff/log-YYYY-MM.md` (append-only).
- **Pointers, not content:** link to files, ADRs and PRs. No code, diffs, logs or explanations. One line per item.

```md
Bad:  - Fixed the matte. The issue was that alpha used distance-to-sky so enclosed strokes… (5 lines)
Good: - 2026-11-14 · emote matte fix (holes + fringe) · assets/tools/slice_sheet.py
```

## Output hygiene (AI marks)

Watermark remover: `W="${WATERMARKS_REMOVER:-$HOME/github/watermarks-remover}/service/scripts"` (stdlib Python; set `WATERMARKS_REMOVER` if your checkout lives elsewhere).

- **After writing any prose or asset file** (`*.md`, `*.odt`, `*.pdf`, `*.svg`, `*.png`, `*.html`):
  `python3 -I $W/clean_file.py --in-place <file>`, then `python3 -I $W/inspect_file.py <file>`. Delete the `*.bak` it leaves.
- Never run it on source code, lockfiles, fonts, or `localspace/` originals.
- Leave no AI author names in documents: ODT comment and tracked-change authors are "Reviewer".
- **Wording pass (statistical phrasing) is not done inline.** Append the file to `localspace/humanize/QUEUE.md`.
  An opencode agent processes the queue per `localspace/humanize/BRIEF.md` (`bash localspace/humanize/run.sh`).

```sh
Bad:  python3 -I $W/clean_file.py --in-place beluga-go/internal/wire/wire.go   # code: never
Good: python3 -I $W/clean_file.py --in-place docs/architecture.md && echo "- [ ] beluga/docs/architecture.md" >> localspace/humanize/QUEUE.md
```

## Guardrails

- **App-protocol changes are atomic:** `spec/app-protocol.md` + `spec/vectors/` + `beluga-go` + `beluga-py` in the same change.
- **No dedicated infrastructure** (§1.3): no servers, no default third-party relays. Relay service is opt-in for volunteer peers.
- **No custom crypto, no telemetry.**
- **tailcat** is a benchmark baseline only (`-tags tailcat`), never part of a node. See ADR 0002.
- Never log keys, plaintext, invites or peer IPs.
- Never modify originals in `localspace/` (write `*_revised.*` copies). Don't hand-edit generated `assets/` files; fix the slicer and regenerate. Ask before adding dependencies.

## Repo hygiene

- **Branch for every change.** `main` gets no direct commits (the initial import was the only one). Branch from an
  up-to-date `main` as `<type>/<topic>`: `feat/desktop-files`, `fix/py-slot-wait`, `docs/ch4-nat`, `test/…`,
  `chore/…`, `refactor/…`.
- **Commits:** [Conventional Commits](https://www.conventionalcommits.org/) with the area as scope
  (`feat(desktop): …`, `fix(py): …`, `docs(spec): …`); imperative subject ≤ 72 characters; the body says why. One
  logical change per commit; app-protocol changes stay atomic (Guardrails) in one commit or one PR.
- **Pull request for every change into `main`:** what and why, how it was tested (commands and results), and the
  checklist: protocol atomic, docs and `PRIVACY.md`/threat model in sync, `CHANGELOG.md` under `[Unreleased]` for
  anything a user or the thesis would notice. Squash or rebase merge (linear history); delete the branch after.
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
- **Agents** commit on their branch as work is finished and verified; they push and open PRs when the user asks, and
  never merge. Check `git status` before each commit: no secrets, no `localspace/`, no build output or caches (add
  them to `.gitignore` instead).

## References

- Architecture: [`docs/architecture.md`](docs/architecture.md) · Related work (private): `localspace/research/research.md`
- Decisions: [`docs/adr/`](docs/adr/) · Security: [`docs/standards/security.md`](docs/standards/security.md)
- Brand (palette, emotes): [`assets/brand/palette.md`](assets/brand/palette.md)
