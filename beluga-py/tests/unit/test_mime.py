"""File.mime (spec/local-api.md "Media types"): the same table and cases as the Go node."""

from __future__ import annotations

import re
from pathlib import Path

import pytest

from beluga.node import mime

SPEC = Path(__file__).parents[3] / "spec" / "local-api.md"


# The same cases as mimeCases in beluga-go/internal/node/attachments_test.go.
@pytest.mark.parametrize(
    ("name", "want"),
    [
        ("a.png", "image/png"),
        ("B.JPEG", "image/jpeg"),
        ("c.webp", "image/webp"),
        ("d", ""),
        ("e.txt", "text/plain"),
        ("photo.heic", "image/heic"),
        ("backup.tar.gz", "application/gzip"),
        ("x.bz2", "application/x-bzip2"),
        (".png", ""),
        ("a.", ""),
        ("", ""),
        ("a.unknown", ""),
        ("a.g\u0130f", ""),
        ("a.m\u212av", ""),
        ("a b.PdF", "application/pdf"),
        ("dir.png/x", ""),
    ],
)
def test_mime_of(name: str, want: str) -> None:
    assert mime.mime_of(name) == want


def test_table_matches_spec() -> None:
    section = SPEC.read_text(encoding="utf-8").split("### Media types", 1)[1]
    want = {
        ext.strip("`"): row[0]
        for row in re.findall(r"(?m)^\| `([^`]+/[^`]+)` \| (.+) \|$", section)
        for ext in row[1].split(", ")
    }
    assert len(want) >= 40
    assert want == mime._TYPES
