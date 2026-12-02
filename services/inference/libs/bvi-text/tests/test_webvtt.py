"""WebVTT writer tests. Every generated file is checked with check_vtt (the contract rules)."""

from __future__ import annotations

import random
from pathlib import Path

import pytest

from bvi_text import (
    DEFAULT_RULES,
    VttRules,
    check_vtt,
    segments_to_cues,
    segments_to_vtt,
    subtitle_segments,
    write_vtt,
)
from bvi_text.webvtt import Cue, format_timestamp, hard_break, wrap_text

CONTRACTS = Path(__file__).parents[5] / "contracts"

LONG_BN = (
    "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব। প্রথমে দেখি for loop কীভাবে কাজ করে, "
    "তারপর while loop দেখব এবং শেষে কিছু উদাহরণ নিয়ে অনুশীলন করব।"
)


def seg(idx: int, start: float, end: float, text: str, **extra: object) -> dict[str, object]:
    return {"idx": idx, "start_s": start, "end_s": end, "text": text, **extra}


def test_contract_example_file_passes_checker() -> None:
    text = (CONTRACTS / "subtitles" / "example.bn.vtt").read_text(encoding="utf-8")
    assert check_vtt(text) == []


def test_simple_segments_round_trip() -> None:
    segments = [
        seg(0, 0.0, 3.2, "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব।"),
        seg(1, 3.4, 7.9, "প্রথমে দেখি for loop কীভাবে কাজ করে।"),
    ]
    vtt = segments_to_vtt(segments, mpegts=0)
    assert vtt.startswith("WEBVTT\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n\n0\n")
    assert "00:00:00.000 --> 00:00:03.200" in vtt
    assert check_vtt(vtt) == []


def test_side_loaded_file_has_no_timestamp_map() -> None:
    vtt = segments_to_vtt([seg(0, 0, 2, "হ্যালো")])
    assert "X-TIMESTAMP-MAP" not in vtt


def test_long_segment_is_split_by_lines_and_duration() -> None:
    cues = segments_to_cues([seg(0, 10.0, 30.0, LONG_BN)])
    assert len(cues) >= 3
    assert all(c.duration_s <= DEFAULT_RULES.max_cue_s + 1e-9 for c in cues)
    assert all(len(line) <= 42 for c in cues for line in c.lines)
    assert all(len(c.lines) <= 2 for c in cues)
    assert " ".join(c.text for c in cues) == LONG_BN  # no words lost or changed
    assert cues[0].start_s == 10.0 and cues[-1].end_s == 30.0
    assert check_vtt(write_vtt(cues)) == []


def test_split_uses_word_timestamps_when_they_line_up() -> None:
    words = "এক দুই তিন চার পাঁচ ছয়".split()
    times = [0.0, 1.0, 2.0, 6.0, 7.0, 8.0]
    segment = seg(
        0,
        0.0,
        9.0,
        " ".join(words),
        words=[{"w": w, "start_s": t, "end_s": t + 0.8} for w, t in zip(words, times, strict=True)],
    )
    rules = VttRules(max_line_chars=8, max_lines=1, max_cue_s=7.0)
    cues = segments_to_cues([segment], rules)
    # every cue starts exactly at a word start
    assert all(c.start_s in times for c in cues)
    assert cues[0].start_s == 0.0 and cues[-1].end_s == 9.0


def test_short_cue_is_extended_into_free_time() -> None:
    cues = segments_to_cues([seg(0, 1.0, 1.3, "হ্যাঁ"), seg(1, 5.0, 7.0, "ঠিক আছে")])
    assert cues[0].start_s == 1.0 and cues[0].end_s == 2.0


def test_short_cue_with_no_room_is_merged() -> None:
    segments = [seg(0, 0.0, 1.0, "এক"), seg(1, 1.0, 1.3, "হ্যাঁ"), seg(2, 1.3, 3.0, "ঠিক আছে")]
    cues = segments_to_cues(segments)
    assert len(cues) == 2
    assert cues[1].text == "হ্যাঁ ঠিক আছে"
    assert (cues[1].start_s, cues[1].end_s) == (1.0, 3.0)


def test_short_cue_borrows_time_from_a_long_neighbour() -> None:
    long_text = "এক দুই তিন চার পাঁচ ছয় সাত আট নয় দশ এগারো বারো তেরো চোদ্দ পনেরো ষোলো"
    segments = [seg(0, 0.0, 6.0, long_text), seg(1, 6.0, 6.4, "হ্যাঁ"), seg(2, 6.4, 12.0, long_text)]
    cues = segments_to_cues(segments)
    assert all(c.duration_s >= 1.0 - 1e-9 for c in cues)
    assert check_vtt(write_vtt(cues)) == []


