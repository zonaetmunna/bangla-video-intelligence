"""Bangla text normalisation (docs/DESIGN.md section 3.2).

Two modes:

- ``display``: light clean-up for subtitles and the transcript UI. Punctuation, digits,
  ZWJ/ZWNJ and Latin case are kept.
- ``strict``: for WER/CER scoring and search. Punctuation is removed, digits become Bangla
  digits, ZWJ/ZWNJ are removed and Latin letters are lower-cased.

Rules, in order (both modes unless noted):

1. Unicode NFC.
2. Nukta letters are unified to the NFC form. NFC already decomposes the precomposed letters
   U+09DC, U+09DD and U+09DF (they are composition exclusions), so the one form is
   "base letter + U+09BC". We map them explicitly too, so the rule does not depend on NFC.
3. Khanda ta: "ta + virama + ZWJ" (U+09A4 U+09CD U+200D) becomes U+09CE.
4. Invisible characters that never matter are removed: zero-width space, word joiner, BOM,
   soft hyphen, LRM/RLM.
5. (strict) ZWJ and ZWNJ are removed.
6. (strict) Punctuation is removed. Apostrophes are deleted ("don't" -> "dont"); every other
   Unicode punctuation character (category P*) and "|" (often typed as a dari) becomes a space.
7. (strict) ASCII digits 0-9 become Bangla digits.
8. (strict) Text is lower-cased (only Latin and other cased scripts change).
9. Whitespace is collapsed to single spaces and trimmed. NFC is applied once more at the end.

The Go normaliser in ``api/`` must give the same output. Both are tested against
``contracts/normalize/cases.json``.
"""

from __future__ import annotations

import unicodedata
from typing import Literal

Mode = Literal["display", "strict"]

ZWJ = "‍"
ZWNJ = "‌"
VIRAMA = "্"
NUKTA = "়"
KHANDA_TA = "ৎ"

_NUKTA_FORMS = {
    "ড়": "ড" + NUKTA,  # RRA -> DDA + nukta
    "ঢ়": "ঢ" + NUKTA,  # RHA -> DDHA + nukta
    "য়": "য" + NUKTA,  # YYA -> YA + nukta
}
_KHANDA_TA_SEQ = "ত" + VIRAMA + ZWJ

# Invisible characters removed in both modes.
_ALWAYS_REMOVE = {
    "​": None,  # zero-width space
    "⁠": None,  # word joiner
    "﻿": None,  # BOM / zero-width no-break space
    "­": None,  # soft hyphen
    "‎": None,  # left-to-right mark
    "‏": None,  # right-to-left mark
}
_ALWAYS_REMOVE_TABLE = str.maketrans(_ALWAYS_REMOVE)
_ZW_JOINERS_TABLE = str.maketrans({ZWJ: None, ZWNJ: None})

_ASCII_TO_BN_DIGITS = str.maketrans("0123456789", "০১২৩৪৫৬৭৮৯")
_BN_TO_ASCII_DIGITS = str.maketrans("০১২৩৪৫৬৭৮৯", "0123456789")

_APOSTROPHES = frozenset("'’ʼ")
_EXTRA_PUNCT = frozenset("|")


def normalize(text: str, mode: Mode = "display") -> str:
    """Normalise Bangla (and mixed Bangla/English) text. See the module docstring for rules."""
    if mode not in ("display", "strict"):
        raise ValueError(f"unknown normalisation mode: {mode!r}")
    out = unicodedata.normalize("NFC", text)
    out = unify_nukta(out)
    out = out.replace(_KHANDA_TA_SEQ, KHANDA_TA)
    out = out.translate(_ALWAYS_REMOVE_TABLE)
    if mode == "strict":
        out = out.translate(_ZW_JOINERS_TABLE)
        out = strip_punctuation(out)
        out = to_bangla_digits(out)
        out = out.lower()
    out = collapse_whitespace(out)
    return unicodedata.normalize("NFC", out)


def normalize_display(text: str) -> str:
    """Shortcut for ``normalize(text, "display")``."""
    return normalize(text, "display")


def normalize_strict(text: str) -> str:
    """Shortcut for ``normalize(text, "strict")``."""
    return normalize(text, "strict")


def unify_nukta(text: str) -> str:
    """Replace precomposed nukta letters with "base + U+09BC" (the NFC form)."""
    for precomposed, decomposed in _NUKTA_FORMS.items():
        text = text.replace(precomposed, decomposed)
    return text


def strip_punctuation(text: str) -> str:
    """Delete apostrophes and replace other punctuation with spaces (no whitespace collapse)."""
    chars: list[str] = []
    for ch in text:
        if ch in _APOSTROPHES:
            continue
        if ch in _EXTRA_PUNCT or unicodedata.category(ch).startswith("P"):
            chars.append(" ")
        else:
            chars.append(ch)
    return "".join(chars)


def to_bangla_digits(text: str) -> str:
    """Map ASCII digits 0-9 to Bangla digits."""
    return text.translate(_ASCII_TO_BN_DIGITS)


def to_ascii_digits(text: str) -> str:
    """Map Bangla digits to ASCII digits."""
    return text.translate(_BN_TO_ASCII_DIGITS)


def collapse_whitespace(text: str) -> str:
    """Join all runs of whitespace into one space and trim the ends."""
    return " ".join(text.split())


def is_bangla_letter(ch: str) -> bool:
    """True for a letter or vowel sign in the Bengali Unicode block (U+0980 to U+09FF)."""
    return "ঀ" <= ch <= "৿" and unicodedata.category(ch)[0] in ("L", "M")


def detect_lang(text: str, default: Literal["bn", "en"] = "bn") -> Literal["bn", "en", "mixed"]:
    """Guess the language of one line from its script.

    Bangla letters only -> ``bn``; Latin letters only -> ``en``; both -> ``mixed``.
    Text with no letters (digits, punctuation) gets ``default``.
    """
    has_bn = False
    has_latin = False
    for ch in text:
        if is_bangla_letter(ch):
            has_bn = True
        elif ch.isascii() and ch.isalpha():
            has_latin = True
        if has_bn and has_latin:
            return "mixed"
    if has_bn:
        return "bn"
    if has_latin:
        return "en"
    return default
