/**
 * "Ask the lecture". Two modes:
 * - live: POST to ASK_ENDPOINT (the Go API or a small free serverless function), JSON mode;
 * - static: pick a pre-answered example from ask-examples.json. No network.
 */
import type { AskExample, AskRequest, AskResponse, Citation, Problem } from "./contracts";
import { normalizeForSearch } from "./normalize";
import { parseAskResponse } from "./validate";

export class AskError extends Error {
  constructor(
    message: string,
    readonly status?: number,
    readonly code?: string,
  ) {
    super(message);
    this.name = "AskError";
  }
}

export function askUrl(endpoint: string, videoId: string): string {
  return endpoint.replaceAll("{video_id}", encodeURIComponent(videoId));
}

export async function askLive(
  endpoint: string,
  videoId: string,
  request: AskRequest,
  options: { signal?: AbortSignal; fetchImpl?: typeof fetch } = {},
): Promise<AskResponse> {
  const doFetch = options.fetchImpl ?? fetch;
  let res: Response;
  try {
    res = await doFetch(askUrl(endpoint, videoId), {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(request),
      signal: options.signal,
    });
  } catch (err) {
    if ((err as Error).name === "AbortError") throw new AskError("The request was stopped.");
    throw new AskError("Could not reach the answer service. Check your connection and try again.");
  }
  if (!res.ok) {
    let problem: Problem = {};
    try {
      problem = (await res.json()) as Problem;
    } catch {
      // Not problem+json; use the status only.
    }
    const message =
      res.status === 429
        ? "Too many questions right now. Please wait a minute and try again."
        : problem.detail || problem.title || `The answer service returned an error (${res.status}).`;
    throw new AskError(message, res.status, problem.code);
  }
  try {
    return parseAskResponse(await res.json());
  } catch {
    throw new AskError("The answer service sent a reply this page cannot read.");
  }
}

export type AnswerPart = { kind: "text"; text: string } | { kind: "cite"; citation: Citation };

/**
 * Splits "... loop [1] and [2]." into text parts and citation parts.
 * A marker with no matching citation stays plain text (the server drops bad citations).
 */
export function splitAnswer(answer: string, citations: readonly Citation[]): AnswerPart[] {
  const byN = new Map(citations.map((c) => [c.n, c]));
  const parts: AnswerPart[] = [];
  const pushText = (text: string) => {
    if (!text) return;
    const last = parts[parts.length - 1];
    if (last?.kind === "text") last.text += text;
    else parts.push({ kind: "text", text });
  };
  let lastIndex = 0;
  for (const m of answer.matchAll(/\[(\d+)\]/g)) {
    pushText(answer.slice(lastIndex, m.index));
    const citation = byN.get(Number(m[1]));
    if (citation) parts.push({ kind: "cite", citation });
    else pushText(m[0]);
    lastIndex = (m.index ?? 0) + m[0].length;
  }
  pushText(answer.slice(lastIndex));
  return parts;
}

/** Finds a pre-answered example with the same question (after normalising). */
export function findExample(examples: readonly AskExample[], question: string): AskExample | null {
  const q = normalizeForSearch(question);
  if (!q) return null;
  return examples.find((e) => normalizeForSearch(e.question) === q) ?? null;
}
