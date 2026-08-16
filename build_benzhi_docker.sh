#!/usr/bin/env bash
set -euo pipefail

IMAGE_NAME=${1:-hwj-go-0227-benzhi:local}
PLATFORM=${2:-linux/amd64}
BUILDER=${BUILDER:-default}

docker buildx build \
  --builder "$BUILDER" \
  --platform "$PLATFORM" \
  --network none \
  --load \
  --tag "$IMAGE_NAME" \
  -f benzhi.Dockerfile \
  .
