import { describe, expect, it } from "vitest";
import { findActiveIndex, formatTime, parseTimeParam, spokenTime } from "../time";

const spans = [
  { start_s: 0, end_s: 3.2 },
  { start_s: 3.4, end_s: 7.9 },
  { start_s: 8.1, end_s: 12.5 },
];

describe("formatTime", () => {
  it("formats minutes and hours", () => {
    expect(formatTime(0)).toBe("0:00");
    expect(formatTime(83.9)).toBe("1:23");
    expect(formatTime(3723)).toBe("1:02:03");
  });
  it("is safe for bad input", () => {
    expect(formatTime(-5)).toBe("0:00");
    expect(formatTime(Number.NaN)).toBe("0:00");
  });
  it("has a spoken form", () => {
    expect(spokenTime(61)).toBe("1 minute 1 second");
    expect(spokenTime(5)).toBe("5 seconds");
  });
});

describe("findActiveIndex", () => {
  it("finds the line that is playing", () => {
    expect(findActiveIndex(spans, 0)).toBe(0);
    expect(findActiveIndex(spans, 5)).toBe(1);
    expect(findActiveIndex(spans, 12.49)).toBe(2);
  });
  it("returns -1 in a gap or after the end (end is not included)", () => {
    expect(findActiveIndex(spans, 3.2)).toBe(-1);
    expect(findActiveIndex(spans, 3.3)).toBe(-1);
    expect(findActiveIndex(spans, 12.5)).toBe(-1);
    expect(findActiveIndex([], 1)).toBe(-1);
  });
  it("holds the last started item when asked (chapters)", () => {
    expect(findActiveIndex(spans, 3.3, true)).toBe(0);
    expect(findActiveIndex(spans, 99, true)).toBe(2);
    expect(findActiveIndex([{ start_s: 2, end_s: 3 }], 1, true)).toBe(-1);
  });
});

describe("parseTimeParam", () => {
  it("reads seconds and clock times", () => {
    expect(parseTimeParam("83")).toBe(83);
    expect(parseTimeParam("21.8")).toBe(21.8);
    expect(parseTimeParam("1:23")).toBe(83);
    expect(parseTimeParam("1:02:03")).toBe(3723);
  });
  it("rejects anything else", () => {
    expect(parseTimeParam(null)).toBeNull();
    expect(parseTimeParam("")).toBeNull();
    expect(parseTimeParam("abc")).toBeNull();
    expect(parseTimeParam("-3")).toBeNull();
    expect(parseTimeParam("1:2:3:4")).toBeNull();
  });
});
