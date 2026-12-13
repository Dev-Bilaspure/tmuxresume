#!/usr/bin/env bash
# Starts recording for the TPM plugin. A tmuxresume already on PATH, as from
# Homebrew or a package, is used as it is. Otherwise the plugin uses the
# release named in VERSION, downloading and checking it the first time. What
# it does is shown in tmux and kept in plugin.log.
set -u

dir=$(cd "$(dirname "$0")/.." && pwd)
version=$(tr -d '[:space:]' <"$dir/VERSION")
releases=${TMUXRESUME_DOWNLOAD_URL:-https://github.com/Dev-Bilaspure/tmuxresume/releases/download}
bin=$dir/bin/tmuxresume

log() {
  echo "$(date '+%Y-%m-%d %H:%M:%S') $*" >>"$dir/plugin.log"
}

say() {
  tmux display-message "tmuxresume: $*"
  log "$*"
}

# hint stays up long enough to read, where tmux can hold a message (3.2+).
hint() {
  tmux display-message -d 15000 "tmuxresume: $*" 2>/dev/null || tmux display-message "tmuxresume: $*"
  log "$*"
}

fetch() {
  if command -v curl >/dev/null; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null; then
    wget -q -O "$2" "$1"
  else
    return 1
  fi
}

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d' ' -f1
  elif command -v shasum >/dev/null; then
    shasum -a 256 "$1" | cut -d' ' -f1
  elif command -v sha256 >/dev/null; then
    sha256 -q "$1"
  fi
}

platform() {
  local os arch
  case $(uname -s) in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  FreeBSD) os=freebsd ;;
  *) return 1 ;;
  esac
  case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) return 1 ;;
  esac
  echo "${os}_${arch}"
}

install() {
  local platform name tmp want
  if ! platform=$(platform); then
    say "no release for $(uname -sm); see github.com/Dev-Bilaspure/tmuxresume#install"
    return 1
  fi
  name=tmuxresume_${version}_${platform}.tar.gz
  tmp=$(mktemp -d) || return 1
  trap 'rm -rf "$tmp"' RETURN
  if ! fetch "$releases/v$version/$name" "$tmp/$name" || ! fetch "$releases/v$version/checksums.txt" "$tmp/checksums.txt"; then
    say "couldn't download v$version; see github.com/Dev-Bilaspure/tmuxresume#install"
    return 1
  fi
  want=$(awk -v name="$name" '$2 == name { print $1 }' "$tmp/checksums.txt")
  if [ -z "$want" ] || [ "$(sha256 "$tmp/$name")" != "$want" ]; then
    say "the v$version download didn't match its checksum, so it wasn't installed"
    return 1
  fi
  if ! tar -xzf "$tmp/$name" -C "$tmp" tmuxresume || ! mkdir -p "$dir/bin" ||
    ! mv "$tmp/tmuxresume" "$bin.new" || ! mv -f "$bin.new" "$bin"; then
    say "couldn't unpack v$version"
    return 1
  fi
  say "installed v$version"
}

if command -v tmuxresume >/dev/null; then
  exec tmuxresume watch
fi
if [ "$("$bin" --version 2>/dev/null)" != "tmuxresume version $version" ]; then
  fresh=$([ -e "$bin" ] || echo yes)
  install || [ -x "$bin" ] || exit 0
  if [ -n "$fresh" ]; then
    hint "recording now. For restore on start and pane output, run ${bin/#$HOME/\~} init"
  fi
fi
exec "$bin" watch
