"""Local state: contacts and pending invites, as JSON files with mode 0600 in the data directory.

This is local storage, not part of the wire protocol. Encryption at rest arrives with identity file
version 2 (spec/app-protocol.md §1). Writers hold the asyncio lock; files are replaced atomically.
"""

from __future__ import annotations

import contextlib
import hashlib
import hmac
import json
import os
import time
from dataclasses import asdict, dataclass, field
from pathlib import Path
from typing import Any

from beluga.discovery.invite import Invite
from beluga.identity import node_id, short
from beluga.wire.bodies import MAX_HINTS, FileOffer


@dataclass(slots=True)
class Contact:
    pub: bytes
    name: str
    hints: tuple[str, ...] = ()
    added_at: int = field(default_factory=lambda: int(time.time()))
    verified: bool = False  # the user compared the safety number (spec §1.2)
    # The name came from the contact (invite or PROFILE, §5.5), so a newer one may replace it.
    name_suggested: bool = False
    # The contact's profile picture (§5.5): a drawn Balu or the hex BLAKE3 of a stored picture.
    portrait: str = ""
    picture: str = ""
    profile_version: int = 0

    @property
    def node_id(self) -> bytes:
        return node_id(self.pub)

    @property
    def short(self) -> str:
        return short(self.node_id)

    def to_json(self) -> dict[str, Any]:
        d = asdict(self)
        d["pub"] = self.pub.hex()
        d["hints"] = list(self.hints)
        return d

    @classmethod
    def from_json(cls, d: dict[str, Any]) -> Contact:
        return cls(
            bytes.fromhex(d["pub"]),
            d["name"],
            tuple(d["hints"]),
            int(d["added_at"]),
            bool(d.get("verified", False)),
            bool(d.get("name_suggested", False)),
            str(d.get("portrait", "")),
            str(d.get("picture", "")),
            int(d.get("profile_version", 0)),
        )

    def public(self) -> dict[str, Any]:
        """API view (hints are peer addresses, so they stay out of it)."""
        return {
            "node_id": self.node_id.hex(),
            "short": self.short,
            "name": self.name,
            "verified": self.verified,
            "portrait": self.portrait,
            "picture": self.picture,
        }


def write_private(path: Path, data: bytes) -> None:
    tmp = path.with_suffix(path.suffix + ".tmp")
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    try:
        rest = memoryview(data)
        while rest:  # a disk that is nearly full takes a part of it, and then fails
            rest = rest[os.write(fd, rest) :]
        os.fsync(fd)
    finally:
        os.close(fd)
    os.replace(tmp, path)


# how long a received file is remembered whose sender may not know that it arrived
UNHEARD_FOR = 7 * 24 * 3600
MAX_UNHEARD = 64  # how many of them per contact, the newest


@dataclass(frozen=True, slots=True)
class ReceivedFile:
    """A received file whose sender may not know that it arrived (§5.3 step 4). `file` stands for
    the name, size and hash it was offered with, so the record holds neither name nor hash."""

    pub: bytes
    file: str
    path: Path
    at: int

    @staticmethod
    def file_id(offer: FileOffer) -> str:
        h = hashlib.sha256(offer.size.to_bytes(8, "big") + offer.blake3 + offer.name.encode())
        return h.hexdigest()


@dataclass(frozen=True, slots=True)
class UsedInvite:
    """An invite someone redeemed, kept until it expires: if INVITE_RESULT was lost, the same key
    may ask again (§5.1)."""

    secret: bytes = field(repr=False)
    pub: bytes
    exp: int