def test_overlapping_segments_are_clipped() -> None:
    cues = segments_to_cues([seg(0, 0.0, 3.0, "এক"), seg(1, 2.0, 5.0, "দুই")])
    assert cues[1].start_s >= cues[0].end_s


def test_duration_caps_last_cue() -> None:
    cues = segments_to_cues([seg(0, 0.0, 9.0, "এক দুই")], duration_s=4.0)
    assert cues[-1].end_s <= 4.0


def test_markup_is_escaped() -> None:
    vtt = segments_to_vtt([seg(0, 0, 2, "if a < b && c > d")])
    assert "a &lt; b &amp;&amp; c &gt; d" in vtt
    assert check_vtt(vtt) == []


def test_newlines_in_text_are_flattened() -> None:
    cues = segments_to_cues([seg(0, 0, 2, "এক\nদুই\n\nতিন")])
    assert cues[0].text == "এক দুই তিন"


def test_empty_and_invalid_segments_are_skipped() -> None:
    assert segments_to_cues([seg(0, 0, 2, "   "), seg(1, 3, 3, "x")]) == []


def test_wrap_balances_two_lines() -> None:
    lines = wrap_text("আজকের ক্লাসে আমরা loop নিয়ে কথা বলব। ঠিক আছে")
    assert lines is not None and len(lines) == 2
    assert abs(len(lines[0]) - len(lines[1])) <= 10


def test_wrap_returns_none_when_text_does_not_fit() -> None:
    assert wrap_text(LONG_BN) is None


def test_hard_break_never_splits_before_a_vowel_sign_or_after_virama() -> None:
    word = "ক্ষ" * 20 + "কো" * 10  # 80 code points, many conjuncts
    pieces = hard_break(word, 42)
    assert "".join(pieces) == word
    for left, right in zip(pieces, pieces[1:], strict=False):
        assert left[-1] != "্"
        assert not ("া" <= right[0] <= "ৌ")


def test_very_long_word_still_produces_valid_cues() -> None:
    url = "https://example.com/" + "a" * 100
    vtt = segments_to_vtt([seg(0, 0.0, 6.0, f"দেখো {url}")])
    assert check_vtt(vtt) == []


def test_subtitle_segments_idx_matches_cue_ids() -> None:
    src = [seg(0, 0.0, 20.0, LONG_BN, lang="mixed", confidence=0.9)]
    out = subtitle_segments(src)
    assert [s["idx"] for s in out] == list(range(len(out)))
    assert all(s["lang"] == "mixed" and s["confidence"] == 0.9 for s in out)


def test_format_timestamp() -> None:
    assert format_timestamp(0) == "00:00:00.000"
    assert format_timestamp(3661.2345) == "01:01:01.234"
    with pytest.raises(ValueError):
        format_timestamp(-1)


def test_checker_finds_problems() -> None:
    bad = write_vtt(
        [
            Cue(0.0, 0.5, ("x" * 50,)),
            Cue(0.2, 9.0, ("a", "b", "c")),
        ]
    )
    problems = check_vtt(bad)
    assert any("lasts" in p for p in problems)
    assert any("chars" in p for p in problems)
    assert any("overlaps" in p for p in problems)
    assert any("3 lines" in p for p in problems)


@pytest.mark.parametrize("seed", range(25))
def test_random_transcripts_always_follow_the_rules(seed: int) -> None:
    rng = random.Random(seed)
    vocab = ["আমরা", "loop", "শিখব", "কীভাবে", "প্রোগ্রামিং", "ভালো", "x", "ফাংশন", "২০২৪", "ক্লাস"]
    t = 0.0
    segments = []
    for i in range(rng.randint(1, 30)):
        t += rng.uniform(0.0, 2.0)
        dur = rng.uniform(1.0, 20.0)
        n_words = max(1, int(dur * rng.uniform(1.0, 3.0)))
        text = " ".join(rng.choice(vocab) for _ in range(n_words))
        segments.append(seg(i, round(t, 3), round(t + dur, 3), text))
        t += dur
    vtt = segments_to_vtt(segments, mpegts=900000, duration_s=t + 5)
    assert check_vtt(vtt) == [], vtt
