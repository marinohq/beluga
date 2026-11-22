"""Blinded rendezvous records (spec/app-protocol.md §6).

A node publishes its addresses for one contact under a key only that contact can compute,
encrypted so only that contact can read it. Python has no DHT; this module is the reference
for the derivation and the record codec.
"""

from __future__ import annotations

import secrets
from dataclasses import dataclass

import cbor2
from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PublicKey
from cryptography.hazmat.primitives.ciphers.aead import ChaCha20Poly1305
from cryptography.hazmat.primitives.kdf.hkdf import HKDF

from beluga.crypto import x25519_private_from_seed, x25519_public_from_ed25519
from beluga.wire.envelope import WireError, unpad

EPOCH_SECONDS = 86_400
NAMESPACE = "beluga-rdv"
KEY_PREFIX = b"/" + NAMESPACE.encode() + b"/"
NONCE_LEN = 12
TAG_LEN = 16
RECORD_BUCKETS = (256, 1024)
RECORD_SIZES = tuple(NONCE_LEN + b + TAG_LEN for b in RECORD_BUCKETS)  # (284, 1052)
MAX_HINTS = 16
MAX_HINT_LEN = 256


class RendezvousError(ValueError):
    """A record that must be rejected, or keys that cannot form a pair secret."""


def _hkdf(ikm: bytes, salt: bytes, info: bytes, length: int) -> bytes:
    return HKDF(algorithm=hashes.SHA256(), length=length, salt=salt, info=info).derive(ikm)


def epoch_of(unix_seconds: int) -> int:
    return unix_seconds // EPOCH_SECONDS


def pair_secret(my_seed: bytes, my_pub: bytes, their_pub: bytes) -> bytes:
    """Same 32 bytes on both sides: HKDF over the static X25519 of the two identities."""
    if my_pub == their_pub:
        raise RendezvousError("pair secret needs two different keys")
    priv = x25519_private_from_seed(my_seed)
    dh = priv.exchange(X25519PublicKey.from_public_bytes(x25519_public_from_ed25519(their_pub)))
    if dh == bytes(32):  # cryptography already refuses this; keep the spec rule explicit
        raise RendezvousError("all-zero X25519 output")
    lo, hi = sorted((my_pub, their_pub))
    return _hkdf(dh, b"", b"beluga/pair" + lo + hi, 32)


@dataclass(frozen=True, slots=True)
class RecordKeys:
    key_id: bytes
    aead_key: bytes

    def __repr__(self) -> str:  # keys never reach logs
        return "RecordKeys(…)"

    @property
    def dht_key(self) -> bytes:
        return KEY_PREFIX + self.key_id


def record_keys(secret: bytes, epoch: int, publisher_pub: bytes) -> RecordKeys:
    okm = _hkdf(secret, epoch.to_bytes(8, "big"), b"beluga/rdv" + publisher_pub, 64)
    return RecordKeys(okm[:32], okm[32:])


def _check_hints(hints: tuple[str, ...]) -> None:
    if not 1 <= len(hints) <= MAX_HINTS:
        raise RendezvousError("record: 1-16 hints")
    if any(len(h.encode()) > MAX_HINT_LEN for h in hints):
        raise RendezvousError("record: hint longer than 256 bytes")


def _pad_record(body: bytes) -> bytes:
    content = 2 + len(body)
    total = next((b for b in RECORD_BUCKETS if content <= b), None)
    if total is None:
        raise RendezvousError("record: body too large")
    pad_len = total - content
    return pad_len.to_bytes(2, "big") + body + bytes(pad_len)


def seal(
    keys: RecordKeys, published: int, hints: tuple[str, ...], nonce: bytes | None = None
) -> bytes:
    _check_hints(hints)
    if published < 0:
        raise RendezvousError("record: published must be unsigned")
    body = cbor2.dumps({0: published, 1: list(hints)}, canonical=True)
    n = secrets.token_bytes(NONCE_LEN) if nonce is None else nonce
    if len(n) != NONCE_LEN:
        raise RendezvousError("record: nonce must be 12 bytes")
    return n + ChaCha20Poly1305(keys.aead_key).encrypt(n, _pad_record(body), keys.key_id)


@dataclass(frozen=True, slots=True)
class Record:
    published: int
    hints: tuple[str, ...]


def open_record(keys: RecordKeys, value: bytes, now: int) -> Record:
    if len(value) not in RECORD_SIZES:
        raise RendezvousError("record: wrong size")
    try:
        padded = ChaCha20Poly1305(keys.aead_key).decrypt(
            value[:NONCE_LEN], value[NONCE_LEN:], keys.key_id
        )
    except InvalidTag as e:
        raise RendezvousError("record: does not decrypt") from e
    try:
        body = unpad(padded)
    except WireError as e:
        raise RendezvousError(f"record: {e}") from e
    if (
        _pad_record(body) != padded
    ):  # unpad allows the larger buckets too; records use 256/1024 only
        raise RendezvousError("record: non-canonical bucket")
    try:
        obj = cbor2.loads(body)
    except Exception as e:
        raise RendezvousError(f"record cbor: {e}") from e
    if not isinstance(obj, dict) or set(obj) != {0, 1}:
        raise RendezvousError("record: expected keys {0, 1}")
    published, hints = obj[0], obj[1]
    if not isinstance(published, int) or isinstance(published, bool) or published < 0:
        raise RendezvousError("record: published must be an unsigned integer")
    if not isinstance(hints, list) or not all(isinstance(h, str) for h in hints):
        raise RendezvousError("record: hints must be a list of text")
    _check_hints(tuple(hints))
    if cbor2.dumps(obj, canonical=True) != body:
        raise RendezvousError("record: non-canonical encoding")
    if epoch_of(published) > epoch_of(now) + 1:
        raise RendezvousError("record: published too far in the future")
    return Record(published, tuple(hints))


def valid_dht_entry(key: bytes, value: bytes) -> bool:
    """What a DHT peer can check without the pair secret: namespace, key length, value size."""
    return (
        key.startswith(KEY_PREFIX)
        and len(key) == len(KEY_PREFIX) + 32
        and len(value) in RECORD_SIZES
    )
