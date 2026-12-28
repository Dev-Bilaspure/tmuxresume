<div align="center">

<img src=".github/logo.svg" alt="tmuxresume logo: a tmux window with a restore arrow" width="120">

# tmuxresume

**Save and restore tmux sessions across reboots, including the Claude Code,
Codex and OpenCode conversations running in them.**

[![CI](https://github.com/Dev-Bilaspure/tmuxresume/actions/workflows/ci.yml/badge.svg)](https://github.com/Dev-Bilaspure/tmuxresume/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Dev-Bilaspure/tmuxresume)](https://github.com/Dev-Bilaspure/tmuxresume/releases)
[![License: MIT](https://img.shields.io/github/license/Dev-Bilaspure/tmuxresume)](LICENSE)

[Install](#install) · [After a reboot](#after-a-reboot) · [Commands](#commands) ·
[Compared to tmux-resurrect](#compared-to-tmux-resurrect-and-tmux-continuum) · [FAQ](#faq)

</div>

![tmuxresume demo: a tmux session with Claude Code, Neovim and a dev server is killed, then brought back by one command with the Claude conversation intact and the dev server ready to start](demo/demo.gif)

You reboot, open tmux, and it has forgotten everything: the windows you
arranged, the directories each pane was in, the dev server you were watching,
the Claude conversation you were halfway through. tmuxresume keeps a running
record of every session and brings it back as it was, without you having to
remember to save.

```console
$ tmuxresume ls
NAME  WINDOWS  PANES  AGENTS  SAVED   STATUS
dev   4        5      2       3h ago  saved
web   3        4      2       3h ago  saved

$ tmuxresume resume web
```

## What you get

The demo shows the core of it. Here's everything it does:

- **Nothing to remember.** A small watcher inside tmux saves each session within
  seconds of any change. No save key, no timer.
- **Survives the shutdown itself.** Shutting down closes windows one by one, and
  tmuxresume doesn't mistake that for your layout, so the last real state is the
  one that comes back.
- **Your AI conversations come back.** Claude Code, Codex and OpenCode panes
  reopen on the exact conversation they had open, with flags like `--model` kept.
- **One session or all of them.** Resume a session by name, pick from a popup
  inside tmux, or have everything rebuilt as soon as tmux starts.
- **Undo a close.** Closed the wrong window or pane? Bring it back where it was.
- **The output, if you want it.** Optionally, panes come back showing what they
  showed: the failing test, the stack trace, where the log stopped.
- **Careful with commands.** Viewers such as vim, less and `tail -f` start
  again. Anything else, like `npm run dev` or `ssh`, is typed at the prompt but
  never run behind your back.
- **Everything stays on your machine.** tmuxresume never connects to the
  network: no telemetry, no update checks, no account. Sessions are plain files
  in `~/.local/state/tmuxresume`, readable only by you.
- **Moving from tmux-resurrect** takes one command, `tmuxresume import`.

It's a single binary for macOS, Linux and FreeBSD, with tmux 3.0 or newer.

## Install

With Homebrew (macOS and Linux):

```sh
brew install Dev-Bilaspure/tap/tmuxresume
tmuxresume init
```

With the [tmux plugin manager](https://github.com/tmux-plugins/tpm), add this to
your tmux config and press `prefix + I`:

```tmux
set -g @plugin 'Dev-Bilaspure/tmuxresume'
```

Or grab a binary, `.deb`, `.rpm` or `.apk` from the
[releases page](https://github.com/Dev-Bilaspure/tmuxresume/releases), or build
it with `go install github.com/Dev-Bilaspure/tmuxresume/cmd/tmuxresume@latest`,
then run `tmuxresume init`.

`init` asks before adding one line to your tmux config, which starts the watcher
whenever tmux starts:

```tmux
run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'
```

It has no machine-specific paths, so it's safe in a dotfiles repo shared between
machines; where tmuxresume isn't installed it does nothing. `init` also offers
the two optional features, restore on start and pane output, and starts
recording the tmux server that's already running. There's no config file to
write.

<details>
<summary>More about the TPM plugin</summary>

The plugin downloads the release for your system into its own folder, checks it
against the release's checksums, and starts recording. It needs no `run-shell`
line and no `init`, and `prefix + U` updates it along with the plugin. If
tmuxresume is already installed another way, the plugin uses that one. To run
`tmuxresume` in your shell as well, add the plugin's folder to your `PATH`:

```sh
export PATH="$HOME/.tmux/plugins/tmuxresume/bin:$PATH"
```

`tmuxresume init` then still offers restore on start and pane output, without
touching your tmux config. What the plugin did is kept in
`~/.tmux/plugins/tmuxresume/plugin.log`.

</details>

## After a reboot

Start tmux and either:

- run `tmuxresume`, or press `prefix + R` inside tmux, and pick a session from
  the list; or
- run `tmuxresume resume web` to bring back one session by name; or
- turn on **restore on start** (`init` asks, or set `on_start = true` under
  `[restore]`), and every saved session is rebuilt in the background as soon as
  tmux starts.

With restore on start, if you started plain `tmux` and haven't used it yet,
you're moved to the most recently saved of the sessions it rebuilt, and the
empty one is closed. If you started
`tmux new -s web` and `web` is saved, that empty `web` becomes the saved one. A
session you've already started using is never touched.

> [!NOTE]
> Restore on start is off by default: when it's on, starting tmux also starts
> every Claude Code, Codex and OpenCode session you had open, before you've
> asked for anything.

## What comes back

| In the pane | Saved | On resume |
| --- | --- | --- |
| A shell | its directory | a fresh shell in that directory |
| Claude Code | session id, name, key flags | `claude --resume <id>` in the session's directory |
| Codex | thread id, name, key flags | `codex resume <id>` in the thread's directory |
| OpenCode | session id, title, key flags | `opencode --session <id>` in the session's directory |
| A viewer: `vim`, `less`, `htop`, `tail -f`, … | the command line | started again |
| Anything else: `npm run dev`, `ssh`, … | the command line | typed at the prompt, not run; press Enter |

Every window comes back at its original index and name, every pane in its
original directory and layout. Grouped sessions (`tmux new-session -t`) come
back as a group: their shared windows are rebuilt once, and each session shows
the window it had open. A window linked into more than one session
(`tmux link-window`) is rebuilt once and linked back into each of them.

Viewers that are started again are `vi`, `vim`, `nvim`, `view`, `nano`, `hx`,
`less`, `more`, `man`, `tail`, `top`, `htop`, `btop`, `tig` and `lazygit`, unless
the command line has an option that runs commands or writes files, such as
`vim -c` or `less -o`. Anything else is typed but not run, because re-running
an arbitrary command after a reboot is rarely what you want. You can list the
commands that are safe to start in the config.

Commands come back the way you typed them. A tool that runs through an
interpreter, such as `pnpm dev` or a Python CLI, is saved by its name rather
than as `node /…/bin/pnpm dev`, as long as a new pane would find it. One found
only through a virtualenv keeps its full path.

Environment variables and the inner state of running programs aren't saved.

## Commands

| Command | What it does |
| --- | --- |
| `tmuxresume` | pick a session to resume, or something closed to reopen |
| `tmuxresume ls` | list saved sessions |
| `tmuxresume show web` | what's in a saved session |
| `tmuxresume resume web` | rebuild it and attach, or just attach if it's running |
| `tmuxresume resume --all` | rebuild every saved session in the background |
| `tmuxresume reopen` | bring back a window or pane you closed |
| `tmuxresume history web` | older snapshots, with the time each was saved |
| `tmuxresume resume web --snapshot <id> --as web-old` | rebuild an older snapshot under another name |
| `tmuxresume save` | save right now instead of waiting for the watcher |
| `tmuxresume forget scratch` | delete a saved session and its history |
| `tmuxresume track dev web` | record only these sessions |
| `tmuxresume untrack scratch` | stop recording a session |
| `tmuxresume import` | bring in the sessions tmux-resurrect saved |
| `tmuxresume doctor` | check that everything is wired up |

`resume` also takes `--create`, which starts an empty session when nothing is
saved under that name (so `tmuxresume resume dev --create` works as a daily
entry point), `-d` to skip attaching, and `--dry-run` to print the tmux commands
instead of running them.

### The picker

Inside tmux, `prefix + R` opens a popup listing your saved sessions. Use the
arrow keys or `j`/`k`, and Enter to switch to a running session or rebuild a
saved one. Below them, under "Closed recently", are the windows and panes you
closed. To tidy up, press `x` on a saved session and confirm with `y` to forget
it. That works on a session that isn't running, one you've untracked, or the
saved copy of a session whose name a new session took.

If `R` is already bound in your config, tmuxresume leaves it alone; choose
another key with `key` under `[picker]`, and `tmuxresume doctor` tells you when
this happens. Popups need tmux 3.2 or newer; running `tmuxresume` in a terminal
shows the same list on any version.

### Reopening what you closed

`tmuxresume reopen`, or the picker, lists the windows and panes closed in your
running sessions, newest first. The one you pick goes back where it was: a
window at its old index with its layout, a pane beside its old neighbour. Its
directory comes back, an agent reopens on its conversation, and a command is
handled as it is on resume. Only what was closed since the session started is
listed, so a session rebuilt after a reboot starts with a clean list.

![Reopening a closed Claude Code pane from the tmuxresume picker, with its conversation intact](demo/reopen.gif)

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

## Claude Code, Codex and OpenCode

Each coding agent is resumed on the conversation it had open, by id rather than
by name, since names change and two conversations can share one. A pane whose
agent hadn't started a conversation yet comes back as a fresh one. If a
conversation has since been deleted, or tmuxresume can't tell which one a pane
had, the pane opens the agent's own list of conversations, or for OpenCode a
fresh session, instead of guessing.

<details>
<summary>Claude Code</summary>

Claude Code keeps a small file per running instance under `~/.claude/sessions/`,
which says which conversation is open; tmuxresume reads it, and falls back to
`--resume` or `--session-id` on the command line. A pane that moved to another
conversation with `/clear` or `/resume` comes back on the one it had open last.
Flags carried over: `--model`, `--permission-mode`, `--effort`, `--agent`,
`--add-dir`, `--settings`, `--mcp-config`, `--dangerously-skip-permissions` and
`--verbose`. Checked against Claude Code 2.1.341 with `test/claude/run.sh`, which
runs the real CLI in Docker.

</details>

<details>
<summary>Codex</summary>

Codex keeps its conversations in a background process shared by every running
Codex, so nothing on disk says which pane has which thread. It does title each
pane `<thread name> | <dir>` and list thread names in
`~/.codex/session_index.jsonl`, and tmuxresume matches the two up. When several
threads fit, it prefers an exact name, then threads in the pane's own
directory, then the most recent. When none fits, because terminal titles are
turned off, or the thread is gone, the pane opens `codex resume`, which lists
that directory's threads. Flags carried over:
`--model`, `--profile`, `--sandbox`, `--ask-for-approval`, `--add-dir`,
`--enable`, `--disable`, `--local-provider`, `--oss`, `--search`,
`--no-alt-screen` and `--dangerously-bypass-approvals-and-sandbox`. Checked
against Codex 0.175 with `test/codex/run.sh`.

</details>

<details>
<summary>OpenCode</summary>

OpenCode titles each pane `OC | <session title>`, and tmuxresume looks the title
up in OpenCode's database, through `opencode db`, preferring an exact title and
then sessions in the pane's directory. A pane whose session can't be told apart,
or has since been deleted, comes back as plain `opencode`, where `/sessions`
lists them. Flags carried over: `--model`, `--agent`, `--auto`, `--pure` and
`--mini`. Checked against OpenCode 1.19.6 with `test/opencode/run.sh`.

</details>

## Pane output

Off unless you turn it on, in `init` or with `scrollback` under `[restore]`.
Then each shell and command pane comes back showing what it showed before, the
last 2000 lines unless you choose another number, above a fresh prompt. Coding
agents are left out, since they show their own conversation when they resume.
So is a full-screen program such as vim or less; what comes back is the shell
it was started from.

A pane is read again only after it has printed something, at most every five
seconds, so a sudden power cut can lose the last few seconds of output. The
output is kept beside the snapshots, one file per pane, readable only by you.
Setting `scrollback = 0` deletes all of it, and `tmuxresume forget` deletes a
session's.

> [!WARNING]
> Saved output holds whatever was printed in the pane, passwords and tokens
> included. Leave it off if that matters on your machine.

## Configuration

Settings live in `~/.config/tmuxresume/config.toml` (or under
`$XDG_CONFIG_HOME`). `tmuxresume init` creates it with every setting listed,
commented out with its default, so you can open the file and remove the `#` in
front of whatever you want to change. All of them:

```toml
# sessions to record; globs work. Default: every session
track = ["dev", "web"]
ignore = []

[watch]
interval = "2s"   # how often to look
grace = "15s"     # how long a removal must last before it's saved
history = 20      # recent snapshots kept, besides hourly and daily ones

[restore]
on_start = false                     # bring sessions back when tmux starts
run = ["npm run dev", "make watch"]  # commands to start instead of just typing
scrollback = 0                       # lines of output each pane brings back; 0 is off

[picker]
key = "R"   # prefix + key opens the picker; "" for none
```

`track` and `untrack` edit this file for you. The watcher picks up changes
without a restart, except to `interval`, which takes effect the next time tmux
starts.

| Variable | Effect |
| --- | --- |
| `TMUXRESUME_HOME` | where snapshots are stored |
| `TMUXRESUME_CONFIG` | path to the config file |
| `CLAUDE_CONFIG_DIR` | where to find Claude Code's data, as for Claude itself |
| `CODEX_HOME` | where to find Codex's data, as for Codex itself |

## How it works

The watcher runs inside the tmux server and exits with it. Every two seconds it
lists the panes, looks at the processes under each one, and writes a snapshot
when something changed.

Shutting a machine down closes programs and windows one by one, and a naive
recorder would faithfully save that teardown. tmuxresume saves anything that
adds to a session, such as a new window or a new conversation, straight away,
but holds back anything that removes from it until the change has lasted 15
seconds. A shutdown never gets that far, so the last good snapshot survives.

Older snapshots are kept too: the last 20, plus the last one of each hour for a
day and of each day for a week, so a busy afternoon doesn't push out
yesterday's layout. `tmuxresume history` lists them with the time each was
saved.

A new session can also take a saved session's name, say when `tmux new -s web`
is muscle memory after a reboot. tmuxresume knows it isn't the session it saved,
so the saved one stays while the new session is smaller than it. `ls` shows
it as `saved (name in use)`, and `tmuxresume resume web` offers to swap the new
session for the saved one.

Snapshots are JSON files, readable only by you, in `$XDG_STATE_HOME/tmuxresume`
(by default `~/.local/state/tmuxresume`), one directory per tmux socket. Each
is named after its socket, as `tmux -L` names it. A socket made elsewhere with
`tmux -S` also gets a short hash of its path, so two sockets with the same name
stay apart.

## How it's tested

Every push runs the whole test suite with Go's race detector on Ubuntu 22.04
(tmux 3.2), the latest Ubuntu and the latest macOS, and in Docker against tmux
3.0, 3.1, 3.3 and 3.4 with `test/tmux/run.sh`. About 60 of the tests start a
real tmux server, build sessions in it, tear everything down and restore it.

Before each release, the real Claude Code, Codex and OpenCode CLIs run in Docker
against a fake model, to check every pane comes back on its conversation;
grouped sessions and linked windows are restored in every shape with the real
watcher against tmux 3.0 to 3.4, and so are panes running another tmux, locally
and over SSH, with a watcher on each server; shell completion is checked on
Debian, Ubuntu, Fedora, Alpine and Homebrew; and the maintainer runs through the
whole flow by hand on macOS and Linux, first upgrading an existing install and
then from a fresh one, from `tmuxresume init` through every feature. After a
release, the published binary, the Homebrew cask and a fresh TPM install are
checked too. FreeBSD builds are released but not tested in CI.
[How it's tested](https://tmuxresume.vercel.app/docs/testing) has the details
and how to run each check yourself.

## Compared to tmux-resurrect and tmux-continuum

[tmux-resurrect](https://github.com/tmux-plugins/tmux-resurrect) saves and
restores your tmux environment, and
[tmux-continuum](https://github.com/tmux-plugins/tmux-continuum) saves it on a
timer and restores it when tmux starts. They're well established, and
tmuxresume borrows ideas from both. The differences:

| | tmux-resurrect + continuum | tmuxresume |
| --- | --- | --- |
| When it saves | on a key, or every 15 minutes with continuum | within seconds of any change |
| Shutdown teardown | can be saved over the last good state | held back, so the last good state survives |
| What you restore | the whole server | one session, any session, or all of them |
| Coding agents | started fresh, if added to its list of programs | reopened on the conversation they had open |
| Commands like `npm run dev` | restarted if their name is on a list | typed at the prompt; restarted only if you list them |
| Closed a window by mistake | not covered | `tmuxresume reopen` |
| Older saves | kept for 30 days | recent, hourly and daily snapshots with their times |
| Install | TPM plugin, shell scripts | a single binary, Homebrew, packages or TPM |

Moving over? `tmuxresume import` reads tmux-resurrect's latest save (from
`@resurrect-dir` if you set one) and adds its sessions, without touching any
session tmuxresume has already saved. If you turn on restore on start, turn off
continuum's `@continuum-restore`, so the two don't both rebuild your sessions.

## FAQ

<details>
<summary><b>Will it run my commands after a reboot?</b></summary>

Only viewers such as vim, less and `tail -f`, and only without options that
run commands. Everything else is typed at the prompt and waits for you to press
Enter, unless you list it under `run` in the config.

</details>

<details>
<summary><b>Where is my data, and who can read it?</b></summary>

On your machine, in `~/.local/state/tmuxresume`, readable only by you.
tmuxresume itself makes no network connections at all: it runs `tmux`, looks
at which programs are running, runs `opencode db` for OpenCode panes, and reads
and writes files on disk. Pane output is saved only if you turn it on.

Two things around it do use the network. Installing or updating downloads the
binary from GitHub, whether through the TPM plugin, Homebrew or a release
package. And the coding agents it resumes, such as Claude Code, connect to their
own services as they always do; tmuxresume only starts them again.

</details>

<details>
<summary><b>Will it slow tmux down?</b></summary>

The watcher looks at tmux every two seconds and only writes when something
changed. Pane output, when it's on, is read only from panes that printed
something.

</details>

<details>
<summary><b>Can I keep tmux-resurrect installed?</b></summary>

Yes. They don't share files. If you use continuum's restore on start and turn
on tmuxresume's too, turn one of them off.

</details>

<details>
<summary><b>Does it work on servers, over SSH and with tmux inside tmux?</b></summary>

Yes. It runs wherever tmux runs, including a remote machine you SSH into, and
needs nothing but tmux.

Each tmux server has its own watcher and keeps its own sessions, so a server
started with `tmux -L work` or `tmux -S` never mixes its sessions with
another's, even when both have a session with the same name.

A pane running another tmux, such as `ssh host` with tmux on the other end,
`tmux -L work attach` or `tmux -D`, is saved as that command and typed back at
the prompt on resume. What runs inside that tmux, like a Claude Code
conversation, is left to it: press Enter, and tmuxresume there brings back that
server's sessions, by itself with restore on start or with `tmuxresume resume`.
A command that reached its server through `TMUX=` comes back with
`-L default` or `-S`, so it still reaches that server from inside tmux. That
takes seeing the program's environment, which Linux shows but macOS often
hides; there, the command comes back as it was.

Keys go to the outer tmux first. With the default key bindings, press the
prefix twice to send it to the inner one, as in prefix, prefix, R for its
picker.

</details>

<details>
<summary><b>Which tmux versions?</b></summary>

3.0 or newer, and 3.2 or newer for the popup picker. CI tests every change on
Ubuntu 22.04, whose tmux is 3.2, and on the latest Ubuntu and macOS.

</details>

<details>
<summary><b>Windows?</b></summary>

Use it inside WSL. tmux itself doesn't run natively on Windows.

</details>

## Uninstall

Remove the `tmuxresume` line from your tmux config, delete
`~/.local/state/tmuxresume` and `~/.config/tmuxresume`, then uninstall the
binary. With TPM, remove the `@plugin` line instead and press `prefix + alt + u`,
which deletes the plugin and the binary it downloaded.

## Contributing

Bug reports, fixes and ideas are welcome. If something didn't come back the way
you expected, [open an issue](https://github.com/Dev-Bilaspure/tmuxresume/issues/new/choose)
with the output of `tmuxresume doctor`. [CONTRIBUTING.md](CONTRIBUTING.md)
covers building, testing and pull requests, and [SECURITY.md](SECURITY.md) how
to report a security problem privately. Releases follow
[RELEASING.md](RELEASING.md).

## License

[MIT](LICENSE)
