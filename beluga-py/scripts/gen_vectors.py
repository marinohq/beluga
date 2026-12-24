"""Generate spec/vectors/*.json from the Python reference implementation.

Run from beluga-py/:  uv run scripts/gen_vectors.py
Every invalid vector is also asserted to be rejected here, so a vector file can
never contain a case the reference implementation accepts.
"""

from __future__ import annotations

import asyncio
import hashlib
import json
from collections.abc import Callable
from functools import partial
from pathlib import Path

import blake3
import cbor2
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey

from beluga.discovery import lan, rdv
from beluga.discovery.invite import Invite, InviteError, web_link
from beluga.identity import Identity, IdentityError, KdfParams, PassphraseError, safety
from beluga.session import initiate, respond
from beluga.wire import Envelope, WireError, decode_message, encode_envelope, encode_message, pad
from beluga.wire.bodies import (
    ChatAck,
    ChatMsg,
    Chunk,
    ChunkReq,
    Delete,
    Edit,
    Entry,
    FileAccept,
    FileDone,
    FileOffer,
    FileOffer3,
    Hints,
    InviteRedeem,
    InviteResult,
    Picture,
    PictureGet,
    Ping,
    Pong,
    Profile,
    React,
    Read,
    ShareEntries,
    ShareError,
    ShareRead,
    ShareReaddir,
    ShareStat,
    ShareWalk,
    Sticker,
    Text,
    parse_body,
)

OUT = Path(__file__).resolve().parents[2] / "spec" / "vectors"
RFC8032_SEED = bytes.fromhex("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60")
RFC8032_PUB = "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"


# A 1x1 PNG (one white pixel) for the PICTURE vectors, and its BLAKE3-256 hash
# for PROFILE and PICTURE_GET.
PICTURE_PNG = bytes.fromhex(
    "89504e470d0a1a0a0000000d4948445200000001000000010802000000907753de"
    "0000000c4944415478da63f8ffff3f0005fe02fe331295140000000049454e44ae426082"
)
PICTURE_HASH = blake3.blake3(PICTURE_PNG).digest()


def write(name: str, obj: object) -> None:
    (OUT / name).write_text(json.dumps(obj, indent=2, ensure_ascii=False) + "\n")


def must_reject(fn: Callable[[], object], exc: type[Exception], what: str) -> None:
    try:
        fn()
    except exc:
        return
    raise AssertionError(f"reference accepted invalid vector: {what}")


def identity_vectors() -> None:
    ident = Identity(RFC8032_SEED)
    assert ident.public_key.hex() == RFC8032_PUB, "RFC 8032 test 1 mismatch"
    write(
        "identity.json",
        {
            "description": "seed -> Ed25519 public key -> NodeID=SHA-256(pub) -> short; "
            "identity file = CBOR {0:1, 1:seed}",
            "vectors": [
                {
                    "name": "rfc8032_test1",
                    "seed_hex": RFC8032_SEED.hex(),
                    "public_key_hex": ident.public_key.hex(),
                    "node_id_hex": ident.node_id.hex(),
                    "short": ident.short,
                    "file_hex": ident.to_bytes().hex(),
                }
            ],
            "encrypted": encrypted_identity_vectors(ident),
        },
    )


