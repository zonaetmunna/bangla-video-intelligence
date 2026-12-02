"""Record and replay LLM calls (docs/CONTRACTS.md section 10).

- key  = sha256(provider + model + prompt_version + canonical JSON of the messages)
- file = ``<dir>/<key>.json`` with ``{key, provider, model, prompt_version,
  request, response, created_at}``

Canonical JSON: ``json.dumps(messages, sort_keys=True, separators=(",", ":"),
ensure_ascii=False)`` encoded as UTF-8.

Modes:

- ``replay``: read only. A missing key is an error, never a network call.
  Tests and CI use this.
- ``auto``: read if the file exists, else call the provider and record.
- ``record``: always call the provider and (over)write the file.
- ``off``: always call the provider, never read or write.
"""

from __future__ import annotations

import hashlib
import json
from datetime import UTC, datetime
from pathlib import Path
from typing import Literal

from bvi_evals.llm.base import LLMError, LLMProvider, Message

ReplayMode = Literal["replay", "auto", "record", "off"]
MODES: tuple[ReplayMode, ...] = ("replay", "auto", "record", "off")


class ReplayMissError(LLMError):
    """Replay mode and no recorded answer for this request."""


def canonical_json(messages: list[Message]) -> str:
    return json.dumps(messages, sort_keys=True, separators=(",", ":"), ensure_ascii=False)


def replay_key(provider: str, model: str, prompt_version: str, messages: list[Message]) -> str:
    raw = provider + model + prompt_version + canonical_json(messages)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


class CachedProvider:
    """Wraps a provider with the replay cache. Has the same interface."""

    def __init__(self, inner: LLMProvider, cache_dir: Path, mode: ReplayMode = "auto") -> None:
        if mode not in MODES:
            raise ValueError(f"unknown replay mode {mode!r}")
        self._inner = inner
        self._dir = cache_dir
        self.mode: ReplayMode = mode
        self.hits = 0
        self.misses = 0

    @property
    def name(self) -> str:
        return self._inner.name

    @property
    def model(self) -> str:
        return self._inner.model

    def path_for(self, key: str) -> Path:
        return self._dir / f"{key}.json"

    def complete(
        self,
        messages: list[Message],
        *,
        prompt_version: str = "none",
        temperature: float = 0.0,
        max_tokens: int | None = None,
    ) -> str:
        key = replay_key(self.name, self.model, prompt_version, messages)
        path = self.path_for(key)
        if self.mode in ("replay", "auto") and path.is_file():
            self.hits += 1
            data = json.loads(path.read_text(encoding="utf-8"))
            return str(data["response"])
        if self.mode == "replay":
            raise ReplayMissError(
                f"no recorded LLM answer for key {key} ({self.name}/{self.model}, "
                f"prompt {prompt_version}) in {self._dir}"
            )
        self.misses += 1
        response = self._inner.complete(
            messages, prompt_version=prompt_version, temperature=temperature, max_tokens=max_tokens
        )
        if self.mode != "off":
            self._dir.mkdir(parents=True, exist_ok=True)
            record = {
                "key": key,
                "provider": self.name,
                "model": self.model,
                "prompt_version": prompt_version,
                "request": {"messages": messages, "temperature": temperature},
                "response": response,
                "created_at": datetime.now(UTC).isoformat(timespec="seconds"),
            }
            path.write_text(
                json.dumps(record, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
            )
        return response
