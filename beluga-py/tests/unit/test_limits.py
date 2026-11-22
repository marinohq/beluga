"""Peer limits (node/limits.py) and the week-1 fixes they back: dedupe, renames, saved addresses."""

from __future__ import annotations

from collections.abc import AsyncIterator
from pathlib import Path

import pytest

from beluga.node import Config, Node
from beluga.node.limits import Bucket, SeenIds, TransferSlots
from beluga.session import PROTO_CHAT, initiate
from beluga.store import Contact
from beluga.transport import dial
from beluga.wire.bodies import ChatAck, ChatMsg, expect


def test_seen_ids_bounded() -> None:
    s = SeenIds(per_contact=3)
    assert all(s.first_sighting(b"c", bytes([i])) for i in range(4))
    assert not s.first_sighting(b"c", b"\x03")
    assert s.first_sighting(b"c", b"\x00")  # the oldest was forgotten
    assert s.first_sighting(b"other", b"\x03")  # per contact


def test_transfer_slots() -> None:
    slots = TransferSlots(per_contact=1, total=2)
    with slots.admit(b"a") as ok1, slots.admit(b"a") as ok2, slots.admit(b"b") as ok3:
        assert (ok1, ok2, ok3) == (True, False, True)
        with slots.admit(b"c") as ok4:
            assert not ok4  # total reached
    assert slots.total == 0


def test_bucket() -> None:
    b = Bucket(per_minute=60, burst=2)
    assert b.allow(0.0)
    assert b.allow(0.0)
    assert not b.allow(0.0)
    assert b.allow(1.1)


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


@pytest.fixture
async def pair(tmp_path: Path) -> AsyncIterator[tuple[Node, Node]]:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    await b.add_contact(a.create_invite(), name="alice")
    yield a, b
    await a.close()
    await b.close()


async def test_retried_message_recorded_once(pair: tuple[Node, Node]) -> None:
    a, b = pair
    conn = await dial(a.hints[0])
    stream = await initiate(conn, b.ident, PROTO_CHAT, remote_pub=a.ident.public_key)
    env = ChatMsg("once", 1).envelope()
    for _ in range(2):
        await stream.send_message(env)
        assert expect(await stream.recv_message(), ChatAck).acked_id == env.id
    await stream.close()
    assert len(a.history(b.ident.short)) == 1


async def test_redeem_keeps_name(pair: tuple[Node, Node]) -> None:
    a, b = pair
    a.store.put_contact(Contact(b.ident.public_key, "bob"))
    before = a.store.contact(b.ident.public_key)
    assert before is not None
    await b.add_contact(a.create_invite())
    after = a.store.contact(b.ident.public_key)
    mine = b.store.contact(a.ident.public_key)
    assert after is not None
    assert mine is not None
    assert (after.name, after.added_at) == ("bob", before.added_at)
    assert mine.name == "alice"


async def test_address_saved_after_it_works(tmp_path: Path) -> None:
    """Bob moves to a new port. Alice hears it once (LAN beacon), reaches him, and keeps the
    address: after her restart, with no LAN hint left, she still reaches him."""
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    await b.add_contact(a.create_invite(), name="alice")
    await b.close()
    b = await _node(tmp_path / "b")
    port = int(b.hints[0].rpartition(":")[2])
    a._on_lan_peer(b.ident.public_key, "127.0.0.1", port)
    assert (await a.send_chat(b.ident.short, "found you")).state == "delivered"
    await a.close()
    a = await _node(tmp_path / "a")
    try:
        assert (await a.send_chat(b.ident.short, "still there")).state == "delivered"
    finally:
        await a.close()
        await b.close()


async def test_slots_wait_for_a_release() -> None:
    import asyncio

    from beluga.node.limits import TransferSlots

    slots = TransferSlots(per_contact=1, total=8)
    a = b"a" * 32
    with slots.admit(a) as first:
        assert first

        async def late() -> bool:
            async with slots.wait_admit(a, wait=2) as ok:
                return ok

        task = asyncio.create_task(late())
        await asyncio.sleep(0.2)
        assert not task.done()
    assert await asyncio.wait_for(task, 3)
    async with slots.wait_admit(a, wait=0.1) as ok:
        assert ok
