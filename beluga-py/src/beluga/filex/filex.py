"""File exchange (spec/app-protocol.md §5.3). One file per stream; the receiver pulls chunks."""

from __future__ import annotations

import asyncio
import hmac
import logging
import os
import secrets
from collections import deque
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import BinaryIO

import blake3

from beluga.session import SecureStream
from beluga.wire import WireError
from beluga.wire.bodies import (
    DEFAULT_CHUNK,
    Chunk,
    ChunkReq,
    FileAccept,
    FileDone,
    FileOffer,
    expect,
    valid_file_name,
)

log = logging.getLogger(__name__)

WINDOW = 8
STEP_TIMEOUT = 30.0
# How long a sender waits for FILE_ACCEPT: the receiver may ask its user first (§5.3, 0.2.0).
ACCEPT_TIMEOUT = 600.0
DEFAULT_MAX_SIZE = 4 << 30  # 4 GiB, local policy

Progress = Callable[[int, int], None]  # (bytes done, total)


class TransferError(Exception):
    """The transfer was refused, broken off, or failed verification."""


@dataclass(frozen=True, slots=True)
class Received:
    path: Path
    offer: FileOffer


def _hash_file(path: Path) -> tuple[int, bytes]:
    h = blake3.blake3()
    size = 0
    with path.open("rb") as f:
        while block := f.read(1 << 20):
            h.update(block)
            size += len(block)
    return size, h.digest()


def _read_at(f: BinaryIO, offset: int, n: int) -> bytes:
    f.seek(offset)
    return f.read(n)


async def send_file(
    stream: SecureStream,
    path: Path,
    *,
    chunk_size: int = DEFAULT_CHUNK,
    progress: Progress | None = None,
) -> FileOffer:
    """Offer `path` and serve chunk requests until the receiver reports the result."""
    name = path.name
    if not valid_file_name(name):
        raise TransferError("file name not allowed")
    size, digest = await asyncio.to_thread(_hash_file, path)
    offer = FileOffer(secrets.token_bytes(16), name, size, chunk_size, digest)
    await stream.send_message(offer.envelope())
    async with asyncio.timeout(ACCEPT_TIMEOUT):
        acc = expect(await stream.recv_message(), FileAccept)
    _same_file(offer, acc.file_id)
    if not acc.accept:
        raise TransferError("peer declined the file")
    sent = 0
    with path.open("rb") as f:
        while True:
            async with asyncio.timeout(STEP_TIMEOUT):
                env = await stream.recv_message()
            if env.t == FileDone.TYPE:
                done = FileDone.from_body(env.body)
                _same_file(offer, done.file_id)
                if not done.ok:
                    raise TransferError("peer reported a corrupted transfer")
                return offer
            req = expect(env, ChunkReq)
            _same_file(offer, req.file_id)
            if req.index >= offer.chunks:
                raise TransferError("chunk index out of range")
            n = offer.chunk_len(req.index)
            data = await asyncio.to_thread(_read_at, f, req.index * chunk_size, n)
            if len(data) != n:
                raise TransferError("file changed while sending")
            await stream.send_message(Chunk(offer.file_id, req.index, data).envelope())
            sent += n
            if progress:
                progress(min(sent, size), size)


def _same_file(offer: FileOffer, file_id: bytes) -> None:
    if not hmac.compare_digest(offer.file_id, file_id):
        raise WireError("file_id does not match the offer")


MAX_NAME_BYTES = 255  # the longest file name of the usual file systems
NUMBERED = 100  # how many "name (i)" are tried before a random suffix


def _with_suffix(name: str, suffix: str, limit: int) -> str:
    """`suffix` before the name's extension, the stem cut on a character boundary to fit."""
    i = name.rfind(".")
    ext = name[i:] if i > 0 else ""  # ".hidden" has none
    if len(ext.encode()) > 32:  # not a real extension
        ext = ""
    stem = name[: len(name) - len(ext)].encode()
    stem = stem[: max(0, limit - len(suffix.encode()) - len(ext.encode()))]
    return stem.decode(errors="ignore") + suffix + ext


