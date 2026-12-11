#!/usr/bin/env bash
# Checks the Claude Code adapter against the real Claude Code CLI. Everything
# runs in Docker against a fake model, so no account or API key is needed.
#
#   test/claude/run.sh            latest Claude Code
#   CLAUDE_VERSION=2.1.341 test/claude/run.sh
set -euo pipefail
cd "$(dirname "$0")"

arch=$(docker version -f '{{.Server.Arch}}')
mkdir -p .build
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o .build/tmuxresume ../../cmd/tmuxresume
docker build -q --build-arg CLAUDE_VERSION="${CLAUDE_VERSION:-latest}" -t tmuxresume-claude . >/dev/null
docker run --rm -v "$PWD":/lab:ro tmuxresume-claude /lab/check.sh
