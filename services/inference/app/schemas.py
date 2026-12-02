"""Request and response models (contracts/openapi/inference.yaml)."""

from __future__ import annotations

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

from app.asr.base import DecodeOptions


class Health(BaseModel):
    status: Literal["ok", "degraded"]
    version: str
    device: Literal["cpu", "cuda"]
    ffmpeg: bool
    asr_models: list[str]
    embed_models: list[str]


class AsrOptions(BaseModel):
    """Options shared by the JSON (URL) and multipart (upload) forms of POST /asr."""

    model_config = ConfigDict(extra="ignore", protected_namespaces=())

    model: str = "fake"
    language: Literal["bn", "en"] = "bn"
    beam_size: int = Field(5, ge=1, le=10)
    temperature: float = Field(0.0, ge=0.0)
    word_timestamps: bool = False
    offset_s: float = Field(0.0, ge=0.0)
    # Optional fields (contracts/openapi/inference.yaml AsrOptions):
    vad_filter: bool = Field(False, description="Run faster-whisper's built-in Silero VAD.")
    chunk_s: float | None = Field(
        None,
        gt=5.0,
        le=600.0,
        description="Force long-audio chunking with this window size (seconds).",
    )

    def decode_options(self) -> DecodeOptions:
        return DecodeOptions(
            language=self.language,
            beam_size=self.beam_size,
            temperature=self.temperature,
            word_timestamps=self.word_timestamps,
            vad_filter=self.vad_filter,
        )


class AsrUrlRequest(AsrOptions):
    audio_url: str = Field(min_length=1)


class EmbedRequest(BaseModel):
    model_config = ConfigDict(extra="ignore", protected_namespaces=())

    texts: list[str] = Field(min_length=1, max_length=128)
    model: str = "fake-hash-64"
    kind: Literal["query", "passage"] = "passage"
    normalize: bool = True


class EmbedResponse(BaseModel):
    model_config = ConfigDict(protected_namespaces=())

    model: str
    dim: int = Field(ge=1)
    vectors: list[list[float]]
