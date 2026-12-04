"""The conversation log (app-protocol §5.5, ADR 0019): the same scenarios as the Go node's
internal/node/log_test.go and internal/store/log_test.go."""

from __future__ import annotations

import asyncio
import random
from collections.abc import AsyncIterator, Awaitable, Callable
from pathlib import Path

import pytest

from beluga.api import ApiError, Client, serve
from beluga.node import Config, Message, Node
from beluga.node import log as clog
from beluga.session import PROTO_CHAT_LOG
from beluga.wire.bodies import MAX_LAMPORT, Edit, Text
from beluga.wire.types import MsgType


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


@pytest.fixture
async def pair(tmp_path: Path) -> AsyncIterator[tuple[Node, Node, str]]:
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    await bob.add_contact(alice.create_invite(), name="alice")
    yield alice, bob, bob.ident.short
    await alice.close()
    await bob.close()


async def _until(ok: Callable[[], bool | Awaitable[bool]], what: str) -> None:
    for _ in range(500):
        r = ok()
        if r if isinstance(r, bool) else await r:
            return
        await asyncio.sleep(0.02)
    raise AssertionError(f"never: {what}")


async def test_conversation_log(pair: tuple[Node, Node, str]) -> None:
    alice, bob, to_bob = pair
    hi = await alice.send_chat(to_bob, "hi bob")
    assert hi.state == "delivered"
    assert hi.lamport == 1
    reply = await bob.send_chat("alice", "hi alice", reply_to=hi.id)
    assert reply.state == "delivered"
    assert reply.lamport == 2
    await bob.send_chat("alice", "", sticker=(0, 3))
    bob.react("alice", hi.id.hex(), "🐋")
    alice.edit(to_bob, hi.id.hex(), "hi Bob")
    with pytest.raises(Exception, match="own messages"):
        bob.edit("alice", hi.id.hex(), "not yours")

    def bob_sees() -> bool:
        h = bob.history("alice")
        return len(h) == 3 and h[0].text == "hi Bob" and h[0].edited

    await _until(bob_sees, "bob sees the edit")
    h = bob.history("alice")
    assert h[0].mine == ("🐋", h[0].mine[1] if h[0].mine else 0)
    assert h[2].sticker == (0, 3)
    await _until(lambda: alice.history(to_bob)[0].theirs is not None, "alice sees the reaction")
    assert alice.history(to_bob)[1].reply_to == hi.id

    alice.delete_for_both(to_bob, hi.id.hex())
    await _until(lambda: bob.history("alice")[0].deleted, "bob deletes it")
    gone = bob.history("alice")[0]
    assert gone.text == ""
    assert gone.mine is None
    p = alice.history(to_bob)[0].public()
    assert p["deleted"] is True
    assert p["text"] == ""
    assert "reactions" not in p


async def test_file_targets(pair: tuple[Node, Node, str], tmp_path: Path) -> None:
    """A file is one item with one ID on both sides (the offer's file_id), so reactions and replies
    can name it (TestFileTargets in Go)."""
    alice, bob, to_bob = pair
    src = tmp_path / "map.txt"
    src.write_text("north")
    f = await alice.send_file(to_bob, src)
    assert f["state"] == "delivered"
    await _until(lambda: len(bob.history("alice")) == 1, "bob has the file")
    item = bob.history("alice")[0]
    assert item.id.hex() == f["id"]
    assert item.file is not None
    bob.react("alice", f["id"], "👍")
    await bob.send_chat("alice", "thanks", reply_to=item.id)

    def alice_sees() -> bool:
        h = alice.history(to_bob)
        return len(h) == 2 and h[0].theirs is not None and h[0].theirs[0] == "👍"

    await _until(alice_sees, "alice sees the reaction on her file")
    assert alice.history(to_bob)[1].reply_to.hex() == f["id"]
    with pytest.raises(Exception, match="own messages"):
        bob.edit("alice", f["id"], "x")


async def test_read_receipts_need_both_sides(pair: tuple[Node, Node, str]) -> None:
    alice, bob, to_bob = pair
    m = await alice.send_chat(to_bob, "did you read this?")

    def read() -> bool:
        page, _ = alice.history_page(to_bob, None, 10, 1 << 20)
        return bool(page[0]["state"] == "read")

    bob.read_chat("alice", "")
    assert not bob.receipts
    assert not bob._events.get(alice.ident.public_key)

    bob.set_receipts(True)
    bob.read_chat("alice", "")
    await _until(lambda: not bob._events.get(alice.ident.public_key), "bob's READ went")
    assert not read()  # alice has them off

    alice.set_receipts(True)
    bob.read_chat("alice", m.id.hex())
    await _until(read, "the receipt shows")


async def test_early_event_waits_for_its_message(pair: tuple[Node, Node, str]) -> None:
    alice, bob, _ = pair
    pub, mid = alice.ident.public_key, b"0123456789abcdef"
    await bob._on_log(pub, b"edit-edit-edit-e", Edit(mid, "fixed", 2))
    await bob._on_log(pub, mid, Text("fixd", 1, b"", 1))
    h = bob.history("alice")
    assert len(h) == 1
    assert h[0].text == "fixed"
    assert h[0].edited
    assert bob._tick(pub) == 3


