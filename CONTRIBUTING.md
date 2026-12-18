# Contributing to Beluga

Beluga is open. Bring ideas, fork it, or build something of your own on top of it: all of that is welcome. This page
says how to get a change into this repository.

## Ideas, questions, bugs

Open an issue: there are forms for bugs, feature ideas, questions, accessibility problems and flaky tests
([SUPPORT.md](SUPPORT.md) says where to look first). For a security problem, **don't** open an issue: see
[SECURITY.md](SECURITY.md).

## Changes: issue first, then a pull request

- **Small fixes** (a typo, a clear bug with an obvious fix, a missing test): open a pull request directly.
- **New features and big changes** (anything that touches the app protocol in `spec/`, the local API, the
  architecture, the privacy model, or adds a dependency): **open an issue first**. We talk it through there, and once
  there's agreement on the direction, you make the pull request. That saves you from building something that can't be
  merged.

## What every pull request needs

- **Lint and tests pass**, locally and in CI. CI is mandatory: a pull request is merged only when every job is green,
  and checks are never skipped or weakened to get there. `make check` at the repository root runs everything; the
  [test container](#dev-and-test-containers) does the same with all the tools installed.
- **New behaviour comes with tests.** A feature adds tests for what it does, and a bug fix adds a test that fails
  without the fix, in the same pull request. Tests wait for outcomes, not the clock: no test may pass or fail by luck
  ([the development guide](docs/development.md)).
- **A review.** A maintainer reviews every pull request and merges it once CI is green (branch protection enforces
  the CI; who the maintainers are: [GOVERNANCE.md](GOVERNANCE.md)). Everyone here follows the
  [Code of Conduct](CODE_OF_CONDUCT.md).
- **Good repo hygiene** (the full rules are in [the development guide](docs/development.md#repo-hygiene)):
  - one branch per change, named `<type>/<topic>` (`feat/desktop-files`, `fix/py-slot-wait`, `docs/nat-guide`);
  - a pull request title that is a Conventional Commit subject (it becomes the squash commit; the `pr` check
    tells you if it isn't, and asks for a CHANGELOG line on a `feat`, `fix` or `perf` change);
  - [Conventional Commits](https://www.conventionalcommits.org/) with the area as scope (`feat(desktop): …`,
    `fix(py): …`), one logical change per commit, and a body that says why;
  - app-protocol changes are atomic: `spec/app-protocol.md`, `spec/vectors/`, the Go node and the Python node change
    together, in one pull request;
  - docs, `PRIVACY.md` and the threat model stay in sync with the code, and `CHANGELOG.md` gets a line under
    `[Unreleased]` for anything a user would notice;
  - no secrets, build output or caches in commits.
- **The project's rules hold:** no servers or default third-party relays, no custom crypto, no telemetry, and nothing
  logs keys, message text, invites or peer IP addresses. [docs/standards/](docs/standards/) has the details.

## Using AI tools

I don't mind AI tools in this project, as long as **you** understand what you're submitting. You should know the
architecture ([docs/architecture.md](docs/architecture.md)), the language you're writing in, and how the parts you
touch work, and you should be able to explain and defend why you chose the direction you did. "The tool wrote it" is
not an answer in a review. If you can't explain a change, it isn't ready.

## Art and media

I'm not the biggest fan of AI-generated media. If you're an artist and want to contribute (Balu emotes, stickers,
icons, illustrations, the Belu Hand font), that would be great: open an issue and show what you have in mind. Generated
brand files in `assets/` come from `assets/tools/slice_sheet.py`; new art goes into the source sheet, not straight
into the generated files.

## Dev and test containers

- **Dev container:** open the repository in VS Code (or any tool that reads `.devcontainer/`) and choose "Reopen in
  Container". It has Go, Python with uv, Node with pnpm, the Wails CLI, the GTK/WebKit libraries for the desktop app,
  and potrace for the brand tools.
- **Test container:** `make container-check` builds the same image and runs `make check` inside it, so you get the
  CI result on your machine with nothing installed but Docker or Podman.

## Where things are

Start with [docs/development.md](docs/development.md): it maps each kind of change to the folder and the doc to read
first. Each node has its own `DEVELOPMENT.md` (`beluga-go/`, `beluga-py/`) with its commands and style rules.

## License

By contributing you agree that your contribution is licensed under the project's [MIT License](LICENSE).
