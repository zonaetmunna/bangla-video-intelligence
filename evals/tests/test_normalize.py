import json
import unicodedata

import jsonschema
import pytest

from bvi_evals.normalize import normalize, normalize_display, normalize_strict
from bvi_evals.paths import CONTRACTS_DIR, NORMALIZE_CASES

LOCAL_CASES = __import__("pathlib").Path(__file__).parent / "fixtures" / "normalize" / "cases.json"


def _cases(path):
    return json.loads(path.read_text(encoding="utf-8"))


ALL_CASES = _cases(LOCAL_CASES) + _cases(NORMALIZE_CASES)


def test_local_cases_match_contract_schema() -> None:
    schema = json.loads((CONTRACTS_DIR / "normalize" / "cases.schema.json").read_text())
    jsonschema.validate(_cases(LOCAL_CASES), schema)
    assert len(_cases(LOCAL_CASES)) >= 40


@pytest.mark.parametrize("case", ALL_CASES, ids=lambda c: c["id"])
def test_golden_case(case: dict) -> None:
    assert normalize(case["input"], "display") == case["display"]
    assert normalize(case["input"], "strict") == case["strict"]


@pytest.mark.parametrize("case", ALL_CASES, ids=lambda c: c["id"])
def test_idempotent_and_nfc(case: dict) -> None:
    for fn in (normalize_display, normalize_strict):
        once = fn(case["input"])
        assert fn(once) == once
        assert unicodedata.is_normalized("NFC", once)


def test_strict_is_stricter_than_display() -> None:
    text = "আমি  Function-টা ৩ বার, কল করলাম।"
    assert normalize_strict(normalize_display(text)) == normalize_strict(text)


def test_unknown_mode() -> None:
    with pytest.raises(ValueError):
        normalize("x", "loose")  # type: ignore[arg-type]