def encrypted_identity_vectors(ident: Identity) -> dict[str, object]:
    """File version 2 (spec §1.1). Cheap Argon2id costs keep tests fast; real files use 64 MiB."""
    salt = bytes(range(16))
    nonce = bytes(range(100, 112))
    cases = [
        ("one_lane", "correct horse battery staple", KdfParams(memory_kib=1024, passes=1, lanes=1)),
        ("four_lanes_utf8", "ballena-\U0001f40b", KdfParams(memory_kib=64, passes=2, lanes=4)),
    ]
    valid = []
    for name, pw, params in cases:
        file = ident.to_encrypted_bytes(pw.encode(), params, salt=salt, nonce=nonce)
        assert Identity.from_bytes(file, pw.encode()).seed == ident.seed
        valid.append(
            {
                "name": name,
                "passphrase": pw,
                "salt_hex": salt.hex(),
                "nonce_hex": nonce.hex(),
                "memory_kib": params.memory_kib,
                "passes": params.passes,
                "lanes": params.lanes,
                "file_hex": file.hex(),
            }
        )
    good = bytes.fromhex(valid[0]["file_hex"])  # type: ignore[arg-type]
    obj = cbor2.loads(good)
    tampered_cost = cbor2.dumps({**obj, 1: {**obj[1], 1: 1032}}, canonical=True)
    flipped = cbor2.dumps({**obj, 3: bytes([obj[3][0] ^ 1]) + obj[3][1:]}, canonical=True)
    too_much = cbor2.dumps({**obj, 1: {**obj[1], 1: 4 * 1024 * 1024}}, canonical=True)
    reject = [
        ("wrong_passphrase", good, "correct horse battery stapler", "passphrase"),
        ("no_passphrase", good, "", "passphrase"),
        ("tampered_cost", tampered_cost, cases[0][1], "passphrase"),
        ("flipped_ciphertext_bit", flipped, cases[0][1], "passphrase"),
        ("memory_out_of_range", too_much, cases[0][1], "invalid"),
    ]
    out = []
    for rname, data, rpw, kind in reject:
        exc = PassphraseError if kind == "passphrase" else IdentityError
        must_reject(lambda d=data, p=rpw: Identity.from_bytes(d, p.encode()), exc, rname)
        out.append({"name": rname, "file_hex": data.hex(), "passphrase": rpw, "error": kind})
    return {
        "description": "identity file version 2: Argon2id(passphrase UTF-8, salt) -> 32-byte key; "
        "ChaCha20-Poly1305(key, nonce, seed, aad = CBOR {0:2, 1:kdf, 2:nonce}); "
        "error 'passphrase' = missing/wrong passphrase or altered file, "
        "'invalid' = rejected before decrypting",
        "seed_hex": ident.seed.hex(),
        "valid": valid,
        "reject": out,
    }


def envelope_vectors() -> None:
    cases = [
        ("ping", 1, bytes(range(16)), {0: 42}),
        ("chat_msg_utf8", 10, bytes(range(16, 32)), {0: "hello belu 🐋", 1: 1763078400000}),
        ("chat_ack", 11, bytes(range(32, 48)), {0: b"\xaa" * 16}),
        ("chat_msg_bucket_1024", 10, bytes(range(48, 64)), {0: "a" * 300, 1: 0}),
    ]
    out = []
    for name, t, mid, body in cases:
        env = Envelope(t=t, body=body, id=mid)
        msg = encode_message(env)
        assert decode_message(msg) == env
        v = {
            "name": name,
            "v": env.v,
            "t": t,
            "id_hex": mid.hex(),
            "body_cbor_hex": cbor2.dumps(body, canonical=True).hex(),
            "envelope_cbor_hex": encode_envelope(env).hex(),
            "padded_len": len(msg) - 4,
            "message_sha256": hashlib.sha256(msg).hexdigest(),
        }
        v["message_hex"] = msg.hex()
        out.append(v)
    write(
        "envelope.json",
        {
            "description": "Envelope fields -> deterministic CBOR -> padded -> "
            "len:u32be || padded. "
            "Sizes above 65536 are covered by padding.json.",
            "vectors": out,
        },
    )


def padding_vectors() -> None:
    sizes = [
        (2, 256),
        (256, 256),
        (257, 1024),
        (1024, 1024),
        (1025, 4096),
        (16385, 65536),
        (65536, 65536),
        (65537, 131072),
        (131073, 196608),
    ]
    from beluga.wire import padded_size

    for c, p in sizes:
        assert padded_size(c) == p, (c, p)

    ping = encode_message(Envelope(t=1, body={0: 42}, id=bytes(range(16))))
    env_cbor = encode_envelope(Envelope(t=1, body={0: 42}, id=bytes(range(16))))

    def frame(padded: bytes) -> bytes:
        return len(padded).to_bytes(4, "big") + padded

    nonzero = bytearray(ping)
    nonzero[-1] = 1
    wrong_bucket = frame(
        (1024 - 2 - len(env_cbor)).to_bytes(2, "big") + env_cbor + bytes(1024 - 2 - len(env_cbor))
    )
    huge_pad = frame(b"\xff\xff" + env_cbor + bytes(256 - 2 - len(env_cbor)))
    # v encoded as 0x18 0x00 (non-shortest integer)
    nonshort = b"\xa4\x00\x18\x00\x01\x01\x02\x50" + bytes(range(16)) + b"\x03\xa1\x00\x18\x2a"
    extra_key = cbor2.dumps({0: 0, 1: 1, 2: bytes(range(16)), 3: {}, 4: 0}, canonical=True)
    short_id = cbor2.dumps({0: 0, 1: 1, 2: b"\x00" * 15, 3: {}}, canonical=True)
    invalid = {
        "nonzero_padding": bytes(nonzero),
        "non_canonical_bucket": wrong_bucket,
        "pad_len_exceeds_payload": huge_pad,
        "length_prefix_mismatch": ping[:-1],
        "trailing_byte": ping + b"\x00",
        "oversized_length_prefix": (1 << 20 | 1).to_bytes(4, "big"),
        "non_shortest_cbor_int": frame(pad(nonshort)),
        "envelope_extra_key": frame(pad(extra_key)),
        "envelope_id_15_bytes": frame(pad(short_id)),
    }
    for name, data in invalid.items():
        must_reject(lambda d=data: decode_message(d), WireError, name)
    write(
        "padding.json",
        {
            "description": "padded_size(content_len) for content_len = 2 + len(envelope_cbor); "
            "invalid messages must be rejected by decode_message.",
            "sizes": [{"content_len": c, "padded_len": p} for c, p in sizes],
            "invalid_messages": [{"name": k, "message_hex": v.hex()} for k, v in invalid.items()],
        },
    )


