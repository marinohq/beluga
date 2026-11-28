"""QA M3: addresses from invites and contacts are IP addresses; names are never looked up."""

from __future__ import annotations

import asyncio
import socket
from typing import Any

import pytest

from beluga.nat import punch
from beluga.transport import AddrError, dial
from beluga.transport.tcp import is_ip_addr


@pytest.mark.parametrize(
    ("addr", "ok"),
    [
        ("127.0.0.1:7400", True),
        ("192.168.1.20:7400", True),
        ("[fd00::1]:7400", True),
        ("[fe80::1%eth0]:7400", False),
        ("localhost:7400", False),
        ("evil.example:7400", False),
        ("127.1:7400", False),  # shorthand that only a resolver understands
        ("2130706433:7400", False),
        ("nonsense", False),
    ],
)
def test_is_ip_addr(addr: str, ok: bool) -> None:
    assert is_ip_addr(addr) is ok


async def test_names_are_not_looked_up(monkeypatch: pytest.MonkeyPatch) -> None:
    looked_up: list[object] = []

    def lookup(host: object, *_: Any, **__: Any) -> Any:
        looked_up.append(host)
        raise socket.gaierror

    monkeypatch.setattr(socket, "getaddrinfo", lookup)
    with pytest.raises(AddrError):
        await dial("evil.example:80")
    with pytest.raises(AddrError):
        await punch.dial_from("evil.example:80", 0, 1.0)
    await asyncio.sleep(0)
    assert looked_up == []
