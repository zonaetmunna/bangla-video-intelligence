# web (Next.js)

The static demo site and the future self-host UI. Owner: builder D.
Stack: Next.js 16 (App Router) + React 19 + TypeScript + Tailwind 4, Shaka Player, MiniSearch, Vitest.

## What the demo has

- **Home page**: what the project is, the list of lectures, search across all lectures, and the ASR benchmark table.
- **Video page** (`/video/<video_id>/`):
  - Player. HLS or DASH goes through Shaka Player. MP4 uses the normal `<video>` element. Bangla and English subtitle tracks.
  - Clickable transcript. Click a line to jump there. The line that is playing is highlighted and kept in view ("Follow video"). Lines with low ASR confidence get a dotted underline.
  - Chapters sidebar. The current chapter is marked.
  - Search in the lecture. Keyword search with MiniSearch. "Meaning" (semantic) search shows only when `vectors.bin` exists and the browser can embed the query with the same model.
  - "Ask the lecture". It calls a live endpoint if one is set. If not, it shows pre-answered example questions. Citations `[n]` are buttons that jump the player.
  - Quiz. Each question has a "Watch the source" button.
  - Deep links: `/video/demo-sample/?t=83` starts at 1:23.
- Accessibility: skip link, visible focus, keyboard tabs (arrow keys), real buttons, `aria-current` for the current line and chapter, live regions for results, `lang="bn"` on Bangla text, colour contrast of at least 4.5:1 in light and dark mode, and captions with a dark background.
- Bangla font: Noto Sans Bengali is bundled in `src/app/fonts/` (SIL OFL 1.1, see `OFL.txt`) and loaded with `next/font/local`. The build needs no network.

## Commands

```bash
cd web
pnpm install          # already done by the scaffold
pnpm dev              # http://localhost:3000
pnpm test             # Vitest unit tests (no network)
pnpm lint
pnpm typecheck
pnpm build            # normal build
pnpm build:static     # static export to out/ (the zero-cost demo for GitHub Pages)
pnpm sample:data      # rebuild the SAMPLE files in public/demo/ from scripts/build-sample-data.mts
pnpm sample:video     # make the SAMPLE test video (needs ffmpeg; skips without it)
```

To try the static export locally, serve `out/` with a server that supports HTTP range requests (needed to seek in an MP4). `python3 -m http.server` does NOT support them, so seeking will not work with it.

## Settings (build time)

| Variable | What |
| --- | --- |
| `NEXT_OUTPUT` | `export` (static site) or `standalone` (Docker). Empty = normal build. |
| `NEXT_BASE_PATH` | Sub-path when the site is not at the domain root, for example `/bangla-video-intelligence` on GitHub Pages. |
| `BVI_DEMO_DIR` | Read the demo data from another folder at build time (default `public/demo`). `scripts/smoke.sh` uses it to build the site from an exported bundle. The same variable makes `src/lib/__tests__/sample-data.test.ts` check that folder. |
| `NEXT_PUBLIC_ASK_ENDPOINT` | Optional live "ask" URL. `{video_id}` is replaced, for example `https://api.example.org/api/v1/videos/{video_id}/ask`. The page sends `POST` with `Accept: application/json` (the JSON mode of `/videos/{id}/ask` in `contracts/openapi/api.yaml`). Empty = example questions only. |

## Data files

The site reads the files in `public/demo/` at build time (layout in `../docs/CONTRACTS.md` section 8):

```text
public/demo/
  search-index.json          # videos + documents (+ optional vectors)
  vectors.bin                # optional
  bench.json                 # benchmark table (web only, see below)
  {video_id}/
    transcript.bn.json
    transcript.en.json       # optional
    chapters.json
    quiz.json
    ask-examples.json        # pre-answered questions (web only, see below)
    subtitles/bn.vtt
    subtitles/en.vtt
    video.mp4                # or hls/master.m3u8; the path comes from manifest_url in search-index.json
```

Two files are not in `contracts/` yet: `ask-examples.json` and `bench.json`. Their TypeScript shapes are in `src/lib/contracts.ts` (`AskExamples`, `BenchTable`). They should move into `contracts/schemas/`.

### The SAMPLE dataset

`demo-sample` is **made up**. The video is a generated test pattern with no speech. The Bangla text, chapters, quiz and answers were written by hand. The title, the attribution and a banner on the pages say "SAMPLE". The benchmark table has no numbers yet. It says "pending", never fake values.

The root `.gitignore` ignores `*.mp4`, so `video.mp4` is not committed. Run `pnpm sample:video` after a clone. Without the file, the page still works and the player shows a clear message.

## Code layout

```text
src/app/                 pages (home, video/[id], not-found), layout, CSS, fonts
src/components/          Player, Transcript, ChapterList, SearchPanel, AskPanel, QuizView, Tabs, ...
src/lib/contracts.ts     types that mirror ../contracts/schemas and the OpenAPI ask shapes
src/lib/validate.ts      runtime checks (rejects an unknown MAJOR schema_version)
src/lib/server/          build-time loader for public/demo/ (uses node:fs, server only)
src/lib/search.ts        MiniSearch keyword search and highlighting
src/lib/vectors.ts       vectors.bin reader, cosine top-k, fake-hash-64 embedder
src/lib/ask.ts           live ask client, [n] citation parsing, example matching
src/lib/webvtt.ts        WebVTT writer and checker (same rules as contracts/tests/test_webvtt.py)
src/lib/time.ts          time formatting, active line lookup, ?t= parsing
scripts/                 SAMPLE data and video generators
```

Notes:

- This Next.js version (16) changed some APIs. Read `node_modules/next/dist/docs/` before using a new API (see `AGENTS.md`).
- Cache Components / PPR are off because they do not work with static export.
- `tsconfig.json` and ESLint skip `public/`, because HLS segments are named `*.ts`.
- API mode (reading from the Go API instead of `public/demo/`) is not built yet. `src/lib/bundle.ts` has the shape both modes should fill.
