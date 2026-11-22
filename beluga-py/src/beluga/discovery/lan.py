"""Blinded LAN beacons (spec/app-protocol.md §7): contacts on one network find each other, and
nobody else learns who is there.

A beacon carries a fresh random nonce and one 8-byte tag per contact, HMAC(lan_key, nonce), where
lan_key comes from the pair secret only the two contacts share (§6). Filler tags pad the list to a
fixed size. A stranger sees that a Beluga node is on the LAN and its port, but no identifier that
stays the same from one beacon to the next. Go and Python send the same format.
"""

from __future__ import annotations

import asyncio
import contextlib
import hashlib
import hmac
import logging
import secrets
import socket
import struct
from collections.abc import Callable
from dataclasses import dataclass

import cbor2
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.kdf.hkdf import HKDF

log = logging.getLogger(__name__)

GROUP = "239.255.66.85"  # administratively scoped (RFC 2365): stays inside the site
PORT = 7402
INTERVAL_S = 15.0
VERSION = 1  # version 0 carried the public key in the clear: retired
TRANSPORT_PY = 0  # the Python transport profile over TCP (spec/py-transport.md)
TRANSPORT_LIBP2P = 1  # libp2p over TCP (beluga-go)
NONCE_LEN = 16
TAG_LEN = 8
TAG_BUCKETS = (8, 16, 32, 64)
MAX_TAGS = TAG_BUCKETS[-1]
MAX_LEN = 1024


class BeaconError(ValueError):
    """A datagram that is not a valid Beluga beacon."""


def lan_key(pair_secret: bytes, sender_pub: bytes) -> bytes:
    """The key a sender's tags for one contact are made with (§7)."""
    return HKDF(hashes.SHA256(), 32, b"", b"beluga/lan" + sender_pub).derive(pair_secret)


def tag(key: bytes, nonce: bytes) -> bytes:
    return hmac.new(key, nonce, hashlib.sha256).digest()[:TAG_LEN]


@dataclass(frozen=True, slots=True)
class Beacon:
    nonce: bytes
    port: int
    transport: int
    tags: tuple[bytes, ...]

    def __repr__(self) -> str:
        return f"Beacon(port={self.port}, transport={self.transport}, tags={len(self.tags)})"


def encode(b: Beacon) -> bytes:
    _check(b)
    return cbor2.dumps(
        {0: VERSION, 1: b.nonce, 2: b.port, 3: b.transport, 4: list(b.tags)}, canonical=True
    )


def _check(b: Beacon) -> None:
    if len(b.nonce) != NONCE_LEN:
        raise BeaconError("nonce must be 16 bytes")
    if not 0 < b.port < 65536:
        raise BeaconError("port outside 1-65535")
    if b.transport not in (TRANSPORT_PY, TRANSPORT_LIBP2P):
        raise BeaconError("unknown transport")
    if len(b.tags) not in TAG_BUCKETS:
        raise BeaconError("tag count must be 8, 16, 32 or 64")
    if any(len(t) != TAG_LEN for t in b.tags):
        raise BeaconError("tags must be 8 bytes")
    if list(b.tags) != sorted(set(b.tags)):
        raise BeaconError("tags must be distinct and in ascending order")


def decode(data: bytes) -> Beacon:
    """Strict: exact keys, version 1, canonical CBOR, every rule in _check."""
    if len(data) > MAX_LEN:
        raise BeaconError("too long")
    try:
        obj = cbor2.loads(data)
    except Exception as e:
        raise BeaconError(str(e)) from e
    if not isinstance(obj, dict) or set(obj) != {0, 1, 2, 3, 4} or obj[0] != VERSION:
        raise BeaconError("not a version 1 beacon")
    nonce, port, transport, tags = obj[1], obj[2], obj[3], obj[4]
    if (
        not isinstance(nonce, bytes)
        or not isinstance(port, int)
        or isinstance(port, bool)
        or not isinstance(transport, int)
        or isinstance(transport, bool)
        or not isinstance(tags, list)
        or not all(isinstance(t, bytes) for t in tags)
    ):
        raise BeaconError("bad field types")
    b = Beacon(nonce, port, transport, tuple(tags))
    if encode(b) != data:
        raise BeaconError("non-canonical encoding")
    return b


