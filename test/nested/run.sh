#!/usr/bin/env bash
# Restores panes running another tmux end to end with the real binary and a
# watcher on each server, in Docker against older and newer tmux.
#
#   test/nested/run.sh                   every image below
#   test/nested/run.sh debian:bullseye   one of them
set -euo pipefail
cd "$(dirname "$0")"

images=("$@")
if [ ${#images[@]} -eq 0 ]; then
  images=(ubuntu:20.04 debian:bullseye debian:bookworm ubuntu:24.04)
fi

arch=$(docker version -f '{{.Server.Arch}}')
mkdir -p .build
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o .build/tmuxresume ../../cmd/tmuxresume
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o .build/claude ../shared/testdata/claude.go

failed=0
for image in "${images[@]}"; do
  echo "== $image"
  if ! docker run --rm -e DEBIAN_FRONTEND=noninteractive -v "$PWD":/lab:ro "$image" sh /lab/check.sh; then
    failed=1
  fi
done
exit $failed
