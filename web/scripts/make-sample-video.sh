#!/usr/bin/env bash
# Makes the SAMPLE video for the demo: a 60 s test pattern with no speech (about 100-300 KB).
#   pnpm sample:video
# Needs ffmpeg. The root .gitignore ignores *.mp4, so run this after a fresh clone
# (and in the deploy job) to get a playable video. Without it the page still works,
# but the player shows "video not found".
set -euo pipefail

if ! command -v ffmpeg >/dev/null 2>&1; then
  echo "ffmpeg not installed: skipping the sample video. The demo works without it (no playback)." >&2
  exit 0
fi

cd "$(dirname "$0")/.."
out="public/demo/demo-sample/video.mp4"
mkdir -p "$(dirname "$out")"

# A plain dark frame with "SAMPLE" and a running clock compresses to a few KB per second.
# drawtext needs a font file; without it we use a small test pattern instead.
font="/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
filters="$(ffmpeg -hide_banner -filters 2>/dev/null || true)"
if [ -f "$font" ] && [[ "$filters" == *drawtext* ]]; then
  source_video="color=c=0x1f2937:size=480x270:rate=10:duration=60"
  filter="drawtext=fontfile=${font}:text='SAMPLE - test video, no speech':fontcolor=white:fontsize=20:x=(w-text_w)/2:y=(h/2)-30"
  filter="${filter},drawtext=fontfile=${font}:text='%{pts\\:hms}':fontcolor=0xfacc15:fontsize=28:x=(w-text_w)/2:y=(h/2)+10"
  filter="${filter},format=yuv420p"
else
  source_video="testsrc2=size=320x180:rate=5:duration=60"
  filter="format=yuv420p"
fi

ffmpeg -hide_banner -loglevel error -y \
  -f lavfi -i "$source_video" \
  -vf "$filter" -an \
  -c:v libx264 -preset veryslow -crf 30 -g 50 -movflags +faststart \
  "$out"

echo "wrote web/$out ($(du -h "$out" | cut -f1))"
