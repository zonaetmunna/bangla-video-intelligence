"""Maps model ids to embedders. Embedders are created on first use."""

from __future__ import annotations

from collections.abc import Callable

from app.config import Settings
from app.embed.base import Embedder
from app.embed.fake_hash import FakeHashEmbedder
from app.embed.sentence_transformers_backend import SentenceTransformerEmbedder
from app.errors import InvalidInput

Factory = Callable[[], Embedder]


class EmbedRegistry:
    def __init__(self) -> None:
        self._factories: dict[str, Factory] = {}
        self._embedders: dict[str, Embedder] = {}

    def register(self, model_id: str, factory: Factory) -> None:
        self._factories[model_id] = factory
        self._embedders.pop(model_id, None)

    def add(self, embedder: Embedder) -> None:
        self.register(embedder.model_id, lambda: embedder)

    def model_ids(self) -> list[str]:
        return list(self._factories)

    def get(self, model_id: str) -> Embedder:
        if model_id not in self._factories:
            known = ", ".join(self._factories)
            raise InvalidInput(
                f"unknown embedding model {model_id!r}; this service accepts: {known}"
            )
        if model_id not in self._embedders:
            self._embedders[model_id] = self._factories[model_id]()
        return self._embedders[model_id]


def default_embed_registry(settings: Settings) -> EmbedRegistry:
    registry = EmbedRegistry()
    registry.add(FakeHashEmbedder())
    for model_id in settings.st_embed_models:
        registry.register(model_id, lambda m=model_id: SentenceTransformerEmbedder(m, settings))
    return registry
