/**
 * Builds the SAMPLE demo dataset in public/demo/ from the hand-written text below.
 *
 *   pnpm sample:data        (node scripts/build-sample-data.mts)
 *
 * Everything here is made up for the demo. It is NOT a real lecture and NOT real model output.
 * Real lectures will be written to public/demo/ by the offline pipeline (docs/ZERO-COST.md).
 */
import { mkdir, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type {
  AskExamples,
  BenchTable,
  Chapters,
  Lang,
  Quiz,
  SearchDocument,
  SearchIndex,
  Transcript,
} from "../src/lib/contracts.ts";
import { normalizeForSearch } from "../src/lib/normalize.ts";
import { fakeHash64 } from "../src/lib/vectors.ts";
import { segmentsToVtt } from "../src/lib/webvtt.ts";

const VIDEO_ID = "demo-sample";
const DURATION = 60;
const CREATED = "2026-12-02T12:00:00Z";
const OUT = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "demo");

interface Line {
  start: number;
  end: number;
  bn: string;
  en: string;
  confidence: number | null;
}

// SAMPLE text, written by hand. Each line follows the subtitle rules (1 to 7 s, 2 x 42 chars).
const LINES: Line[] = [
  { start: 0.0, end: 4.2, bn: "এটি একটি নমুনা (SAMPLE) লেকচার, আসল ক্লাস নয়।", en: "This is a SAMPLE lecture, not a real class.", confidence: 0.95 },
  { start: 4.5, end: 9.8, bn: "আজকের ক্লাসে আমরা Python এর for loop শিখব।", en: "In today's class we will learn the Python for loop.", confidence: 0.91 },
  { start: 10.0, end: 15.6, bn: "loop দিয়ে একই কাজ বারবার করা যায়।", en: "A loop lets us do the same work again and again.", confidence: 0.88 },
  { start: 16.0, end: 21.4, bn: "প্রথমে দেখি range ফাংশন কীভাবে কাজ করে।", en: "First, let us see how the range function works.", confidence: 0.84 },
  { start: 21.8, end: 27.0, bn: "range(5) শূন্য থেকে চার পর্যন্ত সংখ্যা দেয়।", en: "range(5) gives the numbers from zero to four.", confidence: 0.79 },
  { start: 27.4, end: 32.9, bn: "তাই for i in range(5) লুপটি পাঁচবার চলে।", en: "So the loop for i in range(5) runs five times.", confidence: 0.86 },
  { start: 33.2, end: 38.5, bn: "প্রতিবার i এর মান এক করে বাড়ে।", en: "Each time, the value of i goes up by one.", confidence: 0.52 },
  { start: 39.0, end: 44.6, bn: "এখন একটি list এর উপর loop চালাই।", en: "Now let us run a loop over a list.", confidence: 0.9 },
  { start: 45.0, end: 50.2, bn: "for name in names লিখলে প্রতিটি নাম একবার আসে।", en: "With for name in names, each name comes once.", confidence: 0.83 },
  { start: 50.6, end: 55.4, bn: "break দিলে loop সাথে সাথে থেমে যায়।", en: "With break, the loop stops at once.", confidence: 0.89 },
  { start: 55.8, end: 60.0, bn: "আজ এই পর্যন্ত, পরের ক্লাসে while loop দেখব।", en: "That is all for today. Next class: the while loop.", confidence: null },
];

const hasLatin = (text: string) => /[A-Za-z]/.test(text);
const hasBangla = (text: string) => /[ঀ-৿]/.test(text);
function lineLang(text: string): Lang {
  if (hasBangla(text)) return hasLatin(text) ? "mixed" : "bn";
  return "en";
}

function transcript(lang: "bn" | "en"): Transcript {
  return {
    schema_version: "1.0",
    video_id: VIDEO_ID,
    language: lang,
    version: 1,
    source: lang === "bn" ? "human_edit" : "translation",
    asr_model: null,
    duration_s: DURATION,
    created_at: CREATED,
    segments: LINES.map((l, idx) => {
      const text = lang === "bn" ? l.bn : l.en;
      return {
        idx,
        start_s: l.start,
        end_s: l.end,
        text,
        text_norm: normalizeForSearch(text),
        lang: lang === "bn" ? lineLang(text) : "en",
        confidence: lang === "bn" ? l.confidence : null,
      };
    }),
  };
}

