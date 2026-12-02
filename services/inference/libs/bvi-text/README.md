# bvi-text

Small shared Bangla text tools for Bangla Video Intelligence. Pure Python, standard library
only, Python 3.12 or newer. Licence: Apache-2.0.

It has two parts:

- `bvi_text.normalize(text, mode)`: Bangla text normalisation (DESIGN.md section 3.2).
- `bvi_text.segments_to_vtt(segments)`: a WebVTT writer that follows the subtitle rules in
  CONTRACTS.md section 5.

The inference service and the eval harness both use it, so WER scoring and the pipeline
normalise text in exactly the same way.

## Normalisation

```python
from bvi_text import normalize

normalize("আজ আমরা Loop শিখব, ঠিক আছে?")  # display: 'আজ আমরা Loop শিখব, ঠিক আছে?'
normalize("আজ আমরা Loop শিখব, ঠিক আছে?", "strict")  # strict:  'আজ আমরা loop শিখব ঠিক আছে'
```

| Rule | display | strict |
|---|---|---|
| Unicode NFC | yes | yes |
| Nukta letters (U+09DC, U+09DD, U+09DF) become base letter + U+09BC (the NFC form) | yes | yes |
| Khanda ta: ta + virama + ZWJ becomes U+09CE | yes | yes |
| Remove zero-width space, word joiner, BOM, soft hyphen, LRM, RLM | yes | yes |
| Remove ZWJ and ZWNJ | no | yes |
| Punctuation: apostrophes deleted, other punctuation and `\|` become a space | no | yes |
| ASCII digits become Bangla digits | no | yes |
| Lower-case (Latin) | no | yes |
| Collapse whitespace and trim | yes | yes |

Other helpers: `detect_lang(text)` returns `bn`, `en` or `mixed` from the script of the
letters. `to_bangla_digits` and `to_ascii_digits` convert digits.

**Golden cases.** `tests/cases.json` uses the format of
`contracts/normalize/cases.schema.json`. The tests also run every case in
`contracts/normalize/cases.json`. The Go normaliser in `api/` should pass the same cases.
Note: Go and Python may ship different Unicode versions; that only matters for very new
punctuation characters.

## WebVTT

```python
from bvi_text import check_vtt, segments_to_vtt

segments = [{"idx": 0, "start_s": 0.0, "end_s": 3.2, "text": "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব।"}]
vtt = segments_to_vtt(segments, mpegts=0)  # mpegts=None for side-loaded files
assert check_vtt(vtt) == []  # the contract rules, reusable in any test
```

What the writer does:

- breaks lines at spaces, at most 2 lines of 42 characters (Unicode code points);
- splits long segments into several cues of at most 7 seconds. Times come from word
  timestamps when they match the words, otherwise from the character count. Cuts are
  balanced, so you do not get a tiny last cue;
- makes short cues (under 1 second) longer by using free time, merging with a neighbour, or
  borrowing time from a long neighbour;
- clips overlaps, escapes `&`, `<`, `>`, and numbers cues 0, 1, 2, ...

When a segment is split, the cue ids no longer equal the input `idx`. Call
`subtitle_segments(segments)` to get subtitle-sized segments whose `idx` equals the cue id,
and save those in `transcript.json`.

Limits: a word longer than 42 characters (for example a URL) is cut at a safe point (never
before a vowel sign, never after a virama), and the parts are shown with a space between
them. In rare cases (very fast speech with no pauses around a short line) a cue may stay
shorter than 1 second, because the writer never drops text. With normal speech rates a
3,000-run random test found no rule violations.

## Using it from another part of the repo

From the eval harness (`evals/`), pick one:

```bash
# A. install it into the evals venv (editable, so changes show up at once)
cd evals
.venv/bin/pip install -e ../services/inference/libs/bvi-text

# B. no install: add the source folder to pytest's pythonpath in evals/pyproject.toml
#    pythonpath = [".", "../services/inference/libs/bvi-text/src"]
```

Then `from bvi_text import normalize`. The inference Docker image installs it with
`pip install libs/bvi-text`.

## Tests

```bash
cd services/inference
.venv/bin/pytest libs/bvi-text/tests
```
