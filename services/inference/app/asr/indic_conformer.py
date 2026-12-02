"""IndicConformer backend (placeholder).

``ai4bharat/indic-conformer-600m-multilingual`` runs through ONNX (HF ``trust_remote_code``)
or NeMo. NeMo has no Python 3.14 wheel yet, so this backend is a stub until week 2.

It already shows how a short-input model plugs in: ``max_input_s = 30`` makes the service cut
long audio into overlapping windows (app/chunking.py) before calling ``transcribe``.

TODO(week 2): load the ONNX export with onnxruntime, run CTC decoding, return one RawSegment
per window (IndicConformer gives no word times; see DESIGN.md section 3.1 step 7).
"""

from __future__ import annotations

from app.asr.base import DecodeOptions, RawSegment
from app.audio import AudioClip
from app.errors import ModelUnavailable


class IndicConformerAsr:
    max_input_s: float | None = 30.0

    def __init__(self, model_id: str) -> None:
        self.model_id = model_id

    @property
    def model_revision(self) -> str | None:
        return None

    def transcribe(self, clip: AudioClip, options: DecodeOptions) -> list[RawSegment]:
        raise ModelUnavailable(
            f"{self.model_id!r}: the IndicConformer backend is not implemented yet (TODO week 2)"
        )
