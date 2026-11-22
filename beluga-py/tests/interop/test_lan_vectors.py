"""spec/vectors/lan.json (§7): the same file beluga-go's lan tests load."""

import json
from pathlib import Path
from typing import Any

import pytest

from beluga.discovery import lan, rdv
from beluga.identity import Identity

V: dict[str, Any] = json.loads(
    (Path(__file__).resolve().parents[3] / "spec" / "vectors" / "lan.json").read_text()
)


def _hex(k: str) -> bytes:
    return bytes.fromhex(V[k])


def test_keys_and_tag() -> None:
    a, b = Identity(_hex("a_seed_hex")), Identity(_hex("b_seed_hex"))
    secret = rdv.pair_secret(b.seed, b.public_key, a.public_key)  # computed on B's side
    assert secret == _hex("pair_secret_hex")
    assert lan.lan_key(secret, a.public_key) == _hex("lan_key_a_to_b_hex")
    assert lan.lan_key(secret, b.public_key) == _hex("lan_key_b_to_a_hex")
    assert lan.tag(_hex("lan_key_a_to_b_hex"), _hex("nonce_hex")) == _hex("tag_a_to_b_hex")


def test_beacon_is_recognised_by_b_only() -> None:
    a = Identity(_hex("a_seed_hex"))
    b = lan.decode(bytes.fromhex(V["beacon"]["hex"]))
    assert (b.port, b.transport, b.nonce) == (7400, 0, _hex("nonce_hex"))
    assert lan.encode(b).hex() == V["beacon"]["hex"]
    assert lan.recognise(b, {a.public_key: _hex("lan_key_a_to_b_hex")}) == a.public_key
    assert lan.recognise(b, {a.public_key: _hex("lan_key_b_to_a_hex")}) is None
    assert lan.decode(_hex("valid_libp2p_beacon_hex")).transport == lan.TRANSPORT_LIBP2P


@pytest.mark.parametrize("case", V["invalid_beacons"], ids=lambda c: c["name"])
def test_invalid_beacons(case: dict[str, str]) -> None:
    with pytest.raises(lan.BeaconError):
        lan.decode(bytes.fromhex(case["beacon_hex"]))
