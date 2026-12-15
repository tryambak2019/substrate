#!/usr/bin/env bash
# Copyright 2026 The Agent Substrate Authors
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -euo pipefail

: "${KO_DOCKER_REPO:?KO_DOCKER_REPO is required}"
: "${IMAGE_TAG:?IMAGE_TAG is required}"
: "${GITHUB_OUTPUT:?GITHUB_OUTPUT is required}"
: "${GITHUB_STEP_SUMMARY:?GITHUB_STEP_SUMMARY is required}"

image_name="${KO_DOCKER_REPO%/}/ateapi"
tagged_ref="${image_name}:${IMAGE_TAG}"

if inspect_output="$(docker buildx imagetools inspect "$tagged_ref" 2>/dev/null)"; then
  existing_digest="$(printf '%s\n' "$inspect_output" | awk '/^Digest:/ {print $2; exit}')"
else
  existing_digest=""
fi
if [[ -n "$existing_digest" ]]; then
  image_ref="${image_name}@${existing_digest}"
  cache_hit=true
else
  ko_binary="$(cd hack/tools/ko && go tool -n ko)"
  commit="$(git rev-parse HEAD)"
  build_date="$(git show -s --format=%cI HEAD)"
  version="topology2-${commit:0:12}"
  image_ref="$("$ko_binary" build ./cmd/ateapi \
    --base-import-paths \
    --platform=linux/amd64,linux/arm64 \
    --tags="$IMAGE_TAG" \
    --image-label="org.opencontainers.image.source=https://github.com/${GITHUB_REPOSITORY}" \
    --image-label="org.opencontainers.image.revision=${commit}" \
    --image-label="org.opencontainers.image.version=${version}" \
    --ldflags="-X=go.ate.dev/substrate/internal/version.Version=${version}" \
    --ldflags="-X=go.ate.dev/substrate/internal/version.Commit=${commit}" \
    --ldflags="-X=go.ate.dev/substrate/internal/version.BuildDate=${build_date}")"
  image_ref="$(printf '%s\n' "$image_ref" | tail -n 1)"
  cache_hit=false
fi

digest="${image_ref#*@}"
if [[ "$digest" == "$image_ref" || "$digest" != sha256:* ]]; then
  echo "ko returned an image without a digest: $image_ref" >&2
  exit 1
fi

printf '%s\n' "$image_ref" | tee substrate-image-ref.txt
{
  echo "image-name=$image_name"
  echo "image-ref=$image_ref"
  echo "digest=$digest"
  echo "cache-hit=$cache_hit"
} >> "$GITHUB_OUTPUT"
printf 'image=%s\ncache-hit=%s\n' "$image_ref" "$cache_hit" >> "$GITHUB_STEP_SUMMARY"
