#!/bin/sh
# Creates the MinIO bucket used by the API. Run by the `minio-init` compose service.
set -eu
mc alias set local http://minio:9000 "$MINIO_USER" "$MINIO_PASS"
mc mb --ignore-existing "local/$BUCKET"
echo "bucket ready: $BUCKET"
