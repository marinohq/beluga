from __future__ import annotations

import pytest

from beluga.crypto import (
    ConvertError,
    HandshakeState,
    NoiseError,
    public_bytes,
    x25519_private_from_seed,
    x25519_public_from_ed25519,
)
from beluga.identity import Identity


def test_conversion_matches_private_key() -> None:
    for _ in range(20):
        ident = Identity.generate()
        x_priv = x25519_private_from_seed(ident.seed)
        assert public_bytes(x_priv) == x25519_public_from_ed25519(ident.public_key)


def test_conversion_rejects_garbage() -> None:
    with pytest.raises(ConvertError):
        x25519_public_from_ed25519(b"\x01" * 31)


def test_tampered_handshake_fails() -> None:
    a = HandshakeState("XX", initiator=True, s=x25519_private_from_seed(b"\x01" * 32))
    b = HandshakeState("XX", initiator=False, s=x25519_private_from_seed(b"\x02" * 32))
    b.read_message(a.write_message())
    m2 = bytearray(b.write_message())
    m2[40] ^= 1
    with pytest.raises(NoiseError):
        a.read_message(bytes(m2))


def test_prologue_mismatch_fails() -> None:
    sk = x25519_private_from_seed(b"\x02" * 32)
    a = HandshakeState(
        "IK",
        initiator=True,
        prologue=b"x",
        s=x25519_private_from_seed(b"\x01" * 32),
        rs=public_bytes(sk),
    )
    b = HandshakeState("IK", initiator=False, prologue=b"y", s=sk)
    with pytest.raises(NoiseError):
        b.read_message(a.write_message(b"hi"))
