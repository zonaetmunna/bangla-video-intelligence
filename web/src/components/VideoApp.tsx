"use client";

/** The video page: player, chapters sidebar, and tabs for transcript, search, ask and quiz. */
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { VideoBundle } from "@/lib/bundle";
import type { TrackLang } from "@/lib/contracts";
import { findActiveIndex, parseTimeParam } from "@/lib/time";
import AskPanel from "./AskPanel";
import ChapterList from "./ChapterList";
import Player, { type PlayerHandle } from "./Player";
import QuizView from "./QuizView";
import SearchPanel from "./SearchPanel";
import Tabs from "./Tabs";
import Transcript from "./Transcript";

const LANG_NAMES: Record<TrackLang, string> = { bn: "বাংলা", en: "English" };

export default function VideoApp({ bundle }: { bundle: VideoBundle }) {
  const playerRef = useRef<PlayerHandle>(null);
  const [time, setTime] = useState(0);
  const [tab, setTab] = useState("transcript");
  const langs = (["bn", "en"] as const).filter((l) => bundle.transcripts[l]);
  const [lang, setLang] = useState<TrackLang>(langs[0] ?? "bn");

  const transcript = bundle.transcripts[lang];
  const segments = useMemo(() => transcript?.segments ?? [], [transcript]);
  const chapters = useMemo(() => bundle.chapters?.chapters ?? [], [bundle.chapters]);
  const activeSegment = findActiveIndex(segments, time);
  const activeChapter = findActiveIndex(chapters, time, true);

  const seek = useCallback((seconds: number) => playerRef.current?.seek(seconds), []);

  // Deep link: /video/<id>/?t=83 starts at 1:23 (without autoplay).
  useEffect(() => {
    const t = parseTimeParam(new URLSearchParams(window.location.search).get("t"));
    if (t !== null) playerRef.current?.seek(t, false);
  }, []);

  const tabs = [
    {
      id: "transcript",
      label: "Transcript",
      panel: (
        <div className="flex flex-col gap-2">
          {langs.length > 1 && (
            <div role="group" aria-label="Transcript language" className="flex gap-2 text-sm">
              {langs.map((l) => (
                <button
                  key={l}
                  type="button"
                  aria-pressed={l === lang}
                  onClick={() => setLang(l)}
                  className={`rounded-full border px-3 py-1 ${
                    l === lang ? "border-accent bg-accent text-on-accent" : "border-line hover:bg-surface-2"
                  }`}
                >
                  {LANG_NAMES[l]}
                </button>
              ))}
            </div>
          )}
          <Transcript segments={segments} lang={lang} activeIdx={activeSegment} onSeek={seek} />
        </div>
      ),
    },
    {
      id: "search",
      label: "Search",
      panel: <SearchPanel documents={bundle.documents} vectors={bundle.vectors} onSeek={seek} />,
    },
    {
      id: "ask",
      label: "Ask the lecture",
      panel: <AskPanel videoId={bundle.video.video_id} examples={bundle.askExamples} onSeek={seek} />,
    },
    { id: "quiz", label: "Quiz", panel: <QuizView quiz={bundle.quiz} onSeek={seek} /> },
  ];

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
      <div className="flex min-w-0 flex-col gap-4">
        <Player
          media={bundle.media}
          subtitles={bundle.subtitles}
          title={bundle.video.title}
          poster={bundle.video.poster_url}
          onTime={setTime}
          handleRef={playerRef}
        />
        <p className="text-sm text-muted">
          <span className="font-medium text-fg">Licence:</span> {bundle.video.licence}.{" "}
          <span className="font-medium text-fg">Source:</span> {bundle.video.attribution}
        </p>
        <Tabs label="Lecture tools" items={tabs} selected={tab} onSelect={setTab} />
      </div>
      <aside className="lg:sticky lg:top-4 lg:self-start">
        <ChapterList chapters={chapters} activeIdx={activeChapter} onSeek={seek} />
      </aside>
    </div>
  );
}
