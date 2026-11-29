"""QA L1: a received file whose sender may not know that it arrived makes no second copy."""

from __future__ import annotations

import asyncio
import json
import os
import socket
import struct
import time
from collections.abc import AsyncIterator, Callable
from pathlib import Path
from typing import Any, cast

import blake3
import pytest

from beluga import filex
from beluga.node import Config, Node
from beluga.session import PROTO_FILEX, SecureStream
from beluga.store import Contact, Store
from beluga.store.store import MAX_UNHEARD, UNHEARD_FOR
from beluga.wire.bodies import FileOffer

Make = Callable[[str], Any]


@pytest.fixture
async def make(tmp_path: Path) -> AsyncIterator[Make]:
    nodes: list[Node] = []

    async def node(name: str) -> Node:
        n = Node(Config(tmp_path / name, "127.0.0.1:0", downloads=tmp_path / name / "dl"))
        await n.start()
        nodes.append(n)
        return n

    yield node
    for n in nodes:
        await n.close()


async def _befriend(a: Node, b: Node) -> None:
    await b.add_contact(a.create_invite(), name="alice")


async def _send_only(b: Node, a: Node, path: Path) -> SecureStream:
    """What a sender has done that breaks off before it recorded the delivery."""
    stream = await b._open(tuple(a.hints), PROTO_FILEX, a.ident.public_key, known=True)
    await filex.send_file(stream, path)
    return stream


async def _reset(stream: SecureStream) -> None:
    writer = cast(Any, stream)._conn._writer
    sock = writer.get_extra_info("socket")
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
    writer.transport.abort()
    await asyncio.sleep(0.05)


def _have(a: Node, b: Node, items: int, files: int) -> None:
    assert len(a.history(b.ident.short)) == items
    assert len(list(a._downloads().iterdir())) == files


async def _sends(b: Node, path: Path) -> None:
    assert (await b.send_file("alice", path))["state"] == "delivered"


async def _ended(a: Node) -> None:
    """`a` knows how every transfer ended."""
    for ev in list(a._goodbyes.values()):
        await ev.wait()


async def _restart(make: Make, a: Node, b: Node) -> Node:
    """`a` again from what is on disk now, as after a kill: nothing else is written."""
    received = a.cfg.data_dir / "received.json"
    disk = received.read_bytes() if received.exists() else b"[]"
    await a.close()
    received.write_bytes(disk)
    again: Node = await make("a")
    b.store.set_hints(again.ident.public_key, tuple(again.hints))
    return again


@pytest.fixture
def src(tmp_path: Path) -> Path:
    p = tmp_path / "notes.txt"
    p.write_bytes(b"x")
    return p


async def test_no_second_copy(make: Make, src: Path) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    for _ in range(2):
        await _reset(await _send_only(b, a, src))
        _have(a, b, 1, 1)
    await _sends(b, src)
    _have(a, b, 1, 1)
    for n in range(2, 8):  # that was the end of it: from now on each one is new
        await _sends(b, src)
        _have(a, b, n, n)


async def test_no_second_copy_after_a_restart(make: Make, src: Path) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    stream = await _send_only(b, a, src)  # FILE_DONE is out, and the sender hasn't said goodbye
    a = await _restart(make, a, b)
    await _reset(stream)
    await _sends(b, src)
    _have(a, b, 0, 1)  # history is in memory; the file is there once
    await _ended(a)
    a = await _restart(make, a, b)
    await _sends(b, src)
    _have(a, b, 1, 2)


