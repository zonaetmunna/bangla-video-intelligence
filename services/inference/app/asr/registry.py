"""Maps model ids to ASR backends. Backends are created on first use."""

from __future__ import annotations

from collections.abc import Callable

from app.asr.base import AsrBackend
from app.asr.fake import FakeAsr
from app.asr.faster_whisper_backend import FasterWhisperAsr
from app.asr.indic_conformer import IndicConformerAsr
from app.config import Settings
from app.errors import InvalidInput

Factory = Callable[[], AsrBackend]


class AsrRegistry:
    def __init__(self) -> None:
        self._factories: dict[str, Factory] = {}
        self._backends: dict[str, AsrBackend] = {}

    def register(self, model_id: str, factory: Factory) -> None:
        self._factories[model_id] = factory
        self._backends.pop(model_id, None)

    def add(self, backend: AsrBackend) -> None:
        """Register an already-built backend (handy in tests)."""
        self.register(backend.model_id, lambda: backend)

    def model_ids(self) -> list[str]:
        return list(self._factories)

    def get(self, model_id: str) -> AsrBackend:
        if model_id not in self._factories:
            known = ", ".join(self._factories)
            raise InvalidInput(f"unknown ASR model {model_id!r}; this service accepts: {known}")
        if model_id not in self._backends:
            self._backends[model_id] = self._factories[model_id]()
        return self._backends[model_id]


def default_asr_registry(settings: Settings) -> AsrRegistry:
    registry = AsrRegistry()
    registry.add(FakeAsr())
    for model_id in settings.whisper_models:
        registry.register(model_id, lambda m=model_id: FasterWhisperAsr(m, settings))
    for model_id in settings.indic_models:
        registry.register(model_id, lambda m=model_id: IndicConformerAsr(m))
    return registry
