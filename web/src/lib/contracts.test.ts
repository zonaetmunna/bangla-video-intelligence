import { readFileSync } from "node:fs";
import { join } from "node:path";
import MiniSearch from "minisearch";
import { describe, expect, it } from "vitest";
import {
  schemaMajor,
  SUPPORTED_SCHEMA_MAJOR,
  type SearchDocument,
  type SearchIndex,
  type Transcript,
} from "./contracts";

const examples = join(__dirname, "..", "..", "..", "contracts", "examples");
const load = <T>(name: string): T =>
  JSON.parse(readFileSync(join(examples, name), "utf-8")) as T;

describe("contract examples", () => {
  it("transcript example has the supported schema version", () => {
    const t = load<Transcript>("transcript.bn.json");
    expect(schemaMajor(t.schema_version)).toBe(SUPPORTED_SCHEMA_MAJOR);
    expect(t.segments.length).toBeGreaterThan(0);
  });

  it("search index loads into MiniSearch", () => {
    const index = load<SearchIndex>("search-index.json");
    const mini = new MiniSearch<SearchDocument>({
      idField: "id",
      fields: index.minisearch?.fields ?? ["text_norm"],
      storeFields: index.minisearch?.storeFields ?? ["video_id", "start_s"],
    });
    mini.addAll(index.documents);
    const hits = mini.search("loop");
    expect(hits.length).toBeGreaterThan(0);
    expect(hits[0].video_id).toBe("demo-sample");
  });

  it("rejects a bad version string", () => {
    expect(() => schemaMajor("x")).toThrow();
  });
});
