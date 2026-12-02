"use client";

/**
 * Search inside one lecture, fully in the browser.
 * - Keyword: MiniSearch over the subtitle lines (segments).
 * - Meaning (optional): only when vectors.bin exists AND the browser can embed the query with
 *   the same model. The SAMPLE uses `fake-hash-64`, so we say clearly that scores mean nothing.
 */
import { useMemo, useState, type FormEvent } from "react";
import type { SearchDocument, SearchIndex } from "@/lib/contracts";
import { demoUrl } from "@/lib/config";
import { normalizeForSearch } from "@/lib/normalize";
import { buildSegmentSearch, highlightParts, searchSegments, type SegmentHit } from "@/lib/search";
import { formatTime, spokenTime } from "@/lib/time";
import { BROWSER_EMBEDDERS, isFakeModel, parseVectors, topK, type VectorTable } from "@/lib/vectors";

type Mode = "keyword" | "semantic";

interface Props {
  documents: SearchDocument[];
  vectors: SearchIndex["vectors"] | null;
  fields?: string[];
  onSeek: (seconds: number) => void;
}

interface Result {
  id: string;
  start_s: number;
  end_s: number;
  text: string;
  terms: string[];
  score: number;
}

let vectorCache: Promise<VectorTable> | null = null;

function loadVectors(meta: NonNullable<SearchIndex["vectors"]>): Promise<VectorTable> {
  vectorCache ??= fetch(demoUrl(meta.file))
    .then((res) => {
      if (!res.ok) throw new Error(`vectors file: HTTP ${res.status}`);
      return res.arrayBuffer();
    })
    .then((buf) => parseVectors(buf, meta))
    .catch((err: unknown) => {
      vectorCache = null;
      throw err;
    });
  return vectorCache;
}

export default function SearchPanel({ documents, vectors, fields, onSeek }: Props) {
  const mini = useMemo(() => buildSegmentSearch(documents, { fields }), [documents, fields]);
  const byId = useMemo(() => new Map(documents.map((d) => [d.id, d])), [documents]);
  const embedder = vectors ? BROWSER_EMBEDDERS[vectors.model] : undefined;
  const canSemantic = Boolean(vectors && embedder);

  const [query, setQuery] = useState("");
  const [mode, setMode] = useState<Mode>("keyword");
  const [results, setResults] = useState<Result[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function run(q: string, m: Mode) {
    setError(null);
    if (!normalizeForSearch(q)) {
      setResults(null);
      return;
    }
    if (m === "keyword") {
      setResults(searchSegments(mini, q).map((h: SegmentHit) => ({ ...h })));
      return;
    }
    if (!vectors || !embedder) return;
    setBusy(true);
    try {
      const [table, qv] = await Promise.all([loadVectors(vectors), embedder(q.normalize("NFC").replace(/\s+/g, " ").trim())]);
      const hits = topK(qv, table, 5)
        .map((h) => ({ hit: h, doc: byId.get(h.id) }))
        .filter((x): x is { hit: typeof x.hit; doc: SearchDocument } => Boolean(x.doc));
      setResults(hits.map(({ hit, doc }) => ({ ...doc, terms: [], score: hit.score })));
    } catch (err) {
      setError(`Meaning search is not available: ${(err as Error).message}`);
      setResults(null);
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    void run(query, mode);
  }

  return (
    <div className="flex flex-col gap-3">
      <form role="search" onSubmit={onSubmit} className="flex flex-col gap-2 sm:flex-row">
        <label htmlFor="lecture-search" className="sr-only">
          Search this lecture
        </label>
        <input
          id="lecture-search"
          type="search"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            if (mode === "keyword") void run(e.target.value, "keyword");
          }}
          placeholder="Search: loop, range, শূন্য ..."
          className="min-w-0 flex-1 rounded-md border border-line bg-surface px-3 py-2"
        />
        <button type="submit" className="rounded-md bg-accent px-4 py-2 font-medium text-on-accent">
          Search
        </button>
      </form>

      {canSemantic && vectors && (
        <fieldset className="flex flex-wrap items-center gap-4 text-sm">
          <legend className="sr-only">Search mode</legend>
          {(["keyword", "semantic"] as const).map((m) => (
            <label key={m} className="flex items-center gap-1.5">
              <input
                type="radio"
                name="search-mode"
                value={m}
                checked={mode === m}
                onChange={() => {
                  setMode(m);
                  void run(query, m);
                }}
                className="accent-accent"
              />
              {m === "keyword" ? "Words" : "Meaning"}
            </label>
          ))}
          {mode === "semantic" && isFakeModel(vectors.model) && (
            <span className="text-warn-fg">
              SAMPLE vectors use the test model <code>{vectors.model}</code>: the ranking has no meaning.
            </span>
          )}
        </fieldset>
      )}

      <div aria-live="polite" className="sr-only">
        {busy ? "Searching" : results ? `${results.length} results` : ""}
      </div>
      {error && <p className="text-sm text-warn-fg">{error}</p>}

      {results && results.length === 0 && <p className="text-muted">No lines found. Try a shorter word.</p>}
      {results && results.length > 0 && (
        <ul className="flex flex-col divide-y divide-line rounded-lg border border-line">
          {results.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                onClick={() => onSeek(r.start_s)}
                aria-label={`Play from ${spokenTime(r.start_s)}: ${r.text}`}
                className="flex w-full gap-3 px-3 py-2 text-left hover:bg-surface-2"
              >
                <span aria-hidden="true" className="w-12 shrink-0 pt-0.5 font-mono text-xs tabular-nums text-accent">
                  {formatTime(r.start_s)}
                </span>
                <span aria-hidden="true" lang="bn">
                  {highlightParts(r.text, r.terms).map((p, i) =>
                    p.match ? (
                      <mark key={i} className="rounded bg-mark px-0.5 text-fg">
                        {p.text}
                      </mark>
                    ) : (
                      <span key={i}>{p.text}</span>
                    ),
                  )}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
