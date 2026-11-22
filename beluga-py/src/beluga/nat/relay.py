"""Contact relay (spec/py-transport.md, "Contact relay"; ADR 0005, ADR 0010).

A node behind a NAT keeps an attach stream to a contact that relays. A dialer asks that
contact to connect it; the contact splices the two Noise streams, and the end peers run their
own handshake through the splice, so the relay only ever forwards their ciphertext.
"""

from __future__ import annotations

import asyncio
import hmac
from dataclasses import dataclass
from typing import Any

from beluga.session import SecureStream
from beluga.wire import Envelope, WireError

RELAY_ATTACH, RELAY_OK, RELAY_INCOMING, RELAY_CONNECT, RELAY_ACCEPT, RELAY_ERROR = range(100, 106)
NOT_ALLOWED, NOT_ATTACHED, NO_ANSWER = 1, 2, 3
TOKEN_LEN = 16
PUB_LEN = 32
ACCEPT_TIMEOUT = 10.0
KEEPALIVE = 25.0
HINT_PREFIX = "relay:"
_COPY_CHUNK = 60_000


class RelayError(Exception):
    """The relay refused or failed the request."""

    def __init__(self, code: int) -> None:
        self.code = code
        super().__init__(
            {
                NOT_ALLOWED: "relay refused: not allowed",
                NOT_ATTACHED: "relay refused: contact not attached",
                NO_ANSWER: "relay: contact did not answer",
            }.get(code, f"relay error {code}")
        )


def msg(t: int, body: dict[int, Any] | None = None) -> Envelope:
    return Envelope(t=t, body=body or {})


def _check(env: Envelope, t: int, keys: set[int]) -> dict[int, Any]:
    if env.t != t:
        raise WireError(f"relay: expected type {t}, got {env.t}")
    if set(env.body) != keys:
        raise WireError(f"relay: type {t} expects keys {sorted(keys)}")
    return env.body


def _bytes(v: Any, n: int, what: str) -> bytes:
    if not isinstance(v, bytes) or len(v) != n:
        raise WireError(f"relay: {what} must be {n} bytes")
    return v


def parse_ok(env: Envelope) -> str:
    """RELAY_OK → observed address, or raise RelayError for RELAY_ERROR."""
    if env.t == RELAY_ERROR:
        code = _check(env, RELAY_ERROR, {0})[0]
        raise RelayError(code if isinstance(code, int) and not isinstance(code, bool) else 0)
    observed = _check(env, RELAY_OK, {0})[0]
    if not isinstance(observed, str) or len(observed.encode()) > 256:
        raise WireError("relay: observed must be text of at most 256 bytes")
    return observed


def parse_token(env: Envelope, t: int) -> bytes:
    return _bytes(_check(env, t, {0})[0], TOKEN_LEN, "token")


def parse_connect(env: Envelope) -> bytes:
    return _bytes(_check(env, RELAY_CONNECT, {0})[0], PUB_LEN, "target")


@dataclass(frozen=True, slots=True)
class RelayHint:
    relay_pub: bytes
    addr: str

    def __str__(self) -> str:
        return f"{HINT_PREFIX}{self.relay_pub.hex()}@{self.addr}"

    @classmethod
    def parse(cls, hint: str) -> RelayHint:
        if not hint.startswith(HINT_PREFIX):
            raise ValueError("not a relay hint")
        key, sep, addr = hint[len(HINT_PREFIX) :].partition("@")
        if not sep or len(key) != 2 * PUB_LEN or not addr:
            raise ValueError("relay hint: expected relay:<64 hex>@host:port")
        return cls(bytes.fromhex(key), addr)


class Pipe:
    """A relayed stream used as a transport Conn: the end peers' Noise frames ride inside it."""

    def __init__(self, stream: SecureStream, remote: str = "relay") -> None:
        self._s = stream
        self._remote = remote

    async def readexactly(self, n: int, /) -> bytes:
        return await self._s.readexactly(n)

    async def write(self, data: bytes) -> None:
        await self._s.send(data)

    async def close(self) -> None:
        await self._s.close()

    @property
    def remote_addr(self) -> str:
        return self._remote


async def _copy(src: SecureStream, dst: SecureStream) -> None:
    while True:
        data = await src.read_some(_COPY_CHUNK)
        if not data:
            return
        await dst.send(data)


async def splice(a: SecureStream, b: SecureStream) -> None:
    """Copy bytes both ways until either side closes or fails, then close both."""
    tasks = [asyncio.create_task(_copy(a, b)), asyncio.create_task(_copy(b, a))]
    try:
        await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
    finally:
        for t in tasks:
            t.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)  # collects the copy errors too
        await a.close()
        await b.close()


def same_key(a: bytes, b: bytes) -> bool:
    return hmac.compare_digest(a, b)
