"""Time spans and overlap checks.

A span is ``[start_s, end_s)``: start included, end not included
(docs/CONTRACTS.md section 1). Two spans that only touch (one ends exactly
where the other starts) do *not* overlap, unless a tolerance is given.
"""

from __future__ import annotations

from collections.abc import Iterable
from dataclasses import dataclass


@dataclass(frozen=True, slots=True)
class Span:
    start_s: float
    end_s: float

    def __post_init__(self) -> None:
        if self.start_s < 0:
            raise ValueError(f"span start must be >= 0, got {self.start_s}")
        if self.end_s < self.start_s:
            raise ValueError(f"span end {self.end_s} is before start {self.start_s}")


def overlaps(a: Span, b: Span, tolerance_s: float = 0.0) -> bool:
    """True if ``a`` and ``b`` overlap after widening ``b`` by ``tolerance_s`` each side."""
    if tolerance_s < 0:
        raise ValueError("tolerance must be >= 0")
    return a.start_s < b.end_s + tolerance_s and b.start_s - tolerance_s < a.end_s


def overlaps_any(a: Span, golds: Iterable[Span], tolerance_s: float = 0.0) -> bool:
    return any(overlaps(a, g, tolerance_s) for g in golds)


def overlap_seconds(a: Span, b: Span) -> float:
    """Length of the intersection, 0 when they do not overlap."""
    return max(0.0, min(a.end_s, b.end_s) - max(a.start_s, b.start_s))
