"""Contact relay (spec/py-transport.md, "Contact relay"): attach, splice, contacts-only."""

from __future__ import annotations

import asyncio
import os
from collections.abc import AsyncIterator, Callable
from dataclasses import replace
from pathlib import Path

import pytest

from beluga.nat.relay import RelayHint
from beluga.node import Config, Node


@pytest.fixture
async def nodes(tmp_path: Path) -> AsyncIterator[Callable[..., object]]:
    made: list[Node] = []

    async def make(name: str, **kw: object) -> Node:
        n = Node(Config(tmp_path / name, "127.0.0.1:0", downloads=tmp_path / f"{name}-dl", **kw))  # type: ignore[arg-type]
        await n.start()
        made.append(n)
        return n

    yield make
    for n in made:
        await n.close()


async def _befriend(a: Node, b: Node) -> None:
    """b redeems a's invite, so each is the other's contact."""
    await b.add_contact(a.create_invite())


async def _attached(c: Node, r: Node) -> str:
    """Wait until c holds an attach stream to r; return c's relay hint through r."""
    for _ in range(100):
        for h in c.hints:
            if h.startswith("relay:") and RelayHint.parse(h).relay_pub == r.ident.public_key:
                return h
        await asyncio.sleep(0.05)
    raise AssertionError("c never attached to its relay contact")


def _only_through(a: Node, c: Node, hint: str) -> None:
    rec = a.store.contact(c.ident.public_key)
    assert rec is not None
    a.store.put_contact(replace(rec, hints=(hint,)))


async def test_relay_carries_chat_and_file(nodes, tmp_path: Path) -> None:  # type: ignore[no-untyped-def]
    r = await nodes("r", relay="contacts")
    a = await nodes("a")
    c = await nodes("c", behind_nat=True)
    await _befriend(r, a)
    await _befriend(r, c)
    await _befriend(c, a)
    hint = await _attached(c, r)
    assert c.info()["observed"]  # the relay told c the address it sees
    _only_through(a, c, hint)
    assert (await a.send_chat(c.ident.short, "through the relay")).state == "delivered"
    assert c.history(a.ident.short)[-1].text == "through the relay"
    blob = tmp_path / "blob.bin"
    blob.write_bytes(os.urandom(300_000))
    out = await a.send_file(c.ident.short, blob)
    assert out["size"] == 300_000


async def test_relay_refuses_non_contacts(nodes) -> None:  # type: ignore[no-untyped-def]
    r = await nodes("r", relay="contacts")
    c = await nodes("c", behind_nat=True)
    s = await nodes("s")
    await _befriend(r, c)
    await _befriend(c, s)  # s knows c, but r does not know s
    hint = await _attached(c, r)
    _only_through(s, c, hint)
    # The relay refuses the circuit, so the message stays pending on s's side.
    assert (await s.send_chat(c.ident.short, "let me through")).state == "pending"


async def test_no_attach_without_relay_service(nodes) -> None:  # type: ignore[no-untyped-def]
    r = await nodes("r")  # not relaying
    c = await nodes("c", behind_nat=True)
    await _befriend(r, c)
    await asyncio.sleep(0.5)
    assert not any(h.startswith("relay:") for h in c.hints)


def test_relay_hint_round_trip() -> None:
    h = RelayHint(bytes(range(32)), "10.0.0.1:7400")
    assert RelayHint.parse(str(h)) == h
    for bad in ("relay:zz@1.2.3.4:1", "relay:" + "00" * 32, "host:1"):
        with pytest.raises(ValueError, match=r"hint|non-hexadecimal"):
            RelayHint.parse(bad)


async def test_silent_hint_does_not_stall_dialing(nodes) -> None:  # type: ignore[no-untyped-def]
    """A hint that accepts but never answers costs about 0.5 s, not a timeout."""
    a = await nodes("a")
    c = await nodes("c")
    await _befriend(c, a)

    async def silent(_r: asyncio.StreamReader, w: asyncio.StreamWriter) -> None:
        await asyncio.sleep(30)
        w.close()

    hole = await asyncio.start_server(silent, "127.0.0.1", 0)
    port = hole.sockets[0].getsockname()[1]
    rec = a.store.contact(c.ident.public_key)
    assert rec is not None
    a.store.put_contact(replace(rec, hints=(f"127.0.0.1:{port}", *rec.hints)))
    loop = asyncio.get_running_loop()
    t0 = loop.time()
    assert (await a.send_chat(c.ident.short, "past the silent address")).state == "delivered"
    assert loop.time() - t0 < 3
    hole.close()
    hole.close_clients()


async def test_working_hint_is_remembered(nodes) -> None:  # type: ignore[no-untyped-def]
    """After one success, the hint that worked is dialled first: no stagger on later messages."""
    a = await nodes("a")
    c = await nodes("c")
    await _befriend(c, a)

    async def silent(_r: asyncio.StreamReader, w: asyncio.StreamWriter) -> None:
        await asyncio.sleep(30)
        w.close()

    hole = await asyncio.start_server(silent, "127.0.0.1", 0)
    port = hole.sockets[0].getsockname()[1]
    rec = a.store.contact(c.ident.public_key)
    assert rec is not None
    a.store.put_contact(replace(rec, hints=(f"127.0.0.1:{port}", *rec.hints)))
    assert (await a.send_chat(c.ident.short, "first")).state == "delivered"
    loop = asyncio.get_running_loop()
    t0 = loop.time()
    for _ in range(5):
        assert (await a.send_chat(c.ident.short, "again")).state == "delivered"
    assert (loop.time() - t0) / 5 < 0.25
    hole.close()
    hole.close_clients()
