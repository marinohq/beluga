"""Typed message bodies (spec/app-protocol.md §5). Decoders enforce exact keys, types and limits."""

from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Any, ClassVar, Self

from beluga.wire.envelope import Envelope, WireError
from beluga.wire.types import MsgType

ID_LEN = 16
MAX_HINTS = 16
MAX_HINT_LEN = 256
MAX_TEXT = 16384
MAX_NAME = 255
MAX_CHUNK = 262144
DEFAULT_CHUNK = 61440
MAX_PATH = 1024
MAX_ENTRIES = 64
MAX_DISPLAY_NAME = 64
MAX_PICTURE = 65536
PICTURE_HASH_LEN = 32
MAX_EMOJI = 32
MAX_STICKER = 65535  # pack and index
MAX_LAMPORT = 2**53 - 1  # exact in every client's numbers (JavaScript)
# Bidirectional formatting characters: they can make a name display as something else.
_BIDI = frozenset("\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069")


def _uint(v: Any, what: str) -> int:
    if not isinstance(v, int) or isinstance(v, bool) or v < 0:
        raise WireError(f"{what}: expected uint")
    return v


def _bool(v: Any, what: str) -> bool:
    if not isinstance(v, bool):
        raise WireError(f"{what}: expected bool")
    return v


def _bytes(v: Any, what: str, n: int | None = None, max_len: int | None = None) -> bytes:
    if not isinstance(v, bytes):
        raise WireError(f"{what}: expected bytes")
    if n is not None and len(v) != n:
        raise WireError(f"{what}: expected {n} bytes")
    if max_len is not None and len(v) > max_len:
        raise WireError(f"{what}: longer than {max_len} bytes")
    return v


def _text(v: Any, what: str, lo: int, hi: int) -> str:
    if not isinstance(v, str):
        raise WireError(f"{what}: expected text")
    n = len(v.encode())
    if not lo <= n <= hi:
        raise WireError(f"{what}: length {n} outside {lo}..{hi}")
    return v


def valid_display_name(name: str) -> bool:
    """§5: 0-64 UTF-8 bytes, no control characters (C0, DEL, C1) and no bidi formatting."""
    return len(name.encode()) <= MAX_DISPLAY_NAME and not any(
        ord(c) < 0x20 or 0x7F <= ord(c) <= 0x9F or c in _BIDI for c in name
    )


def _display_name(v: Any) -> str:
    name = _text(v, "name", 0, MAX_DISPLAY_NAME)
    if not valid_display_name(name):
        raise WireError("name: control or bidi formatting character")
    return name


def _lamport(v: Any) -> int:
    n = _uint(v, "lamport")
    if not 1 <= n <= MAX_LAMPORT:
        raise WireError("lamport: outside 1..2^53-1")
    return n


def _reply_to(v: Any) -> bytes:
    b = _bytes(v, "reply_to")
    if len(b) not in (0, ID_LEN):
        raise WireError(f"reply_to: expected 0 or {ID_LEN} bytes")
    return b


def _emoji(v: Any) -> str:
    e = _text(v, "emoji", 0, MAX_EMOJI)
    if not valid_display_name(e):
        raise WireError("emoji: control or bidi formatting character")
    return e


def _hints(v: Any, lo: int = 0) -> tuple[str, ...]:
    if not isinstance(v, list) or not lo <= len(v) <= MAX_HINTS:
        raise WireError(f"hints: expected {lo} to {MAX_HINTS} entries")
    return tuple(_text(h, "hint", 1, MAX_HINT_LEN) for h in v)


def _keys(body: dict[int, Any], n: int, what: str) -> None:
    if set(body) != set(range(n)):
        raise WireError(f"{what}: expected keys 0..{n - 1}")


def valid_file_name(name: str) -> bool:
    return name not in {".", ".."} and not any(c in name for c in "/\\\x00")


def valid_share_path(path: str) -> bool:
    """§5.4: empty (the root) or `/`-joined valid base names, at most 1024 UTF-8 bytes."""
    if len(path.encode()) > MAX_PATH:
        return False
    if path == "":
        return True
    parts = path.split("/")
    return all(p and len(p.encode()) <= MAX_NAME and valid_file_name(p) for p in parts)


def _path(v: Any) -> str:
    path = _text(v, "path", 0, MAX_PATH)
    if not valid_share_path(path):
        raise WireError("path: must be empty or /-joined base names")
    return path


def _entry_name(v: Any, what: str) -> str:
    name = _text(v, what, 1, MAX_NAME)
    if not valid_file_name(name):
        raise WireError(f"{what}: must be a plain base name")
    return name


