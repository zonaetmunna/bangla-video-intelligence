"""Normaliser tests: golden cases (shared format with Go) plus hand-written checks."""

from __future__ import annotations

import json
import unicodedata
from pathlib import Path

import pytest

from bvi_text import detect_lang, normalize, to_ascii_digits, to_bangla_digits

HERE = Path(__file__).parent
CONTRACTS = HERE.parents[4] / "contracts"


def _load(path: Path) -> list[dict[str, str]]:
    return json.loads(path.read_text(encoding="utf-8"))


LOCAL_CASES = _load(HERE / "cases.json")
SHARED_PATH = CONTRACTS / "normalize" / "cases.json"
SHARED_CASES = _load(SHARED_PATH) if SHARED_PATH.exists() else []


def test_local_cases_match_contract_schema() -> None:
    jsonschema = pytest.importorskip("jsonschema")
    schema = json.loads((CONTRACTS / "normalize" / "cases.schema.json").read_text("utf-8"))
    jsonschema.validate(LOCAL_CASES, schema)


@pytest.mark.parametrize("case", LOCAL_CASES + SHARED_CASES, ids=lambda c: c["id"])
def test_golden_case(case: dict[str, str]) -> None:
    assert normalize(case["input"], "display") == case["display"]
    assert normalize(case["input"], "strict") == case["strict"]


@pytest.mark.parametrize("case", LOCAL_CASES, ids=lambda c: c["id"])
@pytest.mark.parametrize("mode", ["display", "strict"])
def test_idempotent_and_nfc(case: dict[str, str], mode: str) -> None:
    once = normalize(case["input"], mode)  # type: ignore[arg-type]
    assert normalize(once, mode) == once  # type: ignore[arg-type]
    assert unicodedata.is_normalized("NFC", once)


def test_nukta_letters_unify_to_base_plus_nukta() -> None:
    assert normalize("য়") == "য়"
    assert normalize("য়") == "য়"
    assert normalize("ড়") == normalize("ড়")


def test_khanda_ta_sequence_becomes_one_char() -> None:
    assert normalize("উত্‍সব") == "উৎসব"


def test_display_keeps_zwnj_strict_removes_it() -> None:
    assert "‌" in normalize("ক‌ক", "display")
    assert "‌" not in normalize("ক‌ক", "strict")


def test_strict_removes_punctuation_and_maps_digits() -> None:
    assert normalize("Hello, World! 42।", "strict") == "hello world ৪২"


def test_unknown_mode_raises() -> None:
    with pytest.raises(ValueError):
        normalize("x", "loud")  # type: ignore[arg-type]


def test_digit_helpers_round_trip() -> None:
    assert to_bangla_digits("0123456789") == "০১২৩৪৫৬৭৮৯"
    assert to_ascii_digits("০১২৩৪৫৬৭৮৯") == "0123456789"


@pytest.mark.parametrize(
    ("text", "lang"),
    [
        ("আমি ভাত খাই", "bn"),
        ("for loop", "en"),
        ("আজ আমরা loop শিখব", "mixed"),
        ("১২৩ ...", "bn"),
    ],
)
def test_detect_lang(text: str, lang: str) -> None:
    assert detect_lang(text) == lang


def test_detect_lang_default_for_no_letters() -> None:
    assert detect_lang("123", default="en") == "en"
