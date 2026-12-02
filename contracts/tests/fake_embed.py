"""Reference implementation of the `fake-hash-64` embedder (docs/CONTRACTS.md section 6)."""

from __future__ import annotations

import hashlib
import math


def fake_hash_64(text: str) -> list[float]:
    raw = b"".join(hashlib.sha256(f"{k}:{text}".encode()).digest() for k in (0, 1))
    values = [(b - 127.5) / 127.5 for b in raw]
    norm = math.sqrt(sum(v * v for v in values))
    return [v / norm for v in values]
