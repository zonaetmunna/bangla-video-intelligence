"""WebVTT writer for transcript segments (docs/CONTRACTS.md section 5).

Rules:

- at most ``max_lines`` (2) lines per cue and ``max_line_chars`` (42) characters per line,
  counted in Unicode code points (Bangla vowel signs count as characters, so this is strict);
- lines break at a space, never inside a word. A single word longer than a line (for example a
  URL) is cut at a safe point: never before a vowel sign or other combining mark, and never
  right after a virama, ZWJ or ZWNJ;
- each cue lasts ``min_cue_s`` (1) to ``max_cue_s`` (7) seconds. Long segments are split
  (times come from word timestamps when they line up with the text, otherwise they are shared
  out by character count). Short cues are extended into free time, or merged with a neighbour;
- cues are sorted and never overlap;
- plain text only: ``&``, ``<`` and ``>`` are escaped.

Cue ids are 0, 1, 2, ... When a segment is split, ids no longer match the input ``idx``. Use
:func:`subtitle_segments` to get segments whose ``idx`` equals the cue id, and store those in
``transcript.json`` so translations can keep the same times.
"""

from __future__ import annotations

import math
import re
import unicodedata
from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field, replace
from typing import Any

from bvi_text.normalizer import NUKTA, VIRAMA, ZWJ, ZWNJ

_TIME_RE = re.compile(r"^(\d{2,}):(\d{2}):(\d{2})\.(\d{3}) --> (\d{2,}):(\d{2}):(\d{2})\.(\d{3})$")
_EPS = 1e-6


@dataclass(frozen=True)
class VttRules:
    """Limits for one cue. Defaults follow docs/CONTRACTS.md section 5."""

    max_line_chars: int = 42
    max_lines: int = 2
    min_cue_s: float = 1.0
    max_cue_s: float = 7.0

    def __post_init__(self) -> None:
        if self.max_line_chars < 1 or self.max_lines < 1:
            raise ValueError("max_line_chars and max_lines must be >= 1")
        if not 0 < self.min_cue_s <= self.max_cue_s:
            raise ValueError("need 0 < min_cue_s <= max_cue_s")


DEFAULT_RULES = VttRules()


@dataclass(frozen=True)
class Cue:
    """One subtitle cue. ``lines`` are already wrapped; ``text`` joins them with a space."""

    start_s: float
    end_s: float
    lines: tuple[str, ...]
    source_idx: int | None = field(default=None, compare=False)

    @property
    def text(self) -> str:
        return " ".join(self.lines)

    @property
    def duration_s(self) -> float:
        return self.end_s - self.start_s


# --------------------------------------------------------------------------- text helpers


def clean_text(text: str) -> str:
    """Remove line breaks and collapse whitespace (cue text is plain text)."""
    return " ".join(text.split())


def escape_cue_text(text: str) -> str:
    """Escape the characters WebVTT treats as markup."""
    return text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def _is_safe_cut(word: str, i: int) -> bool:
    """True if a word may be cut between ``word[i-1]`` and ``word[i]``."""
    nxt, prev = word[i], word[i - 1]
    if unicodedata.category(nxt).startswith("M") or nxt in (NUKTA, ZWJ, ZWNJ):
        return False
    return prev not in (VIRAMA, ZWJ, ZWNJ)


def hard_break(word: str, max_chars: int) -> list[str]:
    """Cut one over-long word into pieces of at most ``max_chars`` at safe points."""
    pieces: list[str] = []
    rest = word
    while len(rest) > max_chars:
        cut = next((i for i in range(max_chars, 0, -1) if _is_safe_cut(rest, i)), max_chars)
        pieces.append(rest[:cut])
        rest = rest[cut:]
    if rest:
        pieces.append(rest)
    return pieces


def tokenize(text: str, max_chars: int) -> list[str]:
    """Split text at spaces; words longer than a line are hard-broken."""
    tokens: list[str] = []
    for word in clean_text(text).split(" "):
        if not word:
            continue
        tokens.extend(hard_break(word, max_chars) if len(word) > max_chars else [word])
    return tokens


