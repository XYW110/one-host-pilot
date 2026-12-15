#!/usr/bin/env bash
# Build all OH Pilot images from this repository using pinned official base images.
# Usage:
#   REGISTRY_MIRROR=docker.m.daocloud.io ./deploy/build-images.sh [TAG]
set -euo pipefail

cd "$(dirname "$0")/.."

TAG="${1:-${OHP_IMAGE_TAG:-local}}"
REGISTRY_MIRROR="${REGISTRY_MIRROR:-docker.m.daocloud.io}"
NPM_REGISTRY="${NPM_REGISTRY:-https://registry.npmmirror.com}"
APT_MIRROR="${APT_MIRROR:-repo.huaweicloud.com}"
NAMESPACE="${DOCKERHUB_NAMESPACE:-baofengzhongdeni}"

echo "==> Building images with TAG=${TAG}, REGISTRY_MIRROR=${REGISTRY_MIRROR}"
docker build --build-arg "REGISTRY_MIRROR=${REGISTRY_MIRROR}" -f Dockerfile.backend  -t "${NAMESPACE}/one-host-pilot-api:${TAG}" .
docker build --build-arg "REGISTRY_MIRROR=${REGISTRY_MIRROR}" -f Dockerfile.frontend -t "${NAMESPACE}/one-host-pilot-web:${TAG}" .
docker build --build-arg "REGISTRY_MIRROR=${REGISTRY_MIRROR}" \
  --build-arg "NPM_REGISTRY=${NPM_REGISTRY}" --build-arg "APT_MIRROR=${APT_MIRROR}" \
  -f Dockerfile.claude -t "${NAMESPACE}/one-host-pilot-claude:${TAG}" .

echo "==> Built ${NAMESPACE}/one-host-pilot-{api,web,claude}:${TAG}"
