import { describe, expect, it } from "vitest";
import type { SearchDocument } from "../contracts";
import { normalizeForSearch } from "../normalize";
import { buildSegmentSearch, highlightParts, searchSegments } from "../search";

function seg(idx: number, text: string, video_id = "v1"): SearchDocument {
  return {
    id: `${video_id}:s${idx}`,
    video_id,
    kind: "segment",
    start_s: idx * 5,
    end_s: idx * 5 + 4,
    text,
    text_norm: normalizeForSearch(text),
    lang: "mixed",
  };
}

const docs: SearchDocument[] = [
  seg(0, "আজকের ক্লাসে আমরা Python এর for loop শিখব।"),
  seg(1, "range(5) শূন্য থেকে চার পর্যন্ত সংখ্যা দেয়।"),
  seg(2, "break দিলে loop সাথে সাথে থেমে যায়।"),
  seg(0, "অন্য ভিডিওর loop লাইন।", "v2"),
  { ...seg(9, "chunk text loop"), id: "v1:c0", kind: "chunk" },
];

describe("normalizeForSearch", () => {
  it("removes punctuation, the danda and joiners, and lowercases Latin", () => {
    expect(normalizeForSearch("  Range(5) শূন্য।  ")).toBe("range 5 শূন্য");
    expect(normalizeForSearch("র‍্যাব")).toBe("র্যাব");
    expect(normalizeForSearch("!!!")).toBe("");
  });
});

describe("segment search", () => {
  const mini = buildSegmentSearch(docs, { videoId: "v1" });

  it("indexes only segments of the chosen video", () => {
    expect(mini.documentCount).toBe(3);
  });

  it("finds English words inside Bangla lines", () => {
    const hits = searchSegments(mini, "LOOP");
    expect(hits.map((h) => h.id).sort()).toEqual(["v1:s0", "v1:s2"]);
    expect(hits[0].text).toContain("loop");
  });

  it("finds Bangla words, with punctuation in the query", () => {
    const hits = searchSegments(mini, "শূন্য।");
    expect(hits[0]?.id).toBe("v1:s1");
    expect(hits[0].start_s).toBe(5);
  });

  it("matches a prefix", () => {
    expect(searchSegments(mini, "pyth")[0]?.id).toBe("v1:s0");
  });

  it("falls back to OR when not all words match", () => {
    const hits = searchSegments(mini, "break nothinghere");
    expect(hits[0]?.id).toBe("v1:s2");
  });

  it("returns nothing for an empty query", () => {
    expect(searchSegments(mini, " । ")).toEqual([]);
  });

  it("searches all videos when no video is given", () => {
    expect(buildSegmentSearch(docs).documentCount).toBe(4);
  });
});

describe("highlightParts", () => {
  it("marks matching words and keeps the text", () => {
    const parts = highlightParts("break দিলে loop থামে।", ["loop"]);
    expect(parts.map((p) => p.text).join("")).toBe("break দিলে loop থামে।");
    expect(parts.filter((p) => p.match).map((p) => p.text)).toEqual(["loop"]);
  });
  it("returns one part when there are no terms", () => {
    expect(highlightParts("abc", [])).toEqual([{ text: "abc", match: false }]);
  });
});
