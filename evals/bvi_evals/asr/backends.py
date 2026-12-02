"""ASR backends. Each one turns an :class:`Utterance` into text.

- ``fake``: the contract fake model (docs/CONTRACTS.md section 6). No download.
- ``scripted``: fixed answers by utterance id. For tests.
- ``http``: the inference service, ``POST /asr`` (contracts/openapi/inference.yaml).
  This is the same code path the product uses, so numbers describe the product.
- ``faster-whisper``: runs a Whisper model in-process. Used on Kaggle, where
  starting the inference service is extra work. Same decoding settings.
"""

from __future__ import annotations

import time
from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Any, Protocol

import httpx

from bvi_evals.asr.audio import wav_bytes
from bvi_evals.asr.data import Utterance

FAKE_SEGMENT_S = 5.0


class BackendError(RuntimeError):
    """The backend could not transcribe an utterance."""


@dataclass(slots=True)
class AsrOutput:
    text: str
    segments: list[dict[str, Any]] = field(default_factory=list)
    duration_s: float | None = None
    processing_s: float | None = None
    model_revision: str | None = None


class AsrBackend(Protocol):
    @property
    def model_id(self) -> str: ...

    def transcribe(self, utt: Utterance) -> AsrOutput: ...


def fake_segments(duration_s: float) -> list[dict[str, Any]]:
    """Segments of the contract fake model for audio of length ``duration_s``."""
    segs: list[dict[str, Any]] = []
    n = 0
    while n * FAKE_SEGMENT_S < duration_s:
        start = n * FAKE_SEGMENT_S
        end = min(start + FAKE_SEGMENT_S, duration_s)
        segs.append(
            {
                "idx": n,
                "start_s": round(start, 3),
                "end_s": round(end, 3),
                "text": f"নমুনা বাক্য {n + 1}",
                "lang": "bn",
                "confidence": 1.0,
            }
        )
        n += 1
    return segs


def _join(segments: list[dict[str, Any]]) -> str:
    return " ".join(str(s.get("text", "")).strip() for s in segments).strip()


class FakeBackend:
    model_id = "fake"

    def transcribe(self, utt: Utterance) -> AsrOutput:
        if utt.duration_s is None:
            raise BackendError(f"{utt.id}: fake ASR needs a known audio duration")
        segs = fake_segments(utt.duration_s)
        return AsrOutput(_join(segs), segs, utt.duration_s, 0.0)


class ScriptedBackend:
    """Returns a fixed hypothesis per utterance id (tests and dry runs)."""

    def __init__(self, answers: Mapping[str, str], model_id: str = "scripted") -> None:
        self._answers = dict(answers)
        self.model_id = model_id

    def transcribe(self, utt: Utterance) -> AsrOutput:
        if utt.id not in self._answers:
            raise BackendError(f"no scripted answer for {utt.id!r}")
        return AsrOutput(self._answers[utt.id], [], utt.duration_s, 0.0)


class HttpBackend:
    """Calls the inference service ``POST /asr`` with a multipart upload."""

    def __init__(
        self,
        base_url: str,
        model: str = "fake",
        *,
        language: str = "bn",
        beam_size: int = 5,
        timeout_s: float = 600.0,
        client: httpx.Client | None = None,
    ) -> None:
        self.model_id = model
        self._language = language
        self._beam_size = beam_size
        self._client = client or httpx.Client(base_url=base_url.rstrip("/"), timeout=timeout_s)

    def _payload(self, utt: Utterance) -> tuple[str, bytes, str]:
        if utt.audio_path is not None:
            return utt.audio_path.name, utt.audio_path.read_bytes(), "application/octet-stream"
        if utt.audio_array is not None and utt.sampling_rate:
            return f"{utt.id}.wav", wav_bytes(utt.audio_array, utt.sampling_rate), "audio/wav"
        raise BackendError(f"{utt.id}: no audio")

    def transcribe(self, utt: Utterance) -> AsrOutput:
        name, body, mime = self._payload(utt)
        form = {
            "model": self.model_id,
            "language": self._language,
            "beam_size": str(self._beam_size),
            "temperature": "0",
        }
        started = time.perf_counter()
        try:
            resp = self._client.post("/asr", data=form, files={"file": (name, body, mime)})
        except httpx.HTTPError as exc:
            raise BackendError(f"{utt.id}: inference service call failed: {exc}") from exc
        elapsed = time.perf_counter() - started
        if resp.status_code != 200:
            raise BackendError(
                f"{utt.id}: inference service returned {resp.status_code}: {resp.text[:300]}"
            )
        data = resp.json()
        segs = list(data.get("segments") or [])
        return AsrOutput(
            text=_join(segs),
            segments=segs,
            duration_s=data.get("duration_s", utt.duration_s),
            processing_s=data.get("processing_s", elapsed),
            model_revision=data.get("model_revision"),
        )


