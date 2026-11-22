"""The node's two relay roles (spec/py-transport.md, "Contact relay").

RelayService runs on a contact who relays (`beluga run --relay contacts`). Attachments run on a
node behind a NAT (`--behind-nat`): it keeps attach streams to up to two contacts who relay, and
answers their RELAY_INCOMING.
"""

from __future__ import annotations

import asyncio
import contextlib
import logging
import secrets
from collections.abc import Awaitable, Callable
from dataclasses import dataclass, field

from beluga.nat.relay import (
    ACCEPT_TIMEOUT,
    KEEPALIVE,
    NO_ANSWER,
    NOT_ALLOWED,
    NOT_ATTACHED,
    RELAY_ACCEPT,
    RELAY_ATTACH,
    RELAY_CONNECT,
    RELAY_ERROR,
    RELAY_INCOMING,
    RELAY_OK,
    Pipe,
    RelayHint,
    msg,
    parse_connect,
    parse_ok,
    parse_token,
    splice,
)
from beluga.session import SecureStream, short_pub
from beluga.store import Contact
from beluga.wire import WireError
from beluga.wire.bodies import Ping, Pong

log = logging.getLogger(__name__)

MAX_ATTACHED = 2
ATTACH_CHECK = 30.0
STEP = 15.0


@dataclass
class RelayService:
    """Splices dialers to attached contacts. Only contacts get here (the node authorizes)."""

    is_contact: Callable[[bytes], bool]
    attached: dict[bytes, SecureStream] = field(default_factory=dict)
    pending: dict[bytes, asyncio.Future[tuple[SecureStream, asyncio.Event]]] = field(
        default_factory=dict
    )

    async def serve(self, stream: SecureStream) -> None:
        async with asyncio.timeout(STEP):
            first = await stream.recv_message()
        if first.t == RELAY_ATTACH:
            await self._attach(stream)
        elif first.t == RELAY_CONNECT:
            await self._connect(stream, parse_connect(first))
        elif first.t == RELAY_ACCEPT:
            await self._accept(stream, parse_token(first, RELAY_ACCEPT))
        else:
            raise WireError(f"relay: unexpected first message {first.t}")

    async def _attach(self, stream: SecureStream) -> None:
        peer = stream.peer_pub
        old = self.attached.get(peer)
        self.attached[peer] = stream
        if old is not None:
            await old.close()
        await stream.send_message(msg(RELAY_OK, {0: stream.remote_addr}))
        log.debug("contact %s attached", short_pub(peer))
        try:
            while True:  # keepalives until the node goes away
                env = await stream.recv_message()
                if env.t == Ping.TYPE:
                    await stream.send_message(Pong(Ping.from_body(env.body).nonce).envelope())
        finally:
            if self.attached.get(peer) is stream:
                del self.attached[peer]

    async def _connect(self, dialer: SecureStream, target: bytes) -> None:
        if not self.is_contact(target):
            await dialer.send_message(msg(RELAY_ERROR, {0: NOT_ALLOWED}))
            return
        attach = self.attached.get(target)
        if attach is None:
            await dialer.send_message(msg(RELAY_ERROR, {0: NOT_ATTACHED}))
            return
        token = secrets.token_bytes(16)
        fut: asyncio.Future[tuple[SecureStream, asyncio.Event]] = (
            asyncio.get_running_loop().create_future()
        )
        self.pending[token] = fut
        try:
            await attach.send_message(msg(RELAY_INCOMING, {0: token}))
            async with asyncio.timeout(ACCEPT_TIMEOUT):
                other, done = await fut
        except TimeoutError:
            await dialer.send_message(msg(RELAY_ERROR, {0: NO_ANSWER}))
            return
        finally:
            self.pending.pop(token, None)
        try:
            await dialer.send_message(msg(RELAY_OK, {0: ""}))
            await splice(dialer, other)
        finally:
            done.set()

    async def _accept(self, stream: SecureStream, token: bytes) -> None:
        fut = self.pending.get(token)
        if fut is None or fut.done():
            return  # unknown or late token: just close
        await stream.send_message(msg(RELAY_OK, {0: ""}))
        done = asyncio.Event()
        fut.set_result((stream, done))
        await done.wait()  # the CONNECT side runs the splice and closes both streams


Dial = Callable[[str, bytes], Awaitable[SecureStream]]  # (addr, relay pub) -> relay stream
Inbound = Callable[[Pipe], Awaitable[None]]  # serve a relayed connection as if it came in over TCP


