package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMasterPlaylist(t *testing.T) {
	m := MasterPlaylist(
		[]Variant{{Name: "360p", Playlist: "360p/index.m3u8", Bandwidth: 796000, Width: 640, Height: 360}},
		[]SubtitleTrack{{Lang: "bn", Name: TrackName("bn"), Playlist: "subs/bn.v1.m3u8", Default: true}},
		"v1/")
	assert.Contains(t, m, `#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="Bangla (auto-generated)",LANGUAGE="bn",DEFAULT=YES`)
	assert.Contains(t, m, "RESOLUTION=640x360,SUBTITLES=\"subs\"\nv1/360p/index.m3u8\n")
	assert.Equal(t, "English (auto-translated)", TrackName("en"))
}

func TestSubtitlePlaylist(t *testing.T) {
	p := SubtitlePlaylist("bn.v1.vtt", 12.5)
	assert.Contains(t, p, "#EXT-X-TARGETDURATION:13\n")
	assert.Contains(t, p, "#EXTINF:12.500,\nbn.v1.vtt\n#EXT-X-ENDLIST")
}

// needFFmpeg skips the test with the contract message when ffmpeg is missing.
func needFFmpeg(t *testing.T) *FFmpeg {
	t.Helper()
	f, err := Find()
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return f
}

// makeClip writes a 3 s test video with a tone (lavfi sources, no download).
func makeClip(t *testing.T, f *FFmpeg) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command(f.FFmpeg, "-nostdin", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make a test clip (missing encoder?): %v %s", err, msg)
	}
	return out
}

func TestFFmpegPipeline(t *testing.T) {
	f := needFFmpeg(t)
	ctx := context.Background()
	clip := makeClip(t, f)

	d, err := f.Duration(ctx, clip)
	require.NoError(t, err)
	assert.InDelta(t, 3.0, d, 0.2)
	hasVideo, err := f.HasVideo(ctx, clip)
	require.NoError(t, err)
	assert.True(t, hasVideo)

	audio := filepath.Join(t.TempDir(), "a.flac")
	require.NoError(t, f.ExtractAudio(ctx, clip, audio))
	ad, err := f.Duration(ctx, audio)
	require.NoError(t, err)
	assert.InDelta(t, 3.0, ad, 0.2)

	cut := filepath.Join(t.TempDir(), "c.flac")
	require.NoError(t, f.Cut(ctx, audio, cut, 1, 2))
	cd, err := f.Duration(ctx, cut)
	require.NoError(t, err)
	assert.InDelta(t, 1.0, cd, 0.1)

	outDir := t.TempDir()
	variants, err := f.PackageHLS(ctx, clip, outDir, []Rendition{{Name: "240p", Height: 240, VideoBitrate: 300, AudioBitrate: 64}})
	require.NoError(t, err)
	require.Len(t, variants, 1)
	pl, err := os.ReadFile(filepath.Join(outDir, "240p", "index.m3u8"))
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(pl), "init.mp4"))
}

func TestBadMediaFails(t *testing.T) {
	f := needFFmpeg(t)
	bad := filepath.Join(t.TempDir(), "bad.mp4")
	require.NoError(t, os.WriteFile(bad, []byte("not a video"), 0o644))
	_, err := f.Duration(context.Background(), bad)
	assert.Error(t, err)
}
