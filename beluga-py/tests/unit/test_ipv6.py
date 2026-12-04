"""IPv6: the node listens on both families and announces one global IPv6 address, never one
built from the MAC address (ADR 0018 step 2)."""

from __future__ import annotations

import asyncio
import socket

import pytest

from beluga.transport import tcp


@pytest.mark.parametrize(
    ("ip", "ok"),
    [
        ("2a01:4f8:1:2:3a4b:5c6d:7e8f:9a0b", True),  # stable-privacy or temporary
        ("2a01:4f8:1:2:0211:22ff:fe33:4455", False),  # EUI-64: from the MAC
        ("fd12:3456:789a::1", False),  # unique local
        ("fe80::1", False),  # link local
        ("::1", False),
        ("::ffff:192.0.2.1", False),  # IPv4-mapped
        ("2001:db8::1", False),  # documentation
        ("not an address", False),
    ],
)
def test_public_ipv6(ip: str, ok: bool) -> None:
    assert tcp.public_ipv6(ip) is ok


def _free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def _has_v6_loopback() -> bool:
    try:
        with socket.socket(socket.AF_INET6, socket.SOCK_STREAM) as s:
            s.bind(("::1", 0))
    except OSError:
        return False
    return True


@pytest.mark.skipif(not _has_v6_loopback(), reason="no IPv6 loopback here")
async def test_listen_both_families() -> None:
    got: asyncio.Queue[bytes] = asyncio.Queue()

    async def handler(c: tcp.TcpConn) -> None:
        await got.put(await c.readexactly(2))

    port = _free_port()
    server = await tcp.listen(f"0.0.0.0:{port}", handler)
    try:
        assert tcp.listens_v6(server)
        assert tcp.bound_port(server) == port
        for addr in (f"127.0.0.1:{port}", f"[::1]:{port}"):
            c = await tcp.dial(addr)
            await c.write(b"hi")
            assert await asyncio.wait_for(got.get(), 5) == b"hi"
            await c.close()
    finally:
        server.close()
        await server.wait_closed()


async def test_port_zero_stays_ipv4() -> None:
    async def handler(c: tcp.TcpConn) -> None:
        return None

    server = await tcp.listen("0.0.0.0:0", handler)
    try:
        assert not tcp.listens_v6(server)
    finally:
        server.close()
        await server.wait_closed()
