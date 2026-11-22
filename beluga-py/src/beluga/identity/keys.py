"""Ed25519 identity, NodeID and the on-disk identity file (spec/app-protocol.md §1).

File version 1 stores the seed in the clear. Version 2 encrypts it at rest: Argon2id derives a
key from the user's passphrase, and ChaCha20-Poly1305 seals the seed with the file header as
associated data (spec §1.1).
"""

from __future__ import annotations

import hashlib
import os
import secrets
from dataclasses import dataclass
from pathlib import Path

import cbor2
from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.ciphers.aead import ChaCha20Poly1305
from cryptography.hazmat.primitives.kdf.argon2 import Argon2id
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat

FILE_VERSION = 1
FILE_VERSION_ENCRYPTED = 2
SEED_LEN = 32
SALT_LEN = 16
NONCE_LEN = 12
CT_LEN = SEED_LEN + 16  # seed + Poly1305 tag


class IdentityError(ValueError):
    """Malformed identity material."""


class PassphraseError(IdentityError):
    """The passphrase is missing (encrypted file) or wrong (or the file was altered)."""


@dataclass(frozen=True, slots=True)
class KdfParams:
    """Argon2id cost. Defaults: RFC 9106 §4, second recommended option.

    64 MiB of memory, 3 passes, 4 lanes."""

    memory_kib: int = 64 * 1024
    passes: int = 3
    lanes: int = 4

    def check(self) -> None:
        # Bounds stop a crafted file from making the node allocate huge amounts of memory
        # or spin for minutes.
        if not (1 <= self.lanes <= 16 and 1 <= self.passes <= 16):
            raise IdentityError("identity file: Argon2id passes/lanes out of range")
        if not (8 * self.lanes <= self.memory_kib <= 1024 * 1024):
            raise IdentityError("identity file: Argon2id memory out of range")


DEFAULT_KDF = KdfParams()


def _derive(passphrase: bytes, salt: bytes, p: KdfParams) -> bytes:
    p.check()
    return Argon2id(
        salt=salt, length=32, iterations=p.passes, lanes=p.lanes, memory_cost=p.memory_kib
    ).derive(passphrase)


def _header(salt: bytes, p: KdfParams, nonce: bytes) -> dict[int, object]:
    return {
        0: FILE_VERSION_ENCRYPTED,
        1: {0: salt, 1: p.memory_kib, 2: p.passes, 3: p.lanes},
        2: nonce,
    }


def file_version(data: bytes) -> int:
    """The version field of an identity file, without decrypting anything."""
    try:
        obj = cbor2.loads(data)
    except Exception as e:
        raise IdentityError(f"identity file: {e}") from e
    if not isinstance(obj, dict) or not isinstance(obj.get(0), int):
        raise IdentityError("identity file: missing version")
    return int(obj[0])


def node_id(public_key: bytes) -> bytes:
    """NodeID = SHA-256(public_key)."""
    if len(public_key) != 32:
        raise IdentityError("public key must be 32 bytes")
    return hashlib.sha256(public_key).digest()


def short(nid: bytes) -> str:
    """Display form: lowercase hex of the first 8 bytes."""
    return nid[:8].hex()