async def test_talking_to_an_older_node(pair: tuple[Node, Node, str]) -> None:
    alice, bob, to_bob = pair
    plain = bob._authorize
    bob._authorize = lambda proto, peer: proto != PROTO_CHAT_LOG and plain(proto, peer)  # type: ignore[method-assign]
    events: list[dict[str, object]] = []
    async with alice.subscribe() as q:
        m = await alice.send_chat(to_bob, "hello old friend")
        assert m.state == "delivered"
        await alice.send_chat(to_bob, "", sticker=(0, 1), reply_to=m.id)
        await _until(lambda: len(bob.history("alice")) == 2, "bob got both")
        h = bob.history("alice")
        assert h[0].lamport == 0
        assert h[1].text == "[sticker]"
        assert h[1].reply_to == b""
        alice.react(to_bob, m.id.hex(), "👍")
        while not any(e["type"] == "chat.too_old" for e in events):
            events.append(await asyncio.wait_for(q.get(), 10))
    assert next(e for e in events if e["type"] == "chat.too_old")["event"] == "react"
    assert not alice._events.get(bob.ident.public_key)


def test_lamport_stops_at_the_limit() -> None:
    assert clog.tick(MAX_LAMPORT) == MAX_LAMPORT
    assert clog.tick(4) == 5


def test_apply_converges_in_any_order() -> None:
    """Any order of the same events, with duplicates, ends in the same conversation."""
    me, them = b"m" * 32, b"t" * 32
    events: list[tuple[clog.Event, bool]] = []
    lam = 0
    for target in (1, 2, 3):
        for by in (True, False):
            for emoji in ("a", "", "b"):
                lam += 1
                events.append(
                    (clog.Event(b"", them, MsgType.REACT, bytes([target]) * 16, emoji, "", lam), by)
                )
        for text in ("one", "two"):
            lam += 1
            events.append(
                (
                    clog.Event(b"", them, MsgType.EDIT, bytes([target]) * 16, "", text, lam),
                    target != 1,
                )
            )
    lam += 1
    events.append((clog.Event(b"", them, MsgType.DELETE, bytes([3]) * 16, "", "", lam), True))

    def run(seed: int) -> list[Message]:
        h = [Message(bytes([i]) * 16, them, i == 1, f"m{i}", i, order=i) for i in (1, 2, 3)]
        order = list(range(len(events)))
        random.Random(seed).shuffle(order)
        for k in order + order[: len(order) // 3]:
            e, by = events[k]
            i = e.target[0] - 1
            h[i], _ = clog.apply_to(h[i], e, by)
        return h

    want = run(0)
    assert want[1].text == "two"
    assert want[2].deleted
    assert want[0].mine
    assert want[0].mine[0] == "b"
    assert me != them
    for seed in range(1, 20):
        assert run(seed) == want


async def test_api_methods(tmp_path: Path) -> None:
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    srv = await serve(bob, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        m = await cl.call("chat.send", {"contact": "alice", "text": "hi"})
        r = await cl.call("chat.send", {"contact": "alice", "text": "again", "reply_to": m["id"]})
        assert r["reply_to"] == m["id"]
        st = await cl.call("chat.send", {"contact": "alice", "sticker": {"pack": 0, "index": 2}})
        assert st["sticker"] == {"pack": 0, "index": 2}
        for bad in (
            {"contact": "alice", "text": "x", "sticker": {"pack": 0, "index": 0}},
            {"contact": "alice"},
            {"contact": "alice", "sticker": {"index": 0}},
            {"contact": "alice", "text": "x", "reply_to": "abcd"},
            {"contact": "alice", "text": "x", "reply_to": "ab" * 16},
        ):
            with pytest.raises(ApiError):
                await cl.call("chat.send", bad)
        got = await cl.call("chat.react", {"contact": "alice", "id": m["id"], "emoji": "🐋"})
        assert got["reactions"] == {"mine": "🐋"}
        with pytest.raises(ApiError):
            await cl.call("chat.react", {"contact": "alice", "id": m["id"]})
        got = await cl.call("chat.edit", {"contact": "alice", "id": m["id"], "text": "hello"})
        assert got["edited"] is True
        assert got["text"] == "hello"
        with pytest.raises(ApiError):
            await cl.call("chat.delete", {"contact": "alice", "id": m["id"], "for": "everyone"})
        got = await cl.call("chat.delete", {"contact": "alice", "id": m["id"], "for": "both"})
        assert got["deleted"] is True
        assert await cl.call("receipts.get") == {"on": False}
        assert await cl.call("receipts.set", {"on": True}) == {"on": True}
        with pytest.raises(ApiError):
            await cl.call("receipts.set", {})
    finally:
        await cl.close()
        srv.close()
        await alice.close()
        await bob.close()
