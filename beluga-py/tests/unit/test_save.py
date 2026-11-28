"""Saving received files (filex.save): names at the file system's limit, and one name many times."""

from __future__ import annotations

import threading
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import pytest

from beluga.filex.filex import candidate_name, save


def _part(d: Path, i: int) -> Path:
    p = d / f".{i:016x}.part"
    p.write_text(str(i))
    return p


@pytest.mark.parametrize(
    "name",
    ["a" * 255, "a" * 251 + ".txt", "語" * 83 + ".pdf", "🐋" * 63 + "xyz", "." + "a" * 254],
)
def test_long_name_twice(tmp_path: Path, name: str) -> None:
    """QA H2: no room for " (1)". Run in a thread, since the old code never returned."""
    out: list[Path] = []
    errors: list[BaseException] = []

    def run() -> None:
        try:
            out.extend(save(_part(tmp_path, i), tmp_path, name) for i in range(3))
        except OSError as e:
            errors.append(e)

    t = threading.Thread(target=run, daemon=True)
    t.start()
    t.join(10)
    assert not t.is_alive()
    assert not errors
    assert len(set(out)) == 3
    assert all(len(p.name.encode()) <= 255 for p in out)
    assert sorted(p.read_text() for p in out) == ["0", "1", "2"]


# The same cases as TestCandidateName in beluga-go/internal/filex/save_test.go.
@pytest.mark.parametrize(
    ("name", "i", "limit", "want"),
    [
        ("a.txt", 0, 255, "a.txt"),
        ("a.txt", 2, 255, "a (2).txt"),
        ("a.tar.gz", 1, 255, "a.tar (1).gz"),
        ("noext", 1, 255, "noext (1)"),
        (".hidden", 1, 255, ".hidden (1)"),
        ("éééé.txt", 0, 10, "ééé.txt"),
        ("éééé.txt", 0, 9, "éé.txt"),
        ("aaaaaaaa.txt", 1, 12, "aaaa (1).txt"),
    ],
)
def test_candidate_name(name: str, i: int, limit: int, want: str) -> None:
    assert candidate_name(name, i, limit) == want


def test_gives_up(tmp_path: Path) -> None:
    part = _part(tmp_path, 1)
    with pytest.raises(FileNotFoundError):
        save(part, tmp_path / "gone", "a.txt")
    with pytest.raises(FileNotFoundError):
        save(tmp_path / "no.part", tmp_path, "a.txt")
    assert not (tmp_path / "a.txt").exists()


def test_same_name_in_parallel(tmp_path: Path) -> None:
    """QA H4: files with one name arriving together all survive."""
    parts = [_part(tmp_path, i) for i in range(150)]
    with ThreadPoolExecutor(16) as pool:
        paths = list(pool.map(lambda p: save(p, tmp_path, "image.jpg"), parts))
    assert [p.read_text() for p in paths] == [str(i) for i in range(150)]
    assert len(list(tmp_path.iterdir())) == 150
