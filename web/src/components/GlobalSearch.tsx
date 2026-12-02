"use client";

/** Search across all demo lectures from the home page. Loads search-index.json on first use. */
import Link from "next/link";
import { useRef, useState } from "react";
import type MiniSearch from "minisearch";
import { demoUrl } from "@/lib/config";
import type { SearchDocument, SearchVideo } from "@/lib/contracts";
import { buildSegmentSearch, highlightParts, searchSegments, type SegmentHit } from "@/lib/search";
import { formatTime } from "@/lib/time";
import { parseSearchIndex } from "@/lib/validate";

interface Loaded {
  mini: MiniSearch<SearchDocument>;
  titles: Map<string, string>;
}

export default function GlobalSearch() {
  const loaded = useRef<Promise<Loaded> | null>(null);
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<SegmentHit[] | null>(null);
  const [titles, setTitles] = useState<Map<string, string>>(new Map());
  const [error, setError] = useState<string | null>(null);

  function load(): Promise<Loaded> {
    loaded.current ??= fetch(demoUrl("search-index.json"))
      .then((res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.json();
      })
      .then((raw: unknown) => {
        const index = parseSearchIndex(raw);
        return {
          mini: buildSegmentSearch(index.documents, { fields: index.minisearch?.fields }),
          titles: new Map(index.videos.map((v: SearchVideo) => [v.video_id, v.title])),
        };
      });
    loaded.current.catch(() => {
      loaded.current = null;
    });
    return loaded.current;
  }

  async function onChange(value: string) {
    setQuery(value);
    try {
      const { mini, titles: t } = await load();
      setTitles(t);
      setError(null);
      setHits(value.trim() ? searchSegments(mini, value, 10) : null);
    } catch (err) {
      setError(`Search is not available: ${(err as Error).message}`);
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <form role="search" onSubmit={(e) => e.preventDefault()}>
        <label htmlFor="global-search" className="mb-1 block font-medium">
          Search every lecture
        </label>
        <input
          id="global-search"
          type="search"
          value={query}
          onFocus={() => void load().catch(() => undefined)}
          onChange={(e) => void onChange(e.target.value)}
          placeholder="loop, range, শূন্য ..."
          className="w-full rounded-md border border-line bg-surface px-3 py-2"
        />
      </form>
      <div aria-live="polite" className="sr-only">
        {hits ? `${hits.length} results` : ""}
      </div>
      {error && <p className="text-sm text-warn-fg">{error}</p>}
      {hits && hits.length === 0 && <p className="text-muted">No lines found.</p>}
      {hits && hits.length > 0 && (
        <ul className="flex flex-col divide-y divide-line rounded-lg border border-line">
          {hits.map((h) => (
            <li key={h.id}>
              <Link
                href={`/video/${h.video_id}/?t=${h.start_s}`}
                className="flex flex-col gap-0.5 px-3 py-2 hover:bg-surface-2"
              >
                <span className="text-xs text-muted">
                  {titles.get(h.video_id) ?? h.video_id} · {formatTime(h.start_s)}
                </span>
                <span lang="bn">
                  {highlightParts(h.text, h.terms).map((p, i) =>
                    p.match ? (
                      <mark key={i} className="rounded bg-mark px-0.5 text-fg">
                        {p.text}
                      </mark>
                    ) : (
                      <span key={i}>{p.text}</span>
                    ),
                  )}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
