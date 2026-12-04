# forgecli in CI

Back to the [README](README.md).

`forgecli release` needs no terminal. Every question it asks at a desk has a flag, and without a terminal it never
waits: a missing answer stops it with the flag to pass, before anything is deployed.

| At a desk | In CI | Without it, in CI |
|---|---|---|
| choose the release (dev, beta, prod, …) | `--release <name>` | stops, listing the releases (unless only one exists) |
| choose the apps | `--apps all` or `--apps jira,confluence` | stops (unless only one app exists) |
| enter release notes | `--notes "…"` or `--notes-file notes.md` | stops if a target has `require_notes`, otherwise releases without |
| confirm the plan | `--yes` | stops |
| push the tags | `--push` / `--no-push`, or `tag.push` | tags stay local |
| pick a stored account | `FORGE_EMAIL` / `FORGE_API_TOKEN` | stops when several aliases exist without `default` |

The two choices a CI release really needs from a person are **where to deploy** (`--release`) and **the release
notes** (`--notes`); the rest is fixed per pipeline.

## GitHub Actions

Started by hand, asking for the release and the notes:

```yaml
name: release
on:
  workflow_dispatch:
    inputs:
      release:
        description: Where to deploy
        type: choice
        options: [dev, beta, prod]
      notes:
        description: Release notes (required for prod)
        type: string

permissions:
  contents: write                 # push the release tags

jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0          # forgecli reads existing tags and compares the branch with its remote
      - uses: actions/setup-node@v4
        with:
          node-version: 24
      - run: npm install -g @forge/cli
      - run: |
          curl -fsSL -o /usr/local/bin/forgecli \
            https://github.com/EugenMayer/forgecli/releases/latest/download/forgecli-linux-amd64
          chmod +x /usr/local/bin/forgecli
      - run: forgecli release --release "$RELEASE" --apps all --notes "$NOTES" --yes --push
        env:
          RELEASE: ${{ inputs.release }}
          NOTES: ${{ inputs.notes }}
          FORGE_EMAIL: ${{ secrets.FORGE_EMAIL }}
          FORGE_API_TOKEN: ${{ secrets.FORGE_API_TOKEN }}
          FORGECLI_MARKETPLACE_EMAIL: ${{ secrets.MARKETPLACE_EMAIL }}         # optional
          FORGECLI_MARKETPLACE_API_TOKEN: ${{ secrets.MARKETPLACE_API_TOKEN }} # optional
```

The inputs are passed through `env:` rather than written into the command, so quotes or `$(…)` in the notes can't
break or extend the shell command.

## What the job needs

- **Accounts:** `FORGE_EMAIL` / `FORGE_API_TOKEN` always. The Marketplace account is optional: it gives the tags the
  Marketplace version and, with `marketplace.release_notes`, the notes on Marketplace; without it the release still
  runs, tags name the Forge major version, and the notes stay in the tags. Use dedicated accounts rather than a
  person's token; which roles they need is in [README.pat-permissions.md](README.pat-permissions.md).
- **History:** `fetch-depth: 0`, for the tag counter and the `require_branch` check.
- **Push rights:** `contents: write`, or `--no-push` and push the tags in a later step.
- **Variables:** env files don't have to be in the checkout. An environment without `env_file` takes its variables
  from the job, `FORGE_ENVIRONMENT` / `FORGE_INSTANCE_URL` included; where an env file exists, its values win over the
  job's. See [environments and variables](README.configuration.md#environments-and-variables).
- **Exit code:** non-zero on any failure. Deployments that reached a tagged environment before the failure are still
  tagged, since they are live.

Try a pipeline first with `--dry-run`: it runs every check and prints every command without deploying.
