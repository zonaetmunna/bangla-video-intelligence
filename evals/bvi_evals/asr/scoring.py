"""ASR scoring: WER/CER (raw and normalised), code-switch split, bootstrap CI,
hallucination check and real-time factor.

Fairness rules (docs/DESIGN.md section 6.3):

- Normalised WER/CER use the *strict* normaliser on both reference and
  hypothesis. Raw WER/CER only collapse whitespace.
- Corpus WER = total errors / total reference words (not a mean of
  per-utterance WERs), so long utterances weigh more, as they should.
- CER counts Unicode code points after NFC, including single spaces between
  words (the same as jiwer). Bangla vowel signs are separate code points, so a
  wrong vowel sign is one character error.
- Code-switch split: substitutions, deletions and hits belong to the language
  of the *reference* token; insertions belong to the language of the
  *hypothesis* token. ``en`` WER is the "English-in-Bangla words" number.
"""

from __future__ import annotations

import random
from collections.abc import Callable, Sequence
from dataclasses import dataclass, field

from bvi_evals.align import Counts, Op, align, count, error_rate
from bvi_evals.normalize import normalize_strict, raw_tokens
from bvi_evals.textlang import TokenLang, token_lang

LANGS: tuple[TokenLang, ...] = ("bn", "en", "other")


@dataclass(frozen=True, slots=True)
class HallucinationRule:
    max_len_ratio: float = 2.0  # hyp words > ratio * ref words
    max_repeats: int = 4  # the same n-gram repeated this many times in a row
    max_ngram: int = 4


@dataclass(slots=True)
class UtteranceScore:
    id: str
    ref: str
    hyp: str
    ref_norm: str
    hyp_norm: str
    words: Counts
    chars: Counts
    words_raw: Counts
    chars_raw: Counts
    by_lang: dict[str, Counts]
    hallucination: bool
    duration_s: float | None = None
    processing_s: float | None = None

    @property
    def wer(self) -> float | None:
        return error_rate(self.words)

    @property
    def cer(self) -> float | None:
        return error_rate(self.chars)

    def to_dict(self) -> dict[str, object]:
        return {
            "id": self.id,
            "ref": self.ref,
            "hyp": self.hyp,
            "ref_norm": self.ref_norm,
            "hyp_norm": self.hyp_norm,
            "wer": _round(self.wer),
            "cer": _round(self.cer),
            "wer_raw": _round(error_rate(self.words_raw)),
            "words": _counts_dict(self.words),
            "chars": _counts_dict(self.chars),
            "by_lang": {k: _counts_dict(v) for k, v in self.by_lang.items()},
            "hallucination": self.hallucination,
            "duration_s": self.duration_s,
            "processing_s": self.processing_s,
        }


def _round(x: float | None, nd: int = 4) -> float | None:
    return None if x is None else round(x, nd)


def _counts_dict(c: Counts) -> dict[str, int]:
    return {"hits": c.hits, "subs": c.subs, "dels": c.dels, "ins": c.ins, "ref_len": c.ref_len}


def chars_of(text: str) -> list[str]:
    return list(text)


def lang_counts(ref_tokens: Sequence[str], hyp_tokens: Sequence[str]) -> dict[str, Counts]:
    """Split word errors by token language (see module docstring)."""
    acc = {lang: [0, 0, 0, 0] for lang in LANGS}  # hits, subs, dels, ins
    for step in align(ref_tokens, hyp_tokens):
        if step.op is Op.INS:
            assert step.hyp_idx is not None
            acc[token_lang(hyp_tokens[step.hyp_idx])][3] += 1
            continue
        assert step.ref_idx is not None
        slot = {Op.MATCH: 0, Op.SUB: 1, Op.DEL: 2}[step.op]
        acc[token_lang(ref_tokens[step.ref_idx])][slot] += 1
    return {lang: Counts(*v) for lang, v in acc.items()}


def has_repeated_ngram(tokens: Sequence[str], max_repeats: int, max_ngram: int) -> bool:
    """True if some n-gram (n <= max_ngram) repeats ``max_repeats`` times in a row."""
    for n in range(1, max_ngram + 1):
        for start in range(len(tokens) - n * max_repeats + 1):
            gram = tuple(tokens[start : start + n])
            reps = 1
            pos = start + n
            while tuple(tokens[pos : pos + n]) == gram:
                reps += 1
                if reps >= max_repeats:
                    return True
                pos += n
    return False


def is_hallucination(
    ref_tokens: Sequence[str], hyp_tokens: Sequence[str], rule: HallucinationRule
) -> bool:
    too_long = len(hyp_tokens) > rule.max_len_ratio * max(len(ref_tokens), 1)
    return too_long or has_repeated_ngram(hyp_tokens, rule.max_repeats, rule.max_ngram)


