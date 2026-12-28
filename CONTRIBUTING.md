# Contributing

Thanks for taking the time. Bug reports, fixes and ideas are all welcome.

## Reporting a bug

[Open an issue](https://github.com/Dev-Bilaspure/tmuxresume/issues/new/choose)
with the bug form. The things that help most:

- the output of `tmuxresume doctor`
- `tmuxresume --version`, `tmux -V` and your OS
- what you expected to come back, and what did
- the watcher's log, by default `~/.local/state/tmuxresume/default/watch.log`
  (the folder is named after the tmux socket)

Saved snapshots and pane output can contain paths, commands and anything a
pane printed. Look through what you paste and leave out anything private.

Found a security problem? Please don't open an issue; see
[SECURITY.md](SECURITY.md).

## Suggesting a feature

Open an issue describing the problem it solves before writing code. tmuxresume
tries to stay small, so a feature has to be useful to most tmux users to earn
its place, and talking it through first saves you work on something that might
not fit.

## Working on the code

You need Go (the version in `go.mod`) and tmux 3.0 or newer.

```sh
go build ./cmd/tmuxresume
go test ./...
```

The tests start their own tmux servers on private sockets, so they don't touch
your sessions. CI also runs the race detector and
[golangci-lint](https://golangci-lint.run/) with the settings in
`.golangci.yml`, which formats with gofumpt and goimports:

```sh
go test -race ./...
golangci-lint run
golangci-lint fmt
```

Changes to how tmuxresume finds or resumes coding agents have an extra check.
`test/claude/run.sh`, `test/codex/run.sh` and `test/opencode/run.sh` run the
real Claude Code, Codex and OpenCode CLIs in Docker against a fake model, so
they need no account or API key. Support for an agent only goes in once it has
been checked against the real CLI like this. `test/completion/run.sh` checks
shell completion the same way. `test/shared/run.sh` restores grouped sessions
and linked windows in every shape with the real binary and watcher, and
`test/nested/run.sh` restores panes running another tmux, locally or over SSH,
both against tmux 3.0 to 3.4.

## Pull requests

- Keep each pull request to one change, with a test that would fail without
  it.
- Write code that reads well on its own; comments are for what the code can't
  say.
- Use short commit messages that say what changed, such as "Keep panes in
  order when restoring a window with three or more".
- Make sure `go test ./...` and `golangci-lint run` pass.

By contributing you agree that your work is released under the
[MIT License](LICENSE).