@dataclass(frozen=True, slots=True)
class Identity:
    seed: bytes

    def __post_init__(self) -> None:
        if len(self.seed) != SEED_LEN:
            raise IdentityError("seed must be 32 bytes")

    def __repr__(self) -> str:  # never leak the seed into logs
        return f"Identity(node={self.short})"

    @classmethod
    def generate(cls) -> Identity:
        return cls(secrets.token_bytes(SEED_LEN))

    @property
    def private_key(self) -> Ed25519PrivateKey:
        return Ed25519PrivateKey.from_private_bytes(self.seed)

    @property
    def public_key(self) -> bytes:
        return self.private_key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)

    @property
    def node_id(self) -> bytes:
        return node_id(self.public_key)

    @property
    def short(self) -> str:
        return short(self.node_id)

    def to_bytes(self) -> bytes:
        """File version 1: CBOR {0: 1, 1: seed}, seed in the clear."""
        return cbor2.dumps({0: FILE_VERSION, 1: self.seed}, canonical=True)

    def to_encrypted_bytes(
        self,
        passphrase: bytes,
        params: KdfParams = DEFAULT_KDF,
        *,
        salt: bytes | None = None,
        nonce: bytes | None = None,
    ) -> bytes:
        """File version 2, encrypted at rest.

        CBOR {0: 2, 1: {0: salt, 1: memory KiB, 2: passes, 3: lanes}, 2: nonce, 3: ciphertext}.
        `salt` and `nonce` are fresh random values unless given (only test vectors give them)."""
        if not passphrase:
            raise PassphraseError("empty passphrase")
        salt = secrets.token_bytes(SALT_LEN) if salt is None else salt
        nonce = secrets.token_bytes(NONCE_LEN) if nonce is None else nonce
        if len(salt) != SALT_LEN or len(nonce) != NONCE_LEN:
            raise IdentityError("salt must be 16 bytes and nonce 12 bytes")
        header = _header(salt, params, nonce)
        key = _derive(passphrase, salt, params)
        ct = ChaCha20Poly1305(key).encrypt(nonce, self.seed, cbor2.dumps(header, canonical=True))
        return cbor2.dumps({**header, 3: ct}, canonical=True)

    @classmethod
    def from_bytes(cls, data: bytes, passphrase: bytes | None = None) -> Identity:
        """Decode a version 1 or version 2 file. Version 2 needs the passphrase."""
        try:
            obj = cbor2.loads(data)
        except Exception as e:
            raise IdentityError(f"identity file: {e}") from e
        if not isinstance(obj, dict) or not isinstance(obj.get(0), int):
            raise IdentityError("identity file: missing version")
        if obj[0] == FILE_VERSION:
            ident = cls._from_v1(obj)
        elif obj[0] == FILE_VERSION_ENCRYPTED:
            if not passphrase:
                raise PassphraseError("identity file is encrypted: a passphrase is needed")
            ident = cls._from_v2(obj, passphrase)
        else:
            raise IdentityError(f"identity file: unsupported version {obj[0]!r}")
        if cbor2.dumps(obj, canonical=True) != data:
            raise IdentityError("identity file: non-canonical encoding")
        return ident

    @classmethod
    def _from_v1(cls, obj: dict[int, object]) -> Identity:
        if set(obj) != {0, 1}:
            raise IdentityError("identity file: expected keys {0, 1}")
        if not isinstance(obj[1], bytes):
            raise IdentityError("identity file: seed must be bytes")
        return cls(obj[1])

    @classmethod
    def _from_v2(cls, obj: dict[int, object], passphrase: bytes) -> Identity:
        kdf, nonce, ct = obj.get(1), obj.get(2), obj.get(3)
        if set(obj) != {0, 1, 2, 3} or not isinstance(kdf, dict) or set(kdf) != {0, 1, 2, 3}:
            raise IdentityError("identity file: expected keys {0, 1, 2, 3}")
        salt = kdf[0]
        if not (isinstance(salt, bytes) and len(salt) == SALT_LEN):
            raise IdentityError("identity file: salt must be 16 bytes")
        if not all(isinstance(kdf[k], int) and not isinstance(kdf[k], bool) for k in (1, 2, 3)):
            raise IdentityError("identity file: Argon2id parameters must be integers")
        if not (
            isinstance(nonce, bytes)
            and len(nonce) == NONCE_LEN
            and isinstance(ct, bytes)
            and len(ct) == CT_LEN
        ):
            raise IdentityError("identity file: bad nonce or ciphertext length")
        params = KdfParams(memory_kib=kdf[1], passes=kdf[2], lanes=kdf[3])
        key = _derive(passphrase, salt, params)
        try:
            seed = ChaCha20Poly1305(key).decrypt(
                nonce, ct, cbor2.dumps(_header(salt, params, nonce), canonical=True)
            )
        except InvalidTag as e:
            raise PassphraseError("wrong passphrase, or the identity file was changed") from e
        return cls(seed)

    def save(
        self, path: Path, passphrase: bytes | None = None, params: KdfParams = DEFAULT_KDF
    ) -> None:
        """Write with mode 0600, atomically. With a passphrase the file is version 2."""
        data = self.to_encrypted_bytes(passphrase, params) if passphrase else self.to_bytes()
        tmp = path.with_suffix(path.suffix + ".tmp")
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        try:
            os.write(fd, data)
            os.fsync(fd)
        finally:
            os.close(fd)
        os.replace(tmp, path)

    @classmethod
    def load(cls, path: Path, passphrase: bytes | None = None) -> Identity:
        return cls.from_bytes(path.read_bytes(), passphrase)
