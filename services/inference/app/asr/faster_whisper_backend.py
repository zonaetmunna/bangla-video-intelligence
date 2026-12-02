"""faster-whisper (CTranslate2) backend. CPU int8 by default.

The model loads on first use and is cached under ``MODELS_DIR``. Tests never load it.

Model ids:

- faster-whisper size names (``tiny``, ``small``, ``large-v3-turbo``, ...) are passed through.
- ``openai/whisper-*`` ids are mapped to the matching faster-whisper size name.
- Other Hugging Face ids (for example ``mozilla-ai/whisper-large-v3-turbo-bn``) are not in
  CTranslate2 format. Convert them once with ``ct2-transformers-converter`` into
  ``MODELS_DIR/ct2/<id with "/" replaced by "__">``. That folder is used when it exists.
"""

from __future__ import annotations

import math
import threading
from pathlib import Path
from typing import Any

from app.asr.base import DecodeOptions, RawSegment, Word
from app.audio import AudioClip
from app.config import Settings
from app.errors import ModelUnavailable

OPENAI_ALIASES = {
    "openai/whisper-tiny": "tiny",
    "openai/whisper-base": "base",
    "openai/whisper-small": "small",
    "openai/whisper-medium": "medium",
    "openai/whisper-large-v3": "large-v3",
    "openai/whisper-large-v3-turbo": "large-v3-turbo",
}


def confidence_from_logprob(avg_logprob: float | None) -> float | None:
    """``exp(avg_logprob)`` clamped to [0, 1] (docs/CONTRACTS.md section 4.1)."""
    if avg_logprob is None or math.isnan(avg_logprob):
        return None
    return min(1.0, max(0.0, math.exp(avg_logprob)))


def converted_dir(models_dir: Path, model_id: str) -> Path:
    """Where a converted CTranslate2 copy of ``model_id`` is expected."""
    return models_dir / "ct2" / model_id.replace("/", "__")


def resolve_model(models_dir: Path, model_id: str) -> str:
    """The name or path to pass to ``WhisperModel``."""
    local = converted_dir(models_dir, model_id)
    if local.is_dir():
        return str(local)
    return OPENAI_ALIASES.get(model_id, model_id)


class FasterWhisperAsr:
    max_input_s: float | None = None  # faster-whisper handles long audio itself

    def __init__(self, model_id: str, settings: Settings) -> None:
        self.model_id = model_id
        self._settings = settings
        self._model: Any = None
        self._lock = threading.Lock()

    @property
    def model_revision(self) -> str | None:
        return None  # TODO: read the HF commit from the snapshot folder once models are pinned

    def _load(self) -> Any:
        with self._lock:
            if self._model is not None:
                return self._model
            try:
                from faster_whisper import WhisperModel
            except ImportError as exc:
                raise ModelUnavailable("faster-whisper is not installed") from exc
            s = self._settings
            name = resolve_model(s.models_dir, self.model_id)
            try:
                self._model = WhisperModel(
                    name,
                    device=s.device,
                    compute_type=s.compute_type,
                    cpu_threads=s.cpu_threads,
                    download_root=str(s.models_dir),
                    local_files_only=not s.allow_download,
                )
            except Exception as exc:
                hint = (
                    f" Convert it with ct2-transformers-converter into "
                    f"{converted_dir(s.models_dir, self.model_id)}."
                    if "/" in self.model_id and self.model_id not in OPENAI_ALIASES
                    else ""
                )
                raise ModelUnavailable(f"cannot load {self.model_id!r}: {exc}.{hint}") from exc
            return self._model

    def transcribe(self, clip: AudioClip, options: DecodeOptions) -> list[RawSegment]:
        model = self._load()
        segments, _info = model.transcribe(
            clip.samples(),
            language=options.language,
            task="transcribe",
            beam_size=options.beam_size,
            temperature=options.temperature,
            word_timestamps=options.word_timestamps,
            vad_filter=options.vad_filter,
            condition_on_previous_text=False,  # fewer hallucination loops on long audio
        )
        out: list[RawSegment] = []
        for seg in segments:  # a generator: decoding happens here
            words = tuple(
                Word(w.word.strip(), float(w.start), float(w.end), float(w.probability))
                for w in (seg.words or [])
                if w.word.strip()
            )
            out.append(
                RawSegment(
                    start_s=float(seg.start),
                    end_s=float(seg.end),
                    text=seg.text,
                    confidence=confidence_from_logprob(seg.avg_logprob),
                    avg_logprob=float(seg.avg_logprob),
                    words=words,
                )
            )
        return out
