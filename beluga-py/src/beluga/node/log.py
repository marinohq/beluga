"""The conversation log (app-protocol §5.6, ADR 0019): the rules for reactions, edits and deletes,
and how a message or event is written for each chat version. Mirrors beluga-go/internal/store/log.go
and internal/node/log.go."""

from __future__ import annotations

import dataclasses
from dataclasses import dataclass
from typing import TYPE_CHECKING

from beluga.wire.bodies import (
    MAX_LAMPORT,
    Body,
    ChatMsg,
    Delete,
    Edit,
    React,
    Read,
    Sticker,
    Text,
)
from beluga.wire.types import MsgType

if TYPE_CHECKING:
    from beluga.node.node import Message

MAX_ORPHANS = 256  # a contact's events waiting for their target, per conversation
ORPHAN_TTL = 7 * 24 * 3600.0  # seconds

APPLIED, STALE, REFUSED, ORPHAN = "applied", "stale", "refused", "orphan"


@dataclass(frozen=True, slots=True)
class Event:
    """A reaction, edit, delete or read receipt."""

    id: bytes
    contact: bytes
    t: MsgType
    target: bytes = b""
    emoji: str = ""
    text: str = ""
    lamport: int = 0


def tick(counter: int) -> int:
    return min(counter + 1, MAX_LAMPORT)


def apply_to(m: Message, e: Event, from_contact: bool) -> tuple[Message, str]:
    """Message `m` after event `e`, and what happened: only the maker's own messages can be edited
    or deleted, only texts edited, the higher Lamport value wins, and a deleted message keeps only
    its mark."""
    own = m.outgoing != from_contact  # the event's maker sent m
    if e.t == MsgType.REACT:
        old = m.theirs if from_contact else m.mine
        if m.deleted or (old is not None and old[1] >= e.lamport):
            return m, STALE
        r = (e.emoji, e.lamport)
        return dataclasses.replace(m, theirs=r) if from_contact else dataclasses.replace(
            m, mine=r
        ), APPLIED
    if e.t == MsgType.EDIT:
        if not own or m.sticker is not None or m.file is not None:
            return m, REFUSED
        if m.deleted or m.edit_l >= e.lamport:
            return m, STALE
        return dataclasses.replace(m, text=e.text, edited=True, edit_l=e.lamport), APPLIED
    if e.t == MsgType.DELETE:
        if not own or (m.file is not None and m.state == "sending"):
            return m, REFUSED
        if m.deleted:
            return m, STALE
        return dataclasses.replace(
            m,
            text="",
            file=None,
            reply_to=b"",
            sticker=None,
            edited=False,
            edit_l=0,
            mine=None,
            theirs=None,
            deleted=True,
        ), APPLIED
    return m, REFUSED


def body_for(m: Message, log: bool) -> Body:
    """A stored message as the stream's version writes it. A 0.2.0 contact gets texts without
    their reply and stickers as a short text."""
    lamport = max(m.lamport, 1)
    if log and m.sticker is not None:
        return Sticker(m.sticker[0], m.sticker[1], m.reply_to, m.sent_at_ms, lamport)
    if log:
        return Text(m.text, m.sent_at_ms, m.reply_to, lamport)
    if m.sticker is not None:
        return ChatMsg("[sticker]", m.sent_at_ms)
    return ChatMsg(m.text, m.sent_at_ms)


def event_body(e: Event) -> Body:
    if e.t == MsgType.REACT:
        return React(e.target, e.emoji, e.lamport)
    if e.t == MsgType.EDIT:
        return Edit(e.target, e.text, e.lamport)
    if e.t == MsgType.DELETE:
        return Delete(e.target, e.lamport)
    return Read(e.lamport)


def event_name(t: MsgType) -> str:
    return {MsgType.REACT: "react", MsgType.EDIT: "edit", MsgType.DELETE: "delete"}.get(t, "read")
