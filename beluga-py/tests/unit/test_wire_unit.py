import pytest

from beluga.discovery import Invite
from beluga.wire import MAX_MESSAGE, Envelope, MsgType, WireError, decode_message, encode_message


def test_roundtrip_random_id() -> None:
    env = Envelope(t=MsgType.CHAT_MSG, body={0: "hi", 1: 1})
    assert len(env.id) == 16
    assert decode_message(encode_message(env)) == env


def test_too_large_rejected_on_encode() -> None:
    with pytest.raises(WireError):
        encode_message(Envelope(t=MsgType.CHAT_MSG, body={0: "x" * MAX_MESSAGE}))


def test_invite_expiry() -> None:
    inv = Invite(b"\x01" * 32, (), b"\x02" * 16, exp=100)
    assert inv.expired(now=100)
    assert not inv.expired(now=99)