def invite_vectors() -> None:
    inv = Invite(
        pub=bytes.fromhex(RFC8032_PUB),
        hints=("192.168.1.10:7400", "/ip4/192.168.1.10/udp/7400/quic-v1"),
        secret=bytes(range(16)),
        exp=1767225600,
    )
    uri = inv.to_uri()
    upper = "beluga://invite/" + uri.removeprefix("beluga://invite/").upper()
    assert Invite.from_uri(uri) == inv
    assert Invite.from_uri(upper) == inv
    empty = Invite(pub=bytes.fromhex(RFC8032_PUB), hints=(), secret=b"\x11" * 16, exp=0)

    def mk(obj: object) -> str:
        import base64

        return (
            "beluga://invite/"
            + base64.b32encode(cbor2.dumps(obj, canonical=True)).decode().rstrip("=").lower()
        )

    good = {0: 1, 1: bytes.fromhex(RFC8032_PUB), 2: [], 3: b"\x11" * 16, 4: 0}
    import base64

    invalid = {
        "wrong_scheme": "beluga://inv/" + uri.split("/")[-1],
        "other_web_page": web_link(uri).replace("marinohq.github.io", "example.org"),
        "web_link_without_hash": web_link(uri).replace("#", ""),
        "bad_base32_char": uri[:-1] + "1",
        "version_2": mk(good | {0: 2}),
        "pub_31_bytes": mk(good | {1: b"\x00" * 31}),
        "secret_15_bytes": mk(good | {3: b"\x00" * 15}),
        "hint_not_text": mk(good | {2: [b"\x00"]}),
        "missing_exp": mk({k: v for k, v in good.items() if k != 4}),
        "trailing_data": "beluga://invite/"
        + base64.b32encode(cbor2.dumps(good, canonical=True) + b"\x00")
        .decode()
        .rstrip("=")
        .lower(),
    }
    for name, u in invalid.items():
        must_reject(lambda u=u: Invite.from_uri(u), InviteError, name)
    write(
        "invite.json",
        {
            "description": "Invite fields <-> beluga://invite/<lowercase base32, no padding, "
            "of deterministic CBOR>. "
            "Decoders must also accept the uppercase base32 form, and the link: the same invite "
            "after the web page's prefix.",
            "vectors": [
                {
                    "name": n,
                    "pub_hex": i.pub.hex(),
                    "hints": list(i.hints),
                    "secret_hex": i.secret.hex(),
                    "exp": i.exp,
                    "uri": i.to_uri(),
                    "link": web_link(i.to_uri()),
                }
                for n, i in (("two_hints", inv), ("no_hints", empty))
            ],
            "invalid_uris": [{"name": k, "uri": v} for k, v in invalid.items()],
        },
    )


