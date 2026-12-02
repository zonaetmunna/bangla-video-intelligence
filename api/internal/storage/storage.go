// Package storage is the object store (MinIO/S3, or a local folder). Keys follow
// CONTRACTS.md section 9. Objects are never edited in place: write a new version instead.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// ErrNotFound is returned when a key does not exist.
var ErrNotFound = errors.New("storage: object not found")

// Store is the object store interface.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Exists(ctx context.Context, key string) (bool, error)
	// PresignPut returns a URL the client can PUT the file to.
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
	// PresignGet returns a URL that other services (inference) can GET.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	// PublicURL returns a URL a browser can GET (used for HLS manifests). It may be "".
	PublicURL(key string) string
}

// PutBytes stores b under key.
func PutBytes(ctx context.Context, s Store, key string, b []byte, contentType string) error {
	return s.Put(ctx, key, bytes.NewReader(b), int64(len(b)), contentType)
}

// GetBytes reads a whole object (for small JSON and VTT files).
func GetBytes(ctx context.Context, s Store, key string) ([]byte, error) {
	rc, err := s.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// Keys from CONTRACTS.md section 9.
func UploadKey(videoID string) string  { return "uploads/" + videoID + "/source" }
func SourceKey(sha, ext string) string { return fmt.Sprintf("src/%s.%s", sha, ext) }
func AudioKey(sha string) string       { return fmt.Sprintf("audio/%s.flac", sha) }
func VADKey(sha string) string         { return fmt.Sprintf("vad/%s.json", sha) }
func ChunksKey(sha string) string      { return fmt.Sprintf("chunks/%s.json", sha) }
func ASRKey(sha, model string) string  { return fmt.Sprintf("asr/%s/%s.json", sha, safe(model)) }
func VTTKey(videoID, lang string, v int) string {
	return fmt.Sprintf("vtt/%s/%s.v%d.vtt", videoID, lang, v)
}
func HLSDir(videoID string, v int) string { return fmt.Sprintf("hls/%s/v%d", videoID, v) }
func MasterKey(videoID string, v int) string {
	return fmt.Sprintf("hls/%s/master.v%d.m3u8", videoID, v)
}
func StepKey(step, key string) string { return fmt.Sprintf("steps/%s/%s.json", step, key) }

// safe turns a model id like "org/model@rev" into a single path part.
func safe(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c == '/' || c == '\\' || c == ':' || c == ' ' {
			out[i] = '_'
		}
	}
	return string(out)
}
