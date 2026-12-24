"""Golden vectors from spec/vectors: the same files beluga-go's tests load."""

import asyncio
import hashlib
import json
from pathlib import Path
from typing import Any

import cbor2
import pytest

from beluga.discovery import Invite, InviteError
from beluga.discovery.invite import web_link
from beluga.identity import (
    Identity,
    IdentityError,
    KdfParams,
    PassphraseError,
    file_version,
)
from beluga.wire import (
    Envelope,
    WireError,
    decode_message,
    encode_envelope,
    encode_message,
    padded_size,
)
from beluga.wire.bodies import parse_body
from beluga.wire.envelope import read_message

VECTORS = Path(__file__).resolve().parents[3] / "spec" / "vectors"


def load(name: str) -> Any:
    return json.loads((VECTORS / name).read_text())


@pytest.mark.parametrize("v", load("identity.json")["vectors"], ids=lambda v: v["name"])
def test_identity(v: dict[str, Any], tmp_path: Path) -> None:
    ident = Identity(bytes.fromhex(v["seed_hex"]))
    assert ident.public_key.hex() == v["public_key_hex"]
    assert ident.node_id.hex() == v["node_id_hex"]
    assert ident.short == v["short"]
    assert ident.to_bytes().hex() == v["file_hex"]
    f = tmp_path / "identity.cbor"
    ident.save(f)
    assert f.stat().st_mode & 0o777 == 0o600
    assert Identity.load(f) == ident
    assert v["seed_hex"] not in repr(ident)


ENCRYPTED = load("identity.json")["encrypted"]


@pytest.mark.parametrize("v", ENCRYPTED["valid"], ids=lambda v: v["name"])
def test_encrypted_identity(v: dict[str, Any]) -> None:
    seed = bytes.fromhex(ENCRYPTED["seed_hex"])
    params = KdfParams(memory_kib=v["memory_kib"], passes=v["passes"], lanes=v["lanes"])
    file = Identity(seed).to_encrypted_bytes(
        v["passphrase"].encode(),
        params,
        salt=bytes.fromhex(v["salt_hex"]),
        nonce=bytes.fromhex(v["nonce_hex"]),
    )
    assert file.hex() == v["file_hex"]
    assert Identity.from_bytes(file, v["passphrase"].encode()).seed == seed
    assert file_version(file) == 2


@pytest.mark.parametrize("v", ENCRYPTED["reject"], ids=lambda v: v["name"])
def test_encrypted_identity_rejected(v: dict[str, str]) -> None:
    exc = PassphraseError if v["error"] == "passphrase" else IdentityError
    with pytest.raises(exc):
        Identity.from_bytes(bytes.fromhex(v["file_hex"]), v["passphrase"].encode())


@pytest.mark.parametrize("v", load("envelope.json")["vectors"], ids=lambda v: v["name"])
def test_envelope(v: dict[str, Any]) -> None:
    env = Envelope(
        t=v["t"],
        body=cbor2.loads(bytes.fromhex(v["body_cbor_hex"])),
        id=bytes.fromhex(v["id_hex"]),
        v=v["v"],
    )
    assert encode_envelope(env).hex() == v["envelope_cbor_hex"]
    msg = encode_message(env)
    assert len(msg) - 4 == v["padded_len"]
    assert hashlib.sha256(msg).hexdigest() == v["message_sha256"]
    assert msg.hex() == v["message_hex"]
    assert decode_message(msg) == env


async def test_read_message_stream() -> None:
    v = load("envelope.json")["vectors"][0]
    reader = asyncio.StreamReader()
    reader.feed_data(bytes.fromhex(v["message_hex"]))
    reader.feed_eof()
    env = await read_message(reader)
    assert env.id.hex() == v["id_hex"]


def test_padding_sizes() -> None:
    for s in load("padding.json")["sizes"]:
        assert padded_size(s["content_len"]) == s["padded_len"]


@pytest.mark.parametrize("v", load("padding.json")["invalid_messages"], ids=lambda v: v["name"])
def test_invalid_messages_rejected(v: dict[str, str]) -> None:
    with pytest.raises(WireError):
        decode_message(bytes.fromhex(v["message_hex"]))


@pytest.mark.parametrize("v", load("invite.json")["vectors"], ids=lambda v: v["name"])
def test_invite(v: dict[str, Any]) -> None:
    inv = Invite(
        bytes.fromhex(v["pub_hex"]), tuple(v["hints"]), bytes.fromhex(v["secret_hex"]), v["exp"]
    )
    assert inv.to_uri() == v["uri"]
    assert Invite.from_uri(v["uri"]) == inv
    upper = "beluga://invite/" + v["uri"].removeprefix("beluga://invite/").upper()
    assert Invite.from_uri(upper) == inv
    assert v["secret_hex"] not in repr(inv)
    assert web_link(v["uri"]) == v["link"]
    assert Invite.from_uri(v["link"]) == inv


@pytest.mark.parametrize("v", load("invite.json")["invalid_uris"], ids=lambda v: v["name"])
def test_invalid_invites_rejected(v: dict[str, str]) -> None:
    with pytest.raises(InviteError):
        Invite.from_uri(v["uri"])


@pytest.mark.parametrize("v", load("messages.json")["vectors"], ids=lambda v: v["name"])
def test_message_bodies(v: dict[str, Any]) -> None:
    env = decode_message(bytes.fromhex(v["message_hex"]))
    assert env.t == v["t"]
    assert env.id.hex() == v["id_hex"]
    body = parse_body(env)
    assert body.envelope(env.id) == env
    assert encode_message(body.envelope(env.id)).hex() == v["message_hex"]
    assert cbor2.dumps(body.to_body(), canonical=True).hex() == v["body_cbor_hex"]


@pytest.mark.parametrize("v", load("messages.json")["invalid_bodies"], ids=lambda v: v["name"])
def test_invalid_bodies_rejected(v: dict[str, Any]) -> None:
    env = Envelope(t=v["t"], body=cbor2.loads(bytes.fromhex(v["body_cbor_hex"])), id=bytes(16))
    with pytest.raises(WireError):
        parse_body(env)
