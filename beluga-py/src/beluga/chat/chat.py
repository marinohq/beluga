"""Chat protocol (spec/app-protocol.md §5.2, §5.6): messages and events, each answered by
CHAT_ACK."""

from __future__ import annotations

import asyncio
import hmac
import time
from collections.abc import Awaitable, Callable

from beluga.session import SecureStream
from beluga.wire import WireError
from beluga.wire.bodies import Body, ChatAck, ChatMsg, Hints, expect, parse_body
from beluga.wire.types import MsgType

ACK_TIMEOUT = 15.0


def now_ms() -> int:
    return time.time_ns() // 1_000_000


async def send_hints(stream: SecureStream, hints: tuple[str, ...]) -> None:
    """Tell the contact where this node is now: the first message on every chat stream a node
    opens (§5.2). No reply."""
    if hints:
        await stream.send_message(Hints(hints[:16]).envelope())


async def send_with_id(stream: SecureStream, mid: bytes, msg: Body) -> None:
    """Send a message or event under a fixed envelope ID and wait for its ACK: a retry of a
    pending one reuses its ID, so the receiver records it once (§5.2)."""
    env = msg.envelope(mid)
    type(msg).from_body(env.body)  # the limits the receiver will enforce
    await stream.send_message(env)
    async with asyncio.timeout(ACK_TIMEOUT):
        ack = expect(await stream.recv_message(), ChatAck)
    if not hmac.compare_digest(ack.acked_id, env.id):
        raise WireError("ack for a different message")


async def send(stream: SecureStream, text: str) -> tuple[bytes, ChatMsg]:
    """Send one message and wait for its ack. Returns (message id, body)."""
    msg = ChatMsg(text, now_ms())
    env = msg.envelope()
    ChatMsg.from_body(env.body)  # enforce the same limits the receiver will
    await stream.send_message(env)
    async with asyncio.timeout(ACK_TIMEOUT):
        ack = expect(await stream.recv_message(), ChatAck)
    if not hmac.compare_digest(ack.acked_id, env.id):
        raise WireError("ack for a different message")
    return env.id, msg


# What a 0.3.0 stream carries after HINTS (§5.6). CHAT_MSG is 0.2.0's and closes it.
LOG_TYPES = frozenset(
    {MsgType.TEXT, MsgType.REACT, MsgType.EDIT, MsgType.DELETE, MsgType.READ, MsgType.STICKER}
)


async def serve_log(
    stream: SecureStream,
    log: bool,
    on_body: Callable[[bytes, Body], Awaitable[None]],
    on_hints: Callable[[tuple[str, ...]], None] | None = None,
) -> None:
    """Receive messages and events until the peer closes the stream, ACKing each after `on_body`
    returns (if it raises, no ACK: the sender sends it again). A 0.2.0 stream (`log` False)
    carries CHAT_MSG, a 0.3.0 one the conversation log's types; anything else closes it. A HINTS
    message may come first."""
    first = True
    while True:
        try:
            env = await stream.recv_message()
        except asyncio.IncompleteReadError:
            return
        if first and env.t == Hints.TYPE:
            first = False
            hints = Hints.from_body(env.body).hints
            if on_hints is not None:
                on_hints(hints)
            continue
        first = False
        if (env.t in LOG_TYPES) != log or (not log and env.t != MsgType.CHAT_MSG):
            raise WireError(f"message type {env.t} on this version")
        await on_body(env.id, parse_body(env))
        await stream.send_message(ChatAck(env.id).envelope())


async def serve(
    stream: SecureStream,
    on_message: Callable[[bytes, ChatMsg], Awaitable[None]],
    on_hints: Callable[[tuple[str, ...]], None] | None = None,
) -> None:
    """Receive messages until the peer closes the stream. A HINTS message may come first."""
    first = True
    while True:
        try:
            env = await stream.recv_message()
        except asyncio.IncompleteReadError:
            return
        if first and env.t == Hints.TYPE:
            first = False
            hints = Hints.from_body(env.body).hints
            if on_hints is not None:
                on_hints(hints)
            continue
        first = False
        msg = expect(env, ChatMsg)
        await on_message(env.id, msg)
        await stream.send_message(ChatAck(env.id).envelope())