class Body:
    TYPE: ClassVar[MsgType]

    def to_body(self) -> dict[int, Any]:
        raise NotImplementedError

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        raise NotImplementedError

    def envelope(self, mid: bytes | None = None) -> Envelope:
        if mid is None:
            return Envelope(t=self.TYPE, body=self.to_body())
        return Envelope(t=self.TYPE, body=self.to_body(), id=mid)


@dataclass(frozen=True, slots=True)
class Ping(Body):
    TYPE: ClassVar[MsgType] = MsgType.PING
    nonce: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.nonce}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "PING")
        return cls(_uint(body[0], "nonce"))


@dataclass(frozen=True, slots=True)
class Pong(Ping):
    TYPE: ClassVar[MsgType] = MsgType.PONG


@dataclass(frozen=True, slots=True)
class InviteRedeem(Body):
    TYPE: ClassVar[MsgType] = MsgType.INVITE_REDEEM
    secret: bytes
    hints: tuple[str, ...]
    name: str = ""  # the invitee's display name, a suggestion for the inviter

    def __repr__(self) -> str:  # the secret must not reach logs
        return f"InviteRedeem(hints={len(self.hints)})"

    def to_body(self) -> dict[int, Any]:
        return {0: self.secret, 1: list(self.hints), 2: self.name}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 3, "INVITE_REDEEM")
        return cls(_bytes(body[0], "secret", 16), _hints(body[1]), _display_name(body[2]))


@dataclass(frozen=True, slots=True)
class InviteResult(Body):
    TYPE: ClassVar[MsgType] = MsgType.INVITE_RESULT
    ok: bool
    name: str = ""  # the inviter's display name, a suggestion for the invitee

    def to_body(self) -> dict[int, Any]:
        return {0: self.ok, 1: self.name}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "INVITE_RESULT")
        return cls(_bool(body[0], "ok"), _display_name(body[1]))


@dataclass(frozen=True, slots=True)
class Hints(Body):
    """The sender's current addresses, first on every chat stream it opens (§5.2)."""

    TYPE: ClassVar[MsgType] = MsgType.HINTS
    hints: tuple[str, ...]

    def to_body(self) -> dict[int, Any]:
        return {0: list(self.hints)}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "HINTS")
        return cls(_hints(body[0], lo=1))


@dataclass(frozen=True, slots=True)
class ChatMsg(Body):
    TYPE: ClassVar[MsgType] = MsgType.CHAT_MSG
    text: str
    sent_at_ms: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.text, 1: self.sent_at_ms}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "CHAT_MSG")
        return cls(_text(body[0], "text", 1, MAX_TEXT), _uint(body[1], "sent_at_ms"))


@dataclass(frozen=True, slots=True)
class ChatAck(Body):
    TYPE: ClassVar[MsgType] = MsgType.CHAT_ACK
    acked_id: bytes

    def to_body(self) -> dict[int, Any]:
        return {0: self.acked_id}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "CHAT_ACK")
        return cls(_bytes(body[0], "acked_id", ID_LEN))


@dataclass(frozen=True, slots=True)
class FileOffer(Body):
    TYPE: ClassVar[MsgType] = MsgType.FILE_OFFER
    file_id: bytes
    name: str
    size: int
    chunk_size: int
    blake3: bytes

    def to_body(self) -> dict[int, Any]:
        return {0: self.file_id, 1: self.name, 2: self.size, 3: self.chunk_size, 4: self.blake3}

    @property
    def chunks(self) -> int:
        return -(-self.size // self.chunk_size)

    def chunk_len(self, index: int) -> int:
        return min(self.chunk_size, self.size - index * self.chunk_size)

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 5, "FILE_OFFER")
        name = _text(body[1], "name", 1, MAX_NAME)
        if not valid_file_name(name):
            raise WireError("name: must be a plain base name")
        chunk = _uint(body[3], "chunk_size")
        if not 1 <= chunk <= MAX_CHUNK:
            raise WireError(f"chunk_size: outside 1..{MAX_CHUNK}")
        return cls(
            _bytes(body[0], "file_id", ID_LEN),
            name,
            _uint(body[2], "size"),
            chunk,
            _bytes(body[4], "blake3", 32),
        )


@dataclass(frozen=True, slots=True)
class FileAccept(Body):
    TYPE: ClassVar[MsgType] = MsgType.FILE_ACCEPT
    file_id: bytes
    accept: bool

    def to_body(self) -> dict[int, Any]:
        return {0: self.file_id, 1: self.accept}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "FILE_ACCEPT")
        return cls(_bytes(body[0], "file_id", ID_LEN), _bool(body[1], "accept"))


