"""Collect predictions from the Go API: ``POST /api/v1/videos/{id}/ask`` (JSON mode).

Each golden question becomes one prediction row (an AskResponse plus ``id``
and ``latency_ms``). The API does not return the retrieved chunks, so
``recall@k`` needs a separate retrieval run (``evals/search``, later).
"""

from __future__ import annotations

import time
from collections.abc import Iterable, Iterator
from typing import Any

import httpx

from bvi_evals.rag.golden import GoldenItem


class AskError(RuntimeError):
    """The API call failed."""


def ask_all(
    items: Iterable[GoldenItem],
    *,
    base_url: str = "http://localhost:8080",
    client: httpx.Client | None = None,
    timeout_s: float = 120.0,
) -> Iterator[dict[str, Any]]:
    http = client or httpx.Client(base_url=base_url.rstrip("/"), timeout=timeout_s)
    for item in items:
        started = time.perf_counter()
        try:
            resp = http.post(
                f"/api/v1/videos/{item.video_id}/ask",
                json={"question": item.question, "lang": item.lang},
                headers={"Accept": "application/json"},
            )
        except httpx.HTTPError as exc:
            raise AskError(f"{item.id}: ask call failed: {exc}") from exc
        latency_ms = (time.perf_counter() - started) * 1000
        if resp.status_code != 200:
            raise AskError(f"{item.id}: API returned {resp.status_code}: {resp.text[:300]}")
        body = resp.json()
        # JSON mode returns the whole answer at once, so this is total time,
        # an upper bound for time to first token.
        yield {"id": item.id, **body, "latency_ms": round(latency_ms, 1)}
