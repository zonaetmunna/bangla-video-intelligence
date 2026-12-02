import pytest

from bvi_evals.rag.spans import Span, overlap_seconds, overlaps, overlaps_any


def test_overlap_basic() -> None:
    assert overlaps(Span(0, 10), Span(5, 15))
    assert overlaps(Span(5, 15), Span(0, 10))
    assert overlaps(Span(2, 3), Span(0, 10))  # inside
    assert not overlaps(Span(0, 5), Span(6, 10))


def test_touching_spans_do_not_overlap() -> None:
    # [0, 10) and [10, 20): end is not included
    assert not overlaps(Span(0, 10), Span(10, 20))
    assert not overlaps(Span(10, 20), Span(0, 10))


def test_tolerance_widens_gold_span() -> None:
    gold = Span(40, 50)
    assert not overlaps(Span(55, 58), gold)
    assert overlaps(Span(55, 58), gold, tolerance_s=10)
    assert overlaps(Span(25, 31), gold, tolerance_s=10)
    assert not overlaps(Span(25, 30), gold, tolerance_s=10)  # 30 is not < 30
    assert not overlaps(Span(60, 70), gold, tolerance_s=10)  # 60 is not < 60
    with pytest.raises(ValueError):
        overlaps(Span(0, 1), gold, tolerance_s=-1)


def test_overlaps_any_and_seconds() -> None:
    golds = [Span(0, 5), Span(100, 110)]
    assert overlaps_any(Span(105, 120), golds)
    assert not overlaps_any(Span(50, 60), golds)
    assert overlap_seconds(Span(0, 10), Span(5, 20)) == 5
    assert overlap_seconds(Span(0, 1), Span(2, 3)) == 0


def test_bad_spans() -> None:
    with pytest.raises(ValueError):
        Span(-1, 2)
    with pytest.raises(ValueError):
        Span(5, 2)