def wrap_tokens(tokens: Sequence[str], rules: VttRules = DEFAULT_RULES) -> list[str] | None:
    """Wrap tokens into lines that follow ``rules``, or return None if they do not fit.

    For two lines the break is balanced (both lines about the same length).
    """
    if not tokens:
        return []
    if any(len(t) > rules.max_line_chars for t in tokens):
        return None
    one_line = " ".join(tokens)
    if len(one_line) <= rules.max_line_chars:
        return [one_line]
    if rules.max_lines == 2:
        best: tuple[int, list[str]] | None = None
        for k in range(1, len(tokens)):
            first, second = " ".join(tokens[:k]), " ".join(tokens[k:])
            if len(first) <= rules.max_line_chars and len(second) <= rules.max_line_chars:
                score = max(len(first), len(second))
                if best is None or score < best[0]:
                    best = (score, [first, second])
        return best[1] if best else None
    lines: list[str] = []
    current = ""
    for token in tokens:
        candidate = f"{current} {token}" if current else token
        if len(candidate) <= rules.max_line_chars:
            current = candidate
        else:
            lines.append(current)
            current = token
    lines.append(current)
    return lines if len(lines) <= rules.max_lines else None


def wrap_text(text: str, rules: VttRules = DEFAULT_RULES) -> list[str] | None:
    """Wrap one text into at most ``rules.max_lines`` lines, or None if it does not fit."""
    return wrap_tokens(tokenize(text, rules.max_line_chars), rules)


# --------------------------------------------------------------------------- segment -> cues


def _token_times(seg: Mapping[str, Any], tokens: list[str]) -> list[float]:
    """Start time of each token, plus the segment end (len(tokens) + 1 values)."""
    start, end = float(seg["start_s"]), float(seg["end_s"])
    words = seg.get("words") or []
    if words and len(words) == len(tokens):
        times = [start]
        for w in words[1:]:
            t = min(max(float(w["start_s"]), times[-1]), end)
            times.append(t)
        times.append(end)
        return times
    weights = [len(t) + 1 for t in tokens]
    total = sum(weights) or 1
    times, acc = [], 0
    for w in weights:
        times.append(start + (end - start) * acc / total)
        acc += w
    times.append(end)
    return times


Piece = tuple[int, int]  # token range [i, j)


def _piece_ok(tokens: list[str], times: list[float], piece: Piece, rules: VttRules) -> bool:
    i, j = piece
    if j - i == 1:
        return True  # one word always fits (over-long words were hard-broken)
    if times[j] - times[i] > rules.max_cue_s + _EPS:
        return False
    return wrap_tokens(tokens[i:j], rules) is not None


def _greedy_pieces(tokens: list[str], times: list[float], rules: VttRules) -> list[Piece]:
    """Fill each cue with as many words as fit."""
    pieces: list[Piece] = []
    i = 0
    while i < len(tokens):
        j = i + 1
        while j < len(tokens) and _piece_ok(tokens, times, (i, j + 1), rules):
            j += 1
        pieces.append((i, j))
        i = j
    return pieces


def _balanced_pieces(times: list[float], count: int) -> list[Piece] | None:
    """Cut at the word starts closest to equal time steps, or None if cuts collide."""
    n = len(times) - 1
    start, end = times[0], times[-1]
    cuts: list[int] = []
    for k in range(1, count):
        target = start + (end - start) * k / count
        lo = cuts[-1] + 1 if cuts else 1
        hi = n - (count - k)  # leave at least one word for every later piece
        if lo > hi:
            return None
        cuts.append(min(range(lo, hi + 1), key=lambda i: abs(times[i] - target)))
    bounds = [0, *cuts, n]
    return list(zip(bounds, bounds[1:], strict=False))


def _plan_pieces(tokens: list[str], times: list[float], rules: VttRules) -> list[Piece]:
    """Split into as few cues as possible, with about equal durations.

    Greedy filling alone can leave a very short last cue, so we first try balanced cuts with
    the same number of cues (or one or two more), and use greedy only if those do not fit.
    """
    greedy = _greedy_pieces(tokens, times, rules)
    if len(greedy) == 1:
        return greedy
    for count in range(len(greedy), min(len(tokens), len(greedy) + 2) + 1):
        pieces = _balanced_pieces(times, count)
        if pieces and all(_piece_ok(tokens, times, p, rules) for p in pieces):
            return pieces
    return greedy


def _split_segment(seg: Mapping[str, Any], rules: VttRules) -> list[Cue]:
    """Split one segment into cues that fit the line and duration limits."""
    tokens = tokenize(str(seg.get("text", "")), rules.max_line_chars)
    if not tokens:
        return []
    start, end = float(seg["start_s"]), float(seg["end_s"])
    if end <= start:
        return []
    times = _token_times(seg, tokens)
    cues: list[Cue] = []
    for i, j in _plan_pieces(tokens, times, rules):
        lines = wrap_tokens(tokens[i:j], rules)
        assert lines is not None  # guaranteed by _piece_ok
        c_start, c_end = times[i], times[j]
        if c_end - c_start > rules.max_cue_s:
            c_end = c_start + rules.max_cue_s  # one word spoken slowly: show it for max time
        cues.append(Cue(c_start, c_end, tuple(lines), seg.get("idx")))
    return cues


