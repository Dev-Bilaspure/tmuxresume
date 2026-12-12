#!/bin/sh
# Runs as the test user: types into real shells inside tmux and checks what Tab offers.
T() { echo "=work:t-$w"; }
screen() { tmux capture-pane -p -t "$(T)" | grep -v '^$'; }
fail() {
  echo "FAIL: $w: $*"
  screen | tail -12; exit 1
}
waitfor() {
  i=0
  while ! screen | grep -q -- "$1"; do
    i=$((i + 1))
    [ $i -gt 40 ] && fail "never showed '$1'"
    sleep 0.25
  done
}
step() {
  tmux send-keys -t "$(T)" C-c
  sleep 0.5
  tmux send-keys -t "$(T)" C-u "clear" Enter
  sleep 0.8
  tmux send-keys -t "$(T)" "$1"
  for _ in 1 2 3; do
    tmux send-keys -t "$(T)" Tab
    sleep 0.5
  done
  waitfor "$2"
}
[ -f ~/.zshrc ] || printf 'autoload -Uz compinit && compinit\n' >~/.zshrc
tmux new-session -d -s work -x 200 -y 50
tmux new-session -d -s notes
sleep 1
for i in 1 2 3 4; do
  tmux new-window -d -t =notes:
  sleep 1.1
  tmuxresume save >/dev/null
done
for w in bash zsh fish; do
  command -v $w >/dev/null || continue
  case $w in bash) cmd="bash -l" ;; *) cmd=$w ;; esac
  tmux new-window -d -t =work: -n "t-$w" "$cmd"
  sleep 1.5
  step "tmuxresume reo" "tmuxresume reopen"
  step "tmuxresume resume " "notes"
  screen | grep -q "work" || fail "no work session offered"
  screen | grep -q "saved " || fail "no descriptions"
  step "tmuxresume resume --sn" "resume --snapshot"
  step "tmuxresume resume notes --snapshot " " at "
  times=$(screen | grep -o 'at [0-9][0-9]:[0-9][0-9]:[0-9][0-9]')
  [ "$(echo "$times" | wc -l)" -ge 3 ] || fail "snapshots missing"
  [ "$times" = "$(echo "$times" | sort -r)" ] || fail "snapshots not newest first"
  step "tmuxresume track " "not tracked\|running"
  step "tmuxresume " "doctor"
  screen | grep -q "start-pane" && fail "hidden command offered"
  step "tmuxresume -L " "default"
  echo "ok: $w completes commands, flags, sessions, snapshots and sockets"
  step "tmuxresume resume " "notes"
  screen | tail -3 | sed 's/^/    /'
done
echo PASS
