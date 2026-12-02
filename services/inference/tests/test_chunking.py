"""Long-audio chunking: window planning, merging, and the service path with a scripted model."""

from __future__ import annotations

from collections.abc import Callable
from pathlib import Path

import pytest
from conftest import make_client

from app.asr.base import DecodeOptions, RawSegment
from app.asr.fake import ScriptedAsr
from app.asr.registry import AsrRegistry
from app.asr.service import ChunkPolicy, transcribe_file
from app.audio import AudioClip, AudioFile
from app.chunking import Window, merge_windows, plan_windows
from app.config import Settings


@pytest.mark.parametrize(
    ("duration", "expected"),
    [
        (0.0, []),
        (20.0, [(0, 20)]),
        (30.0, [(0, 30)]),
        (55.0, [(0, 30), (25, 55)]),
        (56.0, [(0, 30), (25, 55), (50, 56)]),
        (70.0, [(0, 30), (25, 55), (50, 70)]),
    ],
)
def test_plan_windows(duration: float, expected: list[tuple[float, float]]) -> None:
    windows = plan_windows(duration, chunk_s=30, overlap_s=5)
    assert [(w.start_s, w.end_s) for w in windows] == expected


def test_plan_windows_cover_everything_with_overlap() -> None:
    windows = plan_windows(3600.0, chunk_s=30, overlap_s=5)
    assert windows[0].start_s == 0 and windows[-1].end_s == 3600.0
    for a, b in zip(windows, windows[1:], strict=False):
        assert b.start_s == pytest.approx(a.end_s - 5)
    assert all(w.duration_s <= 30 for w in windows)


@pytest.mark.parametrize(("chunk", "overlap"), [(0, 0), (10, 10), (10, -1)])
def test_plan_windows_rejects_bad_settings(chunk: float, overlap: float) -> None:
    with pytest.raises(ValueError):
        plan_windows(100, chunk, overlap)


def test_merge_keeps_each_overlap_segment_once() -> None:
    windows = [Window(0, 30), Window(25, 55)]
    first = [RawSegment(0, 10, "এক"), RawSegment(10, 20, "দুই"), RawSegment(20, 29, "তিন")]
    # The second window hears "তিন" again (with slightly different times) and goes on.
    second = [RawSegment(21, 29.5, "তিন"), RawSegment(29.5, 40, "চার"), RawSegment(40, 55, "পাঁচ")]
    merged = merge_windows(windows, [first, second])
    assert [s.text for s in merged] == ["এক", "দুই", "তিন", "চার", "পাঁচ"]
    for a, b in zip(merged, merged[1:], strict=False):
        assert b.start_s >= a.end_s


def test_merge_drops_repeat_text_that_straddles_the_cut() -> None:
    windows = [Window(0, 30), Window(25, 55)]
    first = [RawSegment(24, 27.4, "আবার বলছি")]  # midpoint 25.7 < cut 27.5: kept
    second = [RawSegment(26, 29.5, "আবার বলছি।")]  # midpoint 27.75: kept, but same words
    merged = merge_windows(windows, [first, second])
    assert [s.text for s in merged] == ["আবার বলছি"]


def test_merge_needs_one_result_per_window() -> None:
    with pytest.raises(ValueError):
        merge_windows([Window(0, 30)], [])


def _window_script(windows: list[Window]) -> Callable[[AudioClip, int], list[RawSegment]]:
    """A model that says 'বাক্য <t>' every 5 s of absolute time, like a real model would."""

    def script(clip: AudioClip, call: int) -> list[RawSegment]:
        w = windows[call]
        out = []
        t = 5 * int(w.start_s // 5)
        while t < w.end_s:
            if t >= w.start_s and t + 5 <= w.end_s + 1e-9:
                out.append(RawSegment(t - w.start_s, t + 5 - w.start_s, f"বাক্য {t}"))
            t += 5
        assert abs(clip.duration_s - w.duration_s) < 0.01  # got the right slice
        return out

    return script


def test_short_input_model_gets_chunked(make_wav: Callable[..., Path]) -> None:
    windows = plan_windows(70.0, 30.0, 5.0)
    backend = ScriptedAsr("short", _window_script(windows), max_input_s=30.0)
    result = transcribe_file(
        backend, AudioFile(make_wav(70.0)), DecodeOptions(), ChunkPolicy(30.0, 5.0)
    )
    assert backend.calls == pytest.approx([30.0, 30.0, 20.0], abs=0.01)
    starts = [s["start_s"] for s in result.segments]
    assert starts == [float(t) for t in range(0, 70, 5)]  # every sentence exactly once
    assert [s["idx"] for s in result.segments] == list(range(14))


def test_long_input_model_is_not_chunked_unless_asked(make_wav: Callable[..., Path]) -> None:
    backend = ScriptedAsr("long", lambda clip, call: [RawSegment(0, 1, "এক")])
    audio = AudioFile(make_wav(70.0))
    transcribe_file(backend, audio, DecodeOptions(), ChunkPolicy(30.0, 5.0))
    assert len(backend.calls) == 1
    transcribe_file(backend, audio, DecodeOptions(), ChunkPolicy(30.0, 5.0, force_chunk_s=40.0))
    assert len(backend.calls) == 3  # one more call with 2 windows: [0, 40) and [35, 70)


def test_request_chunk_size_is_capped_by_model_limit() -> None:
    backend = ScriptedAsr("short", lambda c, n: [], max_input_s=20.0)
    assert ChunkPolicy(force_chunk_s=60.0).window_size(backend, 100.0) == 20.0
    assert ChunkPolicy().window_size(backend, 15.0) is None


def test_chunking_through_the_api(settings: Settings, make_wav: Callable[..., Path]) -> None:
    windows = plan_windows(70.0, 30.0, 5.0)
    registry = AsrRegistry()
    registry.add(ScriptedAsr("short", _window_script(windows), max_input_s=30.0))
    client = make_client(settings, registry)
    with make_wav(70.0).open("rb") as fh:
        response = client.post("/asr", files={"file": ("a.wav", fh)}, data={"model": "short"})
    assert response.status_code == 200, response.text
    assert len(response.json()["segments"]) == 14
