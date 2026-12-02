import type { NextConfig } from "next";

// NEXT_OUTPUT=export     -> static site for the zero-cost demo (GitHub Pages).
// NEXT_OUTPUT=standalone -> small server bundle for the Docker image.
// unset                  -> normal `next build` / `next start`.
const output = process.env.NEXT_OUTPUT as NextConfig["output"] | undefined;

// cacheComponents / partial prerendering are off on purpose: they cannot be used with
// `output: "export"`, and the static demo is the main deploy target.
const nextConfig: NextConfig = {
  output,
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
