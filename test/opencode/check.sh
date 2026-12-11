#!/usr/bin/env bash
# Runs inside the container: builds a session of OpenCode panes, saves it,
# kills everything as a reboot would, resumes it and checks each pane came
# back on the right session.
set -euo pipefail

python3 /lab/fake_model.py &
mkdir -p ~/.config/opencode ~/proj ~/notes
cp /lab/opencode.json ~/.config/opencode/opencode.json
export PATH=/lab/.build:$PATH
t() { tmux -L e2e "$@"; }

wait_for() {
	local target=$1 pattern=$2
	for _ in $(seq 150); do
		t capture-pane -p -t "$target" 2>/dev/null | grep -q -- "$pattern" && return
		sleep 0.2
	done
	echo "FAIL: $target never showed '$pattern'"
	t capture-pane -p -t "$target" | grep -v '^\s*$' | tail -15
	exit 1
}

wait_title() {
	for _ in $(seq 100); do
		[[ $(t display -p -t "$1" '#{pane_title}') == "$2"* ]] && return
		sleep 0.2
	done
	echo "FAIL: $1 is titled '$(t display -p -t "$1" '#{pane_title}')', expected '$2'"
	exit 1
}

ask() {
	wait_for "$1" "ctrl+p commands"
	t send-keys -t "$1" -l "$2"
	sleep 0.5
	t send-keys -t "$1" Enter
	wait_for "$1" "Fake reply to: ${2:0:40}"
	wait_title "$1" "OC | Fake reply to:"
}

opencode() {
	local name=$1 dir=$2
	shift 2
	t new-window -d -t =work: -n "$name" -c "$dir"
	t send-keys -t "=work:$name" "opencode $*" Enter
}

echo "opencode $(command opencode --version), tmux $(tmux -V | awk '{print $2}')"
t -f /dev/null new-session -d -s work -n shell -x 200 -y 50 -c ~/proj
opencode alpha ~/proj
opencode beta ~/proj --agent plan
opencode long ~/notes
opencode fresh ~/proj
ask =work:alpha "alpha topic"
ask =work:beta "beta topic"
ask =work:long "a much longer topic about refactoring the authentication middleware"
wait_for =work:fresh "ctrl+p commands"
sleep 1

tmuxresume -L e2e save work
saved=$(tmuxresume -L e2e show work)
echo "$saved"
grep -q "(new conversation)" <<<"$saved" || { echo "FAIL: the fresh pane wasn't saved as new"; exit 1; }
grep -q -- "--agent plan" <<<"$saved" || { echo "FAIL: beta's flags weren't saved"; exit 1; }

t kill-server
pkill -f opencode || true
sleep 1

tmuxresume -L e2e resume work -d
wait_for =work:alpha "Fake reply to: alpha topic"
wait_for =work:beta "Fake reply to: beta topic"
wait_for =work:long "Fake reply to: a much longer topic"
wait_for =work:fresh "ctrl+p commands"
if t capture-pane -p -t =work:fresh | grep -q "Fake reply"; then
	echo "FAIL: the fresh pane resumed a session"
	exit 1
fi
if t capture-pane -p -t =work:alpha | grep -q "beta topic"; then
	echo "FAIL: alpha came back with beta's session"
	exit 1
fi
[[ $(t display -p -t =work:long '#{pane_current_path}') == /root/notes ]] || { echo "FAIL: long came back in the wrong directory"; exit 1; }
t list-panes -s -t =work -F '#{window_name}: #{pane_title}'
echo PASS
