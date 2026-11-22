"""Public Noise vectors (cacophony, public domain), filtered to the suites beluga-py uses."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey

from beluga.crypto import HandshakeState

VECTORS = json.loads((Path(__file__).parent / "noise" / "cacophony.json").read_text())["vectors"]


def _key(v: dict[str, Any], name: str) -> X25519PrivateKey | None:
    return X25519PrivateKey.from_private_bytes(bytes.fromhex(v[name])) if name in v else None


@pytest.mark.parametrize("v", VECTORS, ids=[v["protocol_name"] for v in VECTORS])
def test_cacophony(v: dict[str, Any]) -> None:
    _, pattern, _, _, hash_name = v["protocol_name"].split("_")
    rs = bytes.fromhex(v["init_remote_static"]) if "init_remote_static" in v else None
    init = HandshakeState(
        pattern,
        initiator=True,
        prologue=bytes.fromhex(v["init_prologue"]),
        s=_key(v, "init_static"),
        rs=rs,
        e=_key(v, "init_ephemeral"),
        hash_name=hash_name,
    )
    resp = HandshakeState(
        pattern,
        initiator=False,
        prologue=bytes.fromhex(v["resp_prologue"]),
        s=_key(v, "resp_static"),
        e=_key(v, "resp_ephemeral"),
        hash_name=hash_name,
    )
    msgs = v["messages"]
    i = 0
    while not init.finished:
        w, r = (init, resp) if i % 2 == 0 else (resp, init)
        payload = bytes.fromhex(msgs[i]["payload"])
        ct = w.write_message(payload)
        assert ct.hex() == msgs[i]["ciphertext"], f"handshake message {i}"
        assert r.read_message(ct) == payload
        i += 1
    assert resp.finished
    ik, rk = init.split(), resp.split()
    assert ik.handshake_hash.hex() == v["handshake_hash"]
    for j in range(i, len(msgs)):
        sender, receiver = (ik, rk) if j % 2 == 0 else (rk, ik)
        payload = bytes.fromhex(msgs[j]["payload"])
        ct = sender.send.encrypt_with_ad(b"", payload)
        assert ct.hex() == msgs[j]["ciphertext"], f"transport message {j}"
        assert receiver.recv.decrypt_with_ad(b"", ct) == payload
