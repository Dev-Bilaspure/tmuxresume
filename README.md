# tmuxresume

![tmuxresume demo: a tmux session with a Claude Code pane is killed and brought back](demo/demo.gif)

Restart your machine and get your tmux sessions back: the windows, the splits,
the directories, and the Claude Code, Codex and OpenCode conversations that were
running in them.

```
$ tmuxresume ls
NAME    WINDOWS  PANES  AGENTS  SAVED      STATUS
dev     4        5      2       3h ago     saved
web     3        4      2       3h ago     saved

$ tmuxresume resume web
```

tmux sessions die when the server stops. tmuxresume keeps a running record of
each session on disk, and `resume` rebuilds it: every window at its original
index and name, every pane in its original directory and layout, and each
coding agent reopened on the same conversation it had open.

## Install

```sh
brew install Dev-Bilaspure/tap/tmuxresume      # macOS and Linux
go install github.com/Dev-Bilaspure/tmuxresume/cmd/tmuxresume@latest
```

Or grab a binary, `.deb`, `.rpm` or `.apk` from the
[releases page](https://github.com/Dev-Bilaspure/tmuxresume/releases).

Then, once:

```sh
tmuxresume init
```

`init` asks before adding this line to your tmux config, and starts the
watcher in the server that is already running:

```tmux
run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'
```

The line has no machine-specific paths, so it is safe to keep in a dotfiles
repo shared between machines; where tmuxresume isn't installed it does
nothing. That is the only setup. There is no config file to write.

### With TPM

If you use the [tmux plugin manager](https://github.com/tmux-plugins/tpm), add
the plugin to your tmux config and press `prefix + I`:

```tmux
set -g @plugin 'Dev-Bilaspure/tmuxresume'
```

The plugin downloads the release for your system into its own folder, checks
it against the release's checksums, and starts recording; it needs no
`run-shell` line and no `init`. `prefix + U` updates it along with the plugin.
If tmuxresume is already installed another way, the plugin uses that one. To
run `tmuxresume` in your shell too, add the plugin's folder to your `PATH`:

```sh
export PATH="$HOME/.tmux/plugins/tmuxresume/bin:$PATH"
```

`tmuxresume init` then still offers restore on start and scrollback, without
touching your tmux config.

### Restore on start

`init` also offers to bring your sessions back on their own: after a reboot,
start tmux the way you always do and every saved session is rebuilt in the
background. If you started plain `tmux`, you are moved to the session you saved
most recently and the empty one is closed; if you started `tmux new -s web` and
`web` is saved, that empty `web` becomes the saved one. A session you have
already used is never touched. It is off by default, since it starts your
coding agents without asking; turn it on later with `on_start = true` under
`[restore]`.

### Shell completion

Tab completes commands, flags, saved and running sessions, snapshots and tmux
sockets, with a short description of each. Homebrew and the Linux packages set
it up for bash, zsh and fish. With `go install` or a downloaded binary, add the
line for your shell:

```sh
source <(tmuxresume completion zsh)    # ~/.zshrc, after compinit
source <(tmuxresume completion bash)   # ~/.bashrc
tmuxresume completion fish | source    # ~/.config/fish/config.fish
```

## Usage

```
tmuxresume ls                     list saved sessions
tmuxresume show web               what's in a saved session
tmuxresume resume web             rebuild it and attach (or just attach if it's running)
tmuxresume                        pick a session to resume
tmuxresume resume --all           rebuild every saved session in the background
tmuxresume reopen                 bring back a window or pane you closed
tmuxresume history web            older snapshots, newest first
tmuxresume resume web --snapshot 20261209T084758.562Z
tmuxresume save                   save right now instead of waiting for the watcher
tmuxresume forget scratch         delete a saved session
tmuxresume track dev web          record only these sessions
tmuxresume untrack scratch        stop recording a session
tmuxresume import                 bring in the sessions tmux-resurrect saved
tmuxresume doctor                 check that everything is wired up
```

Inside tmux, `prefix + R` opens the same picker in a popup: arrow keys or
`j`/`k` to move, Enter to resume or switch to a session, Esc to close.
Below the sessions it lists what you closed recently. To clean up, press `x`
on a saved session that isn't running and confirm with `y` to forget it. If `R`
is already bound in your config, tmuxresume leaves it alone; choose another
key with `key` under `[picker]` (`tmuxresume doctor` tells you when this
happens). Popups need tmux 3.2 or newer.

Closed the wrong window, or the pane your Claude conversation was in?
`tmuxresume reopen`, or the popup, lists the windows and panes closed in your
running sessions, newest first, and puts the one you pick back where it was:
a window at its old index with its layout, a pane beside its old neighbour.
Directories come back, agents reopen on their conversations, and commands are
handled as on resume. Only what was closed since the session started is
offered, so a session rebuilt after a reboot starts with a clean list.

`resume` takes a few useful flags:

- `--create` starts an empty session if nothing is saved under that name, so
  `tmuxresume resume dev --create` works as a daily entry point.
- `--as <name>` rebuilds under a different name, `-d` skips attaching and
  `--dry-run` prints the tmux commands without running them.

## What comes back

| In the pane                | Saved                         | On resume                                      |
| -------------------------- | ----------------------------- | ---------------------------------------------- |
| A shell                    | directory                     | a fresh shell in that directory                |
| Claude Code                | session id, name, key flags   | `claude --resume <id>` in the session's directory |
| Codex                      | thread id, name, key flags    | `codex resume <id>` in the thread's directory  |
| OpenCode                   | session id, title, key flags  | `opencode --session <id>` in the session's directory |
| An editor, pager or monitor (`vim`, `less`, `htop`, `tail -f`) | the command line | started again |
| Anything else (`npm run dev`, `ssh`)         | the command line | typed into the pane, not run; press Enter      |

Programs that only show something when they start are started again: `vi`,
`vim`, `nvim`, `view`, `nano`, `hx`, `less`, `more`, `man`, `tail`, `top`,
`htop`, `btop`, `tig` and `lazygit`, unless the command line has an option
that runs commands or writes files, such as `vim -c` or `less -o`. Anything
else is typed but not run, because re-running an arbitrary command after a
reboot is rarely what you want. List the commands that are safe to start
in the config (see below). Commands come back the way you typed them: a tool
that runs through an interpreter, such as `pnpm dev` or a Python CLI, is saved
by its name rather than as `node /…/bin/pnpm dev`, as long as a new pane would
find it. One found only through a virtualenv keeps its full path.

Claude Code sessions are resumed by id rather than by name, since names can
change and two sessions can share one. If the conversation has since been
deleted, the pane opens the `claude --resume` picker instead. Flags carried
over to the resumed session: `--model`, `--permission-mode`, `--effort`,
`--agent`, `--add-dir`, `--settings`, `--mcp-config`,
`--dangerously-skip-permissions` and `--verbose`. A pane that moved to another
conversation with `/clear` or `/resume` comes back on the one it had open last,
and a Claude that hadn't started a conversation comes back as plain `claude`.
This was checked against Claude Code 2.1.341 with `test/claude/run.sh`, which
runs the real CLI in Docker.

Codex keeps its conversations in a background process shared by every running
Codex, so nothing on disk says which pane has which thread. Codex does title
each pane `<thread name> | <dir>` and lists thread names in
`~/.codex/session_index.jsonl`, and tmuxresume matches the two up, preferring
threads in the pane's own directory. When it can't tell, because terminal
titles are turned off or two threads share a name, the pane opens Codex's
`codex resume` picker, which lists that directory's threads, rather than
guessing. A Codex that hadn't started a conversation comes back as plain
`codex`. Flags carried over: `--model`, `--profile`, `--sandbox`,
`--ask-for-approval`, `--add-dir`, `--enable`, `--disable`, `--local-provider`,
`--oss`, `--search`, `--no-alt-screen` and
`--dangerously-bypass-approvals-and-sandbox`. This was checked against Codex
0.175 with `test/codex/run.sh`, which runs the real CLI in Docker.

OpenCode works the same way: it titles each pane `OC | <session title>`, and
tmuxresume looks the title up in OpenCode's database, through `opencode db`,
preferring sessions in the pane's directory. A pane whose session can't be
told apart, or has since been deleted, comes back as plain `opencode`, where
`/sessions` lists them; one that hadn't started a session comes back as plain
`opencode` too. Flags carried over: `--model`, `--agent`, `--auto`, `--pure`
and `--mini`. This was checked against OpenCode 1.19.6 with
`test/opencode/run.sh`.

### Pane output

Off unless you turn it on, in `init` or with `scrollback` under `[restore]`.
Then each shell and command pane comes back showing what it showed before,
the last 2000 lines by default, above a fresh prompt: the failing test, the
stack trace, where the log stopped. Coding agents are left out, since they
show their own conversation when they resume. So is a full-screen program such
as vim or less; what comes back is the shell it was started from.

A pane is read again only after it has printed something, and at most every
five seconds, so a sudden power cut can lose the last few seconds of output.
The output is kept beside the snapshots, one file per pane, readable only by
you, but it holds whatever was printed, passwords and tokens included. Setting
`scrollback = 0` deletes all of it, and `tmuxresume forget` deletes a session's.

Environment variables and the state of running programs are not saved.

## How it works

The watcher runs inside the tmux server (`run-shell -b`) and exits with it.
Every two seconds it lists the panes, looks at the process tree under each one,
and writes a snapshot when something changed. Claude Code writes a small file
per running instance under `~/.claude/sessions/`; that is how tmuxresume knows
which conversation is open in which pane. If that file is missing, it falls
back to reading `--resume` or `--session-id` from the command line. Codex and
OpenCode are matched by their pane titles, as described above.

Shutting a machine down closes programs and windows one by one, and a naive
recorder would faithfully save that teardown. tmuxresume saves anything that
adds to a session (a new window, a new Claude conversation) straight away, but
holds back anything that removes from it until the change has been stable for
15 seconds. A shutdown never gets that far, so the last good snapshot survives.
Older snapshots of each session are kept as well, in case you need to go back
further: the last 20, plus the last one of each hour for a day and of each day
for a week, so a busy afternoon doesn't push out yesterday's layout.

A new session can also take a saved session's name, say when `tmux new -s web`
is muscle memory after a reboot. tmuxresume knows it isn't the session it saved,
so the saved one stays until the new session outgrows it. `ls` shows it as
`saved (name in use)`, and `tmuxresume resume web` offers to swap the new
session for the saved one.

Snapshots are JSON files, readable only by you, in
`$XDG_STATE_HOME/tmuxresume` (by default `~/.local/state/tmuxresume`), one
directory per tmux socket.

## Configuration

Optional. `~/.config/tmuxresume/config.toml` (or `$XDG_CONFIG_HOME/...`):

```toml
# sessions to record; globs work. Default: every session
track = ["dev", "web"]
ignore = []

[watch]
interval = "2s"   # how often to look
grace = "15s"     # how long a removal must last before it's saved
history = 20      # recent snapshots kept, besides hourly and daily ones

[restore]
on_start = false                    # bring sessions back when tmux starts
run = ["npm run dev", "make watch"]  # commands to start instead of just typing
scrollback = 0                      # lines of output each pane brings back; 0 is off

[picker]
key = "R"   # prefix + key opens the session picker; "" for none
```

`track` and `untrack` edit this file for you. The watcher picks up changes
without a restart, except to `interval`, which takes effect the next time tmux
starts.

| Variable            | Effect                                    |
| ------------------- | ----------------------------------------- |
| `TMUXRESUME_HOME`   | where snapshots are stored                |
| `TMUXRESUME_CONFIG` | path to the config file                   |
| `CLAUDE_CONFIG_DIR` | where to find Claude Code's data, as for Claude itself |
| `CODEX_HOME`        | where to find Codex's data, as for Codex itself |

## Platforms

macOS, Linux and FreeBSD, with tmux 3.0 or newer. On Windows, use it inside
WSL; tmux itself doesn't run natively on Windows.

## Compared to tmux-resurrect

[tmux-resurrect](https://github.com/tmux-plugins/tmux-resurrect) and
[tmux-continuum](https://github.com/tmux-plugins/tmux-continuum) save and
restore the whole tmux server and restart programs by name. tmuxresume works
per session, resumes coding agents on the exact conversation they had open,
protects snapshots from shutdown teardown, and ships as a single binary.

Moving over? `tmuxresume import` reads tmux-resurrect's latest save (from
`@resurrect-dir` if you set one) and adds its sessions, without touching any
session tmuxresume has already saved. If you turn on restore on start, turn off
tmux-continuum's `@continuum-restore` so the two don't both rebuild your
sessions.

## Uninstall

Remove the `tmuxresume` line from your tmux config, delete
`~/.local/state/tmuxresume` and `~/.config/tmuxresume`, then uninstall the
binary. With TPM, remove the `@plugin` line instead and press `prefix + alt + u`,
which deletes the plugin and the binary it downloaded.

## License

MIT
