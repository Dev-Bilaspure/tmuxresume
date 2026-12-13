# Security

## Reporting a problem

Please report security problems privately, through
[GitHub's private vulnerability reporting](https://github.com/Dev-Bilaspure/tmuxresume/security/advisories/new),
rather than in a public issue. Include what you found, how to reproduce it,
and what an attacker could do with it.

You'll get a reply once the report has been looked at. If it's confirmed, the
fix ships in a new release, and you're credited in its notes unless you'd
rather not be.

## Supported versions

Fixes go into the latest release. Please check that a problem still happens
there before reporting it.

## What tmuxresume handles

It helps to know what tmuxresume touches:

- It never connects to the network. It runs `tmux`, `ps` and, for OpenCode,
  `opencode db`, and reads and writes files on your machine.
- Snapshots and pane output are saved under `~/.local/state/tmuxresume`,
  readable only by you. Pane output holds whatever was printed, secrets
  included, and is only saved if you turn it on.
- On restore, commands are typed back into shells, quoted for that shell.
  Only a short list of viewers such as `vim` and `less`, and commands you
  listed under `run` in the config, start without you pressing Enter.
- The TPM plugin downloads the release binary from GitHub and checks it
  against the release's checksums before installing it.

Problems in any of these, such as saved files readable by other users, a
command that runs when it should only be typed, or a way around the plugin's
checksum, are exactly what this policy is for.
