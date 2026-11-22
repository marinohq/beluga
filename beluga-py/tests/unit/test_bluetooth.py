"""Bluetooth nearby channel (ADR 0006): hints and adapter lookup. Radios are tested on laptops."""

import re

import pytest

from beluga.transport import bluetooth
from beluga.transport.bluetooth import BtHint


def test_hint_round_trip() -> None:
    h = BtHint("AA:BB:CC:DD:EE:FF", 7)
    assert str(h) == "bt:AA:BB:CC:DD:EE:FF/7"
    assert BtHint.parse(str(h)) == h


@pytest.mark.parametrize(
    "bad",
    [
        "bt:aa:bb:cc:dd:ee:ff/7",
        "bt:AA:BB:CC:DD:EE/7",
        "bt:AA:BB:CC:DD:EE:FF/0",
        "bt:AA:BB:CC:DD:EE:FF/31",
        "x",
    ],
)
def test_bad_hints(bad: str) -> None:
    with pytest.raises(ValueError, match="bluetooth hint"):
        BtHint.parse(bad)


def test_local_address_shape() -> None:
    try:
        mac = bluetooth.local_address()
    except bluetooth.BluetoothError:
        pytest.skip("no Bluetooth adapter on this machine")
    assert re.fullmatch(r"(?:[0-9A-F]{2}:){5}[0-9A-F]{2}", mac)
