"""Out-of-band invites: beluga://invite/<base32> (spec/app-protocol.md §4)."""

from __future__ import annotations

import base64
import binascii
import secrets
import time
from dataclasses import dataclass

import cbor2

SCHEME = "beluga://invite/"
# The web form: a page for people without Beluga. A browser never sends the part after "#".
WEB_PREFIX = "https://marinohq.github.io/beluga/invite/#"
VERSION = 1
PUB_LEN = 32
SECRET_LEN = 16


def web_link(uri: str) -> str:
    """The web form of an invite URI of ours."""
    return WEB_PREFIX + uri.removeprefix(SCHEME)


class InviteError(ValueError):
    """Malformed, unsupported or expired invite."""


@dataclass(frozen=True, slots=True)
class Invite:
    pub: bytes
    hints: tuple[str, ...]
    secret: bytes
    exp: int

    def __post_init__(self) -> None:
        if len(self.pub) != PUB_LEN:
            raise InviteError("pub must be 32 bytes")
        if len(self.secret) != SECRET_LEN:
            raise InviteError("secret must be 16 bytes")
        if self.exp < 0:
            raise InviteError("exp must be unsigned")

    def __repr__(self) -> str:  # the secret must not reach logs
        return f"Invite(pub={self.pub[:4].hex()}…, hints={len(self.hints)}, exp={self.exp})"

    @classmethod
    def new(cls, pub: bytes, hints: tuple[str, ...], ttl_s: int = 86_400) -> Invite:
        return cls(pub, hints, secrets.token_bytes(SECRET_LEN), int(time.time()) + ttl_s)

    def expired(self, now: int | None = None) -> bool:
        return (int(time.time()) if now is None else now) >= self.exp

    def to_cbor(self) -> bytes:
        obj = {0: VERSION, 1: self.pub, 2: list(self.hints), 3: self.secret, 4: self.exp}
        return cbor2.dumps(obj, canonical=True)

    def to_uri(self) -> str:
        return SCHEME + base64.b32encode(self.to_cbor()).decode().rstrip("=").lower()

    @classmethod
    def from_uri(cls, uri: str) -> Invite:
        """Decode an invite, as a beluga:// URI or a web link."""
        prefix = next((p for p in (SCHEME, WEB_PREFIX) if uri.startswith(p)), None)
        if prefix is None:
            raise InviteError("not a beluga invite")
        b32 = uri[len(prefix) :].upper()
        try:
            raw = base64.b32decode(b32 + "=" * (-len(b32) % 8))
        except (binascii.Error, ValueError) as e:
            raise InviteError(f"invite base32: {e}") from e
        try:
            obj = cbor2.loads(raw)
        except Exception as e:
            raise InviteError(f"invite cbor: {e}") from e
        if not isinstance(obj, dict) or set(obj) != {0, 1, 2, 3, 4}:
            raise InviteError("invite: expected keys {0..4}")
        if obj[0] != VERSION:
            raise InviteError(f"invite: unsupported version {obj[0]!r}")
        pub, hints, sec, exp = obj[1], obj[2], obj[3], obj[4]
        if not isinstance(pub, bytes) or not isinstance(sec, bytes):
            raise InviteError("invite: pub and secret must be bytes")
        if not isinstance(hints, list) or not all(isinstance(h, str) for h in hints):
            raise InviteError("invite: hints must be a list of text")
        if not isinstance(exp, int) or isinstance(exp, bool):
            raise InviteError("invite: exp must be an integer")
        inv = cls(pub, tuple(hints), sec, exp)
        if inv.to_cbor() != raw:
            raise InviteError("invite: non-canonical encoding")
        return inv