def message_vectors() -> None:
    fid = bytes(range(0x40, 0x50))
    digest = bytes.fromhex(
        "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262"
    )  # BLAKE3("")
    cases = [
        ("ping", Ping(7)),
        ("pong", Pong(7)),
        ("invite_redeem", InviteRedeem(bytes(range(16)), ("192.168.1.20:7400",), "Bob")),
        ("invite_redeem_no_name", InviteRedeem(bytes(range(16)), (), "")),
        ("invite_result_ok", InviteResult(True, "Alice \U0001f40b")),
        ("chat_msg", ChatMsg("hi belu", 1763078400000)),
        ("chat_ack", ChatAck(b"\xaa" * 16)),
        ("hints", Hints(("192.168.1.20:7400", "bt:AA:BB:CC:DD:EE:FF/7"))),
        ("file_offer", FileOffer(fid, "notes.txt", 100000, 61440, digest)),
        ("file_accept", FileAccept(fid, True)),
        ("chunk_req", ChunkReq(fid, 1)),
        ("chunk", Chunk(fid, 1, b"belu" * 4)),
        ("file_done", FileDone(fid, True)),
        ("share_walk", ShareWalk("photos/2026")),
        ("share_stat_root", ShareStat(Entry("", True, 0, 1763078400))),
        ("share_readdir", ShareReaddir("photos", 64)),
        (
            "share_entries",
            ShareEntries(
                (Entry("2026", True, 0, 1763078400), Entry("notes.txt", False, 100000, 1763078401)),
                True,
            ),
        ),
        ("share_read", ShareRead("photos/2026/belu.png")),
        ("share_error_not_found", ShareError(2)),
        ("profile_portrait", Profile(3, "Sam \U0001f40b", "wave-3", b"")),
        ("profile_picture", Profile(4, "Sam", "", PICTURE_HASH)),
        ("profile_none", Profile(1, "", "", b"")),
        ("picture_get", PictureGet(PICTURE_HASH)),
        ("picture", Picture(PICTURE_PNG)),
        # chat 0.3.0 (§5.6); appended, so the ids above stay the same
        ("text", Text("hi belu", 1763078400000, b"", 1)),
        ("text_reply", Text("me too \U0001f40b", 1763078401000, b"\x13" * 16, 3)),
        ("react", React(b"\x13" * 16, "\U0001f40b", 4)),
        ("react_remove", React(b"\x13" * 16, "", 5)),
        ("edit", Edit(b"\x13" * 16, "hi Belu", 6)),
        ("delete", Delete(b"\x13" * 16, 7)),
        ("read", Read(7)),
        ("sticker", Sticker(0, 2, b"", 1763078402000, 8)),
        ("sticker_reply", Sticker(0, 5, fid, 1763078403000, 2**53 - 1)),
        # files 0.3.0 (§5.7); appended, so the ids above stay the same
        (
            "file_offer_3_voice",
            FileOffer3(fid, "voice.ogg", 18000, 61440, digest, 2, "audio/ogg", 4200, b""),
        ),
        (
            "file_offer_3_image",
            FileOffer3(fid, "belu.png", 100000, 61440, digest, 1, "image/png", 0, PICTURE_PNG),
        ),
        ("file_offer_3_file", FileOffer3(fid, "notes", 0, 61440, digest, 0, "", 0, b"")),
    ]
    out = []
    for i, (name, body) in enumerate(cases):
        env = body.envelope(bytes([i]) * 16)
        msg = encode_message(env)
        back = decode_message(msg)
        assert parse_body(back) == body, name
        out.append(
            {
                "name": name,
                "t": int(body.TYPE),
                "id_hex": env.id.hex(),
                "body_cbor_hex": cbor2.dumps(env.body, canonical=True).hex(),
                "message_hex": msg.hex(),
            }
        )
    good_offer = {0: fid, 1: "a.txt", 2: 1, 3: 61440, 4: digest}
    good_offer3 = good_offer | {5: 0, 6: "", 7: 0, 8: b""}
    invalid: list[tuple[str, int, dict[int, object]]] = [
        ("ping_negative", 1, {0: -1}),
        ("ping_extra_key", 1, {0: 1, 1: 0}),
        ("retired_redeem_0_1", 3, {0: b"\x00" * 16, 1: []}),
        ("retired_result_0_1", 4, {0: True}),
        ("redeem_secret_15", 5, {0: b"\x00" * 15, 1: [], 2: ""}),
        ("redeem_17_hints", 5, {0: b"\x00" * 16, 1: ["h"] * 17, 2: ""}),
        ("redeem_empty_hint", 5, {0: b"\x00" * 16, 1: [""], 2: ""}),
        ("redeem_missing_name", 5, {0: b"\x00" * 16, 1: []}),
        ("redeem_name_65_bytes", 5, {0: b"\x00" * 16, 1: [], 2: "a" * 65}),
        ("redeem_name_newline", 5, {0: b"\x00" * 16, 1: [], 2: "a\nb"}),
        ("redeem_name_bidi_override", 5, {0: b"\x00" * 16, 1: [], 2: "abc\u202edcba"}),
        ("result_not_bool", 6, {0: 1, 1: ""}),
        ("result_name_c1_control", 6, {0: True, 1: "a\x85"}),
        ("hints_empty", 12, {0: []}),
        ("hints_17", 12, {0: ["h"] * 17}),
        ("hints_too_long", 12, {0: ["h" * 257]}),
        ("chat_empty_text", 10, {0: "", 1: 0}),
        ("chat_text_too_long", 10, {0: "a" * 16385, 1: 0}),
        ("chat_missing_time", 10, {0: "hi"}),
        ("ack_id_15", 11, {0: b"\x00" * 15}),
        ("offer_name_slash", 20, good_offer | {1: "../a"}),
        ("offer_name_dotdot", 20, good_offer | {1: ".."}),
        ("offer_name_nul", 20, good_offer | {1: "a\x00b"}),
        ("offer_chunk_zero", 20, good_offer | {3: 0}),
        ("offer_chunk_too_big", 20, good_offer | {3: 262145}),
        ("offer_hash_31", 20, good_offer | {4: b"\x00" * 31}),
        ("accept_not_bool", 21, {0: fid, 1: 0}),
        ("chunk_data_too_big", 23, {0: fid, 1: 0, 2: b"\x00" * 262145}),
        ("done_missing_ok", 24, {0: fid}),
        ("walk_leading_slash", 30, {0: "/etc"}),
        ("walk_dotdot", 30, {0: "photos/../.."}),
        ("walk_empty_component", 30, {0: "photos//a"}),
        ("walk_trailing_slash", 30, {0: "photos/"}),
        ("walk_path_too_long", 30, {0: "a/" * 512 + "a"}),
        ("stat_name_slash", 31, {0: "a/b", 1: False, 2: 1, 3: 0}),
        ("stat_dir_not_bool", 31, {0: "a", 1: 1, 2: 1, 3: 0}),
        ("readdir_negative_offset", 32, {0: "", 1: -1}),
        ("entries_65", 33, {0: [["a", False, 0, 0]] * 65, 1: False}),
        ("entries_short_entry", 33, {0: [["a", False, 0]], 1: False}),
        ("entries_dotdot_name", 33, {0: [["..", True, 0, 0]], 1: False}),
        ("read_backslash", 34, {0: "a\\b"}),
        ("error_code_zero", 35, {0: 0}),
        ("error_code_unknown", 35, {0: 5}),
        ("profile_missing_picture", 40, {0: 1, 1: "", 2: ""}),
        ("profile_portrait_and_picture", 40, {0: 1, 1: "", 2: "wave-3", 3: PICTURE_HASH}),
        ("profile_portrait_uppercase", 40, {0: 1, 1: "", 2: "Wave-3", 3: b""}),
        ("profile_portrait_two_digits", 40, {0: 1, 1: "", 2: "wave-12", 3: b""}),
        ("profile_portrait_no_tint", 40, {0: 1, 1: "", 2: "wave", 3: b""}),
        ("profile_picture_31", 40, {0: 1, 1: "", 2: "", 3: b"\x00" * 31}),
        ("profile_name_bidi_override", 40, {0: 1, 1: "abc\u202edcba", 2: "", 3: b""}),
        ("profile_negative_version", 40, {0: -1, 1: "", 2: "", 3: b""}),
        ("picture_get_31", 41, {0: b"\x00" * 31}),
        ("picture_empty", 42, {0: b""}),
        ("picture_too_big", 42, {0: PICTURE_PNG + b"\x00" * 65536}),
        ("picture_svg", 42, {0: b"<svg xmlns='http://www.w3.org/2000/svg'/>"}),
        ("text_empty", 13, {0: "", 1: 0, 2: b"", 3: 1}),
        ("text_too_long", 13, {0: "a" * 16385, 1: 0, 2: b"", 3: 1}),
        ("text_reply_to_15", 13, {0: "hi", 1: 0, 2: b"\x00" * 15, 3: 1}),
        ("text_reply_to_not_bytes", 13, {0: "hi", 1: 0, 2: "", 3: 1}),
        ("text_reply_to_null", 13, {0: "hi", 1: 0, 2: None, 3: 1}),
        ("text_lamport_zero", 13, {0: "hi", 1: 0, 2: b"", 3: 0}),
        ("text_lamport_2_53", 13, {0: "hi", 1: 0, 2: b"", 3: 2**53}),
        ("text_as_0_2_body", 13, {0: "hi", 1: 0}),
        ("text_extra_key", 13, {0: "hi", 1: 0, 2: b"", 3: 1, 4: 0}),
        ("react_target_15", 14, {0: b"\x00" * 15, 1: "x", 2: 1}),
        ("react_emoji_33_bytes", 14, {0: b"\x00" * 16, 1: "a" * 33, 2: 1}),
        ("react_emoji_newline", 14, {0: b"\x00" * 16, 1: "\n", 2: 1}),
        ("react_emoji_bidi", 14, {0: b"\x00" * 16, 1: "\u202e", 2: 1}),
        ("react_missing_lamport", 14, {0: b"\x00" * 16, 1: "x"}),
        ("edit_empty_text", 15, {0: b"\x00" * 16, 1: "", 2: 1}),
        ("edit_target_17", 15, {0: b"\x00" * 17, 1: "a", 2: 1}),
        ("delete_lamport_negative", 16, {0: b"\x00" * 16, 1: -1}),
        ("delete_target_empty", 16, {0: b"", 1: 1}),
        ("read_lamport_zero", 17, {0: 0}),
        ("read_not_uint", 17, {0: "1"}),
        ("sticker_pack_too_big", 18, {0: 65536, 1: 0, 2: b"", 3: 0, 4: 1}),
        ("sticker_index_too_big", 18, {0: 0, 1: 65536, 2: b"", 3: 0, 4: 1}),
        ("sticker_reply_to_1", 18, {0: 0, 1: 0, 2: b"\x00", 3: 0, 4: 1}),
        ("sticker_lamport_zero", 18, {0: 0, 1: 0, 2: b"", 3: 0, 4: 0}),
        ("unknown_type", 99, {0: 0}),
        ("unused_type_19", 19, {0: 0}),
        ("offer_0_3_body_on_0_2_type", 20, good_offer3),
        ("offer3_as_0_2_body", 25, good_offer),
        ("offer3_name_slash", 25, good_offer3 | {1: "../a"}),
        ("offer3_kind_4", 25, good_offer3 | {5: 4}),
        ("offer3_mime_uppercase", 25, good_offer3 | {6: "Audio/Ogg"}),
        ("offer3_mime_no_slash", 25, good_offer3 | {6: "audio"}),
        ("offer3_mime_two_slashes", 25, good_offer3 | {6: "a/b/c"}),
        ("offer3_mime_128_bytes", 25, good_offer3 | {6: "a/" + "b" * 126}),
        ("offer3_duration_above_a_day", 25, good_offer3 | {7: 86400001}),
        ("offer3_thumb_too_big", 25, good_offer3 | {8: PICTURE_PNG + b"\x00" * 8192}),
        ("offer3_thumb_svg", 25, good_offer3 | {8: b"<svg xmlns='http://www.w3.org/2000/svg'/>"}),
        ("offer3_thumb_not_bytes", 25, good_offer3 | {8: ""}),
        ("unused_type_26", 26, {0: 0}),
    ]
    bad = []
    for name, t, body in invalid:
        env = Envelope(t=t, body=body, id=bytes(16))
        must_reject(lambda e=env: parse_body(e), WireError, name)
        bad.append({"name": name, "t": t, "body_cbor_hex": cbor2.dumps(body, canonical=True).hex()})
    write(
        "messages.json",
        {
            "description": "One valid body per message type (spec/app-protocol.md section 5) -> "
            "message bytes. Invalid bodies (wrong keys, types or limits, unknown t) must be "
            "rejected by the body decoder.",
            "vectors": out,
            "invalid_bodies": bad,
        },
    )


