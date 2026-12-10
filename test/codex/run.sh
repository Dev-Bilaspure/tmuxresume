#!/usr/bin/env bash
# Checks the Codex adapter against the real Codex CLI. Everything runs in
# Docker against a fake model, so no account or API key is needed.
#
#   test/codex/run.sh            latest Codex
#   CODEX_VERSION=0.175.0 test/codex/run.sh
set -euo pipefail
cd "$(dirname "$0")"

arch=$(docker version -f '{{.Server.Arch}}')
mkdir -p .build
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o .build/tmuxresume ../../cmd/tmuxresume
docker build -q --build-arg CODEX_VERSION="${CODEX_VERSION:-latest}" -t tmuxresume-codex . >/dev/null
docker run --rm -v "$PWD":/lab:ro tmuxresume-codex /lab/check.sh
