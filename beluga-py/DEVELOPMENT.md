# beluga-py: development

Python prototype of Beluga on **raw asyncio sockets** (thesis §1.4). Shares only the app protocol (`spec/app-protocol.md`) with `beluga-go`, which runs on go-libp2p. They do not interoperate on the wire (ADR 0004).

## Commands. Always prefix with `uv`

```sh
uv sync                       # install / update the env
uv run pytest                 # tests (asyncio_mode=auto)
uv run ruff check --fix       # lint
uv run ruff format            # format
uv run mypy                   # strict type check (src + tests)
uv run beluga version         # CLI
uv add <pkg> / uv add --dev <pkg>   # deps (ask first)
```

Never use bare `python`, `pip`, `pytest` or `python -m venv`.

## Stack

CPython 3.14 (free-threaded 3.14t is an evaluation variant) · `asyncio` · `cryptography` (X25519, ChaCha20-Poly1305) ·
`cbor2` · `blake3` · pytest + pytest-asyncio · ruff · mypy --strict · build backend `uv_build`.

## Layout (app layer mirrors `beluga-go/internal/`; transport/session/nat are Python-only)

```
beluga-py/
├── src/beluga/
│   ├── identity/  crypto/  wire/
│   ├── transport/  discovery/  nat/
│   ├── session/  chat/  filex/  store/
│   └── node/  api/
├── tests/
│   ├── unit/
│   └── interop/    # app-protocol golden vectors (spec/vectors)
└── deploy/
```

## Style (Bad → Correct)

```python
# Bad: blocking socket inside the event loop
async def dial(host, port):
    s = socket.create_connection((host, port))
# Correct
async def dial(host: str, port: int) -> tuple[asyncio.StreamReader, asyncio.StreamWriter]:
    async with asyncio.timeout(10):
        return await asyncio.open_connection(host, port)
```

```python
# Bad: fire-and-forget task (lost exceptions, leaks)
asyncio.create_task(peer.read_loop())
# Correct: structured concurrency
async with asyncio.TaskGroup() as tg:
    tg.create_task(peer.read_loop())
```

```python
# Bad                                  # Correct
nonce = random.randbytes(12)           nonce = secrets.token_bytes(12)
if mac == expected: ...                if hmac.compare_digest(mac, expected): ...
log.info("dial %s key=%s", ip, key)    log.debug("dial %s", node_id.short())
class Frame: ...  # mutable dict bag    @dataclass(frozen=True, slots=True)
                                       class Frame: t: int; id: bytes; body: dict[int, object]
```

## Guardrails

- App-protocol changes → update `../spec/app-protocol.md` + `../spec/vectors/` + `beluga-go` in the same change.
  Transport/handshake changes stay in `../spec/py-transport.md` (Python only).
- App-layer module names (`identity`, `wire`, `chat`, `filex`, `store`, `node`, `api`, `discovery`) match the Go packages (ADR 0001).
- No custom crypto beyond the Noise construction in `crypto/`, which must pass the official Noise vectors.
- No telemetry. Never log keys, plaintext, invites or IPs above DEBUG.
- Unit tests make no internet calls. Socket tests use loopback only.

## References

[`../docs/standards/python.md`](../docs/standards/python.md) · [`../docs/standards/security.md`](../docs/standards/security.md) ·
[`../docs/architecture.md`](../docs/architecture.md) · [`../docs/adr/`](../docs/adr/) · [`../spec/`](../spec/)