def rendezvous_vectors() -> None:
    """§6: pair secret from two identities, per-epoch keys for each direction, sealed records."""
    a, b = Identity(RFC8032_SEED), Identity(bytes(range(32)))
    secret = rdv.pair_secret(a.seed, a.public_key, b.public_key)
    assert secret == rdv.pair_secret(b.seed, b.public_key, a.public_key), (
        "pair secret not symmetric"
    )
    now = 1_795_000_000  # 2026-11-18T08:26:40Z
    epoch = rdv.epoch_of(now)
    ka = rdv.record_keys(secret, epoch, a.public_key)  # A publishes for B
    kb = rdv.record_keys(secret, epoch, b.public_key)  # B publishes for A
    assert ka.key_id != kb.key_id
    nonce = bytes(range(100, 112))
    short = ("/ip4/192.0.2.10/tcp/4001", "/ip4/192.0.2.10/udp/4001/quic-v1")
    long_ = tuple(f"/ip4/198.51.100.{i}/tcp/{4000 + i}" for i in range(12))
    records = []
    for name, hints in (("small_bucket", short), ("large_bucket", long_)):
        value = rdv.seal(ka, now, hints, nonce)
        assert rdv.open_record(ka, value, now) == rdv.Record(now, hints)
        records.append(
            {
                "name": name,
                "published": now,
                "hints": list(hints),
                "nonce_hex": nonce.hex(),
                "value_hex": value.hex(),
                "size": len(value),
            }
        )
    good = bytes.fromhex(records[0]["value_hex"])  # type: ignore[arg-type]
    flipped = bytearray(good)
    flipped[40] ^= 1
    future = rdv.seal(ka, now + 2 * rdv.EPOCH_SECONDS, short, nonce)
    invalid = [
        ("tampered_ciphertext", bytes(flipped).hex(), "publisher_a"),
        ("wrong_direction_keys", good.hex(), "publisher_b"),
        ("truncated", good[:-1].hex(), "publisher_a"),
        ("published_two_epochs_ahead", future.hex(), "publisher_a"),
    ]
    for what, hexv, keyname in invalid:
        keys = ka if keyname == "publisher_a" else kb
        must_reject(
            partial(rdv.open_record, keys, bytes.fromhex(hexv), now), rdv.RendezvousError, what
        )
    write(
        "rendezvous.json",
        {
            "description": (
                "pair_secret = HKDF(X25519(a, B), salt='', "
                "info='beluga/pair'||lo_pub||hi_pub); "
                "okm = HKDF(pair_secret, salt=epoch_u64be, info='beluga/rdv'||pub_P, 64)"
                " -> key_id || aead_key; value = nonce || ChaCha20-Poly1305(aead_key, nonce, "
                "padded CBOR {0: published, 1: hints}, ad=key_id)"
            ),
            "seed_a_hex": a.seed.hex(),
            "pub_a_hex": a.public_key.hex(),
            "seed_b_hex": b.seed.hex(),
            "pub_b_hex": b.public_key.hex(),
            "pair_secret_hex": secret.hex(),
            "now": now,
            "epoch": epoch,
            "publisher_a": {
                "key_id_hex": ka.key_id.hex(),
                "aead_key_hex": ka.aead_key.hex(),
                "dht_key_hex": ka.dht_key.hex(),
            },
            "publisher_b": {
                "key_id_hex": kb.key_id.hex(),
                "aead_key_hex": kb.aead_key.hex(),
                "dht_key_hex": kb.dht_key.hex(),
            },
            "records": records,
            "invalid": [{"name": w, "value_hex": h, "keys": k} for w, h, k in invalid],
        },
    )


