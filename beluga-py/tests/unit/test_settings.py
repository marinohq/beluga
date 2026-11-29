"""Local settings in the API: nearby mode on/off at runtime, and local contact names."""

from __future__ import annotations

import asyncio
from collections.abc import Awaitable, Callable
from pathlib import Path

import pytest

from beluga.api import ApiError, Client, serve
from beluga.node import Config, Node, NodeError
from beluga.transport import bluetooth


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


@pytest.fixture
def fake_radio(monkeypatch: pytest.MonkeyPatch) -> None:
    """A loopback TCP listener stands in for the RFCOMM adapter (radios are tested on laptops)."""

    async def listen(_channel: int, handler: Callable[..., Awaitable[None]]) -> asyncio.Server:
        return await asyncio.start_server(lambda r, w: None, "127.0.0.1", 0)

    monkeypatch.setattr(bluetooth, "available", lambda: True)
    monkeypatch.setattr(bluetooth, "local_address", lambda dev_id=0: "AA:BB:CC:DD:EE:FF")
    monkeypatch.setattr(bluetooth, "listen", listen)


@pytest.mark.usefixtures("fake_radio")
async def test_nearby_toggle_remembered(tmp_path: Path) -> None:
    n = await _node(tmp_path)
    try:
        assert n.nearby() == {"on": False, "available": True}
        assert (await n.set_nearby(True))["on"] is True
        assert any(h.startswith("bt:") for h in n.hints)
        await n.set_nearby(True)  # idempotent
    finally:
        await n.close()
    n = await _node(tmp_path)
    try:
        assert n.nearby()["on"] is True
        assert (await n.set_nearby(False))["on"] is False
        assert not any(h.startswith("bt:") for h in n.hints)
    finally:
        await n.close()


async def test_nearby_unavailable(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(bluetooth, "available", lambda: False)
    n = await _node(tmp_path)
    try:
        assert n.nearby() == {"on": False, "available": False}
        with pytest.raises(NodeError, match="not available"):
            await n.set_nearby(True)
        await n.set_nearby(False)
    finally:
        await n.close()


async def test_rename_over_api(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(bluetooth, "available", lambda: False)
    a, b, c = [await _node(tmp_path / x) for x in "abc"]
    sock = b.cfg.data_dir / "api.sock"
    srv = await serve(b, sock)
    cl = await Client.connect(sock)
    try:
        await b.add_contact(a.create_invite(), name="alice")
        await b.add_contact(c.create_invite(), name="carol")
        got = await cl.call("contact.rename", {"contact": "alice", "name": "  Grandma "})
        assert got["name"] == "Grandma"
        assert (await cl.call("contact.safety", {"contact": "Grandma"}))["name"] == "Grandma"
        with pytest.raises(ApiError) as e:
            await cl.call("contact.rename", {"contact": "carol", "name": "Grandma"})
        assert e.value.code == 1
        with pytest.raises(ApiError) as e:
            await cl.call("contact.rename", {"contact": "carol"})
        assert e.value.code == -32602
        assert (await cl.call("nearby.get")) == {"on": False, "available": False}
        with pytest.raises(ApiError) as e:
            await cl.call("nearby.set", {"on": True})
        assert e.value.code == 1
        with pytest.raises(ApiError) as e:
            await cl.call("nearby.set", {})
        assert e.value.code == -32602
    finally:
        await cl.close()
        srv.close()
        for n in (a, b, c):
            await n.close()


@pytest.mark.parametrize(("passphrase", "want"), [(None, "none"), (b"long sentence", "passphrase")])
async def test_protection_over_api(tmp_path: Path, passphrase: bytes | None, want: str) -> None:
    n = Node(Config(tmp_path, "127.0.0.1:0", passphrase=passphrase))
    await n.start()
    srv = await serve(n, tmp_path / "api.sock")
    cl = await Client.connect(tmp_path / "api.sock")
    try:
        info = await cl.call("node.info")
        assert info["protection"] == want
        assert info["keyring_available"] is False
        assert info["backup_made"] is False
        with pytest.raises(ApiError) as e:
            await cl.call("identity.protect")
        assert e.value.code == -32601
    finally:
        await cl.close()
        srv.close()
        await n.close()
