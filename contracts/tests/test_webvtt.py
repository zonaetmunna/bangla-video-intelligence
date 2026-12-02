"""The example WebVTT file must follow the cue rules in docs/CONTRACTS.md."""

from __future__ import annotations

import re

from conftest import CONTRACTS

TIME = re.compile(r"^(\d{2}):(\d{2}):(\d{2})\.(\d{3}) --> (\d{2}):(\d{2}):(\d{2})\.(\d{3})$")
MAX_LINE_CHARS = 42
MAX_LINES = 2


def _seconds(h: str, m: str, s: str, ms: str) -> float:
    return int(h) * 3600 + int(m) * 60 + int(s) + int(ms) / 1000


def test_example_vtt_follows_cue_rules() -> None:
    text = (CONTRACTS / "subtitles" / "example.bn.vtt").read_text(encoding="utf-8")
    blocks = text.strip().split("\n\n")
    assert blocks[0].startswith("WEBVTT")
    prev_end = 0.0
    for expected_id, block in enumerate(blocks[1:]):
        lines = block.split("\n")
        assert lines[0] == str(expected_id), "cue id must be the segment idx"
        match = TIME.match(lines[1])
        assert match, lines[1]
        start, end = _seconds(*match.groups()[:4]), _seconds(*match.groups()[4:])
        assert start >= prev_end and end > start
        assert 1.0 <= end - start <= 7.0
        payload = lines[2:]
        assert 1 <= len(payload) <= MAX_LINES
        assert all(len(line) <= MAX_LINE_CHARS for line in payload)
        prev_end = end
