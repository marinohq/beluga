"""chat.history: bounded answers and paging (the Go node has the same tests in internal/api)."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any

import pytest

from beluga.api import ApiError, Client, serve
from beluga.api import client as client_mod
from beluga.identity import Identity
from beluga.node import Config, Message, Node
from beluga.store import Contact


@pytest.fixture
async def api(tmp_path: Path) -> AsyncIterator[tuple[Node, Client]]:
    n = Node(Config(tmp_path, "127.0.0.1:0"))
    await n.start()
    srv = await serve(n, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    yield n, cl
    await cl.close()
    srv.close()
    await n.close()


def _id(i: int) -> bytes:
    return i.to_bytes(16)


def _fill(n: Node, count: int, text: str) -> None:
    pub = Identity.generate().public_key
    n.store.put_contact(Contact(pub, "bob"))
    for i in range(count):
        n._record(Message(_id(i), pub, False, text, i))


async def test_history_of_any_size_opens(api: tuple[Node, Client]) -> None:
    """QA H1: an answer stays under the line limit, and paging reaches the first message."""
    n, cl = api
    _fill(n, 150, "ü" * 8000)  # JSON writes six bytes for each
    seen: list[str] = []
    params: dict[str, Any] = {"contact": "bob"}
    pages = 0
    while True:
        r = await cl.call("chat.history", params)
        assert r["messages"]
        seen = [m["id"] for m in r["messages"]] + seen
        pages += 1
        if not r["more"]:
            break
        params["before"] = seen[0]
    assert seen == [_id(i).hex() for i in range(150)]
    assert pages > 1
    assert await cl.history("bob") == [m.public() for m in n.history("bob")]
    assert (await cl.call("node.info"))["impl"] == "beluga-py"


@pytest.mark.parametrize(
    ("params", "want", "more"),
    [
        ({}, [0, 1, 2, 3, 4], False),
        ({"limit": 2}, [3, 4], True),
        ({"limit": 2, "before": _id(3).hex()}, [1, 2], True),
        ({"limit": 2, "before": _id(2).hex()}, [0, 1], False),
        ({"before": _id(0).hex()}, [], False),
    ],
)
async def test_limit_and_before(
    api: tuple[Node, Client], params: dict[str, Any], want: list[int], more: bool
) -> None:
    n, cl = api
    _fill(n, 5, "x")
    r = await cl.call("chat.history", {"contact": "bob", **params})
    assert [m["id"] for m in r["messages"]] == [_id(i).hex() for i in want]
    assert r["more"] is more


@pytest.mark.parametrize(
    ("params", "code"),
    [
        ({"limit": 0}, -32602),
        ({"limit": 1001}, -32602),
        ({"limit": True}, -32602),
        ({"before": "zz"}, -32602),
        ({"before": 7}, -32602),
        ({"before": _id(99).hex()}, 1),
    ],
)
async def test_bad_params(api: tuple[Node, Client], params: dict[str, Any], code: int) -> None:
    n, cl = api
    _fill(n, 5, "x")
    with pytest.raises(ApiError) as e:
        await cl.call("chat.history", {"contact": "bob", **params})
    assert e.value.code == code


async def test_server_replaces_oversize_answer(
    api: tuple[Node, Client], monkeypatch: pytest.MonkeyPatch
) -> None:
    n, cl = api
    monkeypatch.setattr(n, "info", lambda: {"x": "y" * (1 << 20)})
    with pytest.raises(ApiError, match="too large"):
        await cl.call("node.info")
    assert (await cl.call("contact.list")) == {"contacts": []}


async def test_client_skips_oversize_answer(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A line above the client's limit (an older node) is skipped; the connection stays usable."""
    monkeypatch.setattr(client_mod, "MAX_ANSWER", 1 << 16)

    async def serve_one(r: asyncio.StreamReader, w: asyncio.StreamWriter) -> None:
        await r.readline()
        w.write(b'{"id":1,"result":"' + b"y" * (1 << 18) + b'"}\n')
        await r.readline()
        w.write(b'{"id":2,"result":"ok"}\n')
        await w.drain()
        w.close()

    srv = await asyncio.start_unix_server(serve_one, path=str(tmp_path / "s"))
    cl = await Client.connect(tmp_path / "s")
    with pytest.raises(ApiError, match="too large"):
        await cl.call("big")
    assert await cl.call("node.info") == "ok"
    await cl.close()
    srv.close()
