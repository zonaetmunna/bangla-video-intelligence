"""The LLM provider interface used by the evals (judge calls).

One small interface, many free providers (docs/ZERO-COST.md): ``fake``,
``ollama``, ``gemini``, ``github``, ``groq`` and ``openai_compatible``.
Tests only use the fake and scripted providers, or the replay cache.
"""

from __future__ import annotations

from typing import Protocol, TypedDict


class Message(TypedDict):
    role: str  # "system" | "user" | "assistant"
    content: str


class LLMError(RuntimeError):
    """A provider call failed (network, HTTP error, bad response)."""


class LLMProvider(Protocol):
    """Anything that can answer a chat request with plain text."""

    @property
    def name(self) -> str: ...

    @property
    def model(self) -> str: ...

    def complete(
        self,
        messages: list[Message],
        *,
        prompt_version: str = "none",
        temperature: float = 0.0,
        max_tokens: int | None = None,
    ) -> str: ...
