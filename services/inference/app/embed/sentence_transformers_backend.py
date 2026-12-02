"""Optional real embeddings with sentence-transformers (BGE-M3, multilingual-e5).

Not installed by default: see requirements-optional.txt (CPU-only PyTorch). If the package is
missing, calls fail with 503 ``model_unavailable`` and the fake embedder still works.
"""

from __future__ import annotations

import threading
from collections.abc import Sequence
from typing import Any

from app.config import Settings
from app.embed.base import Kind
from app.errors import ModelUnavailable


def e5_prefix(model_id: str, kind: Kind) -> str:
    """e5 models expect ``query: `` or ``passage: `` before the text. Others need nothing."""
    return f"{kind}: " if "e5" in model_id.lower() else ""


class SentenceTransformerEmbedder:
    def __init__(self, model_id: str, settings: Settings) -> None:
        self.model_id = model_id
        self._settings = settings
        self._model: Any = None
        self._lock = threading.Lock()

    def _load(self) -> Any:
        with self._lock:
            if self._model is not None:
                return self._model
            try:
                from sentence_transformers import SentenceTransformer
            except ImportError as exc:
                raise ModelUnavailable(
                    "sentence-transformers is not installed (see requirements-optional.txt)"
                ) from exc
            try:
                self._model = SentenceTransformer(
                    self.model_id,
                    device=self._settings.device,
                    cache_folder=str(self._settings.models_dir),
                    local_files_only=not self._settings.allow_download,
                )
            except Exception as exc:
                raise ModelUnavailable(f"cannot load {self.model_id!r}: {exc}") from exc
            return self._model

    def embed(self, texts: Sequence[str], kind: Kind, normalize: bool) -> list[list[float]]:
        model = self._load()
        prefix = e5_prefix(self.model_id, kind)
        vectors = model.encode(
            [prefix + t for t in texts],
            normalize_embeddings=normalize,
            convert_to_numpy=True,
            batch_size=16,
        )
        return [[float(x) for x in row] for row in vectors]
