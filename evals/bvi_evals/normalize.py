"""Bangla text normaliser (Python twin of the Go normaliser).

Two modes (see docs/DESIGN.md section 3.2):

- ``display``: light clean-up for subtitles. Keeps punctuation, digits and case.
- ``strict``: used for WER/CER and search. Removes punctuation and zero-width
  characters, maps digits to Bangla digits and lowercases Latin letters.

The golden cases live in ``contracts/normalize/cases.json`` (shared with Go).
Rules, in order:

1. Unicode NFC.
2. Nukta forms. NFC already turns the precomposed letters U+09DC, U+09DD and
   U+09DF into base letter + nukta (U+09BC), because they are composition
   exclusions. We keep that decomposed form, so the output is always NFC and
   running the normaliser twice gives the same result.
3. Khanda ta. ``ত + ্ + ZWJ`` (U+09A4 U+09CD U+200D) becomes ``ৎ`` (U+09CE).
4. Invisible characters. U+200B (zero width space), U+2060 (word joiner),
   U+FEFF (BOM), U+00AD (soft hyphen) and the LRM/RLM marks are removed in both
   modes. ZWJ (U+200D) and ZWNJ (U+200C) are kept in display mode and
   removed in strict mode.
5. Punctuation (strict only). Apostrophes are removed. Every other character
   in a Unicode ``P*`` category (including the dari ``।`` and ``॥``), and ``|``
   (often typed as a dari), becomes a space. Symbols (``+``, ``=``, ``৳``) are
   kept. ``%`` is in category ``Po``, so it is removed.
6. Digits (strict only). ASCII ``0-9`` become Bangla ``০-৯``.
7. Latin case (strict only). Lowercase.
8. Whitespace (both). Any run of whitespace becomes one space; trim both ends.
   NFC is applied once more at the end (removing a ZWJ can make a new pair).
"""

from __future__ import annotations

import re
import unicodedata
from typing import Literal

Mode = Literal["display", "strict"]

NUKTA = "়"
ZWJ = "‍"
ZWNJ = "‌"
ZWSP = "​"
BOM = "﻿"
KHANDA_TA = "ৎ"

# Precomposed nukta letters -> base + nukta. NFC already does this; the map is
# kept explicit so the rule is easy to port and to read.
_NUKTA_MAP = {
    "ড়": "ড" + NUKTA,  # ড়
    "ঢ়": "ঢ" + NUKTA,  # ঢ়
    "য়": "য" + NUKTA,  # য়
}
_KHANDA_TA_SEQ = "ত্" + ZWJ  # ত্‍
_APOSTROPHES = {"'", "’", "ʼ"}
_EXTRA_PUNCT = {"|"}
# Invisible characters removed in both modes: ZWSP, word joiner, BOM, soft hyphen, LRM, RLM.
_ALWAYS_REMOVE = str.maketrans(dict.fromkeys([ZWSP, "\u2060", BOM, "\u00ad", "\u200e", "\u200f"]))
_ASCII_TO_BN_DIGITS = str.maketrans("0123456789", "০১২৩৪৫৬৭৮৯")
_WS_RE = re.compile(r"\s+")


def _fix_nukta(text: str) -> str:
    for pre, decomposed in _NUKTA_MAP.items():
        text = text.replace(pre, decomposed)
    return text


def _strip_punct(text: str) -> str:
    out: list[str] = []
    for ch in text:
        if ch in _APOSTROPHES:
            continue
        if ch in _EXTRA_PUNCT or unicodedata.category(ch).startswith("P"):
            out.append(" ")
        else:
            out.append(ch)
    return "".join(out)


def normalize(text: str, mode: Mode = "strict") -> str:
    """Normalise ``text``. ``mode`` is ``"display"`` or ``"strict"``."""
    if mode not in ("display", "strict"):
        raise ValueError(f"unknown normalise mode: {mode!r}")
    text = unicodedata.normalize("NFC", text)
    text = _fix_nukta(text)
    text = text.replace(_KHANDA_TA_SEQ, KHANDA_TA)
    text = text.translate(_ALWAYS_REMOVE)
    if mode == "strict":
        text = text.replace(ZWJ, "").replace(ZWNJ, "")
        text = _strip_punct(text)
        text = text.translate(_ASCII_TO_BN_DIGITS)
        text = text.lower()
    return unicodedata.normalize("NFC", _WS_RE.sub(" ", text).strip())


def normalize_display(text: str) -> str:
    return normalize(text, "display")


def normalize_strict(text: str) -> str:
    return normalize(text, "strict")


def raw_tokens(text: str) -> str:
    """The 'raw' form used for raw WER: only whitespace is collapsed."""
    return _WS_RE.sub(" ", text).strip()
