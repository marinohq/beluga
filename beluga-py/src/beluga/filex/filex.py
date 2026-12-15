"""File exchange (spec/app-protocol.md §5.3, §5.7). One file per stream; the receiver pulls chunks.

0.3.0 differs only in the offer, which also says what the file is (§5.7). This node keeps no
partial files, so it doesn't resume; a Go receiver may, and asks for chunks from any index."""

from __future__ import annotations

import asyncio
import hmac
import logging
import os
import secrets
import stat
from collections import deque
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import BinaryIO

import blake3

from beluga.session import SecureStream
from beluga.wire import Envelope, WireError
from beluga.wire.bodies import (
    DEFAULT_CHUNK,
    KIND_FILE,
    Chunk,
    ChunkReq,
    FileAccept,
    FileDone,
    FileOffer,
    FileOffer3,
    expect,
    valid_file_name,
)

log = logging.getLogger(__name__)

WINDOW = 8
STEP_TIMEOUT = 30.0
DONE_TIMEOUT = 120.0  # a sender that served everything waits this long for FILE_DONE
SYNC_EVERY = 32 << 20  # how much is left to write to the disk at the end, at most
END_LAG = 0.01  # how long the end of a stream that is already there may take to be noticed
# How long a sender waits for FILE_ACCEPT: the receiver may ask its user first (§5.3, 0.2.0).
ACCEPT_TIMEOUT = 600.0
DEFAULT_MAX_SIZE = 4 << 30  # 4 GiB, local policy

Progress = Callable[[int, int], None]  # (bytes done, total)


class TransferError(Exception):
    """The transfer was refused, broken off, or failed verification."""


class NotAcceptedError(TransferError):
    """The receiver ended the transfer before it answered the offer: it is busy, short of disk
    space, or gone. Nothing was sent; the file can go later."""


@dataclass(frozen=True, slots=True)
class Media:
    """What a 0.3.0 offer says about a file besides its bytes (§5.7). No preview yet."""

    kind: int = KIND_FILE
    mime: str = ""
    duration_ms: int = 0


def read_offer(env: Envelope, v3: bool) -> FileOffer:
    """The offer of a file stream, strictly by version: FILE_OFFER (0.3) on 0.3.0, FILE_OFFER on
    0.2.0 (§5.7). A FileOffer3 is a FileOffer, so callers that don't care about media needn't."""
    return expect(env, FileOffer3) if v3 else expect(env, FileOffer)


def make_offer(
    file_id: bytes, name: str, size: int, chunk_size: int, digest: bytes, media: Media | None
) -> FileOffer:
    if media is None:
        return FileOffer(file_id, name, size, chunk_size, digest)
    return FileOffer3(
        file_id, name, size, chunk_size, digest, media.kind, media.mime, media.duration_ms, b""
    )


@dataclass(frozen=True, slots=True)
class Received:
    path: Path
    offer: FileOffer
    goodbye: Goodbye | None = None  # with `keep`: tells whether the sender heard FILE_DONE


class Goodbye:
    """The end of a stream that the receiver listens for, from before FILE_DONE goes out: a sender
    that heard FILE_DONE closes it in good order, and one that gave up or broke mostly doesn't."""

    def __init__(self, stream: SecureStream) -> None:
        self._ended = asyncio.create_task(self._listen(stream))
        self._unheard = False

    @staticmethod
    async def _listen(stream: SecureStream) -> bool:
        try:
            return await stream.read_some(1) == b""
        except Exception:  # a broken stream, of whatever kind
            return False

    async def mark(self) -> None:
        """FILE_DONE goes out now: a stream that has ended by now didn't end because of it. Saving
        the file blocks the event loop, so the end may be there and not read yet."""
        await asyncio.wait({self._ended}, timeout=END_LAG)
        self._unheard = self._ended.done()

    def unheard(self) -> None:
        """FILE_DONE could not be sent."""
        self._unheard = True

    async def heard(self, wait: float) -> bool:
        """Whether the sender closes the stream in good order after FILE_DONE."""
        try:
            async with asyncio.timeout(wait):
                return await self._ended and not self._unheard
        except TimeoutError:
            return False

    def cancel(self) -> None:
        self._ended.cancel()


def matches(path: Path, offer: FileOffer) -> bool:
    """Whether the file at `path` is the one offered: a regular file of that size and hash."""
    try:
        st = path.lstat()
        if not stat.S_ISREG(st.st_mode) or st.st_size != offer.size:
            return False
        size, digest = _hash_file(path)
    except OSError, ValueError:
        return False
    return size == offer.size and hmac.compare_digest(digest, offer.blake3)


