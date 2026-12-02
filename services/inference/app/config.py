"""Service settings, read from environment variables (see .env.example)."""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path

# Whisper models the service accepts by default. Any CTranslate2 model id or local path can be
# added with ASR_MODELS. They are downloaded lazily on first use, never in tests.
DEFAULT_WHISPER_MODELS = (
    "tiny",
    "small",
    "openai/whisper-large-v3-turbo",
    "mozilla-ai/whisper-large-v3-turbo-bn",
)
DEFAULT_ST_EMBED_MODELS = ("BAAI/bge-m3", "intfloat/multilingual-e5-small")


def _csv(name: str, default: tuple[str, ...]) -> tuple[str, ...]:
    raw = os.environ.get(name)
    if raw is None:
        return default
    return tuple(item.strip() for item in raw.split(",") if item.strip())


def _float(name: str, default: float) -> float:
    raw = os.environ.get(name)
    if raw is None or raw == "":
        return default
    try:
        return float(raw)
    except ValueError as exc:
        raise ValueError(f"{name} must be a number, got {raw!r}") from exc


def _int(name: str, default: int) -> int:
    return int(_float(name, default))


@dataclass(frozen=True)
class Settings:
    models_dir: Path = Path("./models")
    device: str = "cpu"
    compute_type: str = "int8"
    cpu_threads: int = 0  # 0 = let CTranslate2 decide
    whisper_models: tuple[str, ...] = DEFAULT_WHISPER_MODELS
    indic_models: tuple[str, ...] = ()
    st_embed_models: tuple[str, ...] = DEFAULT_ST_EMBED_MODELS
    max_upload_bytes: int = 500 * 1024 * 1024
    url_timeout_s: float = 60.0
    url_allowed_hosts: tuple[str, ...] = ()  # empty = any host
    chunk_s: float = 30.0
    chunk_overlap_s: float = 5.0
    max_concurrency: int = 1
    allow_download: bool = True

    @classmethod
    def from_env(cls) -> Settings:
        return cls(
            models_dir=Path(os.environ.get("MODELS_DIR", "./models")),
            device=os.environ.get("ASR_DEVICE", "cpu"),
            compute_type=os.environ.get("ASR_COMPUTE_TYPE", "int8"),
            cpu_threads=_int("ASR_CPU_THREADS", 0),
            whisper_models=_csv("ASR_MODELS", DEFAULT_WHISPER_MODELS),
            indic_models=_csv("ASR_INDIC_MODELS", ()),
            st_embed_models=_csv("EMBED_MODELS", DEFAULT_ST_EMBED_MODELS),
            max_upload_bytes=_int("MAX_UPLOAD_MB", 500) * 1024 * 1024,
            url_timeout_s=_float("AUDIO_URL_TIMEOUT_S", 60.0),
            url_allowed_hosts=_csv("AUDIO_URL_ALLOWED_HOSTS", ()),
            chunk_s=_float("ASR_CHUNK_S", 30.0),
            chunk_overlap_s=_float("ASR_CHUNK_OVERLAP_S", 5.0),
            max_concurrency=max(1, _int("ASR_MAX_CONCURRENCY", 1)),
            allow_download=os.environ.get("ALLOW_MODEL_DOWNLOAD", "1") not in ("0", "false"),
        )