@dataclass(frozen=True, slots=True)
class ChunkReq(Body):
    TYPE: ClassVar[MsgType] = MsgType.CHUNK_REQ
    file_id: bytes
    index: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.file_id, 1: self.index}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "CHUNK_REQ")
        return cls(_bytes(body[0], "file_id", ID_LEN), _uint(body[1], "index"))


@dataclass(frozen=True, slots=True)
class Chunk(Body):
    TYPE: ClassVar[MsgType] = MsgType.CHUNK
    file_id: bytes
    index: int
    data: bytes

    def __repr__(self) -> str:  # file contents must not reach logs
        return f"Chunk(index={self.index}, len={len(self.data)})"

    def to_body(self) -> dict[int, Any]:
        return {0: self.file_id, 1: self.index, 2: self.data}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 3, "CHUNK")
        return cls(
            _bytes(body[0], "file_id", ID_LEN),
            _uint(body[1], "index"),
            _bytes(body[2], "data", max_len=MAX_CHUNK),
        )


@dataclass(frozen=True, slots=True)
class FileDone(Body):
    TYPE: ClassVar[MsgType] = MsgType.FILE_DONE
    file_id: bytes
    ok: bool

    def to_body(self) -> dict[int, Any]:
        return {0: self.file_id, 1: self.ok}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "FILE_DONE")
        return cls(_bytes(body[0], "file_id", ID_LEN), _bool(body[1], "ok"))


@dataclass(frozen=True, slots=True)
class ShareWalk(Body):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_WALK
    path: str

    def to_body(self) -> dict[int, Any]:
        return {0: self.path}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "SHARE_WALK")
        return cls(_path(body[0]))


@dataclass(frozen=True, slots=True)
class ShareRead(ShareWalk):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_READ

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "SHARE_READ")
        return cls(_path(body[0]))


@dataclass(frozen=True, slots=True)
class Entry:
    name: str
    dir: bool
    size: int
    mtime: int

    def to_list(self) -> list[Any]:
        return [self.name, self.dir, self.size, self.mtime]


@dataclass(frozen=True, slots=True)
class ShareStat(Body):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_STAT
    entry: Entry

    def to_body(self) -> dict[int, Any]:
        return dict(enumerate(self.entry.to_list()))

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 4, "SHARE_STAT")
        name = body[0] if body[0] == "" else _entry_name(body[0], "name")
        if not isinstance(name, str):
            raise WireError("name: expected text")
        return cls(
            Entry(name, _bool(body[1], "dir"), _uint(body[2], "size"), _uint(body[3], "mtime"))
        )


@dataclass(frozen=True, slots=True)
class ShareReaddir(Body):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_READDIR
    path: str
    offset: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.path, 1: self.offset}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "SHARE_READDIR")
        return cls(_path(body[0]), _uint(body[1], "offset"))


@dataclass(frozen=True, slots=True)
class ShareEntries(Body):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_ENTRIES
    entries: tuple[Entry, ...]
    more: bool

    def to_body(self) -> dict[int, Any]:
        return {0: [e.to_list() for e in self.entries], 1: self.more}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "SHARE_ENTRIES")
        raw = body[0]
        if not isinstance(raw, list) or len(raw) > MAX_ENTRIES:
            raise WireError(f"entries: expected at most {MAX_ENTRIES}")
        entries = []
        for e in raw:
            if not isinstance(e, list) or len(e) != 4:
                raise WireError("entry: expected [name, dir, size, mtime]")
            entries.append(
                Entry(
                    _entry_name(e[0], "entry name"),
                    _bool(e[1], "dir"),
                    _uint(e[2], "size"),
                    _uint(e[3], "mtime"),
                )
            )
        return cls(tuple(entries), _bool(body[1], "more"))


class ShareCode:
    NOT_SHARED = 1
    NOT_FOUND = 2
    NOT_DIR = 3
    IS_DIR = 4


@dataclass(frozen=True, slots=True)
class ShareError(Body):
    TYPE: ClassVar[MsgType] = MsgType.SHARE_ERROR
    code: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.code}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "SHARE_ERROR")
        code = _uint(body[0], "code")
        if not 1 <= code <= 4:
            raise WireError("code: outside 1..4")
        return cls(code)


