"""Client for the local API (spec/local-api.md). Used by the CLI."""

from __future__ import annotations

import asyncio
import itertools
import json
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any

from beluga.api.server import MAX_LINE


class ApiError(Exception):
    def __init__(self, code: int, message: str) -> None:
        super().__init__(message)
        self.code = code


class Client:
    def __init__(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        self._r, self._w = reader, writer
        self._ids = itertools.count(1)

    @classmethod
    async def connect(cls, path: Path) -> Client:
        r, w = await asyncio.open_unix_connection(str(path), limit=MAX_LINE)
        return cls(r, w)

    async def close(self) -> None:
        self._w.close()
        await self._w.wait_closed()

    async def _read(self) -> dict[str, Any]:
        line = await self._r.readline()
        if not line:
            raise ApiError(0, "node closed the connection")
        obj: dict[str, Any] = json.loads(line)
        return obj

    async def call(self, method: str, params: dict[str, Any] | None = None) -> Any:
        rid = next(self._ids)
        req = {"jsonrpc": "2.0", "id": rid, "method": method, "params": params or {}}
        self._w.write(json.dumps(req).encode() + b"\n")
        await self._w.drain()
        resp = await self._read()
        if "error" in resp:
            raise ApiError(resp["error"]["code"], resp["error"]["message"])
        return resp["result"]

    async def subscribe(self) -> AsyncIterator[dict[str, Any]]:
        """Subscribe, then return the event stream. Events after this call returns are delivered."""
        await self.call("events.subscribe")
        return self._events()

    async def _events(self) -> AsyncIterator[dict[str, Any]]:
        while True:
            note = await self._read()
            if note.get("method") == "event":
                yield note["params"]