def score_utterance(
    utt_id: str,
    ref: str,
    hyp: str,
    *,
    normalizer: Callable[[str], str] = normalize_strict,
    rule: HallucinationRule | None = None,
    duration_s: float | None = None,
    processing_s: float | None = None,
) -> UtteranceScore:
    ref_norm, hyp_norm = normalizer(ref), normalizer(hyp)
    ref_w, hyp_w = ref_norm.split(), hyp_norm.split()
    ref_raw, hyp_raw = raw_tokens(ref), raw_tokens(hyp)
    return UtteranceScore(
        id=utt_id,
        ref=ref,
        hyp=hyp,
        ref_norm=ref_norm,
        hyp_norm=hyp_norm,
        words=count(align(ref_w, hyp_w)),
        chars=count(align(chars_of(ref_norm), chars_of(hyp_norm))),
        words_raw=count(align(ref_raw.split(), hyp_raw.split())),
        chars_raw=count(align(chars_of(ref_raw), chars_of(hyp_raw))),
        by_lang=lang_counts(ref_w, hyp_w),
        hallucination=is_hallucination(ref_w, hyp_w, rule or HallucinationRule()),
        duration_s=duration_s,
        processing_s=processing_s,
    )


def total(items: Sequence[UtteranceScore], key: Callable[[UtteranceScore], Counts]) -> Counts:
    acc = Counts()
    for it in items:
        acc = acc + key(it)
    return acc


def bootstrap_ci(
    items: Sequence[UtteranceScore],
    key: Callable[[UtteranceScore], Counts],
    *,
    resamples: int = 1000,
    seed: int = 0,
    level: float = 0.95,
) -> tuple[float, float] | None:
    """Percentile bootstrap CI of the corpus error rate, resampling utterances."""
    if not items:
        return None
    rng = random.Random(seed)
    counts = [key(it) for it in items]
    n = len(counts)
    rates: list[float] = []
    for _ in range(resamples):
        errors = ref_len = 0
        for _ in range(n):
            c = counts[rng.randrange(n)]
            errors += c.errors
            ref_len += c.ref_len
        if ref_len:
            rates.append(errors / ref_len)
    if not rates:
        return None
    rates.sort()
    lo_q = (1 - level) / 2
    lo = rates[int(lo_q * (len(rates) - 1))]
    hi = rates[int((1 - lo_q) * (len(rates) - 1))]
    return (round(lo, 4), round(hi, 4))


@dataclass(slots=True)
class CorpusMetrics:
    n_utterances: int
    wer: float | None
    cer: float | None
    wer_raw: float | None
    cer_raw: float | None
    wer_ci95: tuple[float, float] | None
    cer_ci95: tuple[float, float] | None
    wer_by_lang: dict[str, float | None]
    ref_words_by_lang: dict[str, int]
    en_wer_ci95: tuple[float, float] | None
    hallucinations: int
    audio_s: float | None
    processing_s: float | None
    rtf: float | None
    extra: dict[str, object] = field(default_factory=dict)

    def to_dict(self) -> dict[str, object]:
        return {
            "n_utterances": self.n_utterances,
            "wer": _round(self.wer),
            "cer": _round(self.cer),
            "wer_raw": _round(self.wer_raw),
            "cer_raw": _round(self.cer_raw),
            "wer_ci95": self.wer_ci95,
            "cer_ci95": self.cer_ci95,
            "wer_by_lang": {k: _round(v) for k, v in self.wer_by_lang.items()},
            "ref_words_by_lang": self.ref_words_by_lang,
            "en_wer_ci95": self.en_wer_ci95,
            "hallucinations": self.hallucinations,
            "audio_s": _round(self.audio_s, 3),
            "processing_s": _round(self.processing_s, 3),
            "rtf": _round(self.rtf),
            **self.extra,
        }


def corpus_metrics(
    items: Sequence[UtteranceScore], *, resamples: int = 1000, seed: int = 0
) -> CorpusMetrics:
    words = total(items, lambda u: u.words)
    by_lang = {lang: total(items, lambda u, lang=lang: u.by_lang[lang]) for lang in LANGS}
    durations = [u.duration_s for u in items if u.duration_s is not None]
    procs = [u.processing_s for u in items if u.processing_s is not None]
    audio_s = sum(durations) if durations else None
    proc_s = sum(procs) if procs else None
    timed_all = bool(items) and len(durations) == len(items) == len(procs)
    rtf = proc_s / audio_s if timed_all and audio_s and proc_s is not None else None
    en_items = [u for u in items if u.by_lang["en"].ref_len or u.by_lang["en"].ins]
    return CorpusMetrics(
        n_utterances=len(items),
        wer=error_rate(words),
        cer=error_rate(total(items, lambda u: u.chars)),
        wer_raw=error_rate(total(items, lambda u: u.words_raw)),
        cer_raw=error_rate(total(items, lambda u: u.chars_raw)),
        wer_ci95=bootstrap_ci(items, lambda u: u.words, resamples=resamples, seed=seed),
        cer_ci95=bootstrap_ci(items, lambda u: u.chars, resamples=resamples, seed=seed),
        wer_by_lang={k: error_rate(v) for k, v in by_lang.items()},
        ref_words_by_lang={k: v.ref_len for k, v in by_lang.items()},
        en_wer_ci95=bootstrap_ci(
            en_items, lambda u: u.by_lang["en"], resamples=resamples, seed=seed
        ),
        hallucinations=sum(1 for u in items if u.hallucination),
        audio_s=audio_s,
        processing_s=proc_s,
        rtf=rtf,
    )