const chapters: Chapters = {
  schema_version: "1.0",
  video_id: VIDEO_ID,
  transcript_version: 1,
  model: "sample/hand-written",
  chapters: [
    { idx: 0, start_s: 0.0, end_s: 10.0, title_bn: "ভূমিকা", title_en: "Introduction", summary: "What this SAMPLE class is about." },
    { idx: 1, start_s: 10.0, end_s: 39.0, title_bn: "range আর for loop", title_en: "range and the for loop", summary: "How range(5) works and how many times the loop runs." },
    { idx: 2, start_s: 39.0, end_s: 60.0, title_bn: "list, break আর শেষ কথা", title_en: "Lists, break and wrap-up", summary: "Looping over a list and stopping early with break." },
  ],
};

const quiz: Quiz = {
  schema_version: "1.0",
  video_id: VIDEO_ID,
  transcript_version: 1,
  model: "sample/hand-written",
  questions: [
    {
      id: "demo-sample-q1",
      chapter_idx: 1,
      question: "range(5) কোন সংখ্যাগুলো দেয়?",
      lang: "bn",
      options: ["এক থেকে পাঁচ", "শূন্য থেকে চার", "শূন্য থেকে পাঁচ", "শুধু পাঁচ"],
      answer_idx: 1,
      explanation: "range(5) শূন্য থেকে শুরু হয় এবং পাঁচের আগে থামে।",
      source: { start_s: 21.8, end_s: 27.0 },
    },
    {
      id: "demo-sample-q2",
      chapter_idx: 1,
      question: "for i in range(5) লুপটি কতবার চলে?",
      lang: "bn",
      options: ["চারবার", "পাঁচবার", "ছয়বার"],
      answer_idx: 1,
      explanation: null,
      source: { start_s: 27.4, end_s: 32.9 },
    },
    {
      id: "demo-sample-q3",
      chapter_idx: 2,
      question: "What does break do inside a loop?",
      lang: "en",
      options: ["It skips one turn", "It stops the loop at once", "It restarts the loop"],
      answer_idx: 1,
      explanation: "break leaves the loop immediately. (continue would skip one turn.)",
      source: { start_s: 50.6, end_s: 55.4 },
    },
  ],
};

const askExamples: AskExamples = {
  schema_version: "1.0",
  video_id: VIDEO_ID,
  sample: true,
  note: "SAMPLE answers written by hand. They show the answer format; no AI model made them.",
  examples: [
    {
      id: "ask-1",
      question: "range(5) কোন কোন সংখ্যা দেয়?",
      lang: "bn",
      response: {
        answer: "range(5) শূন্য থেকে চার পর্যন্ত পাঁচটি সংখ্যা দেয় [1]। তাই লুপটি পাঁচবার চলে [2]।",
        not_found: false,
        citations: [
          { n: 1, start_s: 21.8, end_s: 27.0, quote: LINES[4].bn },
          { n: 2, start_s: 27.4, end_s: 32.9, quote: LINES[5].bn },
        ],
        model: "sample/hand-written",
        cached: true,
      },
    },
    {
      id: "ask-2",
      question: "How do I stop a loop early?",
      lang: "en",
      response: {
        answer: "Use break. The loop stops at once [1].",
        not_found: false,
        citations: [{ n: 1, start_s: 50.6, end_s: 55.4, quote: LINES[9].bn }],
        model: "sample/hand-written",
        cached: true,
      },
    },
    {
      id: "ask-3",
      question: "এই লেকচারে কি recursion নিয়ে কিছু আছে?",
      lang: "bn",
      response: {
        answer: "এই লেকচারে recursion নিয়ে কিছু বলা হয়নি।",
        not_found: true,
        citations: [],
        model: "sample/hand-written",
        cached: true,
      },
    },
  ],
};

const bench: BenchTable = {
  schema_version: "1.0",
  status: "placeholder",
  note: "Placeholder. No benchmark has been run yet, so there are no numbers. Real results will come from make bench (evals/).",
  generated_at: CREATED,
  datasets: [
    { id: "fleurs-bn", label: "FLEURS bn (test)" },
    { id: "cv-bn", label: "Common Voice bn" },
    { id: "bvi-lectures", label: "Our lecture set" },
  ],
  rows: [
    { model: "openai/whisper-large-v3-turbo", note: "zero-shot", results: {} },
    { model: "Whisper turbo, Bangla fine-tune", results: {} },
    { model: "IndicConformer (bn)", results: {} },
  ].map((row) => ({
    ...row,
    results: Object.fromEntries(["fleurs-bn", "cv-bn", "bvi-lectures"].map((d) => [d, { wer: null, cer: null }])),
  })),
};

