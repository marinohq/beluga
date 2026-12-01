"""The node's data folder: one node at a time, and what a killed one left behind. Mirrors
beluga-go/internal/node/datadir.go."""

from __future__ import annotations

import errno
import fcntl
import os
import re
import stat
import time
from pathlib import Path

from beluga.node.errors import NodeError

LOCK_FILE = "node.lock"
PART_NAME = re.compile(r"\.[0-9a-f]{16}\.part")  # what filex names a transfer that is running
PART_AGE = 3600.0  # in a folder that others may use, parts untouched for this long are left over


def lock_data_dir(data_dir: Path) -> int:
    """Take the folder for this process; closing the descriptor (or exiting) releases it."""
    fd = os.open(data_dir / LOCK_FILE, os.O_RDWR | os.O_CREAT | os.O_CLOEXEC, 0o600)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError as e:
        os.close(fd)
        raise NodeError("another Beluga node is already running on this data folder") from e
    except OSError as e:
        if e.errno not in {errno.ENOTSUP, errno.ENOLCK, errno.ENOSYS}:  # no locks here: as before
            os.close(fd)
            raise
    return fd


def sweep_parts(downloads: Path, *, own: bool) -> None:
    """Remove what transfers left behind when the node was killed. Best effort."""
    try:
        entries = list(os.scandir(downloads))
    except OSError:
        return
    for e in entries:
        if not PART_NAME.fullmatch(e.name):
            continue
        try:
            st = e.stat(follow_symlinks=False)
            if stat.S_ISREG(st.st_mode) and (own or time.time() - st.st_mtime >= PART_AGE):
                os.unlink(e.path)
        except OSError:
            continue
