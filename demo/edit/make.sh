#!/bin/sh
# usage: demo/edit/make.sh <recording>; writes demo.gif, demo.mp4 and reopen.gif
set -eu
here=$(cd "$(dirname "$0")" && pwd)
raw=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
docker build -q -t tmuxresume-demo-edit "$here" >/dev/null
docker run --rm -v "$here:/edit:ro" -v "$here/..:/demo" -v "$here/../../.github/logo.svg:/logo.svg:ro" \
	-v "$raw:/raw.mov:ro" tmuxresume-demo-edit sh /edit/render.sh
