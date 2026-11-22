# Beluga: one entry point for every check. CI runs the same targets per job (.github/workflows/ci.yml).
#   make setup            install the project's dependencies (uv, pnpm) and generate the desktop bindings
#   make lint | test | e2e | check (= all three)
#   make container-check  the same in the test container (.devcontainer/), with nothing installed but Docker/Podman
ENGINE  ?= $(shell command -v podman 2>/dev/null || command -v docker)
GOLANGCI := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
ACTIONLINT := go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
DESKTOP := beluga-go/desktop
FRONT   := $(DESKTOP)/frontend

.PHONY: setup bindings lint test e2e check container-check dev-image \
	lint-go lint-desktop lint-py lint-web lint-repo test-go test-desktop test-py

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
lint-repo:
	$(ACTIONLINT)
	shellcheck -S warning $$(git ls-files '*.sh')

test: test-go test-desktop test-py
test-go:
	$(MAKE) -C beluga-go test integration
test-desktop:
	cd $(FRONT) && pnpm test
test-py:
	cd beluga-py && uv run pytest

e2e:
	bash $(FRONT)/e2e/run.sh

check: lint test e2e

dev-image:
	$(ENGINE) build -t beluga-dev -f .devcontainer/Containerfile .devcontainer
container-check: dev-image
	$(ENGINE) build -t beluga-test -f .devcontainer/test.Containerfile .
	$(ENGINE) run --rm beluga-test
