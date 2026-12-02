//go:build tools

// Package tools pins dependencies that builders will use soon but no code imports yet,
// so `go mod tidy` keeps them in go.mod.
package tools

import (
	_ "github.com/minio/minio-go/v7"
)
