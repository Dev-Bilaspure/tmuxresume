#!/usr/bin/env bash
# Checks shell completion the way people get it: builds the release packages
# and the Homebrew cask, installs each on a stock system in Docker, and presses
# Tab in bash, zsh and fish.
#
#   test/completion/run.sh                  every target
#   test/completion/run.sh fedora homebrew  some of them
set -euo pipefail
cd "$(dirname "$0")"

arch=$(docker version -f '{{.Server.Arch}}')
if ! out=$(docker run --rm -v "$PWD/../..":/src -w /src -e HOMEBREW_TAP_GITHUB_TOKEN=unused \
  goreleaser/goreleaser:latest release --snapshot --clean --skip=publish 2>&1); then
  echo "$out"
  exit 1
fi
rm -rf .build && mkdir .build
cp tab.sh ../../dist/*_linux_"$arch".{deb,rpm,apk} .build/
cp ../../dist/*_linux_amd64.tar.gz .build/tmuxresume.tar.gz
sha=$(shasum -a 256 .build/tmuxresume.tar.gz | cut -d' ' -f1)
perl -0pe "s|  on_macos do\n.*?\n  on_linux do\n.*?\n  end\n|  sha256 \"$sha\"\n  url \"file:///p/tmuxresume.tar.gz\"\n|s" \
  ../../dist/homebrew/Casks/tmuxresume.rb >.build/tmuxresume.rb

run() {
  echo "== $1"
  docker run --rm "${@:3}" -v "$PWD/.build":/p:ro "$2" sh -c "set -e; $setup"
}
targets=("$@")
[ ${#targets[@]} -gt 0 ] || targets=(debian ubuntu fedora alpine homebrew)
for t in "${targets[@]}"; do
  case $t in
  debian | ubuntu)
    setup='export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq >/dev/null && apt-get install -y -qq /p/*.deb bash-completion zsh fish procps >/dev/null
      useradd -m -s /bin/bash tester && su tester -c "cd ~ && /p/tab.sh"'
    image=debian:bookworm
    [ "$t" = ubuntu ] && image=ubuntu:24.04
    run "$t" "$image"
    ;;
  fedora)
    setup='dnf install -y -q /p/*.rpm bash-completion zsh fish procps-ng util-linux >/dev/null
      useradd -m -s /bin/bash tester && su tester -c "cd ~ && /p/tab.sh"'
    run fedora fedora:41
    ;;
  alpine)
    setup='apk add -q --allow-untrusted /p/*.apk bash bash-completion zsh fish procps >/dev/null
      adduser -D -s /bin/bash tester && su tester -c "cd ~ && /p/tab.sh"'
    run alpine alpine:3.20
    ;;
  homebrew)
    setup='export HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ENV_HINTS=1
      brew update -q >/dev/null 2>&1
      brew tap-new -q --no-git local/test >/dev/null
      mkdir -p "$(brew --repo local/test)/Casks" && cp /p/tmuxresume.rb "$(brew --repo local/test)/Casks/"
      brew install -q zsh fish bash-completion@2 >/dev/null 2>&1 && brew install -q --cask local/test/tmuxresume >/dev/null
      P=$(brew --prefix)
      printf "FPATH=\"$P/share/zsh/site-functions:\$FPATH\"\nautoload -Uz compinit && compinit\n" > ~/.zshrc
      printf ". $P/etc/profile.d/bash_completion.sh\n" > ~/.bash_profile
      PATH=$P/bin:$PATH && cd ~ && sh /p/tab.sh'
    run homebrew homebrew/brew:latest --platform linux/amd64
    ;;
  *)
    echo "unknown target $t" >&2
    exit 2
    ;;
  esac
done