def _merge(a: Cue, b: Cue, rules: VttRules) -> Cue | None:
    """Merge two neighbouring cues if the result still follows the rules."""
    lines = wrap_tokens((a.text + " " + b.text).split(" "), rules)
    if lines is None or b.end_s - a.start_s > rules.max_cue_s + _EPS:
        return None
    return Cue(a.start_s, b.end_s, tuple(lines), a.source_idx)


def _is_short(cue: Cue, rules: VttRules) -> bool:
    return cue.duration_s < rules.min_cue_s - _EPS


def _fix_short(cues: list[Cue], rules: VttRules, duration_s: float | None) -> list[Cue]:
    """Make cues shorter than ``rules.min_cue_s`` long enough (best effort).

    In order: grow into free time after, then before the cue; merge with the next or previous
    cue; take time from a neighbour that has more than it needs. If nothing works the cue
    stays short (we never drop text).
    """
    out = list(cues)
    need = rules.min_cue_s
    i = 0
    while i < len(out):
        cue = out[i]
        if not _is_short(cue, rules):
            i += 1
            continue
        has_next, has_prev = i + 1 < len(out), i > 0
        limit = out[i + 1].start_s if has_next else (math.inf if duration_s is None else duration_s)
        new_end = min(cue.start_s + need, max(limit, cue.end_s))
        floor = out[i - 1].end_s if has_prev else 0.0
        new_start = max(min(cue.start_s, new_end - need), floor)
        cue = out[i] = replace(cue, start_s=new_start, end_s=new_end)
        if not _is_short(cue, rules):
            i += 1
            continue
        merged = _merge(cue, out[i + 1], rules) if has_next else None
        if merged is not None:
            out[i : i + 2] = [merged]
            continue  # check the merged cue again
        merged = _merge(out[i - 1], cue, rules) if has_prev else None
        if merged is not None:
            out[i - 1 : i + 1] = [merged]
            i -= 1
            continue
        if has_next:  # borrow time from the next cue
            nxt = out[i + 1]
            new_end = min(cue.start_s + need, nxt.end_s - need)
            if new_end > cue.end_s:
                cue = out[i] = replace(cue, end_s=new_end)
                out[i + 1] = replace(nxt, start_s=new_end)
        if _is_short(cue, rules) and has_prev:  # borrow time from the previous cue
            prv = out[i - 1]
            new_start = max(cue.end_s - need, prv.start_s + need)
            if new_start < cue.start_s:
                cue = out[i] = replace(cue, start_s=new_start)
                out[i - 1] = replace(prv, end_s=new_start)
        i += 1
    return out


def segments_to_cues(
    segments: Sequence[Mapping[str, Any]],
    rules: VttRules = DEFAULT_RULES,
    duration_s: float | None = None,
) -> list[Cue]:
    """Turn transcript segments into cues that follow ``rules``.

    Segments need ``start_s``, ``end_s`` and ``text``; ``idx`` and ``words`` are optional.
    ``duration_s`` (the media length) stops the last cue from running past the end.
    """
    ordered = sorted(segments, key=lambda s: (float(s["start_s"]), float(s["end_s"])))
    raw: list[Cue] = []
    for seg in ordered:
        raw.extend(_split_segment(seg, rules))
    # No overlaps: a cue starts no earlier than the previous one ends.
    cues: list[Cue] = []
    for cue in raw:
        if cues and cue.start_s < cues[-1].end_s:
            cue = replace(cue, start_s=cues[-1].end_s)
            if cue.end_s <= cue.start_s:
                cue = replace(cue, end_s=cue.start_s + _EPS)
        if duration_s is not None and cue.end_s > duration_s >= cue.start_s:
            cue = replace(cue, end_s=max(duration_s, cue.start_s + _EPS))
        cues.append(cue)
    cues = _fix_short(cues, rules, duration_s)
    return _round_cues(cues)


def _round_cues(cues: list[Cue]) -> list[Cue]:
    out: list[Cue] = []
    prev_end = 0
    for cue in cues:
        start = max(round(cue.start_s * 1000), prev_end)
        end = max(round(cue.end_s * 1000), start + 1)
        out.append(replace(cue, start_s=start / 1000, end_s=end / 1000))
        prev_end = end
    return out


