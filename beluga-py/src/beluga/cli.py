"""`beluga` CLI: `beluga run` starts a node; other commands use its local API."""

from __future__ import annotations

import argparse
import asyncio
import contextlib
import json
import logging
import os
import signal
import sys
from collections.abc import Callable
from datetime import datetime
from pathlib import Path
from typing import Any

from beluga import __version__
from beluga.api import ApiError, Client, serve
from beluga.identity import IdentityError
from beluga.node import Config, Node, NodeError, default_data_dir
from beluga.node.node import AUTO_ACCEPT


def _parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="beluga", description="Beluga P2P node (Python reference)")
    p.add_argument("--data", type=Path, default=None, help="data directory (default: XDG data dir)")
    p.add_argument("--json", action="store_true", help="print raw JSON results")
    sub = p.add_subparsers(dest="cmd")
    sub.add_parser("version", help="print version")
    run = sub.add_parser("run", help="run a node in the foreground")
    run.add_argument("--listen", default="0.0.0.0:7400", help="TCP listen address host:port")
    # Evaluation knobs (testbed only, design rule 6) are parsed but left out of --help.
    run.add_argument("--advertise", action="append", default=[], help=argparse.SUPPRESS)
    run.add_argument("--downloads", type=Path, default=None, help="where received files go")
    run.add_argument(
        "--passphrase-file",
        type=Path,
        default=None,
        help="file with the passphrase that encrypts the identity (else $BELUGA_PASSPHRASE)",
    )
    run.add_argument(
        "--lan",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="find contacts on the local network (blinded beacons only your contacts recognise)",
    )
    run.add_argument(
        "--relay",
        choices=["contacts", "off"],
        default="contacts",
        help="help your contacts reach each other (default; they see each other's IPs pass "
        "through, never contents)",
    )
    # Attaching to contacts who relay is automatic: it is how a node behind a NAT stays reachable.
    run.add_argument("--attach", choices=["on", "off"], default="on", help=argparse.SUPPRESS)
    run.add_argument("--behind-nat", action="store_true", help=argparse.SUPPRESS)
    # bytes; the bench sends 64 MiB files with nobody there to accept them
    run.add_argument("--auto-accept", type=int, default=AUTO_ACCEPT, help=argparse.SUPPRESS)
    run.add_argument(
        "--holepunch", action=argparse.BooleanOptionalAction, default=True, help=argparse.SUPPRESS
    )
    run.add_argument(
        "--nearby",
        action="store_true",
        help="Bluetooth nearby mode: listen on RFCOMM (never discoverable) and add a bt: hint",
    )
    run.add_argument("--bt-channel", type=int, default=7, help="RFCOMM channel for --nearby (1-30)")
    run.add_argument("-v", "--verbose", action="store_true", help="debug logging")
    info = sub.add_parser("info", help="show your name and Beluga ID")
    info.add_argument("--verbose", action="store_true", help="also show keys and addresses")
    name_p = sub.add_parser("name", help="show or set the name your new contacts see")
    name_p.add_argument("new_name", nargs="?", default=None)
    for verb in ("accept", "decline"):
        sub.add_parser(verb, help=f"{verb} a contact's offer of a large file").add_argument(
            "transfer"
        )
    inv = sub.add_parser("invite", help="create a one-time invite link")
    inv.add_argument("--ttl", type=int, default=86_400, help="lifetime in seconds")
    inv.add_argument(
        "--web",
        action="store_true",
        help="a link that opens a web page, for someone who does not have Beluga yet",
    )
    add = sub.add_parser("add", help="add a contact from an invite link")
    add.add_argument("uri")
    add.add_argument("--name", default="")
    sub.add_parser("contacts", help="list contacts")
    sub.add_parser(
        "remove", help="remove a contact and your conversation (they need a new invite to return)"
    ).add_argument("contact")
    ver = sub.add_parser("verify", help="compare a safety number with a contact, then confirm it")
    ver.add_argument("contact")
    ver_how = ver.add_mutually_exclusive_group()
    ver_how.add_argument("--yes", action="store_true", help="the numbers match: mark verified")
    ver_how.add_argument("--undo", action="store_true", help="mark the contact unverified again")
    send = sub.add_parser("send", help="send a chat message")
    send.add_argument("contact")
    send.add_argument("text")
    hist = sub.add_parser("history", help="show messages with a contact (this session)")
    hist.add_argument("contact")
    f = sub.add_parser("file", help="send a file")
    f.add_argument("contact")
    f.add_argument("path", type=Path)
    sh = sub.add_parser("share", help="share a folder with chosen contacts, or browse theirs")
    ssub = sh.add_subparsers(dest="share_cmd", required=True)
    s_set = ssub.add_parser("set", help="share this folder (read-only)")
    s_set.add_argument("path", type=Path)
    ssub.add_parser("off", help="stop sharing")
    for name, text in (("allow", "let a contact browse it"), ("deny", "stop a contact browsing")):
        ssub.add_parser(name, help=text).add_argument("contact")
    ssub.add_parser("status", help="show the shared folder and who may browse it")
    s_ls = ssub.add_parser("ls", help="list a folder in a contact's share")
    s_ls.add_argument("contact")
    s_ls.add_argument("path", nargs="?", default="")
    s_get = ssub.add_parser("get", help="download a file from a contact's share")
    s_get.add_argument("contact")
    s_get.add_argument("path")
    sub.add_parser("events", help="follow live events (Ctrl-C to stop)")
    call = sub.add_parser(
        "call", help="call a local API method (spec/local-api.md); prints the JSON answer"
    )
    call.add_argument("method")
    call.add_argument("params", nargs="?", default="{}", help="a JSON object")
    b = sub.add_parser("bench", help="time many API calls on open connections (testbed/bench.sh)")
    b.add_argument("bench_kind", choices=["chat", "file"])
    b.add_argument("contact")
    b.add_argument("--count", type=int, default=100, help="total operations")
    b.add_argument("--concurrency", type=int, default=1, help="parallel API connections")
    b.add_argument("--size", type=int, default=64, help="chat text bytes, or file bytes")
    return p