class FasterWhisperBackend:
    """Whisper via faster-whisper, in-process. Model loads on first use."""

    def __init__(
        self,
        model: str,
        *,
        device: str = "auto",
        compute_type: str | None = None,
        language: str = "bn",
        beam_size: int = 5,
        revision: str | None = None,
    ) -> None:
        self.model_id = model
        self._device = device
        self._compute_type = compute_type
        self._language = language
        self._beam_size = beam_size
        self._revision = revision
        self._model: Any = None

    def _load(self) -> Any:
        if self._model is not None:
            return self._model
        try:
            from faster_whisper import WhisperModel  # type: ignore[import-not-found]
        except ImportError as exc:
            raise BackendError("faster-whisper is not installed") from exc
        device = self._device
        if device == "auto":
            try:
                import ctranslate2  # type: ignore[import-not-found]

                device = "cuda" if ctranslate2.get_cuda_device_count() > 0 else "cpu"
            except Exception:  # noqa: BLE001
                device = "cpu"
        compute = self._compute_type or ("float16" if device == "cuda" else "int8")
        kwargs: dict[str, Any] = {"device": device, "compute_type": compute}
        if self._revision and not self._revision.startswith("TODO"):
            kwargs["revision"] = self._revision
        self._model = WhisperModel(self.model_id, **kwargs)
        return self._model

    def transcribe(self, utt: Utterance) -> AsrOutput:
        model = self._load()
        if utt.audio_path is not None:
            audio: Any = str(utt.audio_path)
        elif utt.audio_array is not None:
            if utt.sampling_rate != 16000:
                raise BackendError(f"{utt.id}: in-memory audio must be 16 kHz")
            import numpy as np

            audio = np.asarray(utt.audio_array, dtype=np.float32)
        else:
            raise BackendError(f"{utt.id}: no audio")
        started = time.perf_counter()
        segments_iter, info = model.transcribe(
            audio,
            language=self._language,
            beam_size=self._beam_size,
            temperature=0.0,
            condition_on_previous_text=False,
        )
        segs = [
            {
                "idx": i,
                "start_s": round(float(s.start), 3),
                "end_s": round(float(s.end), 3),
                "text": s.text.strip(),
                "avg_logprob": float(s.avg_logprob),
            }
            for i, s in enumerate(segments_iter)  # the generator does the work
        ]
        elapsed = time.perf_counter() - started
        return AsrOutput(_join(segs), segs, float(info.duration), elapsed, self._revision)


def build_backend(
    kind: str,
    *,
    model: str | None = None,
    url: str | None = None,
    revision: str | None = None,
) -> AsrBackend:
    """Create a backend from CLI or ``models.yaml`` values."""
    if kind == "fake":
        return FakeBackend()
    if kind == "http":
        return HttpBackend(url or "http://localhost:8000", model or "fake")
    if kind == "faster-whisper":
        if not model:
            raise BackendError("faster-whisper backend needs --model")
        return FasterWhisperBackend(model, revision=revision)
    raise BackendError(f"unknown backend {kind!r} (use fake, http or faster-whisper)")
