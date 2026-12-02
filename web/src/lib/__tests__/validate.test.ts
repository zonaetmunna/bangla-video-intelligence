import { describe, expect, it } from "vitest";
import { DataError, parseQuiz, parseTranscript } from "../validate";

describe("validate", () => {
  const transcript = {
    schema_version: "1.3",
    video_id: "v",
    language: "bn",
    version: 1,
    source: "asr",
    duration_s: 4,
    segments: [{ idx: 0, start_s: 0, end_s: 2, text: "x", lang: "bn", confidence: null }],
  };

  it("accepts a known MAJOR with a newer MINOR", () => {
    expect(parseTranscript(transcript).segments.length).toBe(1);
  });

  it("rejects an unknown MAJOR version", () => {
    expect(() => parseTranscript({ ...transcript, schema_version: "2.0" })).toThrow(DataError);
  });

  it("rejects broken spans and non-objects", () => {
    expect(() =>
      parseTranscript({ ...transcript, segments: [{ idx: 0, start_s: 2, end_s: 1, text: "x" }] }),
    ).toThrow(/start_s < end_s/);
    expect(() => parseTranscript([])).toThrow(/JSON object/);
  });

  it("rejects a quiz answer out of range", () => {
    expect(() =>
      parseQuiz({
        schema_version: "1.0",
        questions: [{ options: ["a", "b"], answer_idx: 2 }],
      }),
    ).toThrow(/answer_idx/);
  });
});
