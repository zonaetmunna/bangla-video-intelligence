"""Shared Bangla text tools: normalisation and a WebVTT writer.

Pure Python, standard library only. Used by the inference service and the eval harness.
"""

from bvi_text.normalizer import (
    collapse_whitespace,
    detect_lang,
    normalize,
    normalize_display,
    normalize_strict,
    to_ascii_digits,
    to_bangla_digits,
)
from bvi_text.webvtt import (
    DEFAULT_RULES,
    Cue,
    VttRules,
    check_vtt,
    segments_to_cues,
    segments_to_vtt,
    subtitle_segments,
    write_vtt,
)

__version__ = "0.1.0"

__all__ = [
    "DEFAULT_RULES",
    "Cue",
    "VttRules",
    "check_vtt",
    "collapse_whitespace",
    "detect_lang",
    "normalize",
    "normalize_display",
    "normalize_strict",
    "segments_to_cues",
    "segments_to_vtt",
    "subtitle_segments",
    "to_ascii_digits",
    "to_bangla_digits",
    "write_vtt",
]
