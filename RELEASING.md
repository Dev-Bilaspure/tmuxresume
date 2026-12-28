# Releasing

Releases are made from the Actions tab: **Release → Run workflow**, on `main`.

1. Choose the kind of release. **patch** is for fixes alone; **minor** is for
   anything new people can see or use; **major** is for a change that breaks
   existing setups. Below 1.0, nearly every release is a patch or a minor.
   Tick **dry run** to check and build everything without publishing.
2. The workflow works out the next version from `VERSION`, checks that CI
   passed on the commit, runs the checks CI doesn't (shell completion, and the
   real Claude Code, Codex and OpenCode CLIs, all in Docker), and lists the
   changes since the last release on the run's summary page.
3. It then waits in the `release` environment. Read the summary; approve to
   publish, or reject and run it again with another choice.
4. Once approved, it commits the new `VERSION` to `main`, tags that commit,
   publishes the GitHub release, updates the cask in
   `Dev-Bilaspure/homebrew-tap`, and checks the published download, the cask
   and a TPM install.

The TPM plugin downloads the release that `VERSION` names, so plugins pick up
a release on their next update (`prefix + U`). Running watchers switch to a
new binary by themselves.

## By hand

Pushing a tag still publishes, through the Publish workflow, which refuses a
tag that `VERSION` doesn't match:

```sh
scripts/next-version.sh "$(cat VERSION)" minor   # say it prints 0.3.0
echo 0.3.0 > VERSION
git commit -am "Release v0.3.0"
git tag v0.3.0
git push origin main v0.3.0
```

Run `test/completion/run.sh` and
`test/{claude,codex,opencode,shared,nested}/run.sh` first, since only the
Release workflow runs them for you.
