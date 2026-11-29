"""Offers, limits and the data folder (QA M1, M4, M5, M7, L2). The Go node has the same tests."""

from __future__ import annotations

import asyncio
import os
import shutil
import time
from collections.abc import AsyncIterator
from pathlib import Path

import pytest

from beluga.node import Config, Node, NodeError
from beluga.node.limits import (
    CHAT_BURST,
    CHAT_RATE,
    MAX_INCOMING_PER_CONTACT,
    MAX_OFFERS_PER_CONTACT,
    ChatBudgets,
)
from beluga.node.node import Message


@pytest.fixture
async def pair(tmp_path: Path) -> AsyncIterator[tuple[Node, Node]]:
    a = Node(Config(tmp_path / "a", "127.0.0.1:0", downloads=tmp_path / "dl", auto_accept=10))
    b = Node(Config(tmp_path / "b", "127.0.0.1:0"))
    await a.start()
    await b.start()
    await b.add_contact(a.create_invite(), name="alice")
    yield a, b
    await a.close()
    await b.close()


def _file(tmp_path: Path, name: str, size: int) -> Path:
    p = tmp_path / name
    p.write_bytes(bytes(size))
    return p


async def _offer(q: asyncio.Queue[dict[str, object]]) -> str:
    while (ev := await asyncio.wait_for(q.get(), 10))["type"] != "file.offer":
        pass
    return str(ev["transfer"])


async def test_unanswered_offers_dont_block_other_files(
    pair: tuple[Node, Node], tmp_path: Path
) -> None:
    a, b = pair
    async with a.subscribe() as q:
        sends = [
            asyncio.create_task(b.send_file("alice", _file(tmp_path, f"big{i}", 100)))
            for i in range(MAX_INCOMING_PER_CONTACT)
        ]
        tids = [await _offer(q) for _ in sends]
        async with asyncio.timeout(2):
            out = await b.send_file("alice", _file(tmp_path, "small", 1))
        assert out["state"] == "delivered"
        for t in tids:
            a.accept_file(t, True)
        assert [(await s)["state"] for s in sends] == ["delivered"] * len(sends)


async def test_busy_is_not_declined(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    async with a.subscribe() as q:
        sends = [
            asyncio.create_task(b.send_file("alice", _file(tmp_path, f"big{i}", 100)))
            for i in range(MAX_OFFERS_PER_CONTACT)
        ]
        tids = [await _offer(q) for _ in sends]
        out = await b.send_file("alice", _file(tmp_path, "one more", 100))
        assert out["state"] == "waiting"
        [item] = [m for m in b.history("alice") if m.file and m.file["name"] == "one more"]
        assert item.file is not None
        assert item.file.get("attempts", 0) == 0  # not a broken transfer
        assert b._outbox.is_waiting(a.ident.public_key)
        for t in tids:
            a.accept_file(t, False)
        await asyncio.gather(*sends, return_exceptions=True)


async def test_full_disk_is_not_declined(
    pair: tuple[Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    a, b = pair
    usage = shutil.disk_usage(tmp_path)
    monkeypatch.setattr("beluga.node.node.shutil.disk_usage", lambda _: usage._replace(free=1))
    out = await b.send_file("alice", _file(tmp_path, "x", 1))
    assert out["state"] == "waiting"
    monkeypatch.undo()
    assert (await b.retry_file("alice", out["id"]))["state"] == "delivered"
    a.cfg.max_file_size = 1
    with pytest.raises(NodeError, match="declined"):
        await b.send_file("alice", _file(tmp_path, "y", 5))


async def test_removed_contact_leaves_nothing(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    pub = a.ident.public_key
    async with a.subscribe() as q:
        send = asyncio.create_task(b.send_file("alice", _file(tmp_path, "big", 100)))
        tid = await _offer(q)
        b.remove_contact("alice")
        a.accept_file(tid, False)
        await asyncio.gather(send, return_exceptions=True)
    b._wait(pub)  # as a failed delivery that was running would have done
    assert not b._outbox.is_waiting(pub)
    with pytest.raises(NodeError):
        b._record(Message(b"late", pub, False, "late", 1))
    assert pub not in b._history


async def test_chat_budget(
    pair: tuple[Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    a, b = pair
    a._chat_budgets = ChatBudgets(CHAT_BURST / 1000, 0.0001)
    states = [(await b.send_chat("alice", "x" * 4000)).state for _ in range(6)]
    done = states.count("delivered")
    assert 0 < done < 6
    assert len(a.history(b.ident.short)) == done
    a._chat_budgets = ChatBudgets()
    await b._flush(a.ident.public_key)
    assert len(a.history(b.ident.short)) == 6
    usage = shutil.disk_usage(tmp_path)
    monkeypatch.setattr("beluga.node.node.shutil.disk_usage", lambda _: usage._replace(free=1))
    assert (await b.send_chat("alice", "disk full")).state == "pending"


def test_chat_budget_allows_a_backlog() -> None:
    c = ChatBudgets()
    assert all(c.allow(b"ana", 200, 1000.0) for _ in range(20_000))
    while c.allow(b"ana", 16 << 10, 1000.0):
        pass
    assert c.allow(b"bob", 16 << 10, 1000.0)
    assert c.allow(b"ana", 16 << 10, 1002.0)
    assert CHAT_RATE == 32 << 10


async def test_one_node_per_data_dir(tmp_path: Path) -> None:
    a = Node(Config(tmp_path, "127.0.0.1:0"))
    await a.start()
    with pytest.raises(NodeError, match="already running"):
        Node(Config(tmp_path, "127.0.0.1:0"))
    await a.close()
    b = Node(Config(tmp_path, "127.0.0.1:0"))
    await b.start()
    await b.close()


async def test_sweep_parts(tmp_path: Path) -> None:
    part, old = ".0123456789abcdef.part", time.time() - 7200

    def write(d: Path, name: str, at: float) -> Path:
        d.mkdir(parents=True, exist_ok=True)
        (d / name).write_text("x")
        os.utime(d / name, (at, at))
        return d / name

    own = tmp_path / "n" / "downloads"
    gone = write(own, part, time.time())
    kept = [
        write(own, n, old)
        for n in ("mine.part", ".0123456789abcde.part", ".0123456789ABCDEF.part", "x" + part)
    ]
    shared = tmp_path / "shared"
    stale = write(shared, part, old)
    running = write(shared, ".fedcba9876543210.part", time.time())
    for cfg in (
        Config(tmp_path / "n", "127.0.0.1:0"),
        Config(tmp_path / "m", "127.0.0.1:0", downloads=shared),
    ):
        n = Node(cfg)
        await n.start()
        await n.close()
    assert not gone.exists()
    assert all(p.exists() for p in kept)
    assert not stale.exists()
    assert running.exists()
