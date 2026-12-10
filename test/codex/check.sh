#!/usr/bin/env bash
# Runs inside the container: builds a session of Codex panes, saves it, kills
# everything as a reboot would, resumes it and checks each pane came back on
# the right conversation.
set -euo pipefail

python3 /lab/fake_model.py &
mkdir -p ~/.codex ~/proj ~/notes
cp /lab/config.toml ~/.codex/config.toml
export PATH=/lab/.build:$PATH
t() { tmux -L e2e "$@"; }

wait_for() {
	local target=$1 pattern=$2
	for _ in $(seq 100); do
		t capture-pane -p -t "$target" 2>/dev/null | grep -q -- "$pattern" && return
		sleep 0.2
	done
	echo "FAIL: $target never showed '$pattern'"
	t capture-pane -p -t "$target" | grep -v '^\s*$' | tail -15
	exit 1
}

ask() {
	wait_for "$1" "Ask Codex"
	t send-keys -t "$1" -l "$2"
	sleep 0.5
	t send-keys -t "$1" Enter
	wait_for "$1" "Fake model reply to: $2"
}

codex() {
	t new-window -d -t =work: -n "$1" -c "$2"
	t send-keys -t "=work:$1" codex Enter
}

echo "codex $(command codex --version 2>/dev/null | awk '{print $NF}'), tmux $(tmux -V | awk '{print $2}')"
t -f /dev/null new-session -d -s work -n shell -x 200 -y 50 -c ~/proj
codex alpha ~/proj
codex beta ~/proj
codex fresh ~/proj
codex gamma ~/notes
ask =work:alpha "alpha topic"
ask =work:beta "beta topic"
ask =work:gamma "gamma first"
t send-keys -t =work:gamma -l "/rename"
sleep 0.5
t send-keys -t =work:gamma Enter
wait_for =work:gamma "Rename thread"
t send-keys -t =work:gamma C-u
t send-keys -t =work:gamma -l "gamma renamed"
sleep 0.5
t send-keys -t =work:gamma Enter
wait_title() {
	for _ in $(seq 50); do
		[[ $(t display -p -t "$1" '#{pane_title}') == "$2" ]] && return
		sleep 0.2
	done
	echo "FAIL: $1 is titled '$(t display -p -t "$1" '#{pane_title}')', expected '$2'"
	exit 1
}
wait_title =work:gamma "gamma renamed | notes"
wait_for =work:fresh "Ask Codex"
sleep 1

tmuxresume -L e2e save work
tmuxresume -L e2e show work

t kill-server
pkill -f 'bin/codex' || true
sleep 1

tmuxresume -L e2e resume work -d
wait_for =work:alpha "Fake model reply to: alpha topic"
wait_for =work:beta "Fake model reply to: beta topic"
wait_for =work:gamma "Fake model reply to: gamma first"
wait_for =work:fresh "Ask Codex"
wait_title =work:gamma "gamma renamed | notes"
if t capture-pane -p -t =work:fresh | grep -q "Fake model reply"; then
	echo "FAIL: the fresh pane resumed a conversation"
	exit 1
fi
if t capture-pane -p -t =work:alpha | grep -q "beta topic"; then
	echo "FAIL: alpha came back with beta's conversation"
	exit 1
fi
t list-panes -s -t =work -F '#{window_name}: #{pane_title}'
echo PASS
