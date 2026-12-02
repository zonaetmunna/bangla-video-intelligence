/** Time helpers. All times are seconds from the start of the video (docs/CONTRACTS.md rule 4). */

export interface Span {
  start_s: number;
  end_s: number;
}

/** 83.4 -> "1:23", 3723 -> "1:02:03". */
export function formatTime(seconds: number): string {
  const total = Math.max(0, Math.floor(Number.isFinite(seconds) ? seconds : 0));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const ss = String(s).padStart(2, "0");
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${ss}`;
  return `${m}:${ss}`;
}

/** Words for screen readers: 83 -> "1 minute 23 seconds". */
export function spokenTime(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const m = Math.floor(total / 60);
  const s = total % 60;
  const parts: string[] = [];
  if (m > 0) parts.push(`${m} minute${m === 1 ? "" : "s"}`);
  parts.push(`${s} second${s === 1 ? "" : "s"}`);
  return parts.join(" ");
}

/**
 * Index of the item that is playing at time `t`, or -1.
 * Items must be sorted by start_s and must not overlap (true for segments and chapters).
 *
 * - `hold: false` (transcript lines): only while start_s <= t < end_s.
 * - `hold: true` (chapters): the last item that started, even in a gap after it ends.
 */
export function findActiveIndex(items: readonly Span[], t: number, hold = false): number {
  let lo = 0;
  let hi = items.length - 1;
  let found = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (items[mid].start_s <= t) {
      found = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  if (found === -1) return -1;
  if (hold) return found;
  return t < items[found].end_s ? found : -1;
}

/**
 * Reads a start time from a URL value: "83", "83.5", "1:23" or "1:02:03".
 * Returns null for anything else.
 */
export function parseTimeParam(value: string | null | undefined): number | null {
  if (!value) return null;
  const v = value.trim();
  if (/^\d+(\.\d+)?$/.test(v)) return Number(v);
  if (!/^\d+(:\d{1,2}){1,2}$/.test(v)) return null;
  return v.split(":").reduce((acc, part) => acc * 60 + Number(part), 0);
}
