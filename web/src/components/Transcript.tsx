"use client";

/**
 * Clickable transcript. Each line is a button that seeks the player. The line that is
 * playing is highlighted and (if "Follow video" is on) scrolled into view inside the list.
 */
import { useEffect, useRef, useState } from "react";
import type { Segment, TrackLang } from "@/lib/contracts";
import { formatTime, spokenTime } from "@/lib/time";

/** Lines below this confidence get a dotted underline, so a reader knows ASR may be wrong. */
const LOW_CONFIDENCE = 0.6;

interface Props {
  segments: Segment[];
  lang: TrackLang;
  activeIdx: number;
  onSeek: (seconds: number) => void;
}

function prefersReducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export default function Transcript({ segments, lang, activeIdx, onSeek }: Props) {
  const listRef = useRef<HTMLOListElement>(null);
  const [follow, setFollow] = useState(true);

  useEffect(() => {
    if (!follow || activeIdx < 0) return;
    const list = listRef.current;
    const item = list?.querySelector<HTMLElement>(`[data-idx="${activeIdx}"]`);
    if (!list || !item) return;
    const top = item.offsetTop; // the list is `relative`, so this is relative to the list
    const outOfView = top < list.scrollTop || top + item.offsetHeight > list.scrollTop + list.clientHeight;
    if (outOfView) {
      list.scrollTo({ top: Math.max(0, top - list.clientHeight / 3), behavior: prefersReducedMotion() ? "auto" : "smooth" });
    }
  }, [activeIdx, follow]);

  if (segments.length === 0) return <p className="text-muted">No transcript yet.</p>;

  return (
    <div className="flex flex-col gap-2">
      <label className="flex items-center gap-2 self-end text-sm text-muted">
        <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)} className="accent-accent" />
        Follow video
      </label>
      <ol ref={listRef} lang={lang} className="relative max-h-[28rem] overflow-y-auto rounded-lg border border-line" aria-label="Transcript">
        {segments.map((s) => {
          const active = s.idx === activeIdx;
          const low = s.confidence !== null && s.confidence < LOW_CONFIDENCE;
          return (
            <li key={s.idx} data-idx={s.idx}>
              <button
                type="button"
                onClick={() => onSeek(s.start_s)}
                aria-current={active ? "true" : undefined}
                aria-label={`${spokenTime(s.start_s)}: ${s.text}${low ? " (low confidence)" : ""}`}
                className={`flex w-full gap-3 px-3 py-2 text-left leading-relaxed ${
                  active ? "bg-highlight text-fg" : "hover:bg-surface-2"
                }`}
              >
                <span aria-hidden="true" className="w-12 shrink-0 pt-0.5 font-mono text-xs tabular-nums text-muted">
                  {formatTime(s.start_s)}
                </span>
                <span
                  aria-hidden="true"
                  className={low ? "underline decoration-dotted decoration-warn-fg underline-offset-4" : undefined}
                  title={low ? `Low confidence (${Math.round((s.confidence ?? 0) * 100)}%)` : undefined}
                >
                  {s.text}
                </span>
              </button>
            </li>
          );
        })}
      </ol>
      <p className="text-xs text-muted">Dotted underline = the speech recogniser was not sure about this line.</p>
    </div>
  );
}
