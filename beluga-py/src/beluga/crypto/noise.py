"""Minimal Noise Protocol Framework (revision 34) for the XX, IK and NN patterns.

Suite: 25519 / ChaChaPoly / BLAKE2s (SHA256 is supported only to run the extra public vectors).
This is the only handshake code in beluga-py (ADR 0003). Primitives come from `cryptography`
and `hashlib`; this module only implements the Noise state machines on top of them, and it is
checked against the public cacophony vectors in tests/interop/test_noise_vectors.py.
"""

from __future__ import annotations

import hashlib
import hmac
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any

from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey, X25519PublicKey
from cryptography.hazmat.primitives.ciphers.aead import ChaCha20Poly1305
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat

DHLEN = 32
HASHLEN = 32
TAGLEN = 16
MAX_MESSAGE = 65535
_MAX_NONCE = (1 << 64) - 1  # reserved by the spec, never used

# Token sequences. Pre-messages: (initiator pre, responder pre).
PATTERNS: dict[str, tuple[tuple[tuple[str, ...], tuple[str, ...]], tuple[tuple[str, ...], ...]]] = {
    "NN": (((), ()), (("e",), ("e", "ee"))),
    "XX": (((), ()), (("e",), ("e", "ee", "s", "es"), ("s", "se"))),
    "IK": (((), ("s",)), (("e", "es", "s", "ss"), ("e", "ee", "se"))),
}

_HASHES: dict[str, Callable[..., Any]] = {
    "BLAKE2s": hashlib.blake2s,
    "SHA256": hashlib.sha256,
}


class NoiseError(Exception):
    """Handshake or transport failure. The connection must be dropped."""


def public_bytes(key: X25519PrivateKey) -> bytes:
    return key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)


def _dh(priv: X25519PrivateKey, pub: bytes) -> bytes:
    try:
        return priv.exchange(X25519PublicKey.from_public_bytes(pub))
    except ValueError as e:  # low-order point -> all-zero output
        raise NoiseError("invalid DH public key") from e


class CipherState:
    __slots__ = ("_aead", "_n")

    def __init__(self, key: bytes | None = None) -> None:
        self._aead = ChaCha20Poly1305(key) if key is not None else None
        self._n = 0

    @property
    def has_key(self) -> bool:
        return self._aead is not None

    def _nonce(self) -> bytes:
        if self._n >= _MAX_NONCE:
            raise NoiseError("nonce exhausted")
        return b"\x00\x00\x00\x00" + self._n.to_bytes(8, "little")

    def encrypt_with_ad(self, ad: bytes, plaintext: bytes) -> bytes:
        if self._aead is None:
            return plaintext
        ct = self._aead.encrypt(self._nonce(), plaintext, ad)
        self._n += 1
        return ct

    def decrypt_with_ad(self, ad: bytes, ciphertext: bytes) -> bytes:
        if self._aead is None:
            return ciphertext
        try:
            pt = self._aead.decrypt(self._nonce(), ciphertext, ad)
        except InvalidTag as e:
            raise NoiseError("decryption failed") from e
        self._n += 1
        return pt


class SymmetricState:
    __slots__ = ("_hash", "ck", "cs", "h")

    def __init__(self, protocol_name: bytes, hash_name: str) -> None:
        self._hash = _HASHES[hash_name]
        if len(protocol_name) <= HASHLEN:
            self.h = protocol_name.ljust(HASHLEN, b"\x00")
        else:
            self.h = self._digest(protocol_name)
        self.ck = self.h
        self.cs = CipherState()

    def _digest(self, data: bytes) -> bytes:
        return bytes(self._hash(data).digest())

    def _hkdf(self, ikm: bytes, n: int) -> list[bytes]:
        temp = hmac.digest(self.ck, ikm, self._hash)
        out: list[bytes] = []
        prev = b""
        for i in range(1, n + 1):
            prev = hmac.digest(temp, prev + bytes([i]), self._hash)
            out.append(prev)
        return out

    def mix_key(self, ikm: bytes) -> None:
        self.ck, temp_k = self._hkdf(ikm, 2)
        self.cs = CipherState(temp_k[:32])

    def mix_hash(self, data: bytes) -> None:
        self.h = self._digest(self.h + data)

    def encrypt_and_hash(self, plaintext: bytes) -> bytes:
        ct = self.cs.encrypt_with_ad(self.h, plaintext)
        self.mix_hash(ct)
        return ct

    def decrypt_and_hash(self, ciphertext: bytes) -> bytes:
        pt = self.cs.decrypt_with_ad(self.h, ciphertext)
        self.mix_hash(ciphertext)
        return pt

    def split(self) -> tuple[CipherState, CipherState]:
        k1, k2 = self._hkdf(b"", 2)
        return CipherState(k1[:32]), CipherState(k2[:32])


