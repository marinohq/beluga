"""Two Python nodes on loopback: invite, chat, file transfer, and the local API."""

from __future__ import annotations

import asyncio
import json
import os
from collections.abc import AsyncIterator
from pathlib import Path

import pytest

from beluga.api import ApiError, Client, serve
from beluga.discovery import Invite
from beluga.identity import Identity
from beluga.node import Config, Node, NodeError
from beluga.node.node import Message
from beluga.session import PROTO_CHAT, PROTO_CONTACT, HandshakeError, initiate
from beluga.transport import dial
from beluga.wire.bodies import InviteRedeem


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


@pytest.fixture
async def pair(tmp_path: Path) -> AsyncIterator[tuple[Node, Node]]:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    yield a, b
    await a.close()
    await b.close()


async def _befriend(a: Node, b: Node) -> None:
    c = await b.add_contact(a.create_invite(), name="alice")
    assert c.pub == a.ident.public_key
    assert a.store.is_contact(b.ident.public_key)


async def test_invite_is_one_time(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    uri = a.create_invite()
    await b.add_contact(uri)
    c = await _node(tmp_path / "c")
    try:
        with pytest.raises(NodeError, match="rejected"):
            await c.add_contact(uri)
    finally:
        await c.close()
    assert not a.store.is_contact(c.ident.public_key)


async def test_invite_answer_lost(pair: tuple[Node, Node]) -> None:
    """The inviter stored the contact, and its answer never arrived: the invitee tries again."""
    a, b = pair
    uri = a.create_invite()
    inv = Invite.from_uri(uri)
    stream = await initiate(await dial(a.hints[0]), b.ident, PROTO_CONTACT)
    async with a.subscribe() as events, asyncio.timeout(10):
        await stream.send_message(InviteRedeem(inv.secret, b.hints, "").envelope())
        while (await events.get())["type"] != "contact.added":
            pass
    await stream.close()  # unread
    assert not b.store.is_contact(a.ident.public_key)
    await b.add_contact(uri)
    assert b.store.is_contact(a.ident.public_key)
    assert len(a.store.contacts()) == 1


async def test_expired_invite(pair: tuple[Node, Node]) -> None:
    a, b = pair
    inv = Invite(a.ident.public_key, a.hints, os.urandom(16), 1)
    with pytest.raises(NodeError, match="expired"):
        await b.add_contact(inv.to_uri())


async def test_invite_for_wrong_identity(pair: tuple[Node, Node]) -> None:
    a, b = pair
    impostor = Invite(Identity.generate().public_key, a.hints, os.urandom(16), 2**40)
    with pytest.raises(NodeError, match="unreachable"):
        await b.add_contact(impostor.to_uri())


async def test_chat_both_ways(pair: tuple[Node, Node]) -> None:
    a, b = pair
    await _befriend(a, b)
    async with a.subscribe() as q:
        m = await b.send_chat("alice", "hello belu")
        assert m.state == "delivered"
        while (ev := await asyncio.wait_for(q.get(), 5))["type"] == "contact.presence":
            pass
    assert ev["type"] == "chat.message"
    assert ev["message"]["text"] == "hello belu"
    assert [x.id for x in b.history("alice")] == [m.id]
    assert (await a.send_chat(b.ident.node_id.hex()[:8], "hi back")).state == "delivered"
    assert a.history(b.ident.short)[-1].outgoing


async def test_non_contact_is_refused(pair: tuple[Node, Node]) -> None:
    a, _ = pair
    stranger = Identity.generate()
    conn = await dial(a.hints[0])
    # refused: the connection ends, or is reset (a refusal leaves no TIME_WAIT behind)
    with pytest.raises((HandshakeError, asyncio.IncompleteReadError, ConnectionResetError)):
        await initiate(conn, stranger, PROTO_CHAT, remote_pub=a.ident.public_key)
    await conn.close()


@pytest.mark.parametrize("size", [0, 1, 61440, 61441, 300_000])
async def test_file_transfer(pair: tuple[Node, Node], tmp_path: Path, size: int) -> None:
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "photo.bin"
    src.write_bytes(os.urandom(size))
    async with a.subscribe() as q, b.subscribe() as sent:
        out = await b.send_file("alice", src)
        while (ev := await asyncio.wait_for(q.get(), 5))["type"] != "file.done":
            pass
        while (st := await asyncio.wait_for(sent.get(), 5))["type"] != "file.started":
            pass
    assert out["size"] == size
    assert st["transfer"] == out["transfer"]
    got_started = (st["direction"], st["name"], st["size"], st["contact"])
    assert got_started == ("out", "photo.bin", size, a.ident.short)
    got = Path(ev["path"])
    assert got.read_bytes() == src.read_bytes()  # noqa: ASYNC240
    assert got.parent == a.cfg.downloads
    assert not list(got.parent.glob(".*.part"))


async def test_file_over_limit_is_declined(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    a.cfg.max_file_size = 10
    await _befriend(a, b)
    src = tmp_path / "big.bin"
    src.write_bytes(b"x" * 11)
    with pytest.raises(NodeError, match="declined"):
        await b.send_file("alice", src)


async def test_file_is_a_conversation_item(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "Holiday.JPG"
    src.write_bytes(b"not really a jpeg")
    async with a.subscribe() as q:
        out = await b.send_file("alice", src)
        while (ev := await asyncio.wait_for(q.get(), 5))["type"] != "chat.message":
            pass
    msg = ev["message"]
    assert msg["text"] == ""
    assert msg["state"] == "received"
    assert msg["file"]["name"] == "Holiday.JPG"
    assert msg["file"]["mime"] == "image/jpeg"
    assert Path(msg["file"]["path"]).read_bytes() == b"not really a jpeg"  # noqa: ASYNC240
    [sent] = b.history("alice")
    assert sent.state == "delivered"
    assert sent.id.hex() == out["id"]
    assert sent.file is not None
    assert sent.file["path"] == str(src)
    [got] = a.history(b.ident.short)
    assert got.file is not None
    assert got.file["size"] == 17


async def test_unreachable_file_is_a_waiting_item(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    await _befriend(a, b)
    await a.close()
    src = tmp_path / "notes.txt"
    src.write_bytes(b"x")
    out = await b.send_file("alice", src)
    assert out["state"] == "waiting"
    [item] = b.history("alice")
    assert item.state == "waiting"
    assert item.file is not None


async def test_api_roundtrip(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    sock_a, sock_b = a.cfg.data_dir / "api.sock", b.cfg.data_dir / "api.sock"
    srv_a, srv_b = await serve(a, sock_a), await serve(b, sock_b)
    assert sock_a.stat().st_mode & 0o777 == 0o600
    ca, cb = await Client.connect(sock_a), await Client.connect(sock_b)
    try:
        info = await ca.call("node.info")
        assert info["short"] == a.ident.short
        uri = (await ca.call("invite.create", {"ttl_s": 600}))["link"]
        added = await cb.call("contact.add", {"uri": uri, "name": "alice"})
        assert added["short"] == a.ident.short
        assert added["verified"] is False
        sa = await ca.call("contact.safety", {"contact": b.ident.short})
        sb = await cb.call("contact.safety", {"contact": "alice"})
        assert sa["safety_number"] == sb["safety_number"]
        assert len(sa["safety_number"].split()) == 12
        assert (await cb.call("contact.verify", {"contact": "alice", "verified": True}))["verified"]
        assert (await cb.call("contact.list"))["contacts"][0]["verified"] is True
        with pytest.raises(ApiError) as e:
            await cb.call("contact.verify", {"contact": "alice"})
        assert e.value.code == -32602
        events = await Client.connect(sock_a)
        stream = await events.subscribe()
        sent = await cb.call("chat.send", {"contact": "alice", "text": "via api"})
        while (ev := await asyncio.wait_for(anext(stream), 5))["type"] == "contact.presence":
            pass
        assert ev["type"] == "chat.message"
        assert ev["message"]["id"] == sent["id"]
        hist = await cb.call("chat.history", {"contact": "alice"})
        assert hist["messages"][0]["text"] == "via api"
        with pytest.raises(ApiError) as e:
            await cb.call("chat.send", {"contact": "nobody", "text": "x"})
        assert e.value.code == 1
        gone = _waiting_item(b, tmp_path / "gone.txt")
        with pytest.raises(ApiError) as e:
            await cb.call("file.retry", {"contact": "alice", "id": gone.id.hex()})
        assert e.value.code == 2  # the file is gone: apps needn't read the message
        with pytest.raises(ApiError) as e:
            await cb.call("invite.create", {"ttl_s": 1})
        assert e.value.code == -32602
        with pytest.raises(ApiError) as e:
            await cb.call("no.such")
        assert e.value.code == -32601
        await events.close()
    finally:
        await ca.close()
        await cb.close()
        srv_a.close()
        srv_b.close()


async def test_remove_contact(pair: tuple[Node, Node]) -> None:
    a, b = pair
    await _befriend(a, b)
    await b.send_chat("alice", "hello")
    r = b.remove_contact("alice")
    assert r["removed"] is True
    assert not b.store.is_contact(a.ident.public_key)
    with pytest.raises(NodeError):
        b.history("alice")
    with pytest.raises(NodeError):
        b.remove_contact("alice")
    m = await a.send_chat(b.ident.short, "are you there?")
    assert m.state == "pending"  # b refuses a removed contact's chat


async def test_waiting_file_goes_when_the_contact_shows_up(
    pair: tuple[Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "notes.txt"
    src.write_bytes(b"retry me")
    real_open = b._open

    async def unreachable(*args: object, **kwargs: object) -> object:
        raise NodeError("peer unreachable")

    monkeypatch.setattr(b, "_open", unreachable)
    assert (await b.send_file("alice", src))["state"] == "waiting"
    [waiting] = b.history("alice")
    assert waiting.state == "waiting"
    with pytest.raises(NodeError, match="no such file"):
        await b.retry_file("alice", "00" * 16)
    b._sending_items.add(waiting.id)
    with pytest.raises(NodeError, match="being sent"):
        await b.retry_file("alice", waiting.id.hex())
    b._sending_items.discard(waiting.id)
    monkeypatch.setattr(b, "_open", real_open)
    async with b.subscribe() as q:
        b._outbox.showed_up(a.ident.public_key)
        while True:
            ev = await asyncio.wait_for(q.get(), 5)
            if ev["type"] == "chat.state" and ev["message"]["state"] == "delivered":
                break
    [item] = b.history("alice")
    assert item.state == "delivered"
    assert item.id == waiting.id
    with pytest.raises(NodeError, match="wasn't sent"):
        await b.retry_file("alice", waiting.id.hex())
    [got] = a.history(b.ident.short)
    assert got.file is not None
    assert Path(got.file["path"]).read_bytes() == b"retry me"  # noqa: ASYNC240


def _waiting_item(b: Node, src: Path) -> Message:
    c = b.store.find("alice")
    item = Message(
        id=b"stale-stale-stal",
        contact=c.pub,
        outgoing=True,
        text="",
        sent_at_ms=1,
        state="waiting",
        file={"name": src.name, "size": 4, "path": str(src), "transfer": "t"},
    )
    b._record(item)
    return item


async def test_stale_item_is_not_sent_again(pair: tuple[Node, Node], tmp_path: Path) -> None:
    """A round of retries holds a list of waiting items: one delivered meanwhile must not go again
    from that stale copy."""
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "notes.txt"
    src.write_bytes(b"once")
    item = _waiting_item(b, src)
    c = b.store.find("alice")
    await b._resend(c, item)
    with pytest.raises(NodeError):
        await b._resend(c, item)
    assert len(a.history(b.ident.short)) == 1
    assert [m.state for m in b.history("alice")] == ["delivered"]


async def test_cancelled_file_send_waits(
    pair: tuple[Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A send that is cancelled leaves a waiting item, never one stuck in "sending"."""
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "notes.txt"
    src.write_bytes(b"once")
    started = asyncio.Event()

    async def stall(*_: object, **__: object) -> None:
        started.set()
        await asyncio.Event().wait()

    monkeypatch.setattr("beluga.node.node.filex.send_file", stall)
    task = asyncio.create_task(b.send_file("alice", src))
    await asyncio.wait_for(started.wait(), 10)
    task.cancel()
    with pytest.raises(asyncio.CancelledError):
        await task
    assert [m.state for m in b.history("alice")] == ["waiting"]
    assert b._outbox.is_waiting(a.ident.public_key)


async def test_delivered_means_recorded(pair: tuple[Node, Node], tmp_path: Path) -> None:
    """FILE_DONE comes after the file is saved and recorded."""
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "notes.txt"
    src.write_bytes(b"x")
    for i in range(20):
        await b.send_file("alice", src)
        assert len(a.history(b.ident.short)) == i + 1


async def test_unsaved_file_is_sent_again(
    pair: tuple[Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    a, b = pair
    await _befriend(a, b)
    src = tmp_path / "notes.txt"
    src.write_bytes(b"x")

    def full(*_: object) -> None:
        raise OSError("disk full")

    monkeypatch.setattr(a, "_record", full)
    out = await b.send_file("alice", src)
    assert out["state"] == "waiting"
    downloads = a._downloads()
    assert list(downloads.iterdir()) == []
    monkeypatch.undo()
    monkeypatch.setattr("beluga.filex.filex.save", full)
    assert (await b.retry_file("alice", out["id"]))["state"] == "waiting"
    assert list(downloads.iterdir()) == []
    monkeypatch.undo()
    assert (await b.retry_file("alice", out["id"]))["state"] == "delivered"
    assert len(a.history(b.ident.short)) == 1
    assert len(list(downloads.iterdir())) == 1


async def test_api_answers_json_nested_too_deep(pair: tuple[Node, Node], tmp_path: Path) -> None:
    """It is a parse error like any other: the connection stays usable."""
    a, _ = pair
    srv = await serve(a, tmp_path / "s")
    r, w = await asyncio.open_unix_connection(str(tmp_path / "s"))
    try:
        for line, want in (
            (b'{"jsonrpc":"2.0","id":1,"method":"node.info","params":' + b"[" * 500_000, "error"),
            (b'{"jsonrpc":"2.0","id":2,"method":"node.info"}', "result"),
        ):
            w.write(line + b"\n")
            async with asyncio.timeout(10):
                assert want in json.loads(await r.readline())
    finally:
        w.close()
        srv.close()