async def test_killed_right_after_the_file_has_its_name(
    make: Make, src: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """What is on disk at that moment is enough: the record is there before the name."""
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    received = a.cfg.data_dir / "received.json"
    disk: list[bytes] = []
    real = os.replace

    def replace(old: Any, new: Any) -> None:
        real(old, new)
        if Path(new).parent == a._downloads():
            disk.append(received.read_bytes() if received.exists() else b"[]")

    monkeypatch.setattr(os, "replace", replace)
    stream = await _send_only(b, a, src)
    monkeypatch.undo()
    await _reset(stream)
    await a.close()
    received.write_bytes(disk[0])
    a = await make("a")
    b.store.set_hints(a.ident.public_key, tuple(a.hints))
    await _sends(b, src)
    _have(a, b, 0, 1)


async def test_unsaved_file_is_not_remembered(
    make: Make, src: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    real = os.replace

    def replace(old: Any, new: Any) -> None:
        if Path(new).parent == a._downloads():
            raise OSError("disk")
        real(old, new)

    monkeypatch.setattr(os, "replace", replace)
    assert (await b.send_file("alice", src))["state"] == "waiting"
    monkeypatch.undo()
    _have(a, b, 0, 0)
    assert json.loads((a.cfg.data_dir / "received.json").read_text()) == []
    await _sends(b, src)
    _have(a, b, 1, 1)


async def test_sender_gone_while_the_file_is_saved(
    make: Make, src: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """The system ends a killed sender's connection in good order. Before FILE_DONE is out that says
    nothing, also if saving kept this node from noticing it."""
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    stream = await b._open(tuple(a.hints), PROTO_FILEX, a.ident.public_key, known=True)
    sock = cast(Any, stream)._conn._writer.get_extra_info("socket")
    real = a._record

    def record(m: Any) -> None:
        sock.shutdown(socket.SHUT_WR)
        real(m)

    monkeypatch.setattr(a, "_record", record)
    await filex.send_file(stream, src)
    monkeypatch.undo()
    await _ended(a)
    await stream.close()
    await _sends(b, src)
    _have(a, b, 1, 1)


async def test_clean_end_leaves_nothing(make: Make, src: Path) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    await _sends(b, src)
    await _ended(a)
    assert json.loads((a.cfg.data_dir / "received.json").read_text()) == []
    a = await _restart(make, a, b)
    await _sends(b, src)
    _have(a, b, 1, 2)


async def test_waits_for_the_end_of_the_one_before(make: Make, src: Path) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    stream = await _send_only(b, a, src)
    closing = asyncio.get_running_loop().call_later(
        0.2, lambda: asyncio.ensure_future(stream.close())
    )
    await _sends(b, src)
    closing.cancel()
    _have(a, b, 2, 2)


def _change(here: Path, how: str) -> None:
    if how == "delete":
        here.unlink()
    elif how == "change":
        here.write_bytes(b"y")
    elif how == "link":
        here.rename(here.with_name("moved"))
        here.symlink_to(here.with_name("moved"))


def _write(path: Path, text: str) -> Path:
    path.parent.mkdir()
    path.write_text(text)
    return path


@pytest.mark.parametrize(
    ("change", "name", "text", "files"),
    [
        ("delete", "notes.txt", "x", 1),
        ("change", "notes.txt", "x", 2),
        ("link", "notes.txt", "x", 3),
        ("", "notes.txt", "y", 2),
        ("", "notes.txt", "xx", 2),
        ("", "other.txt", "x", 2),
    ],
)
async def test_another_file(
    make: Make, src: Path, tmp_path: Path, change: str, name: str, text: str, files: int
) -> None:
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    await _reset(await _send_only(b, a, src))
    [item] = a.history(b.ident.short)
    assert item.file is not None
    _change(Path(item.file["path"]), change)
    again = _write(tmp_path / "next" / name, text)
    await _sends(b, again)
    _have(a, b, 2, files)


async def test_is_per_contact(make: Make, src: Path) -> None:
    a, b, c = await make("a"), await make("b"), await make("c")
    await _befriend(a, b)
    await _befriend(a, c)
    await _reset(await _send_only(b, a, src))
    await _sends(c, src)
    _have(a, c, 1, 2)
    a.remove_contact(b.ident.short)
    assert b"notes.txt" not in (a.cfg.data_dir / "received.json").read_bytes()
    await _befriend(a, b)
    await _sends(b, src)
    _have(a, b, 1, 3)


class _FakeStream:
    def __init__(self, end: asyncio.Future[bytes]) -> None:
        self.end = end

    async def read_some(self, n: int, /) -> bytes:
        return await self.end


@pytest.mark.parametrize("how", ["closed", "broken", "more", "silent", "early", "not sent"])
async def test_goodbye(how: str) -> None:
    end: asyncio.Future[bytes] = asyncio.get_running_loop().create_future()
    g = filex.Goodbye(cast(SecureStream, _FakeStream(end)))
    if how == "early":
        end.set_result(b"")
    await asyncio.sleep(0.01)
    await g.mark()
    if how == "not sent":
        g.unheard()
    if how in ("closed", "not sent"):
        end.set_result(b"")
    elif how == "broken":
        end.set_exception(ConnectionResetError())
    elif how == "more":
        end.set_result(b"1")
    assert await g.heard(0.05) is (how == "closed")
    g.cancel()


def _offer(i: int, name: str = "f", size: int = 0) -> FileOffer:
    return FileOffer(b"0" * 16, name, size, 61440, i.to_bytes(32))


def test_store(tmp_path: Path) -> None:
    ana, bob = os.urandom(32), os.urandom(32)
    s = Store(tmp_path)  # a folder from before: no received.json
    with pytest.raises(ConnectionError):
        s.add_received(ana, _offer(0), tmp_path / "f")
    s.put_contact(Contact(ana, "ana"))
    s.put_contact(Contact(bob, "bob"))
    now = int(time.time())
    for i in range(MAX_UNHEARD + 10):
        s.add_received(ana, _offer(i), tmp_path / "f", now)
    old = s.add_received(bob, _offer(1), tmp_path / "f", now - UNHEARD_FOR - 10)
    assert s.unheard(bob, _offer(1), now) is None
    assert old.at < now
    assert (tmp_path / "received.json").stat().st_mode & 0o077 == 0
    s = Store(tmp_path)
    assert len(s._received) == MAX_UNHEARD  # bob's is too old
    assert s.unheard(ana, _offer(9), now) is None
    last = MAX_UNHEARD + 9
    f = s.unheard(ana, _offer(last), now)
    assert f is not None
    assert f.path == tmp_path / "f"
    for other in (_offer(last, "g"), _offer(last, size=1), _offer(last + 1)):
        assert s.unheard(ana, other, now) is None
    assert s.unheard(bob, _offer(last), now) is None
    assert s.unheard(ana, _offer(last), now + UNHEARD_FOR) is f
    assert s.unheard(ana, _offer(last), now + UNHEARD_FOR + 1) is None
    again = s.add_received(ana, _offer(last), tmp_path / "f2", now)  # the same file twice
    s.heard(f)
    assert s.unheard(ana, _offer(last), now) is again
    s.heard(again)
    assert s.unheard(ana, _offer(last), now) is None
    s.remove_contact(ana)
    assert json.loads((tmp_path / "received.json").read_text()) == []
    (tmp_path / "received.json").write_text("not json")
    assert Store(tmp_path)._received == []


def test_matches(tmp_path: Path) -> None:
    f = tmp_path / "f"
    f.write_bytes(b"x")
    o = FileOffer(b"0" * 16, "f", 1, 61440, blake3.blake3(b"x").digest())
    assert filex.matches(f, o)
    f.write_bytes(b"y")
    assert not filex.matches(f, o)
    assert not filex.matches(tmp_path, o)
    assert not filex.matches(tmp_path / "gone", o)
    assert not filex.matches(Path(f"{tmp_path}/bad\x00name"), o)
    assert not filex.matches(Path(f"{tmp_path}/bad\ud800name"), o)


def test_corrupt_received_json_does_not_block_start(tmp_path: Path) -> None:
    """QA §10.3: corrupt, huge, recursive, folder or unreadable received.json can't block start."""
    ana = os.urandom(32)
    base = tmp_path / "base"
    base.mkdir()
    s = Store(base)
    s.put_contact(Contact(ana, "ana"))
    contacts = (base / "contacts.json").read_bytes()

    good = {
        "pub": ana.hex(),
        "file": "00" * 32,
        "path": str(tmp_path / "f"),
        "at": int(time.time()),
    }
    overflow = json.dumps([good, {**good, "at": 0}]).replace('"at": 0', '"at": 1e999').encode()
    cases: dict[str, bytes] = {
        "overflow_float": overflow,
        "deep_nesting": b"[" * 100_000,
        "bad_utf8": b"\xff\xfe",
        "not_a_list": b"123",
    }
    for name, payload in cases.items():
        d = tmp_path / name
        d.mkdir()
        (d / "contacts.json").write_bytes(contacts)
        (d / "received.json").write_bytes(payload)
        loaded = Store(d)
        assert loaded._received == [], name
        assert loaded.is_contact(ana), name

    dir_case = tmp_path / "as_dir"
    dir_case.mkdir()
    (dir_case / "contacts.json").write_bytes(contacts)
    (dir_case / "received.json").mkdir()
    assert Store(dir_case)._received == []

    mode0_case = tmp_path / "mode_000"
    mode0_case.mkdir()
    (mode0_case / "contacts.json").write_bytes(contacts)
    rf = mode0_case / "received.json"
    rf.write_text("[]")
    rf.chmod(0o000)
    try:
        assert Store(mode0_case)._received == []
    finally:
        rf.chmod(0o600)


async def test_resend_replaces_empty_placeholder(
    make: Make, src: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """QA §10.3: a crash between creating the 0-byte placeholder + writing received.json and
    renaming in filex.save leaves an empty regular file; a resend drops it and keeps the name."""
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    received = a.cfg.data_dir / "received.json"
    disk: list[bytes] = []
    real = os.replace

    def replace(old: Any, new: Any) -> None:
        if Path(new).parent == a._downloads():
            assert Path(new).stat().st_size == 0
            disk.append(received.read_bytes())
        real(old, new)

    monkeypatch.setattr(os, "replace", replace)
    stream = await _send_only(b, a, src)
    monkeypatch.undo()
    await _reset(stream)
    await a.close()
    received.write_bytes(disk[0])
    placeholder = a._downloads() / src.name
    placeholder.write_bytes(b"")  # state on disk before os.replace ran
    a = await make("a")
    b.store.set_hints(a.ident.public_key, tuple(a.hints))
    await _sends(b, src)
    assert sorted(p.name for p in a._downloads().iterdir()) == [src.name]
    assert (a._downloads() / src.name).read_bytes() == b"x"


@pytest.mark.parametrize("kind", ["symlink", "dir", "fifo", "nonempty", "outside"])
async def test_resend_never_removes_non_placeholder(
    make: Make, src: Path, tmp_path: Path, kind: str
) -> None:
    """QA §10.3: placeholder cleanup only removes a 0-byte regular file in downloads."""
    a, b = await make("a"), await make("b")
    await _befriend(a, b)
    offer = FileOffer(b"0" * 16, src.name, 1, 61440, blake3.blake3(b"x").digest())
    dl = a._downloads()
    target = dl / src.name
    extra = tmp_path / "keep_empty"
    extra.write_bytes(b"")
    if kind == "symlink":
        target.symlink_to(extra)
        remembered = target
    elif kind == "dir":
        target.mkdir()
        remembered = target
    elif kind == "fifo":
        os.mkfifo(target, 0o600)
        remembered = target
    elif kind == "nonempty":
        target.write_bytes(b"keep")
        remembered = target
    else:
        remembered = extra
    a.store.add_received(b.ident.public_key, offer, remembered)
    await _sends(b, src)
    if kind == "outside":
        assert extra.exists()
        assert sorted(p.name for p in dl.iterdir()) == [src.name]
    else:
        assert target.exists() or target.is_symlink()
        assert extra.exists()
        assert sorted(p.name for p in dl.iterdir()) == ["notes (1).txt", src.name]
        if kind == "nonempty":
            assert target.read_bytes() == b"keep"


def test_drop_placeholder(tmp_path: Path) -> None:
    empty = tmp_path / "empty"
    empty.write_bytes(b"")
    assert filex.drop_placeholder(empty)
    assert not empty.exists()
    assert not filex.drop_placeholder(empty)
    nonempty = tmp_path / "nonempty"
    nonempty.write_bytes(b"x")
    assert not filex.drop_placeholder(nonempty)
    assert nonempty.read_bytes() == b"x"
    d = tmp_path / "dir"
    d.mkdir()
    assert not filex.drop_placeholder(d)
    assert d.is_dir()
    link = tmp_path / "link"
    target = tmp_path / "target"
    target.write_bytes(b"")
    link.symlink_to(target)
    assert not filex.drop_placeholder(link)
    assert link.is_symlink()
    assert target.exists()
    fifo = tmp_path / "fifo"
    os.mkfifo(fifo, 0o600)
    assert not filex.drop_placeholder(fifo)
    assert fifo.exists()
    assert not filex.drop_placeholder(Path(f"{tmp_path}/bad\x00name"))
    assert not filex.drop_placeholder(Path(f"{tmp_path}/bad\ud800name"))
