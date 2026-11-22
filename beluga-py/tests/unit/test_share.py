"""Shared folder (spec §5.4): permissions, 9P-style browsing, no escape through links."""

from __future__ import annotations

import os
from collections.abc import AsyncIterator
from pathlib import Path

import pytest

from beluga.filex.share import ShareConfig
from beluga.node import Config, Node, NodeError


@pytest.fixture
async def shared(tmp_path: Path) -> AsyncIterator[tuple[Node, Node, Path]]:
    """A shares a folder with a file, a subfolder and two links out; B is A's contact."""
    a = Node(Config(tmp_path / "a", "127.0.0.1:0", downloads=tmp_path / "a-dl"))
    b = Node(Config(tmp_path / "b", "127.0.0.1:0", downloads=tmp_path / "b-dl"))
    await a.start()
    await b.start()
    await b.add_contact(a.create_invite(), name="alice")
    root = tmp_path / "share"
    (root / "photos").mkdir(parents=True)
    (root / "notes.txt").write_bytes(b"belu " * 1000)
    (root / "photos" / "reef.png").write_bytes(os.urandom(70_000))
    secret = tmp_path / "secret.txt"
    secret.write_text("outside the share")
    (root / "escape").symlink_to(secret)
    (root / "escape-dir").symlink_to(tmp_path)
    a.share_set(str(root))
    yield a, b, root
    await a.close()
    await b.close()


async def test_off_until_allowed(shared: tuple[Node, Node, Path]) -> None:
    a, b, _ = shared
    with pytest.raises(NodeError, match="nothing shared"):
        await b.share_list("alice", "")
    a.share_allow(b.ident.short, True)
    assert (await b.share_list("alice", ""))["entries"]
    a.share_allow(b.ident.short, False)
    with pytest.raises(NodeError, match="nothing shared"):
        await b.share_stat("alice", "notes.txt")


async def test_browse_and_get(shared: tuple[Node, Node, Path]) -> None:
    a, b, root = shared
    a.share_allow(b.ident.short, True)
    listing = await b.share_list("alice", "")
    assert [e["name"] for e in listing["entries"]] == ["notes.txt", "photos"]  # links hidden
    assert listing["more"] is False
    st = await b.share_stat("alice", "photos/reef.png")
    assert st == {"name": "reef.png", "dir": False, "size": 70_000, "mtime": st["mtime"]}
    assert (await b.share_stat("alice", ""))["dir"] is True
    got = await b.share_get("alice", "photos/reef.png")
    want = (root / "photos" / "reef.png").read_bytes()
    assert Path(got["path"]).read_bytes() == want  # noqa: ASYNC240


@pytest.mark.parametrize(
    ("op", "path", "msg"),
    [
        ("list", "notes.txt", "not a directory"),
        ("get", "photos", "is a directory"),
        ("stat", "missing", "not found"),
        ("stat", "escape", "not found"),
        ("list", "escape-dir", "not found"),
        ("get", "escape-dir/secret.txt", "not found"),
        ("stat", "notes.txt/x", "not found"),
    ],
)
async def test_errors(shared: tuple[Node, Node, Path], op: str, path: str, msg: str) -> None:
    a, b, _ = shared
    a.share_allow(b.ident.short, True)
    fn = {"list": b.share_list, "get": b.share_get, "stat": b.share_stat}[op]
    with pytest.raises(NodeError, match=msg):
        await fn("alice", path)


@pytest.mark.parametrize("path", ["/etc", "../x", "a//b", "a/", "."])
async def test_bad_paths_refused_locally(shared: tuple[Node, Node, Path], path: str) -> None:
    _, b, _ = shared
    with pytest.raises(NodeError, match="relative"):
        await b.share_stat("alice", path)


async def test_paging(shared: tuple[Node, Node, Path]) -> None:
    a, b, root = shared
    a.share_allow(b.ident.short, True)
    many = root / "many"
    many.mkdir()
    for i in range(70):
        (many / f"f{i:03}").touch()
    first = await b.share_list("alice", "many")
    second = await b.share_list("alice", "many", 64)
    assert len(first["entries"]) == 64
    assert first["more"] is True
    assert len(second["entries"]) == 6
    assert second["more"] is False
    assert first["entries"][0]["name"] == "f000"
    assert second["entries"][-1]["name"] == "f069"


async def test_settings_persist(shared: tuple[Node, Node, Path]) -> None:
    a, b, root = shared
    a.share_allow(b.ident.short, True)
    cfg = ShareConfig.load(a.cfg.data_dir)
    assert cfg.root == root.resolve()
    assert cfg.allowed == {b.ident.public_key}
    assert oct((a.cfg.data_dir / "share.json").stat().st_mode & 0o777) == "0o600"
    assert a.share_status()["allowed"][0]["short"] == b.ident.short
    a.share_set(None)
    with pytest.raises(NodeError, match="nothing shared"):
        await b.share_list("alice", "")