def _time(ms: int) -> str:
    try:
        return datetime.fromtimestamp(ms / 1000).strftime("%H:%M:%S")
    except ValueError, OverflowError, OSError:  # another person's clock, from an older node
        return "--:--:--"


def _size(n: int) -> str:
    for unit, scale in (("GB", 1 << 30), ("MB", 1 << 20)):
        if n >= scale:
            return f"{n / scale:.1f} {unit}"
    return f"{n / 1024:.0f} KB" if n >= 1024 else f"{n} bytes"


class Names:
    """Short ID -> contact name, so output shows names, not keys (design rule 2)."""

    def __init__(self) -> None:
        self.m: dict[str, str] = {}

    async def refresh(self, client: Client) -> None:
        r = await client.call("contact.list", {})
        self.m = {c["short"]: c["name"] for c in r["contacts"]}

    def of(self, short: str) -> str:
        return self.m.get(short) or short


def _print_event(ev: dict[str, Any], names: Names) -> None:
    t = ev["type"]
    if t == "chat.message":
        m = ev["message"]
        print(f"[{_time(m['sent_at_ms'])}] {names.of(m['contact'])}: {m['text']}")
    elif t == "file.offer":
        print(
            f"{names.of(ev['contact'])} wants to send you {ev['name']} ({_size(ev['size'])}). "
            f"Answer with: beluga accept {ev['transfer']} (or decline)"
        )
    elif t == "file.done":
        who, size = names.of(ev.get("contact", "")), _size(ev["size"])
        if ev["direction"] == "in":
            print(f"received {ev['name']} ({size}) from {who}: {ev['path']}")
        else:
            print(f"sent {ev['name']} ({size}) to {who}")
    elif t == "file.failed":
        if "contact" in ev:
            print(f"a file from {names.of(ev['contact'])} didn't arrive")
        else:
            print("a file you sent didn't arrive")
    elif t == "chat.state":
        m = ev["message"]
        if m["state"] == "delivered":
            print(f"delivered to {names.of(m['contact'])}: {m['text']}")
    elif t == "contact.added":
        names.m[ev["contact"]["short"]] = ev["contact"]["name"]
        print(f"new contact: {ev['contact']['name']}")
    elif t not in {"file.progress", "chat.sent"}:
        print(json.dumps(ev))


def _plain(msg: str, who: str) -> str:
    """Node errors in words for people: no "peer" and no protocol terms (design rule 2)."""
    who = who or "Your contact"
    if "peer unreachable" in msg:
        return f"{who} isn't reachable right now. Try again when they are online"
    if "message not delivered" in msg:
        return f"the message didn't reach {who}; try again"
    if "peer declined the file" in msg:
        return f"{who} declined the file"
    return msg


def _passphrase(path: Path | None) -> bytes | None:
    """The identity passphrase: a file (first line) wins over $BELUGA_PASSPHRASE. Never logged."""
    if path is not None:
        lines = path.read_bytes().splitlines()
        return lines[0] if lines and lines[0] else None
    env = os.environ.get("BELUGA_PASSPHRASE", "")
    return env.encode() if env else None


