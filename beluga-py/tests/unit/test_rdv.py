"""Blinded rendezvous (spec/app-protocol.md §6): limits, epochs and what a DHT peer can check."""

import pytest

from beluga.discovery import rdv
from beluga.identity import Identity


def _pair() -> tuple[Identity, Identity, bytes]:
    a, b = Identity.generate(), Identity.generate()
    return a, b, rdv.pair_secret(a.seed, a.public_key, b.public_key)


def test_keys_change_every_epoch_and_direction() -> None:
    a, b, s = _pair()
    k = rdv.record_keys(s, 10, a.public_key)
    assert k != rdv.record_keys(s, 11, a.public_key)
    assert k != rdv.record_keys(s, 10, b.public_key)
    assert "key" not in repr(k).lower().replace("recordkeys", "")


def test_third_party_cannot_open() -> None:
    a, b, s = _pair()
    c = Identity.generate()
    other = rdv.pair_secret(c.seed, c.public_key, b.public_key)
    value = rdv.seal(rdv.record_keys(s, 5, a.public_key), 5 * rdv.EPOCH_SECONDS, ("h",))
    with pytest.raises(rdv.RendezvousError):
        rdv.open_record(rdv.record_keys(other, 5, a.public_key), value, 5 * rdv.EPOCH_SECONDS)


def test_random_nonce_and_fixed_sizes() -> None:
    a, _, s = _pair()
    k = rdv.record_keys(s, 1, a.public_key)
    v1, v2 = rdv.seal(k, 0, ("x",)), rdv.seal(k, 0, ("x",))
    assert v1 != v2
    assert len(v1) == len(v2) == 284


def test_hint_limits() -> None:
    a, _, s = _pair()
    k = rdv.record_keys(s, 1, a.public_key)
    for hints in ((), tuple("h" for _ in range(17)), ("x" * 257,)):
        with pytest.raises(rdv.RendezvousError):
            rdv.seal(k, 0, hints)
    rdv.seal(k, 0, tuple("x" * 256 for _ in range(3)))  # fits the 1024 bucket


def test_too_large_body_rejected() -> None:
    a, _, s = _pair()
    with pytest.raises(rdv.RendezvousError):
        rdv.seal(rdv.record_keys(s, 1, a.public_key), 0, tuple("x" * 256 for _ in range(16)))


def test_same_key_refused() -> None:
    a = Identity.generate()
    with pytest.raises(rdv.RendezvousError):
        rdv.pair_secret(a.seed, a.public_key, a.public_key)


@pytest.mark.parametrize(
    ("key", "size", "ok"),
    [
        (rdv.KEY_PREFIX + bytes(32), 284, True),
        (rdv.KEY_PREFIX + bytes(31), 284, False),
        (b"/other/" + bytes(32), 284, False),
        (rdv.KEY_PREFIX + bytes(32), 300, False),
    ],
)
def test_dht_validation(key: bytes, size: int, ok: bool) -> None:
    assert rdv.valid_dht_entry(key, bytes(size)) is ok
