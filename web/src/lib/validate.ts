/**
 * Small runtime checks for the artifact files. They are not a full JSON Schema check
 * (that is done in contracts/tests); they catch a wrong file or an unknown MAJOR version
 * early, with a clear message, before the UI tries to render it.
 */
import {
  schemaMajor,
  SUPPORTED_SCHEMA_MAJOR,
  type AskExamples,
  type AskResponse,
  type BenchTable,
  type Chapters,
  type Quiz,
  type SearchIndex,
  type Transcript,
} from "./contracts";

export class DataError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "DataError";
  }
}

type Obj = Record<string, unknown>;

function isObj(v: unknown): v is Obj {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function requireObj(v: unknown, what: string): Obj {
  if (!isObj(v)) throw new DataError(`${what}: expected a JSON object`);
  return v;
}

function requireArray(o: Obj, key: string, what: string): unknown[] {
  const v = o[key];
  if (!Array.isArray(v)) throw new DataError(`${what}: "${key}" must be an array`);
  return v;
}

function requireVersion(o: Obj, what: string): void {
  const v = o.schema_version;
  if (typeof v !== "string") throw new DataError(`${what}: missing schema_version`);
  let major: number;
  try {
    major = schemaMajor(v);
  } catch {
    throw new DataError(`${what}: bad schema_version "${v}"`);
  }
  if (major !== SUPPORTED_SCHEMA_MAJOR) {
    throw new DataError(
      `${what}: schema_version ${v} is not supported (this app reads ${SUPPORTED_SCHEMA_MAJOR}.x)`,
    );
  }
}

function requireSpans(items: unknown[], what: string): void {
  items.forEach((item, i) => {
    const o = requireObj(item, `${what}[${i}]`);
    if (typeof o.start_s !== "number" || typeof o.end_s !== "number" || o.end_s <= o.start_s) {
      throw new DataError(`${what}[${i}]: needs numbers start_s < end_s`);
    }
  });
}

export function parseTranscript(v: unknown): Transcript {
  const o = requireObj(v, "transcript");
  requireVersion(o, "transcript");
  const segments = requireArray(o, "segments", "transcript");
  requireSpans(segments, "transcript.segments");
  segments.forEach((s, i) => {
    if (typeof (s as Obj).text !== "string") {
      throw new DataError(`transcript.segments[${i}]: text must be a string`);
    }
  });
  return o as unknown as Transcript;
}

export function parseChapters(v: unknown): Chapters {
  const o = requireObj(v, "chapters");
  requireVersion(o, "chapters");
  requireSpans(requireArray(o, "chapters", "chapters"), "chapters.chapters");
  return o as unknown as Chapters;
}

export function parseQuiz(v: unknown): Quiz {
  const o = requireObj(v, "quiz");
  requireVersion(o, "quiz");
  requireArray(o, "questions", "quiz").forEach((q, i) => {
    const qo = requireObj(q, `quiz.questions[${i}]`);
    const options = qo.options;
    if (!Array.isArray(options) || options.length < 2) {
      throw new DataError(`quiz.questions[${i}]: needs 2 or more options`);
    }
    if (typeof qo.answer_idx !== "number" || qo.answer_idx < 0 || qo.answer_idx >= options.length) {
      throw new DataError(`quiz.questions[${i}]: answer_idx is out of range`);
    }
  });
  return o as unknown as Quiz;
}

export function parseSearchIndex(v: unknown): SearchIndex {
  const o = requireObj(v, "search-index");
  requireVersion(o, "search-index");
  requireArray(o, "videos", "search-index");
  requireArray(o, "documents", "search-index");
  return o as unknown as SearchIndex;
}

export function parseAskResponse(v: unknown): AskResponse {
  const o = requireObj(v, "ask response");
  if (typeof o.answer !== "string") throw new DataError("ask response: answer must be a string");
  if (typeof o.not_found !== "boolean") throw new DataError("ask response: not_found must be a boolean");
  requireSpans(requireArray(o, "citations", "ask response"), "ask response.citations");
  return o as unknown as AskResponse;
}

export function parseAskExamples(v: unknown): AskExamples {
  const o = requireObj(v, "ask-examples");
  requireVersion(o, "ask-examples");
  requireArray(o, "examples", "ask-examples").forEach((e, i) => {
    parseAskResponse(requireObj(e, `ask-examples[${i}]`).response);
  });
  return o as unknown as AskExamples;
}

export function parseBenchTable(v: unknown): BenchTable {
  const o = requireObj(v, "bench");
  requireVersion(o, "bench");
  requireArray(o, "datasets", "bench");
  requireArray(o, "rows", "bench");
  return o as unknown as BenchTable;
}
