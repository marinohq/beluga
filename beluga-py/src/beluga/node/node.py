"""A Beluga node: identity, store, TCP listener, and the contact/chat/filex protocols.

Inbound connections are handled in tasks owned by the asyncio server. Outbound operations run in
the caller's task (normally an API request). Events fan out to subscriber queues.
"""

from __future__ import annotations

import asyncio
import contextlib
import dataclasses
import itertools
import json
import logging
import os
import secrets
import shutil
import time
from collections.abc import AsyncIterator, Iterator
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from beluga import chat, filex, profile
from beluga.discovery import lan, rdv
from beluga.discovery.invite import Invite, InviteError
from beluga.discovery.lan import LanBeacon
from beluga.filex import share
from beluga.identity import Identity, file_version, safety_number
from beluga.nat import punch
from beluga.nat.relay import Pipe, RelayHint
from beluga.node import log as clog
from beluga.node.datadir import lock_data_dir, sweep_parts
from beluga.node.errors import NodeError
from beluga.node.limits import (
    ACCEPTED_WAIT,
    CHAT_DISK_RESERVE,
    DISK_RESERVE,
    MAX_HANDSHAKES,
    MAX_OFFERS_PER_CONTACT,
    MAX_OFFERS_TOTAL,
    SLOT_WAIT,
    Bucket,
    ChatBudgets,
    SeenIds,
    TransferSlots,
)
from beluga.node.mime import KIND_NAMES, kind_of, media_for_name, media_of, mime_of
from beluga.node.outbox import Outbox
from beluga.node.presence import Presence
from beluga.node.relaying import Attachments, RelayService, connect_via
from beluga.session import (
    PROTO_CHAT,
    PROTO_CHAT_LOG,
    PROTO_CONTACT,
    PROTO_FILEX,
    PROTO_FILEX3,
    PROTO_PROFILE,
    PROTO_PUNCH,
    PROTO_RELAY,
    HandshakeError,
    SecureStream,
    initiate,
    respond,
    short_pub,
)
from beluga.store import Contact, ReceivedFile, Store
from beluga.transport import TcpConn, bluetooth, dial, join_addr, listen
from beluga.transport.base import Conn
from beluga.transport.tcp import (
    bound_port,
    listens_v6,
    primary_ip,
    primary_ip6,
    public_ipv6,
    split_addr,
)
from beluga.wire import WireError
from beluga.wire.bodies import (
    MAX_DURATION_MS,
    MAX_EMOJI,
    MAX_LAMPORT,
    MAX_TEXT,
    Body,
    ChatMsg,
    Delete,
    Edit,
    Entry,
    FileOffer,
    FileOffer3,
    InviteRedeem,
    InviteResult,
    Profile,
    React,
    Read,
    Sticker,
    Text,
    expect,
    valid_display_name,
    valid_portrait,
    valid_share_path,
)
from beluga.wire.types import MsgType

log = logging.getLogger(__name__)

DIAL_STAGGER = 0.5
GOODBYE_WAIT = 30.0  # how long a sender may take to close the stream after FILE_DONE
LAN_HINT_TTL_S = 600.0  # how long an address heard from a contact's LAN beacon is tried first

EVENT_QUEUE = 256
HISTORY_LIMIT = 1000
# The last time a message is shown with, the end of the year 9999: sent_at_ms is the sender's clock
# (§5.2) and can be anything, and a client may not be able to read or print what is beyond this.
MAX_SENT_AT_MS = 253402300799999
MAX_JSON_INT = 2**53 - 1  # the largest number that every JSON reader gets right
MAX_FILE_ATTEMPTS = 5  # broken transfers of one file item before the outbox gives up
AUTO_ACCEPT = 25 << 20  # incoming files up to 25 MiB are accepted without asking (§5.3)


class FileGoneError(NodeError):
    """The file of a file item is no longer on disk."""


# A delivery that fails in any of these ways leaves the message pending (the outbox retries it).
_UNDELIVERED = (
    NodeError,
    WireError,
    TimeoutError,
    asyncio.IncompleteReadError,
    ConnectionError,
    OSError,
)


@dataclass(frozen=True, slots=True)
class Message:
    id: bytes
    contact: bytes  # peer public key
    outgoing: bool
    text: str
    sent_at_ms: int
    state: str = "received"  # outgoing: "pending" until the contact ACKs it, then "delivered"
    # A file item (local-api.md): {name, size, path, transfer}; text is "". Outgoing file items are
    # "sending", then "delivered" or "failed".
    file: dict[str, Any] | None = None
    # The conversation log (app-protocol §5.6); none of these for messages from 0.2.0 nodes.
    reply_to: bytes = b""
    lamport: int = 0
    sticker: tuple[int, int] | None = None  # (pack, index); text is ""
    edited: bool = False
    edit_l: int = 0
    deleted: bool = False
    mine: tuple[str, int] | None = None  # (emoji, lamport); "" = removed
    theirs: tuple[str, int] | None = None
    # Arrival order over all conversations (Go: the store's sequence number).
    order: int = field(default_factory=itertools.count(1).__next__, compare=False)

    def public(self) -> dict[str, Any]:
        out: dict[str, Any] = {
            "id": self.id.hex(),
            "contact": short_pub(self.contact),
            "outgoing": self.outgoing,
            "text": self.text,
            "sent_at_ms": min(self.sent_at_ms, MAX_SENT_AT_MS),
            "state": self.state,
        }
        if self.file is not None:
            out["file"] = {
                **self.file,
                "mime": mime_of(self.file["name"]),
                "kind": kind_of(self.file),
            }
        if self.reply_to:
            out["reply_to"] = self.reply_to.hex()
        if self.sticker is not None:
            out["sticker"] = {"pack": self.sticker[0], "index": self.sticker[1]}
        if self.edited:
            out["edited"] = True
        if self.deleted:
            out["deleted"] = True
        reactions = {
            k: r[0] for k, r in (("mine", self.mine), ("theirs", self.theirs)) if r and r[0]
        }
        if reactions:
            out["reactions"] = reactions
        if self.lamport:
            out["lamport"] = self.lamport
        return out


@dataclass(slots=True)
class Config:
    data_dir: Path
    listen: str = "0.0.0.0:7400"
    advertise: tuple[str, ...] = ()  # host:port hints for invites; derived when empty
    downloads: Path | None = None
    max_file_size: int = filex.DEFAULT_MAX_SIZE
    # Larger offers wait for file.accept from the user (local API), at most filex.ACCEPT_TIMEOUT.
    auto_accept: int = AUTO_ACCEPT
    # Encrypts the identity at rest (file version 2). Kept out of repr, so never logged.
    passphrase: bytes | None = field(default=None, repr=False)
    # LAN beacon (opt-in): announces this node's public key and port to the whole LAN.
    lan: bool = False
    # Relay for contacts ("contacts") or not (""): sees their IPs and timing, never contents.
    relay: str = ""
    # Behind a NAT: keep attach streams to contacts who relay, and put relay hints in invites.
    behind_nat: bool = False
    # Bluetooth nearby mode (ADR 0006): listen on RFCOMM, add a bt: hint. Never discoverable.
    nearby: bool = False
    bt_channel: int = bluetooth.DEFAULT_CHANNEL
    # TCP hole punching for file transfers to contacts reached through a relay (ADR 0010).
    holepunch: bool = False


def load_identity(data_dir: Path, passphrase: bytes | None = None) -> Identity:
    """Read <dir>/identity.cbor, creating it on first run.

    With a passphrase the file is kept encrypted (version 2): a new identity is written
    encrypted, and an existing clear (version 1) file is upgraded in place. Without one, a
    version 1 file still works but stays in the clear.
    """
    path = data_dir / "identity.cbor"
    if path.exists():
        data = path.read_bytes()
        ident = Identity.from_bytes(data, passphrase)
        if passphrase and file_version(data) == 1:
            ident.save(path, passphrase)
            log.info("identity file encrypted at rest (upgraded to version 2)")
        elif not passphrase:
            log.warning("identity file is not encrypted; set BELUGA_PASSPHRASE to encrypt it")
        return ident
    ident = Identity.generate()
    ident.save(path, passphrase)
    if not passphrase:
        log.warning("new identity saved without encryption; set BELUGA_PASSPHRASE to encrypt it")
    return ident


@dataclass(slots=True)
class _Expected:
    """Connections a punch waits for: one future per address. `released` ends the handler that
    accepted one, and `taken` says that the punch uses it."""

    futs: list[asyncio.Future[TcpConn]]
    released: asyncio.Event
    taken: bool = False


