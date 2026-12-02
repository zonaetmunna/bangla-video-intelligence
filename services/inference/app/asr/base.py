"""The ASR backend interface. Add a new engine by implementing :class:`AsrBackend`."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Literal, Protocol, runtime_checkable

from app.audio import AudioClip


@dataclass(frozen=True)
class Word:
    w: str
    start_s: float
    end_s: float
    p: float | None = None


@dataclass(frozen=True)
class RawSegment:
    """A segment as a backend returns it. Times are seconds from the start of the clip."""

    start_s: float
    end_s: float
    text: str
    confidence: float | None = None
    avg_logprob: float | None = None
    words: tuple[Word, ...] = field(default_factory=tuple)

    def shifted(self, offset_s: float) -> RawSegment:
        """The same segment with ``offset_s`` added to every time."""
        if offset_s == 0:
            return self
        return RawSegment(
            start_s=self.start_s + offset_s,
            end_s=self.end_s + offset_s,
            text=self.text,
            confidence=self.confidence,
            avg_logprob=self.avg_logprob,
            words=tuple(
                Word(w.w, w.start_s + offset_s, w.end_s + offset_s, w.p) for w in self.words
            ),
        )


@dataclass(frozen=True)
class DecodeOptions:
    """Decoding options shared by all backends. Backends ignore what they do not support."""

    language: Literal["bn", "en"] = "bn"
    beam_size: int = 5
    temperature: float = 0.0
    word_timestamps: bool = False
    vad_filter: bool = False


@runtime_checkable
class AsrBackend(Protocol):
    """One loaded (or lazily loading) ASR model."""

    model_id: str
    #: Longest clip the backend can take in one call. None = it handles long audio itself.
    max_input_s: float | None

    @property
    def model_revision(self) -> str | None: ...

    def transcribe(self, clip: AudioClip, options: DecodeOptions) -> list[RawSegment]:
        """Transcribe one clip. Raise ModelUnavailable if the model cannot be loaded."""
        ...
