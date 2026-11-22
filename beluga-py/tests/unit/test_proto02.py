"""Protocol 0.2.0: display names on first contact, HINTS on chat streams, asking for big files."""

from __future__ import annotations

import asyncio
from pathlib import Path

import pytest

from beluga.identity import Identity
from beluga.node import Config, Node, NodeError
from beluga.store import Contact


async def _node(path: Path, **kw: int) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl", **kw))  # type: ignore[arg-type]
    await n.start()
    return n


async def test_names_exchanged(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        a.set_name("Alice \U0001f40b")
        b.set_name("Bob")
        with pytest.raises(NodeError):
            a.set_name("bad\u202ename")
        await b.add_contact(a.create_invite())
        ca, cb = b.store.contact(a.ident.public_key), a.store.contact(b.ident.public_key)
        assert ca is not None
        assert cb is not None
        assert (ca.name, cb.name) == ("Alice \U0001f40b", "Bob")
    finally:
        await a.close()
        await b.close()


async def test_suggested_name_made_unique(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        b.set_name("Sam")
        a.store.put_contact(Contact(Identity.generate().public_key, "Sam"))
        await b.add_contact(a.create_invite(), name="alice")
        c = a.store.contact(b.ident.public_key)
        assert c is not None
        assert c.name == "Sam 2"
    finally:
        await a.close()
        await b.close()


async def test_hints_update_stored_addresses(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await b.add_contact(a.create_invite(), name="alice")
        a.store.set_hints(b.ident.public_key, ("127.0.0.1:1",))
        assert (await b.send_chat("alice", "I moved")).state == "delivered"
        c = a.store.contact(b.ident.public_key)
        assert c is not None
        assert c.hints == b.hints
    finally:
        await a.close()
        await b.close()


@pytest.mark.parametrize("accept", [True, False])
async def test_large_file_waits_for_accept(tmp_path: Path, accept: bool) -> None:
    a, b = await _node(tmp_path / "a", auto_accept=10), await _node(tmp_path / "b")
    src = tmp_path / "big.bin"
    src.write_bytes(bytes(64))
    try:
        await b.add_contact(a.create_invite(), name="alice")
        async with a.subscribe() as q:
            send = asyncio.create_task(b.send_file("alice", src))
            while (ev := await asyncio.wait_for(q.get(), 5))["type"] != "file.offer":
                pass
        assert (ev["name"], ev["size"]) == ("big.bin", 64)
        a.accept_file(ev["transfer"], accept)
        if accept:
            await send
        else:
            with pytest.raises(NodeError):
                await send
        with pytest.raises(NodeError):
            a.accept_file(ev["transfer"], True)
    finally:
        await a.close()
        await b.close()
