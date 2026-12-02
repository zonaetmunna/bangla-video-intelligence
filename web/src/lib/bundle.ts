/**
 * Everything the video page needs for one lecture. The static demo builds it from
 * public/demo/ at build time; an API mode can build the same shape from /api/v1 later.
 */
import type {
  AskExamples,
  Chapters,
  Quiz,
  SearchDocument,
  SearchIndex,
  SearchVideo,
  Transcript,
  TrackLang,
} from "./contracts";

export type MediaKind = "hls" | "dash" | "mp4";

export interface MediaSource {
  url: string;
  kind: MediaKind;
}

export interface SubtitleTrack {
  lang: TrackLang;
  label: string;
  url: string;
}

export interface VideoBundle {
  video: SearchVideo;
  transcripts: Partial<Record<TrackLang, Transcript>>;
  chapters: Chapters | null;
  quiz: Quiz | null;
  askExamples: AskExamples | null;
  /** Search documents of this video only (segments and chunks). */
  documents: SearchDocument[];
  /** Vector metadata from search-index.json, if semantic search is possible. */
  vectors: SearchIndex["vectors"] | null;
  media: MediaSource | null;
  subtitles: SubtitleTrack[];
}

/** HLS track labels from docs/CONTRACTS.md section 5. */
export const TRACK_LABELS: Record<TrackLang, string> = {
  bn: "Bangla (auto-generated)",
  en: "English (auto-translated)",
};

export function mediaKind(url: string): MediaKind {
  const path = url.split(/[?#]/)[0].toLowerCase();
  if (path.endsWith(".m3u8")) return "hls";
  if (path.endsWith(".mpd")) return "dash";
  return "mp4";
}
