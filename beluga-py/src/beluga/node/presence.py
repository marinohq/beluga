"""Contact presence for the local API (spec/local-api.md, contact.presence).

The prototype has no lasting connections (one TCP connection per stream), so a contact counts
as online when a stream with it succeeded within the last WINDOW seconds. Nothing is announced
to anyone: this is only what this node has seen.
"""

from __future__ import annotations

import asyncio
import time
from collections.abc import Callable

WINDOW = 120.0
SWEEP = 10.0


class Presence:
    def __init__(
        self,
        changed: Callable[[bytes, bool], None],
        window: float = WINDOW,
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        self._changed = changed
        self._window = window
        self._clock = clock
        self._last: dict[bytes, float] = {}

    def seen(self, pub: bytes) -> None:
        was = self.online(pub)
        self._last[pub] = self._clock()
        if not was:
            self._changed(pub, True)

    def online(self, pub: bytes) -> bool:
        t = self._last.get(pub)
        return t is not None and self._clock() - t < self._window

    def forget(self, pub: bytes) -> None:
        self._last.pop(pub, None)

    def sweep(self) -> None:
        now = self._clock()
        for pub, t in list(self._last.items()):
            if now - t >= self._window:
                del self._last[pub]
                self._changed(pub, False)

    async def run(self) -> None:
        while True:
            await asyncio.sleep(SWEEP)
            self.sweep()
