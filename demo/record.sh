#!/usr/bin/env bash
# Records demo.gif and demo.mp4 inside a container. Nothing here touches the
# tmux servers, config or Claude data on your machine.
set -euo pipefail
cd "$(dirname "$0")"

case $(docker info --format '{{.Architecture}}') in
aarch64 | arm64) arch=arm64 ;;
*) arch=amd64 ;;
esac
mkdir -p .build
GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -o .build/tmuxresume ../cmd/tmuxresume

docker build -q -t tmuxresume-demo . >/dev/null
docker run --rm -v "$PWD":/vhs tmuxresume-demo
