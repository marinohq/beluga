# Python Standards (`beluga-py`)

- CPython 3.14 via `uv`. Everything goes through `uv run` / `uv add`. Never use bare `pip` or `python`.
- `src/` layout and a typed package (`py.typed`), checked with `mypy --strict`.
- Async I/O with `asyncio` only: `asyncio.start_server` / `open_connection` for TCP, `DatagramProtocol` for UDP.
  Never call blocking socket or file I/O inside a coroutine; use `asyncio.to_thread`.
- Structured concurrency: `asyncio.TaskGroup` + `asyncio.timeout`. Never fire-and-forget `create_task`.
- Data types: `@dataclass(frozen=True, slots=True)` for wire/domain objects.
- Lint and format with `ruff`. Test with `pytest` + `pytest-asyncio`.
- Keep app-layer module names identical to the Go packages (ADR 0001). `transport`, `session` and `nat` are Python-only (ADR 0004).
