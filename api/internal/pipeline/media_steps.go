package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/media"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// --- ingest -----------------------------------------------------------------------------

func (r *Runner) runIngest(ctx context.Context, sc *stepCtx, _ string) error {
	v := sc.video
	if v.SourceSHA256 != nil {
		if ok, err := r.Store.Exists(ctx, v.SourceKey); err == nil && ok {
			return nil // already ingested
		}
	}
	dir, err := r.tempDir(sc)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "source")
	var src io.ReadCloser
	name := ""
	if v.SourceURL != nil && *v.SourceURL != "" {
		src, name, err = r.download(ctx, *v.SourceURL)
	} else {
		src, err = r.Store.Get(ctx, storage.UploadKey(v.ID.String()))
		if errors.Is(err, storage.ErrNotFound) {
			err = Permanent(errors.New("upload not found: PUT the file to upload_url before calling /process"))
		}
	}
	if err != nil {
		return err
	}
	defer src.Close()
	sha, size, head, err := copyHashed(tmp, src, r.MaxSourceBytes)
	if err != nil {
		return err
	}
	ext := detectExt(head, name)
	var duration *float64
	if r.FFmpeg != nil {
		d, err := r.FFmpeg.Duration(ctx, tmp)
		if err != nil {
			return Permanent(fmt.Errorf("unsupported media: %w", err))
		}
		if d <= 0 || d > r.MaxDurationS {
			return Permanent(fmt.Errorf("duration %.0f s is outside 0 to %.0f s", d, r.MaxDurationS))
		}
		duration = &d
	} else {
		r.Logger.Warn("ffmpeg not installed: source not validated, duration comes from ASR", "video", v.ID)
	}
	key := storage.SourceKey(sha, ext)
	if ok, _ := r.Store.Exists(ctx, key); !ok {
		if err := putFile(ctx, r.Store, key, tmp, "application/octet-stream"); err != nil {
			return err
		}
	}
	if err := r.Repo.SetVideoSource(ctx, v.ID, sha, key, duration); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return Permanent(errors.New("this file was already uploaded as another video"))
		}
		return err
	}
	r.Logger.Info("ingested", "video", v.ID, "sha256", sha, "bytes", size)
	return nil
}

// download fetches an allow-listed URL.
func (r *Runner) download(ctx context.Context, raw string) (io.ReadCloser, string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, "", Permanent(fmt.Errorf("bad source_url %q", raw))
	}
	if !hostAllowed(u.Hostname(), r.AllowedHosts) {
		return nil, "", Permanent(fmt.Errorf("host %q is not in the import allow-list", u.Hostname()))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("download: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		err := fmt.Errorf("download: HTTP %d", resp.StatusCode)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
			err = Permanent(err)
		}
		return nil, "", err
	}
	if resp.ContentLength > r.MaxSourceBytes {
		resp.Body.Close()
		return nil, "", Permanent(fmt.Errorf("file is larger than %d bytes", r.MaxSourceBytes))
	}
	return resp.Body, path.Base(u.Path), nil
}

func hostAllowed(host string, allowed []string) bool {
	host = strings.ToLower(host)
	for _, a := range allowed {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" && (host == a || strings.HasSuffix(host, "."+a)) {
			return true
		}
	}
	return false
}

// copyHashed copies src to path, returning the sha256, the size and the first 512 bytes.
func copyHashed(dst string, src io.Reader, limit int64) (string, int64, []byte, error) {
	f, err := os.Create(dst)
	if err != nil {
		return "", 0, nil, err
	}
	defer f.Close()
	h := sha256.New()
	head := &headBuffer{max: 512}
	n, err := io.Copy(io.MultiWriter(f, h, head), io.LimitReader(src, limit+1))
	if err != nil {
		return "", 0, nil, fmt.Errorf("copy source: %w", err)
	}
	if n > limit {
		return "", 0, nil, Permanent(fmt.Errorf("file is larger than %d bytes", limit))
	}
	if n == 0 {
		return "", 0, nil, Permanent(errors.New("the uploaded file is empty"))
	}
	return hex.EncodeToString(h.Sum(nil)), n, head.b, f.Close()
}

type headBuffer struct {
	b   []byte
	max int
}

