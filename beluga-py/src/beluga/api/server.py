"""Local JSON-RPC 2.0 API over a unix socket (spec/local-api.md)."""

from __future__ import annotations

import asyncio
import base64
import contextlib
import json
import logging
import os
from collections.abc import Awaitable, Callable
from pathlib import Path
from typing import Any

from beluga.node import FileGoneError, Node, NodeError

log = logging.getLogger(__name__)

MAX_LINE = 1 << 20
MAX_SOCKET_PATH = 104  # sun_path is 104 bytes on BSD/macOS, 108 on Linux (with NUL)
PARSE_ERROR, INVALID_REQUEST, METHOD_NOT_FOUND, INVALID_PARAMS, NODE_ERROR, FILE_GONE = (
    -32700,
    -32600,
    -32601,
    -32602,
    1,
    2,
)
# One chat.history answer holds at most this many messages and bytes of them, so that it always
# fits in MAX_LINE (one message can't exceed the rest: 16 KiB of text, at most 6 bytes per byte).
MAX_HISTORY, MAX_HISTORY_BYTES = 1000, 900 << 10
MAX_SEARCH, MAX_QUERY = 200, 256  # chat.search: messages, bytes
TTL_MIN, TTL_MAX = 60, 30 * 86_400


class RpcError(Exception):
    def __init__(self, code: int, message: str) -> None:
        super().__init__(message)
        self.code = code


def _text(key: str, v: str) -> str:
    """JSON can hold half a surrogate pair, which is no text and can't be stored or sent."""
    if not v.isascii():
        try:
            v.encode()
        except UnicodeEncodeError as e:
            raise RpcError(INVALID_PARAMS, f"{key}: not valid Unicode") from e
    return v


def _str(
    params: dict[str, Any], key: str, *, required: bool = True, local_path: bool = False
) -> str:
    v = params.get(key)
    if v is None and not required:
        return ""
    if not isinstance(v, str) or (required and not v):
        raise RpcError(INVALID_PARAMS, f"{key}: expected a non-empty string")
    return v if local_path else _text(key, v)  # a path on this device is bytes, whatever they are


Handler = Callable[[Node, dict[str, Any]], Awaitable[Any]]


async def _info(node: Node, _: dict[str, Any]) -> Any:
    return node.info()


async def _invite(node: Node, p: dict[str, Any]) -> Any:
    ttl = p.get("ttl_s", 86_400)
    if not isinstance(ttl, int) or isinstance(ttl, bool) or not TTL_MIN <= ttl <= TTL_MAX:
        raise RpcError(INVALID_PARAMS, f"ttl_s: expected {TTL_MIN}..{TTL_MAX}")
    max_hints = p.get("max_hints", 0)
    if p.get("max_hints") is not None and (
        not isinstance(max_hints, int) or isinstance(max_hints, bool) or not 1 <= max_hints <= 16
    ):
        raise RpcError(INVALID_PARAMS, "max_hints: expected 1..16")
    return {"uri": node.create_invite(ttl, max_hints or 0)}


async def _contact_add(node: Node, p: dict[str, Any]) -> Any:
    c = await node.add_contact(_str(p, "uri"), _str(p, "name", required=False))
    return node.view(c)


async def _contact_list(node: Node, _: dict[str, Any]) -> Any:
    return {"contacts": [node.view(c) for c in node.store.contacts()]}


async def _contact_safety(node: Node, p: dict[str, Any]) -> Any:
    return node.safety(_str(p, "contact"))


async def _contact_remove(node: Node, p: dict[str, Any]) -> Any:
    return node.remove_contact(_str(p, "contact"))


async def _contact_verify(node: Node, p: dict[str, Any]) -> Any:
    verified = p.get("verified")
    if not isinstance(verified, bool):
        raise RpcError(INVALID_PARAMS, "verified: expected a boolean")
    return node.view(node.verify(_str(p, "contact"), verified))


async def _contact_rename(node: Node, p: dict[str, Any]) -> Any:
    return node.view(node.rename(_str(p, "contact"), _str(p, "name")))


async def _nearby_get(node: Node, _: dict[str, Any]) -> Any:
    return node.nearby()


async def _nearby_set(node: Node, p: dict[str, Any]) -> Any:
    on = p.get("on")
    if not isinstance(on, bool):
        raise RpcError(INVALID_PARAMS, "on: expected a boolean")
    return await node.set_nearby(on)


