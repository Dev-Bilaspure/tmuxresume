#!/usr/bin/env bash
# usage: next-version.sh <version> <patch|minor|major>; prints the version
# that release would be, such as 0.2.1 minor -> 0.3.0.
set -euo pipefail

if ! [[ ${1:-} =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
  echo "not a version: ${1:-}" >&2
  exit 1
fi
major=${BASH_REMATCH[1]} minor=${BASH_REMATCH[2]} patch=${BASH_REMATCH[3]}
case ${2:-} in
patch) echo "$major.$minor.$((patch + 1))" ;;
minor) echo "$major.$((minor + 1)).0" ;;
major) echo "$((major + 1)).0.0" ;;
*)
  echo "not a kind of release: ${2:-} (patch, minor or major)" >&2
  exit 1
  ;;
esac
