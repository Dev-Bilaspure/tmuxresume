#!/usr/bin/env bash
# Checks the OpenCode adapter against the real OpenCode CLI. Everything runs in
# Docker against a fake model, so no account or API key is needed.
#
#   test/opencode/run.sh            latest OpenCode
#   OPENCODE_VERSION=1.19.6 test/opencode/run.sh
set -euo pipefail
cd "$(dirname "$0")"

arch=$(docker version -f '{{.Server.Arch}}')
mkdir -p .build
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o .build/tmuxresume ../../cmd/tmuxresume
docker build -q --build-arg OPENCODE_VERSION="${OPENCODE_VERSION:-latest}" -t tmuxresume-opencode . >/dev/null
docker run --rm -v "$PWD":/lab:ro tmuxresume-opencode /lab/check.sh
