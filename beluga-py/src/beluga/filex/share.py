"""Read-only shared folder, browsed with 9P-style operations (spec/app-protocol.md §5.4, ADR 0008).

The owner resolves every path one component at a time with lstat and never follows symbolic links,
so a request cannot reach outside the shared folder. Only regular files and directories are visible.
"""

from __future__ import annotations

import asyncio
import json
import os
import stat
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path

from beluga.filex.filex import (
    STEP_TIMEOUT,
    Media,
    Progress,
    Received,
    TransferError,
    receive_file,
    send_file,
)
from beluga.session import SecureStream
from beluga.wire import Envelope, WireError
from beluga.wire.bodies import (
    MAX_ENTRIES,
    MAX_NAME,
    Entry,
    FileOffer,
    FileOffer3,
    ShareCode,
    ShareEntries,
    ShareError,
    ShareRead,
    ShareReaddir,
    ShareStat,
    ShareWalk,
    parse_body,
    valid_file_name,
)

CONFIG_FILE = "share.json"
SHARE_TYPES = frozenset({ShareWalk.TYPE, ShareReaddir.TYPE, ShareRead.TYPE})


class ShareFailed(Exception):
    """The owner answered SHARE_ERROR."""

    def __init__(self, code: int) -> None:
        self.code = code
        super().__init__(
            {
                ShareCode.NOT_SHARED: "nothing shared with you",
                ShareCode.NOT_FOUND: "not found",
                ShareCode.NOT_DIR: "not a directory",
                ShareCode.IS_DIR: "is a directory",
            }.get(code, f"share error {code}")
        )


@dataclass
class ShareConfig:
    """The node's one shared folder and the contacts allowed to browse it, kept in share.json."""

    path: Path
    root: Path | None = None
    allowed: set[bytes] = field(default_factory=set)

    @classmethod
    def load(cls, data_dir: Path) -> ShareConfig:
        p = data_dir / CONFIG_FILE
        try:
            obj = json.loads(p.read_text())
        except FileNotFoundError:
            return cls(p)
        root = obj.get("root")
        return cls(
            p, Path(root) if root else None, {bytes.fromhex(h) for h in obj.get("allowed", [])}
        )

    def save(self) -> None:
        tmp = self.path.with_suffix(".tmp")
        data = {
            "root": str(self.root) if self.root else None,
            "allowed": sorted(a.hex() for a in self.allowed),
        }
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "w") as f:
            json.dump(data, f)
        os.replace(tmp, self.path)

    def root_for(self, peer: bytes) -> Path | None:
        return self.root if self.root is not None and peer in self.allowed else None


def _entry(name: str, st: os.stat_result) -> Entry | None:
    if stat.S_ISDIR(st.st_mode):
        return Entry(name, True, 0, max(0, int(st.st_mtime)))
    if stat.S_ISREG(st.st_mode):
        return Entry(name, False, st.st_size, max(0, int(st.st_mtime)))
    return None  # symbolic links, devices, sockets and pipes stay hidden


def resolve(root: Path, path: str) -> tuple[Path, Entry]:
    """Walk `path` (already validated by the decoder) from `root` without following links."""
    cur = root
    try:
        entry = _entry("", os.lstat(cur))
    except OSError as e:
        raise ShareFailed(ShareCode.NOT_SHARED) from e
    if entry is None or not entry.dir:
        raise ShareFailed(ShareCode.NOT_SHARED)
    for part in path.split("/") if path else []:
        if not entry.dir:
            raise ShareFailed(ShareCode.NOT_FOUND)
        cur = cur / part
        try:
            entry = _entry(part, os.lstat(cur))
        except OSError as e:
            raise ShareFailed(ShareCode.NOT_FOUND) from e
        if entry is None:
            raise ShareFailed(ShareCode.NOT_FOUND)
    return cur, entry


