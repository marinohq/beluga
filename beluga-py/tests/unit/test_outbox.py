"""Pending messages (design rule 4): they wait while a contact is away and go when it shows up."""

from __future__ import annotations

import asyncio
import time
from pathlib import Path
from typing import Any

import pytest

from beluga.node import Config, Node
from beluga.node.outbox import FIRST_BACKOFF


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


async def test_pending_delivered_when_contact_shows_up(tmp_path: Path) -> None:
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        await bob.close()
        for text in ("first", "second"):
            m = await alice.send_chat(bob.ident.short, text)
            assert m.state == "pending"
        bob = await _node(tmp_path / "b")  # a new port: only his HINTS can tell her
        async with alice.subscribe() as q:
            assert (await bob.send_chat("alice", "I'm back")).state == "delivered"
            delivered = 0
            while delivered < 2:
                ev = await asyncio.wait_for(q.get(), 10)
                delivered += ev["type"] == "chat.state" and ev["message"]["state"] == "delivered"
        got = [m.text for m in bob.history("alice") if not m.outgoing]
        assert got == ["first", "second"]
        mine = [m for m in alice.history(bob.ident.short) if m.outgoing]
        assert [m.state for m in mine] == ["delivered", "delivered"]
    finally:
        await alice.close()
        await bob.close()


async def test_showing_up_during_a_failing_attempt_is_not_lost(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The contact shows up, with a new address, just as an attempt at the old one fails."""
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        pub, real, tries = bob.ident.public_key, alice._deliver, 0

        async def deliver(*args: Any) -> None:
            nonlocal tries
            tries += 1
            if tries == 1:
                alice._outbox.showed_up(pub)
                raise ConnectionRefusedError
            await real(*args)

        monkeypatch.setattr(alice, "_deliver", deliver)
        async with alice.subscribe() as q:
            assert (await alice.send_chat(bob.ident.short, "hello")).state == "pending"
            async with asyncio.timeout(5):  # not the 30 s of a contact that is away
                while (ev := await q.get())["type"] != "chat.state":
                    pass
        assert ev["message"]["state"] == "delivered"
    finally:
        await alice.close()
        await bob.close()


async def test_new_message_queues_behind_pending(tmp_path: Path) -> None:
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        await bob.close()
        assert (await alice.send_chat(bob.ident.short, "one")).state == "pending"
        assert (await alice.send_chat(bob.ident.short, "two")).state == "pending"
        assert [m.text for m in alice.history(bob.ident.short)] == ["one", "two"]
    finally:
        await alice.close()


async def test_unexpected_send_error_still_retries(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """B4: a delivery that breaks in a way the node didn't foresee leaves the message pending
    and the contact on the outbox's schedule, so it is sent again later."""
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        pub = bob.ident.public_key

        async def broken(*_: object) -> None:
            raise RuntimeError("unexpected")

        monkeypatch.setattr(alice, "_deliver", broken)
        m = await alice.send_chat(bob.ident.short, "hello")
        assert m.state == "pending"
        assert alice._outbox.is_waiting(pub)
        await alice._flush(pub)  # the retry breaks the same way: still scheduled
        assert alice._outbox.is_waiting(pub)
        monkeypatch.undo()
        await alice._flush(pub)
        assert [x.state for x in alice.history(bob.ident.short)] == ["delivered"]
    finally:
        await alice.close()
        await bob.close()


async def test_sends_during_a_cut_keep_the_schedule(tmp_path: Path) -> None:
    """Messages written while a contact can't be reached don't push the next retry out: only
    scheduled retries back off (E15, testbed/partition.sh)."""
    alice, bob = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await bob.add_contact(alice.create_invite(), name="alice")
        await bob.close()
        pub = bob.ident.public_key
        for i in range(6):
            m = await alice.send_chat(bob.ident.short, f"during the cut {i}")
            assert m.state == "pending"
        ob = alice._outbox
        assert ob._backoff[pub] == FIRST_BACKOFF
        assert ob._waiting[pub] - time.monotonic() <= FIRST_BACKOFF
        ob.retry_all()  # this node's addresses changed: everyone waiting is due now
        assert ob._waiting[pub] == 0.0
    finally:
        await alice.close()
