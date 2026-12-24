#!/usr/bin/env bash
# Runs inside the container: builds a session of Claude Code panes, saves it,
# kills everything as a reboot would, resumes it and checks each pane came
# back on the right conversation, including after /clear and /rename, and that
# a session grouped with it, and one with a window linked from it, come back
# without starting them again.
set -euo pipefail

python3 /lab/fake_model.py &
mkdir -p ~/proj ~/notes
key=sk-ant-api03-fakefakefakefakefakefakefakefake
cat >~/.claude.json <<JSON
{"hasCompletedOnboarding": true, "theme": "dark",
 "customApiKeyResponses": {"approved": ["${key: -20}"], "rejected": []},
 "projects": {"/root/proj": {"hasTrustDialogAccepted": true}, "/root/notes": {"hasTrustDialogAccepted": true}}}
JSON
export ANTHROPIC_BASE_URL=http://127.0.0.1:8080 ANTHROPIC_API_KEY=$key
export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1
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

refute() {
	if t capture-pane -p -S - -t "$1" | grep -q -- "$2"; then
		echo "FAIL: $1 shows '$2'"
		exit 1
	fi
}

enter() {
	t send-keys -t "$1" -l "$2"
	sleep 0.5
	t send-keys -t "$1" Enter
}

ask() {
	wait_for "$1" "shift+tab"
	enter "$1" "$2"
	wait_for "$1" "Fake reply to: $2"
}

claude() {
	t new-window -d -t =work: -n "$1" -c "$2"
	t send-keys -t "=work:$1" claude Enter
}

echo "claude $(command claude --version | awk '{print $1}'), tmux $(tmux -V | awk '{print $2}')"
t -f /dev/null new-session -d -s work -n shell -x 200 -y 50 -c ~/proj
claude alpha ~/proj
claude cleared ~/proj
claude renamed ~/notes
claude fresh ~/proj
ask =work:alpha "alpha topic"
ask =work:cleared "old topic"
enter =work:cleared "/clear"
ask =work:cleared "new topic"
ask =work:renamed "rename topic"
enter =work:renamed "/rename auth work"
wait_for =work:fresh "shift+tab"
t new-session -d -t =work -s side
t select-window -t =side:renamed
t new-session -d -s peek -c ~/notes
t link-window -s =work:alpha -t =peek:3
sleep 2

tmuxresume -L e2e save work side peek
saved=$(tmuxresume -L e2e show work)
echo "$saved"
grep -q "auth work" <<<"$saved" || { echo "FAIL: the rename wasn't saved"; exit 1; }
grep -q "(new conversation)" <<<"$saved" || { echo "FAIL: the unused claude wasn't saved as new"; exit 1; }
if grep -q "proj-" <<<"$saved"; then
	echo "FAIL: saved Claude's made-up name as if the user chose it"
	exit 1
fi

t kill-server
pkill -f claude || true
sleep 1

tmuxresume -L e2e resume work -d
wait_for =work:alpha "Fake reply to: alpha topic"
wait_for =work:cleared "Fake reply to: new topic"
wait_for =work:renamed "Fake reply to: rename topic"
wait_for =work:fresh "shift+tab"
refute =work:cleared "old topic"
refute =work:fresh "Fake reply"
refute =work:fresh "Resume session"

tmuxresume -L e2e resume side -d
if [ "$(t list-windows -t =side -F '#{window_id}')" != "$(t list-windows -t =work -F '#{window_id}')" ]; then
	echo "FAIL: side didn't join work's group"
	exit 1
fi
[ "$(t display-message -p -t =side: '#{window_name}')" = renamed ] || { echo "FAIL: side lost its current window"; exit 1; }
tmuxresume -L e2e resume peek -d
if [ "$(t display-message -p -t =peek:3 '#{window_id}')" != "$(t display-message -p -t =work:alpha '#{window_id}')" ]; then
	echo "FAIL: peek didn't get work's alpha window back"
	exit 1
fi
panes=$(t list-panes -a -F '#{pane_id}' | sort -u | wc -l)
[ "$panes" -eq 6 ] || { echo "FAIL: $panes panes running, want 6"; exit 1; }
echo PASS
