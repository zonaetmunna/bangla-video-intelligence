// Package media wraps the ffmpeg and ffprobe command-line tools. ffmpeg is an optional,
// separate binary: Find returns ErrFFmpegMissing when it is not on PATH, and callers must
// handle that cleanly (CONTRACTS.md section 12).
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrFFmpegMissing means the ffmpeg or ffprobe binary is not installed.
var ErrFFmpegMissing = errors.New("ffmpeg not installed")

// FFmpeg holds the binary paths.
type FFmpeg struct {
	FFmpeg  string
	FFprobe string
}

// Find looks up ffmpeg and ffprobe on PATH.
func Find() (*FFmpeg, error) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, ErrFFmpegMissing
	}
	fp, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, ErrFFmpegMissing
	}
	return &FFmpeg{FFmpeg: ff, FFprobe: fp}, nil
}

// Duration returns the media length in seconds.
func (f *FFmpeg) Duration(ctx context.Context, path string) (float64, error) {
	out, err := run(ctx, f.FFprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path)
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(out), 64)
	if err != nil {
		return 0, fmt.Errorf("ffprobe: unsupported media (no duration): %w", err)
	}
	return d, nil
}

// HasVideo reports whether the file has a video stream.
func (f *FFmpeg) HasVideo(ctx context.Context, path string) (bool, error) {
	out, err := run(ctx, f.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_type", "-of", "csv=p=0", path)
	if err != nil {
		return false, fmt.Errorf("ffprobe: %w", err)
	}
	return strings.Contains(out, "video"), nil
}

// ExtractAudio writes 16 kHz mono FLAC with loudness normalisation.
func (f *FFmpeg) ExtractAudio(ctx context.Context, in, out string) error {
	_, err := run(ctx, f.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-i", in,
		"-vn", "-ac", "1", "-ar", "16000", "-af", "loudnorm", "-c:a", "flac", out)
	if err != nil {
		return fmt.Errorf("extract audio: %w", err)
	}
	return nil
}

// Cut copies [start, end) of an audio file to out as 16 kHz mono FLAC.
func (f *FFmpeg) Cut(ctx context.Context, in, out string, start, end float64) error {
	_, err := run(ctx, f.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-ss", ftoa(start), "-to", ftoa(end), "-i", in, "-ac", "1", "-ar", "16000", "-c:a", "flac", out)
	if err != nil {
		return fmt.Errorf("cut audio: %w", err)
	}
	return nil
}

// Rendition is one HLS video quality.
type Rendition struct {
	Name         string // for example "360p"
	Height       int
	VideoBitrate int // kbit/s
	AudioBitrate int // kbit/s
}

// DefaultRenditions is laptop friendly: one 360p rendition. Add 720p for a real deploy.
var DefaultRenditions = []Rendition{{Name: "360p", Height: 360, VideoBitrate: 700, AudioBitrate: 96}}

// Variant is one packaged rendition.
type Variant struct {
	Name      string
	Playlist  string // path relative to the output folder, for example "360p/index.m3u8"
	Bandwidth int    // bit/s
	Width     int
	Height    int
}

// PackageHLS writes CMAF (fMP4) HLS renditions with 6 s segments under outDir.
func (f *FFmpeg) PackageHLS(ctx context.Context, in, outDir string, rends []Rendition) ([]Variant, error) {
	if len(rends) == 0 {
		rends = DefaultRenditions
	}
	var out []Variant
	for _, r := range rends {
		dir := filepath.Join(outDir, r.Name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		_, err := run(ctx, f.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-i", in,
			"-map", "0:v:0", "-map", "0:a:0?",
			"-vf", fmt.Sprintf("scale=-2:%d", r.Height),
			"-c:v", "libx264", "-preset", "veryfast", "-b:v", fmt.Sprintf("%dk", r.VideoBitrate),
			"-g", "48", "-keyint_min", "48", "-sc_threshold", "0",
			"-c:a", "aac", "-b:a", fmt.Sprintf("%dk", r.AudioBitrate), "-ac", "2",
			"-f", "hls", "-hls_time", "6", "-hls_playlist_type", "vod",
			"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4",
			"-hls_segment_filename", filepath.Join(dir, "seg_%05d.m4s"),
			filepath.Join(dir, "index.m3u8"))
		if err != nil {
			return nil, fmt.Errorf("hls %s: %w", r.Name, err)
		}
		out = append(out, Variant{
			Name: r.Name, Playlist: r.Name + "/index.m3u8",
			Bandwidth: (r.VideoBitrate + r.AudioBitrate) * 1000,
			Width:     evenWidth(r.Height), Height: r.Height,
		})
	}
	return out, nil
}

func evenWidth(h int) int {
	w := h * 16 / 9
	return w - w%2
}

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func run(ctx context.Context, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return "", fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, msg)
	}
	return stdout.String(), nil
}
