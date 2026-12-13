# The demo

`demo.gif` and `reopen.gif` are cut from one screen recording of the real
thing: Claude Code, Neovim and an npm dev server in tmux on macOS.

## Recording

`demo/setup.sh` builds a workspace in `~/tmuxresume-demo` with its own tmux
socket, tmuxresume state and shell history, so your own sessions are never
touched. Then, in a terminal that isn't inside tmux:

```sh
~/tmuxresume-demo/shell
~/tmuxresume-demo/reset
tmux new -s shop -n code
```

Start recording the window, keep the pointer outside it, and:

1. Ask Claude why checkout fails on an empty cart, keeping it short, then ask
   it to fix it. Wait ten seconds after it finishes.
2. `prefix` then `:kill-server`, then `tmux ls`.
3. `tmuxresume resume shop`. Once it's back, press Enter in the server pane.
4. Close the Claude pane with `prefix x`, open the picker with `prefix R` and
   bring it back.

`~/tmuxresume-demo/reset` sets everything up for another take.

## Editing

Write down where each moment starts and ends in `edit/main.cuts` and
`edit/reopen.cuts`, then run `demo/edit/make.sh <recording>`. Each cut has a
speed, a caption from `edit/captions.txt`, the pointer to paint out (`-` for
none) and an optional fade or hold. The pointer boxes in `edit/render.sh` fit
the current recording only.
