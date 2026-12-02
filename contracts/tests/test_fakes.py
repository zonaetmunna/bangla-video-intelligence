"""Golden vectors for the fake embedder, so Python and Go implementations agree."""

from __future__ import annotations

import math

from conftest import CONTRACTS, load_json
from fake_embed import fake_hash_64


def test_fake_embed_golden_vectors() -> None:
    golden = load_json(CONTRACTS / "fakes" / "fake-hash-64.json")
    assert golden["dim"] == 64
    for case in golden["cases"]:
        got = fake_hash_64(case["text"])
        assert len(got) == 64
        assert math.isclose(sum(v * v for v in got), 1.0, rel_tol=1e-9)
        for a, b in zip(got[:8], case["first8"], strict=True):
            assert math.isclose(a, b, abs_tol=1e-6)
