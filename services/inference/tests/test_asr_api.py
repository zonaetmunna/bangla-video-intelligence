"""POST /asr with the fake model: uploads, URLs, options and errors."""

from __future__ import annotations

import dataclasses
from collections.abc import Callable
from pathlib import Path

import httpx
import pytest
from conftest import make_client, segment_validator
from fastapi.testclient import TestClient

from app.config import Settings


def _upload(client: TestClient, path: Path, **fields: str) -> httpx.Response:
    with path.open("rb") as fh:
        return client.post("/asr", files={"file": ("a.wav", fh, "audio/wav")}, data=fields)


def test_fake_model_follows_the_contract(client: TestClient, make_wav: Callable[..., Path]) -> None:
    response = _upload(client, make_wav(12.0))
    assert response.status_code == 200, response.text
    body = response.json()
    assert body["model"] == "fake"
    assert body["language"] == "bn"
    assert body["duration_s"] == 12.0
    assert body["rtf"] >= 0 and body["processing_s"] >= 0
    spans = [(s["start_s"], s["end_s"]) for s in body["segments"]]
    assert spans == [(0.0, 5.0), (5.0, 10.0), (10.0, 12.0)]
    texts = [s["text"] for s in body["segments"]]
    assert texts == ["নমুনা বাক্য 1", "নমুনা বাক্য 2", "নমুনা বাক্য 3"]
    assert body["segments"][0]["text_norm"] == "নমুনা বাক্য ১"
    assert [s["idx"] for s in body["segments"]] == [0, 1, 2]
    validator = segment_validator()
    for segment in body["segments"]:
        validator.validate(segment)
        assert segment["confidence"] == 1.0 and segment["lang"] == "bn"


def test_offset_is_added_to_every_time(client: TestClient, make_wav: Callable[..., Path]) -> None:
    body = _upload(client, make_wav(6.0), offset_s="30").json()
    assert [(s["start_s"], s["end_s"]) for s in body["segments"]] == [(30.0, 35.0), (35.0, 36.0)]


def test_stereo_44k_wav_is_accepted(client: TestClient, make_wav: Callable[..., Path]) -> None:
    body = _upload(client, make_wav(3.0, rate=44_100, channels=2)).json()
    assert body["duration_s"] == 3.0


def test_empty_form_values_use_defaults(client: TestClient, make_wav: Callable[..., Path]) -> None:
    response = _upload(client, make_wav(1.0), model="", beam_size="")
    assert response.status_code == 200


def test_url_input(settings: Settings, make_wav: Callable[..., Path]) -> None:
    audio = make_wav(7.0).read_bytes()

    def handler(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/ok.wav":
            return httpx.Response(200, content=audio)
        return httpx.Response(404)

    client = make_client(settings, http_transport=httpx.MockTransport(handler))
    ok = client.post("/asr", json={"audio_url": "http://minio:9000/ok.wav", "model": "fake"})
    assert ok.status_code == 200, ok.text
    assert len(ok.json()["segments"]) == 2

    missing = client.post("/asr", json={"audio_url": "http://minio:9000/missing.wav"})
    assert missing.status_code == 503
    assert missing.json()["code"] == "upstream_error"


def test_url_host_allow_list(settings: Settings) -> None:
    locked = dataclasses.replace(settings, url_allowed_hosts=("minio",))
    client = make_client(locked, http_transport=httpx.MockTransport(lambda r: httpx.Response(200)))
    response = client.post("/asr", json={"audio_url": "http://evil.example/a.wav"})
    assert response.status_code == 400
    assert "not allowed" in response.json()["detail"]


@pytest.mark.parametrize("url", ["file:///etc/passwd", "ftp://x/a.wav", "not a url"])
def test_url_must_be_http(client: TestClient, url: str) -> None:
    response = client.post("/asr", json={"audio_url": url})
    assert response.status_code == 400
    assert response.json()["code"] == "invalid_input"


def _assert_problem(response: httpx.Response, status: int, code: str) -> None:
    assert response.status_code == status, response.text
    assert response.headers["content-type"].startswith("application/problem+json")
    body = response.json()
    assert body["status"] == status and body["code"] == code and body["title"]


def test_unknown_model_is_400(client: TestClient, make_wav: Callable[..., Path]) -> None:
    _assert_problem(_upload(client, make_wav(1.0), model="nope"), 400, "invalid_input")


def test_bad_option_is_400(client: TestClient, make_wav: Callable[..., Path]) -> None:
    _assert_problem(_upload(client, make_wav(1.0), beam_size="99"), 400, "invalid_input")
    _assert_problem(_upload(client, make_wav(1.0), language="fr"), 400, "invalid_input")


def test_missing_file_is_400(client: TestClient) -> None:
    _assert_problem(
        client.post("/asr", data={"model": "fake"}, files={"x": ("x", b"1")}), 400, "invalid_input"
    )


def test_json_without_url_is_400(client: TestClient) -> None:
    _assert_problem(client.post("/asr", json={"model": "fake"}), 400, "invalid_input")


def test_garbage_audio_is_415(client: TestClient, tmp_path: Path) -> None:
    junk = tmp_path / "junk.bin"
    junk.write_bytes(b"this is not audio" * 100)
    _assert_problem(_upload(client, junk), 415, "unsupported_media")


def test_wrong_content_type_is_415(client: TestClient) -> None:
    response = client.post("/asr", content=b"abc", headers={"content-type": "text/plain"})
    _assert_problem(response, 415, "unsupported_media")


def test_too_large_upload_is_413(settings: Settings, make_wav: Callable[..., Path]) -> None:
    tiny = dataclasses.replace(settings, max_upload_bytes=10_000)
    response = _upload(make_client(tiny), make_wav(2.0))
    _assert_problem(response, 413, "payload_too_large")


def test_real_model_without_download_is_503(
    client: TestClient, make_wav: Callable[..., Path]
) -> None:
    """A Whisper model that is not on disk fails cleanly (downloads are off in tests)."""
    response = _upload(client, make_wav(1.0), model="tiny")
    _assert_problem(response, 503, "model_unavailable")
