"use client";

/** Multiple-choice quiz. Each question can jump to the part of the video it comes from. */
import { useState } from "react";
import type { Quiz, QuizQuestion } from "@/lib/contracts";
import { formatTime, spokenTime } from "@/lib/time";

interface Props {
  quiz: Quiz | null;
  onSeek: (seconds: number) => void;
}

export default function QuizView({ quiz, onSeek }: Props) {
  const [checked, setChecked] = useState<Record<string, number>>({});
  if (!quiz || quiz.questions.length === 0) return <p className="text-muted">No quiz for this lecture yet.</p>;

  const answered = Object.keys(checked).length;
  const correct = quiz.questions.filter((q) => checked[q.id] === q.answer_idx).length;

  return (
    <div className="flex flex-col gap-4">
      <p aria-live="polite" className="text-sm text-muted">
        {answered === 0
          ? `${quiz.questions.length} questions. Pick an answer and press Check.`
          : `Score: ${correct} of ${answered} checked (${quiz.questions.length} questions).`}
      </p>
      <ol className="flex flex-col gap-4">
        {quiz.questions.map((q, i) => (
          <li key={q.id}>
            <QuestionCard
              number={i + 1}
              question={q}
              onCheck={(choice) => setChecked((c) => ({ ...c, [q.id]: choice }))}
              onSeek={onSeek}
            />
          </li>
        ))}
      </ol>
      {answered > 0 && (
        <button type="button" onClick={() => setChecked({})} className="self-start text-sm text-accent underline">
          Reset quiz
        </button>
      )}
    </div>
  );
}

function QuestionCard({
  number,
  question,
  onCheck,
  onSeek,
}: {
  number: number;
  question: QuizQuestion;
  onCheck: (choice: number) => void;
  onSeek: (seconds: number) => void;
}) {
  const [choice, setChoice] = useState<number | null>(null);
  const [result, setResult] = useState<"right" | "wrong" | null>(null);
  const name = `quiz-${question.id}`;

  return (
    <fieldset className="flex flex-col gap-2 rounded-lg border border-line p-4">
      <legend lang={question.lang} className="px-1 font-medium">
        {number}. {question.question}
      </legend>
      {question.options.map((opt, i) => (
        <label key={i} lang={question.lang} className="flex cursor-pointer items-center gap-2 rounded px-2 py-1 hover:bg-surface-2">
          <input
            type="radio"
            name={name}
            value={i}
            checked={choice === i}
            onChange={() => {
              setChoice(i);
              setResult(null);
            }}
            className="accent-accent"
          />
          {opt}
        </label>
      ))}
      <div className="flex flex-wrap items-center gap-3 pt-1">
        <button
          type="button"
          disabled={choice === null}
          onClick={() => {
            if (choice === null) return;
            setResult(choice === question.answer_idx ? "right" : "wrong");
            onCheck(choice);
          }}
          className="rounded-md bg-accent px-3 py-1.5 text-sm font-medium text-on-accent disabled:opacity-60"
        >
          Check
        </button>
        <button
          type="button"
          onClick={() => onSeek(question.source.start_s)}
          aria-label={`Watch the source, from ${spokenTime(question.source.start_s)}`}
          className="text-sm text-accent underline"
        >
          Watch the source ({formatTime(question.source.start_s)})
        </button>
      </div>
      <div aria-live="polite">
        {result && (
          <p className={result === "right" ? "text-ok-fg" : "text-warn-fg"}>
            {result === "right" ? "Correct." : `Not quite. The answer is: `}
            {result === "wrong" && <span lang={question.lang}>{question.options[question.answer_idx]}</span>}
            {question.explanation && (
              <span lang={question.lang} className="block text-sm text-muted">
                {question.explanation}
              </span>
            )}
          </p>
        )}
      </div>
    </fieldset>
  );
}
