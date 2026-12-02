import random

import pytest

from bvi_evals.align import Counts, Op, align, align_dp, count, edit_counts, error_rate


def test_classic_example() -> None:
    c = edit_counts("a b c d".split(), "a x c".split())
    assert (c.hits, c.subs, c.dels, c.ins) == (2, 1, 1, 0)
    assert error_rate(c) == 0.5


def test_insertions_can_push_wer_above_one() -> None:
    c = edit_counts(["a"], ["x", "y", "z"])
    assert c.errors == 3 and c.ref_len == 1
    assert error_rate(c) == 3.0


def test_empty_sequences() -> None:
    assert edit_counts([], []) == Counts()
    assert error_rate(edit_counts([], [])) is None
    assert edit_counts([], ["a"]).ins == 1
    assert edit_counts(["a", "b"], []).dels == 2


def test_steps_cover_both_sequences() -> None:
    ref, hyp = list("kitten"), list("sitting")
    steps = align(ref, hyp)
    assert [s.ref_idx for s in steps if s.ref_idx is not None] == list(range(len(ref)))
    assert [s.hyp_idx for s in steps if s.hyp_idx is not None] == list(range(len(hyp)))
    assert count(steps).errors == 3  # the classic Levenshtein distance
    assert {s.op for s in steps} <= set(Op)


def test_fast_and_fallback_agree_on_distance() -> None:
    rng = random.Random(7)
    vocab = ["আমি", "তুমি", "loop", "ভাত", "কোড", "x"]
    for _ in range(200):
        ref = [rng.choice(vocab) for _ in range(rng.randint(0, 12))]
        hyp = [rng.choice(vocab) for _ in range(rng.randint(0, 12))]
        fast, slow = count(align(ref, hyp)), count(align_dp(ref, hyp))
        assert fast.errors == slow.errors
        assert fast.ref_len == slow.ref_len == len(ref)


def test_fallback_refuses_huge_inputs() -> None:
    with pytest.raises(ValueError, match="too long"):
        align_dp(["a"] * 3000, ["b"] * 3000)
