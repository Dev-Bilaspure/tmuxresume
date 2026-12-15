#!/usr/bin/env bash
# Runs the whole test suite against older and newer tmux, each from a stock
# Linux image in Docker. CI covers the tmux on its own runners; this covers the
# rest of the supported range.
#
#   test/tmux/run.sh                   every image below
#   test/tmux/run.sh debian:bullseye   one of them
set -euo pipefail
cd "$(dirname "$0")"

images=("$@")
if [ ${#images[@]} -eq 0 ]; then
  images=(ubuntu:20.04 debian:bullseye debian:bookworm ubuntu:24.04)
fi

arch=$(docker version -f '{{.Server.Arch}}')
rm -rf .build && mkdir .build
packages=$(cd ../.. && go list -f '{{if .TestGoFiles}}{{.Dir}}{{end}}' ./...)
for dir in $packages; do
  rel=${dir#"$(cd ../.. && pwd)/"}
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go test -c -o ".build/${rel//\//__}.test" "$dir"
done

failed=0
for image in "${images[@]}"; do
  echo "== $image"
  if ! docker run --rm -e DEBIAN_FRONTEND=noninteractive \
    -v "$PWD/.build":/tests:ro -v "$PWD/../..":/src:ro -v "$PWD/check.sh":/check.sh:ro \
    "$image" sh /check.sh; then
    failed=1
  fi
done
exit $failed
