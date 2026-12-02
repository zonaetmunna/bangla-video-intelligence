"use client";

import { formatTime, spokenTime } from "@/lib/time";

/** A small "1:23" button that seeks the player. */
export default function TimeButton({
  seconds,
  onSeek,
  label,
}: {
  seconds: number;
  onSeek: (seconds: number) => void;
  label?: string;
}) {
  return (
    <button
      type="button"
      onClick={() => onSeek(seconds)}
      aria-label={`${label ?? "Play from"} ${spokenTime(seconds)}`}
      className="rounded px-1.5 py-0.5 font-mono text-xs tabular-nums text-accent underline-offset-2 hover:underline"
    >
      {formatTime(seconds)}
    </button>
  );
}