class _TapConn:
    """One end of an in-memory byte pipe that records everything it writes."""

    def __init__(self, inbox: asyncio.StreamReader, outbox: asyncio.StreamReader) -> None:
        self._in, self._out = inbox, outbox
        self.wrote = bytearray()

    async def readexactly(self, n: int, /) -> bytes:
        return await self._in.readexactly(n)

    async def write(self, data: bytes) -> None:
        self.wrote += data
        self._out.feed_data(data)

    async def close(self) -> None:
        self._out.feed_eof()

    @property
    def remote_addr(self) -> str:
        return "tap"


async def _transcript(known: bool, proto: str) -> dict[str, object]:
    a, b = Identity(RFC8032_SEED), Identity(bytes(range(32)))
    ea = X25519PrivateKey.from_private_bytes(bytes([0x11]) * 32)
    eb = X25519PrivateKey.from_private_bytes(bytes([0x22]) * 32)
    to_b, to_a = asyncio.StreamReader(), asyncio.StreamReader()
    ca, cb = _TapConn(to_a, to_b), _TapConn(to_b, to_a)
    sa, sb = await asyncio.gather(
        initiate(ca, a, proto, remote_pub=b.public_key if known else None, ephemeral=ea),
        respond(cb, b, lambda _p, _k: True, ephemeral=eb),
    )
    handshake_i, handshake_r = bytes(ca.wrote), bytes(cb.wrote)
    mid = bytes(range(0x30, 0x40))
    await sa.send_message(Ping(7).envelope(mid))
    assert (await sb.recv_message()).body == {0: 7}
    await sb.send_message(Pong(7).envelope(mid))
    assert (await sa.recv_message()).body == {0: 7}
    return {
        "pattern": "IK" if known else "XX",
        "proto": proto,
        "initiator_seed_hex": a.seed.hex(),
        "responder_seed_hex": b.seed.hex(),
        "initiator_ephemeral_hex": bytes([0x11]).hex() * 32,
        "responder_ephemeral_hex": bytes([0x22]).hex() * 32,
        "initiator_handshake_hex": handshake_i.hex(),
        "responder_handshake_hex": handshake_r.hex(),
        "ping_id_hex": mid.hex(),
        "initiator_ping_hex": bytes(ca.wrote[len(handshake_i) :]).hex(),
        "responder_pong_hex": bytes(cb.wrote[len(handshake_r) :]).hex(),
    }