def _uint(v: Any, what: str) -> int:
    if not isinstance(v, int) or isinstance(v, bool) or v < 0:
        raise RpcError(INVALID_PARAMS, f"{what}: expected a number")
    return v


async def _chat_send(node: Node, p: dict[str, Any]) -> Any:
    contact, text, st = _str(p, "contact"), _str(p, "text", required=False), p.get("sticker")
    sticker: tuple[int, int] | None = None
    if st is not None and text:
        raise RpcError(INVALID_PARAMS, "text or sticker, not both")
    if st is not None:
        if not isinstance(st, dict) or "pack" not in st or "index" not in st:
            raise RpcError(INVALID_PARAMS, "sticker: expected {pack, index}")
        sticker = (_uint(st["pack"], "pack"), _uint(st["index"], "index"))
    elif not text:
        raise RpcError(INVALID_PARAMS, "text: expected a non-empty string")
    reply_to = b""
    if raw := _str(p, "reply_to", required=False):
        try:
            reply_to = bytes.fromhex(raw)
        except ValueError:
            reply_to = b""
        if len(reply_to) != 16:
            raise RpcError(INVALID_PARAMS, "reply_to: expected a message id")
    m = await node.send_chat(contact, text, reply_to=reply_to, sticker=sticker)
    return m.public()


async def _chat_react(node: Node, p: dict[str, Any]) -> Any:
    emoji = p.get("emoji")
    if not isinstance(emoji, str):
        raise RpcError(INVALID_PARAMS, 'emoji: expected a string ("" removes the reaction)')
    return node.react(_str(p, "contact"), _str(p, "id"), emoji).public()


async def _chat_edit(node: Node, p: dict[str, Any]) -> Any:
    return node.edit(_str(p, "contact"), _str(p, "id"), _str(p, "text")).public()


async def _receipts_get(node: Node, _: dict[str, Any]) -> Any:
    return {"on": node.receipts}


async def _receipts_set(node: Node, p: dict[str, Any]) -> Any:
    on = p.get("on")
    if not isinstance(on, bool):
        raise RpcError(INVALID_PARAMS, "on: expected a boolean")
    return node.set_receipts(on)


async def _chat_history(node: Node, p: dict[str, Any]) -> Any:
    limit = p.get("limit", MAX_HISTORY)
    if not isinstance(limit, int) or isinstance(limit, bool) or not 1 <= limit <= MAX_HISTORY:
        raise RpcError(INVALID_PARAMS, f"limit: expected 1..{MAX_HISTORY}")
    try:
        before = bytes.fromhex(_str(p, "before", required=False)) or None
    except ValueError as e:
        raise RpcError(INVALID_PARAMS, "before: expected a message id") from e
    ms, more = node.history_page(_str(p, "contact"), before, limit, MAX_HISTORY_BYTES)
    return {"messages": ms, "more": more}


async def _chat_read(node: Node, p: dict[str, Any]) -> Any:
    return node.read_chat(_str(p, "contact"), _str(p, "id", required=False))


async def _chat_delete(node: Node, p: dict[str, Any]) -> Any:
    who = _str(p, "for", required=False) or "me"
    if who == "me":
        return node.delete_message(_str(p, "contact"), _str(p, "id"))
    if who == "both":
        return node.delete_for_both(_str(p, "contact"), _str(p, "id")).public()
    raise RpcError(INVALID_PARAMS, 'for: expected "me" or "both"')


async def _chat_search(node: Node, p: dict[str, Any]) -> Any:
    query, limit = _str(p, "query"), p.get("limit", 50)
    if len(query.encode()) > MAX_QUERY:
        raise RpcError(INVALID_PARAMS, f"query: expected 1..{MAX_QUERY} bytes")
    if not isinstance(limit, int) or isinstance(limit, bool) or not 1 <= limit <= MAX_SEARCH:
        raise RpcError(INVALID_PARAMS, f"limit: expected 1..{MAX_SEARCH}")
    ms, more = node.search(_str(p, "contact", required=False), query, limit, MAX_HISTORY_BYTES)
    return {"messages": ms, "more": more}


_MEDIA_NAMES = (".jpg", ".jpeg", ".jfif", ".png", ".webp", ".mp4", ".m4v", ".mov", ".3gp")