/** Chunks of about 45 s, a new one every 30 s (15 s overlap), as in docs/CONTRACTS.md 4.4. */
function chunks(t: Transcript): SearchDocument[] {
  const out: SearchDocument[] = [];
  for (let windowStart = 0, n = 0; windowStart < t.duration_s; windowStart += 30, n++) {
    const segs = t.segments.filter((s) => s.start_s >= windowStart && s.start_s < windowStart + 45);
    if (segs.length === 0) continue;
    const text = segs.map((s) => s.text).join(" ");
    out.push({
      id: `${VIDEO_ID}:c${n}`,
      video_id: VIDEO_ID,
      kind: "chunk",
      start_s: segs[0].start_s,
      end_s: segs[segs.length - 1].end_s,
      text,
      text_norm: normalizeForSearch(text),
      lang: "mixed",
    });
  }
  return out;
}

async function write(relative: string, data: string | Uint8Array): Promise<void> {
  const path = join(OUT, relative);
  await mkdir(dirname(path), { recursive: true });
  await writeFile(path, data);
  console.log(`wrote public/demo/${relative}`);
}

const json = (v: unknown) => JSON.stringify(v, null, 2) + "\n";

async function main(): Promise<void> {
  const bn = transcript("bn");
  const en = transcript("en");
  const chunkDocs = chunks(bn);
  const segmentDocs: SearchDocument[] = bn.segments.map((s) => ({
    id: `${VIDEO_ID}:s${s.idx}`,
    video_id: VIDEO_ID,
    kind: "segment",
    start_s: s.start_s,
    end_s: s.end_s,
    text: s.text,
    text_norm: s.text_norm ?? normalizeForSearch(s.text),
    lang: s.lang,
  }));

  // Vectors with the fake model, only to exercise the semantic search code path.
  const vectors = await Promise.all(chunkDocs.map((d) => fakeHash64(d.text)));
  const bin = new Uint8Array(vectors.length * 64 * 4);
  const view = new DataView(bin.buffer);
  vectors.forEach((row, i) => row.forEach((v, j) => view.setFloat32((i * 64 + j) * 4, v, true)));

  const index: SearchIndex = {
    schema_version: "1.0",
    generated_at: CREATED,
    minisearch: {
      idField: "id",
      fields: ["text_norm"],
      storeFields: ["video_id", "start_s", "end_s", "text", "lang"],
    },
    videos: [
      {
        video_id: VIDEO_ID,
        title: "SAMPLE: Python for loop (made-up Bangla text)",
        duration_s: DURATION,
        licence: "own",
        attribution:
          "SAMPLE data written by hand for this demo. Not a real lecture. The video is a generated test pattern with no speech.",
        manifest_url: `demo/${VIDEO_ID}/video.mp4`,
        poster_url: null,
      },
    ],
    documents: [...segmentDocs, ...chunkDocs],
    vectors: {
      model: "fake-hash-64",
      dim: 64,
      dtype: "float32",
      byte_order: "little",
      normalized: true,
      file: "vectors.bin",
      doc_ids: chunkDocs.map((d) => d.id),
    },
  };

  await write("search-index.json", json(index));
  await write("vectors.bin", bin);
  await write("bench.json", json(bench));
  await write(`${VIDEO_ID}/transcript.bn.json`, json(bn));
  await write(`${VIDEO_ID}/transcript.en.json`, json(en));
  await write(`${VIDEO_ID}/chapters.json`, json(chapters));
  await write(`${VIDEO_ID}/quiz.json`, json(quiz));
  await write(`${VIDEO_ID}/ask-examples.json`, json(askExamples));
  await write(`${VIDEO_ID}/subtitles/bn.vtt`, segmentsToVtt(bn.segments));
  await write(`${VIDEO_ID}/subtitles/en.vtt`, segmentsToVtt(en.segments));
}

main().catch((err: unknown) => {
  console.error(err);
  process.exit(1);
});
