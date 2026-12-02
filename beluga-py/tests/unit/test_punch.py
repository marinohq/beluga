"""TCP hole punching over the contact relay (spec/py-transport.md, "Hole punching")."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator
from dataclasses import replace
from pathlib import Path
from typing import Any

import pytest

from beluga.nat import punch
from beluga.node import Config, Node
from beluga.wire import Envelope, WireError


def test_messages_are_strict() -> None:
    assert punch.parse_connect(punch.connect_msg(["192.0.2.1:7400"])) == ("192.0.2.1:7400",)
    punch.parse_sync(punch.sync_msg())
    for bad in (
        Envelope(t=punch.PUNCH_CONNECT, body={0: []}),  # no address
        Envelope(t=punch.PUNCH_CONNECT, body={0: ["a:1"] * 9}),  # too many
        Envelope(t=punch.PUNCH_CONNECT, body={0: ["no-port"]}),
        Envelope(t=punch.PUNCH_CONNECT, body={0: ["a:1"], 1: 0}),  # extra key
        Envelope(t=punch.PUNCH_SYNC, body={}),  # wrong type for CONNECT
    ):
        with pytest.raises(WireError):
            punch.parse_connect(bad)
    with pytest.raises(WireError):
        punch.parse_sync(Envelope(t=punch.PUNCH_SYNC, body={0: 1}))


async def _node(path: Path, **kw: object) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl", **kw))  # type: ignore[arg-type]
    await n.start()
    return n


@pytest.fixture
async def trio(tmp_path: Path) -> AsyncIterator[tuple[Node, Node, Node]]:
    """r relays; c is attached to r; a reaches c only through r. a and c punch."""
    r = await _node(tmp_path / "r", relay="contacts")
    c = await _node(tmp_path / "c", behind_nat=True, holepunch=True)
    a = await _node(tmp_path / "a", holepunch=True)
    yield a, c, r
    for n in (a, c, r):
        await n.close()


async def _setup(a: Node, c: Node, r: Node) -> None:
    await c.add_contact(r.create_invite(), name="r")
    await a.add_contact(r.create_invite(), name="r")
    await a.add_contact(c.create_invite(), name="c")
    for _ in range(100):  # c attaches to r (and so learns its observed address)
        if c.info()["observed"]:
            break
        await asyncio.sleep(0.05)
    relayed = tuple(h for h in c.hints if h.startswith("relay:"))
    assert relayed, "c did not attach to r"
    rec = a.store.contact(c.ident.public_key)
    assert rec is not None
    a.store.put_contact(replace(rec, hints=relayed))  # a knows only the relayed address


async def test_file_moves_to_a_punched_connection(
    trio: tuple[Node, Node, Node], tmp_path: Path
) -> None:
    a, c, r = trio
    await _setup(a, c, r)
    src = tmp_path / "photo.bin"
    src.write_bytes(bytes(range(256)) * 400)
    out = await a.send_file("c", src)
    assert out["size"] == src.stat().st_size
    assert c.ident.short in a.info()["punched"]
    assert a.ident.short in c.info()["punched"]
    got = (tmp_path / "c" / "dl" / "photo.bin").read_bytes()
    assert got == src.read_bytes()


async def test_punch_when_the_other_side_is_early(
    trio: tuple[Node, Node, Node], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """c connects the moment it hears SYNC. a, which still waits, must not take that for an
    ordinary connection: nobody would speak on it, and it holds the addresses."""
    a, c, r = trio
    await _setup(a, c, r)
    connect = a._punch_connect

    async def late(*args: Any) -> Any:
        await asyncio.sleep(0.5)
        return await connect(*args)

    monkeypatch.setattr(a, "_punch_connect", late)
    src = tmp_path / "photo.bin"
    src.write_bytes(b"x" * 1000)
    await a.send_file("c", src)
    assert c.ident.short in a.info()["punched"]
    assert a.ident.short in c.info()["punched"]


async def test_relay_still_works_without_punching(
    trio: tuple[Node, Node, Node], tmp_path: Path
) -> None:
    a, c, r = trio
    await _setup(a, c, r)
    a.cfg.holepunch = False
    src = tmp_path / "small.bin"
    src.write_bytes(b"x" * 1000)
    await a.send_file("c", src)
    assert a.info()["punched"] == []
    assert (await a.send_chat("c", "chat stays on the relay")).state == "delivered"


async def test_a_refused_attach_leaves_the_ports_free(tmp_path: Path) -> None:
    """c tries every contact as a relay, from its listen port. a, no relay, refuses. That
    connection must not leave the pair of listen ports in TIME_WAIT: a punch between the two needs
    exactly that pair, and macOS refuses it for half a minute (CI run 46953450105)."""
    a = await _node(tmp_path / "a")
    c = await _node(tmp_path / "c", behind_nat=True)
    try:
        await a.add_contact(c.create_invite(), name="c")
        for _ in range(100):  # c's attach to a was tried, and refused
            if c._attach is not None and c._attach._retry_at:
                break
            await asyncio.sleep(0.05)
        assert c._attach is not None
        assert c._attach._retry_at, "c never tried a"
        conn = await punch.dial_from(f"127.0.0.1:{c._port}", a._port, 2.0)
        await conn.close()
    finally:
        await a.close()
        await c.close()
