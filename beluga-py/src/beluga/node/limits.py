"""Limits that protect a node from its peers: message de-duplication, incoming transfer slots,
and a budget for strangers on the contact protocol. Mirrors beluga-go/internal/node/limits.go."""

from __future__ import annotations

import asyncio
import contextlib
import time
from collections.abc import AsyncIterator, Iterator
from pathlib import Path

from beluga.wire.bodies import FileOffer

SEEN_PER_CONTACT = 4096  # recent message IDs remembered per contact
MAX_INCOMING_PER_CONTACT = 2
MAX_INCOMING_TOTAL = 8
# Offers that wait for the user hold no transfer slot, but there are only so many of them.
MAX_OFFERS_PER_CONTACT = 4
MAX_OFFERS_TOTAL = 16
ACCEPTED_WAIT = 120.0  # how long a file that the user accepted waits for a transfer slot
# Chat budget per contact: a long backlog of ordinary messages passes at once, a flood stops after
# 16 MiB and then trickles. Messages above it are not acknowledged, so they wait at the sender.
CHAT_BURST = 16 << 20
CHAT_RATE = 32 << 10
CHAT_ROW = 256  # what a message costs besides its text
CHAT_DISK_RESERVE = 64 << 20  # files stop first, then chat
DISK_RESERVE = 256 << 20  # left free on the downloads volume after an accepted file
STRANGER_PER_MINUTE = 30
STRANGER_BURST = 10
MAX_HANDSHAKES = 64  # inbound handshakes in progress at once


class SeenIds:
    """Bounded set of message IDs per contact. A sender retries a message whose ACK was lost with
    the same envelope ID, so the receiver ACKs it again but records it once."""

    def __init__(self, per_contact: int = SEEN_PER_CONTACT) -> None:
        self._per = per_contact
        self._seen: dict[bytes, dict[bytes, None]] = {}

    def first_sighting(self, contact: bytes, mid: bytes) -> bool:
        ids = self._seen.setdefault(contact, {})
        if mid in ids:
            return False
        ids[mid] = None
        if len(ids) > self._per:
            del ids[next(iter(ids))]  # dicts keep insertion order: drop the oldest
        return True


SLOT_WAIT = 5.0  # seconds an offer waits for a free slot (see TransferSlots.wait_admit)


class TransferSlots:
    """Incoming file transfers allowed at once, per contact and in total."""

    def __init__(
        self, per_contact: int = MAX_INCOMING_PER_CONTACT, total: int = MAX_INCOMING_TOTAL
    ) -> None:
        self._per, self._total = per_contact, total
        self._open: dict[bytes, int] = {}

    @property
    def total(self) -> int:
        return sum(self._open.values())

    @contextlib.contextmanager
    def admit(self, contact: bytes) -> Iterator[bool]:
        ok = self._open.get(contact, 0) < self._per and self.total < self._total
        if ok:
            self._open[contact] = self._open.get(contact, 0) + 1
        try:
            yield ok
        finally:
            if ok:
                self._open[contact] -= 1
                if self._open[contact] == 0:
                    del self._open[contact]

    @contextlib.asynccontextmanager
    async def wait_admit(self, contact: bytes, wait: float = SLOT_WAIT) -> AsyncIterator[bool]:
        """Like admit, but waits up to `wait` seconds for a slot: a sender that starts its next
        file the moment the last one is confirmed can arrive just before the receiver frees the
        slot of that one."""
        await _poll(self, contact, wait)
        with self.admit(contact) as ok:
            yield ok


async def _poll(slots: TransferSlots, contact: bytes, wait: float) -> bool:
    loop = asyncio.get_running_loop()
    deadline = loop.time() + wait
    while not (slots._open.get(contact, 0) < slots._per and slots.total < slots._total):
        if loop.time() >= deadline:
            return False
        await asyncio.sleep(0.05)
    return True


class Bucket:
    """Token bucket: `per_minute` tokens a minute, at most `burst` saved up."""

    def __init__(self, per_minute: int = STRANGER_PER_MINUTE, burst: int = STRANGER_BURST) -> None:
        self._rate = per_minute / 60
        self._burst = float(burst)
        self._tokens = float(burst)
        self._last: float | None = None

    def allow(self, now: float | None = None) -> bool:
        now = time.monotonic() if now is None else now
        if self._last is not None:
            self._tokens = min(self._burst, self._tokens + (now - self._last) * self._rate)
        self._last = now
        if self._tokens < 1:
            return False
        self._tokens -= 1
        return True


class ChatBudgets:
    """How many bytes of messages each contact may still send."""

    def __init__(self, burst: float = CHAT_BURST, rate: float = CHAT_RATE) -> None:
        self._burst, self._rate = burst, rate
        self._by: dict[bytes, tuple[float, float]] = {}  # contact -> tokens, when

    def allow(self, contact: bytes, size: int, now: float | None = None) -> bool:
        now = time.monotonic() if now is None else now
        tokens, last = self._by.get(contact, (self._burst, now))
        tokens = min(self._burst, tokens + (now - last) * self._rate)
        cost = size + CHAT_ROW
        ok = tokens >= cost
        self._by[contact] = (tokens - cost if ok else tokens, now)
        return ok

    def forget(self, contact: bytes) -> None:
        self._by.pop(contact, None)


class Unheard:
    """Files that were received and recorded while the sender was already gone, so it will send them
    again: the second offer is answered without a second copy. Bounded and short-lived, since to the
    protocol the resend looks like a user sending the same file twice."""

    MAX = 64
    KEEP_S = 3600.0

    def __init__(self) -> None:
        self._list: list[tuple[bytes, str, int, bytes, Path, float]] = []

    def add(self, pub: bytes, o: FileOffer, path: Path, now: float | None = None) -> None:
        at = time.monotonic() if now is None else now
        self._list.append((pub, o.name, o.size, o.blake3, path, at))
        del self._list[: -self.MAX]

    def take(self, pub: bytes, o: FileOffer, now: float | None = None) -> bool:
        """Whether `o` is a resend of a remembered file that is still on disk; forgets it."""
        now = time.monotonic() if now is None else now
        for i, (who, name, size, digest, path, at) in enumerate(self._list):
            if (who, name, size, digest) == (pub, o.name, o.size, o.blake3):
                del self._list[i]
                return path.is_file() and path.stat().st_size == size and now - at <= self.KEEP_S
        return False
