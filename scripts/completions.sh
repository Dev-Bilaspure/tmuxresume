#!/bin/sh
# Writes the shell completion files that releases ship.
set -e
rm -rf completions
mkdir completions
go run ./cmd/tmuxresume completion bash >completions/tmuxresume.bash
go run ./cmd/tmuxresume completion zsh >completions/_tmuxresume
go run ./cmd/tmuxresume completion fish >completions/tmuxresume.fish