@dataclass
class Attachments:
    """Keeps attach streams to contacts who relay, while this node is behind a NAT."""

    contacts: Callable[[], list[Contact]]
    dial: Dial
    inbound: Inbound
    # Dials the attach stream itself: from the listen port, so the relay observes that port's
    # public mapping, which hole punching needs. Defaults to dial.
    attach_dial: Dial | None = None
    held: dict[bytes, tuple[RelayHint, str]] = field(
        default_factory=dict
    )  # pub -> (hint, observed)
    _retry_at: dict[bytes, float] = field(default_factory=dict)
    _tasks: set[asyncio.Task[None]] = field(default_factory=set)
    kick: asyncio.Event = field(default_factory=asyncio.Event)

    def hints(self) -> list[str]:
        return [str(h) for h, _ in self.held.values()]

    def observed(self) -> list[str]:
        return sorted({o for _, o in self.held.values() if o})

    def _spawn(self, coro: Awaitable[None]) -> None:
        t = asyncio.ensure_future(coro)
        self._tasks.add(t)
        t.add_done_callback(self._tasks.discard)

    async def run(self) -> None:
        """Try contacts now, when kicked (a contact was added), and every 30 s."""
        loop = asyncio.get_running_loop()
        while True:
            now = loop.time()
            for c in self.contacts():
                if len(self.held) >= MAX_ATTACHED:
                    break
                if c.pub in self.held or self._retry_at.get(c.pub, 0) > now:
                    continue
                if not await self._attach(c):
                    self._retry_at[c.pub] = now + 300
            self.kick.clear()
            with contextlib.suppress(TimeoutError):
                async with asyncio.timeout(ATTACH_CHECK):
                    await self.kick.wait()

    async def _attach(self, c: Contact) -> bool:
        for addr in c.hints:
            if addr.startswith(("/", "bt:", "relay:")):
                continue
            try:
                stream = await (self.attach_dial or self.dial)(addr, c.pub)
                await stream.send_message(msg(RELAY_ATTACH))
                async with asyncio.timeout(STEP):
                    observed = parse_ok(await stream.recv_message())
            except Exception as e:
                log.debug("attach to %s failed: %s", short_pub(c.pub), type(e).__name__)
                continue
            self.held[c.pub] = (RelayHint(c.pub, addr), observed)
            log.debug("attached to relay %s", short_pub(c.pub))
            self._spawn(self._hold(c.pub, addr, stream))
            return True
        return False

    async def _hold(self, relay: bytes, addr: str, stream: SecureStream) -> None:
        async def keepalive() -> None:
            n = 0
            while True:
                await asyncio.sleep(KEEPALIVE)
                n += 1
                await stream.send_message(Ping(n).envelope())

        ka = asyncio.ensure_future(keepalive())
        try:
            while True:
                env = await stream.recv_message()
                if env.t == RELAY_INCOMING:
                    self._spawn(self._answer(relay, addr, parse_token(env, RELAY_INCOMING)))
        except (WireError, OSError, asyncio.IncompleteReadError, ConnectionError) as e:
            log.debug("attach stream to %s ended: %s", short_pub(relay), type(e).__name__)
        finally:
            ka.cancel()
            self.held.pop(relay, None)
            await stream.close()
            self.kick.set()  # find another relay

    async def _answer(self, relay: bytes, addr: str, token: bytes) -> None:
        try:
            stream = await self.dial(addr, relay)
            await stream.send_message(msg(RELAY_ACCEPT, {0: token}))
            async with asyncio.timeout(STEP):
                parse_ok(await stream.recv_message())
        except Exception as e:
            log.debug("relay answer failed: %s", type(e).__name__)
            return
        await self.inbound(Pipe(stream))

    async def close(self) -> None:
        for t in list(self._tasks):
            t.cancel()
        await asyncio.gather(*self._tasks, return_exceptions=True)


async def connect_via(dial: Dial, hint: RelayHint, target: bytes) -> Pipe:
    """Ask the relay in `hint` for a spliced stream to `target`."""
    stream = await dial(hint.addr, hint.relay_pub)
    try:
        await stream.send_message(msg(RELAY_CONNECT, {0: target}))
        async with asyncio.timeout(ACCEPT_TIMEOUT + STEP):
            parse_ok(await stream.recv_message())
    except BaseException:
        await stream.close()
        raise
    return Pipe(stream)
