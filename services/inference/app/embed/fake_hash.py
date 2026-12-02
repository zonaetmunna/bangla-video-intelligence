"""``fake-hash-64``: a deterministic 64-dim embedder (docs/CONTRACTS.md section 6).

SHA-256 of ``"0:" + text`` and ``"1:" + text`` (UTF-8), joined to 64 bytes. Value
``i = (byte_i - 127.5) / 127.5``, then L2-normalised. Go computes the same vectors.
It has no meaning (not semantic); it exists so tests never download a model.
The ``kind`` argument is ignored (no query/passage prefix), so Go and Python agree.
"""

from __future__ import annotations

import hashlib
import math
from collections.abc import Sequence

from app.embed.base import Kind

FAKE_EMBED_MODEL = "fake-hash-64"
FAKE_DIM = 64


def fake_hash_vector(text: str, normalize: bool = True) -> list[float]:
    raw = b"".join(hashlib.sha256(f"{k}:{text}".encode()).digest() for k in (0, 1))
    values = [(b - 127.5) / 127.5 for b in raw]
    if not normalize:
        return values
    norm = math.sqrt(sum(v * v for v in values))
    return [v / norm for v in values] if norm else values


class FakeHashEmbedder:
    model_id = FAKE_EMBED_MODEL
    dim = FAKE_DIM

    def embed(self, texts: Sequence[str], kind: Kind, normalize: bool) -> list[list[float]]:
        return [fake_hash_vector(t, normalize) for t in texts]
