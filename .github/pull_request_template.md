## What this changes
<!-- A short description of the change and why it's needed. -->

Fixes #<!-- issue number, if there is one -->

## How changes get into a release
Every version is collected on its own branch, `vX.Y.Z-pre-release`, before it goes to `master`:

1. **Branch:** start from the active open pre-release branch on GitHub. Without write access, fork the repository first and use `upstream` instead of `origin`.
   ```sh
   git fetch origin
   git checkout -b my-change origin/vX.Y.Z-pre-release
   ```
2. **Pull request:** open this PR with **base `vX.Y.Z-pre-release`, not `master`**. Keep it to one logical change. If there is no open pre-release branch yet, target `master`, and a maintainer will retarget it.
3. **Checks:** Quality Gate (`ci.yml`), Build and Release Binaries (`release.yml` dry-run across all 7 OS/arch targets), and Build and Deploy Documentation (`deploy_docs.yml` Hugo `--panicOnWarning` dry-run) run on this PR. All of them must be green.
4. **Merge:** a maintainer squash-merges this PR into the pre-release branch alongside the other changes for that version.
5. **Release:** when the version is ready, one PR goes from `vX.Y.Z-pre-release` into `master`. Publishing the GitHub Release (`vX.Y.Z` tag) automatically builds and publishes all cross-platform binaries, `SHA256SUMS`, SLSA provenance, GHCR container images, and GitHub Pages documentation.

The full process is in [CONTRIBUTING.md](./CONTRIBUTING.md) and [RELEASING.md](./RELEASING.md).

## Checklist
- [ ] Branched from the latest `origin/vX.Y.Z-pre-release` (fetched first), and PR base is `vX.Y.Z-pre-release` (unless none is open yet).
- [ ] `make quality-gate` (or `make test-go` + Docker conformance) passes locally, preserving the zero-syscall `Cache` (`Snapshot`) invariant and `0` external `go.mod` dependencies.
- [ ] Tests are added for new behavior without modifying, weakening, or skipping existing quality-gate tests.
- [ ] Documentation (`README.md` and `docs/`) is updated if flags, endpoints, or behavior changed (`make docs` passes cleanly).
- [ ] `VERSION` is untouched (maintainers bump it once at the start of each `vX.Y.Z-pre-release` branch).
