import type { NextConfig } from "next";

// NEXT_OUTPUT=export     -> static site for the zero-cost demo (GitHub Pages).
// NEXT_OUTPUT=standalone -> small server bundle for the Docker image.
// unset                  -> normal `next build` / `next start`.
const output = process.env.NEXT_OUTPUT as NextConfig["output"] | undefined;

// NEXT_BASE_PATH: set it when the site is not at the domain root,
// for example "/bangla-video-intelligence" on GitHub Pages. Empty = root.
const basePath = (process.env.NEXT_BASE_PATH ?? "").replace(/\/+$/, "");

// cacheComponents / partial prerendering are off on purpose: they cannot be used with
// `output: "export"`, and the static demo is the main deploy target.
const nextConfig: NextConfig = {
  output,
  basePath: basePath || undefined,
  // Static hosts (GitHub Pages) serve folder/index.html, so export /video/x/ as a folder.
  trailingSlash: output === "export",
  env: {
    // Client code builds URLs to files in public/ with this (see src/lib/config.ts).
    NEXT_PUBLIC_BASE_PATH: basePath,
  },
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
