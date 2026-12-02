"""Build a provider from environment variables (or CLI flags).

``LLM_PROVIDER`` (default ``fake``), ``LLM_BASE_URL``, ``LLM_MODEL``,
``LLM_API_KEY``. If ``LLM_API_KEY`` is empty we also look at the usual
per-provider variables: ``GEMINI_API_KEY``, ``GROQ_API_KEY``, ``GITHUB_TOKEN``.
Never commit keys; put them in a local ``.env`` that git ignores.
"""

from __future__ import annotations

import os
from collections.abc import Mapping
from pathlib import Path

from bvi_evals.llm.base import LLMError, LLMProvider
from bvi_evals.llm.providers import FakeProvider, OpenAICompatibleProvider
from bvi_evals.llm.replay import CachedProvider, ReplayMode
from bvi_evals.paths import LLM_REPLAY_DIR

PROVIDERS = ("fake", "ollama", "gemini", "github", "groq", "openai_compatible")
_KEY_FALLBACK = {"gemini": "GEMINI_API_KEY", "groq": "GROQ_API_KEY", "github": "GITHUB_TOKEN"}
_DEFAULT_MODEL = {
    "ollama": "qwen3:4b-instruct",
    "gemini": "gemini-2.5-flash",
    "github": "openai/gpt-4.1-mini",
    "groq": "llama-3.3-70b-versatile",
}


def make_provider(
    name: str | None = None,
    *,
    model: str | None = None,
    base_url: str | None = None,
    api_key: str | None = None,
    env: Mapping[str, str] | None = None,
) -> LLMProvider:
    env = os.environ if env is None else env
    name = name or env.get("LLM_PROVIDER") or "fake"
    if name not in PROVIDERS:
        raise LLMError(f"unknown LLM provider {name!r}; use one of {', '.join(PROVIDERS)}")
    model = model or env.get("LLM_MODEL") or _DEFAULT_MODEL.get(name)
    if name == "fake":
        return FakeProvider(model or "fake")
    if not model:
        raise LLMError(f"provider {name!r} needs a model (LLM_MODEL)")
    key = api_key or env.get("LLM_API_KEY") or env.get(_KEY_FALLBACK.get(name, ""), "")
    if name in _KEY_FALLBACK and not key:
        raise LLMError(f"provider {name!r} needs an API key (LLM_API_KEY or {_KEY_FALLBACK[name]})")
    return OpenAICompatibleProvider(
        name, model, base_url=base_url or env.get("LLM_BASE_URL") or None, api_key=key or None
    )


def with_cache(
    provider: LLMProvider, mode: ReplayMode = "auto", cache_dir: Path = LLM_REPLAY_DIR
) -> LLMProvider:
    return CachedProvider(provider, cache_dir, mode)