async def _run_node(data: Path, args: argparse.Namespace) -> int:
    logging.basicConfig(
        level=logging.DEBUG if args.verbose else logging.INFO,
        format="%(asctime)s %(levelname)s %(name)s: %(message)s",
    )
    node = Node(
        Config(
            data,
            args.listen,
            tuple(args.advertise),
            args.downloads,
            passphrase=_passphrase(args.passphrase_file),
            lan=args.lan,
            relay="" if args.relay == "off" else args.relay,
            behind_nat=args.behind_nat or args.attach == "on",
            holepunch=args.holepunch,
            auto_accept=args.auto_accept,
            nearby=args.nearby,
            bt_channel=args.bt_channel,
        )
    )
    await node.start()
    api = await serve(node, data / "api.sock")
    print(f"beluga-py node {node.ident.short} up; API at {data / 'api.sock'}", file=sys.stderr)
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for sig in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(sig, stop.set)
    await stop.wait()
    api.close()
    await node.close()
    (data / "api.sock").unlink(missing_ok=True)
    return 0


Show = Callable[[Any], None]


def _show_contacts(r: Any) -> None:
    if not r["contacts"]:
        print("no contacts yet: create an invite with `beluga invite` and send it to a friend")
    for c in r["contacts"]:
        print(f"{c['name']}  (verified)" if c["verified"] else c["name"])


def _show_safety(r: Any) -> None:
    print(f"Safety number with {r['name']}:\n")
    groups = r["safety_number"].split()
    print("  " + " ".join(groups[:6]) + "\n  " + " ".join(groups[6:]) + "\n")
    if r["verified"]:
        print("You already verified this contact.")
    else:
        print(
            f"Compare it with {r['name']}, in person or on a call. If every digit matches, run\n"
            f'  beluga verify "{r["name"]}" --yes\n'
            "If it doesn't match, someone else may have used your invite: remove this contact "
            "(beluga remove) and swap a new invite in person."
        )


def _show_info(verbose: bool) -> Show:
    def show(r: Any) -> None:
        name = r["name"] or '(not set: beluga name "Your Name")'
        print(f"name: {name}\nBeluga ID: {r['short']}\ncontacts: {r['contacts']}")
        if verbose:
            for k in ("impl", "node_id", "public_key", "listen", "observed"):
                print(f"{k}: {r.get(k)}")

    return show


def _show_entries(r: Any) -> None:
    for e in r["entries"]:
        print(f"{e['name']}/" if e["dir"] else f"{e['name']}  ({e['size']} bytes)")
    if r["more"]:
        print("… more entries (use --json and offset)")


def _show_share(r: Any) -> None:
    print(f"shared folder: {r['root'] or '(none)'}")
    for c in r["allowed"]:
        print(f"  {c['name'] or c['short']}")


def _show_history(names: Names) -> Show:
    def show(r: Any) -> None:
        for m in r["messages"]:
            who = "me" if m["outgoing"] else names.of(m["contact"])
            notes = {"pending": "  (waiting)", "waiting": "  (waiting)", "sending": "  (sending)"}
            note = notes.get(m["state"], "  (not sent)" if m["state"] == "failed" else "")
            f = m.get("file")
            body = f"[file: {f['name']}, {_size(f['size'])}]" if f else m["text"]
            print(f"[{_time(m['sent_at_ms'])}] {who}: {body}{note}")

    return show


