from fastapi.testclient import TestClient

from app.main import FAKE_ASR_MODEL, FAKE_EMBED_MODEL


def test_health_lists_fake_models(client: TestClient) -> None:
    response = client.get("/health")
    assert response.status_code == 200
    body = response.json()
    assert body["status"] == "ok"
    assert body["device"] == "cpu"
    assert FAKE_ASR_MODEL in body["asr_models"]
    assert FAKE_EMBED_MODEL in body["embed_models"]
    assert isinstance(body["ffmpeg"], bool)


def test_unknown_route_is_problem_json(client: TestClient) -> None:
    response = client.get("/nope")
    assert response.status_code == 404
    assert response.headers["content-type"].startswith("application/problem+json")
    assert response.json()["code"] == "not_found"


def test_vad_is_not_implemented_yet(client: TestClient) -> None:
    response = client.post("/vad", json={"audio_url": "http://x/a.wav"})
    assert response.status_code == 501
    assert response.json()["code"] == "not_implemented"
