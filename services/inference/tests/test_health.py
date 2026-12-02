from fastapi.testclient import TestClient

from app.main import FAKE_ASR_MODEL, FAKE_EMBED_MODEL, app


def test_health_lists_fake_models() -> None:
    response = TestClient(app).get("/health")
    assert response.status_code == 200
    body = response.json()
    assert body["status"] == "ok"
    assert FAKE_ASR_MODEL in body["asr_models"]
    assert FAKE_EMBED_MODEL in body["embed_models"]
    assert isinstance(body["ffmpeg"], bool)
