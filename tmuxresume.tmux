#!/usr/bin/env bash
# TPM runs this when tmux starts. The work happens in the background, so a
# first download never holds tmux up.
dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmux run-shell -b "'$dir/scripts/plugin.sh'"