def transport_vectors() -> None:
    """spec/py-transport.md: a whole session's bytes, for the Go Bluetooth profile."""

    async def both() -> list[dict[str, object]]:
        return [
            await _transcript(False, "/beluga/contact/0.2.0"),
            await _transcript(True, "/beluga/chat/0.2.0"),
        ]

    write(
        "py-transport.json",
        {
            "description": (
                "hello + Noise XX/IK handshake + one PING/PONG, as bytes each side writes "
                "(spec/py-transport.md). Fixed ephemeral keys; the responder authorizes everyone. "
                "Used by beluga-go's Bluetooth profile (ADR 0006)."
            ),
            "transcripts": asyncio.run(both()),
        },
    )


def lan_vectors() -> None:
    """§7: blinded LAN beacons. A's tag for B, a whole beacon, and beacons that must be rejected."""
    a, b = Identity(RFC8032_SEED), Identity(bytes(range(32)))
    secret = rdv.pair_secret(a.seed, a.public_key, b.public_key)
    key_ab = lan.lan_key(secret, a.public_key)  # A's tags for B
    key_ba = lan.lan_key(secret, b.public_key)  # B's tags for A
    assert key_ab != key_ba
    nonce = bytes(range(200, 216))
    stream = iter([nonce] + [hashlib.sha256(b"filler" + bytes([i])).digest() for i in range(7)])

    def fixed(n: int) -> bytes:
        return next(stream)[:n]

    (beacon,) = lan.make([key_ab], 7400, lan.TRANSPORT_PY, rand=fixed)
    decoded = lan.decode(beacon)
    assert lan.recognise(decoded, {a.public_key: key_ab}) == a.public_key
    good = {0: 1, 1: nonce, 2: 7401, 3: 1, 4: sorted(decoded.tags)}
    invalid: list[tuple[str, object]] = [
        ("version_0", good | {0: 0}),
        ("nonce_15", good | {1: nonce[:15]}),
        ("port_0", good | {2: 0}),
        ("transport_2", good | {3: 2}),
        ("tags_7", good | {4: sorted(decoded.tags)[:7]}),
        ("tags_unsorted", good | {4: sorted(decoded.tags)[::-1]}),
        ("tags_duplicate", good | {4: [decoded.tags[0]] * 8}),
        ("tag_7_bytes", good | {4: [t[:7] for t in sorted(decoded.tags)]}),
        ("extra_key", good | {5: 0}),
    ]
    bad = []
    for name, body in invalid:
        data = cbor2.dumps(body, canonical=True)
        must_reject(lambda d=data: lan.decode(d), lan.BeaconError, name)
        bad.append({"name": name, "beacon_hex": data.hex()})
    write(
        "lan.json",
        {
            "description": "Blinded LAN beacons (spec/app-protocol.md section 7). A's beacon "
            "carries one tag for B (HMAC of the nonce under B's view of A's lan_key) and seven "
            "filler tags; B recognises A, nobody else can.",
            "a_seed_hex": a.seed.hex(),
            "b_seed_hex": b.seed.hex(),
            "pair_secret_hex": secret.hex(),
            "lan_key_a_to_b_hex": key_ab.hex(),
            "lan_key_b_to_a_hex": key_ba.hex(),
            "nonce_hex": nonce.hex(),
            "tag_a_to_b_hex": lan.tag(key_ab, nonce).hex(),
            "beacon": {"port": 7400, "transport": 0, "hex": beacon.hex()},
            "valid_libp2p_beacon_hex": cbor2.dumps(good, canonical=True).hex(),
            "invalid_beacons": bad,
        },
    )


def safety_vectors() -> None:
    """§1.2: safety numbers. Each half, and the number, which is the same from either side."""
    a, b = Identity(RFC8032_SEED), Identity(bytes(range(32)))
    number = safety.safety_number(a.public_key, b.public_key)
    assert number == safety.safety_number(b.public_key, a.public_key)
    assert len(number.replace(" ", "")) == 60
    write(
        "safety.json",
        {
            "description": "Safety numbers (spec/app-protocol.md section 1.2): per-key "
            "30-digit halves from 5200 iterations of SHA-512, sorted, shown as 12 groups of "
            "5 digits.",
            "iterations": safety.ITERATIONS,
            "vectors": [
                {
                    "a_public_key_hex": a.public_key.hex(),
                    "b_public_key_hex": b.public_key.hex(),
                    "a_half": safety.half(a.public_key),
                    "b_half": safety.half(b.public_key),
                    "safety_number": number,
                }
            ],
        },
    )


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    identity_vectors()
    envelope_vectors()
    padding_vectors()
    invite_vectors()
    message_vectors()
    rendezvous_vectors()
    lan_vectors()
    safety_vectors()
    transport_vectors()
    print(f"wrote vectors to {OUT}")


if __name__ == "__main__":
    main()