def list_dir(directory: Path) -> list[Entry]:
    """Visible entries, by name bytes; names a peer could not decode are left out."""
    out = []
    with os.scandir(directory) as it:
        for d in it:
            try:
                size = len(d.name.encode())  # undecodable names raise here
                e = _entry(d.name, d.stat(follow_symlinks=False))
            except OSError, UnicodeEncodeError:
                continue
            if e is not None and size <= MAX_NAME and valid_file_name(d.name):
                out.append(e)
    out.sort(key=lambda e: e.name.encode())
    return out


def _page(directory: Path, offset: int) -> ShareEntries:
    entries = list_dir(directory)
    page = entries[offset : offset + MAX_ENTRIES]
    return ShareEntries(tuple(page), offset + len(page) < len(entries))


async def serve(
    stream: SecureStream,
    first: Envelope,
    root: Path | None,
    progress: Progress | None = None,
    media_for: Callable[[str], Media] | None = None,
) -> FileOffer | None:
    """Answer browse requests until the stream ends; returns the offer if a file was read. With
    `media_for` (a 0.3.0 stream) a file read is offered with the 0.3.0 offer (§5.7)."""
    env: Envelope | None = first
    while env is not None:
        req = parse_body(env)
        reply: ShareStat | ShareEntries | ShareError
        try:
            if root is None:
                raise ShareFailed(ShareCode.NOT_SHARED)
            if isinstance(req, ShareRead):
                target, entry = await asyncio.to_thread(resolve, root, req.path)
                if entry.dir:
                    raise ShareFailed(ShareCode.IS_DIR)
                media = media_for(target.name) if media_for is not None else None
                return await send_file(stream, target, progress=progress, media=media)
            if isinstance(req, ShareWalk):
                _, entry = await asyncio.to_thread(resolve, root, req.path)
                reply = ShareStat(entry)
            elif isinstance(req, ShareReaddir):
                target, entry = await asyncio.to_thread(resolve, root, req.path)
                if not entry.dir:
                    raise ShareFailed(ShareCode.NOT_DIR)
                reply = await asyncio.to_thread(_page, target, req.offset)
            else:
                raise WireError(f"unexpected type {env.t} on a browse stream")
        except ShareFailed as e:
            reply = ShareError(e.code)
        await stream.send_message(reply.envelope())
        try:
            async with asyncio.timeout(STEP_TIMEOUT):
                env = await stream.recv_message()
        except asyncio.IncompleteReadError:
            env = None  # the browser closed the stream
    return None


async def _ask(stream: SecureStream, req: ShareWalk | ShareReaddir) -> ShareStat | ShareEntries:
    await stream.send_message(req.envelope())
    async with asyncio.timeout(STEP_TIMEOUT):
        got = parse_body(await stream.recv_message())
    if isinstance(got, ShareError):
        raise ShareFailed(got.code)
    want = ShareStat if isinstance(req, ShareWalk) else ShareEntries
    if not isinstance(got, want):
        raise WireError(f"expected {want.TYPE.name}")
    return got


async def stat_remote(stream: SecureStream, path: str) -> Entry:
    got = await _ask(stream, ShareWalk(path))
    assert isinstance(got, ShareStat)
    return got.entry


async def list_remote(stream: SecureStream, path: str, offset: int = 0) -> ShareEntries:
    got = await _ask(stream, ShareReaddir(path, offset))
    assert isinstance(got, ShareEntries)
    return got


async def get_remote(
    stream: SecureStream,
    path: str,
    dest: Path,
    *,
    max_size: int,
    progress: Progress | None = None,
    v3: bool = False,
) -> Received:
    """Read a shared file. `v3`: the stream is 0.3.0, so the offer must be the 0.3.0 one (§5.7)."""
    await stream.send_message(ShareRead(path).envelope())
    async with asyncio.timeout(STEP_TIMEOUT):
        got = parse_body(await stream.recv_message())
    if isinstance(got, ShareError):
        raise ShareFailed(got.code)
    if type(got) is not (FileOffer3 if v3 else FileOffer):
        raise TransferError("expected a file offer")
    return await receive_file(stream, dest, max_size=max_size, progress=progress, offer=got)
