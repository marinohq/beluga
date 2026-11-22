"""TCP transport on asyncio streams. Addresses are `host:port` (`[v6]:port` for IPv6)."""

from __future__ import annotations

import asyncio
import contextlib
import socket
from collections.abc import Awaitable, Callable

DIAL_TIMEOUT = 10.0


class AddrError(ValueError):
    """Not a host:port address."""


def split_addr(addr: str) -> tuple[str, int]:
    host, sep, port = addr.rpartition(":")
    if not sep or not host or not port.isdigit():
        raise AddrError("expected host:port")
    host = host.removeprefix("[").removesuffix("]")
    p = int(port)
    if not 0 <= p <= 65535:
        raise AddrError("port out of range")
    return host, p


def join_addr(host: str, port: int) -> str:
    return f"[{host}]:{port}" if ":" in host else f"{host}:{port}"


class TcpConn:
    __slots__ = ("_reader", "_writer")

    def __init__(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        self._reader = reader
        self._writer = writer

    async def readexactly(self, n: int, /) -> bytes:
        return await self._reader.readexactly(n)

    async def write(self, data: bytes) -> None:
        self._writer.write(data)
        await self._writer.drain()

    async def close(self) -> None:
        self._writer.close()
        with contextlib.suppress(ConnectionError, OSError):
            await self._writer.wait_closed()

    @property
    def remote_addr(self) -> str:
        peer = self._writer.get_extra_info("peername")
        return join_addr(peer[0], peer[1]) if peer else "?"


async def dial(addr: str) -> TcpConn:
    host, port = split_addr(addr)
    async with asyncio.timeout(DIAL_TIMEOUT):
        reader, writer = await asyncio.open_connection(host, port)
    return TcpConn(reader, writer)


async def listen(addr: str, handler: Callable[[TcpConn], Awaitable[None]]) -> asyncio.Server:
    """Serve `handler` per connection. asyncio owns the per-connection tasks."""
    host, port = split_addr(addr)

    async def on_conn(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        conn = TcpConn(reader, writer)
        try:
            await handler(conn)
        finally:
            await conn.close()

    # SO_REUSEPORT: the node also dials from this port (relay attach, hole punching), so the NAT
    # maps those connections to the public port that contacts are told to punch to.
    return await asyncio.start_server(on_conn, host, port, reuse_port=True)


def bound_port(server: asyncio.Server) -> int:
    return int(server.sockets[0].getsockname()[1])


def primary_ip() -> str:
    """Best-guess LAN address for invite hints. UDP connect() sends no packets."""
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        try:
            s.connect(("192.0.2.1", 9))  # TEST-NET-1, never routed to a real host
            return str(s.getsockname()[0])
        except OSError:
            return "127.0.0.1"
