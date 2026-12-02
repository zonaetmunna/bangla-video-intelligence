package storage

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3Config configures the MinIO/S3 store.
type S3Config struct {
	Endpoint  string // host:port used by the server
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
	// PublicEndpoint is the host:port browsers and uploaders use (presigned URLs).
	// Empty means the same as Endpoint.
	PublicEndpoint string
	// PublicBaseURL is the base for PublicURL, for example http://localhost:9000/bvi.
	PublicBaseURL string
	Region        string
}

// S3 stores objects in MinIO or any S3 API.
type S3 struct {
	client  *minio.Client
	presign *minio.Client
	cfg     S3Config
}

// NewS3 creates the clients. It does not contact the server.
func NewS3(cfg S3Config) (*S3, error) {
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	opts := func() *minio.Options {
		return &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: cfg.UseSSL, Region: region}
	}
	c, err := minio.New(cfg.Endpoint, opts())
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	p := c
	if cfg.PublicEndpoint != "" && cfg.PublicEndpoint != cfg.Endpoint {
		if p, err = minio.New(cfg.PublicEndpoint, opts()); err != nil {
			return nil, fmt.Errorf("storage: public endpoint: %w", err)
		}
	}
	return &S3{client: c, presign: p, cfg: cfg}, nil
}

// Put uploads an object.
func (s *S3) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, s.cfg.Bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

// Get downloads an object.
func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if ok, err := s.Exists(ctx, key); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNotFound
	}
	return s.client.GetObject(ctx, s.cfg.Bucket, key, minio.GetObjectOptions{})
}

// Exists checks with StatObject.
func (s *S3) Exists(ctx context.Context, key string) (bool, error) {
	_, err := s.client.StatObject(ctx, s.cfg.Bucket, key, minio.StatObjectOptions{})
	if err == nil {
		return true, nil
	}
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return false, nil
	}
	return false, err
}

// PresignPut signs a PUT URL with the public endpoint.
func (s *S3) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, err := s.presign.PresignedPutObject(ctx, s.cfg.Bucket, key, ttl)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// PresignGet signs a GET URL with the internal endpoint (for other services in the stack).
func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, err := s.client.PresignedGetObject(ctx, s.cfg.Bucket, key, ttl, url.Values{})
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// PublicURL joins PublicBaseURL and key. The bucket prefix must allow anonymous reads
// (hls/ and vtt/) for browsers to play it.
func (s *S3) PublicURL(key string) string {
	if s.cfg.PublicBaseURL == "" {
		return ""
	}
	return strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/" + (&url.URL{Path: key}).EscapedPath()
}

// Ping checks that the bucket exists (used by /readyz).
func (s *S3) Ping(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.cfg.Bucket)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("bucket %q does not exist", s.cfg.Bucket)
	}
	return nil
}
