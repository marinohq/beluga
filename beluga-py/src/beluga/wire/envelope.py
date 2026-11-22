"""Envelope, padding and message framing (spec/app-protocol.md §2-3)."""

from __future__ import annotations

import asyncio
import secrets
from dataclasses import dataclass, field
from typing import Any, Protocol

import cbor2

VERSION = 0
ID_LEN = 16
BUCKETS = (256, 1024, 4096, 16384, 65536)
MAX_MESSAGE = 1 << 20
_LEN_PREFIX = 4
_PAD_PREFIX = 2


class WireError(ValueError):
    """Malformed or non-canonical wire data."""


def _new_id() -> bytes:
    return secrets.token_bytes(ID_LEN)


@dataclass(frozen=True, slots=True)
class Envelope:
    t: int
    body: dict[int, Any]
    id: bytes = field(default_factory=_new_id)
    v: int = VERSION

    def __post_init__(self) -> None:
        if len(self.id) != ID_LEN:
            raise WireError("id must be 16 bytes")
        if self.t < 0 or self.v < 0:
            raise WireError("v and t must be unsigned")


def encode_envelope(env: Envelope) -> bytes:
    return cbor2.dumps({0: env.v, 1: env.t, 2: env.id, 3: env.body}, canonical=True)


def decode_envelope(data: bytes) -> Envelope:
    try:
        obj = cbor2.loads(data)
    except Exception as e:
        raise WireError(f"envelope cbor: {e}") from e
    if not isinstance(obj, dict) or set(obj) != {0, 1, 2, 3}:
        raise WireError("envelope: expected exactly keys {0, 1, 2, 3}")
    v, t, mid, body = obj[0], obj[1], obj[2], obj[3]
    if (
        not (isinstance(v, int) and isinstance(t, int))
        or isinstance(v, bool)
        or isinstance(t, bool)
    ):
        raise WireError("envelope: v and t must be integers")
    if not isinstance(mid, bytes) or not isinstance(body, dict):
        raise WireError("envelope: id must be bytes, body must be a map")
    env = Envelope(t=t, body=body, id=mid, v=v)
    if encode_envelope(env) != data:
        raise WireError("envelope: non-canonical encoding")
    return env


def padded_size(content_len: int) -> int:
    """Canonical size of `padded` for `content_len = 2 + len(envelope_cbor)`."""
    for b in BUCKETS:
        if content_len <= b:
            return b
    return -(-content_len // BUCKETS[-1]) * BUCKETS[-1]


def pad(envelope_cbor: bytes) -> bytes:
    total = padded_size(_PAD_PREFIX + len(envelope_cbor))
    pad_len = total - _PAD_PREFIX - len(envelope_cbor)
    return pad_len.to_bytes(2, "big") + envelope_cbor + bytes(pad_len)


def unpad(padded: bytes) -> bytes:
    if len(padded) < _PAD_PREFIX:
        raise WireError("padded: too short")
    pad_len = int.from_bytes(padded[:2], "big")
    if pad_len > len(padded) - _PAD_PREFIX:
        raise WireError("padded: pad_len exceeds payload")
    end = len(padded) - pad_len
    content, padding = padded[2:end], padded[end:]
    if any(padding):
        raise WireError("padded: non-zero padding")
    if len(padded) != padded_size(_PAD_PREFIX + len(content)):
        raise WireError("padded: non-canonical bucket")
    return content


def encode_message(env: Envelope) -> bytes:
    padded = pad(encode_envelope(env))
    if len(padded) > MAX_MESSAGE:
        raise WireError("message exceeds 1 MiB")
    return len(padded).to_bytes(_LEN_PREFIX, "big") + padded


def decode_message(data: bytes) -> Envelope:
    """Decode exactly one message (no trailing bytes)."""
    if len(data) < _LEN_PREFIX:
        raise WireError("message: too short")
    n = int.from_bytes(data[:_LEN_PREFIX], "big")
    if n > MAX_MESSAGE:
        raise WireError("message exceeds 1 MiB")
    if len(data) != _LEN_PREFIX + n:
        raise WireError("message: length mismatch")
    return decode_envelope(unpad(data[_LEN_PREFIX:]))


class ByteReader(Protocol):
    async def readexactly(self, n: int, /) -> bytes: ...


async def read_message(reader: ByteReader) -> Envelope:
    head = await reader.readexactly(_LEN_PREFIX)
    n = int.from_bytes(head, "big")
    if n > MAX_MESSAGE:  # checked before allocating
        raise WireError("message exceeds 1 MiB")
    return decode_envelope(unpad(await reader.readexactly(n)))


async def write_message(writer: asyncio.StreamWriter, env: Envelope) -> None:
    writer.write(encode_message(env))
    await writer.drain()
