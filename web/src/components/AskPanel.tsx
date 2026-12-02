"use client";

/**
 * "Ask the lecture".
 * - If NEXT_PUBLIC_ASK_ENDPOINT is set: send the question to it (JSON mode of POST /ask).
 * - If not: show the pre-answered example questions from ask-examples.json. No network.
 * Citations [n] in the answer are buttons that seek the player.
 */
import { useRef, useState, type FormEvent } from "react";
import { AskError, askLive, findExample, splitAnswer } from "@/lib/ask";
import { ASK_ENDPOINT } from "@/lib/config";
import type { AskExamples, AskResponse, TrackLang } from "@/lib/contracts";
import { formatTime, spokenTime } from "@/lib/time";
import TimeButton from "./TimeButton";

interface Props {
  videoId: string;
  examples: AskExamples | null;
  onSeek: (seconds: number) => void;
}

interface Answered {
  question: string;
  response: AskResponse;
  source: "live" | "example";
}

const TIMEOUT_MS = 30_000;

export default function AskPanel({ videoId, examples, onSeek }: Props) {
  const live = ASK_ENDPOINT !== "";
  const [question, setQuestion] = useState("");
  const [lang, setLang] = useState<TrackLang>("bn");
  const [answer, setAnswer] = useState<Answered | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const abortRef = useRef<AbortController | null>(null);

  function showExample(id: string) {
    const ex = examples?.examples.find((e) => e.id === id);
    if (!ex) return;
    setQuestion(ex.question);
    setMessage(null);
    setAnswer({ question: ex.question, response: ex.response, source: "example" });
  }

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    const q = question.trim();
    if (!q) return;
    setMessage(null);

    if (!live) {
      const ex = examples ? findExample(examples.examples, q) : null;
      if (ex) {
        setAnswer({ question: ex.question, response: ex.response, source: "example" });
      } else {
        setAnswer(null);
        setMessage("Live answers are off in this static demo. Pick one of the example questions below.");
      }
      return;
    }

    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
    setBusy(true);
    try {
      const response = await askLive(ASK_ENDPOINT, videoId, { question: q, lang }, { signal: controller.signal });
      setAnswer({ question: q, response, source: "live" });
    } catch (err) {
      setAnswer(null);
      setMessage(err instanceof AskError ? err.message : "Something went wrong. Please try again.");
    } finally {
      clearTimeout(timer);
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <form onSubmit={onSubmit} className="flex flex-col gap-2">
        <label htmlFor="ask-question" className="font-medium">
          Ask a question about this lecture
        </label>
        <textarea
          id="ask-question"
          rows={2}
          maxLength={1000}
          value={question}
          onChange={(e) => setQuestion(e.target.value)}
          className="rounded-md border border-line bg-surface px-3 py-2"
          placeholder="যেমন: range(5) কোন কোন সংখ্যা দেয়?"
        />
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-sm">
            Answer in
            <select
              value={lang}
              onChange={(e) => setLang(e.target.value as TrackLang)}
              className="rounded-md border border-line bg-surface px-2 py-1"
            >
              <option value="bn">Bangla</option>
              <option value="en">English</option>
            </select>
          </label>
          <button
            type="submit"
            disabled={busy}
            className="rounded-md bg-accent px-4 py-2 font-medium text-on-accent disabled:opacity-60"
          >
            {busy ? "Thinking..." : "Ask"}
          </button>
          {!live && <span className="text-sm text-muted">Static demo: answers come from the examples.</span>}
        </div>
      </form>

      <div aria-live="polite" className="flex flex-col gap-3">
        {message && <p className="rounded-md border border-warn-border bg-warn-bg px-3 py-2 text-sm text-warn-fg">{message}</p>}
        {answer && <AnswerView answered={answer} onSeek={onSeek} />}
      </div>

      {examples && examples.examples.length > 0 && (
        <section aria-labelledby="ask-examples-heading" className="flex flex-col gap-2">
          <h3 id="ask-examples-heading" className="text-sm font-semibold">
            Example questions
          </h3>
          {examples.note && <p className="text-xs text-muted">{examples.note}</p>}
          <ul className="flex flex-wrap gap-2">
            {examples.examples.map((ex) => (
              <li key={ex.id}>
                <button
                  type="button"
                  lang={ex.lang}
                  onClick={() => showExample(ex.id)}
                  className="rounded-full border border-line px-3 py-1 text-sm hover:bg-surface-2"
                >
                  {ex.question}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function AnswerView({ answered, onSeek }: { answered: Answered; onSeek: (s: number) => void }) {
  const { response } = answered;
  return (
    <article className="flex flex-col gap-3 rounded-lg border border-line bg-surface-2 p-4" aria-label="Answer">
      <p className="text-sm text-muted">
        Q: <span lang="bn">{answered.question}</span>
      </p>
      {response.not_found ? (
        <p>
          <span className="font-medium">Not in this lecture.</span> <span lang="bn">{response.answer}</span>
        </p>
      ) : (
        <p lang="bn" className="leading-relaxed">
          {splitAnswer(response.answer, response.citations).map((part, i) =>
            part.kind === "text" ? (
              <span key={i}>{part.text}</span>
            ) : (
              <button
                key={i}
                type="button"
                onClick={() => onSeek(part.citation.start_s)}
                aria-label={`Source ${part.citation.n}: play from ${spokenTime(part.citation.start_s)}`}
                className="mx-0.5 rounded bg-accent px-1.5 text-xs font-semibold text-on-accent align-super"
              >
                {part.citation.n}
              </button>
            ),
          )}
        </p>
      )}
      {response.citations.length > 0 && (
        <ol className="flex flex-col gap-1 text-sm">
          {response.citations.map((c) => (
            <li key={c.n} className="flex gap-2">
              <span className="font-semibold">[{c.n}]</span>
              <TimeButton seconds={c.start_s} onSeek={onSeek} />
              <span className="text-muted" aria-hidden="true">
                to {formatTime(c.end_s)}
              </span>
              {c.quote && (
                <q lang="bn" className="text-muted">
                  {c.quote}
                </q>
              )}
            </li>
          ))}
        </ol>
      )}
      <p className="text-xs text-muted">
        {answered.source === "example" ? "Pre-answered example" : "Live answer"} · model {response.model}
        {response.cached ? " · cached" : ""}
      </p>
    </article>
  );
}
