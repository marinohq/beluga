"""Noise-secured streams over a raw transport (spec/py-transport.md).

    hello  = "BLG0" ‖ pattern:u8 (1 = XX, 2 = IK) ‖ proto_len:u8 ‖ proto (ASCII)
    frame  = len:u16be ‖ bytes[len]
    prologue = "beluga-py/0" ‖ hello

The hello goes in clear as the first frame, so the responder knows the pattern and the app protocol.
It is bound into the handshake through the prologue. Each side's handshake payload carries its
Ed25519 public key, which must map to the Noise static key it used (crypto/convert.py).
"""

from __future__ import annotations

import asyncio
import hmac
from collections.abc import Callable

import cbor2
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey

from beluga.crypto import (
    MAX_MESSAGE,
    TAGLEN,
    CipherState,
    ConvertError,
    HandshakeState,
    NoiseError,
    x25519_private_from_seed,
    x25519_public_from_ed25519,
)
from beluga.identity import Identity, node_id, short
from beluga.transport.base import Conn
from beluga.wire import Envelope, encode_message, read_message

MAGIC = b"BLG0"
PROLOGUE = b"beluga-py/0"
XX, IK = 1, 2
_PATTERN_NAMES = {XX: "XX", IK: "IK"}
HANDSHAKE_TIMEOUT = 10.0
_MAX_PLAINTEXT = MAX_MESSAGE - TAGLEN

PROTO_CONTACT = "/beluga/contact/0.2.0"
PROTO_CHAT = "/beluga/chat/0.2.0"
PROTO_CHAT_LOG = "/beluga/chat/0.3.0"  # the conversation log (app-protocol §5.6)
PROTO_FILEX = "/beluga/filex/0.2.0"
PROTO_FILEX3 = "/beluga/filex/0.3.0"  # the offer says what the file is (app-protocol §5.7)
PROTO_PROFILE = "/beluga/profile/0.1.0"
PROTO_RELAY = "/beluga/relay/0.1.0"  # Python-only contact relay (spec/py-transport.md)
PROTO_PUNCH = "/beluga/punch/0.1.0"  # Python-only hole punching over the relay
PROTOCOLS = frozenset(
    {
        PROTO_CONTACT,
        PROTO_CHAT,
        PROTO_CHAT_LOG,
        PROTO_FILEX,
        PROTO_FILEX3,
        PROTO_PROFILE,
        PROTO_RELAY,
        PROTO_PUNCH,
    }
)


class HandshakeError(Exception):
    """The peer failed the handshake, used an unexpected key, or was not authorized."""


async def _write_frame(conn: Conn, data: bytes) -> None:
    if len(data) > MAX_MESSAGE:
        raise HandshakeError("frame too large")
    await conn.write(len(data).to_bytes(2, "big") + data)


async def _read_frame(conn: Conn) -> bytes:
    n = int.from_bytes(await conn.readexactly(2), "big")
    return await conn.readexactly(n)


def encode_hello(pattern: int, proto: str) -> bytes:
    p = proto.encode("ascii")
    if pattern not in _PATTERN_NAMES or not 0 < len(p) < 256:
        raise ValueError("bad hello")
    return MAGIC + bytes([pattern, len(p)]) + p


def decode_hello(data: bytes) -> tuple[int, str]:
    if len(data) < 6 or data[:4] != MAGIC or data[4] not in _PATTERN_NAMES:
        raise HandshakeError("bad hello")
    n = data[5]
    if len(data) != 6 + n:
        raise HandshakeError("bad hello length")
    try:
        proto = data[6:].decode("ascii")
    except UnicodeDecodeError as e:
        raise HandshakeError("bad hello protocol") from e
    if proto not in PROTOCOLS:
        raise HandshakeError("unknown protocol")
    return data[4], proto


def _id_payload(ident: Identity) -> bytes:
    return cbor2.dumps({0: ident.public_key}, canonical=True)


def _peer_pub(payload: bytes, remote_static: bytes | None) -> bytes:
    """Check that the peer's claimed Ed25519 key is the one behind its Noise static key."""
    try:
        obj = cbor2.loads(payload)
    except Exception as e:
        raise HandshakeError("bad identity payload") from e
    if not isinstance(obj, dict) or set(obj) != {0} or not isinstance(obj[0], bytes):
        raise HandshakeError("bad identity payload")
    if remote_static is None:
        raise HandshakeError("peer sent no static key")
    try:
        expected = x25519_public_from_ed25519(obj[0])
    except ConvertError as e:
        raise HandshakeError("bad identity key") from e
    if not hmac.compare_digest(expected, remote_static):
        raise HandshakeError("identity key does not match static key")
    return obj[0]


