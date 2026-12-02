/**
 * TypeScript types for the shared artifacts in /contracts/schemas.
 * Keep in sync with the JSON Schemas (a test checks the examples parse with these guards).
 */

export type Lang = "bn" | "en" | "mixed";
export type TrackLang = "bn" | "en";

export interface Word {
  w: string;
  start_s: number;
  end_s: number;
  p?: number | null;
}

export interface Segment {
  idx: number;
  start_s: number;
  end_s: number;
  text: string;
  text_norm?: string;
  lang: Lang;
  confidence: number | null;
  avg_logprob?: number | null;
  words?: Word[];
}

export interface Transcript {
  schema_version: string;
  video_id: string;
  language: TrackLang;
  version: number;
  source: "asr" | "translation" | "human_edit";
  asr_model?: string | null;
  duration_s: number;
  created_at?: string;
  segments: Segment[];
}

export interface Chapter {
  idx: number;
  start_s: number;
  end_s: number;
  title_bn: string;
  title_en?: string | null;
  summary?: string | null;
}

export interface Chapters {
  schema_version: string;
  video_id: string;
  transcript_version: number;
  model?: string;
  chapters: Chapter[];
}

export interface QuizQuestion {
  id: string;
  chapter_idx?: number | null;
  question: string;
  lang: TrackLang;
  options: string[];
  answer_idx: number;
  explanation?: string | null;
  source: { start_s: number; end_s: number };
}

export interface Quiz {
  schema_version: string;
  video_id: string;
  transcript_version: number;
  model?: string;
  questions: QuizQuestion[];
}

export interface SearchVideo {
  video_id: string;
  title: string;
  duration_s: number;
  licence: string;
  attribution: string;
  manifest_url?: string | null;
  poster_url?: string | null;
}

export interface SearchDocument {
  id: string;
  video_id: string;
  kind: "segment" | "chunk";
  start_s: number;
  end_s: number;
  text: string;
  text_norm: string;
  lang: Lang;
}

export interface SearchIndex {
  schema_version: string;
  generated_at: string;
  minisearch?: { idField?: "id"; fields?: string[]; storeFields?: string[] };
  videos: SearchVideo[];
  documents: SearchDocument[];
  vectors?: {
    model: string;
    dim: number;
    dtype: "float32";
    byte_order?: "little";
    normalized?: boolean;
    file: string;
    doc_ids: string[];
  } | null;
}

/** Major part of "MAJOR.MINOR". Readers must reject an unknown major version. */
export function schemaMajor(version: string): number {
  const major = Number.parseInt(version.split(".")[0] ?? "", 10);
  if (Number.isNaN(major)) throw new Error(`bad schema_version: ${version}`);
  return major;
}

export const SUPPORTED_SCHEMA_MAJOR = 1;
