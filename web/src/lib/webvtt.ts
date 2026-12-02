/**
 * WebVTT writer and checker that follow docs/CONTRACTS.md section 5.
 * Used by scripts/build-sample-data.mts and by the tests. No dependencies, so Node can run
 * it directly with type stripping.
 */

export const MAX_LINE_CHARS = 42;
export const MAX_LINES = 2;
export const MIN_CUE_S = 1;
export const MAX_CUE_S = 7;

export interface VttSegment {
  idx: number;
  start_s: number;
  end_s: number;
  text: string;
}

/** 83.4 -> "00:01:23.400" */
export function formatVttTime(seconds: number): string {
  const ms = Math.round(seconds * 1000);
  const h = Math.floor(ms / 3_600_000);
  const m = Math.floor((ms % 3_600_000) / 60_000);
  const s = Math.floor((ms % 60_000) / 1000);
  const rest = ms % 1000;
  const p2 = (n: number) => String(n).padStart(2, "0");
  return `${p2(h)}:${p2(m)}:${p2(s)}.${String(rest).padStart(3, "0")}`;
}

export function escapeVttText(text: string): string {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

/** Breaks text into lines of at most `max` characters, only at spaces. */
export function wrapCueText(text: string, max = MAX_LINE_CHARS): string[] {
  const words = text.trim().split(/\s+/).filter(Boolean);
  const lines: string[] = [];
  let line = "";
  for (const word of words) {
    if (word.length > max) throw new Error(`word longer than ${max} characters: ${word}`);
    const next = line ? `${line} ${word}` : word;
    if (next.length <= max) {
      line = next;
    } else {
      lines.push(line);
      line = word;
    }
  }
  if (line) lines.push(line);
  return lines;
}

/**
 * Builds a WebVTT file. Cue id = segment idx. Throws if a segment breaks the cue rules,
 * because a bad file should fail the build, not reach a viewer.
 */
export function segmentsToVtt(
  segments: readonly VttSegment[],
  options: { mpegtsMap?: number } = {},
): string {
  const out: string[] = ["WEBVTT"];
  if (options.mpegtsMap !== undefined) {
    out[0] += `\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:${options.mpegtsMap}`;
  }
  let prevEnd = 0;
  for (const seg of segments) {
    const dur = seg.end_s - seg.start_s;
    if (seg.start_s < prevEnd) throw new Error(`cue ${seg.idx} overlaps the previous cue`);
    if (dur < MIN_CUE_S || dur > MAX_CUE_S) {
      throw new Error(`cue ${seg.idx} lasts ${dur.toFixed(3)} s (allowed ${MIN_CUE_S} to ${MAX_CUE_S})`);
    }
    const lines = wrapCueText(escapeVttText(seg.text));
    if (lines.length < 1 || lines.length > MAX_LINES) {
      throw new Error(`cue ${seg.idx} needs ${lines.length} lines (allowed 1 to ${MAX_LINES})`);
    }
    out.push(
      [String(seg.idx), `${formatVttTime(seg.start_s)} --> ${formatVttTime(seg.end_s)}`, ...lines].join("\n"),
    );
    prevEnd = seg.end_s;
  }
  return out.join("\n\n") + "\n";
}

const TIME_LINE = /^(\d{2}):(\d{2}):(\d{2})\.(\d{3}) --> (\d{2}):(\d{2}):(\d{2})\.(\d{3})$/;

function toSeconds(h: string, m: string, s: string, ms: string): number {
  return Number(h) * 3600 + Number(m) * 60 + Number(s) + Number(ms) / 1000;
}

/** Same checks as contracts/tests/test_webvtt.py. Returns a list of problems (empty = valid). */
export function checkVtt(text: string): string[] {
  const errors: string[] = [];
  const blocks = text.trim().split("\n\n");
  if (!blocks[0]?.startsWith("WEBVTT")) errors.push("first line must be WEBVTT");
  let prevEnd = 0;
  blocks.slice(1).forEach((block, expectedId) => {
    const lines = block.split("\n");
    if (lines[0] !== String(expectedId)) errors.push(`cue ${expectedId}: id must be the segment idx`);
    const match = TIME_LINE.exec(lines[1] ?? "");
    if (!match) {
      errors.push(`cue ${expectedId}: bad time line`);
      return;
    }
    const g = match.slice(1);
    const start = toSeconds(g[0], g[1], g[2], g[3]);
    const end = toSeconds(g[4], g[5], g[6], g[7]);
    if (start < prevEnd || end <= start) errors.push(`cue ${expectedId}: overlaps or is empty`);
    const dur = end - start;
    if (dur < MIN_CUE_S - 1e-9 || dur > MAX_CUE_S + 1e-9) errors.push(`cue ${expectedId}: lasts ${dur} s`);
    const payload = lines.slice(2);
    if (payload.length < 1 || payload.length > MAX_LINES) errors.push(`cue ${expectedId}: ${payload.length} lines`);
    payload.forEach((l) => {
      if (l.length > MAX_LINE_CHARS) errors.push(`cue ${expectedId}: line longer than ${MAX_LINE_CHARS}`);
    });
    prevEnd = end;
  });
  return errors;
}
