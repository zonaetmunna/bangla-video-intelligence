/**
 * The SAMPLE dataset in public/demo/ must follow the contracts, or the demo shows broken data.
 * (Full JSON Schema checks run in Python; these are the rules the UI depends on.)
 */
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { parseVectors } from "../vectors";
import {
  parseAskExamples,
  parseBenchTable,
  parseChapters,
  parseQuiz,
  parseSearchIndex,
  parseTranscript,
} from "../validate";
import { checkVtt } from "../webvtt";

// BVI_DEMO_DIR lets scripts/smoke.sh check an exported bundle with the same rules.
const demo = process.env.BVI_DEMO_DIR || join(__dirname, "..", "..", "..", "public", "demo");
const read = (p: string) => readFileSync(join(demo, p), "utf-8");
const json = (p: string): unknown => JSON.parse(read(p));

describe("SAMPLE demo data", () => {
  const index = parseSearchIndex(json("search-index.json"));

  it("every video is clearly marked SAMPLE until real lectures replace it", () => {
    for (const v of index.videos.filter((v) => v.video_id === "demo-sample")) {
      expect(v.title).toMatch(/SAMPLE/);
      expect(v.attribution).toMatch(/SAMPLE/);
    }
  });

  it("each video folder has valid files", () => {
    for (const { video_id } of index.videos) {
      const bn = parseTranscript(json(`${video_id}/transcript.bn.json`));
      expect(bn.video_id).toBe(video_id);
      bn.segments.forEach((s, i) => {
        expect(s.idx).toBe(i);
        if (i > 0) expect(s.start_s).toBeGreaterThanOrEqual(bn.segments[i - 1].end_s);
      });
      const chapters = parseChapters(json(`${video_id}/chapters.json`));
      const starts = new Set(bn.segments.map((s) => s.start_s));
      chapters.chapters.forEach((c) => expect(starts.has(c.start_s)).toBe(true));
      parseQuiz(json(`${video_id}/quiz.json`));
      if (existsSync(join(demo, video_id, "ask-examples.json"))) {
        parseAskExamples(json(`${video_id}/ask-examples.json`));
      }
      for (const lang of ["bn", "en"]) {
        const vtt = join(video_id, "subtitles", `${lang}.vtt`);
        if (existsSync(join(demo, vtt))) expect(checkVtt(read(vtt))).toEqual([]);
      }
    }
  });

  it("documents use the contract id format", () => {
    for (const d of index.documents) {
      expect(d.id).toMatch(d.kind === "segment" ? /^[^:]+:s\d+$/ : /^[^:]+:c\d+$/);
    }
  });

  it("vectors.bin matches its metadata", () => {
    if (!index.vectors) return;
    const buf = readFileSync(join(demo, index.vectors.file));
    const table = parseVectors(buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength), index.vectors);
    const ids = new Set(index.documents.map((d) => d.id));
    table.docIds.forEach((id) => expect(ids.has(id)).toBe(true));
  });

  it("bench table is readable", () => {
    if (!existsSync(join(demo, "bench.json"))) return; // optional; the exporter does not write it
    const bench = parseBenchTable(json("bench.json"));
    expect(bench.rows.length).toBeGreaterThan(0);
  });
});
