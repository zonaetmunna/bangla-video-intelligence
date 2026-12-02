"""Test-set loaders. Every loader yields :class:`Utterance` objects.

Sources:

- ``lecture:<dir>``: our hand-checked lecture set (local folder, see
  :func:`load_lecture_folder` for the format).
- ``cv-local:<dir>``: a Common Voice release unpacked on disk
  (``test.tsv`` + ``clips/``).
- ``pairs:<file.jsonl>``: already transcribed pairs ``{"id", "ref", "hyp"}``.
  Handled by the runner, not here (no audio).
- A name from ``evals/asr/datasets.yaml`` with ``kind: hf``: a Hugging Face
  dataset, loaded lazily with the optional ``datasets`` package.

Nothing here downloads anything at import time. Tests only use local folders.
"""

from __future__ import annotations

import csv
import json
from collections.abc import Iterator
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import yaml

from bvi_evals.asr.audio import AUDIO_EXTS, duration_of
from bvi_evals.paths import ASR_DATASETS_YAML, EVALS_DIR


class DatasetError(RuntimeError):
    """A test set is missing, badly formatted, or needs an extra package."""


@dataclass(slots=True)
class Utterance:
    id: str
    reference: str
    audio_path: Path | None = None
    audio_array: Any | None = None  # mono float32 samples
    sampling_rate: int | None = None
    duration_s: float | None = None
    meta: dict[str, Any] = field(default_factory=dict)


@dataclass(frozen=True, slots=True)
class HfSpec:
    name: str
    hf_id: str
    config: str | None
    split: str
    text_field: str
    id_field: str | None = None
    revision: str | None = None
    audio_field: str = "audio"
    trust_remote_code: bool = False
    licence: str | None = None
    notes: str | None = None


# ---------------------------------------------------------------- local lecture


def _read_reference(path: Path) -> str:
    """Read ``reference.txt`` or a ``transcript.json`` (contract shape)."""
    if path.suffix == ".json":
        data = json.loads(path.read_text(encoding="utf-8"))
        segments = data.get("segments") if isinstance(data, dict) else None
        if not isinstance(segments, list):
            raise DatasetError(f"{path}: expected a transcript.json with 'segments'")
        return " ".join(str(s["text"]) for s in segments)
    return path.read_text(encoding="utf-8")


def _find_audio(folder: Path, stem: str) -> Path | None:
    for ext in AUDIO_EXTS:
        p = folder / f"{stem}{ext}"
        if p.is_file():
            return p
    return None


def load_lecture_folder(root: Path) -> Iterator[Utterance]:
    """Load the lecture test set from a local folder.

    Two layouts are accepted (they can be mixed):

    1. One folder per lecture::

           <root>/<item_id>/audio.wav        (or .flac, .mp3, ...)
           <root>/<item_id>/reference.txt    (or reference.json, transcript shape)

    2. Flat pairs::

           <root>/<item_id>.wav
           <root>/<item_id>.txt

    Items are returned sorted by id. A ``manifest.yaml`` in ``root`` is allowed
    (licence and attribution) and is ignored by the loader.
    """
    if not root.is_dir():
        raise DatasetError(f"lecture folder not found: {root}")
    items: dict[str, Utterance] = {}
    for child in sorted(root.iterdir()):
        if child.is_dir():
            audio = _find_audio(child, "audio")
            ref = next(
                (p for p in (child / "reference.txt", child / "reference.json") if p.is_file()),
                None,
            )
            if audio is None or ref is None:
                continue
            items[child.name] = Utterance(
                id=child.name,
                reference=_read_reference(ref),
                audio_path=audio,
                duration_s=duration_of(audio),
            )
        elif child.suffix == ".txt" and child.stem not in items:
            audio = _find_audio(root, child.stem)
            if audio is None:
                continue
            items[child.stem] = Utterance(
                id=child.stem,
                reference=_read_reference(child),
                audio_path=audio,
                duration_s=duration_of(audio),
            )
    if not items:
        raise DatasetError(f"no (audio, reference) pairs found in {root}")
    for key in sorted(items):
        yield items[key]


# ------------------------------------------------------------ Common Voice local


def load_common_voice_local(root: Path, split: str = "test") -> Iterator[Utterance]:
    """Load an unpacked Common Voice release: ``<root>/<split>.tsv`` + ``<root>/clips/``.

    Common Voice is no longer served on the Hugging Face Hub by Mozilla; download
    the Bangla release from the Mozilla data portal and unpack it locally.
    """
    tsv = root / f"{split}.tsv"
    if not tsv.is_file():
        raise DatasetError(f"Common Voice split file not found: {tsv}")
    with tsv.open(encoding="utf-8", newline="") as fh:
        reader = csv.DictReader(fh, delimiter="\t", quoting=csv.QUOTE_NONE)
        for row in reader:
            clip = row.get("path")
            sentence = row.get("sentence")
            if not clip or sentence is None:
                raise DatasetError(f"{tsv}: needs 'path' and 'sentence' columns")
            audio = root / "clips" / clip
            yield Utterance(
                id=Path(clip).stem,
                reference=sentence,
                audio_path=audio,
                meta={"source": "common_voice_local"},
            )


