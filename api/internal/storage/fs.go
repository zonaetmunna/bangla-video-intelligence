package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FS stores objects as files under Root. Used by tests, the static exporter and
// for running without MinIO. PresignPut returns a file:// URL (only useful locally).
type FS struct {
	Root    string
	BaseURL string // optional public base URL for PublicURL
}

func (f *FS) path(key string) (string, error) {
	clean := filepath.Clean("/" + key)
	if strings.Contains(key, "..") || clean == "/" {
		return "", fmt.Errorf("storage: bad key %q", key)
	}
	return filepath.Join(f.Root, clean), nil
}

// Put writes atomically (temp file + rename).
func (f *FS) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// Get opens the file.
func (f *FS) Get(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := f.path(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return file, err
}

// Exists reports whether the file exists.
func (f *FS) Exists(_ context.Context, key string) (bool, error) {
	p, err := f.path(key)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// PresignPut returns a file:// URL.
func (f *FS) PresignPut(_ context.Context, key string, _ time.Duration) (string, error) {
	p, err := f.path(key)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: p}).String(), nil
}

// PresignGet returns a file:// URL (only useful on the same machine).
func (f *FS) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return f.PresignPut(ctx, key, ttl)
}

// PublicURL joins BaseURL and key, or returns "".
func (f *FS) PublicURL(key string) string {
	if f.BaseURL == "" {
		return ""
	}
	return strings.TrimRight(f.BaseURL, "/") + "/" + key
}