def valid_portrait(p: str) -> bool:
    """§5.5: empty, or <pose>-<tint>: 1-16 lowercase ASCII letters, a hyphen, one digit."""
    if p == "":
        return True
    pose, sep, tint = p.partition("-")
    return (
        sep == "-"
        and 1 <= len(pose) <= 16
        and all("a" <= c <= "z" for c in pose)
        and len(tint) == 1
        and "0" <= tint <= "9"
    )


def picture_format(data: bytes) -> bool:
    """Whether data starts like a JPEG, PNG or WebP image."""
    return (
        data[:3] == b"\xff\xd8\xff"
        or data[:8] == b"\x89PNG\r\n\x1a\n"
        or (len(data) >= 12 and data[:4] == b"RIFF" and data[8:12] == b"WEBP")
    )


@dataclass(frozen=True, slots=True)
class Profile(Body):
    """A contact's display name and picture (§5.5); at most one of portrait and picture is set."""

    TYPE: ClassVar[MsgType] = MsgType.PROFILE
    version: int
    name: str
    portrait: str
    picture: bytes

    def to_body(self) -> dict[int, Any]:
        return {0: self.version, 1: self.name, 2: self.portrait, 3: self.picture}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 4, "PROFILE")
        portrait = _text(body[2], "portrait", 0, 18)
        if not valid_portrait(portrait):
            raise WireError("portrait: expected empty or <pose>-<digit>")
        picture = _bytes(body[3], "picture")
        if len(picture) not in (0, PICTURE_HASH_LEN):
            raise WireError(f"picture: expected empty or {PICTURE_HASH_LEN} bytes")
        if portrait and picture:
            raise WireError("portrait and picture are not both set")
        return cls(_uint(body[0], "version"), _display_name(body[1]), portrait, picture)


@dataclass(frozen=True, slots=True)
class PictureGet(Body):
    TYPE: ClassVar[MsgType] = MsgType.PICTURE_GET
    picture: bytes

    def to_body(self) -> dict[int, Any]:
        return {0: self.picture}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "PICTURE_GET")
        return cls(_bytes(body[0], "picture", PICTURE_HASH_LEN))


@dataclass(frozen=True, slots=True)
class Picture(Body):
    TYPE: ClassVar[MsgType] = MsgType.PICTURE
    data: bytes

    def __repr__(self) -> str:  # the picture's bytes stay out of logs
        return f"Picture(len={len(self.data)})"

    def to_body(self) -> dict[int, Any]:
        return {0: self.data}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "PICTURE")
        data = _bytes(body[0], "data", max_len=MAX_PICTURE)
        if not data:
            raise WireError("data: empty")
        if not picture_format(data):
            raise WireError("data: expected a JPEG, PNG or WebP image")
        return cls(data)


# Chat 0.3.0: the conversation log (spec §5.6). Every event carries the sender's Lamport counter
# for this conversation; a target is a TEXT or STICKER envelope id, or a FILE_OFFER file_id.


@dataclass(frozen=True, slots=True)
class Text(Body):
    TYPE: ClassVar[MsgType] = MsgType.TEXT
    text: str
    sent_at_ms: int
    reply_to: bytes  # b"" = not a reply
    lamport: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.text, 1: self.sent_at_ms, 2: self.reply_to, 3: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 4, "TEXT")
        return cls(
            _text(body[0], "text", 1, MAX_TEXT),
            _uint(body[1], "sent_at_ms"),
            _reply_to(body[2]),
            _lamport(body[3]),
        )


@dataclass(frozen=True, slots=True)
class React(Body):
    TYPE: ClassVar[MsgType] = MsgType.REACT
    target: bytes
    emoji: str  # "" = remove this sender's reaction
    lamport: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.target, 1: self.emoji, 2: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 3, "REACT")
        return cls(_bytes(body[0], "target", ID_LEN), _emoji(body[1]), _lamport(body[2]))


@dataclass(frozen=True, slots=True)
class Edit(Body):
    TYPE: ClassVar[MsgType] = MsgType.EDIT
    target: bytes
    text: str
    lamport: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.target, 1: self.text, 2: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 3, "EDIT")
        target = _bytes(body[0], "target", ID_LEN)
        return cls(target, _text(body[1], "text", 1, MAX_TEXT), _lamport(body[2]))


@dataclass(frozen=True, slots=True)
class Delete(Body):
    TYPE: ClassVar[MsgType] = MsgType.DELETE
    target: bytes
    lamport: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.target, 1: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 2, "DELETE")
        return cls(_bytes(body[0], "target", ID_LEN), _lamport(body[1]))


@dataclass(frozen=True, slots=True)
class Read(Body):
    TYPE: ClassVar[MsgType] = MsgType.READ
    lamport: int  # the reader has read everything up to this point of the conversation

    def to_body(self) -> dict[int, Any]:
        return {0: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 1, "READ")
        return cls(_lamport(body[0]))