def candidate_name(name: str, i: int, limit: int) -> str:
    """The i-th name to try for `name`, at most `limit` bytes."""
    return _with_suffix(name, f" ({i})" if i else "", limit)


def save(part: Path, dest: Path, name: str) -> Path:
    """Move a finished part into `dest` under `name`, or "stem (i).ext" when that is taken. It never
    replaces a file: the final name is created exclusively first (so parallel transfers can't agree
    on one), then the part is renamed over that empty file. Mirrors save in beluga-go/filex."""
    limit, i = MAX_NAME_BYTES, 0
    while i < NUMBERED + 16:
        if i <= NUMBERED:
            cand = candidate_name(name, i, limit)
        else:
            cand = _with_suffix(name, f" ({secrets.token_hex(4)})", limit)
        size, p = len(cand.encode()), dest / cand
        try:
            os.close(os.open(p, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600))
        except FileExistsError:
            i += 1
            continue
        except FileNotFoundError:
            raise
        except OSError:
            if size <= 64 or limit <= 64:
                raise
            limit = max(64, min(limit, size) * 3 // 4)  # a file system with a lower limit
            continue
        try:
            os.replace(part, p)
        except OSError:
            p.unlink(missing_ok=True)  # our own empty file
            raise
        return p
    raise OSError("no free file name")


async def decline(stream: SecureStream, offer: FileOffer, why: str) -> None:
    """Refuse an offer the caller already read. The sender only learns that it was declined; `why`
    goes to this node's debug log."""
    await stream.send_message(FileAccept(offer.file_id, False).envelope())
    log.debug("incoming file declined: %s", why)


async def receive_file(
    stream: SecureStream,
    dest: Path,
    *,
    max_size: int = DEFAULT_MAX_SIZE,
    progress: Progress | None = None,
    offer: FileOffer | None = None,
) -> Received:
    """Accept an offer within `max_size`, pull every chunk, verify BLAKE3, save under `dest`.

    `offer` is the FILE_OFFER when the caller already read it (a browse stream, §5.4)."""
    if offer is None:
        async with asyncio.timeout(STEP_TIMEOUT):
            offer = expect(await stream.recv_message(), FileOffer)
    if offer.size > max_size:
        await stream.send_message(FileAccept(offer.file_id, False).envelope())
        raise TransferError("offer above the local size limit")
    await stream.send_message(FileAccept(offer.file_id, True).envelope())

    part = dest / f".{secrets.token_hex(8)}.part"
    h = blake3.blake3()
    got = 0
    pending: deque[int] = deque()
    next_index = 0
    try:
        with part.open("wb") as f:
            os.chmod(part, 0o600)
            while got < offer.size or pending or next_index < offer.chunks:
                while next_index < offer.chunks and len(pending) < WINDOW:
                    await stream.send_message(ChunkReq(offer.file_id, next_index).envelope())
                    pending.append(next_index)
                    next_index += 1
                if not pending:
                    break
                async with asyncio.timeout(STEP_TIMEOUT):
                    ch = expect(await stream.recv_message(), Chunk)
                _same_file(offer, ch.file_id)
                want = pending.popleft()
                if ch.index != want or len(ch.data) != offer.chunk_len(want):
                    raise TransferError("unexpected chunk")
                h.update(ch.data)
                await asyncio.to_thread(f.write, ch.data)
                got += len(ch.data)
                if progress:
                    progress(got, offer.size)
        ok = hmac.compare_digest(h.digest(), offer.blake3)
        await stream.send_message(FileDone(offer.file_id, ok).envelope())
        if not ok:
            raise TransferError("BLAKE3 mismatch")
        final = await asyncio.to_thread(save, part, dest, offer.name)
        return Received(final, offer)
    finally:
        part.unlink(missing_ok=True)
