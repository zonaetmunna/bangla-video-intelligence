"""Levenshtein alignment between a reference and a hypothesis sequence.

We write our own (instead of only calling jiwer) because code-switch scoring
needs to know *which* reference token each error belongs to.
Costs: substitution 1, deletion 1, insertion 1.

For speed and memory (a whole lecture is about 30k words) we use
``rapidfuzz`` (a dependency of jiwer) when it is installed. Without it we fall
back to a plain dynamic-programming table, which is fine for short utterances.
Both give the same minimum number of errors; the split between S, D and I can
differ when several alignments have the same cost.
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from enum import StrEnum


class Op(StrEnum):
    MATCH = "match"
    SUB = "sub"
    DEL = "del"  # a reference token is missing from the hypothesis
    INS = "ins"  # the hypothesis has an extra token


@dataclass(frozen=True, slots=True)
class Step:
    op: Op
    ref_idx: int | None
    hyp_idx: int | None


@dataclass(frozen=True, slots=True)
class Counts:
    hits: int = 0
    subs: int = 0
    dels: int = 0
    ins: int = 0

    @property
    def errors(self) -> int:
        return self.subs + self.dels + self.ins

    @property
    def ref_len(self) -> int:
        return self.hits + self.subs + self.dels

    def __add__(self, other: Counts) -> Counts:
        return Counts(
            self.hits + other.hits,
            self.subs + other.subs,
            self.dels + other.dels,
            self.ins + other.ins,
        )


# Above this many table cells the pure-Python fallback is too slow.
MAX_DP_CELLS = 4_000_000


def align(ref: Sequence[str], hyp: Sequence[str]) -> list[Step]:
    """Return the edit steps that turn ``ref`` into ``hyp`` (minimum cost)."""
    try:
        from rapidfuzz.distance import Levenshtein
    except ImportError:  # pragma: no cover - rapidfuzz comes with jiwer
        return align_dp(ref, hyp)
    return _from_editops(Levenshtein.editops(list(ref), list(hyp)), len(ref), len(hyp))


def _from_editops(ops: object, n: int, m: int) -> list[Step]:
    steps: list[Step] = []
    i = j = 0
    for op in ops:  # type: ignore[attr-defined]
        while i < op.src_pos and j < op.dest_pos:
            steps.append(Step(Op.MATCH, i, j))
            i, j = i + 1, j + 1
        if op.tag == "replace":
            steps.append(Step(Op.SUB, i, j))
            i, j = i + 1, j + 1
        elif op.tag == "delete":
            steps.append(Step(Op.DEL, i, None))
            i += 1
        else:
            steps.append(Step(Op.INS, None, j))
            j += 1
    while i < n and j < m:
        steps.append(Step(Op.MATCH, i, j))
        i, j = i + 1, j + 1
    if i != n or j != m:  # pragma: no cover - defensive
        raise RuntimeError("alignment did not cover both sequences")
    return steps


def align_dp(ref: Sequence[str], hyp: Sequence[str]) -> list[Step]:
    """Pure-Python alignment. Ties prefer match/sub, then delete, then insert."""
    n, m = len(ref), len(hyp)
    if (n + 1) * (m + 1) > MAX_DP_CELLS:
        raise ValueError(
            f"sequences too long for the pure-Python aligner ({n} x {m}); install rapidfuzz"
        )
    # dp[i][j] = distance between ref[:i] and hyp[:j]
    dp = [[0] * (m + 1) for _ in range(n + 1)]
    for i in range(1, n + 1):
        dp[i][0] = i
    for j in range(1, m + 1):
        dp[0][j] = j
    for i in range(1, n + 1):
        row, prev = dp[i], dp[i - 1]
        r = ref[i - 1]
        for j in range(1, m + 1):
            diag = prev[j - 1] + (0 if r == hyp[j - 1] else 1)
            row[j] = min(diag, prev[j] + 1, row[j - 1] + 1)

    steps: list[Step] = []
    i, j = n, m
    while i > 0 or j > 0:
        if i > 0 and j > 0:
            same = ref[i - 1] == hyp[j - 1]
            if dp[i][j] == dp[i - 1][j - 1] + (0 if same else 1):
                steps.append(Step(Op.MATCH if same else Op.SUB, i - 1, j - 1))
                i, j = i - 1, j - 1
                continue
        if i > 0 and dp[i][j] == dp[i - 1][j] + 1:
            steps.append(Step(Op.DEL, i - 1, None))
            i -= 1
            continue
        steps.append(Step(Op.INS, None, j - 1))
        j -= 1
    steps.reverse()
    return steps


def count(steps: Sequence[Step]) -> Counts:
    hits = subs = dels = ins = 0
    for s in steps:
        if s.op is Op.MATCH:
            hits += 1
        elif s.op is Op.SUB:
            subs += 1
        elif s.op is Op.DEL:
            dels += 1
        else:
            ins += 1
    return Counts(hits, subs, dels, ins)


def edit_counts(ref: Sequence[str], hyp: Sequence[str]) -> Counts:
    return count(align(ref, hyp))


def error_rate(c: Counts) -> float | None:
    """errors / reference length. ``None`` when the reference is empty."""
    if c.ref_len == 0:
        return None
    return c.errors / c.ref_len
