#!/usr/bin/env bash
# Runs inside the container: builds grouped sessions and linked windows in all
# the shapes they come in, saves them, restarts tmux and checks every shared
# window comes back once, in each session it was in, with each session showing
# its own window and every program and conversation started once.
set -u
export SHELL=/bin/sh TMUX=
W=$HOME/work; mkdir -p "$W"
ID1=11111111-1111-4111-8111-111111111111
ID2=22222222-2222-4222-8222-222222222222
S=e2e
fail=0

t() { tmux -L "$S" "$@"; }
R() { tmuxresume -L "$S" "$@"; }
ok() { echo "  ok    $1"; }
bad() { echo "  FAIL  $1"; fail=1; }
check() { local d=$1; shift; if "$@"; then ok "$d"; else bad "$d"; fi; }
eq() { [ "$1" = "$2" ] || { echo "        got [$1] want [$2]"; return 1; }; }

fresh() {
	stop_server
	rm -rf "$HOME/state" "$HOME/claude" "$HOME/.tmux.conf"
	export TMUXRESUME_HOME=$HOME/state TMUXRESUME_CONFIG=$HOME/state/config.toml CLAUDE_CONFIG_DIR=$HOME/claude
	mkdir -p "$HOME/state" "$HOME/claude/projects/p"
	touch "$HOME/claude/projects/p/$ID1.jsonl" "$HOME/claude/projects/p/$ID2.jsonl"
	: >"$TMUXRESUME_CONFIG"
}
stop_server() {
	t kill-server 2>/dev/null
	for _ in $(seq 200); do
		case $(t list-sessions 2>&1) in "no server running"* | "error connecting"*) break ;; esac
		sleep 0.05
	done
	pkill -f "^tail -f $W" 2>/dev/null; pkill -x claude 2>/dev/null
	for _ in $(seq 50); do pgrep -f "^tail -f $W" >/dev/null || pgrep -x claude >/dev/null || break; sleep 0.1; done
}
reboot() { stop_server; t -f /dev/null new-session -d -s boot -c "$W"; }
start() { t -f /dev/null new-session -d -s "$1" -n "$2" -c "$W" ${3:+"$3"}; }
win() { t new-window -d -t "=$1:" -n "$2" -c "$W" ${3:+"$3"}; }
join() { t new-session -d -t "=$1" -s "$2"; }
pick() { t select-window -t "=$1:$2"; }

wins() { t list-windows -t "=$1" -F '#{window_id}' 2>/dev/null | tr '\n' ' '; }
same() { [ -n "$(wins "$1")" ] && eq "$(wins "$1")" "$(wins "$2")"; }
apart() { local a b; a=$(wins "$1"); for b in $(wins "$2"); do case " $a " in *" $b "*) echo "        $1 and $2 share $b"; return 1 ;; esac; done; }
cur() { eq "$(t display-message -p -t "=$1:" '#{window_name}')" "$2"; }
wid() { t display-message -p -t "=$1" '#{window_id}' 2>/dev/null; }
linked() { [ -n "$(wid "$1")" ] && eq "$(wid "$1")" "$(wid "$2")"; }
sessions() { eq "$(t list-sessions -F '#{session_name}' | tr '\n' ' ')" "$1"; }
groups() { eq "$(t list-sessions -F '#{?session_grouped,#{session_group},-}' | grep -v '^-$' | sort -u | wc -l | tr -d ' ')" "$1"; }
panes() { eq "$(t list-panes -a -F '#{pane_id}' | sort -u | wc -l | tr -d ' ')" "$1"; }
count() { eq "$(pgrep -fc "^$1" || true)" "$2"; }
# waits for a restarted program, then makes sure no second copy follows
running() {
	for _ in $(seq 60); do [ "$(pgrep -fc "^$1" || true)" -ge "$2" ] && break; sleep 0.1; done
	sleep 0.5
	count "$1" "$2"
}
log() { echo "tail -f $W/$1.log"; }
tailw() { touch "$W/$1.log"; echo "tail -f $W/$1.log"; }