@dataclass(frozen=True, slots=True)
class Sticker(Body):
    TYPE: ClassVar[MsgType] = MsgType.STICKER
    pack: int  # 0 = the built-in pack
    index: int
    reply_to: bytes
    sent_at_ms: int
    lamport: int

    def to_body(self) -> dict[int, Any]:
        return {0: self.pack, 1: self.index, 2: self.reply_to, 3: self.sent_at_ms, 4: self.lamport}

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 5, "STICKER")
        pack, index = _uint(body[0], "pack"), _uint(body[1], "index")
        if pack > MAX_STICKER or index > MAX_STICKER:
            raise WireError(f"pack, index: at most {MAX_STICKER}")
        return cls(pack, index, _reply_to(body[2]), _uint(body[3], "sent_at_ms"), _lamport(body[4]))


# Files 0.3.0 (spec §5.7): what kind of file an offer says it is.
KIND_FILE, KIND_IMAGE, KIND_VOICE, KIND_VIDEO = 0, 1, 2, 3
MAX_MIME = 127
MAX_THUMB = 8192
MAX_DURATION_MS = 86_400_000
_MIME = re.compile(r"[a-z0-9+.-]+/[a-z0-9+.-]+")


def valid_mime(mime: str) -> bool:
    """§5 FILE_OFFER (0.3) mime: empty, or 3-127 bytes type/subtype of lowercase ASCII letters,
    digits and + - ."""
    return mime == "" or (3 <= len(mime.encode()) <= MAX_MIME and _MIME.fullmatch(mime) is not None)


@dataclass(frozen=True, slots=True)
class FileOffer3(FileOffer):
    """FILE_OFFER on /beluga/filex/0.3.0: the 0.2.0 offer and hints about what the file is."""

    TYPE: ClassVar[MsgType] = MsgType.FILE_OFFER_3
    kind: int = KIND_FILE
    mime: str = ""
    duration_ms: int = 0
    thumb: bytes = b""

    def to_body(self) -> dict[int, Any]:
        return {
            0: self.file_id,
            1: self.name,
            2: self.size,
            3: self.chunk_size,
            4: self.blake3,
            5: self.kind,
            6: self.mime,
            7: self.duration_ms,
            8: self.thumb,
        }

    @classmethod
    def from_body(cls, body: dict[int, Any]) -> Self:
        _keys(body, 9, "FILE_OFFER (0.3)")
        base = FileOffer.from_body({k: body[k] for k in range(5)})
        kind = _uint(body[5], "kind")
        if kind > KIND_VIDEO:
            raise WireError("kind: outside 0..3")
        mime = _text(body[6], "mime", 0, MAX_MIME)
        if not valid_mime(mime):
            raise WireError("mime: expected empty or type/subtype")
        duration = _uint(body[7], "duration_ms")
        if duration > MAX_DURATION_MS:
            raise WireError(f"duration_ms: above {MAX_DURATION_MS}")
        thumb = _bytes(body[8], "thumb", max_len=MAX_THUMB)
        if thumb and not picture_format(thumb):
            raise WireError("thumb: expected a JPEG, PNG or WebP image")
        return cls(
            base.file_id,
            base.name,
            base.size,
            base.chunk_size,
            base.blake3,
            kind,
            mime,
            duration,
            thumb,
        )


BODIES: dict[int, type[Body]] = {
    c.TYPE: c
    for c in (
        Ping,
        Pong,
        InviteRedeem,
        InviteResult,
        ChatMsg,
        ChatAck,
        Hints,
        Text,
        React,
        Edit,
        Delete,
        Read,
        Sticker,
        FileOffer,
        FileOffer3,
        FileAccept,
        ChunkReq,
        Chunk,
        FileDone,
        ShareWalk,
        ShareStat,
        ShareReaddir,
        ShareEntries,
        ShareRead,
        ShareError,
        Profile,
        PictureGet,
        Picture,
    )
}


def parse_body(env: Envelope) -> Body:
    """Decode an envelope's body into its typed form; unknown types raise WireError."""
    cls = BODIES.get(env.t)
    if cls is None:
        raise WireError(f"unknown message type {env.t}")
    return cls.from_body(env.body)


def expect[B: Body](env: Envelope, cls: type[B]) -> B:
    if env.t != cls.TYPE:
        raise WireError(f"expected {cls.TYPE.name}, got type {env.t}")
    return cls.from_body(env.body)