class Store:
    """In-memory view backed by small JSON files. Not thread-safe; one event loop."""

    def __init__(self, data_dir: Path) -> None:
        self.dir = data_dir
        self._contacts: dict[bytes, Contact] = {}
        self._invites: list[Invite] = []
        cf, inf = self.dir / "contacts.json", self.dir / "invites.json"
        if cf.exists():
            for d in json.loads(cf.read_text()):
                c = Contact.from_json(d)
                self._contacts[c.pub] = c
        if inf.exists():
            self._invites = [Invite.from_uri(u) for u in json.loads(inf.read_text())]
        uf = self.dir / "used_invites.json"
        self._used: list[UsedInvite] = []
        if uf.exists():
            self._used = [
                UsedInvite(bytes.fromhex(d["secret"]), bytes.fromhex(d["pub"]), int(d["exp"]))
                for d in json.loads(uf.read_text())
            ]
            # A crash in `redeem` can leave a used invite among the open ones.
            used = {u.secret for u in self._used}
            self._invites = [i for i in self._invites if i.secret not in used]
        pf = self.dir / "profile.json"
        prof = json.loads(pf.read_text()) if pf.exists() else {}
        self._profile_name: str = prof.get("name", "")
        self._portrait: str = prof.get("portrait", "")
        self._picture: str = prof.get("picture", "")
        self._version: int = int(prof.get("version", 0))  # changes so far; PROFILE sends +1
        rf = self.dir / "received.json"
        self._received: list[ReceivedFile] = []  # oldest first
        with contextlib.suppress(
            ValueError, KeyError, TypeError, OverflowError, RecursionError, OSError
        ):  # worth no more than a copy
            if rf.exists():
                now = int(time.time())
                loaded: list[ReceivedFile] = []
                for d in json.loads(rf.read_text()):
                    f = ReceivedFile(
                        bytes.fromhex(d["pub"]), d["file"], Path(d["path"]), int(d["at"])
                    )
                    if now - f.at <= UNHEARD_FOR and f.pub in self._contacts:
                        loaded.append(f)
                self._received = loaded
        sf = self.dir / "settings.json"
        self._settings: dict[str, Any] = json.loads(sf.read_text()) if sf.exists() else {}

    # profile: this node's own display name, sent to contacts on first contact
    @property
    def profile_name(self) -> str:
        return self._profile_name

    def set_profile_name(self, name: str) -> None:
        if name != self._profile_name:
            self._version += 1
        self._profile_name = name
        self._save_profile()

    @property
    def profile(self) -> tuple[int, str, str, bytes]:
        """This node's PROFILE: version (from 1), name, portrait, picture hash."""
        return self._version + 1, self._profile_name, self._portrait, bytes.fromhex(self._picture)

    def set_portrait(self, portrait: str) -> bool:
        """Make a drawn Balu the profile picture ("" for none). Reports whether it changed."""
        if portrait == self._portrait and not self._picture:
            return False
        old = self._picture
        self._portrait, self._picture = portrait, ""
        self._version += 1
        self._save_profile()
        self._drop_picture(old)
        return True

    def _save_profile(self) -> None:
        data = {
            "name": self._profile_name,
            "portrait": self._portrait,
            "picture": self._picture,
            "version": self._version,
        }
        write_private(self.dir / "profile.json", json.dumps(data).encode())

    # profile pictures: files named by their BLAKE3 hash, mode 0600
    def picture(self, hash_hex: str) -> bytes | None:
        if len(hash_hex) != 64 or not all(c in "0123456789abcdef" for c in hash_hex):
            return None
        path = self.dir / "pictures" / hash_hex
        return path.read_bytes() if path.exists() else None

    def _drop_picture(self, hash_hex: str) -> None:
        """Delete a picture nobody uses any more."""
        if not hash_hex or hash_hex == self._picture:
            return
        if any(c.picture == hash_hex for c in self._contacts.values()):
            return
        with contextlib.suppress(OSError):
            (self.dir / "pictures" / hash_hex).unlink()

    def set_contact_profile(
        self, pub: bytes, version: int, name: str, portrait: str, picture: bytes, data: bytes | None
    ) -> tuple[Contact, bool]:
        """Apply a contact's PROFILE if its version is newer (§5.5): the portrait or picture, and
        the name while it is the one the contact suggested. Reports whether anything changed."""
        c = self._contacts[pub]
        if version <= c.profile_version:
            return c, False
        hash_hex = picture.hex()
        if hash_hex and data:
            (self.dir / "pictures").mkdir(mode=0o700, exist_ok=True)
            write_private(self.dir / "pictures" / hash_hex, data)
        before = (c.name, c.portrait, c.picture)
        c.profile_version, c.portrait, c.picture = version, portrait, hash_hex
        if (c.name_suggested or c.name == c.short) and name:
            new = self.unique_name(name, pub)
            if new != c.name:
                c.name, c.name_suggested = new, True
        self._save_contacts()
        if before[2] != c.picture:
            self._drop_picture(before[2])
        return c, before != (c.name, c.portrait, c.picture)

    # settings: local preferences, never sent to anyone
    @property
    def nearby(self) -> bool:
        return bool(self._settings.get("nearby", False))

    def set_nearby(self, on: bool) -> None:
        self._settings["nearby"] = on
        write_private(self.dir / "settings.json", json.dumps(self._settings).encode())

    @property
    def receipts(self) -> bool:
        """Read receipts (off by default, ADR 0019). The one setting contacts notice, as READ."""
        return bool(self._settings.get("receipts", False))

    def set_receipts(self, on: bool) -> None:
        self._settings["receipts"] = on
        write_private(self.dir / "settings.json", json.dumps(self._settings).encode())

    def _save_contacts(self) -> None:
        data = [c.to_json() for c in self._contacts.values()]
        write_private(self.dir / "contacts.json", json.dumps(data, indent=1).encode())

    def _save_invites(self) -> None:
        now = int(time.time())
        self._invites = [i for i in self._invites if not i.expired(now)]
        data = [i.to_uri() for i in self._invites]
        write_private(self.dir / "invites.json", json.dumps(data).encode())

    def _save_used(self, now: int) -> None:
        self._used = [u for u in self._used if now < u.exp]
        data = [{"secret": u.secret.hex(), "pub": u.pub.hex(), "exp": u.exp} for u in self._used]
        write_private(self.dir / "used_invites.json", json.dumps(data).encode())

    # contacts
    def contacts(self) -> list[Contact]:
        return sorted(self._contacts.values(), key=lambda c: c.added_at)

    def contact(self, pub: bytes) -> Contact | None:
        return self._contacts.get(pub)

    def is_contact(self, pub: bytes) -> bool:
        return pub in self._contacts

    def put_contact(self, c: Contact) -> None:
        """Insert or update. An update keeps the existing name when `c.name` is empty and always
        keeps `added_at` and `verified`, so redeeming a fresh invite never renames or unverifies a
        contact. A new contact
        without a name is named by its short ID."""
        old = self._contacts.get(c.pub)
        if old is not None:
            if not c.name or c.name == old.name:
                c.name_suggested = c.name_suggested or old.name_suggested
            c.name = c.name or old.name
            c.added_at = old.added_at
            c.verified = c.verified or old.verified
            c.portrait, c.picture = old.portrait, old.picture
            c.profile_version = old.profile_version
        c.name = c.name or c.short
        self._contacts[c.pub] = c
        self._save_contacts()

    def remove_contact(self, pub: bytes) -> Contact:
        c = self._contacts.pop(pub)
        self._save_contacts()
        if any(u.pub == pub for u in self._used):  # back only with a new invite
            self._used = [u for u in self._used if u.pub != pub]
            self._save_used(int(time.time()))
        if any(f.pub == pub for f in self._received):
            self._received = [f for f in self._received if f.pub != pub]
            self._save_received()
        return c

    # received files whose sender may not know that they arrived
    def add_received(
        self, pub: bytes, offer: FileOffer, path: Path, now: int | None = None
    ) -> ReceivedFile:
        """Remember a file until `heard`, before its sender is told that it arrived."""
        if pub not in self._contacts:
            raise ConnectionAbortedError("removed meanwhile")
        now = int(time.time()) if now is None else now
        f = ReceivedFile(pub, ReceivedFile.file_id(offer), path, now)
        same = [g for g in self._received if (g.pub, g.file) != (f.pub, f.file)]
        theirs = [g for g in same if g.pub == pub]
        drop = set(theirs[: max(0, len(theirs) + 1 - MAX_UNHEARD)])
        self._received = [g for g in same if g not in drop] + [f]
        self._save_received()
        return f

    def unheard(self, pub: bytes, offer: FileOffer, now: int | None = None) -> ReceivedFile | None:
        """The remembered file that a contact offers again."""
        now = int(time.time()) if now is None else now
        fid = ReceivedFile.file_id(offer)
        for f in self._received:
            if (f.pub, f.file) == (pub, fid) and now - f.at <= UNHEARD_FOR:
                return f
        return None

    def heard(self, f: ReceivedFile) -> None:
        """Forget a file: its sender knows that it arrived, or it isn't there any more."""
        kept = [g for g in self._received if g is not f]
        if len(kept) != len(self._received):
            self._received = kept
            self._save_received()

    def _save_received(self) -> None:
        data = [
            {"pub": f.pub.hex(), "file": f.file, "path": str(f.path), "at": f.at}
            for f in self._received
        ]
        write_private(self.dir / "received.json", json.dumps(data).encode())

    def set_verified(self, pub: bytes, verified: bool) -> Contact:
        c = self._contacts[pub]
        c.verified = verified
        self._save_contacts()
        return c

    def rename(self, pub: bytes, name: str) -> Contact:
        """Give a contact a new local name. Raises ValueError if another contact has it, so names
        stay usable as references."""
        c = self._contacts[pub]
        if any(o.name == name for o in self._contacts.values() if o.pub != pub):
            raise ValueError(name)
        c.name, c.name_suggested = name, False
        self._save_contacts()
        return c

    def unique_name(self, name: str, pub: bytes) -> str:
        """`name`, or `name 2`, `name 3`... if another contact already has it, so names stay
        usable as references. Empty stays empty."""
        if not name:
            return ""
        taken = {c.name for c in self._contacts.values() if c.pub != pub}
        out, i = name, 2
        while out in taken:
            out, i = f"{name} {i}", i + 1
        return out

    def set_hints(self, pub: bytes, hints: tuple[str, ...]) -> bool:
        """Replace a contact's hints with the set it sent about itself (HINTS, §5.2). Writes only
        when they changed."""
        c = self._contacts.get(pub)
        if c is None or not hints or c.hints == hints[:MAX_HINTS]:
            return False
        c.hints = hints[:MAX_HINTS]
        self._save_contacts()
        return True

    def remember_hint(self, pub: bytes, hint: str) -> bool:
        """Put a hint that just worked for a contact first in its stored hints (at most 16), so
        the contact stays reachable after its address changes. Writes only when the hint is new."""
        c = self._contacts.get(pub)
        if c is None or hint in c.hints:
            return False
        c.hints = (hint, *c.hints)[:MAX_HINTS]
        self._save_contacts()
        return True

    def find(self, ref: str) -> Contact:
        """Look a contact up by name, or by a hex prefix of its NodeID (at least 4 characters)."""
        ref_l = ref.lower()
        by_name = [c for c in self._contacts.values() if c.name == ref]
        if len(by_name) == 1:
            return by_name[0]
        if len(ref_l) >= 4:
            by_id = [c for c in self._contacts.values() if c.node_id.hex().startswith(ref_l)]
            if len(by_id) == 1:
                return by_id[0]
            if len(by_id) > 1:
                raise LookupError(f"ambiguous contact {ref!r}")
        raise LookupError(f"no contact {ref!r}")

    # invites
    def add_invite(self, inv: Invite) -> None:
        self._invites.append(inv)
        self._save_invites()

    def redeem(self, secret: bytes, pub: bytes, now: int | None = None) -> bool:
        """Consume a matching, unexpired invite for `pub`. The key that used one gets the same
        answer until it expires (§5.1); anyone else is refused. Compares every secret in constant
        time."""
        now = int(time.time()) if now is None else now
        match = None
        for inv in self._invites:
            if hmac.compare_digest(inv.secret, secret) and not inv.expired(now):
                match = inv
        if match is None:
            again = False
            for u in self._used:
                if hmac.compare_digest(u.secret, secret) and now < u.exp and u.pub == pub:
                    again = True
            return again
        self._invites.remove(match)
        self._used.append(UsedInvite(match.secret, pub, match.exp))
        self._save_used(now)  # first: after a crash in between the invite is still used
        self._save_invites()
        return True
