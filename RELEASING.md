# Releasing

1. Run the checks that CI doesn't: `test/completion/run.sh`, and
   `test/claude/run.sh`, `test/codex/run.sh` and `test/opencode/run.sh` for the
   agents.
2. Set `VERSION` to the new version, without the `v`, and commit it as
   "Release v0.1.0".
3. Tag that commit and push both:

   ```sh
   git tag v0.1.0
   git push origin main v0.1.0
   ```

The release workflow refuses to run when `VERSION` and the tag differ. It
builds the binaries and packages, publishes the GitHub release, and updates
the cask in `Dev-Bilaspure/homebrew-tap`.

The TPM plugin downloads the release that `VERSION` names, so plugins pick up
the new release on their next update (`prefix + U`). Between releases,
`VERSION` keeps naming the last one.