class SecureStream:
    """Encrypted, framed byte stream. Exposes `readexactly` so wire.read_message works on it."""

    def __init__(
        self, conn: Conn, send: CipherState, recv: CipherState, peer_pub: bytes, proto: str
    ) -> None:
        self._conn = conn
        self._send = send
        self._recv = recv
        self._buf = bytearray()
        self._wlock = asyncio.Lock()
        self.peer_pub = peer_pub
        self.proto = proto

    def __repr__(self) -> str:
        return f"SecureStream(peer={short_pub(self.peer_pub)}, proto={self.proto})"

    @property
    def remote_addr(self) -> str:
        return self._conn.remote_addr

    async def readexactly(self, n: int, /) -> bytes:
        while len(self._buf) < n:
            frame = await _read_frame(self._conn)
            if len(frame) < TAGLEN:
                raise NoiseError("short transport frame")
            self._buf += self._recv.decrypt_with_ad(b"", frame)
        out = bytes(self._buf[:n])
        del self._buf[:n]
        return out

    async def read_some(self, n: int, /) -> bytes:
        """Up to n bytes: what is buffered, or the next frame. b"" when the peer closed."""
        if not self._buf:
            try:
                frame = await _read_frame(self._conn)
            except asyncio.IncompleteReadError as e:
                if e.partial:
                    raise
                return b""
            if len(frame) < TAGLEN:
                raise NoiseError("short transport frame")
            self._buf += self._recv.decrypt_with_ad(b"", frame)
        out = bytes(self._buf[:n])
        del self._buf[:n]
        return out

    async def send(self, data: bytes) -> None:
        async with self._wlock:
            for i in range(0, len(data), _MAX_PLAINTEXT):
                await _write_frame(
                    self._conn, self._send.encrypt_with_ad(b"", data[i : i + _MAX_PLAINTEXT])
                )

    async def send_message(self, env: Envelope) -> None:
        await self.send(encode_message(env))

    async def recv_message(self) -> Envelope:
        return await read_message(self)

    async def close(self) -> None:
        await self._conn.close()


def short_pub(pub: bytes) -> str:
    return short(node_id(pub))


async def initiate(
    conn: Conn,
    ident: Identity,
    proto: str,
    *,
    remote_pub: bytes | None = None,
    ephemeral: X25519PrivateKey | None = None,
) -> SecureStream:
    """Run the initiator side. With `remote_pub` (a known contact) IK is used, otherwise XX.

    `ephemeral` fixes the Noise ephemeral key; only the vector generator sets it.

    With XX and `remote_pub` unset the caller must check `peer_pub` itself.
    """
    pattern = IK if remote_pub is not None else XX
    peer: bytes | None
    hello = encode_hello(pattern, proto)
    s = x25519_private_from_seed(ident.seed)
    rs = x25519_public_from_ed25519(remote_pub) if remote_pub is not None else None
    hs = HandshakeState(
        _PATTERN_NAMES[pattern], initiator=True, prologue=PROLOGUE + hello, s=s, rs=rs, e=ephemeral
    )
    try:
        async with asyncio.timeout(HANDSHAKE_TIMEOUT):
            await _write_frame(conn, hello)
            if pattern == IK:
                await _write_frame(conn, hs.write_message(_id_payload(ident)))
                hs.read_message(await _read_frame(conn))  # decrypts only if they hold the key
                peer = remote_pub
            else:
                await _write_frame(conn, hs.write_message())
                peer = _peer_pub(hs.read_message(await _read_frame(conn)), hs.remote_static)
                await _write_frame(conn, hs.write_message(_id_payload(ident)))
    except NoiseError as e:
        raise HandshakeError(str(e)) from e
    if peer is None or (remote_pub is not None and not hmac.compare_digest(peer, remote_pub)):
        raise HandshakeError("peer is not the expected identity")
    keys = hs.split()
    return SecureStream(conn, keys.send, keys.recv, peer, proto)


async def respond(
    conn: Conn,
    ident: Identity,
    authorize: Callable[[str, bytes], bool],
    *,
    ephemeral: X25519PrivateKey | None = None,
) -> SecureStream:
    """Run the responder side. `authorize(proto, peer_pub)` decides whether to keep the stream.

    `ephemeral` fixes the Noise ephemeral key; only the vector generator sets it."""
    s = x25519_private_from_seed(ident.seed)
    try:
        async with asyncio.timeout(HANDSHAKE_TIMEOUT):
            hello = await _read_frame(conn)
            pattern, proto = decode_hello(hello)
            hs = HandshakeState(
                _PATTERN_NAMES[pattern],
                initiator=False,
                prologue=PROLOGUE + hello,
                s=s,
                e=ephemeral,
            )
            if pattern == IK:
                peer = _peer_pub(hs.read_message(await _read_frame(conn)), hs.remote_static)
                if not authorize(proto, peer):
                    raise HandshakeError("peer not authorized")
                await _write_frame(conn, hs.write_message())
            else:
                hs.read_message(await _read_frame(conn))
                await _write_frame(conn, hs.write_message(_id_payload(ident)))
                peer = _peer_pub(hs.read_message(await _read_frame(conn)), hs.remote_static)
                if not authorize(proto, peer):
                    raise HandshakeError("peer not authorized")
    except NoiseError as e:
        raise HandshakeError(str(e)) from e
    keys = hs.split()
    return SecureStream(conn, keys.send, keys.recv, peer, proto)
