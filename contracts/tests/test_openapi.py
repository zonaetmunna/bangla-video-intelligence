"""Both OpenAPI files must be valid OpenAPI 3.1, including external $refs to the schemas."""

from __future__ import annotations

from pathlib import Path

import pytest
import yaml
from openapi_spec_validator import validate
from openapi_spec_validator.readers import read_from_filename

from conftest import CONTRACTS

SPECS = sorted((CONTRACTS / "openapi").glob("*.yaml"))


@pytest.mark.parametrize("spec_path", SPECS, ids=lambda p: p.name)
def test_openapi_is_valid(spec_path: Path) -> None:
    spec, base_uri = read_from_filename(str(spec_path))
    validate(spec, base_uri=base_uri)


@pytest.mark.parametrize("spec_path", SPECS, ids=lambda p: p.name)
def test_operation_ids_are_unique(spec_path: Path) -> None:
    spec = yaml.safe_load(spec_path.read_text(encoding="utf-8"))
    ids = [
        op["operationId"]
        for item in spec["paths"].values()
        for method, op in item.items()
        if isinstance(op, dict) and "operationId" in op
    ]
    assert len(ids) == len(set(ids))


def test_inference_has_required_endpoints() -> None:
    spec = yaml.safe_load((CONTRACTS / "openapi" / "inference.yaml").read_text(encoding="utf-8"))
    assert {"/health", "/asr", "/embed"} <= set(spec["paths"])
