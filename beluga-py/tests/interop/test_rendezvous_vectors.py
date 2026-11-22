"""spec/vectors/rendezvous.json (§6): the same file beluga-go's rdv tests load."""

import json
from pathlib import Path
from typing import Any

import pytest

from beluga.discovery import rdv

V: dict[str, Any] = json.loads(
    (Path(__file__).resolve().parents[3] / "spec" / "vectors" / "rendezvous.json").read_text()
)


def _keys(name: str) -> rdv.RecordKeys:
    k = V[name]
    return rdv.RecordKeys(bytes.fromhex(k["key_id_hex"]), bytes.fromhex(k["aead_key_hex"]))


def test_pair_secret_both_sides() -> None:
    a_seed, a_pub = bytes.fromhex(V["seed_a_hex"]), bytes.fromhex(V["pub_a_hex"])
    b_seed, b_pub = bytes.fromhex(V["seed_b_hex"]), bytes.fromhex(V["pub_b_hex"])
    want = bytes.fromhex(V["pair_secret_hex"])
    assert rdv.pair_secret(a_seed, a_pub, b_pub) == want
    assert rdv.pair_secret(b_seed, b_pub, a_pub) == want


@pytest.mark.parametrize(
    ("name", "pub"), [("publisher_a", "pub_a_hex"), ("publisher_b", "pub_b_hex")]
)
def test_record_keys(name: str, pub: str) -> None:
    assert rdv.epoch_of(V["now"]) == V["epoch"]
    k = rdv.record_keys(bytes.fromhex(V["pair_secret_hex"]), V["epoch"], bytes.fromhex(V[pub]))
    assert k == _keys(name)
    assert k.dht_key.hex() == V[name]["dht_key_hex"]


@pytest.mark.parametrize("r", V["records"], ids=lambda r: r["name"])
def test_records(r: dict[str, Any]) -> None:
    keys = _keys("publisher_a")
    value = rdv.seal(keys, r["published"], tuple(r["hints"]), bytes.fromhex(r["nonce_hex"]))
    assert value.hex() == r["value_hex"]
    assert len(value) == r["size"]
    assert rdv.open_record(keys, value, V["now"]) == rdv.Record(r["published"], tuple(r["hints"]))
    assert rdv.valid_dht_entry(keys.dht_key, value)


@pytest.mark.parametrize("r", V["invalid"], ids=lambda r: r["name"])
def test_invalid_records_rejected(r: dict[str, str]) -> None:
    with pytest.raises(rdv.RendezvousError):
        rdv.open_record(_keys(r["keys"]), bytes.fromhex(r["value_hex"]), V["now"])
