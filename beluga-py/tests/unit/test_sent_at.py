"""sent_at_ms is the sender's clock: whatever it is, the conversation stays readable (QA MF3; the Go
node has the same tests)."""

from __future__ import annotations

import time
from pathlib import Path

import pytest

from beluga.cli import _time
from beluga.identity import Identity
from beluga.node import Config, Message, Node
from beluga.node.node import MAX_SENT_AT_MS, _entry_json
from beluga.store import Contact
from beluga.wire.bodies import ChatMsg, Entry

HOSTILE = [MAX_SENT_AT_MS + 1, 9 * 10**15, 2**53, 2**63, 2**64 - 1]


async def test_received(tmp_path: Path) -> None:
    n = Node(Config(tmp_path, "127.0.0.1:0"))
    pub = Identity.generate().public_key
    n.store.put_contact(Contact(pub, "bob"))
    for i, at in enumerate([0, 1763400000000, MAX_SENT_AT_MS, *HOSTILE]):
        await n._on_chat(pub, i.to_bytes(16), ChatMsg("hi", at))
    want = [0, 1763400000000, MAX_SENT_AT_MS] + [MAX_SENT_AT_MS] * len(HOSTILE)
    assert [m.sent_at_ms for m in n.history("bob")] == want
    assert [m["sent_at_ms"] for m in n.history_page("bob", None, 100, 1 << 20)[0]] == want


@pytest.mark.parametrize("at", HOSTILE)
def test_shown(at: int) -> None:
    m = Message(bytes(16), bytes(32), False, "hi", at)
    assert m.public()["sent_at_ms"] == MAX_SENT_AT_MS


@pytest.mark.parametrize("tz", ["UTC", "Asia/Tokyo", "America/Los_Angeles"])
@pytest.mark.parametrize("at", [0, MAX_SENT_AT_MS, *HOSTILE, 10**400, -1, -(10**400)])
def test_cli_prints_any_time(at: int, tz: str, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("TZ", tz)
    time.tzset()
    try:
        assert len(_time(at)) == len("12:34:56")
    finally:
        monkeypatch.undo()
        time.tzset()


def test_share_numbers() -> None:
    e = _entry_json(Entry("x", False, 2**64 - 1, 2**64 - 1))
    assert (e["size"], e["mtime"]) == (2**53 - 1, MAX_SENT_AT_MS // 1000)
    e = _entry_json(Entry("x", False, 5, 1763400000))
    assert (e["size"], e["mtime"]) == (5, 1763400000)
