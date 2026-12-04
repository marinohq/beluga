"""TCP hole punching over the contact relay (spec/py-transport.md, "Hole punching"; ADR 0010).

Both peers learn their public address from the relay they are attached to (the attach stream is
dialled from the listen port, so the address the relay sees is that port's NAT mapping). Over a
relayed `/beluga/punch/0.1.0` stream they swap those addresses, the dialer times the round trip,
and both connect to each other from their listen ports at the same moment. When the two SYNs
cross, each NAT has already let the other's packets in: a TCP simultaneous open. This is the
idea of libp2p's DCUtR, on the prototype's own transport.
"""

from __future__ import annotations

import asyncio
import contextlib
import socket
import time
from collections.abc import Iterable
from typing import Any

from beluga.session import PROTO_PUNCH
from beluga.transport.tcp import AddrError, TcpConn, split_ip_addr
from beluga.wire import Envelope, WireError

__all__ = ["PROTO_PUNCH"]
PUNCH_CONNECT, PUNCH_SYNC = 106, 107
MAX_ADDRS = 8
PUNCH_TIMEOUT = 5.0  # how long both sides keep dialling after SYNC
RETRY = 0.25  # pause between connect attempts that fail at once (RST, unreachable)


def connect_msg(addrs: Iterable[str]) -> Envelope:
    out = list(addrs)[:MAX_ADDRS]
    if not out:
        raise WireError("punch: no address to offer")
    return Envelope(t=PUNCH_CONNECT, body={0: out})


def sync_msg() -> Envelope:
    return Envelope(t=PUNCH_SYNC, body={})


def parse_connect(env: Envelope) -> tuple[str, ...]:
    if env.t != PUNCH_CONNECT or set(env.body) != {0}:
        raise WireError("punch: expected PUNCH_CONNECT {0: addrs}")
    addrs: Any = env.body[0]
    if not isinstance(addrs, list) or not 1 <= len(addrs) <= MAX_ADDRS:
        raise WireError(f"punch: 1 to {MAX_ADDRS} addresses")
    for a in addrs:
        if not isinstance(a, str) or len(a.encode()) > 256:
            raise WireError("punch: bad address")
        try:
            split_ip_addr(a)
        except AddrError as e:
            raise WireError(f"punch: {e}") from e
    return tuple(addrs)


def parse_sync(env: Envelope) -> None:
    if env.t != PUNCH_SYNC or env.body:
        raise WireError("punch: expected PUNCH_SYNC {}")


async def dial_from(addr: str, local_port: int, budget: float) -> TcpConn:
    """Connect to addr from local_port (shared with the listener through SO_REUSEPORT), so the
    NAT maps this connection to the same public port the relay saw. Over IPv6 there is usually no
    NAT, only a stateful firewall: the outgoing SYN opens it for the contact's."""
    host, port = split_ip_addr(addr)
    loop = asyncio.get_running_loop()
    v6 = ":" in host
    sock = socket.socket(socket.AF_INET6 if v6 else socket.AF_INET, socket.SOCK_STREAM)
    try:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)
        if v6:  # the IPv6 listener is IPv6-only (asyncio sets it), so this socket is too
            sock.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
            sock.bind(("::", local_port))
        else:
            sock.bind(("0.0.0.0", local_port))  # noqa: S104 - the listen port on every interface
        sock.setblocking(False)
        async with asyncio.timeout(budget):
            await loop.sock_connect(sock, (host, port))
        reader, writer = await asyncio.open_connection(sock=sock)
    except BaseException:
        sock.close()
        raise
    return TcpConn(reader, writer)


async def simultaneous_dial(addrs: tuple[str, ...], local_port: int) -> TcpConn | None:
    """Keep connecting to every address until one succeeds or PUNCH_TIMEOUT passes."""
    deadline = time.monotonic() + PUNCH_TIMEOUT

    async def one(addr: str) -> TcpConn:
        while True:
            left = deadline - time.monotonic()
            if left <= 0:
                raise TimeoutError
            try:
                return await dial_from(addr, local_port, left)
            except OSError:
                await asyncio.sleep(RETRY)  # refused or unreachable: the other side isn't there yet

    tasks = [asyncio.create_task(one(a)) for a in addrs]
    winner: TcpConn | None = None
    try:
        for fut in asyncio.as_completed(tasks):
            with contextlib.suppress(Exception):
                winner = await fut
                return winner
    finally:
        for t in tasks:
            t.cancel()
        for r in await asyncio.gather(*tasks, return_exceptions=True):
            if isinstance(r, TcpConn) and r is not winner:
                await r.close()
    return None


class Borrowed:
    """A punched connection that our listener accepted. Closing it hands it back to the listener's
    handler, which closes the socket."""

    __slots__ = ("_conn", "_released")

    def __init__(self, conn: TcpConn, released: asyncio.Event) -> None:
        self._conn, self._released = conn, released

    async def readexactly(self, n: int, /) -> bytes:
        return await self._conn.readexactly(n)

    async def write(self, data: bytes) -> None:
        await self._conn.write(data)

    async def close(self) -> None:
        self._released.set()

    @property
    def remote_addr(self) -> str:
        return self._conn.remote_addr
