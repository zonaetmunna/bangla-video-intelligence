"""FastAPI app: /health, /asr, /embed and /vad (contracts/openapi/inference.yaml).

``app`` is built from environment settings for uvicorn. Tests call :func:`create_app` with
their own settings, registries and HTTP transport.
"""

from __future__ import annotations

import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import anyio
import httpx
from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse
from pydantic import ValidationError
from starlette.datastructures import UploadFile

from app import __version__
from app.asr.fake import FAKE_ASR_MODEL
from app.asr.registry import AsrRegistry, default_asr_registry
from app.asr.service import ChunkPolicy, transcribe_file
from app.audio import AudioFile, ffmpeg_available
from app.audio_input import check_audio_url, download, save_upload
from app.config import Settings
from app.embed.fake_hash import FAKE_EMBED_MODEL
from app.embed.registry import EmbedRegistry, default_embed_registry
from app.errors import (
    InvalidInput,
    NotImplementedYet,
    PayloadTooLarge,
    UnsupportedMedia,
    install_error_handlers,
)
from app.schemas import AsrOptions, AsrUrlRequest, EmbedRequest, EmbedResponse, Health

__all__ = ["FAKE_ASR_MODEL", "FAKE_EMBED_MODEL", "app", "create_app", "ffmpeg_available"]


@dataclass
class Services:
    settings: Settings
    asr: AsrRegistry
    embed: EmbedRegistry
    limiter: anyio.CapacityLimiter
    http_transport: httpx.AsyncBaseTransport | None = None


def _validation_detail(exc: ValidationError) -> str:
    return "; ".join(
        f"{'.'.join(str(p) for p in err['loc'])}: {err['msg']}" for err in exc.errors()
    )


def create_app(
    settings: Settings | None = None,
    asr_registry: AsrRegistry | None = None,
    embed_registry: EmbedRegistry | None = None,
    http_transport: httpx.AsyncBaseTransport | None = None,
) -> FastAPI:
    settings = settings or Settings.from_env()
    services = Services(
        settings=settings,
        asr=asr_registry or default_asr_registry(settings),
        embed=embed_registry or default_embed_registry(settings),
        limiter=anyio.CapacityLimiter(settings.max_concurrency),
        http_transport=http_transport,
    )
    app = FastAPI(title="BVI inference", version=__version__)
    app.state.services = services
    install_error_handlers(app)

    @app.get("/health", response_model=Health)
    def health() -> Health:
        return Health(
            status="ok",
            version=__version__,
            device="cuda" if settings.device == "cuda" else "cpu",
            ffmpeg=ffmpeg_available(),
            asr_models=services.asr.model_ids(),
            embed_models=services.embed.model_ids(),
        )

    @app.post("/asr")
    async def asr(request: Request) -> JSONResponse:
        content_type = request.headers.get("content-type", "")
        length = request.headers.get("content-length", "")
        if length.isdigit() and int(length) > settings.max_upload_bytes + 1024 * 1024:
            raise PayloadTooLarge("request body is too large")
        with tempfile.TemporaryDirectory(prefix="bvi-asr-") as tmp:
            path = Path(tmp) / "audio"
            if content_type.startswith("multipart/form-data"):
                options = await _receive_upload(request, path, settings)
            elif content_type.startswith("application/json"):
                options = await _receive_url(request, path, services)
            else:
                raise UnsupportedMedia("send multipart/form-data (file) or application/json")
            backend = services.asr.get(options.model)
            policy = ChunkPolicy(
                chunk_s=settings.chunk_s,
                overlap_s=settings.chunk_overlap_s,
                force_chunk_s=options.chunk_s,
            )
            result = await anyio.to_thread.run_sync(
                lambda: transcribe_file(
                    backend,
                    AudioFile(path),
                    options.decode_options(),
                    policy,
                    offset_s=options.offset_s,
                ),
                limiter=services.limiter,
            )
        return JSONResponse(result.to_json())

    @app.post("/embed", response_model=EmbedResponse)
    async def embed(body: EmbedRequest) -> EmbedResponse:
        embedder = services.embed.get(body.model)
        vectors = await anyio.to_thread.run_sync(
            lambda: embedder.embed(body.texts, body.kind, body.normalize),
            limiter=services.limiter,
        )
        dim = len(vectors[0]) if vectors else 0
        return EmbedResponse(model=embedder.model_id, dim=dim, vectors=vectors)

    @app.post("/vad")
    async def vad() -> JSONResponse:
        # TODO(week 2): Silero VAD (onnxruntime is installed). The Go chunk step falls back to
        # fixed 30 s windows when it gets 501.
        raise NotImplementedYet("VAD is not implemented yet; use fixed 30 s windows")

    return app


async def _receive_upload(request: Request, path: Path, settings: Settings) -> AsrOptions:
    form = await request.form(max_files=1, max_fields=20)
    upload = form.get("file")
    if not isinstance(upload, UploadFile):
        raise InvalidInput("multipart field 'file' is required")
    fields: dict[str, Any] = {k: v for k, v in form.items() if isinstance(v, str) and v != ""}
    try:
        options = AsrOptions.model_validate(fields)
    except ValidationError as exc:
        raise InvalidInput(_validation_detail(exc)) from exc
    await save_upload(upload, path, settings.max_upload_bytes)
    return options


async def _receive_url(request: Request, path: Path, services: Services) -> AsrOptions:
    try:
        body = AsrUrlRequest.model_validate_json(await request.body())
    except ValidationError as exc:
        raise InvalidInput(_validation_detail(exc)) from exc
    settings = services.settings
    check_audio_url(body.audio_url, settings.url_allowed_hosts)
    await download(
        body.audio_url,
        path,
        settings.max_upload_bytes,
        settings.url_timeout_s,
        transport=services.http_transport,
    )
    return body


app = create_app()