@dataclass
class Node:
    cfg: Config
    ident: Identity = field(init=False)
    store: Store = field(init=False)
    share: share.ShareConfig = field(init=False)
    _server: asyncio.Server | None = field(default=None, init=False)
    _subs: set[asyncio.Queue[dict[str, Any]]] = field(default_factory=set, init=False)
    _history: dict[bytes, list[Message]] = field(default_factory=dict, init=False)
    _unread: dict[bytes, list[bytes]] = field(default_factory=dict, init=False)  # IDs, oldest first
    # The conversation log (§5.6), in memory like the history: the Lamport counter and how far the
    # contact read, per contact; the user's events waiting to go; the contact's events waiting for
    # their target (with when they came); and which chat version each contact spoke last.
    _lamport: dict[bytes, int] = field(default_factory=dict, init=False)
    _read_l: dict[bytes, int] = field(default_factory=dict, init=False)
    _events: dict[bytes, list[clog.Event]] = field(default_factory=dict, init=False)
    _orphans: dict[bytes, list[tuple[clog.Event, float]]] = field(default_factory=dict, init=False)
    _chat_proto: dict[bytes, str] = field(default_factory=dict, init=False)
    _filex_proto: dict[bytes, str] = field(default_factory=dict, init=False)
    _port: int = field(default=0, init=False)
    _lan: LanBeacon | None = field(default=None, init=False)
    _lan_hints: dict[bytes, tuple[str, float]] = field(default_factory=dict, init=False)
    _relay: RelayService | None = field(default=None, init=False)
    _attach: Attachments | None = field(default=None, init=False)
    _attach_task: asyncio.Task[None] | None = field(default=None, init=False)
    _bt_server: asyncio.Server | None = field(default=None, init=False)
    _bt_hint: str = field(default="", init=False)
    # The hint that last worked per contact is dialled first, so a dead address ahead of it doesn't
    # cost the 0.5 s stagger on every new stream (Python opens one connection per stream).
    _last_good: dict[bytes, str] = field(default_factory=dict, init=False)
    _seen: SeenIds = field(default_factory=SeenIds, init=False)
    _slots: TransferSlots = field(default_factory=TransferSlots, init=False)
    # files of which it isn't known yet whether the sender heard FILE_DONE
    _goodbyes: dict[tuple[bytes, str], asyncio.Event] = field(default_factory=dict, init=False)
    _open_offers: TransferSlots = field(
        default_factory=lambda: TransferSlots(MAX_OFFERS_PER_CONTACT, MAX_OFFERS_TOTAL), init=False
    )
    _chat_budgets: ChatBudgets = field(default_factory=ChatBudgets, init=False)
    _strangers: Bucket = field(default_factory=Bucket, init=False)
    _handshakes: int = field(default=0, init=False)
    _offers: dict[str, asyncio.Future[bool]] = field(default_factory=dict, init=False)
    _pair_secrets: dict[bytes, bytes] = field(default_factory=dict, repr=False, init=False)
    _punched: set[bytes] = field(default_factory=set, init=False)  # contacts punched this session
    # the PROFILE version last sent per contact this session (§5.5)
    _told_profile: dict[bytes, int] = field(default_factory=dict, init=False)
    # Remote address -> (connection, released): a punch partner whose SYN our listener accepted.
    _punch_waiters: dict[str, tuple[asyncio.Future[TcpConn], asyncio.Event]] = field(
        default_factory=dict, init=False
    )
    _outbox: Outbox = field(init=False)
    _outbox_task: asyncio.Task[None] | None = field(default=None, init=False)
    _presence_task: asyncio.Task[None] | None = field(default=None, init=False)
    presence: Presence = field(init=False)

    def __post_init__(self) -> None:
        self.cfg.data_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(self.cfg.data_dir, 0o700)
        self._lock = lock_data_dir(self.cfg.data_dir)
        try:
            self._open_state()
        except BaseException:
            os.close(self._lock)
            raise

    def _open_state(self) -> None:
        downloads = self.cfg.downloads or self.cfg.data_dir / "downloads"
        sweep_parts(downloads, own=downloads.parent == self.cfg.data_dir)
        self.ident = load_identity(self.cfg.data_dir, self.cfg.passphrase)
        self.store = Store(self.cfg.data_dir)
        self.share = share.ShareConfig.load(self.cfg.data_dir)
        self._outbox = Outbox(self._flush, where=lambda: self.hints)
        self._sending_items: set[bytes] = set()  # file items with a transfer running
        self._file_locks: dict[bytes, asyncio.Lock] = {}  # one round of file retries per contact
        self.presence = Presence(self._presence_changed)

    # lifecycle
    async def start(self) -> None:
        self._server = await listen(self.cfg.listen, self._on_conn)
        self._port = bound_port(self._server)
        self._outbox_task = asyncio.create_task(self._outbox.run())
        self._presence_task = asyncio.create_task(self.presence.run())
        log.info("node %s listening", self.ident.short)
        if self.cfg.lan:
            self._lan = LanBeacon(
                self._port, self._own_lan_keys, self._contact_lan_keys, self._on_lan_peer
            )
            await self._lan.start()
            log.info("LAN beacon on: only contacts can tell this node's beacons apart")
        if self.cfg.nearby:
            await self._start_bluetooth()
        elif self.store.nearby and bluetooth.available():
            try:
                await self._start_bluetooth()
            except OSError as e:  # the radio may be gone since the user turned it on
                log.warning("nearby mode could not start: %s", e)
        if self.cfg.relay == "contacts":
            self._relay = RelayService(self.store.is_contact)
            log.info("relaying for contacts: they will see each other's traffic pass through here")
        elif self.cfg.relay:
            raise NodeError(
                f"unknown relay scope {self.cfg.relay!r} (the prototype relays for contacts only)"
            )
        if self.cfg.behind_nat:
            self._attach = Attachments(
                self.store.contacts, self._dial_relay, self._serve_pipe, self._attach_dial
            )
            self._attach_task = asyncio.create_task(self._attach.run())

    async def close(self) -> None:
        if self._presence_task is not None:
            self._presence_task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await self._presence_task
        if self._outbox_task is not None:
            self._outbox_task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await self._outbox_task
        await self._outbox.close()
        if self._attach_task is not None:
            self._attach_task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await self._attach_task
        if self._attach is not None:
            await self._attach.close()
        if self._lan is not None:
            await self._lan.close()
        await self._stop_bluetooth()
        if self._server is not None:
            self._server.close()
            self._server.close_clients()  # relay attach streams would block wait_closed
            await self._server.wait_closed()
        if self._lock >= 0:  # last: another node may start here now
            os.close(self._lock)
            self._lock = -1

    @property
    def hints(self) -> tuple[str, ...]:
        relayed: tuple[str, ...] = (self._bt_hint,) if self._bt_hint else ()
        relayed += tuple(self._attach.hints()) if self._attach else ()
        if self.cfg.advertise:
            return self.cfg.advertise + relayed
        host = self.cfg.listen.rpartition(":")[0].strip("[]")
        if host not in {"0.0.0.0", "::", ""}:  # noqa: S104 - comparing, not binding
            return (join_addr(host, self._port), *relayed)
        own = [join_addr(primary_ip(), self._port)]
        v6 = primary_ip6() if self._server is not None and listens_v6(self._server) else None
        if v6:
            own.append(join_addr(v6, self._port))  # a phone on mobile data may reach only this one
        return (*own, *relayed)

    def info(self) -> dict[str, Any]:
        return {
            "impl": "beluga-py",
            "node_id": self.ident.node_id.hex(),
            "short": self.ident.short,
            "public_key": self.ident.public_key.hex(),
            "name": self.store.profile_name,
            "portrait": self.store.profile[2],
            "picture": self.store.profile[3].hex(),
            "listen": self.hints,
            "contacts": len(self.store.contacts()),
            "observed": self._attach.observed() if self._attach else [],
            "punched": sorted(short_pub(p) for p in self._punched),
            # What encrypts the identity file; contacts and history are not stored encrypted here.
            "protection": "passphrase" if self.cfg.passphrase else "none",
            "keyring_available": False,
            "backup_made": False,
        }

    # events
    def emit(self, kind: str, **data: Any) -> None:
        if kind == "contact.added" and self._attach is not None:
            self._attach.kick.set()  # the new contact may relay for us
        ev = {"type": kind, "at_ms": chat.now_ms(), **data}
        for q in self._subs:
            with contextlib.suppress(asyncio.QueueFull):  # slow subscribers lose events
                q.put_nowait(ev)

    @contextlib.asynccontextmanager
    async def subscribe(self) -> AsyncIterator[asyncio.Queue[dict[str, Any]]]:
        q: asyncio.Queue[dict[str, Any]] = asyncio.Queue(EVENT_QUEUE)
        self._subs.add(q)
        try:
            yield q
        finally:
            self._subs.discard(q)

    # outbound
    def _pair_secret(self, pub: bytes) -> bytes:
        s = self._pair_secrets.get(pub)
        if s is None:
            s = self._pair_secrets[pub] = rdv.pair_secret(
                self.ident.seed, self.ident.public_key, pub
            )
        return s

    def _own_lan_keys(self) -> list[bytes]:
        """The lan_keys of this node's tags, one per contact (spec §7)."""
        return [
            lan.lan_key(self._pair_secret(c.pub), self.ident.public_key)
            for c in self.store.contacts()
        ]

    def _contact_lan_keys(self) -> dict[bytes, bytes]:
        """Each contact's lan_key for its own tags, by public key."""
        return {c.pub: lan.lan_key(self._pair_secret(c.pub), c.pub) for c in self.store.contacts()}

    def _on_lan_peer(self, pub: bytes, ip: str, port: int) -> None:
        """A beacon from a contact refreshes its address for a while; anyone else is ignored."""
        if not self.store.is_contact(pub):
            return
        self._lan_hints[pub] = (join_addr(ip, port), time.monotonic() + LAN_HINT_TTL_S)
        self._outbox.showed_up(pub)
        log.debug("contact %s found on the LAN", short_pub(pub))  # never the address itself

    def _with_lan_hint(self, pub: bytes, hints: tuple[str, ...]) -> tuple[str, ...]:
        hit = self._lan_hints.get(pub)
        if hit is None or hit[1] < time.monotonic():
            return hints
        return (hit[0], *(h for h in hints if h != hit[0]))

    async def _open(
        self, hints: tuple[str, ...], proto: str, pub: bytes, *, known: bool
    ) -> SecureStream:
        """Open a stream (the dial race below). A file stream that had to go through a relay is
        moved onto a punched direct connection when hole punching works (ADR 0010)."""
        stream = await self._race(hints, proto, pub, known=known)
        if known:
            self.presence.seen(pub)
        used = self._last_good.get(pub, "")
        if not (
            self.cfg.holepunch
            and known
            and proto in (PROTO_FILEX, PROTO_FILEX3)
            and used.startswith("relay:")
        ):
            return stream
        direct = await self._punch(pub, RelayHint.parse(used), proto)
        if direct is None:
            return stream
        await stream.close()
        return direct

    async def _race(
        self, hints: tuple[str, ...], proto: str, pub: bytes, *, known: bool
    ) -> SecureStream:
        """Dial the hints in a staggered race: each starts 0.5 s after the previous, the first
        authenticated stream wins and the others are cancelled. Direct hints come first, relayed
        ones last, so a private address that never answers costs half a second, not a timeout."""
        if known:
            hints = self._with_lan_hint(pub, hints)
        usable = [h for h in hints if not h.startswith("/")]  # libp2p multiaddrs are Go's
        if not bluetooth.available():
            usable = [h for h in usable if not h.startswith("bt:")]
        usable.sort(key=lambda h: (h.startswith("bt:"), h.startswith("relay:")))  # TCP, BT, relay
        last = self._last_good.get(pub)
        if last in usable:
            usable.remove(last)
            usable.insert(0, last)
        if not usable:
            raise NodeError("peer unreachable")
        errors: list[BaseException] = []

        async def attempt(i: int, h: str) -> SecureStream:
            await asyncio.sleep(i * DIAL_STAGGER)
            conn: TcpConn | Pipe | None = None
            try:
                if h.startswith("relay:"):
                    conn = await connect_via(self._dial_relay, RelayHint.parse(h), pub)
                elif h.startswith("bt:"):
                    conn = await bluetooth.dial(bluetooth.BtHint.parse(h))
                else:
                    conn = await dial(h)
                stream = await initiate(conn, self.ident, proto, remote_pub=pub if known else None)
                if not known and not secrets.compare_digest(stream.peer_pub, pub):
                    raise HandshakeError("peer is not the invite's identity")
                self._last_good[pub] = h
                if known and self.store.remember_hint(pub, h):
                    # An authenticated stream proved this address (e.g. from the LAN): keep it.
                    log.debug("contact %s address saved", short_pub(pub))
                return stream
            except BaseException as e:
                if not isinstance(e, asyncio.CancelledError):
                    log.debug("dial attempt failed: %s", type(e).__name__)
                    errors.append(e)
                if conn is not None:
                    await conn.close()
                raise

        tasks = [asyncio.create_task(attempt(i, h)) for i, h in enumerate(usable)]
        winner: SecureStream | None = None
        try:
            for done in asyncio.as_completed(tasks):
                with contextlib.suppress(Exception):
                    winner = await done
                    return winner
        finally:
            for t in tasks:
                t.cancel()
            for r in await asyncio.gather(*tasks, return_exceptions=True):
                if isinstance(r, SecureStream) and r is not winner:
                    await r.close()  # a second attempt that finished in the same instant
        raise NodeError("peer unreachable") from (errors[-1] if errors else None)

    async def _start_bluetooth(self) -> None:
        mac = bluetooth.local_address()
        self._bt_server = await bluetooth.listen(self.cfg.bt_channel, self._on_conn)
        self._bt_hint = str(bluetooth.BtHint(mac, self.cfg.bt_channel))
        log.info(
            "nearby mode on: listening on Bluetooth RFCOMM (the adapter stays non-discoverable)"
        )

    async def _stop_bluetooth(self) -> None:
        server, self._bt_server, self._bt_hint = self._bt_server, None, ""
        if server is not None:
            server.close()
            server.close_clients()
            await server.wait_closed()

    def nearby(self) -> dict[str, bool]:
        """nearby.get: whether nearby mode is on, and whether this system can turn it on."""
        on = self._bt_server is not None
        return {"on": on, "available": on or bluetooth.available()}

    async def set_nearby(self, on: bool) -> dict[str, bool]:
        """Turn nearby mode on or off while the node runs; the choice is kept for the next start."""
        if on and self._bt_server is None:
            if not bluetooth.available():
                raise NodeError("nearby mode is not available on this system")
            try:
                await self._start_bluetooth()
            except OSError as e:
                log.debug("nearby listen failed: %s", e)
                raise NodeError("Bluetooth is not available (is the adapter on?)") from e
        elif not on and self._bt_server is not None:
            await self._stop_bluetooth()
            log.info("nearby mode off")
        self.store.set_nearby(on)
        return self.nearby()

    def rename(self, ref: str, name: str) -> Contact:
        """Give a contact a new local name; nobody else sees it."""
        name = name.strip()
        if not name or not valid_display_name(name):
            raise NodeError("name: 1 to 64 bytes, no control or direction characters")
        c = self._contact(ref)
        try:
            return self.store.rename(c.pub, name)
        except ValueError as e:
            raise NodeError(f"another contact is already called {name!r}") from e

    def set_name(self, name: str) -> str:
        """Set this node's display name, sent to new contacts (§5.1). Empty clears it."""
        name = name.strip()
        if not valid_display_name(name):
            raise NodeError("name: at most 64 bytes, no control or direction characters")
        self.store.set_profile_name(name)
        self._tell_profile_all()  # contacts see the new name (§5.5)
        return name

    def set_portrait(self, portrait: str) -> dict[str, str]:
        """Make a drawn Balu ("wave-3") the profile picture; "" removes it."""
        if not valid_portrait(portrait):
            raise NodeError("portrait: expected <pose>-<digit>")
        if self.store.set_portrait(portrait):
            self._tell_profile_all()
        _, _, now, pic = self.store.profile
        return {"portrait": now, "picture": pic.hex()}

    def picture(self, hash_hex: str) -> bytes:
        """A profile picture by its hex hash: this node's or a contact's."""
        data = self.store.picture(hash_hex)
        if data is None:
            raise NodeError("no such picture")
        return data

    async def _serve_profile(self, stream: SecureStream) -> None:
        """A contact's PROFILE (§5.5); a picture the store lacks comes on the same stream."""
        pub = stream.peer_pub
        c = self.store.contact(pub)
        if c is None:
            return

        def need(p: Profile) -> bool:
            return p.version > c.profile_version and self.store.picture(p.picture.hex()) is None

        async with asyncio.timeout(15):
            p, data = await profile.receive(stream, need)
        if p.picture and data is None and need(p):
            return  # not fetched: keep the old profile until the picture comes with it
        updated, changed = self.store.set_contact_profile(
            pub, p.version, p.name, p.portrait, p.picture, data
        )
        if changed:
            self.emit("contact.updated", contact=self.view(updated))

    def _tell_profile_soon(self, pub: bytes) -> None:
        version = self.store.profile[0]
        if self._told_profile.get(pub) != version:
            self._told_profile[pub] = version
            self._outbox.spawn(self._tell_profile(pub, version))

    def _tell_profile_all(self) -> None:
        for c in self.store.contacts():
            self._told_profile.pop(c.pub, None)
            if self.presence.online(c.pub):
                self._tell_profile_soon(c.pub)

    async def _tell_profile(self, pub: bytes, version: int) -> None:
        """Send this node's profile to a contact; on failure, try again on its next connection."""
        c = self.store.contact(pub)
        if c is None:
            return
        _, name, portrait, pic = self.store.profile
        try:
            stream = await self._open(c.hints, PROTO_PROFILE, pub, known=True)
        except NodeError, OSError, TimeoutError, HandshakeError, ConnectionError:
            self._told_profile.pop(pub, None)
            return
        try:
            async with asyncio.timeout(15):
                await profile.send(
                    stream,
                    Profile(version, name, portrait, pic),
                    lambda: self.store.picture(pic.hex()),
                )
        except WireError, TimeoutError, asyncio.IncompleteReadError, ConnectionError:
            self._told_profile.pop(pub, None)
        finally:
            await stream.close()

    def create_invite(self, ttl_s: int = 86_400, max_hints: int = 0) -> str:
        hints = self.hints[:max_hints] if max_hints > 0 else self.hints
        inv = Invite.new(self.ident.public_key, hints, ttl_s)
        self.store.add_invite(inv)
        return inv.to_uri()

    async def add_contact(self, uri: str, name: str = "") -> Contact:
        try:
            inv = Invite.from_uri(uri.strip())
        except InviteError as e:
            raise NodeError(f"bad invite: {e}") from e
        if inv.expired():
            raise NodeError("invite expired")
        if inv.pub == self.ident.public_key:
            raise NodeError("that is your own invite")
        stream = await self._open(inv.hints, PROTO_CONTACT, inv.pub, known=False)
        try:
            redeem = InviteRedeem(inv.secret, self.hints[:16], self.store.profile_name)
            await stream.send_message(redeem.envelope())
            async with asyncio.timeout(15):
                res = expect(await stream.recv_message(), InviteResult)
        finally:
            await stream.close()
        if not res.ok:
            raise NodeError("invite was rejected (used or expired)")
        # The user's name wins, then the inviter's own suggestion; an existing contact keeps its
        # name unless the user gave one (Store.put_contact).
        suggested = False
        if not name and not self.store.is_contact(inv.pub):
            name, suggested = self.store.unique_name(res.name, inv.pub), True
        self.store.put_contact(Contact(inv.pub, name, inv.hints, name_suggested=suggested))
        c = self.store.contact(inv.pub)
        assert c is not None
        self.emit("contact.added", contact=self.view(c))
        return c

    def _contact(self, ref: str) -> Contact:
        try:
            return self.store.find(ref)
        except LookupError as e:
            raise NodeError(str(e)) from e

    async def send_chat(
        self,
        ref: str,
        text: str,
        *,
        reply_to: bytes = b"",
        sticker: tuple[int, int] | None = None,
    ) -> Message:
        """Store the message (a text or a sticker, perhaps a reply) and try to deliver it now. If
        the contact can't be reached it stays pending and goes out later; that is not an error. A
        contact that already has pending messages gets the new one queued behind them, so order is
        kept."""
        c = self._contact(ref)
        now = chat.now_ms()
        body: Body = (
            Sticker(sticker[0], sticker[1], reply_to, now, 1)
            if sticker is not None
            else Text(text, now, reply_to, 1)
        )
        env = body.envelope()
        try:
            type(body).from_body(env.body)  # the limits the receiver will enforce
        except WireError as e:
            raise NodeError("no such sticker" if sticker else "message too long") from e
        if reply_to and self._find_message(c.pub, reply_to) is None:
            raise NodeError("no such message")
        m = Message(
            env.id,
            c.pub,
            True,
            "" if sticker else text,
            now,
            state="pending",
            reply_to=reply_to,
            lamport=self._tick(c.pub),
            sticker=sticker,
        )
        self._record(m)
        self.emit("chat.sent", message=m.public())
        if self._outbox.is_waiting(c.pub):
            await self._flush(c.pub, by_user=True)
        else:
            seen = self._outbox.seen(c.pub)
            try:
                await self._deliver(c, [m])
            except _UNDELIVERED:
                self._wait(c.pub, seen)
            except Exception as e:  # B4: a bug must not strand a stored message
                log.warning("delivery failed unexpectedly: %s", type(e).__name__)
                self._wait(c.pub, seen)
        return self._find_message(c.pub, m.id) or m

    async def _open_chat(self, c: Contact) -> SecureStream:
        """A chat stream with the newest version the contact speaks. A node that doesn't know
        0.3.0 refuses the handshake after the connection opened; then 0.2.0, remembered for the
        contact until it opens a 0.3.0 stream itself (ADR 0012). A contact that refuses chat
        altogether (it removed us) costs one more handshake."""
        proto = self._chat_proto.get(c.pub, PROTO_CHAT_LOG)
        try:
            return await self._open(c.hints, proto, c.pub, known=True)
        except NodeError as e:
            # A refusal comes after the connection opened: an early end or a reset (a refused
            # handshake resets, spec/py-transport.md). Unreachable is ConnectionRefusedError or a
            # timeout, and gets no second try.
            refused = (asyncio.IncompleteReadError, ConnectionResetError)
            if proto != PROTO_CHAT_LOG or not isinstance(e.__cause__, refused):
                raise
        self._chat_proto[c.pub] = PROTO_CHAT
        return await self._open(c.hints, PROTO_CHAT, c.pub, known=True)

    async def _open_filex(self, c: Contact) -> SecureStream:
        """A file stream with the newest version the contact speaks, as _open_chat does for chat:
        0.3.0 first, 0.2.0 after a refused handshake, remembered until the contact opens a 0.3.0
        stream itself (app-protocol §5.7, ADR 0012)."""
        proto = self._filex_proto.get(c.pub, PROTO_FILEX3)
        try:
            return await self._open(c.hints, proto, c.pub, known=True)
        except NodeError as e:
            refused = (asyncio.IncompleteReadError, ConnectionResetError)
            if proto != PROTO_FILEX3 or not isinstance(e.__cause__, refused):
                raise
        self._filex_proto[c.pub] = PROTO_FILEX
        return await self._open(c.hints, PROTO_FILEX, c.pub, known=True)

    async def _deliver(self, c: Contact, ms: list[Message]) -> None:
        """Send messages on one chat stream, oldest first, marking each delivered on its ACK, then
        the user's waiting events (after the messages they may point at)."""
        stream = await self._open_chat(c)
        log_ = stream.proto == PROTO_CHAT_LOG
        try:
            await chat.send_hints(stream, self.hints)
            for m in ms:
                if self._find_message(c.pub, m.id) is None:
                    continue  # deleted meanwhile
                await chat.send_with_id(stream, m.id, clog.body_for(m, log_))
                self._set_state(m, "delivered")
            await self._send_events(stream, c.pub, log_)
        finally:
            await stream.close()

    async def _send_events(self, stream: SecureStream, pub: bytes, log_: bool) -> None:
        """A 0.2.0 contact can't take events: they are dropped, and clients hear chat.too_old."""
        q = self._events.get(pub, [])
        while q:
            e = q[0]
            if log_:
                await chat.send_with_id(stream, e.id, clog.event_body(e))
            else:
                self.emit("chat.too_old", contact=short_pub(pub), event=clog.event_name(e.t))
            if q and q[0] is e:
                q.pop(0)

    async def _flush(self, pub: bytes, *, by_user: bool = False) -> None:
        """Send a contact's pending messages. Only one flush per contact runs at a time. One the
        user started by sending (`by_user`) that fails leaves the schedule as it is: messages
        written during a network cut are not failed retries, and must not push the next one out
        to MAX_BACKOFF (E15)."""
        async with self._outbox.lock(pub):
            seen = self._outbox.seen(pub)
            pending = [m for m in self._history.get(pub, []) if m.state == "pending"]
            c = self.store.contact(pub)
            if (not pending and not self._events.get(pub)) or c is None:
                self._outbox.done(pub)
                self._outbox.spawn(self._retry_files(pub))
                return
            try:
                await self._deliver(c, pending)
            except Exception as e:  # B4: keep the contact scheduled, whatever broke
                if not isinstance(e, _UNDELIVERED):
                    log.warning("delivery failed unexpectedly: %s", type(e).__name__)
                if not (by_user and self._outbox.is_waiting(pub)):
                    self._wait(pub, seen)
                return
            self._outbox.done(pub)
            self._outbox.spawn(self._retry_files(pub))  # messages first, then files

    def _on_incoming(self, m: Message) -> None:
        self._record(m)
        self._unread.setdefault(m.contact, []).append(m.id)
        self._announce(m)

    def _announce(self, m: Message) -> None:
        c = self.store.contact(m.contact)
        self.emit(
            "chat.message",
            message=m.public(),
            name=c.name if c else "",
            unread=len(self._unread.get(m.contact, [])),
        )

    # What the user does with a conversation on this device: nothing here goes on the wire, but a
    # read receipt when the user turned them on.
    def read_chat(self, ref: str, mid: str) -> dict[str, Any]:
        """The user saw the conversation up to a message ("" for all of it). Only this node's own
        clients learn it, unless read receipts are on: then the contact gets a READ (§5.6)."""
        c = self._contact(ref)
        h = self._history.get(c.pub, [])
        upto = len(h) - 1
        if mid:
            upto = next((i for i, m in enumerate(h) if m.id.hex() == mid), -1)
            if upto < 0:
                raise NodeError("no such message")
        seen = {m.id for m in h[: upto + 1]}
        left = [i for i in self._unread.get(c.pub, []) if i not in seen] if mid else []
        self._unread[c.pub] = left
        self.emit("chat.read", contact=c.short, unread=len(left))
        if self.store.receipts:
            self._queue(
                clog.Event(secrets.token_bytes(16), c.pub, MsgType.READ, lamport=self._tick(c.pub))
            )
        return {"contact": c.short, "unread": len(left)}

    # The conversation log (§5.6): the user's reactions, edits and deletes, and receipts.
    def _tick(self, pub: bytes) -> int:
        self._lamport[pub] = clog.tick(self._lamport.get(pub, 0))
        return self._lamport[pub]

    def _observe(self, pub: bytes, lamport: int) -> None:
        self._lamport[pub] = max(self._lamport.get(pub, 0), min(lamport, MAX_LAMPORT))

    def _queue(self, e: clog.Event) -> None:
        """Keep an event for the outbox and let it go now. A newer READ replaces a waiting one."""
        q = self._events.setdefault(e.contact, [])
        if e.t == MsgType.READ:
            q[:] = [x for x in q if x.t != MsgType.READ]
        q.append(e)
        self._outbox.due_now(e.contact)

    def _apply(self, e: clog.Event, from_contact: bool) -> tuple[Message | None, str]:
        """Apply an event to its target in the history. A contact's event whose target isn't here
        yet waits (bounded); the user's raises."""
        h = self._history.get(e.contact, [])
        i = next((i for i, m in enumerate(h) if m.id == e.target), -1)
        if i < 0:
            if not from_contact:
                raise NodeError("no such message")
            now = time.monotonic()
            kept = [
                (x, at) for x, at in self._orphans.get(e.contact, []) if now - at < clog.ORPHAN_TTL
            ]
            self._orphans[e.contact] = [*kept[-(clog.MAX_ORPHANS - 1) :], (e, now)]
            return None, clog.ORPHAN
        m, out = clog.apply_to(h[i], e, from_contact)
        if out == clog.APPLIED:
            h[i] = m
        return m, out

    def _change(
        self, ref: str, mid: str, t: MsgType, *, emoji: str = "", text: str = ""
    ) -> Message:
        c = self._contact(ref)
        try:
            target = bytes.fromhex(mid)
        except ValueError as err:
            raise NodeError("no such message") from err
        e = clog.Event(secrets.token_bytes(16), c.pub, t, target, emoji, text, self._tick(c.pub))
        m, out = self._apply(e, False)
        if out == clog.REFUSED or m is None:
            raise NodeError("you can only change your own messages")
        self._queue(e)
        self.emit("chat.updated", message=m.public())
        return m

    def react(self, ref: str, mid: str, emoji: str) -> Message:
        """Set the user's reaction to a message, or remove it with an empty emoji."""
        if len(emoji.encode()) > MAX_EMOJI or not valid_display_name(emoji):
            raise NodeError(f"emoji: at most {MAX_EMOJI} bytes")
        return self._change(ref, mid, MsgType.REACT, emoji=emoji)

    def edit(self, ref: str, mid: str, text: str) -> Message:
        """Replace the text of one of the user's own messages."""
        if not text or len(text.encode()) > MAX_TEXT:
            raise NodeError("message too long")
        return self._change(ref, mid, MsgType.EDIT, text=text)

    def delete_for_both(self, ref: str, mid: str) -> Message:
        """Delete one of the user's own messages here and ask the contact's node to do the same
        (a request: their software decides, §5.6)."""
        return self._change(ref, mid, MsgType.DELETE)

    @property
    def receipts(self) -> bool:
        return self.store.receipts

    def set_receipts(self, on: bool) -> dict[str, Any]:
        """Read receipts, off by default (ADR 0019). Off, no READ goes and none shows."""
        self.store.set_receipts(on)
        return {"on": on}

    async def _on_log(self, peer: bytes, mid: bytes, b: Body) -> None:
        """A message or event from a contact on a chat stream (both versions)."""
        size = len(getattr(b, "text", "").encode()) + len(getattr(b, "emoji", "").encode())
        if not self._chat_budgets.allow(peer, size):
            raise ConnectionAbortedError("above the contact's chat budget")
        if shutil.disk_usage(self.cfg.data_dir).free < CHAT_DISK_RESERVE:
            raise ConnectionAbortedError("not enough disk space for messages")
        if not self.store.is_contact(peer):
            raise ConnectionAbortedError("removed meanwhile")
        if isinstance(b, ChatMsg):
            await self._on_chat(peer, mid, b)
            return
        lamport = getattr(b, "lamport", 0)
        self._observe(peer, lamport)
        if isinstance(b, (Text, Sticker)):
            if not self._seen.first_sighting(peer, mid):
                return
            at = min(b.sent_at_ms, MAX_SENT_AT_MS)
            if isinstance(b, Text):
                m = Message(mid, peer, False, b.text, at, reply_to=b.reply_to, lamport=lamport)
            else:
                m = Message(
                    mid,
                    peer,
                    False,
                    "",
                    at,
                    reply_to=b.reply_to,
                    lamport=lamport,
                    sticker=(b.pack, b.index),
                )
            self._record(m)
            self._unread.setdefault(peer, []).append(m.id)
            self._announce(self._early(m))
        elif isinstance(b, Read):
            if self.store.receipts and lamport > self._read_l.get(peer, 0):
                self._read_l[peer] = lamport
                self.emit("chat.read_by", contact=short_pub(peer), lamport=lamport)
        elif isinstance(b, (React, Edit, Delete)):
            t = {React: MsgType.REACT, Edit: MsgType.EDIT, Delete: MsgType.DELETE}[type(b)]
            e = clog.Event(
                mid, peer, t, b.target, getattr(b, "emoji", ""), getattr(b, "text", ""), lamport
            )
            got, out = self._apply(e, True)
            if out == clog.APPLIED and got is not None:
                self.emit("chat.updated", message=got.public())

    def delete_message(self, ref: str, mid: str) -> dict[str, Any]:
        """Remove a message from this device. A pending one doesn't go any more; a file on disk
        stays. The contact's copy is theirs."""
        c = self._contact(ref)
        h = self._history.get(c.pub, [])
        m = next((m for m in h if m.id.hex() == mid), None)
        if m is None:
            raise NodeError("no such message")
        if m.id in self._sending_items:
            raise NodeError("that file is being sent right now")
        h.remove(m)
        unread = self._unread.get(c.pub, [])
        if m.id in unread:
            unread.remove(m.id)
        self.emit("chat.deleted", contact=c.short, id=mid, unread=len(unread))
        return {"contact": c.short, "id": mid, "deleted": True}

    def search(
        self, ref: str, query: str, limit: int, max_bytes: int
    ) -> tuple[list[dict[str, Any]], bool]:
        """The messages whose text or file name contains `query` (letter case ignored), newest
        first, in one conversation or (ref "") in all, bounded like history_page. Also whether there
        are more."""
        pubs = [self._contact(ref).pub] if ref else list(self._history)
        q = query.lower()
        hits = [
            m
            for p in pubs
            for m in self._history.get(p, [])
            if q in m.text.lower() or (m.file is not None and q in m.file["name"].lower())
        ]
        hits.sort(key=lambda m: m.order, reverse=True)
        page: list[dict[str, Any]] = []
        size = 0
        for m in hits:
            d = m.public()
            size += len(json.dumps(d, separators=(",", ":"))) + 1
            if len(page) == limit or (page and size > max_bytes):
                return page, True
            page.append(d)
        return page, False

    def _wait(self, pub: bytes, seen: int | None = None) -> None:
        """Schedule the next attempt; a contact that was removed meanwhile is not scheduled."""
        if self.store.is_contact(pub):
            self._outbox.wait(pub, seen)
        else:
            self._outbox.done(pub)

    def _early(self, m: Message) -> Message:
        """`m` after the events that came before it (they travel on other streams)."""
        for e, _ in [x for x in self._orphans.get(m.contact, []) if x[0].target == m.id]:
            got, out = self._apply(e, True)
            if out == clog.APPLIED and got is not None:
                m = got
        self._orphans[m.contact] = [
            x for x in self._orphans.get(m.contact, []) if x[0].target != m.id
        ]
        return m

    def _find_message(self, pub: bytes, mid: bytes) -> Message | None:
        return next((m for m in self._history.get(pub, []) if m.id == mid), None)

    def _set_state(self, m: Message, state: str) -> None:
        h = self._history.get(m.contact, [])
        for i, old in enumerate(h):
            if old.id == m.id:
                h[i] = new = dataclasses.replace(old, state=state)
                self.emit("chat.state", message=new.public())
                return

    async def send_file(
        self, ref: str, path: Path, kind: str = "", duration_ms: int = 0
    ) -> dict[str, Any]:
        """The file becomes an item of the conversation first ("sending"), then ends "delivered";
        "waiting" when the contact can't be reached (the outbox sends it when they show up); or
        "failed" when retrying can't help (local-api.md). `kind` and `duration_ms` go in a 0.3.0
        offer (app-protocol §5.7): "voice" makes it a voice message."""
        if kind and kind not in KIND_NAMES:
            raise NodeError('kind: expected "file", "image", "voice" or "video"')
        if not 0 <= duration_ms <= MAX_DURATION_MS:
            raise NodeError("duration_ms: at most a day")
        c = self._contact(ref)
        if not await asyncio.to_thread(path.is_file):
            raise NodeError("not a regular file")
        path = await asyncio.to_thread(path.absolute)
        try:
            path.name.encode()
        except UnicodeEncodeError as e:  # a name on this disk may be any bytes; an offer's is text
            raise NodeError("the file's name is not valid UTF-8; rename it to send it") from e
        size = (await asyncio.to_thread(path.stat)).st_size
        tid = secrets.token_hex(8)
        file: dict[str, Any] = {"name": path.name, "size": size, "path": str(path), "transfer": tid}
        if kind:
            file["kind"] = kind
        if duration_ms:
            file["duration_ms"] = duration_ms
        item = Message(
            id=secrets.token_bytes(16),
            contact=c.pub,
            outgoing=True,
            text="",
            sent_at_ms=int(time.time() * 1000),
            state="sending",
            file=file,
        )
        self._record(item)
        self.emit("chat.sent", message=item.public())
        return await self._send_item(c, item)

    async def retry_file(self, ref: str, mid: str) -> dict[str, Any]:
        """Send a waiting or failed outgoing file item again now, as the same item (local-api.md).
        The outbox does this by itself for waiting items when the contact shows up."""
        c = self._contact(ref)
        try:
            m = self._find_message(c.pub, bytes.fromhex(mid))
        except ValueError:
            m = None
        if m is None or m.file is None or not m.outgoing:
            raise NodeError("no such file")
        return await self._resend(c, m)

    async def _resend(self, c: Contact, m: Message) -> dict[str, Any]:
        """Claim an item (one transfer per item at a time), mark it sending and run it."""
        if m.id in self._sending_items:
            raise NodeError("that file is being sent right now")
        # The caller's copy may be old (a transfer of the same item just ended).
        cur = self._find_message(c.pub, m.id)
        if cur is None or cur.file is None or cur.state not in ("failed", "waiting"):
            raise NodeError("only a file that wasn't sent can be sent again")
        m = cur
        assert m.file is not None
        self._sending_items.add(m.id)
        try:
            if not await asyncio.to_thread(Path(m.file["path"]).is_file):
                self._set_state(m, "failed")
                raise FileGoneError("the file is no longer there")
            item = dataclasses.replace(
                m, state="sending", file={**m.file, "transfer": secrets.token_hex(8)}
            )
            h = self._history[c.pub]
            h[h.index(m)] = item
            self.emit("chat.state", message=item.public())
            return await self._send_claimed(c, item)
        finally:
            self._sending_items.discard(m.id)

    async def _send_item(self, c: Contact, item: Message) -> dict[str, Any]:
        self._sending_items.add(item.id)
        try:
            return await self._send_claimed(c, item)
        finally:
            self._sending_items.discard(item.id)

    async def _send_claimed(self, c: Contact, item: Message) -> dict[str, Any]:
        """Run the transfer of a claimed "sending" item. It ends delivered; waiting when the
        contact can't be reached or the transfer broke (the outbox tries again when the contact
        shows up); or failed when the contact declined or the transfer broke too often."""
        assert item.file is not None
        tid, path = item.file["transfer"], Path(item.file["path"])
        who = c.name or "your contact"

        def end(state: str, *, broke: bool = False) -> str:
            """Record how the attempt ended and return the final state."""
            self.emit("file.failed", transfer=tid, direction="out", id=item.id.hex())
            cur = self._find_message(c.pub, item.id)
            if cur is not None and cur.file is not None:
                attempts = cur.file.get("attempts", 0) + (1 if broke else 0)
                if attempts >= MAX_FILE_ATTEMPTS:
                    state = "failed"
                h = self._history[c.pub]
                h[h.index(cur)] = new = dataclasses.replace(
                    cur, state=state, file={**cur.file, "attempts": attempts}
                )
                self.emit("chat.state", message=new.public())
            if state == "waiting":
                self._wait(c.pub)
            return state

        # Waiting is normal (design rule 4), like a pending message: a result, not an error.
        waiting = {
            "transfer": tid,
            "name": item.file["name"],
            "size": item.file["size"],
            "contact": c.short,
            "id": item.id.hex(),
            "state": "waiting",
        }

        try:
            stream = await self._open_filex(c)
        except Exception:  # any way of not reaching the contact: wait for it
            end("waiting")
            return waiting
        except asyncio.CancelledError:
            end("waiting")
            raise
        # file.started names the transfer before its progress events, so apps can label them
        # (local-api.md).
        self.emit(
            "file.started",
            transfer=tid,
            direction="out",
            contact=c.short,
            name=item.file["name"],
            size=item.file["size"],
            id=item.id.hex(),
        )

        def progress(done: int, total: int) -> None:
            self.emit("file.progress", transfer=tid, direction="out", done=done, total=total)

        sent = False
        try:
            media = media_of(item.file) if stream.proto == PROTO_FILEX3 else None
            offer = await filex.send_file(
                stream, path, file_id=item.id, progress=progress, media=media
            )
            sent = True
        except filex.NotAcceptedError:
            end("waiting")  # busy, or short of disk space: not a broken transfer
            return waiting
        except filex.TransferError as e:
            if "declined" in str(e):
                end("failed")
                raise NodeError(f"transfer failed: {e}") from e
            if end("waiting", broke=True) == "failed":
                raise NodeError(f"transfer failed: {e}") from e
            return waiting
        except Exception as e:  # a broken transfer of any kind is retried
            if end("waiting", broke=True) == "failed":
                raise NodeError(f"transfer failed; {who} could not take it") from e
            return waiting
        except asyncio.CancelledError:
            end("waiting")  # nobody's fault: not counted as a broken transfer
            raise
        finally:
            try:
                await stream.close()
            finally:
                if sent:  # the contact has it, however closing goes
                    self._set_state(item, "delivered")
        out = {
            "transfer": tid,
            "name": offer.name,
            "size": offer.size,
            "contact": c.short,
            "id": item.id.hex(),
            "state": "delivered",
        }
        self.emit("file.done", direction="out", **{k: v for k, v in out.items() if k != "state"})
        return out

    async def _retry_files(self, pub: bytes) -> None:
        """Send a contact's waiting file items again, oldest first; the first one that can't reach
        the contact ends the round."""
        lock = self._file_locks.setdefault(pub, asyncio.Lock())
        if lock.locked():
            return
        async with lock:
            c = self.store.contact(pub)
            if c is None:
                return
            for m in [x for x in self._history.get(pub, []) if x.state == "waiting"]:
                try:
                    await self._resend(c, m)
                except NodeError:
                    cur = self._find_message(pub, m.id)
                    if cur is not None and cur.state == "waiting":
                        return

    # shared folder (spec §5.4)
    def share_set(self, path: str | None) -> dict[str, Any]:
        if path is None:
            self.share.root = None
        else:
            root = Path(path).expanduser().resolve()
            if not root.is_dir():
                raise NodeError("not a directory")
            self.share.root = root
        self.share.save()
        return {"root": str(self.share.root) if self.share.root else None}

    def safety(self, ref: str) -> dict[str, Any]:
        """The safety number to compare with a contact (spec §1.2)."""
        c = self._contact(ref)
        number = safety_number(self.ident.public_key, c.pub)
        return {"contact": c.short, "name": c.name, "safety_number": number, "verified": c.verified}

    def verify(self, ref: str, verified: bool) -> Contact:
        """Record that the user compared (or un-compared) the contact's safety number."""
        return self.store.set_verified(self._contact(ref).pub, verified)

    def remove_contact(self, ref: str) -> dict[str, Any]:
        """Delete a contact, its conversation (history and pending messages) and its share
        permission. Its streams are refused from then on; it can return only with a new invite."""
        c = self.store.remove_contact(self._contact(ref).pub)
        self._history.pop(c.pub, None)
        self._unread.pop(c.pub, None)
        for d in (
            self._lamport,
            self._read_l,
            self._events,
            self._orphans,
            self._chat_proto,
            self._filex_proto,
        ):
            d.pop(c.pub, None)
        self._outbox.done(c.pub)
        self.presence.forget(c.pub)
        self._chat_budgets.forget(c.pub)
        self._pair_secrets.pop(c.pub, None)
        if c.pub in self.share.allowed:
            self.share.allowed.discard(c.pub)
            self.share.save()
        self.emit("contact.removed", contact=self.view(c))
        return {"contact": c.short, "name": c.name, "removed": True}

    def view(self, c: Contact) -> dict[str, Any]:
        """API view of a contact: Contact.public() plus "online" and "unread" (local-api.md)."""
        return c.public() | {
            "online": self.presence.online(c.pub),
            "unread": len(self._unread.get(c.pub, [])),
        }

    def _presence_changed(self, pub: bytes, online: bool) -> None:
        c = self.store.contact(pub)
        if c is not None:
            self.emit("contact.presence", contact=c.short, online=online)

    def share_allow(self, ref: str, allow: bool) -> dict[str, Any]:
        c = self._contact(ref)
        (self.share.allowed.add if allow else self.share.allowed.discard)(c.pub)
        self.share.save()
        return {"contact": c.short, "allowed": allow}

    def share_status(self) -> dict[str, Any]:
        allowed = [self.view(c) for c in self.store.contacts() if c.pub in self.share.allowed]
        return {"root": str(self.share.root) if self.share.root else None, "allowed": allowed}

    async def _browse(self, ref: str, path: str) -> tuple[Contact, SecureStream]:
        if not valid_share_path(path):
            raise NodeError("path must be relative, /-separated, without . or ..")
        c = self._contact(ref)
        return c, await self._open_filex(c)

    async def share_stat(self, ref: str, path: str) -> dict[str, Any]:
        _, stream = await self._browse(ref, path)
        try:
            return _entry_json(await share.stat_remote(stream, path))
        except share.ShareFailed as e:
            raise NodeError(str(e)) from e
        except (WireError, TimeoutError, asyncio.IncompleteReadError) as e:
            raise NodeError(f"browse failed: {type(e).__name__}") from e
        finally:
            await stream.close()

    async def share_list(self, ref: str, path: str, offset: int = 0) -> dict[str, Any]:
        _, stream = await self._browse(ref, path)
        try:
            page = await share.list_remote(stream, path, offset)
        except share.ShareFailed as e:
            raise NodeError(str(e)) from e
        except (WireError, TimeoutError, asyncio.IncompleteReadError) as e:
            raise NodeError(f"browse failed: {type(e).__name__}") from e
        finally:
            await stream.close()
        return {"entries": [_entry_json(e) for e in page.entries], "more": page.more}

    async def share_get(self, ref: str, path: str) -> dict[str, Any]:
        c, stream = await self._browse(ref, path)
        dest = self._downloads()
        tid = secrets.token_hex(8)

        def progress(done: int, total: int) -> None:
            self.emit("file.progress", transfer=tid, direction="in", done=done, total=total)

        try:
            got = await share.get_remote(
                stream,
                path,
                dest,
                max_size=self.cfg.max_file_size,
                progress=progress,
                v3=stream.proto == PROTO_FILEX3,
            )
        except share.ShareFailed as e:
            raise NodeError(str(e)) from e
        except (filex.TransferError, WireError, TimeoutError, asyncio.IncompleteReadError) as e:
            self.emit("file.failed", transfer=tid, direction="in")
            raise NodeError(f"transfer failed: {e}") from e
        finally:
            await stream.close()
        out = {"transfer": tid, "name": got.offer.name, "size": got.offer.size, "contact": c.short}
        self.emit("file.done", direction="in", path=str(got.path), **out)
        return out | {"path": str(got.path)}

    def _downloads(self) -> Path:
        dest = self.cfg.downloads or (self.cfg.data_dir / "downloads")
        dest.mkdir(mode=0o700, parents=True, exist_ok=True)
        return dest

    def history(self, ref: str) -> list[Message]:
        return list(self._history.get(self._contact(ref).pub, []))

    def history_page(
        self, ref: str, before: bytes | None, limit: int, max_bytes: int
    ) -> tuple[list[dict[str, Any]], bool]:
        """The last messages older than `before` (None: the newest), oldest first: at most `limit`
        of them and `max_bytes` of JSON, but at least one. Also whether older ones exist."""
        h = self._history.get(self._contact(ref).pub, [])
        end = len(h)
        if before is not None:
            end = next((i for i, m in enumerate(h) if m.id == before), -1)
            if end < 0:
                raise NodeError("no such message")
        page: list[dict[str, Any]] = []
        size, start = 0, end
        pub = self._contact(ref).pub
        read_l = self._read_l.get(pub, 0) if self.store.receipts else 0
        while start > 0 and len(page) < limit:
            x = h[start - 1]
            m = x.public()
            if x.outgoing and x.state == "delivered" and 0 < x.lamport <= read_l:
                m["state"] = "read"
            size += len(json.dumps(m, separators=(",", ":"))) + 1
            if page and size > max_bytes:
                break
            page.append(m)
            start -= 1
        return page[::-1], start > 0

    def _record(self, m: Message) -> None:
        if not self.store.is_contact(m.contact):  # on its way while the contact was removed
            raise NodeError("not a contact")
        h = self._history.setdefault(m.contact, [])
        h.append(m)
        if len(h) > HISTORY_LIMIT:  # trim the oldest, but never a message still waiting to go
            h[:] = [x for x in h[:-HISTORY_LIMIT] if x.state in ("pending", "waiting")] + h[
                -HISTORY_LIMIT:
            ]

    async def _attach_dial(self, addr: str, relay_pub: bytes) -> SecureStream:
        """The attach stream, from the listen port (the relay then observes its public mapping).
        If that port can't be used right now, an ordinary dial still attaches."""
        try:
            conn: TcpConn = await punch.dial_from(addr, self._port, DIAL_STAGGER * 20)
        except OSError as e:
            # The relay will then see another port, and hole punching to us can't work.
            log.debug("attach not from the listen port: %s", type(e).__name__)
            return await self._dial_relay(addr, relay_pub)
        try:
            return await initiate(conn, self.ident, PROTO_RELAY, remote_pub=relay_pub)
        except BaseException:
            conn.abort()  # from our listen port: keep the pair free for a punch
            raise

    async def _dial_relay(self, addr: str, relay_pub: bytes) -> SecureStream:
        conn = await dial(addr)
        try:
            return await initiate(conn, self.ident, PROTO_RELAY, remote_pub=relay_pub)
        except BaseException:
            await conn.close()
            raise

    # inbound
    # hole punching (spec/py-transport.md, "Hole punching")
    def _punch_addrs(self) -> list[str]:
        """Where a contact should punch to: the public addresses our relays see for our listen
        port, else our own TCP hints."""
        seen = self._attach.observed() if self._attach else []
        own = [h for h in self.hints if not h.startswith(("relay:", "bt:", "/"))]
        # A public IPv6 address is what the contact sees (no NAT): it goes in even when the relays
        # saw an IPv4 one, and first, since IPv6 firewalls let a punch through more often.
        v6 = [h for h in own if h.startswith("[") and public_ipv6(split_addr(h)[0])]
        rest = [a for a in (seen or own) if a not in v6]
        return (v6 + rest)[: punch.MAX_ADDRS]

    @contextlib.contextmanager
    def _punch_expect(self, addrs: tuple[str, ...]) -> Iterator[_Expected]:
        """While this lasts, a connection from one of these addresses that our listener accepts
        is the punch. It starts before the other side may connect: one that came earlier would be
        taken for an ordinary connection, and would occupy the addresses the punch needs."""
        loop = asyncio.get_running_loop()
        exp = _Expected([loop.create_future() for _ in addrs], asyncio.Event())
        for a, fut in zip(addrs, exp.futs, strict=True):
            self._punch_waiters[a] = (fut, exp.released)
        try:
            yield exp
        finally:
            for a in addrs:
                self._punch_waiters.pop(a, None)
            if not exp.taken:
                exp.released.set()  # accepted, and not needed: its handler closes it

    async def _punch_connect(self, addrs: tuple[str, ...], exp: _Expected) -> Conn | None:
        """Dial every address from the listen port and also take a connection from one of them
        that our listener accepts: whichever comes first is the punched connection."""
        dialing = asyncio.ensure_future(punch.simultaneous_dial(addrs, self._port))
        waiting: list[asyncio.Future[Any]] = [dialing, *exp.futs]
        try:
            done, _ = await asyncio.wait(
                waiting, timeout=punch.PUNCH_TIMEOUT + 1, return_when=asyncio.FIRST_COMPLETED
            )
            for fut in exp.futs:
                if fut in done:
                    exp.taken = True
                    return punch.Borrowed(fut.result(), exp.released)
            if dialing in done:
                return dialing.result()
            return None
        finally:
            if not dialing.done():
                dialing.cancel()
                with contextlib.suppress(asyncio.CancelledError, Exception):
                    if (late := await dialing) is not None:
                        await late.close()

    async def _punch(self, pub: bytes, hint: RelayHint, proto: str) -> SecureStream | None:
        """The dialer's side: swap addresses over the relay, time the round trip, send SYNC, wait
        half of it and connect. Returns a stream for proto on the direct connection, or None."""
        try:
            pipe = await connect_via(self._dial_relay, hint, pub)
            ctl = await initiate(pipe, self.ident, PROTO_PUNCH, remote_pub=pub)
        except _UNDELIVERED:
            return None
        conn: Conn | None = None
        try:
            async with asyncio.timeout(punch.PUNCH_TIMEOUT):
                t0 = time.monotonic()
                await ctl.send_message(punch.connect_msg(self._punch_addrs()))
                theirs = punch.parse_connect(await ctl.recv_message())
                rtt = time.monotonic() - t0
            with self._punch_expect(theirs) as exp:
                async with asyncio.timeout(punch.PUNCH_TIMEOUT):
                    await ctl.send_message(punch.sync_msg())
                await asyncio.sleep(rtt / 2)
                conn = await self._punch_connect(theirs, exp)
            if conn is None:
                log.debug("hole punch to %s failed", short_pub(pub))
                return None
            stream = await initiate(conn, self.ident, proto, remote_pub=pub)
        except (*_UNDELIVERED, HandshakeError) as e:
            log.debug("hole punch to %s failed: %s", short_pub(pub), type(e).__name__)
            if conn is not None:
                await conn.close()
            return None
        finally:
            await ctl.close()
        self._punched.add(pub)
        log.debug("punched a direct connection to %s", short_pub(pub))
        return stream

    async def _serve_punch(self, ctl: SecureStream) -> None:
        """The other side: answer with our addresses, wait for SYNC, connect at once. The
        punched connection then carries the dialer's stream, with us as Noise responder."""
        async with asyncio.timeout(punch.PUNCH_TIMEOUT):
            theirs = punch.parse_connect(await ctl.recv_message())
        with self._punch_expect(theirs) as exp:
            async with asyncio.timeout(punch.PUNCH_TIMEOUT):
                await ctl.send_message(punch.connect_msg(self._punch_addrs()))
                punch.parse_sync(await ctl.recv_message())
            conn = await self._punch_connect(theirs, exp)
        await ctl.close()
        if conn is None:
            return
        self._punched.add(ctl.peer_pub)
        try:
            await self._on_conn(conn)
        finally:
            await conn.close()

    def _authorize(self, proto: str, peer: bytes) -> bool:
        if peer == self.ident.public_key:
            return False
        if proto == PROTO_RELAY:
            return self._relay is not None and self.store.is_contact(peer)
        if self.store.is_contact(peer):
            return True
        # Strangers may only redeem invites, and share one budget for it.
        return proto == PROTO_CONTACT and self._strangers.allow()

    async def _on_conn(self, conn: Conn) -> None:
        waiter = self._punch_waiters.get(conn.remote_addr) if isinstance(conn, TcpConn) else None
        if isinstance(conn, TcpConn) and waiter is not None and not waiter[0].done():
            waiter[0].set_result(conn)  # the punch partner's SYN reached our listener first
            await waiter[1].wait()  # the punch owns this connection until it is done with it
            return
        if self._handshakes >= MAX_HANDSHAKES:
            log.debug("inbound connection dropped: too many handshakes in progress")
            await conn.close()
            return
        self._handshakes += 1
        try:
            stream = await respond(conn, self.ident, self._authorize)
        except (HandshakeError, TimeoutError, asyncio.IncompleteReadError, ConnectionError) as e:
            log.debug("inbound handshake failed: %s", type(e).__name__)
            if isinstance(conn, TcpConn):
                conn.abort()  # a refused attach from a contact's listen port: keep that pair free
            else:
                await conn.close()
            return
        finally:
            self._handshakes -= 1
        if self.store.is_contact(stream.peer_pub):
            self.presence.seen(stream.peer_pub)
            self._tell_profile_soon(stream.peer_pub)
            self._outbox.showed_up(
                stream.peer_pub
            )  # online and reaching us: pending messages can go
        try:
            if stream.proto == PROTO_RELAY and self._relay is not None:
                await self._relay.serve(stream)
            elif stream.proto == PROTO_CONTACT:
                await self._serve_contact(stream)
            elif stream.proto == PROTO_PUNCH:
                await self._serve_punch(stream)
            elif stream.proto in (PROTO_CHAT, PROTO_CHAT_LOG):
                peer = stream.peer_pub
                log_ = stream.proto == PROTO_CHAT_LOG
                if log_:
                    self._chat_proto.pop(peer, None)  # it speaks 0.3.0 (again)
                await chat.serve_log(
                    stream,
                    log_,
                    lambda mid, b: self._on_log(peer, mid, b),
                    lambda hints: self._on_hints(peer, hints),
                )
            elif stream.proto in (PROTO_FILEX, PROTO_FILEX3):
                if stream.proto == PROTO_FILEX3:
                    self._filex_proto.pop(stream.peer_pub, None)  # it speaks 0.3.0 (again)
                await self._serve_filex(stream)
            elif stream.proto == PROTO_PROFILE:
                await self._serve_profile(stream)
        except (
            WireError,
            TimeoutError,
            asyncio.IncompleteReadError,
            ConnectionError,
            profile.PictureError,
        ) as e:
            log.debug("stream %s ended: %s", stream.proto, type(e).__name__)
        except (filex.TransferError, NodeError) as e:
            log.info("inbound transfer failed: %s", e)
        except OSError as e:  # a disk that can't take the file: no FILE_DONE went out
            log.warning("stream %s ended: %s", stream.proto, type(e).__name__)

    async def _serve_pipe(self, pipe: Pipe) -> None:
        """A connection relayed to this node: the same handshake and handlers as one over TCP."""
        await self._on_conn(pipe)

    async def _serve_contact(self, stream: SecureStream) -> None:
        async with asyncio.timeout(15):
            req = expect(await stream.recv_message(), InviteRedeem)
        ok = self.store.redeem(req.secret, stream.peer_pub)
        if ok:
            # A new contact gets the name it suggested; an existing one keeps the user's name.
            known = self.store.is_contact(stream.peer_pub)
            name = "" if known else self.store.unique_name(req.name, stream.peer_pub)
            self.store.put_contact(
                Contact(stream.peer_pub, name, req.hints, name_suggested=not known)
            )
            c = self.store.contact(stream.peer_pub)
            assert c is not None
            self.emit("contact.added", contact=self.view(c))
        # The name goes only to someone who held a valid invite.
        await stream.send_message(
            InviteResult(ok, self.store.profile_name if ok else "").envelope()
        )

    def _on_hints(self, peer: bytes, hints: tuple[str, ...]) -> None:
        """A contact's own current addresses (HINTS): they replace the stored ones."""
        if self.store.set_hints(peer, hints):
            log.debug("contact %s addresses updated", short_pub(peer))  # never the addresses
        # Pending messages for this contact may have been tried at its old address a moment ago:
        # try again with the new one.
        self._outbox.showed_up(peer)

    async def _on_chat(self, peer: bytes, mid: bytes, msg: ChatMsg) -> None:
        # Raising ends the stream without an ACK: the sender keeps the message pending. _on_log
        # checked the budget, the disk and the contact.
        if not self._seen.first_sighting(peer, mid):
            return  # a retry whose ACK was lost: chat.serve ACKs it again, we record it once
        at = min(msg.sent_at_ms, MAX_SENT_AT_MS)
        self._on_incoming(Message(mid, peer, False, msg.text, at))

    async def _serve_filex(self, stream: SecureStream) -> None:
        async with asyncio.timeout(filex.STEP_TIMEOUT):
            first = await stream.recv_message()
        if first.t in share.SHARE_TYPES:
            await self._serve_share(stream, first)
            return
        offer = filex.read_offer(first, stream.proto == PROTO_FILEX3)
        dest = self._downloads()
        if await self._already_here(stream, offer, dest):
            return
        tid = secrets.token_hex(8)
        wait = SLOT_WAIT
        # Busy or short of disk space is not "declined": the stream ends without an answer, and the
        # sender tries later.
        if self.cfg.auto_accept < offer.size <= self.cfg.max_file_size:
            if not self._has_room(dest, offer.size):  # before asking the user for nothing
                log.debug("incoming file not now: not enough disk space")
                return
            with self._open_offers.admit(stream.peer_pub) as ok:
                if not ok:
                    log.debug("incoming file not now: too many offers wait for the user")
                    return
                accepted = await self._ask_user(tid, stream.peer_pub, offer)
            if not accepted:
                await filex.decline(stream, offer, "the user declined or did not answer")
                who = short_pub(stream.peer_pub)
                self.emit("file.failed", transfer=tid, direction="in", contact=who)
                return
            wait = ACCEPTED_WAIT
        async with self._slots.wait_admit(stream.peer_pub, wait) as ok:
            if not ok or not self._has_room(dest, offer.size):
                log.debug("incoming file not now: no free slot or disk space")
                return
            f, bye = await self._receive_offer(stream, offer, dest, tid)
        await self._say_goodbye(f, bye)  # without the slot: the contact's next file needn't wait

    async def _already_here(self, stream: SecureStream, offer: FileOffer, dest: Path) -> bool:
        """A received file whose sender may not know that it arrived is offered again later, and to
        the protocol that looks like a user sending the same file twice. So each one is remembered
        before FILE_DONE goes out, and forgotten when the sender then closes the stream in good
        order. What is left is answered without a second copy, if it is still on disk as it was;
        after a clean end the same file is a new one. Reports whether it answered."""
        key = (stream.peer_pub, ReceivedFile.file_id(offer))
        while (open_ := self._goodbyes.get(key)) is not None:
            await open_.wait()  # offered again right after a clean end that isn't seen yet
        f = self.store.unheard(stream.peer_pub, offer)
        if f is None:
            return False
        # Reading the file costs as much as receiving it.
        async with self._slots.wait_admit(stream.peer_pub, SLOT_WAIT) as ok:
            if not ok:
                log.debug("incoming file not now: no free slot")
                return True
            same = await asyncio.to_thread(filex.matches, f.path, offer)
        if not same:  # the user deleted, moved or changed it: it has to come again
            self.store.heard(f)
            if f.path.parent == dest:
                filex.drop_placeholder(f.path)
            return False
        self._begin_goodbye(f)
        bye = filex.Goodbye(stream)
        try:
            await filex.already_have(stream, offer)
        except BaseException:
            bye.cancel()
            self._end_goodbye(f)
            raise
        await self._say_goodbye(f, bye)
        return True

    def _begin_goodbye(self, f: ReceivedFile) -> None:
        self._end_goodbye(f)
        self._goodbyes[(f.pub, f.file)] = asyncio.Event()

    def _end_goodbye(self, f: ReceivedFile) -> None:
        if (ev := self._goodbyes.pop((f.pub, f.file), None)) is not None:
            ev.set()

    async def _say_goodbye(self, f: ReceivedFile, bye: filex.Goodbye) -> None:
        """Wait for the sender to close the stream after FILE_DONE; forget the file if it does."""
        try:
            if await bye.heard(GOODBYE_WAIT):
                self.store.heard(f)
        finally:
            bye.cancel()
            self._end_goodbye(f)

    @staticmethod
    def _has_room(dest: Path, size: int) -> bool:
        return shutil.disk_usage(dest).free >= size + DISK_RESERVE

    def accept_file(self, tid: str, accept: bool) -> dict[str, Any]:
        """Answer a file.offer event (an incoming file above the auto-accept size)."""
        fut = self._offers.get(tid)
        if fut is None or fut.done():
            raise NodeError("no such offer waiting")
        fut.set_result(accept)
        return {"transfer": tid, "accept": accept}

    async def _ask_user(self, tid: str, peer: bytes, offer: FileOffer) -> bool:
        """Emit file.offer and wait for file.accept, at most filex.ACCEPT_TIMEOUT."""
        fut: asyncio.Future[bool] = asyncio.get_running_loop().create_future()
        self._offers[tid] = fut
        c = self.store.contact(peer)
        self.emit(
            "file.offer",
            transfer=tid,
            contact=short_pub(peer),
            name=offer.name,
            size=offer.size,
            **({"from": c.name} if c else {}),
        )
        try:
            async with asyncio.timeout(filex.ACCEPT_TIMEOUT):
                return await fut
        except TimeoutError:
            return False
        finally:
            del self._offers[tid]

    async def _receive_offer(
        self, stream: SecureStream, offer: FileOffer, dest: Path, tid: str
    ) -> tuple[ReceivedFile, filex.Goodbye]:
        who = short_pub(stream.peer_pub)

        def progress(done: int, total: int) -> None:
            self.emit("file.progress", transfer=tid, direction="in", done=done, total=total)

        # The file becomes an item of the conversation, like a message (local-api.md), before the
        # sender hears that it is done: "delivered" means recorded.
        remembered: list[ReceivedFile] = []
        kept: list[tuple[Message, ReceivedFile]] = []

        def remember(path: Path) -> None:
            remembered.append(self.store.add_received(stream.peer_pub, offer, path))

        def keep(path: Path) -> None:
            # The file takes the offer's file_id, as the sender's item does, so reactions and
            # replies can name it (app-protocol §5.6); an ID already taken here gets a fresh one.
            taken = self._find_message(stream.peer_pub, offer.file_id) is not None
            file: dict[str, Any] = {
                "name": path.name,
                "size": offer.size,
                "path": str(path),
                "transfer": tid,
            }
            if isinstance(offer, FileOffer3):  # what the sender says the file is (§5.7)
                file["kind"] = KIND_NAMES[offer.kind]
                if offer.duration_ms:
                    file["duration_ms"] = offer.duration_ms
            item = Message(
                id=secrets.token_bytes(16) if taken else offer.file_id,
                contact=stream.peer_pub,
                outgoing=False,
                text="",
                sent_at_ms=int(time.time() * 1000),
                file=file,
            )
            self._record(item)
            self._unread.setdefault(item.contact, []).append(item.id)
            self._begin_goodbye(remembered[0])
            kept.append((item, remembered[0]))

        try:
            got = await filex.receive_file(
                stream,
                dest,
                max_size=self.cfg.max_file_size,
                progress=progress,
                offer=offer,
                remember=remember,
                keep=keep,
            )
        except BaseException:
            if not kept:
                self.emit("file.failed", transfer=tid, direction="in", contact=who)
                for f in remembered:  # nothing is saved, so there is nothing to have already
                    self.store.heard(f)
            for _, f in kept:
                self._end_goodbye(f)
            raise
        [(item, f)] = kept
        assert got.goodbye is not None
        self.emit(
            "file.done",
            transfer=tid,
            direction="in",
            contact=who,
            name=got.path.name,
            size=got.offer.size,
            path=str(got.path),
            id=item.id.hex(),
        )
        self._announce(self._early(item))
        return f, got.goodbye

    async def _serve_share(self, stream: SecureStream, first: Any) -> None:
        tid = secrets.token_hex(8)
        who = short_pub(stream.peer_pub)

        def progress(done: int, total: int) -> None:
            self.emit("file.progress", transfer=tid, direction="out", done=done, total=total)

        media_for = media_for_name if stream.proto == PROTO_FILEX3 else None
        offer = await share.serve(
            stream, first, self.share.root_for(stream.peer_pub), progress, media_for
        )
        if offer is not None:
            self.emit(
                "file.done",
                transfer=tid,
                direction="out",
                contact=who,
                name=offer.name,
                size=offer.size,
            )


def _entry_json(e: Entry) -> dict[str, Any]:
    """The numbers are another node's: bounded to what an app can read and show."""
    size, mtime = min(e.size, MAX_JSON_INT), min(e.mtime, MAX_SENT_AT_MS // 1000)
    return {"name": e.name, "dir": e.dir, "size": size, "mtime": mtime}


def default_data_dir() -> Path:
    base = os.environ.get("XDG_DATA_HOME") or str(Path.home() / ".local" / "share")
    return Path(base) / "beluga-py"
