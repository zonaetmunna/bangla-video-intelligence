"""Provider implementations.

All real providers speak the OpenAI chat-completions format, which every free
option we use supports:

| name                | default base URL                                          |
|---------------------|-----------------------------------------------------------|
| ollama              | http://localhost:11434/v1                                 |
| gemini              | https://generativelanguage.googleapis.com/v1beta/openai   |
| github              | https://models.github.ai/inference                        |
| groq                | https://api.groq.com/openai/v1                            |
| openai_compatible   | set LLM_BASE_URL                                          |

Free tiers have rate limits, so HTTP 429 and 5xx are retried a few times with
backoff. Use the replay cache so each prompt is paid for (in time) only once.
"""

from __future__ import annotations

import hashlib
import json
import time
from collections.abc import Callable, Sequence

import httpx

from bvi_evals.llm.base import LLMError, Message

DEFAULT_BASE_URLS: dict[str, str] = {
    "ollama": "http://localhost:11434/v1",
    "gemini": "https://generativelanguage.googleapis.com/v1beta/openai",
    "github": "https://models.github.ai/inference",
    "groq": "https://api.groq.com/openai/v1",
}


class FakeProvider:
    """Deterministic answers with no network.

    By default it returns ``"[fake] <hash>"``. Pass ``responder`` to compute an
    answer from the messages (still deterministic).
    """

    name = "fake"

    def __init__(
        self, model: str = "fake", responder: Callable[[list[Message]], str] | None = None
    ) -> None:
        self.model = model
        self._responder = responder

    def complete(
        self,
        messages: list[Message],
        *,
        prompt_version: str = "none",
        temperature: float = 0.0,
        max_tokens: int | None = None,
    ) -> str:
        if self._responder is not None:
            return self._responder(messages)
        digest = hashlib.sha256(
            json.dumps(messages, ensure_ascii=False, sort_keys=True).encode("utf-8")
        ).hexdigest()
        return f"[fake] {digest[:16]}"


class ScriptedProvider:
    """Returns the given responses in order. Raises when it runs out. For tests."""

    def __init__(self, responses: Sequence[str], name: str = "scripted", model: str = "scripted"):
        self.name = name
        self.model = model
        self._responses = list(responses)
        self.calls: list[list[Message]] = []

    def complete(
        self,
        messages: list[Message],
        *,
        prompt_version: str = "none",
        temperature: float = 0.0,
        max_tokens: int | None = None,
    ) -> str:
        self.calls.append(messages)
        if not self._responses:
            raise LLMError("scripted provider has no more responses")
        return self._responses.pop(0)


class OpenAICompatibleProvider:
    """Chat completions over HTTP (Ollama, Gemini, GitHub Models, Groq, others)."""

    def __init__(
        self,
        name: str,
        model: str,
        *,
        base_url: str | None = None,
        api_key: str | None = None,
        timeout_s: float = 120.0,
        max_retries: int = 3,
        backoff_s: float = 2.0,
        client: httpx.Client | None = None,
        sleep: Callable[[float], None] = time.sleep,
    ) -> None:
        url = base_url or DEFAULT_BASE_URLS.get(name)
        if not url:
            raise LLMError(f"provider {name!r} needs a base URL (LLM_BASE_URL)")
        self.name = name
        self.model = model
        self._max_retries = max_retries
        self._backoff_s = backoff_s
        self._sleep = sleep
        headers = {"Content-Type": "application/json"}
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"
        self._client = client or httpx.Client(
            base_url=url.rstrip("/"), headers=headers, timeout=timeout_s
        )

    def complete(
        self,
        messages: list[Message],
        *,
        prompt_version: str = "none",
        temperature: float = 0.0,
        max_tokens: int | None = None,
    ) -> str:
        body: dict[str, object] = {
            "model": self.model,
            "messages": messages,
            "temperature": temperature,
        }
        if max_tokens is not None:
            body["max_tokens"] = max_tokens
        last_error = ""
        for attempt in range(self._max_retries + 1):
            try:
                resp = self._client.post("/chat/completions", json=body)
            except httpx.HTTPError as exc:
                last_error = f"network error: {exc}"
            else:
                if resp.status_code == 200:
                    return _extract_text(resp.json())
                last_error = f"HTTP {resp.status_code}: {resp.text[:300]}"
                if resp.status_code != 429 and resp.status_code < 500:
                    break
            if attempt < self._max_retries:
                self._sleep(self._backoff_s * (2**attempt))
        raise LLMError(f"{self.name}/{self.model} call failed: {last_error}")


def _extract_text(data: object) -> str:
    try:
        content = data["choices"][0]["message"]["content"]  # type: ignore[index]
    except (KeyError, IndexError, TypeError) as exc:
        raise LLMError(f"unexpected chat completion shape: {str(data)[:300]}") from exc
    if not isinstance(content, str):
        raise LLMError("chat completion content is not text")
    return content
