"""`beluga bench`: time many local-API calls on open connections (testbed/bench.sh).

The Go CLI prints the same JSON line, so the harness treats both implementations alike.
"""

from __future__ import annotations

import asyncio
import json
import os
import tempfile
import time
from pathlib import Path
from typing import Any

from beluga.api import ApiError, Client


async def run(
    sock: Path, kind: str, contact: str, count: int, concurrency: int, size: int
) -> dict[str, Any]:
    samples: list[float] = []
    errors = 0
    left = count
    with tempfile.TemporaryDirectory(prefix="beluga-bench-") as tmp:
        paths = []
        if kind == "file":
            for i in range(concurrency):
                p = Path(tmp) / f"bench-{i}.bin"
                p.write_bytes(os.urandom(size))
                paths.append(str(p))
        text = "b" * size

        async def worker(w: int) -> None:
            nonlocal left, errors
            client = await Client.connect(sock)
            try:
                while left > 0:
                    left -= 1
                    t0 = time.perf_counter()
                    try:
                        if kind == "chat":
                            await client.call("chat.send", {"contact": contact, "text": text})
                        else:
                            await client.call("file.send", {"contact": contact, "path": paths[w]})
                    except ApiError:
                        errors += 1
                        continue
                    samples.append((time.perf_counter() - t0) * 1000)
            finally:
                await client.close()

        start = time.perf_counter()
        async with asyncio.TaskGroup() as tg:
            for w in range(concurrency):
                tg.create_task(worker(w))
        wall = (time.perf_counter() - start) * 1000
    return {
        "impl": "beluga-py",
        "kind": kind,
        "count": count,
        "concurrency": concurrency,
        "size": size,
        "samples_ms": [round(s, 3) for s in samples],
        "wall_ms": round(wall, 3),
        "errors": errors,
    }


def main(sock: Path, kind: str, contact: str, count: int, concurrency: int, size: int) -> int:
    if min(count, concurrency, size) < 1:
        raise SystemExit("bench: count, concurrency and size must be positive")
    print(json.dumps(asyncio.run(run(sock, kind, contact, count, concurrency, size))))
    return 0