echo "tmux $(tmux -V | cut -d' ' -f2)"

echo "== two groups, splits, zoom and a plain session"
fresh
start a1 edit
t split-window -h -t "=a1:edit" -c "$W"
t split-window -v -t "=a1:edit" -c "$W"
t select-layout -t "=a1:edit" main-vertical
t resize-pane -Z -t "=a1:edit.1"
win a1 logs "$(tailw a)"
win a1 agent "claude --resume $ID1"
join a1 a2; join a1 a3
start b1 x "$(tailw b)"
win b1 y "claude --resume $ID2"
join b1 b2
start notes n "$(tailw n)"
pick a1 edit; pick a2 logs; pick a3 agent; pick b1 x; pick b2 y
sleep 0.5
layout=$(t display-message -p -t "=a1:edit" '#{window_layout}' | sed -E 's/^[^,]*,//; s/([0-9]+x[0-9]+,[0-9]+,[0-9]+),[0-9]+/\1/g')
R save >/dev/null
reboot
dry=$(R resume --all --dry-run)
check "dry run builds 3 sessions and joins 3" eq "$(grep -c 'new-session -d -s' <<<"$dry") $(grep -c 'new-session -d -t' <<<"$dry")" "3 3"
R resume --all >/dev/null 2>&1
check "sessions" sessions "a1 a2 a3 b1 b2 boot notes "
check "a2 shares a1's windows" same a1 a2
check "a3 shares a1's windows" same a1 a3
check "b2 shares b1's windows" same b1 b2
check "the groups stay apart" apart a1 b1
check "notes stays apart" apart a1 notes
check "two groups" groups 2
check "current windows" eq "$(t display-message -p -t =a1: '#W') $(t display-message -p -t =a2: '#W') $(t display-message -p -t =a3: '#W') $(t display-message -p -t =b1: '#W') $(t display-message -p -t =b2: '#W')" "edit logs agent x y"
check "one set of panes" panes 9
check "split window has 3 panes, zoomed" eq "$(t display-message -p -t =a1:edit '#{window_panes} #{window_zoomed_flag}')" "3 1"
check "split layout kept" eq "$(t display-message -p -t "=a1:edit" '#{window_layout}' | sed -E 's/^[^,]*,//; s/([0-9]+x[0-9]+,[0-9]+,[0-9]+),[0-9]+/\1/g')" "$layout"
check "tail a runs once" running "$(log a)" 1
check "tail b runs once" running "$(log b)" 1
check "tail n runs once" running "$(log n)" 1
check "conversation 1 resumed once" running "claude --resume $ID1" 1
check "conversation 2 resumed once" running "claude --resume $ID2" 1

echo "== resuming members one at a time, out of order"
reboot
R resume a3 -d >/dev/null; R resume b2 -d >/dev/null; R resume a1 -d >/dev/null; R resume b1 -d >/dev/null; R resume a2 -d >/dev/null
check "a1 a2 a3 share" eval 'same a3 a1 && same a3 a2'
check "b1 b2 share" same b2 b1
check "current windows" eq "$(t display-message -p -t =a1: '#W') $(t display-message -p -t =a2: '#W') $(t display-message -p -t =a3: '#W')" "edit logs agent"
check "conversation 1 resumed once" running "claude --resume $ID1" 1
check "tail a runs once" running "$(log a)" 1

check "no snapshot saved a pane mid-start" eval '! grep -rq start-pane "$HOME/state"'

echo "== --as joins, --snapshot copies"
R resume a2 --as a2-copy -d >/dev/null
check "a2-copy joins the group" same a1 a2-copy
check "a2-copy shows a2's window" cur a2-copy logs
check "no second conversation" running "claude --resume $ID1" 1
R save >/dev/null
old=$(ls "$HOME/state/$S/sessions/a1/history" | head -1); old=${old%.json}
R resume a1 --snapshot "$old" --as a1-old -d >/dev/null 2>&1
check "an older snapshot is rebuilt apart" apart a1 a1-old
check "and isn't grouped" eq "$(t display-message -p -t =a1-old: '#{session_grouped}#{@tmuxresume-group}')" "0"

