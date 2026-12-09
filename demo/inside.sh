#!/usr/bin/env bash
set -euo pipefail

export HOME=/demo ZDOTDIR=/demo SHELL=/bin/zsh LANG=C.UTF-8
export PATH=/demo/bin:$PATH CLAUDE_CONFIG_DIR=/demo/.claude
unset TMUX TMUX_PANE

mkdir -p /demo/bin /demo/projects/api /demo/projects/web
cp /vhs/.build/tmuxresume /vhs/claude /demo/bin/

cat >/demo/.zshrc <<'ZSH'
PROMPT='%F{blue}%1~%f %F{magenta}❯%f '
setopt interactive_comments
ZSH

cat >/demo/.tmux.conf <<'TMUX'
set -g base-index 1
set -g escape-time 0
set -g status-style bg=default,fg=colour244
set -g status-left '#[fg=colour75,bold] #S '
set -g status-left-length 20
set -g status-right ''
set -g window-status-current-style fg=colour255,bold
run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'
TMUX

cd /vhs
vhs demo.tape
