"""FastAPI app. Builder A adds /asr, /embed and /vad following contracts/openapi/inference.yaml."""

from __future__ import annotations

import shutil

from fastapi import FastAPI
from pydantic import BaseModel

from app import __version__

FAKE_ASR_MODEL = "fake"
FAKE_EMBED_MODEL = "fake-hash-64"


class Health(BaseModel):
    status: str
    version: str
    device: str
    ffmpeg: bool
    asr_models: list[str]
    embed_models: list[str]


def ffmpeg_available() -> bool:
    """True if the ffmpeg binary is on PATH. Code that needs it must check this first."""
    return shutil.which("ffmpeg") is not None


app = FastAPI(title="BVI inference", version=__version__)


@app.get("/health", response_model=Health)
def health() -> Health:
    return Health(
        status="ok",
        version=__version__,
        device="cpu",
        ffmpeg=ffmpeg_available(),
        asr_models=[FAKE_ASR_MODEL],
        embed_models=[FAKE_EMBED_MODEL],
    )
