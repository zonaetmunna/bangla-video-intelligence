#!/usr/bin/env bash
# End-to-end smoke test with the fake models. No Docker, no network, no big models.
#
#   tiny WAV -> Python inference service (/asr fake, /embed fake-hash-64)
#            -> Go pipeline in one process (segments, VTT, chunks, chapters, quiz, translation,
#               search index) with the fake LLM
#            -> static bundle -> contract checks -> web data checks -> static web build
#
# Usage:  bash scripts/smoke.sh            (or: make smoke)
# Env:
#   OUT=<dir>          where to write the bundle (default: a new temp folder, removed at the end)
#   SMOKE_WEB=0        skip the web checks and the static web build
#   SMOKE_VIDEO=1      also make a tiny MP4 and test the HLS path (needs ffmpeg)
#   SMOKE_PORT=<port>  port for the inference service (default: a free port)
#
# Needs: go, services/inference/.venv (pip install -r services/inference/requirements.txt),
# and for the web part: pnpm with web/node_modules installed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INF="$ROOT/services/inference"
PY="$INF/.venv/bin/python"
SMOKE_WEB="${SMOKE_WEB:-1}"
SMOKE_VIDEO="${SMOKE_VIDEO:-0}"

step() { printf '\n==> %s\n' "$*"; }
die() { printf 'smoke: %s\n' "$*" >&2; exit 1; }

command -v go >/dev/null || die "go is not installed"
[ -x "$PY" ] || die "no inference venv. Run: cd services/inference && python3 -m venv .venv && .venv/bin/pip install -r requirements.txt"
"$PY" -c "import bvi_text" 2>/dev/null || die "bvi_text is not installed in the inference venv. Run: services/inference/.venv/bin/pip install -e services/inference/libs/bvi-text"

TMP="$(mktemp -d "${TMPDIR:-/tmp}/bvi-smoke.XXXXXX")"
KEEP_OUT=1
if [ -z "${OUT:-}" ]; then
  OUT="$TMP/bundle"
  KEEP_OUT=0
