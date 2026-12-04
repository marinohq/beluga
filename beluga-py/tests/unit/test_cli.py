import json
from pathlib import Path

import pytest

from beluga import __version__
from beluga.api import serve
from beluga.cli import _client, _parser, main
from beluga.node import Config, Node


def test_version(capsys: pytest.CaptureFixture[str]) -> None:
    assert main(["version"]) == 0
    assert capsys.readouterr().out.strip() == __version__


async def test_call(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    """`beluga call METHOD [PARAMS]` passes any API call through and prints its JSON answer."""
    n = Node(Config(tmp_path, "127.0.0.1:0"))
    await n.start()
    srv = await serve(n, tmp_path / "api.sock")
    try:
        args = _parser().parse_args(["call", "nearby.get"])
        assert await _client(tmp_path, args) == 0
        assert json.loads(capsys.readouterr().out) == n.nearby()
        for bad in ("[1]", "{", "null"):
            args = _parser().parse_args(["call", "nearby.set", bad])
            assert await _client(tmp_path, args) == 1
            assert "JSON object" in capsys.readouterr().err
    finally:
        srv.close()
        await n.close()
