"""Safety numbers for verifying a contact (spec/app-protocol.md §1.2). Local only: never sent."""

from __future__ import annotations

import hashlib

PREFIX = b"beluga safety v1"
ITERATIONS = 5200
GROUPS_PER_HALF = 6


def half(public_key: bytes) -> str:
    """The 30-digit half that depends on one public key."""
    if len(public_key) != 32:
        raise ValueError("public key must be 32 bytes")
    d = hashlib.sha512(PREFIX + public_key).digest()
    for _ in range(ITERATIONS):
        d = hashlib.sha512(d + public_key).digest()
    return "".join(
        f"{int.from_bytes(d[i * 5 : i * 5 + 5], 'big') % 100000:05d}"
        for i in range(GROUPS_PER_HALF)
    )


def safety_number(mine: bytes, theirs: bytes) -> str:
    """The 60-digit number both contacts see, as twelve space-separated groups of five."""
    digits = "".join(sorted((half(mine), half(theirs))))
    return " ".join(digits[i : i + 5] for i in range(0, len(digits), 5))