fi
INF_PID=""
cleanup() {
  if [ -n "$INF_PID" ]; then kill "$INF_PID" 2>/dev/null || true; wait "$INF_PID" 2>/dev/null || true; fi
  if [ "$KEEP_OUT" = 1 ]; then
    rm -rf "$TMP/work" "$TMP"/*.wav "$TMP"/*.mp4
  else
    rm -rf "$TMP"
  fi
}
trap cleanup EXIT

step "1/7 make a 23 s test WAV (Python wave module, no ffmpeg)"
"$PY" - "$TMP/lecture.wav" <<'EOF'
import math, struct, sys, wave
rate, seconds = 16000, 23
with wave.open(sys.argv[1], "wb") as w:
    w.setnchannels(1)
    w.setsampwidth(2)
    w.setframerate(rate)
    frames = bytearray()
    for i in range(rate * seconds):
        # a quiet tone that turns on and off once a second, like speech and pauses
        on = (i // rate) % 2 == 0
        frames += struct.pack("<h", int(6000 * math.sin(2 * math.pi * 220 * i / rate)) if on else 0)
    w.writeframes(bytes(frames))
print(f"wrote {sys.argv[1]} ({seconds} s, {rate} Hz mono)")
EOF

step "2/7 start the inference service (fake ASR + fake-hash-64)"
PORT="${SMOKE_PORT:-$("$PY" -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')}"
(cd "$INF" && exec .venv/bin/uvicorn app.main:app --host 127.0.0.1 --port "$PORT" --log-level warning) &
INF_PID=$!
URL="http://127.0.0.1:$PORT"
for _ in $(seq 1 60); do
  if curl -sf "$URL/health" >/dev/null 2>&1; then break; fi
  kill -0 "$INF_PID" 2>/dev/null || die "the inference service did not start"
  "$PY" -c 'import time; time.sleep(0.5)'
done
curl -sf "$URL/health" || die "the inference service is not healthy at $URL"
echo

step "3/7 run the whole Go pipeline on the WAV and export the static bundle"
(cd "$ROOT/api" && go run ./cmd/process \
  -in "$TMP/lecture.wav" -slug smoke-lecture -title "Smoke test lecture (fake models)" \
  -attribution "Generated test tone. Not a real lecture." \
  -inference "$URL" -embed-remote -work "$TMP/work" -out "$OUT")

step "4/7 check the bundle against the contracts (JSON Schema, WebVTT rules, vectors)"
"$PY" "$ROOT/scripts/check_bundle.py" "$OUT"
"$PY" - "$OUT" <<'EOF'
import json, sys
from pathlib import Path
b = Path(sys.argv[1])
t = json.loads((b / "smoke-lecture/transcript.bn.json").read_text())
segs = t["segments"]
# Contract fake ASR: a segment every 5 s, "নমুনা বাক্য n". 23 s -> 5 segments, the last one ends at 23.
assert len(segs) == 5, len(segs)
assert segs[0]["text"] == "নমুনা বাক্য 1" and segs[-1]["end_s"] == 23, segs[-1]
assert (b / "smoke-lecture/subtitles/bn.vtt").read_text().startswith("WEBVTT")
for f in ("chapters.json", "quiz.json", "transcript.en.json", "subtitles/en.vtt"):
    assert (b / "smoke-lecture" / f).exists(), f
print(f"transcript: {len(segs)} segments; chapters, quiz, English track: present")
EOF

if [ "$SMOKE_WEB" = 1 ]; then
  command -v pnpm >/dev/null || die "pnpm is not installed (set SMOKE_WEB=0 to skip the web part)"
  [ -d "$ROOT/web/node_modules" ] || die "run 'cd web && pnpm install' first (or set SMOKE_WEB=0)"

  step "5/7 check the bundle with the web app's own readers"
  (cd "$ROOT/web" && BVI_DEMO_DIR="$OUT" pnpm exec vitest run src/lib/__tests__/sample-data.test.ts)

  step "6/7 build the static site from the bundle"
  # The web build writes web/.next and web/out (both ignored by git). public/demo is not changed.
  (cd "$ROOT/web" && BVI_DEMO_DIR="$OUT" NEXT_OUTPUT=export pnpm -s build >"$TMP/web-build.log" 2>&1) \
    || { tail -40 "$TMP/web-build.log"; die "web build failed"; }
  PAGE="$ROOT/web/out/video/smoke-lecture/index.html"
  [ -f "$PAGE" ] || die "the web build did not make $PAGE"
  grep -q "নমুনা বাক্য 1" "$PAGE" || die "the video page does not contain the transcript"
  grep -q "Smoke test lecture" "$ROOT/web/out/index.html" || die "the home page does not list the lecture"
  # The browser reads the bundle files from <site>/demo/.
  rm -rf "$ROOT/web/out/demo" && cp -r "$OUT" "$ROOT/web/out/demo"
  echo "static site with the smoke lecture: web/out (serve it with any static server)"
  echo "note: web/out now holds the smoke data. Run 'cd web && pnpm build:static' to build the SAMPLE demo again."
else
  step "5/7 and 6/7 skipped (SMOKE_WEB=0)"
fi

if [ "$SMOKE_VIDEO" = 1 ]; then
  step "7/7 HLS path: tiny MP4 -> renditions + master playlist"
  command -v ffmpeg >/dev/null || die "SMOKE_VIDEO=1 needs ffmpeg"
  ffmpeg -loglevel error -y -f lavfi -i "color=c=navy:s=320x240:r=15:d=12" -i "$TMP/lecture.wav" \
    -t 12 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest "$TMP/lecture.mp4"
  (cd "$ROOT/api" && go run ./cmd/process -in "$TMP/lecture.mp4" -slug smoke-video -title "Smoke test video" \
    -inference "$URL" -work "$TMP/work-video" -out "$OUT-video")
  "$PY" "$ROOT/scripts/check_bundle.py" "$OUT-video"
  ls "$OUT-video/smoke-video/hls/" | grep -q '^master\.v[0-9]*\.m3u8$' || die "no HLS master playlist"
  grep -q 'manifest_url": "demo/smoke-video/hls/master' "$OUT-video/search-index.json" || die "manifest_url not set"
  echo "HLS output: $OUT-video/smoke-video/hls"
else
  step "7/7 HLS path skipped (set SMOKE_VIDEO=1 to test it; needs ffmpeg)"
fi

printf '\nSMOKE OK. Bundle: %s%s\n' "$OUT" "$([ "$KEEP_OUT" = 1 ] && echo "" || echo " (temporary, removed now; set OUT=<dir> to keep it)")"
