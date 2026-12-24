"""chat.read, chat.delete, chat.search and unread counts (the Go node has the same tests)."""

from __future__ import annotations

import asyncio
import os
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any

import pytest

from beluga.api import ApiError, Client, serve
from beluga.identity import Identity
from beluga.node import Config, Message, Node, NodeError
from beluga.store import Contact


@pytest.fixture
async def pair(tmp_path: Path) -> AsyncIterator[tuple[Node, Node]]:
    a, b = Node(Config(tmp_path / "a", "127.0.0.1:0")), Node(Config(tmp_path / "b", "127.0.0.1:0"))
    await a.start()
    await b.start()
    await b.add_contact(a.create_invite(), name="alice")
    yield a, b
    await a.close()
    await b.close()


async def _event(q: asyncio.Queue[dict[str, Any]], kind: str) -> dict[str, Any]:
    while (ev := await asyncio.wait_for(q.get(), 10))["type"] != kind:
        pass
    return ev


async def test_unread_and_read(pair: tuple[Node, Node]) -> None:
    a, b = pair
    ref = b.ident.short
    c = a.store.find(ref)
    async with a.subscribe() as q:
        first = await b.send_chat("alice", "one")
        assert (await _event(q, "chat.message"))["unread"] == 1
        await b.send_chat("alice", "two")
        assert a.view(c)["unread"] == 2
        assert a.read_chat(ref, first.id.hex())["unread"] == 1
        ev = await _event(q, "chat.read")
        assert (ev["contact"], ev["unread"]) == (ref, 1)
    assert a.read_chat(ref, first.id.hex())["unread"] == 1  # never back
    assert a.read_chat(ref, "") == {"contact": ref, "unread": 0}
    with pytest.raises(NodeError):
        a.read_chat(ref, "00")
    assert b.view(b.store.find("alice"))["unread"] == 0  # own messages don't count


