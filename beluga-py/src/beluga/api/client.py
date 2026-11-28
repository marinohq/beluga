"""Client for the local API (spec/local-api.md). Used by the CLI."""

from __future__ import annotations

import asyncio
import itertools
import json
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any

MAX_ANSWER = 16 << 20  # nodes keep under 1 MiB; older ones didn't
HISTORY_LIMIT = 1000  # messages that Client.history loads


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
        r, w = await asyncio.open_unix_connection(str(path), limit=MAX_ANSWER)
        return cls(r, w)

    async def close(self) -> None:
        self._w.close()
        await self._w.wait_closed()

    async def _read(self) -> dict[str, Any]:
        skipped = False
        while True:
            try:
                line = await self._r.readuntil(b"\n")
                break
            except asyncio.LimitOverrunError as e:  # skip to the end of it and stay usable
                skipped = True
                await self._r.readexactly(e.consumed)
            except asyncio.IncompleteReadError as e:
                raise ApiError(0, "node closed the connection") from e
        if skipped:
            raise ApiError(0, "the answer is too large")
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

    async def history(self, contact: str) -> list[dict[str, Any]]:
        """The last HISTORY_LIMIT messages, oldest first, in as many answers as it takes."""
        out: list[dict[str, Any]] = []
        while True:
            params: dict[str, Any] = {"contact": contact, "limit": HISTORY_LIMIT - len(out)}
            if out:
                params["before"] = out[0]["id"]
            r = await self.call("chat.history", params)
            out = r["messages"] + out
            if not r.get("more") or not r["messages"] or len(out) >= HISTORY_LIMIT:
                return out[-HISTORY_LIMIT:]

    async def subscribe(self) -> AsyncIterator[dict[str, Any]]:
        """Subscribe, then return the event stream. Events after this call returns are delivered."""
        await self.call("events.subscribe")
        return self._events()

    async def _events(self) -> AsyncIterator[dict[str, Any]]:
        while True:
            note = await self._read()
            if note.get("method") == "event":
                yield note["params"]