echo "== the session the group is named after is gone"
fresh
start main code; win main logs "$(tailw m)"; join main side; pick side logs
R save >/dev/null
t kill-session -t =main
check "tmux keeps the group's name" eq "$(t display-message -p -t =side: '#{session_group}')" main
R save >/dev/null
reboot
R resume --all >/dev/null 2>&1
check "main and side share" same main side
check "current windows" eq "$(t display-message -p -t =main: '#W') $(t display-message -p -t =side: '#W')" "code logs"
check "tail runs once" running "$(log m)" 1
reboot
R resume side -d >/dev/null
t kill-session -t =side 2>/dev/null
R resume main -d >/dev/null; R resume side -d >/dev/null
check "rebuilt group whose first session closed, still one" eval 'same main side && panes 3'

echo "== watcher: rename, untrack and restore on start"
fresh
printf '[watch]\ninterval = "1s"\ngrace = "2s"\n[restore]\non_start = true\n' >"$TMUXRESUME_CONFIG"
echo 'run-shell -b "tmuxresume -S #{socket_path} watch"' >"$HOME/.tmux.conf"
t new-session -d -s main -n code -c "$W"; win main logs "$(tailw w)"; win main agent "claude --resume $ID1"
join main side; join main third; join main skip
pick side logs; pick third agent
R untrack skip >/dev/null
t rename-session -t =side side2
sleep 4
check "watcher saved main, side2, third" eq "$(R ls | awk 'NR>1{print $1}' | tr '\n' ' ')" "main side2 third "
stop_server
t new-session -d -c "$W"
for _ in $(seq 100); do [ "$(t list-sessions -F '#S' | tr '\n' ' ')" = "main side2 third " ] && break; sleep 0.1; done
check "restored on start" sessions "main side2 third "
check "one group" eval 'same main side2 && same main third && groups 1'
check "current windows" eq "$(t display-message -p -t =main: '#W') $(t display-message -p -t =side2: '#W') $(t display-message -p -t =third: '#W')" "code logs agent"
check "conversation resumed once" running "claude --resume $ID1" 1
check "tail runs once" running "$(log w)" 1
t kill-session -t =third
sleep 4
R resume third -d >/dev/null
check "a member closed and resumed later rejoins" same main third
check "still one conversation" running "claude --resume $ID1" 1
t kill-window -t =main:logs
sleep 4
check "reopen offers the closed window once" eq "$(R reopen | grep -c 'window logs')" 1

check "the watcher saved no pane mid-start" eval '! grep -rq start-pane "$HOME/state"'

echo "== only one member tracked"
fresh
start main code; win main logs "$(tailw u)"; join main side; pick side logs
R untrack main >/dev/null
R save >/dev/null
reboot
R resume --all >/dev/null 2>&1
check "side alone comes back with every window" eq "$(t list-sessions -F '#S' | tr '\n' ' ') $(t list-windows -t =side -F '#W' | tr '\n' ' ')" "boot side  code logs "
check "tail runs once" running "$(log u)" 1
R resume main -d >/dev/null 2>&1 && bad "main is not saved" || ok "main was never saved"

echo "== the group's current window is gone"
fresh
start main code; win main logs; win main top; join main side; pick side top
R save >/dev/null
reboot
R resume main -d >/dev/null
t kill-window -t =main:top
if out=$(R resume side -d 2>&1) && same main side; then ok "side still joins"; else bad "side still joins"; fi
check "with a warning" grep -q "could not show window 2 (top)" <<<"$out"

echo "== a new group reuses the old one's name on the same server"
fresh
start keep k
start main code; win main logs; join main side; pick side logs
R save >/dev/null
t kill-session -t =side; t kill-session -t =main
start main fresh "$(tailw f)"; join main other
R resume side -d >/dev/null 2>&1
check "side joins the group now running under that name" same main side
check "and starts nothing" running "$(log f)" 1