func (h *headBuffer) Write(p []byte) (int, error) {
	if room := h.max - len(h.b); room > 0 {
		h.b = append(h.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// detectExt guesses a file extension from the content (and the name as a fallback).
func detectExt(head []byte, name string) string {
	if len(head) >= 4 && string(head[:4]) == "fLaC" {
		return "flac"
	}
	switch http.DetectContentType(head) {
	case "video/mp4":
		return "mp4"
	case "video/webm":
		return "webm"
	case "audio/mpeg":
		return "mp3"
	case "audio/wave":
		return "wav"
	case "application/ogg", "audio/ogg":
		return "ogg"
	case "video/avi":
		return "avi"
	}
	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."); ext != "" && len(ext) <= 5 {
		return ext
	}
	return "bin"
}

func putFile(ctx context.Context, s storage.Store, key, path, contentType string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return s.Put(ctx, key, f, st.Size(), contentType)
}

func getFile(ctx context.Context, s storage.Store, key, path string) error {
	rc, err := s.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("get %s: %w", key, err)
	}
	defer rc.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func sourceSHA(sc *stepCtx) (string, error) {
	if sc.video.SourceSHA256 == nil {
		return "", Permanent(errors.New("the video has no ingested source yet"))
	}
	return *sc.video.SourceSHA256, nil
}

// --- extract_audio -------------------------------------------------------------------------

type audioMeta struct {
	AudioKey    string   `json:"audio_key"`
	Passthrough bool     `json:"passthrough"`
	DurationS   *float64 `json:"duration_s,omitempty"`
}

func (r *Runner) keyExtractAudio(_ context.Context, sc *stepCtx) (string, error) {
	sha, err := sourceSHA(sc)
	if err != nil {
		return "", err
	}
	return hashKey(sha, ExtractAudio, "flac-16k-mono-loudnorm", "ffmpeg="+strconv.FormatBool(r.FFmpeg != nil)), nil
}

func (r *Runner) runExtractAudio(ctx context.Context, sc *stepCtx, key string) error {
	sha, err := sourceSHA(sc)
	if err != nil {
		return err
	}
	if r.FFmpeg == nil {
		// No ffmpeg: send the source file to ASR as is (the inference service decodes it with PyAV).
		r.Logger.Warn("ffmpeg not installed: extract_audio passes the source through", "video", sc.video.ID)
		return r.putArtifact(ctx, key, sc.video.SourceKey, 0, audioMeta{AudioKey: sc.video.SourceKey, Passthrough: true})
	}
	dir, err := r.tempDir(sc)
	if err != nil {
		return err
	}
	in, out := filepath.Join(dir, "source"), filepath.Join(dir, "audio.flac")
	if err := getFile(ctx, r.Store, sc.video.SourceKey, in); err != nil {
		return err
	}
	if err := r.FFmpeg.ExtractAudio(ctx, in, out); err != nil {
		return Permanent(err)
	}
	d, err := r.FFmpeg.Duration(ctx, out)
	if err != nil {
		return err
	}
	audioKey := storage.AudioKey(sha)
	if err := putFile(ctx, r.Store, audioKey, out, "audio/flac"); err != nil {
		return err
	}
	st, _ := os.Stat(out)
	return r.putArtifact(ctx, key, audioKey, st.Size(), audioMeta{AudioKey: audioKey, DurationS: &d})
}

func (r *Runner) audio(ctx context.Context, sc *stepCtx) (audioMeta, error) {
	a, err := r.input(ctx, sc, ExtractAudio)
	if err != nil {
		return audioMeta{}, err
	}
	var m audioMeta
	if err := json.Unmarshal(a.Meta, &m); err != nil || m.AudioKey == "" {
		return audioMeta{}, fmt.Errorf("extract_audio artifact has no audio_key")
	}
	return m, nil
}

// --- hls_package ---------------------------------------------------------------------------

type hlsMeta struct {
	Prefix   string          `json:"prefix"`
	Variants []media.Variant `json:"variants"`
}

func (r *Runner) keyHLS(_ context.Context, sc *stepCtx) (string, error) {
	if r.FFmpeg == nil {
		return "", nil
	}
	sha, err := sourceSHA(sc)
	if err != nil {
		return "", err
	}
	rends, _ := json.Marshal(r.renditions())
	return hashKey(sha, HLSPackage, string(rends)), nil
}

func (r *Runner) renditions() []media.Rendition {
	if len(r.Renditions) > 0 {
		return r.Renditions
	}
	return media.DefaultRenditions
}

func (r *Runner) runHLS(ctx context.Context, sc *stepCtx, key string) error {
	if r.FFmpeg == nil {
		r.Logger.Warn("ffmpeg not installed: hls_package does nothing (subtitles still work side-loaded)", "video", sc.video.ID)
		return nil
	}
	dir, err := r.tempDir(sc)
	if err != nil {
		return err
	}
	in := filepath.Join(dir, "source")
	if err := getFile(ctx, r.Store, sc.video.SourceKey, in); err != nil {
		return err
	}
	hasVideo, err := r.FFmpeg.HasVideo(ctx, in)
	if err != nil {
		return Permanent(err)
	}
	if !hasVideo {
		r.Logger.Info("audio-only source: no HLS video renditions", "video", sc.video.ID)
		return nil
	}
	outDir := filepath.Join(dir, "hls")
	variants, err := r.FFmpeg.PackageHLS(ctx, in, outDir, r.renditions())
	if err != nil {
		return err
	}
	version := 1
	if cur, err := r.current(ctx, sc, "bn"); err == nil {
		version = cur.Version
	}
	prefix := fmt.Sprintf("%s-%s", storage.HLSDir(sc.video.ID.String(), version), key[:8])
	var total int64
	err = filepath.WalkDir(outDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(outDir, p)
		info, _ := d.Info()
		total += info.Size()
		return putFile(ctx, r.Store, prefix+"/"+filepath.ToSlash(rel), p, contentType(p))
	})
	if err != nil {
		return fmt.Errorf("upload hls: %w", err)
	}
	return r.putArtifact(ctx, key, prefix, total, hlsMeta{Prefix: prefix, Variants: variants})
}

func contentType(p string) string {
	switch filepath.Ext(p) {
	case ".m3u8":
		return "application/vnd.apple.mpegurl"
	case ".m4s":
		return "video/iso.segment"
	case ".mp4":
		return "video/mp4"
	case ".vtt":
		return "text/vtt"
	}
	return "application/octet-stream"
}

// --- manifest_update -----------------------------------------------------------------------

func (r *Runner) runManifest(ctx context.Context, sc *stepCtx, _ string) error {
	return r.writeManifest(ctx, sc)
}

// writeManifest writes a new versioned master playlist with every current subtitle language,
// then flips videos.manifest_key. Nothing happens when there is no HLS output.
func (r *Runner) writeManifest(ctx context.Context, sc *stepCtx) error {
	s := sc.job.Step(HLSPackage)
	if s == nil || s.Key == "" {
		return nil
	}
	a, err := r.Repo.GetArtifact(ctx, s.Key)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var m hlsMeta
	if err := json.Unmarshal(a.Meta, &m); err != nil {
		return err
	}
	vid := sc.video.ID.String()
	base := "hls/" + vid + "/"
	stamp := r.Now().UnixMilli()
	var subs []media.SubtitleTrack
	for _, lang := range []string{"bn", "en"} {
		cur, err := r.current(ctx, sc, lang)
		if err != nil || cur.VTTKey == nil {
			continue
		}
		data, err := storage.GetBytes(ctx, r.Store, *cur.VTTKey)
		if err != nil {
			return err
		}
		vttName := fmt.Sprintf("subs/%s.v%d.vtt", lang, stamp)
		plName := fmt.Sprintf("subs/%s.v%d.m3u8", lang, stamp)
		if err := storage.PutBytes(ctx, r.Store, base+vttName, data, "text/vtt"); err != nil {
			return err
		}
		pl := media.SubtitlePlaylist(path.Base(vttName), cur.DurationS)
		if err := storage.PutBytes(ctx, r.Store, base+plName, []byte(pl), "application/vnd.apple.mpegurl"); err != nil {
			return err
		}
		subs = append(subs, media.SubtitleTrack{Lang: lang, Name: media.TrackName(lang), Playlist: plName, Default: lang == "bn"})
	}
	master := media.MasterPlaylist(m.Variants, subs, strings.TrimPrefix(m.Prefix, base)+"/")
	key := fmt.Sprintf("hls/%s/master.v%d.m3u8", vid, stamp)
	if err := storage.PutBytes(ctx, r.Store, key, []byte(master), "application/vnd.apple.mpegurl"); err != nil {
		return err
	}
	return r.Repo.SetVideoManifest(ctx, sc.video.ID, key)
}
