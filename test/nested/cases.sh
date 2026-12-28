#!/usr/bin/env bash
# Runs inside the container: panes running another tmux, on another socket, on
# the default one through TMUX=, in the foreground with -D, and on another
# machine over ssh, are saved as the commands that reach that same server and
# typed back unrun, while each server's own watcher saves its own sessions and
# brings them back once that tmux starts again.
set -u
export SHELL=/bin/sh TMUX=
export TMUXRESUME_HOME=$HOME/state TMUXRESUME_CONFIG=$HOME/state/config.toml CLAUDE_CONFIG_DIR=$HOME/claude
W=$HOME/work
ID1=11111111-1111-4111-8111-111111111111
ID2=22222222-2222-4222-8222-222222222222
ID3=33333333-3333-4333-8333-333333333333
fail=0

o() { tmux -L outer "$@"; }
pair() { tmux -S "$HOME/$1/pair" "${@:2}"; }
remote() { ssh far@localhost "$@"; }
ok() { echo "  ok    $1"; }
bad() { echo "  FAIL  $1"; fail=1; }
check() { local d=$1; shift; if "$@"; then ok "$d"; else bad "$d"; fi; }
eq() { [ "$1" = "$2" ] || { echo "        got [$1] want [$2]"; return 1; }; }
until_() { for _ in $(seq 150); do "$@" >/dev/null 2>&1 && return; sleep 0.2; done; "$@"; }
up() { tmux -L "$1" has-session 2>/dev/null; }
# tmux 3.0 and 3.1 take a moment to exit, waiting for the watcher
down() { case $(tmux -L "$1" list-sessions 2>&1) in "no server running"* | "error connecting"*) ;; *) return 1 ;; esac; }

# saved SERVER SESSION WINDOW prints the program of the window's pane
saved() { jq -c --arg w "$3" '.windows[] | select(.name == $w) | .panes[0].program' "$HOME/state/$1/sessions/$2/current.json" 2>/dev/null; }
command_() { local IFS=, a=(); for x; do a+=("\"$x\""); done; printf '{"kind":"command","command":[%s]}' "${a[*]}"; }
agent() { printf '{"kind":"agent","agent":{"tool":"claude","id":"%s"}}' "$1"; }
is_saved() { eq "$(saved "$1" "$2" "$3")" "$4"; }
# lists P YES NO: the socket P/pair lists session YES but not NO
lists() { local out; out=$(tmuxresume -S "$HOME/$1/pair" ls); grep -qw "$2" <<<"$out" && ! grep -qw "$3" <<<"$out"; }
recording() { tmuxresume -S "$HOME/$1/pair" doctor | grep -q "watcher *recording"; }
windows() { tmux -L "$1" list-windows -t "=$2" -F '#W' 2>/dev/null | tr '\n' ' '; }

typed() { o capture-pane -p -J -t "=top:$1" | grep -qF -- "$2"; }
runs() { eq "$(o display-message -p -t "=top:$1" '#{pane_current_command}')" "$2"; }
count() { eq "$(pgrep -u "${3:-tester}" -fc "^claude --resume $1" || true)" "$2"; }
# waits for a restarted program, then makes sure no second copy follows
running() {
	for _ in $(seq 100); do [ "$(pgrep -u tester -fc "^claude --resume $1" || true)" -ge "$2" ] && break; sleep 0.1; done
	sleep 1
	count "$1" "$2"
}

servers="outer inner default fore"
stop_all() {
	for s in $servers; do tmux -L "$s" kill-server 2>/dev/null; done
	for p in a b; do pair $p kill-server 2>/dev/null; done
	for s in $servers; do until_ down "$s"; done
	pkill -u tester -f '^claude' 2>/dev/null
	until_ eval '! pgrep -u tester -f "^claude" >/dev/null'
}

echo "tmux $(tmux -V | cut -d' ' -f2)"
foreground=0
tmux -D -V >/dev/null 2>&1 && foreground=1

mkdir -p "$W" "$HOME/state" "$CLAUDE_CONFIG_DIR/projects/p"
touch "$CLAUDE_CONFIG_DIR/projects/p/$ID1.jsonl" "$CLAUDE_CONFIG_DIR/projects/p/$ID2.jsonl"
printf '[restore]\non_start = true\n' >"$TMUXRESUME_CONFIG"

echo "== every server saves its own sessions"
o new-session -d -s top -n nest -c "$W" -x 160 -y 40
o new-session -d -s main -n outer-main -c "$W"
o send-keys -t =top:nest 'tmux -L inner new-session -A -s deep' Enter
until_ up inner
tmux -L inner new-window -d -t =deep: -n agent -c "$W" "claude --resume $ID1"
tmux -L inner new-session -d -s main -n inner-main -c "$W"
mkdir -p "$HOME/a" "$HOME/b"
pair a new-session -d -s alpha -c "$W"
pair b new-session -d -s beta -c "$W"

o new-window -d -t =top: -n plain -c "$W"
o send-keys -t =top:plain 'TMUX= tmux new-session -A -s plain' Enter
until_ up default
o new-window -d -t =top: -n unset -c "$W"
o send-keys -t =top:unset 'env -u TMUX tmux attach -t plain' Enter

