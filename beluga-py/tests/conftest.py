"""Temporary folders short enough for the nodes' Unix sockets (104 bytes), which macOS's are not."""

import shutil
import sys
import tempfile
from pathlib import Path

import pytest

_base: Path | None = None


def pytest_configure(config: pytest.Config) -> None:
    global _base
    if sys.platform != "win32" and len(tempfile.gettempdir()) > 30 and not config.option.basetemp:
        _base = Path(tempfile.mkdtemp(prefix="blg", dir="/tmp"))
        config.option.basetemp = str(_base / "t")


def pytest_unconfigure() -> None:
    if _base is not None:
        shutil.rmtree(_base, ignore_errors=True)
