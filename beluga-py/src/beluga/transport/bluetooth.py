"""Bluetooth RFCOMM nearby channel (ADR 0006, spec/py-transport.md "Bluetooth RFCOMM").

Stream sockets from the standard library (AF_BLUETOOTH / BTPROTO_RFCOMM, BlueZ on Linux). The
adapter is never made discoverable: peers dial the `bt:<MAC>/<channel>` hint from an invite.
"""

from __future__ import annotations

import asyncio
import fcntl
import re
import socket
import struct
import sys
from collections.abc import Awaitable, Callable
from dataclasses import dataclass

from beluga.transport.tcp import TcpConn

_HINT = re.compile(r"^bt:((?:[0-9A-F]{2}:){5}[0-9A-F]{2})/([0-9]{1,2})$")
_HCIGETDEVINFO = 0x800448D3  # _IOR('H', 211, int)
_DEV_INFO_LEN = 92
DEFAULT_CHANNEL = 7
DIAL_TIMEOUT = 15.0


class BluetoothError(OSError):
    """No usable adapter, or Bluetooth sockets are not available on this system."""


@dataclass(frozen=True, slots=True)
class BtHint:
    mac: str
    channel: int

    def __str__(self) -> str:
        return f"bt:{self.mac}/{self.channel}"

    @classmethod
    def parse(cls, hint: str) -> BtHint:
        m = _HINT.match(hint)
        if m is None or not 1 <= int(m.group(2)) <= 30:
            raise ValueError("bluetooth hint: expected bt:AA:BB:CC:DD:EE:FF/<1-30>")
        return cls(m.group(1), int(m.group(2)))


def available() -> bool:
    return (
        sys.platform == "linux"
        and hasattr(socket, "AF_BLUETOOTH")
        and hasattr(socket, "BTPROTO_RFCOMM")
    )


def local_address(dev_id: int = 0) -> str:
    """The adapter's address, read with the HCIGETDEVINFO ioctl (no root needed)."""
    if sys.platform != "linux" or not available():
        raise BluetoothError("Bluetooth sockets are not available here")
    try:
        with socket.socket(socket.AF_BLUETOOTH, socket.SOCK_RAW, socket.BTPROTO_HCI) as s:
            buf = bytearray(_DEV_INFO_LEN)
            struct.pack_into("<H", buf, 0, dev_id)
            fcntl.ioctl(s.fileno(), _HCIGETDEVINFO, buf)
    except OSError as e:
        raise BluetoothError(f"no Bluetooth adapter hci{dev_id}") from e
    return ":".join(f"{b:02X}" for b in reversed(buf[10:16]))


async def dial(hint: BtHint) -> TcpConn:
    if sys.platform != "linux" or not available():
        raise BluetoothError("Bluetooth sockets are not available here")
    sock = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_STREAM, socket.BTPROTO_RFCOMM)
    sock.setblocking(False)
    try:
        async with asyncio.timeout(DIAL_TIMEOUT):
            await asyncio.get_running_loop().sock_connect(sock, (hint.mac, hint.channel))
        reader, writer = await asyncio.open_connection(sock=sock)
    except BaseException:
        sock.close()
        raise
    return TcpConn(reader, writer)


async def listen(channel: int, handler: Callable[[TcpConn], Awaitable[None]]) -> asyncio.Server:
    """Accept RFCOMM connections on `channel` of any local adapter; never discoverable."""
    if sys.platform != "linux" or not available():
        raise BluetoothError("Bluetooth sockets are not available here")
    sock = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_STREAM, socket.BTPROTO_RFCOMM)
    try:
        sock.bind((socket.BDADDR_ANY, channel))
        # No listen() here: start_server calls it, and RFCOMM refuses a second one (EBADFD).
        sock.setblocking(False)
    except OSError as e:
        sock.close()
        raise BluetoothError(f"cannot listen on RFCOMM channel {channel}: {e.strerror}") from e

    async def on_conn(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        await handler(TcpConn(reader, writer))

    return await asyncio.start_server(on_conn, sock=sock, backlog=4)
