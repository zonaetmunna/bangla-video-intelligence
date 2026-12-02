import Link from "next/link";
import BenchTable from "@/components/BenchTable";
import GlobalSearch from "@/components/GlobalSearch";
import SampleNotice from "@/components/SampleNotice";
import { loadBenchTable, loadDemoIndex } from "@/lib/server/demo-data";
import { formatTime } from "@/lib/time";

const FEATURES = [
  ["Subtitles", "Bangla subtitles in the video stream, plus an English translation track."],
  ["Clickable transcript", "Click any line to jump the video there. The current line is highlighted."],
  ["Chapters", "The lecture is split into topics, so you can skip to the part you need."],
  ["Search", "Find the exact moment a word is said, in Bangla or English, inside your browser."],
  ["Ask the lecture", "Answers with timestamp citations that jump the player to the source."],
  ["Quiz", "Short questions to check what you learned, each linked to its part of the video."],
] as const;

export default async function Home() {
  const [index, bench] = await Promise.all([loadDemoIndex(), loadBenchTable()]);

  return (
    <>
      <section aria-labelledby="intro-heading" className="flex flex-col gap-4">
        <h1 id="intro-heading" className="text-3xl font-semibold">
          Bangla Video Intelligence
        </h1>
        <p className="max-w-3xl text-lg">
          An open, self-hostable kit for <span lang="bn">বাংলা</span> lectures: subtitles, chapters, search,
          cited answers and quizzes. Lecturers often mix Bangla and English (&quot;code-switching&quot;), and the
          kit is built and measured for that.
        </p>
        <SampleNotice />
      </section>

      <section aria-labelledby="lectures-heading" className="flex flex-col gap-3">
        <h2 id="lectures-heading" className="text-xl font-semibold">
          Lectures
        </h2>
        <ul className="grid gap-3 sm:grid-cols-2">
          {index.videos.map((v) => (
            <li key={v.video_id}>
              <Link
                href={`/video/${v.video_id}/`}
                className="flex h-full flex-col gap-1 rounded-lg border border-line p-4 hover:bg-surface-2"
              >
                <span className="font-medium">{v.title}</span>
                <span className="text-sm text-muted">
                  {formatTime(v.duration_s)} · licence: {v.licence}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      </section>

      <section aria-labelledby="search-heading" className="flex flex-col gap-3">
        <h2 id="search-heading" className="text-xl font-semibold">
          Search
        </h2>
        <GlobalSearch />
      </section>

      <section aria-labelledby="features-heading" className="flex flex-col gap-3">
        <h2 id="features-heading" className="text-xl font-semibold">
          What it does
        </h2>
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {FEATURES.map(([title, text]) => (
            <li key={title} className="rounded-lg border border-line p-4">
              <h3 className="font-medium">{title}</h3>
              <p className="text-sm text-muted">{text}</p>
            </li>
          ))}
        </ul>
      </section>

      {bench && (
        <section aria-labelledby="bench-heading" className="flex flex-col gap-3">
          <h2 id="bench-heading" className="text-xl font-semibold">
            Bangla ASR benchmark
          </h2>
          <p className="max-w-3xl text-sm text-muted">
            Word error rate (WER) and character error rate (CER) of speech recognition models on Bangla test
            sets, including our own lecture set with code-switched speech.
          </p>
          <BenchTable bench={bench} />
        </section>
      )}
    </>
  );
}
