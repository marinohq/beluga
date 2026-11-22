"""spec/vectors/safety.json (§1.2): the same file beluga-go's identity tests load."""

import json
from pathlib import Path
from typing import Any

import pytest

from beluga.identity import safety

V: dict[str, Any] = json.loads(
    (Path(__file__).resolve().parents[3] / "spec" / "vectors" / "safety.json").read_text()
)


@pytest.mark.parametrize("v", V["vectors"])
def test_safety_number(v: dict[str, Any]) -> None:
    a, b = bytes.fromhex(v["a_public_key_hex"]), bytes.fromhex(v["b_public_key_hex"])
    assert V["iterations"] == safety.ITERATIONS
    assert safety.half(a) == v["a_half"]
    assert safety.half(b) == v["b_half"]
    assert safety.safety_number(a, b) == v["safety_number"]
    assert safety.safety_number(b, a) == v["safety_number"]


def test_bad_key_length() -> None:
    with pytest.raises(ValueError, match="32 bytes"):
        safety.half(b"\x00" * 31)
