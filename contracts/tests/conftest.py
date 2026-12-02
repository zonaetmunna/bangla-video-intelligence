"""Shared helpers for contract tests."""

from __future__ import annotations

import json
from pathlib import Path

import pytest
from jsonschema import Draft202012Validator
from referencing import Registry, Resource

CONTRACTS = Path(__file__).resolve().parent.parent
SCHEMAS = CONTRACTS / "schemas"
EXAMPLES = CONTRACTS / "examples"


def load_json(path: Path) -> object:
    return json.loads(path.read_text(encoding="utf-8"))


def _registry() -> Registry:
    """Register every schema under its file name and its $id, so relative $refs resolve."""
    registry: Registry = Registry()
    for path in SCHEMAS.glob("*.schema.json"):
        resource = Resource.from_contents(load_json(path))
        registry = registry.with_resource(path.name, resource)
        registry = registry.with_resource(resource.contents["$id"], resource)
    for path in (CONTRACTS / "normalize").glob("*.schema.json"):
        resource = Resource.from_contents(load_json(path))
        registry = registry.with_resource(resource.contents["$id"], resource)
    return registry


@pytest.fixture(scope="session")
def validator_for():
    registry = _registry()

    def make(schema_path: Path) -> Draft202012Validator:
        schema = load_json(schema_path)
        Draft202012Validator.check_schema(schema)
        return Draft202012Validator(schema, registry=registry)

    return make
