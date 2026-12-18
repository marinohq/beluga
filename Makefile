# Beluga: one entry point for every check. CI runs the same targets per job (.github/workflows/ci.yml).
#   make setup            install the project's dependencies (uv, pnpm) and generate the desktop bindings
#   make lint | test | e2e | check (= all three); JUNIT=dir also writes JUnit XML results there, COVER=dir coverage reports
#   make container-check  the same in the test container (.devcontainer/), with nothing installed but Docker/Podman
#   make release VERSION=0.1.0-alpha.8 [PR=1]  the release commit on release/<version> (scripts/release.sh)
ENGINE  ?= $(shell command -v podman 2>/dev/null || command -v docker)
GOLANGCI := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
ACTIONLINT := go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
ZIZMOR := uvx zizmor@1.33.1
DESKTOP := beluga-go/desktop
FRONT   := $(DESKTOP)/frontend

# A belugad that a test starts never touches the developer's keyring.
export BELUGA_KEYRING := off

.PHONY: setup bindings lint test e2e check container-check dev-image \
	lint-go lint-desktop lint-py lint-web lint-repo test-go test-desktop test-py release

setup: bindings
	cd beluga-py && uv sync --locked
	cd beluga-web && pnpm install --frozen-lockfile
	cd $(FRONT) && pnpm install --frozen-lockfile

# Server mode needs no GTK/WebKit (cgo off), so bindings generate the same on every machine.
bindings:
	cd $(DESKTOP) && CGO_ENABLED=0 wails3 generate bindings -f '-tags server' -clean=true -ts

lint: lint-go lint-desktop lint-py lint-web lint-repo
lint-go:
	$(MAKE) -C beluga-go vet lint
lint-desktop: bindings
	cd $(DESKTOP) && CGO_ENABLED=0 go vet -tags server ./... && CGO_ENABLED=0 $(GOLANGCI) run --build-tags server --config ../.golangci.yml ./...
	cd $(FRONT) && pnpm run check
lint-py:
	cd beluga-py && uv run ruff check . && uv run ruff format --check . && uv run mypy
lint-web:
	cd beluga-web && pnpm check
# Workflows: actionlint (syntax, types, shell) and zizmor (security: injection, credentials, permissions, caches,
# unpinned actions, Dependabot cooldown); offline, so it needs no token.
# Shell scripts: POSIX sh code everywhere except the testbed (checked as sh whatever the shebang says); the testbed
# evaluation scripts are Bash. Shebangs: #!/usr/bin/env bash, or #!/bin/sh where bash may be missing (package hooks,
# minimal containers). docs/development.md "Repo hygiene".
SH_POSIX = $$(git ls-files '*.sh' ':!:testbed/**')
SH_BASH  = $$(git ls-files 'testbed/*.sh' 'testbed/**/*.sh')
lint-repo:
	$(ACTIONLINT)
	$(ZIZMOR) --offline -q .github
	shellcheck --shell=sh -S style $(SH_POSIX)
	shellcheck -S warning $(SH_BASH)
	@bad=0; for f in $$(git ls-files '*.sh'); do \
	  case $$(head -n1 "$$f") in '#!/usr/bin/env bash'|'#!/bin/sh') ;; *) echo "$$f: shebang must be #!/usr/bin/env bash or #!/bin/sh" >&2; bad=1 ;; esac; \
	done; exit $$bad

test: test-go test-desktop test-py
test-go:
	$(MAKE) -C beluga-go test integration
test-desktop:
	cd $(FRONT) && pnpm exec vitest run $(if $(JUNIT),--reporter=default --reporter=junit --outputFile.junit=$(abspath $(JUNIT))/desktop-unit.xml) \
	  $(if $(COVER),--coverage.enabled --coverage.provider=v8 --coverage.reporter=text-summary --coverage.reporter=json-summary --coverage.reportsDirectory=$(abspath $(COVER))/desktop)
test-py:
	cd beluga-py && uv run pytest $(if $(JUNIT),--junitxml=$(abspath $(JUNIT))/python.xml) \
	  $(if $(COVER),--cov=beluga --cov-report=term --cov-report=xml:$(abspath $(COVER))/python-coverage.xml)

e2e:
	$(if $(JUNIT),E2E_JUNIT_DIR=$(abspath $(JUNIT))) bash $(FRONT)/e2e/run.sh

check: lint test e2e

release:
	PR="$(PR)" bash scripts/release.sh "$(VERSION)"

dev-image:
	$(ENGINE) build -t beluga-dev -f .devcontainer/Containerfile .devcontainer
container-check: dev-image
	$(ENGINE) build -t beluga-test -f .devcontainer/test.Containerfile .
	$(ENGINE) run --rm beluga-test
