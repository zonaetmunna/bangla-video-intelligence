"""Long-audio chunking with overlap, and merging the chunk results back together.

Some models only take short inputs (IndicConformer: about 30 s). We cut the audio into
overlapping windows, transcribe each window, shift times back to the full-audio clock, and
merge:

- Two neighbouring windows share an overlap ``[next.start, prev.end)``. The cut point is the
  middle of the overlap. A segment belongs to the window that holds its midpoint, so a sentence
  that appears in both windows is kept once.
- After that, overlaps between kept segments are clipped, and an exact repeat of the previous
  segment's text that overlaps it in time is dropped.
"""

from __future__ import annotations

import math
from collections.abc import Sequence
from dataclasses import dataclass

from app.asr.base import RawSegment
from bvi_text import normalize_strict


@dataclass(frozen=True)
class Window:
    start_s: float
    end_s: float

    @property
    def duration_s(self) -> float:
        return self.end_s - self.start_s


def plan_windows(duration_s: float, chunk_s: float, overlap_s: float) -> list[Window]:
    """Cut ``[0, duration_s)`` into windows of ``chunk_s`` that overlap by ``overlap_s``.

    Window ``k`` starts at ``k * (chunk_s - overlap_s)``. The last window ends exactly at
    ``duration_s`` and may be shorter than ``chunk_s``.
    """
    if chunk_s <= 0:
        raise ValueError("chunk_s must be > 0")
    if not 0 <= overlap_s < chunk_s:
        raise ValueError("overlap_s must be >= 0 and < chunk_s")
    if duration_s <= 0:
        return []
    if duration_s <= chunk_s:
        return [Window(0.0, duration_s)]
    step = chunk_s - overlap_s
    count = math.ceil((duration_s - overlap_s) / step)
    windows = []
    for k in range(count):
        start = k * step
        windows.append(Window(start, min(start + chunk_s, duration_s)))
    return windows


def merge_windows(
    windows: Sequence[Window], results: Sequence[Sequence[RawSegment]]
) -> list[RawSegment]:
    """Merge per-window segments (already shifted to full-audio time) into one sorted list."""
    if len(windows) != len(results):
        raise ValueError("need one result list per window")
    cuts = [(windows[k].end_s + windows[k + 1].start_s) / 2 for k in range(len(windows) - 1)]
    kept: list[RawSegment] = []
    for k, segments in enumerate(results):
        lo = cuts[k - 1] if k > 0 else -math.inf
        hi = cuts[k] if k < len(cuts) else math.inf
        for seg in segments:
            mid = (seg.start_s + seg.end_s) / 2
            if lo <= mid < hi:
                kept.append(seg)
    kept.sort(key=lambda s: (s.start_s, s.end_s))
    return _dedupe_and_clip(kept)


def _dedupe_and_clip(segments: list[RawSegment]) -> list[RawSegment]:
    out: list[RawSegment] = []
    for seg in segments:
        if out:
            prev = out[-1]
            overlaps = seg.start_s < prev.end_s
            if overlaps and normalize_strict(seg.text) == normalize_strict(prev.text):
                continue  # same words recognised twice across a boundary
            if overlaps:
                seg = RawSegment(
                    start_s=prev.end_s,
                    end_s=seg.end_s,
                    text=seg.text,
                    confidence=seg.confidence,
                    avg_logprob=seg.avg_logprob,
                    words=tuple(w for w in seg.words if w.start_s >= prev.end_s),
                )
                if seg.end_s <= seg.start_s:
                    continue
        out.append(seg)
    return out