def drop_placeholder(path: Path) -> bool:
    """Remove an empty regular file left behind if a crash happened between creating the
    placeholder in `save` and renaming the finished part over it. Never removes symlinks,
    directories, special files or non-empty files."""
    try:
        st = path.lstat()
        if not stat.S_ISREG(st.st_mode) or st.st_size != 0:
            return False
        path.unlink()
    except OSError, ValueError:
        return False
    return True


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
    file_id: bytes | None = None,
    chunk_size: int = DEFAULT_CHUNK,
    progress: Progress | None = None,
    media: Media | None = None,
) -> FileOffer:
    """Offer `path` under `file_id`, the conversation item's ID (random if None; §5.6: both sides'
    items share it), and serve chunk requests until the receiver reports the result. With `media`
    the offer is the 0.3.0 one (§5.7), for a 0.3.0 stream."""
    if file_id is not None and len(file_id) != 16:
        raise TransferError("a file ID is 16 bytes")
    name = path.name
    if not valid_file_name(name):
        raise TransferError("file name not allowed")
    size, digest = await asyncio.to_thread(_hash_file, path)
    offer = make_offer(file_id or secrets.token_bytes(16), name, size, chunk_size, digest, media)
    await stream.send_message(offer.envelope())
    try:
        async with asyncio.timeout(ACCEPT_TIMEOUT):
            answer = await stream.recv_message()
    except (OSError, asyncio.IncompleteReadError) as e:
        raise NotAcceptedError("the offer was not answered") from e
    acc = expect(answer, FileAccept)
    _same_file(offer, acc.file_id)
    if not acc.accept:
        raise TransferError("peer declined the file")
    # The receiver saves the file before it says FILE_DONE, so after the last chunk the sender
    # waits longer. A receiver that resumes (§5.7) starts past the first chunk: what counts is
    # that the last one was served, not how many bytes went.
    served_last = offer.chunks == 0
    with path.open("rb") as f:
        while True:
            async with asyncio.timeout(DONE_TIMEOUT if served_last else STEP_TIMEOUT):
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
            if req.index == offer.chunks - 1:
                served_last = True
            if progress:
                progress(min(req.index * chunk_size + n, size), size)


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


def save(part: Path, dest: Path, name: str, remember: Callable[[Path], None] | None = None) -> Path:
    """Move a finished part into `dest` under `name`, or "stem (i).ext" when that is taken. It never
    replaces a file: the final name is created exclusively first (so parallel transfers can't agree
    on one), then the part is renamed over that empty file. Mirrors save in beluga-go/filex.

    `remember` is told the name before the file has it."""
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
            if remember is not None:
                remember(p)
            os.replace(part, p)
        except BaseException:
            p.unlink(missing_ok=True)  # our own empty file
            raise
        return p
    raise OSError("no free file name")


async def decline(stream: SecureStream, offer: FileOffer, why: str) -> None:
    """Refuse an offer the caller already read. The sender only learns that it was declined; `why`
    goes to this node's debug log."""
    await stream.send_message(FileAccept(offer.file_id, False).envelope())
    log.debug("incoming file declined: %s", why)


async def already_have(stream: SecureStream, offer: FileOffer) -> None:
    """Answer an offer for a file this side already has: accepted, and done without a chunk."""
    await stream.send_message(FileAccept(offer.file_id, True).envelope())
    await stream.send_message(FileDone(offer.file_id, True).envelope())


def _sync(f: BinaryIO) -> None:
    f.flush()
    os.fsync(f.fileno())


async def receive_file(
    stream: SecureStream,
    dest: Path,
    *,
    max_size: int = DEFAULT_MAX_SIZE,
    progress: Progress | None = None,
    offer: FileOffer | None = None,
    remember: Callable[[Path], None] | None = None,
    keep: Callable[[Path], None] | None = None,
    v3: bool = False,
) -> Received:
    """Accept an offer within `max_size`, pull every chunk, verify BLAKE3, save under `dest` and let
    the caller `keep` (record) it. FILE_DONE goes out last: if saving or keeping fails, nothing
    stays on disk and the sender hears no FILE_DONE, so it sends the file again. `remember` is told
    the final path just before the file gets there: a crash at any point then finds it noted.

    `offer` is the FILE_OFFER when the caller already read it (a browse stream, §5.4); otherwise
    it is read as the stream's version says (`v3`: 0.3.0)."""
    if offer is None:
        async with asyncio.timeout(STEP_TIMEOUT):
            offer = read_offer(await stream.recv_message(), v3)
    if offer.size > max_size:
        await stream.send_message(FileAccept(offer.file_id, False).envelope())
        raise TransferError("offer above the local size limit")
    await stream.send_message(FileAccept(offer.file_id, True).envelope())

    part = dest / f".{secrets.token_hex(8)}.part"
    h = blake3.blake3()
    got = unsynced = 0
    pending: deque[int] = deque()
    next_index = 0
    bye: Goodbye | None = None
    done = False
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
                unsynced += len(ch.data)
                if unsynced >= SYNC_EVERY:
                    unsynced = 0
                    await asyncio.to_thread(_sync, f)
                if progress:
                    progress(got, offer.size)
            if keep is not None:
                bye = Goodbye(stream)
            await asyncio.to_thread(_sync, f)
        if not hmac.compare_digest(h.digest(), offer.blake3):
            await stream.send_message(FileDone(offer.file_id, False).envelope())
            raise TransferError("BLAKE3 mismatch")
        # Saving and keeping run without an await between them, so a cancelled transfer leaves
        # either both or neither.
        final = save(part, dest, offer.name, remember)
        if keep is not None:
            try:
                keep(final)
            except BaseException:
                final.unlink(missing_ok=True)
                raise
        if bye is not None:
            await bye.mark()
        try:
            await stream.send_message(FileDone(offer.file_id, True).envelope())
        except ConnectionError, OSError, TimeoutError:
            if bye is not None:
                bye.unheard()  # saved is what counts, but the sender will offer it again
        done = True
        return Received(final, offer, bye)
    finally:
        if bye is not None and not done:
            bye.cancel()
        part.unlink(missing_ok=True)
