/**
 * Keyword search over search-index.json with MiniSearch (docs/CONTRACTS.md section 4.4).
 * Runs fully in the browser. Only `segment` documents are indexed: one hit = one subtitle line.
 */
import MiniSearch, { type SearchResult } from "minisearch";
import type { Lang, SearchDocument } from "./contracts";
import { normalizeForSearch } from "./normalize";

export interface SegmentHit {
  id: string;
  video_id: string;
  start_s: number;
  end_s: number;
  text: string;
  lang: Lang;
  score: number;
  /** Normalised query terms that matched (for highlighting). */
  terms: string[];
}

export interface SearchOptions {
  fields?: string[];
  videoId?: string;
}

const STORE_FIELDS = ["video_id", "start_s", "end_s", "text", "lang"];

function processTerm(term: string): string | null {
  const t = normalizeForSearch(term);
  return t.length > 0 ? t : null;
}

export function buildSegmentSearch(
  documents: readonly SearchDocument[],
  options: SearchOptions = {},
): MiniSearch<SearchDocument> {
  const mini = new MiniSearch<SearchDocument>({
    idField: "id",
    fields: options.fields?.length ? options.fields : ["text_norm"],
    storeFields: STORE_FIELDS,
    processTerm,
  });
  mini.addAll(
    documents.filter(
      (d) => d.kind === "segment" && (!options.videoId || d.video_id === options.videoId),
    ),
  );
  return mini;
}

/** Fuzzy only for longer terms, so short Bangla words do not match unrelated words. */
function fuzzyFor(term: string): number | false {
  return term.length > 4 ? 0.2 : false;
}

function toHit(r: SearchResult): SegmentHit {
  return {
    id: String(r.id),
    video_id: r.video_id as string,
    start_s: r.start_s as number,
    end_s: r.end_s as number,
    text: r.text as string,
    lang: r.lang as Lang,
    score: r.score,
    terms: r.terms,
  };
}

/**
 * Search: first all words must match (AND). If that finds nothing, any word may match (OR).
 */
export function searchSegments(
  mini: MiniSearch<SearchDocument>,
  query: string,
  limit = 20,
): SegmentHit[] {
  const q = normalizeForSearch(query);
  if (!q) return [];
  const base = { prefix: true, fuzzy: fuzzyFor };
  let results = mini.search(q, { ...base, combineWith: "AND" });
  if (results.length === 0) results = mini.search(q, { ...base, combineWith: "OR" });
  return results.slice(0, limit).map(toHit);
}

export interface TextPart {
  text: string;
  match: boolean;
}

/**
 * Splits display text into parts so matching words can be wrapped in <mark>.
 * A word matches if its normalised form starts with one of the matched terms
 * (MiniSearch returns the indexed terms, which may be longer than what was typed).
 */
export function highlightParts(text: string, terms: readonly string[]): TextPart[] {
  if (terms.length === 0) return [{ text, match: false }];
  const parts: TextPart[] = [];
  for (const piece of text.split(/(\s+)/)) {
    if (!piece) continue;
    const norm = normalizeForSearch(piece);
    const match = norm.length > 0 && terms.some((t) => norm === t || norm.startsWith(t) || t.startsWith(norm));
    const last = parts[parts.length - 1];
    if (last && last.match === match) last.text += piece;
    else parts.push({ text: piece, match });
  }
  return parts;
}
