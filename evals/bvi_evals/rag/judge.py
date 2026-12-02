"""Faithfulness judges: is every claim in the answer supported by the cited text?

- :class:`LLMJudge` asks an LLM (any provider, usually behind the replay cache)
  to split the answer into claims and mark each one supported or not.
- :class:`FakeJudge` does the same with a simple word-overlap rule. It needs no
  model, is deterministic, and is what tests use. Its numbers are not a real
  faithfulness score; use it only for plumbing and CI smoke runs.

Score = supported claims / total claims. An answer with no claims scores 1.0.
"""

from __future__ import annotations

import json
import re
from dataclasses import dataclass, field
from typing import Protocol

from bvi_evals.llm.base import LLMError, LLMProvider, Message
from bvi_evals.normalize import normalize_strict

FAITHFULNESS_PROMPT_VERSION = "faithfulness-v1"

_MARKER_RE = re.compile(r"\[\d+\]")
_SENTENCE_RE = re.compile(r"(?<=[।.!?])\s+|\n+")


class JudgeError(RuntimeError):
    """The judge could not produce a verdict (bad LLM output, provider error)."""


@dataclass(frozen=True, slots=True)
class JudgeInput:
    question: str
    answer: str
    contexts: tuple[str, ...]


@dataclass(slots=True)
class Claim:
    text: str
    supported: bool
    reason: str = ""


@dataclass(slots=True)
class Verdict:
    claims: list[Claim] = field(default_factory=list)
    judge: str = ""

    @property
    def score(self) -> float:
        if not self.claims:
            return 1.0
        return sum(1 for c in self.claims if c.supported) / len(self.claims)

    def to_dict(self) -> dict[str, object]:
        return {
            "judge": self.judge,
            "score": round(self.score, 4),
            "claims": [
                {"text": c.text, "supported": c.supported, "reason": c.reason} for c in self.claims
            ],
        }


class FaithfulnessJudge(Protocol):
    @property
    def id(self) -> str: ...

    def judge(self, inp: JudgeInput) -> Verdict: ...


def split_claims(answer: str) -> list[str]:
    """Split an answer into sentence-like claims, removing ``[n]`` markers."""
    text = _MARKER_RE.sub("", answer)
    parts = (p.strip() for p in _SENTENCE_RE.split(text))
    return [p for p in parts if normalize_strict(p)]


class FakeJudge:
    """A claim is supported if enough of its words appear in the cited text."""

    def __init__(self, min_overlap: float = 0.6) -> None:
        if not 0 < min_overlap <= 1:
            raise ValueError("min_overlap must be in (0, 1]")
        self._min = min_overlap

    @property
    def id(self) -> str:
        return f"fake-overlap@{self._min}"

    def judge(self, inp: JudgeInput) -> Verdict:
        context_words = set(normalize_strict(" ".join(inp.contexts)).split())
        claims: list[Claim] = []
        for text in split_claims(inp.answer):
            words = normalize_strict(text).split()
            share = sum(1 for w in words if w in context_words) / len(words)
            claims.append(Claim(text, share >= self._min, f"word overlap {share:.2f}"))
        return Verdict(claims, self.id)


SYSTEM_PROMPT = (
    "You check whether an answer is supported by source text from a lecture transcript. "
    "The text may be Bangla, English or both. Split the answer into short factual claims. "
    "For each claim decide if the source text supports it. A claim that adds facts not in "
    "the source is not supported. Reply with JSON only, no prose, in this shape: "
    '{"claims": [{"claim": "...", "supported": true, "reason": "..."}]}'
)


def build_messages(inp: JudgeInput) -> list[Message]:
    sources = "\n\n".join(f"[{i + 1}] {c}" for i, c in enumerate(inp.contexts)) or "(none)"
    user = (
        f"Question:\n{inp.question}\n\nAnswer:\n{inp.answer}\n\nSource text:\n{sources}\n\n"
        "Return the JSON now."
    )
    return [{"role": "system", "content": SYSTEM_PROMPT}, {"role": "user", "content": user}]


def parse_verdict(text: str, judge_id: str) -> Verdict:
    """Read the judge's JSON. Accepts code fences and text around the object."""
    cleaned = re.sub(r"```(?:json)?", "", text)
    start, end = cleaned.find("{"), cleaned.rfind("}")
    if start < 0 or end <= start:
        raise JudgeError(f"judge reply has no JSON object: {text[:200]!r}")
    try:
        data = json.loads(cleaned[start : end + 1])
    except json.JSONDecodeError as exc:
        raise JudgeError(f"judge reply is not valid JSON: {exc}") from exc
    raw_claims = data.get("claims") if isinstance(data, dict) else None
    if not isinstance(raw_claims, list):
        raise JudgeError("judge reply has no 'claims' list")
    claims: list[Claim] = []
    for c in raw_claims:
        if not isinstance(c, dict) or "supported" not in c:
            raise JudgeError(f"bad claim in judge reply: {c!r}")
        supported = c["supported"]
        if isinstance(supported, str):
            supported = supported.strip().lower() in ("true", "yes", "1")
        claims.append(Claim(str(c.get("claim", "")), bool(supported), str(c.get("reason", ""))))
    return Verdict(claims, judge_id)


class LLMJudge:
    """Faithfulness judge backed by any :class:`LLMProvider`."""

    def __init__(
        self, provider: LLMProvider, prompt_version: str = FAITHFULNESS_PROMPT_VERSION
    ) -> None:
        self._provider = provider
        self._prompt_version = prompt_version

    @property
    def id(self) -> str:
        return f"{self._provider.name}/{self._provider.model}@{self._prompt_version}"

    def judge(self, inp: JudgeInput) -> Verdict:
        try:
            reply = self._provider.complete(
                build_messages(inp), prompt_version=self._prompt_version, temperature=0.0
            )
        except LLMError as exc:
            raise JudgeError(str(exc)) from exc
        return parse_verdict(reply, self.id)
