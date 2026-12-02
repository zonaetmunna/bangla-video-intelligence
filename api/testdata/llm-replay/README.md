# Recorded LLM answers

Recorded answers for tests and CI live here (CONTRACTS.md section 10). One JSON file per call.
The file name is the replay key:

```
sha256(provider + model + prompt_version + canonical JSON of the messages)
```

Make recordings once with a free provider, then commit them:

```bash
LLM_PROVIDER=ollama LLM_REPLAY_MODE=record LLM_REPLAY_DIR=testdata/llm-replay go run ./cmd/worker
```

In `replay` mode a missing file is an error, never a network call. Unit tests do not need any
file here: they use the fake provider.
