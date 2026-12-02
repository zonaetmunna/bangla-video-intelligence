"""Every example must match its schema, and pass the rules JSON Schema cannot express."""

from __future__ import annotations

from pathlib import Path

import pytest

from conftest import CONTRACTS, EXAMPLES, SCHEMAS, load_json

EXAMPLE_TO_SCHEMA = {
    "transcript.bn.json": "transcript.schema.json",
    "chapters.json": "chapters.schema.json",
    "quiz.json": "quiz.schema.json",
    "search-index.json": "search-index.schema.json",
    "job.json": "job.schema.json",
    "ask-examples.json": "ask-examples.schema.json",
    "bench.json": "bench.schema.json",
}


@pytest.mark.parametrize("schema_path", sorted(SCHEMAS.glob("*.schema.json")), ids=lambda p: p.name)
def test_schema_is_valid(schema_path: Path, validator_for) -> None:
    validator_for(schema_path)


@pytest.mark.parametrize(("example", "schema"), EXAMPLE_TO_SCHEMA.items())
def test_example_matches_schema(example: str, schema: str, validator_for) -> None:
    validator = validator_for(SCHEMAS / schema)
    errors = sorted(validator.iter_errors(load_json(EXAMPLES / example)), key=str)
    assert not errors, "\n".join(e.message for e in errors)


def test_every_example_has_a_schema() -> None:
    names = {p.name for p in EXAMPLES.glob("*.json")}
    assert names == set(EXAMPLE_TO_SCHEMA)


def test_transcript_segments_are_sorted_and_do_not_overlap() -> None:
    doc = load_json(EXAMPLES / "transcript.bn.json")
    segments = doc["segments"]
    for i, seg in enumerate(segments):
        assert seg["idx"] == i
        assert seg["end_s"] > seg["start_s"]
        assert seg["end_s"] <= doc["duration_s"]
        if i:
            assert seg["start_s"] >= segments[i - 1]["end_s"]


def test_chapters_are_sorted() -> None:
    chapters = load_json(EXAMPLES / "chapters.json")["chapters"]
    starts = [c["start_s"] for c in chapters]
    assert starts == sorted(starts)


def test_quiz_answer_index_is_in_range() -> None:
    for q in load_json(EXAMPLES / "quiz.json")["questions"]:
        assert 0 <= q["answer_idx"] < len(q["options"])


def test_search_index_vectors_point_to_chunks() -> None:
    index = load_json(EXAMPLES / "search-index.json")
    chunk_ids = {d["id"] for d in index["documents"] if d["kind"] == "chunk"}
    assert set(index["vectors"]["doc_ids"]) <= chunk_ids


def test_job_states_file_matches_schema_enums() -> None:
    states = load_json(CONTRACTS / "job-states.json")
    job_schema = load_json(SCHEMAS / "job.schema.json")["$defs"]
    assert set(states["job"]["transitions"]) == set(job_schema["JobState"]["enum"])
    assert set(states["step"]["transitions"]) == set(job_schema["StepState"]["enum"])
    assert set(states["pipeline_order"]) <= set(job_schema["StepName"]["enum"])
    for machine in ("job", "step"):
        transitions = states[machine]["transitions"]
        for targets in transitions.values():
            assert set(targets) <= set(transitions)
        for final in states[machine]["final"]:
            assert transitions[final] == []


def test_normalize_cases_match_schema(validator_for) -> None:
    validator = validator_for(CONTRACTS / "normalize" / "cases.schema.json")
    validator.validate(load_json(CONTRACTS / "normalize" / "cases.json"))


def test_placeholder_bench_has_no_numbers() -> None:
    bench = load_json(EXAMPLES / "bench.json")
    if bench["status"] == "placeholder":
        for row in bench["rows"]:
            for score in row["results"].values():
                assert score == {"wer": None, "cer": None}
