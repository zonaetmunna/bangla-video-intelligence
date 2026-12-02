# web (Next.js)

Demo site and self-host UI. Owner: builder D.
Stack: Next.js (App Router) + React + TypeScript + Tailwind, Shaka Player, MiniSearch, Vitest.

## Commands

```bash
cd web
pnpm install          # already done by the scaffold
pnpm dev              # http://localhost:3000
pnpm test             # Vitest unit tests
pnpm lint
pnpm typecheck
pnpm build:static     # static export to out/ (the zero-cost demo for GitHub Pages)
```

Notes:
- Data shapes are in `src/lib/contracts.ts`. They mirror `../contracts/schemas/`.
- Static demo files go in `public/demo/` (layout in `../docs/CONTRACTS.md` section 8).
- `next.config.ts` reads `NEXT_OUTPUT` (`export` or `standalone`). Cache Components / PPR are off because they do not work with static export.
- This Next.js version (16) changed some APIs. Read `node_modules/next/dist/docs/` before using a new API (see `AGENTS.md`).