def subtitle_segments(
    segments: Sequence[Mapping[str, Any]],
    rules: VttRules = DEFAULT_RULES,
    duration_s: float | None = None,
) -> list[dict[str, Any]]:
    """Re-cut segments to subtitle size. The new ``idx`` equals the WebVTT cue id.

    ``lang`` and ``confidence`` are copied from the source segment.
    """
    by_idx = {s.get("idx"): s for s in segments}
    out: list[dict[str, Any]] = []
    for n, cue in enumerate(segments_to_cues(segments, rules, duration_s)):
        src = by_idx.get(cue.source_idx, {})
        out.append(
            {
                "idx": n,
                "start_s": cue.start_s,
                "end_s": cue.end_s,
                "text": cue.text,
                "lang": src.get("lang", "bn"),
                "confidence": src.get("confidence"),
            }
        )
    return out


# --------------------------------------------------------------------------- writing


def format_timestamp(seconds: float) -> str:
    """Format seconds as ``HH:MM:SS.mmm``."""
    if seconds < 0:
        raise ValueError("timestamp must be >= 0")
    total_ms = round(seconds * 1000)
    hours, rest = divmod(total_ms, 3_600_000)
    minutes, rest = divmod(rest, 60_000)
    secs, ms = divmod(rest, 1000)
    return f"{hours:02d}:{minutes:02d}:{secs:02d}.{ms:03d}"


def write_vtt(cues: Sequence[Cue], mpegts: int | None = None) -> str:
    """Render cues as a WebVTT document. Cue ids are 0, 1, 2, ...

    ``mpegts`` adds the HLS ``X-TIMESTAMP-MAP`` header (90 kHz clock). Leave it None for
    side-loaded files.
    """
    header = "WEBVTT"
    if mpegts is not None:
        if mpegts < 0:
            raise ValueError("mpegts must be >= 0")
        header += f"\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:{mpegts}"
    blocks = [header]
    for n, cue in enumerate(cues):
        timing = f"{format_timestamp(cue.start_s)} --> {format_timestamp(cue.end_s)}"
        body = "\n".join(escape_cue_text(line) for line in cue.lines)
        blocks.append(f"{n}\n{timing}\n{body}")
    return "\n\n".join(blocks) + "\n"


def segments_to_vtt(
    segments: Sequence[Mapping[str, Any]],
    mpegts: int | None = None,
    rules: VttRules = DEFAULT_RULES,
    duration_s: float | None = None,
) -> str:
    """Shortcut: :func:`segments_to_cues` then :func:`write_vtt`."""
    return write_vtt(segments_to_cues(segments, rules, duration_s), mpegts=mpegts)


# --------------------------------------------------------------------------- checking


def _parse_ts(h: str, m: str, s: str, ms: str) -> float:
    return int(h) * 3600 + int(m) * 60 + int(s) + int(ms) / 1000


def check_vtt(text: str, rules: VttRules = DEFAULT_RULES) -> list[str]:
    """Return a list of rule violations in a WebVTT document (empty list = valid).

    Line length is checked on the unescaped text.
    """
    problems: list[str] = []
    blocks = text.strip("\n").split("\n\n")
    if not blocks or not blocks[0].startswith("WEBVTT"):
        return ["first line must be WEBVTT"]
    prev_end = 0.0
    for expected_id, block in enumerate(blocks[1:]):
        lines = block.split("\n")
        where = f"cue {expected_id}"
        if lines[0] != str(expected_id):
            problems.append(f"{where}: id {lines[0]!r}, expected {expected_id}")
        match = _TIME_RE.match(lines[1]) if len(lines) > 1 else None
        if not match:
            problems.append(f"{where}: bad timing line")
            continue
        groups = match.groups()
        start, end = _parse_ts(*groups[:4]), _parse_ts(*groups[4:])
        if start < prev_end - _EPS:
            problems.append(f"{where}: overlaps the previous cue")
        if end <= start:
            problems.append(f"{where}: end is not after start")
        dur = end - start
        if not rules.min_cue_s - _EPS <= dur <= rules.max_cue_s + _EPS:
            problems.append(f"{where}: lasts {dur:.3f}s")
        payload = lines[2:]
        if not 1 <= len(payload) <= rules.max_lines:
            problems.append(f"{where}: {len(payload)} lines")
        for line in payload:
            plain = line.replace("&lt;", "<").replace("&gt;", ">").replace("&amp;", "&")
            if len(plain) > rules.max_line_chars:
                problems.append(f"{where}: line has {len(plain)} chars")
            if "<" in line or ">" in line:
                problems.append(f"{where}: markup in cue text")
        prev_end = end
    return problems
