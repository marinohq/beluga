"""Errors the node shows to its user."""

from __future__ import annotations


class NodeError(Exception):
    """A user-facing failure (unknown contact, peer unreachable, invite rejected...)."""
