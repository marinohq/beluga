"""Ed25519 identity -> X25519 Noise static key (the standard birational map, as in libsodium).

The Noise static key is derived from the identity, so a verified Noise handshake also proves
ownership of the Ed25519 identity: only the seed holder knows the matching X25519 secret.
"""

from __future__ import annotations

import hashlib

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey

_P = 2**255 - 19


class ConvertError(ValueError):
    """Not a valid Ed25519 public key."""


def x25519_private_from_seed(seed: bytes) -> X25519PrivateKey:
    """crypto_sign_ed25519_sk_to_curve25519: first half of SHA-512(seed); X25519 clamps it."""
    if len(seed) != 32:
        raise ConvertError("seed must be 32 bytes")
    return X25519PrivateKey.from_private_bytes(hashlib.sha512(seed).digest()[:32])


def x25519_public_from_ed25519(pub: bytes) -> bytes:
    """crypto_sign_ed25519_pk_to_curve25519: u = (1 + y) / (1 - y) mod p."""
    if len(pub) != 32:
        raise ConvertError("public key must be 32 bytes")
    try:
        Ed25519PublicKey.from_public_bytes(pub)  # rejects encodings that are not curve points
    except ValueError as e:
        raise ConvertError("not an Ed25519 public key") from e
    y = int.from_bytes(pub, "little") & ((1 << 255) - 1)
    if y >= _P or y == 1:
        raise ConvertError("not an Ed25519 public key")
    u = (1 + y) * pow(1 - y, -1, _P) % _P
    return u.to_bytes(32, "little")