def _looks_like_media(path: Path) -> bool:
    """A photo or a video the Go node would clean, by its name or its first bytes."""
    if path.suffix.lower() in _MEDIA_NAMES:
        return True
    try:
        if not path.is_file():  # opening a pipe would wait for its writer
            return False
        with path.open("rb") as f:
            head = f.read(12)
    except OSError:
        return False
    return head.startswith((b"\xff\xd8\xff", b"\x89PNG\r\n\x1a\n")) or (
        head[4:8] == b"ftyp" or (head[:4] == b"RIFF" and head[8:] == b"WEBP")
    )


async def _file_send(node: Node, p: dict[str, Any]) -> Any:
    try:
        path = await asyncio.to_thread(Path(_str(p, "path", local_path=True)).expanduser)
    except (ValueError, RuntimeError) as e:  # "~nobody": no such home
        raise RpcError(INVALID_PARAMS, "path: not a path on this device") from e
    kind, dur = _str(p, "kind", required=False), p.get("duration_ms", 0)
    if not isinstance(dur, int) or isinstance(dur, bool) or dur < 0:
        raise RpcError(INVALID_PARAMS, "duration_ms: expected a whole number of milliseconds")
    # This node can't take the hidden details out of a photo: asked to, it must not send it anyway.
    if p.get("clean") is True and await asyncio.to_thread(_looks_like_media, path):
        raise RpcError(
            NODE_ERROR, "this node can't remove where and when a photo was taken; send the original"
        )
    return await node.send_file(_str(p, "contact"), path, kind, dur)


async def _file_retry(node: Node, p: dict[str, Any]) -> Any:
    return await node.retry_file(_str(p, "contact"), _str(p, "id"))


async def _profile_set(node: Node, p: dict[str, Any]) -> Any:
    name = p.get("name")
    if not isinstance(name, str):
        raise RpcError(INVALID_PARAMS, "name: expected a string")
    return {"name": node.set_name(_text("name", name))}


async def _profile_picture(node: Node, p: dict[str, Any]) -> Any:
    portrait, path = p.get("portrait"), p.get("path")
    if (portrait is None) == (path is None):
        raise RpcError(INVALID_PARAMS, "expected portrait or path")
    if path is not None:
        raise RpcError(INVALID_PARAMS, "this node makes no pictures from photos: choose a portrait")
    if not isinstance(portrait, str):
        raise RpcError(INVALID_PARAMS, "portrait: expected a string")
    return node.set_portrait(portrait)


async def _picture_get(node: Node, p: dict[str, Any]) -> Any:
    return {"data": base64.b64encode(node.picture(_str(p, "picture"))).decode()}


async def _file_accept(node: Node, p: dict[str, Any]) -> Any:
    accept = p.get("accept")
    if not isinstance(accept, bool):
        raise RpcError(INVALID_PARAMS, "accept: expected a bool")
    return node.accept_file(_str(p, "transfer"), accept)


async def _share_set(node: Node, p: dict[str, Any]) -> Any:
    path = p.get("path")
    if path is not None and (not isinstance(path, str) or not path):
        raise RpcError(INVALID_PARAMS, "path: expected a non-empty string or null")
    try:
        return await asyncio.to_thread(node.share_set, path)
    except (ValueError, RuntimeError) as e:  # not a path (NUL, half a surrogate pair), "~nobody"
        raise RpcError(INVALID_PARAMS, "path: not a path on this device") from e


async def _share_allow(node: Node, p: dict[str, Any]) -> Any:
    allow = p.get("allow")
    if not isinstance(allow, bool):
        raise RpcError(INVALID_PARAMS, "allow: expected a boolean")
    return node.share_allow(_str(p, "contact"), allow)


async def _share_status(node: Node, _: dict[str, Any]) -> Any:
    return node.share_status()


def _offset(p: dict[str, Any]) -> int:
    off = p.get("offset", 0)
    if not isinstance(off, int) or isinstance(off, bool) or off < 0:
        raise RpcError(INVALID_PARAMS, "offset: expected a non-negative integer")
    return off


async def _share_stat(node: Node, p: dict[str, Any]) -> Any:
    return await node.share_stat(_str(p, "contact"), _str(p, "path", required=False))


async def _share_list(node: Node, p: dict[str, Any]) -> Any:
    return await node.share_list(_str(p, "contact"), _str(p, "path", required=False), _offset(p))


async def _share_get(node: Node, p: dict[str, Any]) -> Any:
    return await node.share_get(_str(p, "contact"), _str(p, "path"))


