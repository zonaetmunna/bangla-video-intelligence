/**
 * Reads the static demo files from public/demo/ at BUILD time (server components only).
 * The pages are pre-rendered, so the transcript and chapters are already in the HTML.
 */
// Server only: it uses node:fs. (The `server-only` package is not installed; see README.)
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { TRACK_LABELS, mediaKind, type SubtitleTrack, type VideoBundle } from "../bundle";
import type { BenchTable, SearchIndex, TrackLang } from "../contracts";
import { demoUrl, publicUrl } from "../config";
import {
  DataError,
  parseAskExamples,
  parseBenchTable,
  parseChapters,
  parseQuiz,
  parseSearchIndex,
  parseTranscript,
} from "../validate";

// BVI_DEMO_DIR (build time only) reads the data from another folder, for example an exported
// bundle in scripts/smoke.sh. The files must still be copied to <out>/demo for the browser.
const DEMO_ROOT = process.env.BVI_DEMO_DIR || join(process.cwd(), "public", "demo");

/** Safe id check, so a video id can never point outside public/demo/. */
const VIDEO_ID = /^[a-z0-9][a-z0-9-]{0,63}$/;

async function readJson(relative: string): Promise<unknown | null> {
  try {
    return JSON.parse(await readFile(join(DEMO_ROOT, relative), "utf-8"));
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return null;
    throw new DataError(`could not read public/demo/${relative}: ${(err as Error).message}`);
  }
}

async function exists(relative: string): Promise<boolean> {
  try {
    await readFile(join(DEMO_ROOT, relative));
    return true;
  } catch {
    return false;
  }
}

export async function loadDemoIndex(): Promise<SearchIndex> {
  const raw = await readJson("search-index.json");
  if (raw === null) throw new DataError("public/demo/search-index.json is missing");
  return parseSearchIndex(raw);
}

export async function loadBenchTable(): Promise<BenchTable | null> {
  const raw = await readJson("bench.json");
  return raw === null ? null : parseBenchTable(raw);
}

export async function loadDemoVideo(videoId: string): Promise<VideoBundle | null> {
  if (!VIDEO_ID.test(videoId)) return null;
  const index = await loadDemoIndex();
  const video = index.videos.find((v) => v.video_id === videoId);
  if (!video) return null;

  const langs: TrackLang[] = ["bn", "en"];
  const transcripts: VideoBundle["transcripts"] = {};
  const subtitles: SubtitleTrack[] = [];
  for (const lang of langs) {
    const raw = await readJson(`${videoId}/transcript.${lang}.json`);
    if (raw !== null) transcripts[lang] = parseTranscript(raw);
    if (await exists(`${videoId}/subtitles/${lang}.vtt`)) {
      subtitles.push({ lang, label: TRACK_LABELS[lang], url: demoUrl(`${videoId}/subtitles/${lang}.vtt`) });
    }
  }

  const [chapters, quiz, askExamples] = await Promise.all([
    readJson(`${videoId}/chapters.json`),
    readJson(`${videoId}/quiz.json`),
    readJson(`${videoId}/ask-examples.json`),
  ]);

  return {
    video,
    transcripts,
    chapters: chapters === null ? null : parseChapters(chapters),
    quiz: quiz === null ? null : parseQuiz(quiz),
    askExamples: askExamples === null ? null : parseAskExamples(askExamples),
    documents: index.documents.filter((d) => d.video_id === videoId),
    vectors: index.vectors ?? null,
    media: video.manifest_url
      ? { url: publicUrl(video.manifest_url), kind: mediaKind(video.manifest_url) }
      : null,
    subtitles,
  };
}