def make(
    keys: list[bytes],
    port: int,
    transport: int,
    rand: Callable[[int], bytes] = secrets.token_bytes,
) -> list[bytes]:
    """Beacons that tag every contact key once, at most 64 per beacon, padded with random filler.
    No contacts still gives one beacon of filler, so a node with contacts looks the same."""
    out = []
    for i in range(0, max(len(keys), 1), MAX_TAGS):
        chunk = keys[i : i + MAX_TAGS]
        nonce = rand(NONCE_LEN)
        tags = {tag(k, nonce) for k in chunk}
        size = next(n for n in TAG_BUCKETS if n >= len(tags))
        while len(tags) < size:
            tags.add(rand(TAG_LEN))
        out.append(encode(Beacon(nonce, port, transport, tuple(sorted(tags)))))
    return out


def recognise(b: Beacon, contact_keys: dict[bytes, bytes]) -> bytes | None:
    """The contact (public key) whose tag is in the beacon, given each contact's lan_key for its
    own beacons. None for a stranger or our own beacon."""
    tags = set(b.tags)
    for pub, key in contact_keys.items():
        if tag(key, b.nonce) in tags:
            return pub
    return None


OnPeer = Callable[[bytes, str, int], None]  # (contact public key, sender IP, port)


class _Receiver(asyncio.DatagramProtocol):
    def __init__(self, contact_keys: Callable[[], dict[bytes, bytes]], on_peer: OnPeer) -> None:
        self.contact_keys, self.on_peer = contact_keys, on_peer

    def datagram_received(self, data: bytes, addr: tuple[str | int, ...]) -> None:
        try:
            b = decode(data)
        except BeaconError:
            return  # other traffic on the group, or garbage: ignore silently
        if b.transport != TRANSPORT_PY:
            return  # a Go node: its libp2p port speaks another transport (ADR 0004)
        pub = recognise(b, self.contact_keys())
        if pub is not None:
            self.on_peer(pub, str(addr[0]), b.port)


class LanBeacon:
    """Announces this node to its contacts on the LAN and reports beacons from them.

    `own_keys` gives the lan_keys for this node's own tags (one per contact), `contact_keys` the
    lan_key each contact uses for its tags, by public key. Both are called every round, so new
    contacts are covered without a restart."""

    def __init__(
        self,
        port: int,
        own_keys: Callable[[], list[bytes]],
        contact_keys: Callable[[], dict[bytes, bytes]],
        on_peer: OnPeer,
    ) -> None:
        self._port = port
        self._own_keys, self._contact_keys, self._on_peer = own_keys, contact_keys, on_peer
        self._transport: asyncio.DatagramTransport | None = None
        self._send: socket.socket | None = None
        self._task: asyncio.Task[None] | None = None

    async def start(self) -> None:
        loop = asyncio.get_running_loop()
        recv = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_UDP)
        recv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        if hasattr(socket, "SO_REUSEPORT"):
            recv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)  # several nodes on one host
        recv.bind(("", PORT))
        # Join on the default interface: INADDR_ANY here picks an interface, it is not a bind.
        mreq = struct.pack("4s4s", socket.inet_aton(GROUP), socket.inet_aton("0.0.0.0"))  # noqa: S104
        recv.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, mreq)
        recv.setblocking(False)
        transport, _ = await loop.create_datagram_endpoint(
            lambda: _Receiver(self._contact_keys, self._on_peer), sock=recv
        )
        self._transport = transport
        send = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_UDP)
        send.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 1)  # never routed off the LAN
        send.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_LOOP, 1)
        send.setblocking(False)
        self._send = send
        self._task = asyncio.create_task(self._announce())

    async def _announce(self) -> None:
        while True:
            if self._send is not None:
                for msg in make(self._own_keys(), self._port, TRANSPORT_PY):
                    with contextlib.suppress(OSError):  # no route (offline): try again next round
                        self._send.sendto(msg, (GROUP, PORT))
            await asyncio.sleep(INTERVAL_S)

    async def close(self) -> None:
        if self._task is not None:
            self._task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await self._task
        if self._transport is not None:
            self._transport.close()
        if self._send is not None:
            self._send.close()
