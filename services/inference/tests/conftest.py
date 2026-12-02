"""Shared test helpers. No test here downloads a model or calls the network."""

from __future__ import annotations

import json
import wave
from collections.abc import Callable
from pathlib import Path

import numpy as np
import pytest
from fastapi.testclient import TestClient

from app.asr.registry import AsrRegistry
from app.config import Settings
from app.main import create_app

CONTRACTS = Path(__file__).resolve().parents[3] / "contracts"


def write_wav(
    path: Path, seconds: float, rate: int = 16_000, channels: int = 1, freq: float = 220.0
) -> Path:
    """Write a 16-bit PCM WAV with a quiet sine tone."""
    n = int(round(seconds * rate))
    t = np.arange(n) / rate
    mono = (0.1 * np.sin(2 * np.pi * freq * t) * 32767).astype("<i2")
    data = np.repeat(mono[:, None], channels, axis=1) if channels > 1 else mono
    with wave.open(str(path), "wb") as wav:
        wav.setnchannels(channels)
        wav.setsampwidth(2)
        wav.setframerate(rate)
        wav.writeframes(data.tobytes())
    return path


@pytest.fixture
def make_wav(tmp_path: Path) -> Callable[..., Path]:
    counter = iter(range(1_000_000))

    def _make(seconds: float, **kwargs: object) -> Path:
        return write_wav(tmp_path / f"audio{next(counter)}.wav", seconds, **kwargs)  # type: ignore[arg-type]

    return _make


@pytest.fixture
def settings(tmp_path: Path) -> Settings:
    """Settings that can never download a model."""
    return Settings(models_dir=tmp_path / "models", allow_download=False)


@pytest.fixture
def client(settings: Settings) -> TestClient:
    return TestClient(create_app(settings))


def make_client(
    settings: Settings, registry: AsrRegistry | None = None, **kwargs: object
) -> TestClient:
    return TestClient(create_app(settings, asr_registry=registry, **kwargs))  # type: ignore[arg-type]


def segment_validator():  # type: ignore[no-untyped-def]
    """A jsonschema validator for transcript.schema.json#/$defs/Segment."""
    jsonschema = pytest.importorskip("jsonschema")
    referencing = pytest.importorskip("referencing")
    schemas = {
        p.name: json.loads(p.read_text("utf-8")) for p in (CONTRACTS / "schemas").glob("*.json")
    }
    resources = []
    for name, schema in schemas.items():
        resource = referencing.Resource.from_contents(schema)
        resources.append((schema["$id"], resource))
        resources.append((name, resource))
    registry = referencing.Registry().with_resources(resources)
    transcript = schemas["transcript.schema.json"]
    segment_schema = {"$ref": f"{transcript['$id']}#/$defs/Segment"}
    return jsonschema.Draft202012Validator(segment_schema, registry=registry)
