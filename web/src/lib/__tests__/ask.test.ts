import { describe, expect, it, vi } from "vitest";
import { AskError, askLive, askUrl, findExample, splitAnswer } from "../ask";
import type { AskExample } from "../contracts";

const citations = [
  { n: 1, start_s: 21.8, end_s: 27 },
  { n: 2, start_s: 27.4, end_s: 32.9 },
];

describe("splitAnswer", () => {
  it("turns [n] markers into citation parts", () => {
    const parts = splitAnswer("range(5) দেয় [1]। লুপ চলে [2]।", citations);
    expect(parts.map((p) => p.kind)).toEqual(["text", "cite", "text", "cite", "text"]);
    expect(parts[1]).toEqual({ kind: "cite", citation: citations[0] });
  });
  it("keeps unknown markers as text", () => {
    expect(splitAnswer("see [7] and [x]", citations)).toEqual([{ kind: "text", text: "see [7] and [x]" }]);
  });
});

describe("findExample", () => {
  const examples: AskExample[] = [
    {
      id: "a",
      question: "How do I stop a loop early?",
      lang: "en",
      response: { answer: "Use break [1].", not_found: false, citations: [citations[0]], model: "fake" },
    },
  ];
  it("matches the same question with different case and punctuation", () => {
    expect(findExample(examples, "how do i stop a loop early")?.id).toBe("a");
  });
  it("returns null for other questions", () => {
    expect(findExample(examples, "what is a list")).toBeNull();
    expect(findExample(examples, "  ")).toBeNull();
  });
});

describe("askLive", () => {
  it("fills the video id and posts JSON", async () => {
    expect(askUrl("https://x/api/v1/videos/{video_id}/ask", "demo sample")).toBe(
      "https://x/api/v1/videos/demo%20sample/ask",
    );
    const fetchImpl = vi.fn(async () =>
      new Response(JSON.stringify({ answer: "ok [1]", not_found: false, citations, model: "fake" }), {
        status: 200,
      }),
    );
    const res = await askLive("https://x/{video_id}/ask", "v1", { question: "q", lang: "bn" }, { fetchImpl });
    expect(res.answer).toBe("ok [1]");
    const [url, init] = fetchImpl.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("https://x/v1/ask");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({ question: "q", lang: "bn" });
  });

  it("uses the problem+json detail on errors", async () => {
    const fetchImpl = vi.fn(async () =>
      new Response(JSON.stringify({ title: "Bad", detail: "question too long", code: "invalid_input" }), {
        status: 400,
      }),
    );
    await expect(askLive("https://x", "v1", { question: "q" }, { fetchImpl })).rejects.toMatchObject({
      message: "question too long",
      status: 400,
      code: "invalid_input",
    });
  });

  it("explains rate limits and network errors", async () => {
    const limited = vi.fn(async () => new Response("", { status: 429 }));
    await expect(askLive("https://x", "v1", { question: "q" }, { fetchImpl: limited })).rejects.toThrow(/Too many/);
    const offline = vi.fn(async () => {
      throw new TypeError("fetch failed");
    });
    await expect(askLive("https://x", "v1", { question: "q" }, { fetchImpl: offline })).rejects.toBeInstanceOf(AskError);
  });

  it("rejects a reply with the wrong shape", async () => {
    const bad = vi.fn(async () => new Response(JSON.stringify({ text: "hi" }), { status: 200 }));
    await expect(askLive("https://x", "v1", { question: "q" }, { fetchImpl: bad })).rejects.toThrow(/cannot read/);
  });
});