echo "== the whole server restarts before the old member comes back"
fresh
start main code; win main logs "$(tailw h)"; join main side; pick side logs
R save >/dev/null
stop_server
start main fresh; join main other
R resume side -d >/dev/null 2>&1
check "side doesn't join an unrelated group from a new server" apart main side
check "side comes back with its own windows" eq "$(t list-windows -t =side -F '#W' | tr '\n' ' ')" "code logs "

echo "== two servers with groups of the same name"
fresh
for S in sa sb; do start main code; win main logs "$(tailw "$S")"; join main side; pick side logs; R save >/dev/null; done
for S in sa sb; do reboot; done
for S in sa sb; do R resume --all >/dev/null 2>&1; done
for S in sa sb; do check "$S: one group" eval 'same main side && groups 1 && cur side logs'; check "$S: tail runs once" running "$(log "$S")" 1; done
for S in sa sb; do stop_server; done
S=e2e

echo "== linked windows"
link_up() {
	t new-session -d -s main -n code -c "$W"; win main logs "$(tailw k)"; win main agent "claude --resume $ID1"
	join main side; pick side logs
	t new-session -d -s other -n o -c "$W"
	t link-window -s =main:logs -t =other:5
	t link-window -s =main:agent -t =other:6
	t link-window -s =main:logs -t =main:7
	t new-session -d -s view -c "$W"
	t link-window -s =main:code -t =view:2
	t kill-window -t =view:0
	pick other 6
}
linked_ok() {
	check "other:5 and main:7 are main's logs" eval 'linked other:5 main:1 && linked main:7 main:1'
	check "other:6 is main's agent" linked other:6 main:2
	check "view has only main's code" eval 'linked view:2 main:0 && eq "$(t list-windows -t =view -F "#I")" 2'
	check "side shares main's windows" same main side
	check "other's own window stays apart" eval '[ -n "$(wid other:0)" ] && ! wins main | grep -qwF -- "$(wid other:0)"'
	check "current windows" eq "$(t display-message -p -t =side: '#W') $(t display-message -p -t =other: '#W')" "logs agent"
	check "one set of panes" panes "$1"
	check "tail runs once" running "$(log k)" 1
	check "conversation resumed once" running "claude --resume $ID1" 1
}
fresh
link_up
R save >/dev/null
reboot
dry=$(R resume --all --dry-run)
check "dry run links 4 windows" eq "$(grep -c 'link-window' <<<"$dry")" 4
R resume --all >/dev/null 2>&1
linked_ok 5

echo "== linked windows resumed one at a time, out of order"
reboot
for s in view other side main; do R resume "$s" -d >/dev/null; done
linked_ok 5

echo "== linked windows the watcher saved after the other sessions closed"
fresh
printf '[watch]\ninterval = "1s"\ngrace = "2s"\n[restore]\non_start = true\n' >"$TMUXRESUME_CONFIG"
echo 'run-shell -b "tmuxresume -S #{socket_path} watch"' >"$HOME/.tmux.conf"
link_up
sleep 3
t kill-session -t =other; t kill-session -t =view
sleep 4
check "main is still saved with its links" eq "$(grep -o '"link"' "$HOME/state/$S/sessions/main/current.json" | wc -l | tr -d ' ')" 4
stop_server
t new-session -d -c "$W"
for _ in $(seq 100); do [ "$(t list-sessions -F '#S' | tr '\n' ' ')" = "main other side view " ] && break; sleep 0.1; done
check "restored on start" sessions "main other side view "
linked_ok 4

echo "== a window linked into another session"
fresh
start main code; win main logs "$(tailw l)"; join main side
start other o
t link-window -s =main:logs -t =other:5
R save >/dev/null
t kill-window -t =main:logs
sleep 0.3
check "reopen offers it once" eq "$(R reopen | grep -c 'window logs')" 1

stop_server
[ $fail -eq 0 ] && echo PASS || echo FAIL
exit $fail
