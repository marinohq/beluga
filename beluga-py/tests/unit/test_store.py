from __future__ import annotations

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
    assert not s.redeem(b"\x02" * 16, now=100)
    assert s.redeem(b"\x01" * 16, now=100)
    assert not Store(tmp_path).redeem(b"\x01" * 16, now=100)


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
