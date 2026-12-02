import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { dot, fakeHash64, parseVectors, topK, type VectorMeta } from "../vectors";

const root = join(__dirname, "..", "..", "..", "..");

interface Golden {
  dim: number;
  cases: { text: string; first8: number[] }[];
}

describe("fake-hash-64", () => {
  it("matches the golden vectors in contracts/fakes (same as Go and Python)", async () => {
    const golden = JSON.parse(
      readFileSync(join(root, "contracts", "fakes", "fake-hash-64.json"), "utf-8"),
    ) as Golden;
    expect(golden.cases.length).toBeGreaterThan(0);
    for (const c of golden.cases) {
      const v = await fakeHash64(c.text);
      expect(v.length).toBe(golden.dim);
      c.first8.forEach((x, i) => expect(v[i]).toBeCloseTo(x, 5));
      expect(dot(v, v)).toBeCloseTo(1, 5);
    }
  });
});

function meta(ids: string[], dim: number): VectorMeta {
  return { model: "test", dim, dtype: "float32", byte_order: "little", normalized: true, file: "vectors.bin", doc_ids: ids };
}

describe("vectors.bin", () => {
  it("reads little-endian float32 rows and ranks by dot product", () => {
    const buf = new ArrayBuffer(3 * 2 * 4);
    const view = new DataView(buf);
    [1, 0, 0, 1, 0.6, 0.8].forEach((v, i) => view.setFloat32(i * 4, v, true));
    const table = parseVectors(buf, meta(["a", "b", "c"], 2));
    expect(Array.from(table.rows[2])).toEqual([Math.fround(0.6), Math.fround(0.8)]);
    const hits = topK([0, 1], table, 2);
    expect(hits.map((h) => h.id)).toEqual(["b", "c"]);
  });

  it("rejects a file with the wrong size", () => {
    expect(() => parseVectors(new ArrayBuffer(10), meta(["a"], 2))).toThrow(/expected 8/);
  });

  it("rejects vectors of different sizes", () => {
    expect(() => dot([1, 2], [1])).toThrow(/dimension/);
  });
});