# ------------------------------------------------------------------ Hugging Face


def load_registry(path: Path = ASR_DATASETS_YAML) -> dict[str, HfSpec]:
    """Read ``datasets.yaml`` and return the Hugging Face specs by name."""
    data = yaml.safe_load(path.read_text(encoding="utf-8")) or {}
    out: dict[str, HfSpec] = {}
    for name, entry in (data.get("datasets") or {}).items():
        if entry.get("kind") != "hf":
            continue
        out[name] = HfSpec(
            name=name,
            hf_id=entry["hf_id"],
            config=entry.get("config"),
            split=entry.get("split", "test"),
            text_field=entry["text_field"],
            id_field=entry.get("id_field"),
            revision=entry.get("revision"),
            audio_field=entry.get("audio_field", "audio"),
            trust_remote_code=bool(entry.get("trust_remote_code", False)),
            licence=entry.get("licence"),
            notes=entry.get("notes"),
        )
    return out


def _local_entries(path: Path = ASR_DATASETS_YAML) -> dict[str, Path]:
    """Entries with ``kind: local``. Their ``path`` is relative to ``evals/``."""
    data = yaml.safe_load(path.read_text(encoding="utf-8")) or {}
    return {
        name: EVALS_DIR / entry["path"]
        for name, entry in (data.get("datasets") or {}).items()
        if entry.get("kind") == "local" and entry.get("path")
    }


def load_hf(spec: HfSpec, *, streaming: bool = True) -> Iterator[Utterance]:
    """Stream a Hugging Face dataset split, resampled to 16 kHz.

    Needs the optional ``datasets`` package (``requirements-bench.txt``). This
    downloads data, so tests never call it (mark such tests ``slow``).
    """
    try:
        import datasets  # type: ignore[import-not-found]
    except ImportError as exc:
        raise DatasetError(
            "the 'datasets' package is not installed; run: pip install -r requirements-bench.txt"
        ) from exc

    kwargs: dict[str, Any] = {"split": spec.split, "streaming": streaming}
    if spec.revision:
        kwargs["revision"] = spec.revision
    if spec.trust_remote_code:
        kwargs["trust_remote_code"] = True
    ds = datasets.load_dataset(spec.hf_id, spec.config, **kwargs)
    ds = ds.cast_column(spec.audio_field, datasets.Audio(sampling_rate=16000))
    for i, row in enumerate(ds):
        audio = row[spec.audio_field]
        array, sr = _audio_from_row(audio)
        utt_id = str(row[spec.id_field]) if spec.id_field else f"{spec.name}-{i:06d}"
        yield Utterance(
            id=utt_id,
            reference=str(row[spec.text_field]),
            audio_array=array,
            sampling_rate=sr,
            duration_s=len(array) / sr if sr else None,
            meta={"source": spec.hf_id, "index": i},
        )


def _audio_from_row(audio: Any) -> tuple[Any, int]:
    """Support both the old dict form and the newer AudioDecoder object."""
    if isinstance(audio, dict):
        return audio["array"], int(audio["sampling_rate"])
    samples = audio.get_all_samples()  # datasets >= 4 (torchcodec)
    data = samples.data.numpy()
    return data.mean(axis=0) if data.ndim == 2 else data, int(samples.sample_rate)


# ----------------------------------------------------------------- resolution


def resolve(name: str) -> Iterator[Utterance]:
    """Turn a dataset argument into utterances.

    ``lecture:<dir>``, ``cv-local:<dir>`` or a name from ``datasets.yaml``.
    """
    if name.startswith("lecture:"):
        return load_lecture_folder(Path(name.removeprefix("lecture:")))
    if name.startswith("cv-local:"):
        return load_common_voice_local(Path(name.removeprefix("cv-local:")))
    local = _local_entries()
    if name in local:
        return load_lecture_folder(local[name])
    registry = load_registry()
    if name not in registry:
        known = ", ".join(sorted([*registry, *local])) or "(none)"
        raise DatasetError(
            f"unknown dataset {name!r}. Use lecture:<dir>, cv-local:<dir> or one of: {known}"
        )
    return load_hf(registry[name])


def dataset_label(name: str) -> str:
    """Short stable label for result files and the report table.

    Override it with ``--label`` on the CLI when you have more than one local set.
    """
    if name.startswith("lecture:"):
        return "bvi-lecture"
    if name.startswith("cv-local:"):
        return "cv-bn"
    return name