@dataclass(frozen=True, slots=True)
class TransportKeys:
    """Result of a finished handshake. `send`/`recv` are oriented for the local side."""

    send: CipherState
    recv: CipherState
    handshake_hash: bytes
    remote_static: bytes | None


class HandshakeState:
    """One side of a Noise handshake.

    `e` presets the ephemeral key (test vectors only).
    Messages alternate, starting with the initiator.
    """

    def __init__(
        self,
        pattern: str,
        *,
        initiator: bool,
        prologue: bytes = b"",
        s: X25519PrivateKey | None = None,
        rs: bytes | None = None,
        e: X25519PrivateKey | None = None,
        hash_name: str = "BLAKE2s",
    ) -> None:
        if pattern not in PATTERNS:
            raise NoiseError(f"unsupported pattern {pattern}")
        (pre_i, pre_r), self._messages = PATTERNS[pattern]
        name = f"Noise_{pattern}_25519_ChaChaPoly_{hash_name}".encode()
        self._ss = SymmetricState(name, hash_name)
        self._ss.mix_hash(prologue)
        self._initiator = initiator
        self._s = s
        self._e = e
        self._rs = rs
        self._re: bytes | None = None
        self._step = 0

        for side_initiator, tokens in ((True, pre_i), (False, pre_r)):
            for tok in tokens:
                if tok != "s":
                    raise NoiseError("unsupported pre-message token")
                if side_initiator == initiator:
                    if s is None:
                        raise NoiseError("pattern needs a local static key")
                    self._ss.mix_hash(public_bytes(s))
                else:
                    if rs is None:
                        raise NoiseError("pattern needs the remote static key")
                    self._ss.mix_hash(rs)

    @property
    def finished(self) -> bool:
        return self._step >= len(self._messages)

    @property
    def remote_static(self) -> bytes | None:
        return self._rs

    @property
    def handshake_hash(self) -> bytes:
        return self._ss.h

    def _my_turn(self) -> bool:
        return (self._step % 2 == 0) == self._initiator

    def _mix_dh(self, tok: str) -> None:
        # Which of our keys meets which remote key, from the initiator's point of view.
        local, remote = {"ee": ("e", "e"), "ss": ("s", "s"), "es": ("e", "s"), "se": ("s", "e")}[
            tok
        ]
        if not self._initiator:
            local, remote = remote, local
        priv = self._e if local == "e" else self._s
        pub = self._re if remote == "e" else self._rs
        if priv is None or pub is None:
            raise NoiseError(f"missing key for {tok}")
        self._ss.mix_key(_dh(priv, pub))

    def write_message(self, payload: bytes = b"") -> bytes:
        if self.finished or not self._my_turn():
            raise NoiseError("not our turn to write")
        out = bytearray()
        for tok in self._messages[self._step]:
            if tok == "e":
                if self._e is None:
                    self._e = X25519PrivateKey.generate()
                pub = public_bytes(self._e)
                out += pub
                self._ss.mix_hash(pub)
            elif tok == "s":
                if self._s is None:
                    raise NoiseError("pattern needs a local static key")
                out += self._ss.encrypt_and_hash(public_bytes(self._s))
            else:
                self._mix_dh(tok)
        out += self._ss.encrypt_and_hash(payload)
        if len(out) > MAX_MESSAGE:
            raise NoiseError("handshake message too large")
        self._step += 1
        return bytes(out)

    def read_message(self, message: bytes) -> bytes:
        if self.finished or self._my_turn():
            raise NoiseError("not our turn to read")
        if len(message) > MAX_MESSAGE:
            raise NoiseError("handshake message too large")
        buf = memoryview(message)
        for tok in self._messages[self._step]:
            if tok == "e":
                if len(buf) < DHLEN:
                    raise NoiseError("short handshake message")
                self._re = bytes(buf[:DHLEN])
                buf = buf[DHLEN:]
                self._ss.mix_hash(self._re)
            elif tok == "s":
                n = DHLEN + (TAGLEN if self._ss.cs.has_key else 0)
                if len(buf) < n:
                    raise NoiseError("short handshake message")
                self._rs = self._ss.decrypt_and_hash(bytes(buf[:n]))
                buf = buf[n:]
            else:
                self._mix_dh(tok)
        payload = self._ss.decrypt_and_hash(bytes(buf))
        self._step += 1
        return payload

    def split(self) -> TransportKeys:
        if not self.finished:
            raise NoiseError("handshake not finished")
        c1, c2 = self._ss.split()
        send, recv = (c1, c2) if self._initiator else (c2, c1)
        return TransportKeys(send, recv, self._ss.h, self._rs)
