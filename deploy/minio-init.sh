#!/bin/sh
# Creates the MinIO bucket used by the API. Run by the `minio-init` compose service.
# The hls/ and vtt/ prefixes are public-read, so a browser can play manifest_url.
# Uploads, sources and everything else stay private.
set -eu
mc alias set local http://minio:9000 "$MINIO_USER" "$MINIO_PASS"
mc mb --ignore-existing "local/$BUCKET"
mc anonymous set download "local/$BUCKET/hls"
mc anonymous set download "local/$BUCKET/vtt"
echo "bucket ready: $BUCKET (hls/ and vtt/ are public-read)"
