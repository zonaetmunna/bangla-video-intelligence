import hashlib
import json
from pathlib import Path

import httpx
import pytest

from bvi_evals.llm.base import LLMError
from bvi_evals.llm.factory import make_provider, with_cache
from bvi_evals.llm.providers import FakeProvider, OpenAICompatibleProvider, ScriptedProvider
from bvi_evals.llm.replay import CachedProvider, ReplayMissError, canonical_json, replay_key
from bvi_evals.rag.judge import (
    FAITHFULNESS_PROMPT_VERSION,
    FakeJudge,
    JudgeError,
    JudgeInput,
    LLMJudge,
    build_messages,
    parse_verdict,
    split_claims,
)

MSGS = [{"role": "user", "content": "প্রশ্ন"}]
GOOD_REPLY = '{"claims": [{"claim": "a", "supported": true}, {"claim": "b", "supported": false}]}'
REPLAY_DIR = Path(__file__).parent / "fixtures" / "llm-replay"


def test_fake_provider_is_deterministic() -> None:
    p = FakeProvider()
    assert p.complete(MSGS) == p.complete(MSGS)
    assert p.complete(MSGS).startswith("[fake] ")
    assert FakeProvider(responder=lambda m: "ok").complete(MSGS) == "ok"


def test_replay_key_follows_contract() -> None:
    raw = (
        "groq"
        + "m"
        + "v1"
        + json.dumps(MSGS, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    )
    assert replay_key("groq", "m", "v1", MSGS) == hashlib.sha256(raw.encode()).hexdigest()
    assert canonical_json(MSGS) == '[{"content":"প্রশ্ন","role":"user"}]'


def test_record_then_replay(tmp_path: Path) -> None:
    inner = ScriptedProvider(["first answer"], name="groq", model="m")
    rec = CachedProvider(inner, tmp_path, "record")
    assert rec.complete(MSGS, prompt_version="v1") == "first answer"
    files = list(tmp_path.glob("*.json"))
    assert len(files) == 1
    body = json.loads(files[0].read_text(encoding="utf-8"))
    assert set(body) == {
        "key",
        "provider",
        "model",
        "prompt_version",
        "request",
        "response",
        "created_at",
    }

    # Replay never calls the inner provider (it has no answers left).
    rep = CachedProvider(ScriptedProvider([], name="groq", model="m"), tmp_path, "replay")
    assert rep.complete(MSGS, prompt_version="v1") == "first answer"
    with pytest.raises(ReplayMissError):
        rep.complete(MSGS, prompt_version="v2")


def test_auto_and_off_modes(tmp_path: Path) -> None:
    inner = ScriptedProvider(["a"], name="x", model="m")
    auto = CachedProvider(inner, tmp_path, "auto")
    assert auto.complete(MSGS) == "a"
    assert auto.complete(MSGS) == "a"  # second call comes from the cache
    assert (auto.hits, auto.misses) == (1, 1)
    off = CachedProvider(ScriptedProvider(["b"], name="y", model="m"), tmp_path / "off", "off")
    assert off.complete(MSGS) == "b"
    assert not (tmp_path / "off").exists()
    with pytest.raises(ValueError):
        CachedProvider(inner, tmp_path, "sometimes")  # type: ignore[arg-type]


def _client(handler) -> httpx.Client:  # noqa: ANN001
    return httpx.Client(base_url="http://llm", transport=httpx.MockTransport(handler))


def test_openai_compatible_success_and_retry() -> None:
    calls = {"n": 0}

    def handler(req: httpx.Request) -> httpx.Response:
        calls["n"] += 1
        assert req.url.path == "/chat/completions"
        if calls["n"] == 1:
            return httpx.Response(429, text="slow down")
        body = json.loads(req.content)
        assert body["model"] == "m" and body["temperature"] == 0.0
        return httpx.Response(200, json={"choices": [{"message": {"content": "hi"}}]})

    sleeps: list[float] = []
    p = OpenAICompatibleProvider(
        "groq", "m", base_url="http://llm", client=_client(handler), sleep=sleeps.append
    )
    assert p.complete(MSGS) == "hi"
    assert calls["n"] == 2 and sleeps == [2.0]


def test_openai_compatible_no_retry_on_400() -> None:
    calls = {"n": 0}

    def handler(req: httpx.Request) -> httpx.Response:
        calls["n"] += 1
        return httpx.Response(400, text="bad")

    p = OpenAICompatibleProvider("ollama", "m", client=_client(handler), sleep=lambda s: None)
    with pytest.raises(LLMError, match="HTTP 400"):
        p.complete(MSGS)
    assert calls["n"] == 1


def test_factory() -> None:
    assert make_provider(env={}).name == "fake"
    p = make_provider(env={"LLM_PROVIDER": "ollama"})
    assert (p.name, p.model) == ("ollama", "qwen3:4b-instruct")
    with pytest.raises(LLMError, match="API key"):
        make_provider("groq", env={})
    assert make_provider("groq", env={"GROQ_API_KEY": "k"}).name == "groq"
    with pytest.raises(LLMError, match="base URL"):
        make_provider("openai_compatible", model="m", env={})
    with pytest.raises(LLMError, match="unknown"):
        make_provider("paid-api", env={})
    assert isinstance(with_cache(FakeProvider(), "replay", REPLAY_DIR), CachedProvider)


def test_split_claims() -> None:
    assert split_claims("প্রথম কথা [1]। দ্বিতীয় কথা [2]।") == ["প্রথম কথা ।", "দ্বিতীয় কথা ।"]
    assert split_claims("One. Two?\nThree") == ["One.", "Two?", "Three"]
    assert split_claims("[1].") == []


def test_fake_judge() -> None:
    inp = JudgeInput("q", "Loops repeat code. Python was made in 1991.", ("loops repeat code",))
    v = FakeJudge().judge(inp)
    assert [c.supported for c in v.claims] == [True, False]
    assert v.score == 0.5
    assert FakeJudge().judge(JudgeInput("q", "", ())).score == 1.0
    with pytest.raises(ValueError):
        FakeJudge(min_overlap=0)


@pytest.mark.parametrize(
    "reply",
    [
        GOOD_REPLY,
        "```json\n" + GOOD_REPLY.replace("true", '"yes"').replace("false", '"no"') + "\n```",
        "Sure! " + GOOD_REPLY + " Done.",
    ],
)
def test_parse_verdict(reply: str) -> None:
    v = parse_verdict(reply, "j")
    assert [c.supported for c in v.claims] == [True, False]


@pytest.mark.parametrize(
    "reply", ["no json here", "{bad json}", '{"verdict": 1}', '{"claims": [{"claim": "x"}]}']
)
def test_parse_verdict_errors(reply: str) -> None:
    with pytest.raises(JudgeError):
        parse_verdict(reply, "j")


def test_llm_judge_with_scripted_provider() -> None:
    provider = ScriptedProvider(['{"claims": [{"claim": "x", "supported": true}]}'])
    judge = LLMJudge(provider)
    v = judge.judge(JudgeInput("q", "x", ("x",)))
    assert v.score == 1.0
    assert judge.id == f"scripted/scripted@{FAITHFULNESS_PROMPT_VERSION}"
    assert "[1] x" in provider.calls[0][1]["content"]
    with pytest.raises(JudgeError):
        judge.judge(JudgeInput("q", "x", ()))  # scripted provider is now empty


def test_llm_judge_replays_committed_fixture() -> None:
    """A recorded judge answer in tests/fixtures/llm-replay is replayed with no network."""
    inp = JudgeInput(
        "What does a loop do?", "A loop repeats code [1].", ("a for loop repeats code",)
    )
    provider = CachedProvider(
        ScriptedProvider([], name="groq", model="llama-3.3-70b-versatile"), REPLAY_DIR, "replay"
    )
    v = LLMJudge(provider).judge(inp)
    assert v.score == 1.0
    assert build_messages(inp)[0]["role"] == "system"
