from __future__ import annotations

import errno
import os
from pathlib import Path

import pytest

from beluga.discovery import Invite
from beluga.identity import Identity
from beluga.store import Contact, Store


def test_contacts_persist_with_0600(tmp_path: Path) -> None:
    s = Store(tmp_path)
    pub = Identity.generate().public_key
    s.put_contact(Contact(pub, "bob", ("10.0.0.2:7400",)))
    assert (tmp_path / "contacts.json").stat().st_mode & 0o777 == 0o600
    again = Store(tmp_path)
    assert again.find("bob").pub == pub
    assert again.find(again.find("bob").node_id.hex()[:6]).name == "bob"
    with pytest.raises(LookupError):
        again.find("ab")


def test_redeem_once_and_not_expired(tmp_path: Path) -> None:
    s = Store(tmp_path)
    pub = Identity.generate().public_key
    live = Invite(pub, (), b"\x01" * 16, 2_000_000_000)
    dead = Invite(pub, (), b"\x02" * 16, 10)
    s.add_invite(live)
    s._invites.append(dead)
    bob, eve = b"\x0b" * 32, b"\x0e" * 32
    assert not s.redeem(b"\x02" * 16, bob, now=100)
    assert s.redeem(b"\x01" * 16, bob, now=100)
    assert not Store(tmp_path).redeem(b"\x01" * 16, eve, now=100)


def test_verified_persists_and_survives_re_redeem(tmp_path: Path) -> None:
    s = Store(tmp_path)
    pub = Identity.generate().public_key
    s.put_contact(Contact(pub, "bob"))
    assert not s.find("bob").verified
    s.set_verified(pub, True)
    assert Store(tmp_path).find("bob").verified
    s.put_contact(Contact(pub, ""))  # a fresh invite redeemed again: still verified
    assert Store(tmp_path).find("bob").public()["verified"] is True
    s.set_verified(pub, False)
    assert not Store(tmp_path).find("bob").verified


def test_redeem_again_by_the_same_key(tmp_path: Path) -> None:
    """An invitee whose INVITE_RESULT was lost tries again (app-protocol §5.1); it stays one-time
    for everyone else, and a removed contact doesn't come back with it."""
    s = Store(tmp_path)
    bob, eve = (Identity.generate().public_key for _ in range(2))
    secret = b"\x01" * 16
    s.add_invite(Invite(eve, (), secret, 2_000_000_000))
    assert s.redeem(secret, bob, now=100)
    s.put_contact(Contact(bob, "bob"))
    for again in (s, Store(tmp_path)):
        assert again.redeem(secret, bob, now=100)
        assert not again.redeem(secret, eve, now=100)
        assert not again.redeem(b"\x03" * 16, bob, now=100)
        assert not again.redeem(secret, bob, now=2_000_000_000)
    assert (tmp_path / "used_invites.json").stat().st_mode & 0o777 == 0o600
    s.remove_contact(bob)
    for gone in (s, Store(tmp_path)):
        assert not gone.redeem(secret, bob, now=100)


def test_used_invite_stays_used_after_a_crash(tmp_path: Path) -> None:
    """The node dies after it noted who used the invite and before it dropped the invite."""
    s = Store(tmp_path)
    bob, eve = (Identity.generate().public_key for _ in range(2))
    secret = b"\x01" * 16
    s.add_invite(Invite(eve, (), secret, 2_000_000_000))
    before = (tmp_path / "invites.json").read_bytes()
    assert s.redeem(secret, bob, now=100)
    (tmp_path / "invites.json").write_bytes(before)
    again = Store(tmp_path)
    assert not again.redeem(secret, eve, now=100)
    assert again.redeem(secret, bob, now=100)


def test_a_full_disk_keeps_the_old_file(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """A write that takes only a part of the data must not replace a good file with the part."""
    s = Store(tmp_path)
    s.put_contact(Contact(Identity.generate().public_key, "bob"))
    real, wrote = os.write, 0

    def nearly_full(fd: int, data: bytes) -> int:
        nonlocal wrote
        if wrote >= 20:
            raise OSError(errno.ENOSPC, "no space left on device")
        wrote += (n := real(fd, bytes(data[:20])))
        return n

    monkeypatch.setattr(os, "write", nearly_full)
    with pytest.raises(OSError, match="no space"):
        s.put_contact(Contact(Identity.generate().public_key, "carol"))
    monkeypatch.undo()
    assert [c.name for c in Store(tmp_path).contacts()] == ["bob"]
