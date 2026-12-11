"""Message type numbers (spec/app-protocol.md §5)."""

from enum import IntEnum


class MsgType(IntEnum):
    PING = 1
    PONG = 2
    # 3 and 4 were INVITE_REDEEM/INVITE_RESULT in 0.1.0: retired, never reused (ADR 0012).
    INVITE_REDEEM = 5
    INVITE_RESULT = 6
    CHAT_MSG = 10
    CHAT_ACK = 11
    HINTS = 12
    # Chat 0.3.0, the conversation log (spec §5.6). CHAT_MSG (10) is 0.2.0's message.
    TEXT = 13
    REACT = 14
    EDIT = 15
    DELETE = 16
    READ = 17
    STICKER = 18
    FILE_OFFER = 20
    FILE_ACCEPT = 21
    CHUNK_REQ = 22
    CHUNK = 23
    FILE_DONE = 24
    # Files 0.3.0 (spec §5.7): the offer with what the file is. FILE_OFFER (20) is 0.2.0's.
    FILE_OFFER_3 = 25
    SHARE_WALK = 30
    SHARE_STAT = 31
    SHARE_READDIR = 32
    SHARE_ENTRIES = 33
    SHARE_READ = 34
    SHARE_ERROR = 35
    PROFILE = 40
    PICTURE_GET = 41
    PICTURE = 42
