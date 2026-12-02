"""Save request audio (an upload or a URL) to a temporary file, with a size limit."""

from __future__ import annotations

from pathlib import Path
from typing import Protocol
from urllib.parse import urlparse

import httpx

from app.errors import InvalidInput, PayloadTooLarge, UpstreamError

_COPY_BLOCK = 1024 * 1024


class AsyncReadable(Protocol):
    async def read(self, size: int = -1) -> bytes: ...


async def save_upload(upload: AsyncReadable, dest: Path, max_bytes: int) -> int:
    """Copy an uploaded file to ``dest``. Raises PayloadTooLarge over ``max_bytes``."""
    written = 0
    with dest.open("wb") as fh:
        while chunk := await upload.read(_COPY_BLOCK):
            written += len(chunk)
            if written > max_bytes:
                raise PayloadTooLarge(f"audio is larger than {max_bytes // (1024 * 1024)} MB")
            fh.write(chunk)
    if written == 0:
        raise InvalidInput("the uploaded file is empty")
    return written


def check_audio_url(url: str, allowed_hosts: tuple[str, ...]) -> None:
    """Only http(s), and only allowed hosts when a list is set (AUDIO_URL_ALLOWED_HOSTS)."""
    parsed = urlparse(url)
    if parsed.scheme not in ("http", "https") or not parsed.hostname:
        raise InvalidInput("audio_url must be an http or https URL")
    if allowed_hosts and parsed.hostname not in allowed_hosts:
        raise InvalidInput(f"audio_url host {parsed.hostname!r} is not allowed")


async def download(
    url: str,
    dest: Path,
    max_bytes: int,
    timeout_s: float,
    transport: httpx.AsyncBaseTransport | None = None,
) -> int:
    """Stream ``url`` into ``dest``. Network or HTTP errors raise UpstreamError (503)."""
    written = 0
    try:
        async with (
            httpx.AsyncClient(
                timeout=timeout_s, transport=transport, follow_redirects=False
            ) as client,
            client.stream("GET", url) as response,
        ):
            if not response.is_success:  # redirects are not followed (host allow-list)
                raise UpstreamError(f"GET audio_url returned HTTP {response.status_code}")
            length = response.headers.get("content-length")
            if length and length.isdigit() and int(length) > max_bytes:
                raise PayloadTooLarge(f"audio is larger than {max_bytes // (1024 * 1024)} MB")
            with dest.open("wb") as fh:
                async for chunk in response.aiter_bytes(_COPY_BLOCK):
                    written += len(chunk)
                    if written > max_bytes:
                        raise PayloadTooLarge(
                            f"audio is larger than {max_bytes // (1024 * 1024)} MB"
                        )
                    fh.write(chunk)
    except httpx.HTTPError as exc:
        raise UpstreamError(f"cannot fetch audio_url: {exc}") from exc
    if written == 0:
        raise InvalidInput("audio_url returned an empty body")
    return written
