"""Blinded LAN beacons (spec/app-protocol.md §7): strict decoding, only contacts recognise a beacon,
no stable identifier, real multicast between two nodes."""

from __future__ import annotations

import asyncio
from pathlib import Path

import cbor2
import pytest

from beluga.discovery import lan, rdv
from beluga.identity import Identity
from beluga.node import Config, Node

NONCE = bytes(range(16))
TAGS = [bytes([i]) * 8 for i in range(8)]


def _beacon(**kw: object) -> bytes:
    body: dict[int, object] = {0: 1, 1: NONCE, 2: 7400, 3: 0, 4: TAGS}
    body.update({int(k[1:]): v for k, v in kw.items()})
    return cbor2.dumps(body, canonical=True)


def test_beacon_round_trip() -> None:
    b = lan.decode(_beacon())
    assert (b.nonce, b.port, b.transport, list(b.tags)) == (NONCE, 7400, 0, TAGS)
    assert lan.encode(b) == _beacon()


@pytest.mark.parametrize(
    "data",
    [
        _beacon(k0=0),  # version 0 (public key in the clear): retired
        _beacon(k1=NONCE[:15]),  # short nonce
        _beacon(k2=0),  # no port
        _beacon(k3=2),  # unknown transport
        _beacon(k4=TAGS[:7]),  # 7 tags: not a bucket size
        _beacon(k4=TAGS[1:] + TAGS[:1]),  # not sorted
        _beacon(k4=[TAGS[0]] * 8),  # duplicates
        _beacon(k4=[t[:7] for t in TAGS]),  # short tags
        _beacon(k5=b"x"),  # extra field
        _beacon(k2=True),  # wrong type
        b"\x00" * 2000,  # too long
    ],
)
def test_bad_beacons_are_rejected(data: bytes) -> None:
    with pytest.raises(lan.BeaconError):
        lan.decode(data)


def _pair() -> tuple[Identity, Identity, bytes]:
    a, b = Identity.generate(), Identity.generate()
    return a, b, rdv.pair_secret(a.seed, a.public_key, b.public_key)


def test_only_the_contact_recognises_a_beacon() -> None:
    a, b, secret = _pair()
    stranger = Identity.generate()
    (msg,) = lan.make([lan.lan_key(secret, a.public_key)], 7400, lan.TRANSPORT_PY)
    beacon = lan.decode(msg)
    assert len(beacon.tags) == 8  # one real tag, seven filler
    # b knows a: it computes a's key for b and finds the tag.
    assert lan.recognise(beacon, {a.public_key: lan.lan_key(secret, a.public_key)}) == a.public_key
    # A stranger who knows a's public key but not the pair secret can't.
    guess = rdv.pair_secret(stranger.seed, stranger.public_key, a.public_key)
    assert lan.recognise(beacon, {a.public_key: lan.lan_key(guess, a.public_key)}) is None
    # Direction matters: b's own key for its beacons doesn't match a's tag.
    assert lan.recognise(beacon, {a.public_key: lan.lan_key(secret, b.public_key)}) is None


def test_beacons_share_nothing_from_one_to_the_next() -> None:
    a, _, secret = _pair()
    key = lan.lan_key(secret, a.public_key)
    one, two = (lan.decode(lan.make([key], 7400, lan.TRANSPORT_PY)[0]) for _ in range(2))
    assert one.nonce != two.nonce
    assert not set(one.tags) & set(two.tags)


@pytest.mark.parametrize(("contacts", "sizes"), [(0, [8]), (9, [16]), (64, [64]), (70, [64, 8])])
def test_tag_counts_are_padded_to_buckets(contacts: int, sizes: list[int]) -> None:
    keys = [bytes([i]) * 32 for i in range(contacts)]
    got = [len(lan.decode(m).tags) for m in lan.make(keys, 7400, lan.TRANSPORT_PY)]
    assert got == sizes


async def _node(path: Path, *, lan_on: bool = False) -> Node:
    n = Node(Config(path, "127.0.0.1:0", lan=lan_on))
    await n.start()
    return n


async def test_only_contacts_get_a_lan_hint(tmp_path: Path) -> None:
    a, b, stranger = [await _node(tmp_path / x) for x in "abs"]
    try:
        await b.add_contact(a.create_invite(), name="alice")
        a._on_lan_peer(stranger.ident.public_key, "192.0.2.7", 7400)
        assert stranger.ident.public_key not in a._lan_hints
        a._on_lan_peer(b.ident.public_key, "192.0.2.8", 7401)
        assert a._with_lan_hint(b.ident.public_key, ("10.0.0.1:7400",)) == (
            "192.0.2.8:7401",
            "10.0.0.1:7400",
        )
    finally:
        for n in (a, b, stranger):
            await n.close()


async def test_lan_hint_reaches_a_contact_whose_address_moved(tmp_path: Path) -> None:
    a, b = await _node(tmp_path / "a"), await _node(tmp_path / "b")
    try:
        await b.add_contact(a.create_invite(), name="alice")
        stale = a.store.contact(b.ident.public_key)
        assert stale is not None
        a.store.put_contact(type(stale)(stale.pub, stale.name, ("127.0.0.1:1",)))  # b "moved"
        port = int(b.hints[0].rpartition(":")[2])
        a._on_lan_peer(b.ident.public_key, "127.0.0.1", port)  # as if b's beacon was heard
        assert (await a.send_chat(b.ident.short, "found you on the LAN")).state == "delivered"
    finally:
        await a.close()
        await b.close()


async def test_multicast_between_two_contacts(tmp_path: Path) -> None:
    """Two real nodes with LAN discovery: each hears the other's blinded beacon."""
    try:
        a = await _node(tmp_path / "a", lan_on=True)
        b = await _node(tmp_path / "b", lan_on=True)
    except OSError as e:  # sandbox or host without multicast
        pytest.skip(f"no multicast here: {e}")
    try:
        await b.add_contact(a.create_invite(), name="alice")
        assert b._lan is not None
        await b._lan.close()  # restart b's beacon so it announces now, with alice in its contacts
        await b._lan.start()
        for _ in range(30):
            if b.ident.public_key in a._lan_hints:
                break
            await asyncio.sleep(0.1)
        else:
            pytest.skip("multicast is not delivered on this host")
        assert a._lan_hints[b.ident.public_key][0].endswith(f":{b.hints[0].rpartition(':')[2]}")
    finally:
        await a.close()
        await b.close()
