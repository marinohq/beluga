"""Transport abstraction (Python-only layer, ADR 0004). Encryption happens in `session`."""

from __future__ import annotations

from typing import Protocol


class Conn(Protocol):
    """Bidirectional byte stream to one peer."""

    async def readexactly(self, n: int, /) -> bytes: ...
    async def write(self, data: bytes) -> None: ...
    async def close(self) -> None: ...
    @property
    def remote_addr(self) -> str: ...
