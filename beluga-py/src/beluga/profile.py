"""Profiles between contacts (spec/app-protocol.md §5.5): the PROFILE exchange on a stream and
the checks a received picture must pass before it is stored. This prototype has no image library,
so it only passes on pictures; making one from a photo is the Go node's."""

from __future__ import annotations

import asyncio
import hmac
import struct
from collections.abc import Callable

import blake3

from beluga.session import SecureStream
from beluga.wire import WireError
from beluga.wire.bodies import MAX_PICTURE, Picture, PictureGet, Profile, expect, picture_format

MAX_RECEIVED = 512  # a received picture's largest width and height


class PictureError(Exception):
    """A picture that doesn't match its hash, or fails `check`."""


def dimensions(data: bytes) -> tuple[int, int]:
    """Width and height from a JPEG, PNG or WebP header, without decoding the image."""
    if data[:8] == b"\x89PNG\r\n\x1a\n":
        if len(data) < 24 or data[12:16] != b"IHDR":
            raise PictureError("png header")
        w, h = struct.unpack(">II", data[16:24])
        return w, h
    if data[:4] == b"RIFF":
        return _webp(data)
    if data[:2] == b"\xff\xd8":
        return _jpeg(data)
    raise PictureError("format")


def _webp(d: bytes) -> tuple[int, int]:
    if len(d) < 30:
        raise PictureError("webp header")
    kind = d[12:16]
    if kind == b"VP8X":
        return 1 + int.from_bytes(d[24:27], "little"), 1 + int.from_bytes(d[27:30], "little")
    if kind == b"VP8L":
        if d[20] != 0x2F:
            raise PictureError("webp lossless header")
        b = int.from_bytes(d[21:25], "little")
        return 1 + (b & 0x3FFF), 1 + (b >> 14 & 0x3FFF)
    if kind == b"VP8 ":
        if d[23:26] != b"\x9d\x01\x2a":
            raise PictureError("webp lossy header")
        w, h = struct.unpack("<HH", d[26:30])
        return w & 0x3FFF, h & 0x3FFF
    raise PictureError("webp chunk")


def _jpeg(d: bytes) -> tuple[int, int]:
    """Walk the JPEG segments to the first start-of-frame marker."""
    i = 2
    while i + 4 <= len(d):
        if d[i] != 0xFF:
            raise PictureError("jpeg marker")
        marker = d[i + 1]
        if marker in (0xD8, 0x01) or 0xD0 <= marker <= 0xD7:
            i += 2
            continue
        (seg,) = struct.unpack(">H", d[i + 2 : i + 4])
        if 0xC0 <= marker <= 0xCF and marker not in (0xC4, 0xC8, 0xCC):
            if i + 9 > len(d):
                break
            h, w = struct.unpack(">HH", d[i + 5 : i + 9])
            return w, h
        i += 2 + seg
    raise PictureError("jpeg frame")


def check(data: bytes) -> None:
    """Raise PictureError unless `data` is a picture a contact may send (§5.5)."""
    if not data or len(data) > MAX_PICTURE or not picture_format(data):
        raise PictureError("size or format")
    w, h = dimensions(data)
    if not (1 <= w <= MAX_RECEIVED and 1 <= h <= MAX_RECEIVED):
        raise PictureError("dimensions")


async def send(stream: SecureStream, p: Profile, picture: Callable[[], bytes | None]) -> None:
    """Write PROFILE on a stream this node opened; answer one PICTURE_GET for its picture."""
    await stream.send_message(p.envelope())
    if not p.picture:
        return
    try:
        env = await stream.recv_message()
    except asyncio.IncompleteReadError, ConnectionError:
        return  # it has the picture already
    get = expect(env, PictureGet)
    data = picture()
    if get.picture != p.picture or not data:
        raise WireError("asked for another picture")
    await stream.send_message(Picture(data).envelope())


async def receive(
    stream: SecureStream, need: Callable[[Profile], bool]
) -> tuple[Profile, bytes | None]:
    """Read a contact's PROFILE; fetch its picture when `need` says so, checked against the hash."""
    p = expect(await stream.recv_message(), Profile)
    if not p.picture or not need(p):
        return p, None
    await stream.send_message(PictureGet(p.picture).envelope())
    pic = expect(await stream.recv_message(), Picture)
    if not hmac.compare_digest(blake3.blake3(pic.data).digest(), p.picture):
        raise PictureError("hash")
    check(pic.data)
    return p, pic.data
