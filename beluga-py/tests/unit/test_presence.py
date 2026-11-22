from __future__ import annotations

from pathlib import Path

from beluga.node import Config, Node
from beluga.node.presence import Presence


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


def test_window_and_events() -> None:
    now = [0.0]
    events: list[tuple[bytes, bool]] = []
    p = Presence(lambda pub, on: events.append((pub, on)), window=120, clock=lambda: now[0])
    a = b"a" * 32
    assert not p.online(a)
    p.seen(a)
    p.seen(a)  # still online: one event only
    assert p.online(a)
    assert events == [(a, True)]
    now[0] = 119
    p.sweep()
    assert p.online(a)
    assert len(events) == 1
    now[0] = 121
    p.sweep()
    assert not p.online(a)
    assert events[-1] == (a, False)
    p.seen(a)
    assert events[-1] == (a, True)
    p.forget(a)
    assert not p.online(a)


async def test_contact_online_after_chat(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await b.add_contact(a.create_invite(), name="alice")
        async with a.subscribe() as events:
            await b.send_chat("alice", "hello")
            assert b.view(b.store.find("alice"))["online"] is True
            bob = a.store.contact(b.ident.public_key)
            assert bob is not None
            assert a.view(bob)["online"] is True
            seen = []
            while not events.empty():
                seen.append(events.get_nowait())
            assert any(e["type"] == "contact.presence" and e["online"] is True for e in seen), seen
    finally:
        await a.close()
        await b.close()
