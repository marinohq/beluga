"""Profiles between contacts (app-protocol §5.5): PROFILE after the invite, and picture checks."""

from __future__ import annotations

import asyncio
import struct
import zlib
from collections.abc import Callable
from pathlib import Path
from typing import Any

import blake3
import pytest

from beluga import profile
from beluga.node import Config, Node, NodeError
from beluga.store import Contact, Store
from beluga.wire import Envelope
from beluga.wire.bodies import Profile


def _png(w: int, h: int) -> bytes:
    def chunk(kind: bytes, data: bytes) -> bytes:
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body))

    raw = b"".join(b"\x00" + b"\xff" * (3 * w) for _ in range(h))
    ihdr = struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)
    return (
        b"\x89PNG\r\n\x1a\n"
        + chunk(b"IHDR", ihdr)
        + chunk(b"IDAT", zlib.compress(raw))
        + chunk(b"IEND", b"")
    )


def _jpeg_header(w: int, h: int) -> bytes:
    app0 = b"\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"
    sof = b"\xff\xc0\x00\x11\x08" + struct.pack(">HH", h, w) + b"\x03" + b"\x01\x22\x00" * 3
    return b"\xff\xd8" + app0 + sof + b"\xff\xd9"


@pytest.mark.parametrize(
    ("data", "ok"),
    [
        (_png(1, 1), True),
        (_png(512, 2), True),
        (_png(513, 2), False),
        (_jpeg_header(256, 256), True),
        (_jpeg_header(600, 10), False),
        (b"RIFF\0\0\0\0WEBPVP8X\x0a\0\0\0\0\0\0\0\xff\0\0\xff\0\0", True),
        (b"RIFF\0\0\0\0WEBPVP8X\x0a\0\0\0\0\0\0\0\xff\x03\0\0\x01\0", False),
        (b"RIFF\0\0\0\0WEBPVP8X", False),
        (b"<svg/>", False),
        (b"", False),
        (_png(1, 1) + bytes(65536), False),
    ],
)
def test_check(data: bytes, ok: bool) -> None:
    if ok:
        profile.check(data)
    else:
        with pytest.raises(profile.PictureError):
            profile.check(data)


class _Pipe:
    """One end of an in-memory message stream: what `profile` needs of a SecureStream."""

    def __init__(self, inbox: asyncio.Queue[Envelope | None], out: asyncio.Queue[Envelope | None]):
        self._in, self._out = inbox, out

    async def send_message(self, env: Envelope) -> None:
        await self._out.put(env)

    async def recv_message(self) -> Envelope:
        env = await self._in.get()
        if env is None:
            raise asyncio.IncompleteReadError(b"", 2)
        return env

    async def close(self) -> None:
        await self._out.put(None)


def _pipes() -> tuple[_Pipe, _Pipe]:
    x: asyncio.Queue[Envelope | None] = asyncio.Queue()
    y: asyncio.Queue[Envelope | None] = asyncio.Queue()
    return _Pipe(x, y), _Pipe(y, x)


@pytest.mark.parametrize(
    ("serve", "need", "fails"),
    [("same", True, False), ("same", False, False), ("other", True, True)],
)
async def test_send_receive_picture(serve: str, need: bool, fails: bool) -> None:
    pic = _png(8, 8)
    served = pic if serve == "same" else _png(9, 9)
    p = Profile(3, "Sam", "", blake3.blake3(pic).digest())
    a, b = _pipes()

    async def sender() -> None:
        await profile.send(a, p, lambda: served)  # type: ignore[arg-type]

    task = asyncio.create_task(sender())
    try:
        if fails:
            with pytest.raises(profile.PictureError):
                await profile.receive(b, lambda _: need)  # type: ignore[arg-type]
            return
        got, data = await profile.receive(b, lambda _: need)  # type: ignore[arg-type]
        assert got.name == "Sam"
        assert data == (pic if need else None)
    finally:
        await b.close()
        await task


async def _node(path: Path) -> Node:
    n = Node(Config(path, "127.0.0.1:0", downloads=path / "dl"))
    await n.start()
    return n


async def _until(events: asyncio.Queue[dict[str, Any]], cond: Callable[[], bool]) -> None:
    """Wait on a node's events until `cond` holds."""
    async with asyncio.timeout(5):
        while not cond():
            await events.get()


async def test_profile_reaches_contacts(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")

    def ca() -> Contact:
        c = b.store.contact(a.ident.public_key)
        assert c is not None
        return c

    try:
        a.set_name("Alice")
        async with b.subscribe() as events:
            await b.add_contact(a.create_invite())
            await b.send_chat(a.ident.short, "hi")  # a now sees b connect and sends its profile
            assert a.set_portrait("wave-3") == {"portrait": "wave-3", "picture": ""}
            a.set_name("Alicia")
            await _until(events, lambda: (ca().portrait, ca().name) == ("wave-3", "Alicia"))
            assert b.view(ca())["portrait"] == "wave-3"
            # A name the user gave stays; the portrait still follows the contact.
            b.rename(a.ident.short, "Mum")
            a.set_name("Al")
            a.set_portrait("")
            await _until(events, lambda: ca().portrait == "")
            assert ca().name == "Mum"
            with pytest.raises(NodeError):
                a.set_portrait("../../etc")
            with pytest.raises(NodeError):
                a.picture("00" * 32)
            assert a.info()["portrait"] == ""
    finally:
        await a.close()
        await b.close()


def test_store_profile_rules(tmp_path: Path) -> None:
    s = Store(tmp_path)
    pub = bytes(range(32))
    s.put_contact(Contact(pub, "Sam", name_suggested=True))
    pic = _png(4, 4)
    h = blake3.blake3(pic).digest()
    c, changed = s.set_contact_profile(pub, 2, "Samuel", "", h, pic)
    assert changed
    assert (c.name, c.picture) == ("Samuel", h.hex())
    assert s.picture(h.hex()) == pic
    _, changed = s.set_contact_profile(pub, 2, "Older", "wave-1", b"", None)
    assert not changed  # not newer
    c, _ = s.set_contact_profile(pub, 3, "Samuel", "wave-1", b"", None)
    assert c.portrait == "wave-1"
    assert s.picture(h.hex()) is None  # an unused picture is deleted
    assert s.picture("../profile.json") is None
    s2 = Store(tmp_path)  # survives a restart
    c2 = s2.contact(pub)
    assert c2 is not None
    assert (c2.portrait, c2.profile_version) == ("wave-1", 3)
