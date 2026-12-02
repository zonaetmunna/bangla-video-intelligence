/**
 * Build-time settings. `NEXT_PUBLIC_*` values are put into the static files at build time,
 * so change them and rebuild. Nothing here is secret.
 */

/** Sub-path when the site is not at the domain root (GitHub Pages: "/repo-name"). Set by next.config.ts. */
export const BASE_PATH = (process.env.NEXT_PUBLIC_BASE_PATH ?? "").replace(/\/+$/, "");

/**
 * Optional live "ask" endpoint. `{video_id}` is replaced with the video id. Example:
 * https://api.example.org/api/v1/videos/{video_id}/ask
 * Empty = the demo shows pre-answered example questions only.
 */
export const ASK_ENDPOINT = process.env.NEXT_PUBLIC_ASK_ENDPOINT ?? "";

/** Folder of the static demo files inside public/ (docs/CONTRACTS.md section 8). */
export const DEMO_DIR = "demo";

/** URL of a file in public/, with the base path. Absolute URLs are returned unchanged. */
export function publicUrl(path: string): string {
  if (/^(https?:)?\/\//.test(path) || path.startsWith("data:") || path.startsWith("blob:")) return path;
  return `${BASE_PATH}/${path.replace(/^\/+/, "")}`;
}

/** URL of a demo file, for example demoUrl("demo-sample/subtitles/bn.vtt"). */
export function demoUrl(relative: string): string {
  return publicUrl(`${DEMO_DIR}/${relative.replace(/^\/+/, "")}`);
}
