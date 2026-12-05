"""Retry state for pending messages (design rule 4, "waiting is normal"). Mirrors
beluga-go/internal/node/outbox.go. The messages themselves live in the node's history; the prototype
keeps them in memory, so a restart forgets them."""

from __future__ import annotations

import asyncio
import contextlib
import time
from collections.abc import Callable, Coroutine
from typing import Any

TICK = 15.0
FIRST_BACKOFF = 30.0
MAX_BACKOFF = 900.0


class Outbox:
    """Which contacts have pending messages, and when to try each again."""

    def __init__(
        self,
        flush: Callable[[bytes], Coroutine[Any, Any, None]],
        where: Callable[[], object] | None = None,
    ) -> None:
        self._flush = flush
        # This node's own addresses: when they change (its network came back, or another one),
        # every waiting contact is tried again at once, whatever its backoff (E15).
        self._where = where
        self._last_where: object = None
        self._waiting: dict[bytes, float] = {}  # contact -> next attempt (monotonic)
        self._backoff: dict[bytes, float] = {}
        self._locks: dict[bytes, asyncio.Lock] = {}
        self._seen: dict[bytes, int] = {}  # how often a contact showed up
        self._kick = asyncio.Event()
        self._tasks: set[asyncio.Task[None]] = set()

    def lock(self, pub: bytes) -> asyncio.Lock:
        """One flush per contact at a time."""
        return self._locks.setdefault(pub, asyncio.Lock())

    def is_waiting(self, pub: bytes) -> bool:
        return pub in self._waiting

    def seen(self, pub: bytes) -> int:
        """Remember this before an attempt, and give it to wait if the attempt fails."""
        return self._seen.get(pub, 0)

    def wait(self, pub: bytes, seen: int | None = None) -> None:
        """Schedule the next attempt, doubling the backoff up to MAX_BACKOFF. If the contact has
        shown up since the attempt began (perhaps at a new address), it is tried again at once."""
        if seen is not None and seen != self.seen(pub):
            self._waiting[pub] = 0.0
            self._backoff[pub] = 0.0
            self._kick.set()
            return
        b = self._backoff.get(pub, 0.0)
        b = FIRST_BACKOFF if b == 0 else min(2 * b, MAX_BACKOFF)
        self._backoff[pub] = b
        self._waiting[pub] = time.monotonic() + b

    def due_now(self, pub: bytes) -> None:
        """Schedule a contact for an attempt now (the user queued something for it)."""
        self._waiting[pub] = 0.0
        self._backoff[pub] = 0.0
        self._kick.set()

    def retry_all(self) -> None:
        """Every waiting contact is due now, its backoff reset."""
        for pub in self._waiting:
            self._waiting[pub] = 0.0
            self._backoff[pub] = 0.0
        self._kick.set()

    def done(self, pub: bytes) -> None:
        self._waiting.pop(pub, None)
        self._backoff.pop(pub, None)

    def showed_up(self, pub: bytes) -> None:
        """The contact is reachable right now: try its pending messages at once."""
        self._seen[pub] = self.seen(pub) + 1
        if pub in self._waiting:
            self._waiting[pub] = 0.0
            self._backoff[pub] = 0.0
            self._kick.set()

    async def run(self) -> None:
        while True:
            if self._where is not None:
                with contextlib.suppress(Exception):  # a failed lookup is no change
                    where = self._where()
                    if self._last_where is not None and where != self._last_where:
                        self.retry_all()
                    self._last_where = where
            now = time.monotonic()
            for pub, at in list(self._waiting.items()):
                if at <= now:
                    # Claimed: the flush reschedules or clears it.
                    self._waiting[pub] = now + MAX_BACKOFF
                    t = asyncio.create_task(self._flush(pub))
                    self._tasks.add(t)
                    t.add_done_callback(self._tasks.discard)
            self._kick.clear()
            with contextlib.suppress(TimeoutError):
                async with asyncio.timeout(TICK):
                    await self._kick.wait()

    def spawn(self, coro: Coroutine[Any, Any, None]) -> None:
        """Run background work that close() cancels (file retries)."""
        t = asyncio.create_task(coro)
        self._tasks.add(t)
        t.add_done_callback(self._tasks.discard)

    async def close(self) -> None:
        for t in list(self._tasks):
            t.cancel()
        for t in list(self._tasks):
            with contextlib.suppress(asyncio.CancelledError, Exception):
                await t
