import random

import jiwer
import pytest

from bvi_evals.asr.scoring import (
    HallucinationRule,
    bootstrap_ci,
    corpus_metrics,
    has_repeated_ngram,
    is_hallucination,
    lang_counts,
    score_utterance,
)
from bvi_evals.textlang import token_lang


def test_token_lang() -> None:
    assert token_lang("আমি") == "bn"
    assert token_lang("৩") == "bn"
    assert token_lang("function") == "en"
    assert token_lang("api-র") == "bn"
    assert token_lang("+") == "other"


def test_wer_cer_simple() -> None:
    s = score_utterance("u1", "আমি ভাত খাই", "আমি ভাত খাই")
    assert s.wer == 0 and s.cer == 0
    s = score_utterance("u2", "আমি ভাত খাই", "আমি মাছ খাই")
    assert s.wer == pytest.approx(1 / 3)
    # "ভাত" -> "মাছ": 3 code points differ (ভ/ম, া same, ত/ছ) -> 2 subs
    assert s.chars.subs == 2
    assert s.cer == pytest.approx(2 / len("আমি ভাত খাই"))


def test_normalisation_is_applied_to_both_sides() -> None:
    s = score_utterance("u", "আমি ভাত খাই।", "আমি  ভাত খাই")
    assert s.wer == 0
    assert s.words_raw.errors == 1  # "খাই।" vs "খাই" differ before normalising


def test_matches_jiwer_on_random_text() -> None:
    rng = random.Random(3)
    vocab = ["আমি", "তুমি", "loop", "ভাত", "কোড", "data"]
    for _ in range(100):
        ref = " ".join(rng.choice(vocab) for _ in range(rng.randint(1, 10)))
        hyp = " ".join(rng.choice(vocab) for _ in range(rng.randint(0, 10)))
        s = score_utterance("u", ref, hyp)
        if hyp:
            assert s.wer == pytest.approx(jiwer.wer(ref, hyp))
            assert s.cer == pytest.approx(jiwer.cer(ref, hyp))
        else:
            assert s.wer == 1.0


def test_code_switch_split() -> None:
    ref = "এই function টা loop চালায়".split()
    hyp = "এই ফাংশন টা loop চালায় now".split()
    by = lang_counts(ref, hyp)
    assert by["en"].subs == 1  # function -> ফাংশন counts against English
    assert by["en"].hits == 1  # loop
    assert by["en"].ins == 1  # extra "now" is an English insertion
    assert by["en"].ref_len == 2
    assert by["bn"].ref_len == 3 and by["bn"].errors == 0


def test_hallucination_rules() -> None:
    rule = HallucinationRule()
    assert has_repeated_ngram("ক খ ক খ ক খ ক খ".split(), 4, 4)
    assert not has_repeated_ngram("ক খ ক খ ক খ".split(), 4, 4)
    assert is_hallucination(["a"], ["a", "b", "c"], rule)  # 3 > 2 * 1
    assert not is_hallucination(["a", "b"], ["a", "c"], rule)


def test_corpus_wer_weights_by_length() -> None:
    items = [
        score_utterance("long", "এক দুই তিন চার পাঁচ ছয় সাত আট নয় দশ", "এক দুই তিন চার পাঁচ ছয় সাত আট নয় দশ"),
        score_utterance("short", "হ্যাঁ", "না"),
    ]
    m = corpus_metrics(items, resamples=50)
    assert m.wer == pytest.approx(1 / 11)  # not the mean (0 + 1) / 2
    assert m.n_utterances == 2


def test_rtf_needs_all_timings() -> None:
    a = score_utterance("a", "ক", "ক", duration_s=10, processing_s=1)
    b = score_utterance("b", "খ", "খ", duration_s=10, processing_s=3)
    assert corpus_metrics([a, b], resamples=10).rtf == pytest.approx(0.2)
    c = score_utterance("c", "গ", "গ", duration_s=10)
    assert corpus_metrics([a, c], resamples=10).rtf is None


def test_bootstrap_ci_is_deterministic_and_brackets_estimate() -> None:
    rng = random.Random(1)
    vocab = ["ক", "খ", "গ", "ঘ"]
    items = []
    for i in range(40):
        ref = " ".join(rng.choice(vocab) for _ in range(8))
        hyp = " ".join(w if rng.random() > 0.2 else "ঙ" for w in ref.split())
        items.append(score_utterance(str(i), ref, hyp))
    ci1 = bootstrap_ci(items, lambda u: u.words, resamples=300, seed=5)
    ci2 = bootstrap_ci(items, lambda u: u.words, resamples=300, seed=5)
    assert ci1 == ci2
    m = corpus_metrics(items, resamples=300, seed=5)
    assert ci1 is not None and ci1[0] <= m.wer <= ci1[1]
    assert bootstrap_ci([], lambda u: u.words) is None


def test_metrics_dict_has_expected_keys() -> None:
    d = corpus_metrics([score_utterance("a", "ক loop", "ক loop")], resamples=10).to_dict()
    for key in (
        "wer",
        "cer",
        "wer_raw",
        "cer_raw",
        "wer_ci95",
        "wer_by_lang",
        "hallucinations",
        "rtf",
    ):
        assert key in d
    assert d["wer_by_lang"]["en"] == 0
