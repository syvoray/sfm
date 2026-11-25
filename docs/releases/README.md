# Release notes

Before tagging a release, create `docs/releases/<version>.md` and merge it into `main`. Use the
version without its leading `v`, for example `1.2.3.md` or `1.2.3-rc.1.md`. Include exactly one
`Reindex required: yes` or `Reindex required: no` line. The release workflow checks that line
before building the server image, and `infra/scripts/upgrade.sh` reads it during an upgrade.

```markdown
# SFM X.Y.Z

Reindex required: no

## Changes

- One line per user-visible change.

## Upgrade notes

- Anything an operator must do besides running upgrade.sh, or "None".
```

Set `Reindex required: yes` when the release changes the embedding query or document format, the
collection schema, or the sparse vector tokenizer. In the upgrade notes, say whether the reindex
copies existing dense vectors (schema or tokenizer changes only) or regenerates them.

The server and apps share release tags. Use `vX.Y.Z` or `vX.Y.Z-rc.N`, without leading zeros. The
maximum major, minor and patch numbers are 209, 99 and 999 respectively. Release candidates use
`N` from 1 to 98. See [App distribution](../apps/distribution.md) for the package build numbers.

For example, tag and push a final release after its notes land in `main`.

```bash
git tag -a vX.Y.Z -m "SFM X.Y.Z"
git push origin vX.Y.Z
```

The `release` workflow publishes `ghcr.io/<owner>/sfm-server:X.Y.Z` for `linux/amd64` and
`linux/arm64`. It creates or updates the GitHub release with the notes, the pull command and the
image digest. App packages attach to that release when their builds finish. After the first
publication, open **Packages → sfm-server → Package settings** and confirm that the package is
public.
The registry receives only the exact version tag. `infra/scripts/prod-check.sh` requires an exact
version and rejects `latest`.