METHODS: dict[str, Handler] = {
    "node.info": _info,
    "invite.create": _invite,
    "contact.add": _contact_add,
    "contact.list": _contact_list,
    "contact.safety": _contact_safety,
    "contact.verify": _contact_verify,
    "contact.remove": _contact_remove,
    "contact.rename": _contact_rename,
    "nearby.get": _nearby_get,
    "nearby.set": _nearby_set,
    "chat.send": _chat_send,
    "chat.history": _chat_history,
    "chat.read": _chat_read,
    "chat.delete": _chat_delete,
    "chat.react": _chat_react,
    "chat.edit": _chat_edit,
    "receipts.get": _receipts_get,
    "receipts.set": _receipts_set,
    "chat.search": _chat_search,
    "file.send": _file_send,
    "file.retry": _file_retry,
    "file.accept": _file_accept,
    "profile.set": _profile_set,
    "profile.picture": _profile_picture,
    "picture.get": _picture_get,
    "share.set": _share_set,
    "share.allow": _share_allow,
    "share.status": _share_status,
    "share.stat": _share_stat,
    "share.list": _share_list,
    "share.get": _share_get,
}


def _reply(rid: Any, result: Any = None, error: RpcError | None = None) -> bytes:
    msg: dict[str, Any] = {"jsonrpc": "2.0", "id": rid}
    if error is None:
        msg["result"] = result
    else:
        msg["error"] = {"code": error.code, "message": str(error)}
    line = json.dumps(msg, separators=(",", ":")).encode() + b"\n"
    if len(line) > MAX_LINE and error is None:  # a client may close on a longer line
        return _reply(rid, error=RpcError(NODE_ERROR, "the answer is too large"))
    return line


async def _write(writer: asyncio.StreamWriter, data: bytes) -> None:
    writer.write(data)
    await writer.drain()


async def _stream_events(node: Node, writer: asyncio.StreamWriter) -> None:
    async with node.subscribe() as q:
        while not writer.is_closing():
            ev = await q.get()
            note = {"jsonrpc": "2.0", "method": "event", "params": ev}
            await _write(writer, json.dumps(note, separators=(",", ":")).encode() + b"\n")


async def handle(node: Node, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
    try:
        while line := await reader.readline():
            rid: Any = None
            try:
                try:
                    req = json.loads(line)
                except (ValueError, RecursionError) as e:  # RecursionError: nested too deep
                    raise RpcError(PARSE_ERROR, "parse error") from e
                if not isinstance(req, dict) or req.get("jsonrpc") != "2.0":
                    raise RpcError(INVALID_REQUEST, "invalid request")
                rid = req.get("id")
                method, params = req.get("method"), req.get("params", {})
                if not isinstance(method, str) or not isinstance(params, dict):
                    raise RpcError(INVALID_REQUEST, "invalid request")
                if method == "events.subscribe":
                    await _write(writer, _reply(rid, {}))
                    await _stream_events(node, writer)
                    return
                fn = METHODS.get(method)
                if fn is None:
                    raise RpcError(METHOD_NOT_FOUND, f"unknown method {method}")
                try:
                    result = await fn(node, params)
                except NodeError as e:
                    code = FILE_GONE if isinstance(e, FileGoneError) else NODE_ERROR
                    raise RpcError(code, str(e)) from e
                await _write(writer, _reply(rid, result))
            except RpcError as e:
                await _write(writer, _reply(rid, error=e))
    except ValueError, ConnectionError, asyncio.LimitOverrunError:  # line over MAX_LINE
        log.debug("api client dropped")
    finally:
        writer.close()
        with contextlib.suppress(ConnectionError, OSError):
            await writer.wait_closed()


async def serve(node: Node, path: Path) -> asyncio.Server:
    """Listen on `path` with mode 0600. Removes a stale socket file first."""
    if len(os.fsencode(path)) > MAX_SOCKET_PATH:
        raise NodeError(f"socket path longer than {MAX_SOCKET_PATH} bytes; use a shorter --data")
    await asyncio.to_thread(path.unlink, missing_ok=True)
    old = os.umask(0o177)
    try:
        server = await asyncio.start_unix_server(
            lambda r, w: handle(node, r, w), path=str(path), limit=MAX_LINE
        )
    finally:
        os.umask(old)
    os.chmod(path, 0o600)
    return server
