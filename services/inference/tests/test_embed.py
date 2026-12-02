"""POST /embed and the fake-hash-64 embedder."""

from __future__ import annotations

import importlib.util
import json
import math

import pytest
from conftest import CONTRACTS
from fastapi.testclient import TestClient

from app.embed.fake_hash import fake_hash_vector
from app.embed.sentence_transformers_backend import e5_prefix

GOLDEN = json.loads((CONTRACTS / "fakes" / "fake-hash-64.json").read_text("utf-8"))


@pytest.mark.parametrize("case", GOLDEN["cases"], ids=lambda c: repr(c["text"][:10]))
def test_fake_vectors_match_contract_golden(case: dict[str, object]) -> None:
    vec = fake_hash_vector(str(case["text"]))
    assert len(vec) == GOLDEN["dim"]
    assert [round(v, 6) for v in vec[:8]] == case["first8"]
    assert math.isclose(sum(v * v for v in vec), 1.0, rel_tol=1e-9)


def test_embed_endpoint(client: TestClient) -> None:
    texts = [c["text"] for c in GOLDEN["cases"]]
    response = client.post("/embed", json={"texts": texts})
    assert response.status_code == 200, response.text
    body = response.json()
    assert body["model"] == "fake-hash-64" and body["dim"] == 64
    assert len(body["vectors"]) == len(texts)
    for vec, case in zip(body["vectors"], GOLDEN["cases"], strict=True):
        assert [round(v, 6) for v in vec[:8]] == case["first8"]


def test_fake_ignores_kind_and_can_skip_normalising(client: TestClient) -> None:
    q = client.post("/embed", json={"texts": ["loop"], "kind": "query"}).json()["vectors"][0]
    p = client.post("/embed", json={"texts": ["loop"], "kind": "passage"}).json()["vectors"][0]
    assert q == p
    raw = client.post("/embed", json={"texts": ["loop"], "normalize": False}).json()["vectors"][0]
    assert all(-1.0 <= v <= 1.0 for v in raw)
    assert sum(v * v for v in raw) > 1.0


@pytest.mark.parametrize(
    "body",
    [
        {"texts": []},
        {"texts": ["x"] * 129},
        {"texts": ["x"], "kind": "document"},
        {"texts": ["x"], "model": "nope"},
        {},
    ],
)
def test_bad_requests_are_400(client: TestClient, body: dict[str, object]) -> None:
    response = client.post("/embed", json=body)
    assert response.status_code == 400, response.text
    assert response.json()["code"] == "invalid_input"


def test_max_batch_is_accepted(client: TestClient) -> None:
    response = client.post("/embed", json={"texts": [str(i) for i in range(128)]})
    assert response.status_code == 200


@pytest.mark.skipif(
    importlib.util.find_spec("sentence_transformers") is not None,
    reason="sentence-transformers is installed; this test checks the missing-package path",
)
def test_real_model_without_package_is_503(client: TestClient) -> None:
    response = client.post("/embed", json={"texts": ["x"], "model": "BAAI/bge-m3"})
    assert response.status_code == 503
    assert response.json()["code"] == "model_unavailable"


def test_e5_prefix() -> None:
    assert e5_prefix("intfloat/multilingual-e5-small", "query") == "query: "
    assert e5_prefix("intfloat/multilingual-e5-small", "passage") == "passage: "
    assert e5_prefix("BAAI/bge-m3", "query") == ""