async def _client(data: Path, args: argparse.Namespace) -> int:
    try:
        client = await Client.connect(data / "api.sock")
    except OSError:
        print("no node running for this data directory (try `beluga run`)", file=sys.stderr)
        return 1
    names = Names()
    with contextlib.suppress(ApiError):
        await names.refresh(client)
    new_name = getattr(args, "new_name", None)
    raw: dict[str, Any] = {}
    if args.cmd == "call":
        try:
            raw = json.loads(args.params)
        except ValueError:
            raw = None  # type: ignore[assignment]
        if not isinstance(raw, dict):
            print("error: call: PARAMS must be a JSON object", file=sys.stderr)
            await client.close()
            return 1
    calls: dict[str, tuple[str, dict[str, Any], Show]] = {
        "call": (getattr(args, "method", ""), raw, lambda r: print(json.dumps(r, indent=2))),
        "info": ("node.info", {}, _show_info(getattr(args, "verbose", False))),
        "name": (
            ("node.info", {}, lambda r: print(r["name"]))
            if new_name is None
            else (
                "profile.set",
                {"name": new_name},
                lambda r: print(
                    f"new contacts will see you as {r['name']}" if r["name"] else "name cleared"
                ),
            )
        ),
        "accept": (
            "file.accept",
            {"transfer": getattr(args, "transfer", ""), "accept": True},
            lambda r: print("accepted: the file is on its way (see events)"),
        ),
        "decline": (
            "file.accept",
            {"transfer": getattr(args, "transfer", ""), "accept": False},
            lambda r: print("declined"),
        ),
        "invite": (
            "invite.create",
            {"ttl_s": getattr(args, "ttl", 0)},
            lambda r: print(r["link" if args.web else "uri"]),
        ),
        "add": (
            "contact.add",
            {"uri": getattr(args, "uri", ""), "name": getattr(args, "name", "")},
            lambda r: print(
                f'added {r["name"]}. To be sure it\'s really them: beluga verify "{r["name"]}"'
            ),
        ),
        "remove": (
            "contact.remove",
            {"contact": getattr(args, "contact", "")},
            lambda r: print(f"removed {r['name']} and your conversation"),
        ),
        "verify": (
            (
                "contact.verify",
                {"contact": getattr(args, "contact", ""), "verified": True},
                lambda r: print(f"{r['name']} is verified"),
            )
            if getattr(args, "yes", False)
            else (
                "contact.verify",
                {"contact": getattr(args, "contact", ""), "verified": False},
                lambda r: print(f"{r['name']} is no longer verified"),
            )
            if getattr(args, "undo", False)
            else ("contact.safety", {"contact": getattr(args, "contact", "")}, _show_safety)
        ),
        "contacts": ("contact.list", {}, _show_contacts),
        "send": (
            "chat.send",
            {"contact": getattr(args, "contact", ""), "text": getattr(args, "text", "")},
            lambda r: print(
                f"{names.of(r['contact'])} isn't reachable right now. "
                "The message will go when they're online."
                if r["state"] == "pending"
                else f"delivered to {names.of(r['contact'])}"
            ),
        ),
        "history": (
            "chat.history",
            {"contact": getattr(args, "contact", "")},
            _show_history(names),
        ),
        "file": (
            "file.send",
            {"contact": getattr(args, "contact", ""), "path": str(getattr(args, "path", ""))},
            lambda r: print(
                f"{names.of(r['contact'])} is offline: {r['name']} goes when they're back"
                if r.get("state") == "waiting"
                else f"sent {r['name']} ({_size(r['size'])}) to {names.of(r['contact'])}"
            ),
        ),
    }
    contact, rpath = getattr(args, "contact", ""), str(getattr(args, "path", ""))
    calls |= {
        "share set": (
            "share.set",
            {"path": rpath},
            lambda r: print(f"sharing {r['root']}"),
        ),
        "share off": ("share.set", {"path": None}, lambda r: print("not sharing")),
        "share allow": (
            "share.allow",
            {"contact": contact, "allow": True},
            lambda r: print(f"{names.of(r['contact'])} may browse"),
        ),
        "share deny": (
            "share.allow",
            {"contact": contact, "allow": False},
            lambda r: print(f"{names.of(r['contact'])} may not browse"),
        ),
        "share status": ("share.status", {}, _show_share),
        "share ls": ("share.list", {"contact": contact, "path": rpath}, _show_entries),
        "share get": (
            "share.get",
            {"contact": contact, "path": rpath},
            lambda r: print(f"saved {r['path']} ({r['size']} bytes)"),
        ),
    }
    try:
        if args.cmd == "events":
            async for ev in await client.subscribe():
                print(json.dumps(ev)) if args.json else _print_event(ev, names)
            return 0
        key = f"share {args.share_cmd}" if args.cmd == "share" else args.cmd
        method, params, show = calls[key]
        result: Any
        if method == "chat.history":
            result = {"messages": await client.history(params["contact"])}
        else:
            result = await client.call(method, params)
        print(json.dumps(result, indent=2)) if args.json else show(result)
        return 0
    except ApiError as e:
        print(f"error: {_plain(str(e), getattr(args, 'contact', ''))}", file=sys.stderr)
        return 1
    finally:
        with contextlib.suppress(Exception):
            await client.close()


def main(argv: list[str] | None = None) -> int:
    parser = _parser()
    args = parser.parse_args(argv)
    if args.cmd == "version":
        print(__version__)
        return 0
    if args.cmd is None:
        parser.print_help(sys.stderr)
        return 2
    data = (args.data or default_data_dir()).expanduser()
    if args.cmd == "share" and args.share_cmd == "set":
        args.path = args.path.expanduser().resolve()  # the node may run in another directory
    try:
        if args.cmd == "run":
            return asyncio.run(_run_node(data, args))
        if args.cmd == "bench":
            from beluga import bench

            return bench.main(
                data / "api.sock",
                args.bench_kind,
                args.contact,
                args.count,
                args.concurrency,
                args.size,
            )
        return asyncio.run(_client(data, args))
    except KeyboardInterrupt:
        return 130
    except (NodeError, IdentityError) as e:
        print(f"error: {e}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
