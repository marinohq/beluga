"""Identity file at rest (spec/app-protocol.md §1.1): node-level create, upgrade and refusal."""

from __future__ import annotations

import logging
import stat
from pathlib import Path

import pytest

from beluga.identity import Identity, KdfParams, PassphraseError, file_version
from beluga.node import node as node_mod

FAST = KdfParams(memory_kib=64, passes=1, lanes=1)


@pytest.fixture(autouse=True)
def _fast_kdf(monkeypatch: pytest.MonkeyPatch) -> None:
    # Real files use 64 MiB; the behaviour under test doesn't depend on the cost.
    monkeypatch.setattr("beluga.identity.keys.DEFAULT_KDF", FAST)
    monkeypatch.setattr(Identity.save, "__defaults__", (None, FAST))
    monkeypatch.setattr(Identity.to_encrypted_bytes, "__defaults__", (FAST,))


def test_new_identity_with_passphrase_is_encrypted(tmp_path: Path) -> None:
    ident = node_mod.load_identity(tmp_path, b"pw")
    path = tmp_path / "identity.cbor"
    data = path.read_bytes()
    assert file_version(data) == 2
    assert ident.seed not in data
    assert stat.S_IMODE(path.stat().st_mode) == 0o600
    assert node_mod.load_identity(tmp_path, b"pw").seed == ident.seed


def test_clear_file_is_upgraded_in_place(tmp_path: Path) -> None:
    ident = node_mod.load_identity(tmp_path, None)
    path = tmp_path / "identity.cbor"
    assert file_version(path.read_bytes()) == 1
    again = node_mod.load_identity(tmp_path, b"pw")
    assert again.seed == ident.seed
    assert file_version(path.read_bytes()) == 2
    assert ident.seed not in path.read_bytes()


def test_encrypted_file_needs_the_right_passphrase(tmp_path: Path) -> None:
    node_mod.load_identity(tmp_path, b"pw")
    with pytest.raises(PassphraseError):
        node_mod.load_identity(tmp_path, None)
    with pytest.raises(PassphraseError):
        node_mod.load_identity(tmp_path, b"not it")


def test_clear_file_warns_without_leaking(tmp_path: Path, caplog: pytest.LogCaptureFixture) -> None:
    with caplog.at_level(logging.WARNING):
        ident = node_mod.load_identity(tmp_path, None)
    assert "BELUGA_PASSPHRASE" in caplog.text
    assert ident.seed.hex() not in caplog.text
