"""Chat protocol (spec/app-protocol.md §5.2): CHAT_MSG answered by CHAT_ACK."""

from __future__ import annotations

import asyncio
import hmac
import time
from collections.abc import Awaitable, Callable

from beluga.session import SecureStream
from beluga.wire import WireError
from beluga.wire.bodies import ChatAck, ChatMsg, Hints, expect

ACK_TIMEOUT = 15.0


def now_ms() -> int:
    return time.time_ns() // 1_000_000


async def send_hints(stream: SecureStream, hints: tuple[str, ...]) -> None:
    """Tell the contact where this node is now: the first message on every chat stream a node
    opens (§5.2). No reply."""
    if hints:
        await stream.send_message(Hints(hints[:16]).envelope())


async def send_with_id(stream: SecureStream, mid: bytes, msg: ChatMsg) -> None:
    """Send a message under a fixed envelope ID and wait for its ACK: a retry of a pending message
    reuses its ID, so the receiver records it once (§5.2)."""
    env = msg.envelope(mid)
    ChatMsg.from_body(env.body)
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
