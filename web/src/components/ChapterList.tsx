"use client";

import type { Chapter } from "@/lib/contracts";
import { formatTime, spokenTime } from "@/lib/time";

interface Props {
  chapters: Chapter[];
  activeIdx: number;
  onSeek: (seconds: number) => void;
}

/** Chapters sidebar. Each chapter seeks the player; the current one is marked. */
export default function ChapterList({ chapters, activeIdx, onSeek }: Props) {
  return (
    <nav aria-labelledby="chapters-heading" className="flex flex-col gap-2">
      <h2 id="chapters-heading" className="text-lg font-semibold">
        Chapters
      </h2>
      {chapters.length === 0 ? (
        <p className="text-muted">No chapters yet.</p>
      ) : (
        <ol className="flex flex-col gap-1">
          {chapters.map((c) => {
            const active = c.idx === activeIdx;
            return (
              <li key={c.idx}>
                <button
                  type="button"
                  onClick={() => onSeek(c.start_s)}
                  aria-current={active ? "true" : undefined}
                  aria-label={`Chapter ${c.idx + 1}, ${spokenTime(c.start_s)}: ${c.title_bn}${c.title_en ? ` (${c.title_en})` : ""}`}
                  className={`flex w-full flex-col gap-0.5 rounded-md border-l-4 px-3 py-2 text-left ${
                    active ? "border-accent bg-highlight" : "border-transparent hover:bg-surface-2"
                  }`}
                >
                  <span className="flex items-baseline gap-2" aria-hidden="true">
                    <span className="font-mono text-xs tabular-nums text-muted">{formatTime(c.start_s)}</span>
                    <span lang="bn" className="font-medium">
                      {c.title_bn}
                    </span>
                  </span>
                  {c.title_en && (
                    <span lang="en" className="text-sm text-muted" aria-hidden="true">
                      {c.title_en}
                    </span>
                  )}
                  {c.summary && (
                    <span lang="en" className="text-xs text-muted" aria-hidden="true">
                      {c.summary}
                    </span>
                  )}
                </button>
              </li>
            );
          })}
        </ol>
      )}
    </nav>
  );
}
