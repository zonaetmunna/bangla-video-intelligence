"""Turning raw backend output into contract segments."""

from __future__ import annotations

from conftest import segment_validator

from app.asr.base import RawSegment, Word
from app.asr.service import to_contract_segments


def test_cleans_sorts_and_reindexes() -> None:
    raw = [
        RawSegment(5.0, 8.0, "  দ্বিতীয়   লাইন ", confidence=0.5),
        RawSegment(0.0, 5.5, "প্রথম লাইন।", confidence=1.4),  # overlaps the next one
        RawSegment(8.0, 9.0, "   "),  # empty: dropped
        RawSegment(9.0, 9.0, "zero length"),  # dropped
    ]
    out = to_contract_segments(raw, language="bn")
    assert [s["idx"] for s in out] == [0, 1]
    assert out[0]["text"] == "প্রথম লাইন।" and out[0]["confidence"] == 1.0
    assert out[1]["start_s"] == 5.5 and out[1]["text"] == "দ্বিতীয় লাইন"
    validator = segment_validator()
    for s in out:
        validator.validate(s)


def test_lang_is_guessed_per_line() -> None:
    raw = [
        RawSegment(0, 1, "আজ আমরা loop শিখব"),
        RawSegment(1, 2, "for loop"),
        RawSegment(2, 3, "১২৩"),
    ]
    assert [s["lang"] for s in to_contract_segments(raw, language="bn")] == ["mixed", "en", "bn"]


def test_offset_rounding_and_duration_cap() -> None:
    raw = [RawSegment(0.12345, 4.98765, "এক"), RawSegment(5.0, 12.0, "দুই")]
    out = to_contract_segments(raw, language="bn", offset_s=100.0, duration_s=10.0)
    assert (out[0]["start_s"], out[0]["end_s"]) == (100.123, 104.988)
    assert out[1]["end_s"] == 110.0


def test_words_only_when_asked() -> None:
    raw = [RawSegment(0, 2, "এক দুই", words=(Word("এক", 0, 1, 0.9), Word("দুই", 1, 2, 1.2)))]
    assert "words" not in to_contract_segments(raw, language="bn")[0]
    seg = to_contract_segments(raw, language="bn", offset_s=10, include_words=True)[0]
    assert seg["words"] == [
        {"w": "এক", "start_s": 10.0, "end_s": 11.0, "p": 0.9},
        {"w": "দুই", "start_s": 11.0, "end_s": 12.0, "p": 1.0},
    ]
    segment_validator().validate(seg)


def test_null_confidence_is_kept() -> None:
    out = to_contract_segments([RawSegment(0, 1, "এক", confidence=None)], language="bn")
    assert out[0]["confidence"] is None
