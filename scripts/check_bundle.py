"""Check a static demo bundle (docs/CONTRACTS.md section 8) against the contracts.

Usage: python scripts/check_bundle.py <bundle-dir>

It checks:
- every JSON file against its JSON Schema in contracts/schemas/;
- every .vtt file with the shared WebVTT rules (bvi_text.check_vtt);
- vectors.bin: size, unit length, and, for fake-hash-64, the exact contract vectors;
- that segments, chunks and chapters line up with the transcript.

Needs: jsonschema and bvi_text (the inference venv has both). Exit code 1 on any problem.
"""

from __future__ import annotations

import json
import math
import struct
import sys
from pathlib import Path

from jsonschema import Draft202012Validator
from referencing import Registry, Resource

ROOT = Path(__file__).resolve().parent.parent
SCHEMAS = ROOT / "contracts" / "schemas"
sys.path.insert(0, str(ROOT / "contracts" / "tests"))
sys.path.insert(0, str(ROOT / "services" / "inference" / "libs" / "bvi-text" / "src"))

from bvi_text import check_vtt
from fake_embed import fake_hash_64


def load(path: Path) -> object:
    return json.loads(path.read_text(encoding="utf-8"))


def validators() -> dict[str, Draft202012Validator]:
    registry: Registry = Registry()
    for path in SCHEMAS.glob("*.schema.json"):
        res = Resource.from_contents(load(path))
        registry = registry.with_resource(path.name, res).with_resource(
            res.contents["$id"], res
        )
    return {
        name: Draft202012Validator(
            load(SCHEMAS / f"{name}.schema.json"), registry=registry
        )
        for name in (
            "search-index",
            "transcript",
            "chapters",
            "quiz",
            "ask-examples",
            "bench",
        )
    }


class Checker:
    def __init__(self, bundle: Path) -> None:
        self.bundle = bundle
        self.problems: list[str] = []
        self.checked = 0
        self.v = validators()

    def fail(self, msg: str) -> None:
        self.problems.append(msg)

    def schema(self, name: str, path: Path) -> object | None:
        if not path.exists():
            return None
        data = load(path)
        self.checked += 1
        for err in self.v[name].iter_errors(data):
            where = "/".join(str(p) for p in err.absolute_path)
            self.fail(f"{path.relative_to(self.bundle)}: {where}: {err.message}")
        return data

    def run(self) -> None:
        index = self.schema("search-index", self.bundle / "search-index.json")
        if index is None:
            self.fail("search-index.json is missing")
            return
        assert isinstance(index, dict)
        self.schema("bench", self.bundle / "bench.json")
        for video in index["videos"]:
            self.video(video["video_id"], index)
        self.vectors(index)

    def video(self, vid: str, index: dict) -> None:
        vdir = self.bundle / vid
        bn = self.schema("transcript", vdir / "transcript.bn.json")
        if bn is None:
            self.fail(f"{vid}: transcript.bn.json is missing")
            return
        assert isinstance(bn, dict)
        starts = {s["start_s"] for s in bn["segments"]}
        en = self.schema("transcript", vdir / "transcript.en.json")
        if isinstance(en, dict) and len(en["segments"]) != len(bn["segments"]):
            self.fail(
                f"{vid}: en has {len(en['segments'])} segments, bn has {len(bn['segments'])}"
            )
        chapters = self.schema("chapters", vdir / "chapters.json")
        if isinstance(chapters, dict):
            for c in chapters["chapters"]:
                if c["start_s"] not in starts:
                    self.fail(
                        f"{vid}: chapter at {c['start_s']} s does not start on a segment"
                    )
        self.schema("quiz", vdir / "quiz.json")
        self.schema("ask-examples", vdir / "ask-examples.json")
        for lang in ("bn", "en"):
            vtt = vdir / "subtitles" / f"{lang}.vtt"
            if vtt.exists():
                self.checked += 1
                for p in check_vtt(vtt.read_text(encoding="utf-8")):
                    self.fail(f"{vid}/subtitles/{lang}.vtt: {p}")
        docs = [d for d in index["documents"] if d["video_id"] == vid]
        seg_docs = [d for d in docs if d["kind"] == "segment"]
        if len(seg_docs) != len(bn["segments"]):
            self.fail(
                f"{vid}: {len(seg_docs)} segment docs for {len(bn['segments'])} segments"
            )
        if not any(d["kind"] == "chunk" for d in docs):
            self.fail(f"{vid}: no chunk documents in search-index.json")

    def vectors(self, index: dict) -> None:
        meta = index.get("vectors")
        if not meta:
            return
        raw = (self.bundle / meta["file"]).read_bytes()
        self.checked += 1
        dim, ids = meta["dim"], meta["doc_ids"]
        if len(raw) != len(ids) * dim * 4:
            self.fail(
                f"vectors.bin has {len(raw)} bytes, expected {len(ids) * dim * 4}"
            )
            return
        texts = {d["id"]: d["text"] for d in index["documents"]}
        for i, doc_id in enumerate(ids):
            row = struct.unpack_from(f"<{dim}f", raw, i * dim * 4)
            if abs(math.sqrt(sum(x * x for x in row)) - 1) > 1e-3:
                self.fail(f"vectors.bin row {i} ({doc_id}) is not unit length")
            if doc_id not in texts:
                self.fail(f"vectors.bin row {i}: unknown doc id {doc_id}")
            elif meta["model"] == "fake-hash-64":
                want = fake_hash_64(texts[doc_id])
                if max(abs(a - b) for a, b in zip(row, want, strict=True)) > 1e-5:
                    self.fail(
                        f"vectors.bin row {i} ({doc_id}) is not the fake-hash-64 vector"
                    )


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        print(__doc__)
        return 2
    c = Checker(Path(argv[1]).resolve())
    c.run()
    for p in c.problems:
        print(f"FAIL {p}")
    status = "OK" if not c.problems else f"{len(c.problems)} problem(s)"
    print(f"check_bundle: {c.checked} files checked, {status}")
    return 0 if not c.problems else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
