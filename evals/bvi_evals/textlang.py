"""Script-based language tags for single tokens (for code-switch scoring).

A token is:

- ``bn`` if it has at least one Bengali-script letter or digit (U+0980 to U+09FF),
- ``en`` if it has Latin letters and no Bengali-script character,
- ``other`` if it has neither (for example ``+`` or ``%``).

Digits in strict text are Bangla digits, so numbers count as ``bn``. A token
that mixes both scripts (rare, for example ``api-র``) counts as ``bn``.
"""

from __future__ import annotations

from typing import Literal

TokenLang = Literal["bn", "en", "other"]


def _is_bengali(ch: str) -> bool:
    return "ঀ" <= ch <= "৿"


def _is_latin_letter(ch: str) -> bool:
    return ("a" <= ch <= "z") or ("A" <= ch <= "Z") or ("À" <= ch <= "ɏ")


def token_lang(token: str) -> TokenLang:
    has_latin = False
    for ch in token:
        if _is_bengali(ch):
            return "bn"
        if _is_latin_letter(ch):
            has_latin = True
    return "en" if has_latin else "other"
