from bvi_evals.paths import CONTRACTS_DIR, NORMALIZE_CASES, SCHEMAS_DIR


def test_contract_paths_exist() -> None:
    assert CONTRACTS_DIR.is_dir()
    assert (SCHEMAS_DIR / "transcript.schema.json").is_file()
    assert NORMALIZE_CASES.is_file()
