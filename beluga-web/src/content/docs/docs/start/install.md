---
title: Install
description: Build the Go node or set up the Python prototype.
sidebar: { order: 2 }
---

There are no packaged releases yet. Build from source.

## Go node

Needs [Go](https://go.dev/dl/) 1.26.11 or newer and `make`.

```sh
git clone <repository-url> beluga
cd beluga/beluga-go
make build        # writes bin/belugad (the node) and bin/beluga (the CLI)
make test         # unit tests with the race detector
```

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
