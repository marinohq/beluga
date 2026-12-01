---
title: Install
description: Packages for the desktop app, or build from source.
sidebar: { order: 2 }
---

The [releases page](https://github.com/marinohq/beluga/releases) has the desktop app for Linux (deb, rpm, Arch,
AppImage), macOS and Windows, and the node and command line for more systems. Until the first release is there, build
from source. How to use the app: [Use the desktop app](../../guides/desktop-app/).

## Go node

Needs [Go](https://go.dev/dl/) 1.26.11 or newer and `make`.

```sh
git clone https://github.com/marinohq/beluga.git
cd beluga/beluga-go
make build        # writes bin/belugad (the node), bin/beluga (the CLI) and bin/beluga-tui (the terminal app)
make test         # unit tests with the race detector
```

## Desktop app

Needs Go, [pnpm](https://pnpm.io) and the Wails CLI; on Linux also GTK 4 and WebKitGTK 6.0 with their development files.

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
cd beluga/beluga-go/desktop
wails3 task build                                  # bin/beluga-desktop
(cd .. && go build -o desktop/bin/ ./cmd/belugad)  # the node, beside it
bin/beluga-desktop
```

## Android app

See [Use the Android app](../../guides/android-app/).

## Python prototype

Needs [uv](https://docs.astral.sh/uv/), which installs Python 3.14 for you.

```sh
cd beluga/beluga-py
uv sync
uv run beluga version
```

Always run Python commands through `uv run`.

## Containers

The repository's `testbed/` runs Go and Python nodes in containers:

```sh
podman compose -f testbed/compose.yaml up --build    # or: docker compose …
```
