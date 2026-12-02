/**
 * Optional semantic search for the static demo (docs/CONTRACTS.md section 4.4).
 *
 * `vectors.bin` holds float32, little-endian, L2-normalised rows; row i belongs to doc_ids[i].
 * The query must be embedded with the SAME model in the browser. Today the only browser
 * embedder is `fake-hash-64` (section 6): it is deterministic but has no meaning, so it only
 * proves the code path. A real small in-browser model is a week 4 decision.
 */
import type { SearchIndex } from "./contracts";

export type VectorMeta = NonNullable<SearchIndex["vectors"]>;

export interface VectorTable {
  model: string;
  dim: number;
  docIds: string[];
  rows: Float32Array[];
}

export function parseVectors(buffer: ArrayBuffer, meta: VectorMeta): VectorTable {
  if (meta.dtype !== "float32") throw new Error(`unsupported dtype ${meta.dtype}`);
  const expected = meta.doc_ids.length * meta.dim * 4;
  if (buffer.byteLength !== expected) {
    throw new Error(`vectors.bin has ${buffer.byteLength} bytes, expected ${expected}`);
  }
  const view = new DataView(buffer);
  const rows = meta.doc_ids.map((_, i) => {
    const row = new Float32Array(meta.dim);
    for (let j = 0; j < meta.dim; j++) row[j] = view.getFloat32((i * meta.dim + j) * 4, true);
    return row;
  });
  return { model: meta.model, dim: meta.dim, docIds: [...meta.doc_ids], rows };
}

/** Cosine similarity for L2-normalised vectors is the dot product. */
export function dot(a: ArrayLike<number>, b: ArrayLike<number>): number {
  if (a.length !== b.length) throw new Error(`dimension mismatch ${a.length} vs ${b.length}`);
  let sum = 0;
  for (let i = 0; i < a.length; i++) sum += a[i] * b[i];
  return sum;
}

export interface VectorHit {
  id: string;
  score: number;
}

export function topK(query: ArrayLike<number>, table: VectorTable, k = 5): VectorHit[] {
  return table.rows
    .map((row, i) => ({ id: table.docIds[i], score: dot(query, row) }))
    .sort((a, b) => b.score - a.score)
    .slice(0, k);
}

/** The `fake-hash-64` embedder from docs/CONTRACTS.md section 6, with Web Crypto. */
export async function fakeHash64(text: string): Promise<Float32Array> {
  const enc = new TextEncoder();
  const digests = await Promise.all(
    [0, 1].map((k) => globalThis.crypto.subtle.digest("SHA-256", enc.encode(`${k}:${text}`))),
  );
  const bytes = new Uint8Array(64);
  bytes.set(new Uint8Array(digests[0]), 0);
  bytes.set(new Uint8Array(digests[1]), 32);
  const values = Array.from(bytes, (b) => (b - 127.5) / 127.5);
  const norm = Math.sqrt(values.reduce((s, v) => s + v * v, 0));
  return Float32Array.from(values, (v) => v / norm);
}

export type QueryEmbedder = (text: string) => Promise<Float32Array>;

/** Models that can embed a query in the browser. Semantic search is shown only for these. */
export const BROWSER_EMBEDDERS: Readonly<Record<string, QueryEmbedder>> = {
  "fake-hash-64": fakeHash64,
};

/** True when the model is a test model whose scores mean nothing. */
export function isFakeModel(model: string): boolean {
  return model.startsWith("fake");
}
