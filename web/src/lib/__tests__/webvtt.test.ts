import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { checkVtt, escapeVttText, formatVttTime, segmentsToVtt, wrapCueText } from "../webvtt";

const root = join(__dirname, "..", "..", "..", "..");

describe("webvtt writer", () => {
  it("formats times", () => {
    expect(formatVttTime(0)).toBe("00:00:00.000");
    expect(formatVttTime(83.4)).toBe("00:01:23.400");
    expect(formatVttTime(3723.0005)).toBe("01:02:03.001");
  });

  it("escapes markup characters", () => {
    expect(escapeVttText("a < b & c > d")).toBe("a &lt; b &amp; c &gt; d");
  });

  it("wraps at spaces only", () => {
    const lines = wrapCueText("এটি একটি নমুনা (SAMPLE) লেকচার, আসল ক্লাস নয়।");
    expect(lines.length).toBe(2);
    lines.forEach((l) => expect(l.length).toBeLessThanOrEqual(42));
    expect(lines.join(" ")).toBe("এটি একটি নমুনা (SAMPLE) লেকচার, আসল ক্লাস নয়।");
  });

  it("writes a file that passes the contract checks", () => {
    const vtt = segmentsToVtt(
      [
        { idx: 0, start_s: 0, end_s: 3.2, text: "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব।" },
        { idx: 1, start_s: 3.4, end_s: 7.9, text: "প্রথমে দেখি for loop কীভাবে কাজ করে।" },
      ],
      { mpegtsMap: 0 },
    );
    expect(vtt.startsWith("WEBVTT\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n")).toBe(true);
    expect(checkVtt(vtt)).toEqual([]);
  });

  it("refuses cues that break the rules", () => {
    expect(() => segmentsToVtt([{ idx: 0, start_s: 0, end_s: 9, text: "too long" }])).toThrow(/lasts/);
    expect(() => segmentsToVtt([{ idx: 0, start_s: 0, end_s: 0.5, text: "short" }])).toThrow(/lasts/);
    expect(() =>
      segmentsToVtt([
        { idx: 0, start_s: 0, end_s: 3, text: "a" },
        { idx: 1, start_s: 2, end_s: 4, text: "b" },
      ]),
    ).toThrow(/overlaps/);
    expect(() => segmentsToVtt([{ idx: 0, start_s: 0, end_s: 3, text: "word ".repeat(30) }])).toThrow(/lines/);
  });

  it("the checker finds problems", () => {
    expect(checkVtt("WEBVTT\n\n1\n00:00:00.000 --> 00:00:02.000\nx")).toContain("cue 0: id must be the segment idx");
    expect(checkVtt("nope")).toContain("first line must be WEBVTT");
  });

  it("the contract example passes the same checks", () => {
    const text = readFileSync(join(root, "contracts", "subtitles", "example.bn.vtt"), "utf-8");
    expect(checkVtt(text)).toEqual([]);
  });
});
