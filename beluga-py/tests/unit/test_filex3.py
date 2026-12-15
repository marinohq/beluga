"""File exchange 0.3.0 (app-protocol §5.7): the offer says what the file is, older nodes still get
files, and a sender waits for FILE_DONE once the last chunk went, wherever the receiver started."""

from __future__ import annotations

import asyncio
import os
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any, cast

import blake3
import pytest

from beluga import filex
from beluga.node import Config, Node
from beluga.session import PROTO_FILEX, PROTO_FILEX3, SecureStream
from beluga.wire import Envelope
from beluga.wire.bodies import (
    KIND_VOICE,
    Chunk,
    ChunkReq,
    FileAccept,
    FileDone,
    FileOffer,
    FileOffer3,
)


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


async def _received(a: Node, b: Node, src: Path, **kw: Any) -> dict[str, Any]:
    async with a.subscribe() as q:
        await b.send_file("alice", src, **kw)
        while (ev := await asyncio.wait_for(q.get(), 5))["type"] != "chat.message":
            pass
    return cast(dict[str, Any], ev["message"]["file"])


async def test_voice_message(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    src = tmp_path / "note.ogg"
    src.write_bytes(os.urandom(5000))
    got = await _received(a, b, src, kind="voice", duration_ms=4200)
    assert (got["kind"], got["duration_ms"]) == ("voice", 4200)
    [sent] = b.history("alice")
    assert sent.public()["file"]["kind"] == "voice"


async def test_kind_from_the_name(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    src = tmp_path / "Beach.JPG"
    src.write_bytes(b"not really a jpeg")
    got = await _received(a, b, src)
    assert got["kind"] == "image"
    assert "duration_ms" not in got


async def test_bad_kind_is_refused(pair: tuple[Node, Node], tmp_path: Path) -> None:
    _, b = pair
    src = tmp_path / "x.bin"
    src.write_bytes(b"x")
    with pytest.raises(Exception, match="kind"):
        await b.send_file("alice", src, kind="song")
    with pytest.raises(Exception, match="duration_ms"):
        await b.send_file("alice", src, duration_ms=86_400_001)


async def test_older_node_gets_the_file(pair: tuple[Node, Node], tmp_path: Path) -> None:
    a, b = pair
    plain = a._authorize
    a._authorize = lambda proto, peer: proto != PROTO_FILEX3 and plain(proto, peer)  # type: ignore[method-assign]
    src = tmp_path / "note.ogg"
    src.write_bytes(os.urandom(70_000))
    got = await _received(a, b, src, kind="voice", duration_ms=1000)
    assert got["kind"] == "file"  # a 0.2.0 offer can't say voice
    assert Path(got["path"]).read_bytes() == src.read_bytes()  # noqa: ASYNC240
    assert b._filex_proto[a.ident.public_key] == PROTO_FILEX


class _Fake:
    """The receiver's side of a stream, played by the test."""

    def __init__(self) -> None:
        self.to_sender: asyncio.Queue[Envelope] = asyncio.Queue()
        self.from_sender: asyncio.Queue[Envelope] = asyncio.Queue()

    async def send_message(self, env: Envelope) -> None:
        await self.from_sender.put(env)

    async def recv_message(self) -> Envelope:
        return await self.to_sender.get()


async def test_sender_waits_for_done_after_a_resumed_end(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """A Go receiver that kept part of the file asks only for the rest: the sender must then wait
    the long time for FILE_DONE, not give up after the short one."""
    monkeypatch.setattr(filex.filex, "STEP_TIMEOUT", 0.2)
    data = os.urandom(3 * 1000 + 10)
    src = tmp_path / "f.bin"
    src.write_bytes(data)
    fake = _Fake()
    media = filex.Media(KIND_VOICE, "audio/ogg", 500)
    send = asyncio.create_task(
        filex.send_file(cast(SecureStream, fake), src, chunk_size=1000, media=media)
    )
    offer = FileOffer3.from_body((await fake.from_sender.get()).body)
    assert (offer.kind, offer.mime, offer.duration_ms) == (KIND_VOICE, "audio/ogg", 500)
    await fake.to_sender.put(FileAccept(offer.file_id, True).envelope())
    for i in (2, 3):  # chunks 0 and 1 were kept
        await fake.to_sender.put(ChunkReq(offer.file_id, i).envelope())
        assert Chunk.from_body((await fake.from_sender.get()).body).index == i
    await asyncio.sleep(0.5)  # the receiver hashes and saves: longer than a step
    assert not send.done()
    assert offer.blake3 == blake3.blake3(data).digest()
    await fake.to_sender.put(FileDone(offer.file_id, True).envelope())
    assert await asyncio.wait_for(send, 1) == offer


def test_offer_is_read_by_version() -> None:
    o2 = FileOffer(b"\x01" * 16, "a.txt", 1, 61440, b"\x02" * 32)
    o3 = FileOffer3(b"\x01" * 16, "a.txt", 1, 61440, b"\x02" * 32)
    assert type(filex.read_offer(o2.envelope(), False)) is FileOffer
    assert type(filex.read_offer(o3.envelope(), True)) is FileOffer3
    with pytest.raises(Exception, match="expected"):
        filex.read_offer(o2.envelope(), True)
    with pytest.raises(Exception, match="expected"):
        filex.read_offer(o3.envelope(), False)