if [ $foreground = 1 ]; then
	o new-window -d -t =top: -n fg -c "$W"
	o send-keys -t =top:fg 'tmux -L fore -D' Enter
	until_ test -S "/tmp/tmux-$(id -u)/fore"
	tmux -L fore new-session -d -s f1 -n agent -c "$W" "claude --resume $ID2"
fi

o new-window -d -t =top: -n far -c "$W"
o send-keys -t =top:far 'ssh -t far@localhost tmux new-session -A -s remote' Enter
until_ remote tmux has-session -t remote
remote "tmux new-window -d -t =remote: -n agent 'claude --resume $ID3'"

nest=$(command_ tmux -L inner new-session -A -s deep)
plain=$(command_ tmux -L default new-session -A -s plain)
unset_=$(command_ tmux -L default attach -t plain)
fg=$(command_ tmux -L fore -D)
far=$(command_ ssh -t far@localhost tmux new-session -A -s remote)
check "a pane on another socket is saved as its tmux command" until_ is_saved outer top nest "$nest"
check "TMUX= is saved as the default socket" until_ is_saved outer top plain "$plain"
check "env -u TMUX too" until_ is_saved outer top unset "$unset_"
check "ssh is saved as the ssh command" until_ is_saved outer top far "$far"
check "the inner server saves its own conversation" until_ is_saved inner deep agent "$(agent $ID1)"
check "the default server saves its own session" until_ test -f "$HOME/state/default/sessions/plain/current.json"
if [ $foreground = 1 ]; then
	check "tmux -D is saved as itself, not the conversation inside it" until_ is_saved outer top fg "$fg"
	check "the -D server saves its own conversation" until_ is_saved fore f1 agent "$(agent $ID2)"
fi
check "the remote machine saves its own conversation" until_ eval 'remote cat .local/state/tmuxresume/default/sessions/remote/current.json | grep -q $ID3'
check "two sessions named main stay apart" until_ eval '[ "$(saved outer main outer-main)" = "{\"kind\":\"shell\"}" ] && [ "$(saved inner main inner-main)" = "{\"kind\":\"shell\"}" ]'
check "outer main has only its own window" eq "$(jq -r '[.windows[].name] | join(" ")' "$HOME/state/outer/sessions/main/current.json")" "outer-main"
check "sockets named pair in two directories are saved apart" until_ eval '[ "$(ls -d "$HOME"/state/pair-* | wc -l)" = 2 ]'
check "with a watcher each" eval 'recording a && recording b'
check "each lists only its own session" eval 'lists a alpha beta && lists b beta alpha'
check "no local server saved the remote session" eval '! ls "$HOME"/state/*/sessions | grep -qx remote'
check "nothing saved a conversation twice" eq "$(grep -l "$ID1" -r "$HOME"/state/*/sessions/*/current.json | wc -l | tr -d ' ')" 1

echo "== restarting the outer tmux types the nested commands without running them"
stop_all
check "the remote machine keeps running" count $ID3 1 far
o new-session -d -s boot -c "$W"
check "top comes back" until_ eval '[ "$(windows outer top)" != "" ]'
nested="nest plain unset far"
[ $foreground = 1 ] && nested="$nested fg"
for w in $nested; do
	line=$(saved outer top "$w" | jq -r '.command | join(" ")')
	check "$w types $line" until_ typed "$w" "$line"
	check "$w doesn't run it" runs "$w" sh
done
check "outer main has its own window" eq "$(windows outer main)" "outer-main "
for s in inner default fore; do check "no $s server was started" down $s; done
check "no conversation was resumed" eval 'count $ID1 0 && count $ID2 0'

echo "== starting each inner tmux again brings back its own sessions"
o send-keys -t =top:nest Enter
check "the inner server restores deep" until_ eval '[[ "$(windows inner deep)" == *agent* ]]'
check "and its own main" until_ eval '[ "$(windows inner main)" = "inner-main " ]'
check "its conversation is resumed once" running $ID1 1
check "the outer pane is attached to it" until_ runs nest tmux

o send-keys -t =top:plain Enter
check "the default server has plain" until_ tmux -L default has-session -t =plain
check "the outer pane is attached to it" until_ runs plain tmux
check "rather than refusing to nest" eval '! o capture-pane -p -t =top:plain | grep -q "nested with care"'

if [ $foreground = 1 ]; then
	o send-keys -t =top:fg Enter
	check "the -D server restores f1" until_ eval '[ "$(windows fore f1)" != "" ]'
	check "its conversation is resumed once" running $ID2 1
fi

o send-keys -t =top:far Enter
check "ssh reattaches to the remote session" until_ runs far ssh
check "the remote conversation still runs once" count $ID3 1 far
check "conversation 1 still runs once" running $ID1 1
check "the outer server saves the nested tmux again" until_ is_saved outer top nest "$nest"
if [ $foreground = 1 ]; then
	check "and tmux -D, not the conversation inside it" until_ is_saved outer top fg "$fg"
fi

stop_all
remote tmux kill-server 2>/dev/null
[ $fail = 0 ] && echo "PASS" || echo "FAIL"
exit $fail