async def test_delete_here(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    m = await b.send_chat("alice", "for both")
    src = tmp_path / "notes.txt"
    src.write_bytes(b"x")
    f = await b.send_file("alice", src)
    b._sending_items.add(bytes.fromhex(f["id"]))
    with pytest.raises(NodeError, match="being sent"):
        b.delete_message("alice", f["id"])
    b._sending_items.clear()
    async with b.subscribe() as q:
        for mid in (m.id.hex(), f["id"]):
            assert b.delete_message("alice", mid)["deleted"] is True
            assert (await _event(q, "chat.deleted"))["id"] == mid
    assert b.history("alice") == []
    assert len(a.history(b.ident.short)) == 2  # for me only
    assert src.exists()
    a.delete_message(b.ident.short, m.id.hex())
    assert a.view(a.store.find(b.ident.short))["unread"] == 1
    with pytest.raises(NodeError):
        b.delete_message("alice", "00")


async def test_deleted_message_does_not_come_back_or_go(pair: tuple[Node, Node]) -> None:
    a, b = pair
    m = await b.send_chat("alice", "once")
    a.delete_message(b.ident.short, m.id.hex())
    c = b.store.find("alice")
    await b._deliver(c, [m])  # its ACK was lost: it comes again
    assert a.history(b.ident.short) == []
    p = Message(b"p" * 16, c.pub, True, "take it back", 1, state="pending")
    b._record(p)
    b.delete_message("alice", p.id.hex())
    await b._flush(c.pub)
    assert a.history(b.ident.short) == []


async def test_search(pair: tuple[Node, Node]) -> None:
    a, b = pair
    for s in ("Dinner on Friday?", "no", "friday it is"):
        await b.send_chat("alice", s)
    ms, more = b.search("", "FRIDAY", 10, 1 << 20)
    assert [m["text"] for m in ms] == ["friday it is", "Dinner on Friday?"]
    assert not more
    ms, more = b.search("alice", "friday", 1, 1 << 20)
    assert len(ms) == 1
    assert more
    with pytest.raises(NodeError):
        b.search("nobody", "x", 1, 1 << 20)
    assert a.history(b.ident.short)


async def test_over_api(tmp_path: Path) -> None:
    n = Node(Config(tmp_path, "127.0.0.1:0"))
    await n.start()
    srv = await serve(n, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        pub = Identity.generate().public_key
        n.store.put_contact(Contact(pub, "bob"))
        for i in range(150):
            n._on_incoming(Message(i.to_bytes(16), pub, False, "ü" * 8000, i))
        assert (await cl.call("contact.list"))["contacts"][0]["unread"] == 150
        r = await cl.call("chat.search", {"query": "Ü", "limit": 200})
        assert r["more"]
        assert 0 < len(r["messages"]) < 150
        assert (await cl.call("chat.read", {"contact": "bob"}))["unread"] == 0
        for method, params, code in (
            ("chat.read", {}, -32602),
            ("chat.read", {"contact": "bob", "id": "zz"}, 1),
            ("chat.delete", {"contact": "bob"}, -32602),
            ("chat.delete", {"contact": "bob", "id": "00"}, 1),
            ("chat.search", {}, -32602),
            ("chat.search", {"query": "x" * 257}, -32602),
            ("chat.search", {"query": "x", "limit": 201}, -32602),
            ("chat.search", {"query": "x", "contact": "nobody"}, 1),
        ):
            with pytest.raises(ApiError) as e:
                await cl.call(method, params)
            assert e.value.code == code, (method, params)
    finally:
        await cl.close()
        srv.close()
        await n.close()


@pytest.mark.parametrize(
    ("method", "params"),
    [
        ("chat.send", {"contact": "alice", "text": "\ud800"}),
        ("chat.search", {"query": "a\udfff"}),
        ("chat.delete", {"contact": "\ud800", "id": "00"}),
        ("contact.rename", {"contact": "alice", "name": "\ud800"}),
        ("profile.set", {"name": "\ud800"}),
    ],
)
async def test_text_that_is_not_unicode(
    pair: tuple[Node, Node], tmp_path: Path, method: str, params: dict[str, Any]
) -> None:
    """Half a surrogate pair is an error for that call only: the connection and the state stay."""
    _, b = pair
    srv = await serve(b, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        with pytest.raises(ApiError) as e:
            await cl.call(method, params)
        assert e.value.code == -32602
        assert (await cl.call("node.info"))["node_id"]
        assert b.history("alice") == []
        assert b.store.find("alice").name == "alice"
        ok = await cl.call("chat.send", {"contact": "alice", "text": "🐳"})  # a whole pair is fine
        assert ok["text"] == "🐳"
    finally:
        await cl.close()
        srv.close()


@pytest.mark.parametrize("method", ["share.set", "file.send"])
@pytest.mark.parametrize("path", ["/tmp/\ud800", "/tmp/\0x", "~no-such-user-here/x"])
async def test_path_that_is_none(
    pair: tuple[Node, Node], tmp_path: Path, method: str, path: str
) -> None:
    """A path that can't be one is an error for that call only, and leaves no file item."""
    _, b = pair
    srv = await serve(b, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        with pytest.raises(ApiError):
            await cl.call(method, {"contact": "alice", "path": path})
        assert (await cl.call("node.info"))["node_id"]
        assert b.history("alice") == []
        assert b.share.root is None
    finally:
        await cl.close()
        srv.close()


@pytest.mark.parametrize(
    ("name", "head"),
    [("a.JPG", b""), ("photo", b"\xff\xd8\xff\xe1"), ("clip", b"\0\0\0\x18ftypmp42")],
)
async def test_photo_that_cannot_be_cleaned(
    pair: tuple[Node, Node], tmp_path: Path, name: str, head: bytes
) -> None:
    """Asked to take the location out of a photo, this node refuses: it can't, and must say so."""
    _, b = pair
    await asyncio.to_thread((tmp_path / name).write_bytes, head)
    await asyncio.to_thread((tmp_path / "notes.txt").write_text, "x")
    srv = await serve(b, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        send = {"contact": "alice", "clean": True}
        with pytest.raises(ApiError, match="original"):
            await cl.call("file.send", send | {"path": str(tmp_path / name)})
        assert b.history("alice") == []
        await cl.call("file.send", send | {"path": str(tmp_path / "notes.txt")})
        assert len(b.history("alice")) == 1
    finally:
        await cl.close()
        srv.close()


async def test_file_name_that_is_not_utf8(pair: tuple[Node, Node], tmp_path: Path) -> None:
    """A name that isn't UTF-8 can't be offered: refused, and no item stays on "sending"."""
    _, b = pair
    name = os.fsdecode(str(tmp_path / "bad").encode() + b"\xff.txt")
    try:
        await asyncio.to_thread(Path(name).write_text, "x")
    except OSError:
        pytest.skip("this file system has only UTF-8 names")  # APFS
    srv = await serve(b, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        with pytest.raises(ApiError):
            await cl.call("file.send", {"contact": "alice", "path": name})
        assert (await cl.call("node.info"))["node_id"]
        assert b.history("alice") == []
    finally:
        await cl.close()
        srv.close()
