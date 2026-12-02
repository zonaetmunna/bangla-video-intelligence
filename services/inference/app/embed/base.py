"""The embedder interface. Add a new model by implementing :class:`Embedder`."""

from __future__ import annotations

from collections.abc import Sequence
from typing import Literal, Protocol, runtime_checkable

Kind = Literal["query", "passage"]


@runtime_checkable
class Embedder(Protocol):
    model_id: str

    def embed(self, texts: Sequence[str], kind: Kind, normalize: bool) -> list[list[float]]:
        """One vector per text, same order. Raise ModelUnavailable if the model cannot load."""
        ...
