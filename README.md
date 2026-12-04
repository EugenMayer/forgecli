# forgecli

Release tooling for **Atlassian Marketplace vendors who ship [Forge](https://developer.atlassian.com/platform/forge/)
apps**. One command takes your apps through development → staging → production, builds each environment with its own
configuration, upgrades your test sites, and tags the commit that became the new production version.

```text
$ forgecli release
? Release to:  prod   development → staging → production  (everything)
? Apps:        all: jira, confluence
? Release notes (required): Bulk edit, fixed date formats in the issue panel
? Release jira, confluence to development → staging → production? [y/N] y

=== [1/3] development: Forge environment development, site https://acme-dev.atlassian.net ===
…
=== [3/3] production: Forge environment production, site https://acme-prod.atlassian.net ===
✔ jira deployed to production as major version 4
… waiting up to 5m0s for the Marketplace version of jira
✔ jira is Marketplace version 4.12.0 (public)
✔ jira: release notes set on Marketplace version 4.12.0
✔ confluence deployed to production as major version 2
… waiting up to 5m0s for the Marketplace version of confluence
✔ confluence is Marketplace version 2.31.0 (public)
✔ confluence: release notes set on Marketplace version 2.31.0
? Push 2 tag(s) to origin? [y/N] y

✔ release prod finished
  tag jira/production/v4.12.0
  tag confluence/production/v2.31.0
```

forgecli does not replace the Forge CLI. It runs `forge build`, `forge deploy` and `forge install --upgrade` for you,
in the right order, with the right environment, and keeps a record of what went where.

## The problems it solves

If you sell a Forge app, you probably know these:

- **Promoting a change is a dozen commands.** For each Forge environment and each app: build, `forge deploy -e …`,
  `forge install --upgrade -s … -e …`. Done by hand, one gets skipped, or run against the wrong environment.
- **Every stage needs its own configuration.** Development, staging and production talk to different backends, log
  at different levels, report to different error trackers, enable different feature flags. Forge itself only knows
  `forge variables`, set per environment and only visible to functions; Custom UI frontends get their values compiled
  into the bundle at build time, and remote backends need their own URL per stage. Deploying a build made with the
  staging configuration to production is an easy mistake, and a costly one. The usual workaround, copying `.env.prod`
  over `.env` before a deploy and hoping everyone puts it back, turns a file switch into the release process.
  forgecli gives every environment its own env file and runs your build and every `forge` command once per
  environment, with that environment's variables only; nobody's local `.env` is touched.
- **Production deployments become Marketplace versions you can't trace.** Every deploy to `production` creates a
  new app version for your customers, and the Forge CLI only ever reports its major version. forgecli finds out the
  version Marketplace created and tags the commit with it in git.
- **Marketplace versions carry no release notes.** Forge creates the Marketplace version itself, after the deploy,
  with the generic text "Minor version update" as summary and notes, and notifies the app's watchers with exactly
  that. There is no way to pass release notes to `forge deploy`, so vendors edit each version afterwards in the
  partner portal, or not at all. The Atlassian Developer Community has been asking for it for years:
  - [Release notes for deployments to prod](https://community.developer.atlassian.com/t/release-notes-for-deployments-to-prod/55292)
  - [How to update Forge app WITH release notes in the marketplace](https://community.developer.atlassian.com/t/how-to-update-forge-app-with-release-notes-in-the-markteplace/62037)
  - [Has the process for deploying a new version changed?](https://community.developer.atlassian.com/t/has-the-process-for-deploying-a-new-version-changed/87690)
  - [Can Forge app version be manually set or managed in Marketplace?](https://community.developer.atlassian.com/t/can-forge-app-version-be-manually-set-or-managed-in-marketplace/94400)

  forgecli asks for release notes (`require_notes` makes them mandatory, e.g. for production) and keeps them in the
  git tag of the release, next to the commit and the Marketplace version. With `marketplace.release_notes: true` it
  also writes them into the new Marketplace version, replacing "Minor version update" on the listing's version
  history. The watchers' notification email is sent by Marketplace before that and still says "Minor version update".
- **Several apps, one repository.** A Jira and a Confluence edition of the same product, sharing code, each with its
  own `manifest.yml` and app id. forgecli releases them together or one at a time.
- **A broken deploy must not reach customers.** A release deploys its environments in order and stops at the first
  failure: if staging breaks, production is never touched.

What forgecli deliberately does **not** do: create or list apps, run `forge tunnel`, or edit your Marketplace listing;
the only thing it changes on Marketplace is the changelog of a new version, and only with `marketplace.release_notes`.
Your personal development environment and tunnel loop stay as they are.

## Quick start

**1. Install forgecli and the Forge CLI.** forgecli needs `forge` on the `PATH`.

```sh
npm install -g @forge/cli

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
sudo curl -fsSL -o /usr/local/bin/forgecli \
  "https://github.com/EugenMayer/forgecli/releases/latest/download/forgecli-${OS}-${ARCH}"
sudo chmod +x /usr/local/bin/forgecli
```

Or `go install github.com/EugenMayer/forgecli@latest` with Go 1.27. Windows binaries are on the release page, with
a `checksums.txt` for all of them.

**2. Store the account that deploys your apps** — the same credentials `forge login` takes:

| What | Details |
|---|---|
| Email | the email address of the Atlassian account |
| API token | a **scoped** token for Forge: on [API tokens](https://id.atlassian.com/manage-profile/security/api-tokens) choose *Create API token with scopes*, app *Forge*, keep the recommended scopes. A classic token without scopes is not what the Forge CLI asks for. Pick an expiry you will renew: forgecli does not warn before it expires |
| Access | the account owns the apps, or is a contributor allowed to deploy them (see the [developer console](https://developer.atlassian.com/console/myapps/)), and is an admin of the sites whose installations a release upgrades |

```sh
forgecli auth login forge     # asks for the email and token, stores them in the OS keyring, checks them with forge whoami
```

**Optional: a Marketplace account,** so production tags name the version your customers see (`v4.12.0`) instead
of only the Forge major version, and, if you opt in with `marketplace.release_notes`, so your release notes replace
"Minor version update" on that version. Atlassian issues a separate token for it:

| What | Details |
|---|---|
| Email | the email address of the Atlassian account |
| API token | a **classic** token: on [API tokens](https://id.atlassian.com/manage-profile/security/api-tokens) choose *Create API token*, without scopes. Atlassian offers no Marketplace scope for scoped tokens yet, so a classic token is the only kind the Marketplace API accepts |
| Access | the account belongs to your Marketplace partner (vendor) account, with access to the apps' versions; for `marketplace.release_notes` it must also be allowed to edit them, as in the partner portal |

```sh
forgecli auth login marketplace
```

**3. Describe your release in `forgecli.yml`** at the repository root. A single app with the three environments
every Forge app has:

```yaml
apps:
  - name: my-app
    path: .                    # the directory holding manifest.yml
    product: Jira
    marketplace_key: com.acme.my-app   # optional: the app key of your Marketplace listing

build:
  command: npm run build       # runs once per environment, with that environment's variables

environments:
  development:
    env_file: .env.development
  staging:
    env_file: .env.staging
  production:
    env_file: .env.production
    tag: true                  # tag the commit with the Forge version it became
    require_notes: true
    require_branch: main

marketplace:
  release_notes: true          # optional: put the release notes on the new Marketplace version

releases:
  - name: staging
    environments: [development, staging]
  - name: prod
    environments: [development, staging, production]
```

Each env file holds the Forge environment, the site to upgrade, and whatever your build and manifest need. The env
file is optional. The environment variables present when forgecli runs, e.g. those your CI sets, are the
alternative: the build and every `forge` command see them, and `FORGE_ENVIRONMENT` / `FORGE_INSTANCE_URL` are read
from them too. If an environment has an env file, its values take precedence over variables of the same name.
`forge_environment` and `site` in `forgecli.yml` beat both:

```sh
# .env.production
FORGE_ENVIRONMENT=production
FORGE_INSTANCE_URL=https://acme-prod.atlassian.net
MY_APP_BACKEND_URL=https://api.example.com
```

```yaml
# or, without an env file: set here, or as FORGE_ENVIRONMENT / FORGE_INSTANCE_URL when forgecli runs
  production:
    forge_environment: production
    site: https://acme-prod.atlassian.net
```

| Precedence | Source |
|---|---|
| 1 | `forge_environment` / `site` in `forgecli.yml` |
| 2 | the environment's `env_file` |
| 3 | environment variables present when forgecli runs |

**4. Try it without changing anything,** then release:

```sh
forgecli release --release prod --dry-run
forgecli release
```

## How it maps to Forge

| Forge concept | In forgecli |
|---|---|
| App (`manifest.yml`, app id) | an entry in `apps`, by the path of its app root |
| Environment (`development`, `staging`, `production`, or custom) | `environments.<name>`: `forge_environment`, or `FORGE_ENVIRONMENT` in its env file or the process environment |
| Installation on a site | `site`, or `FORGE_INSTANCE_URL` in the env file or the process environment; upgraded after each deploy unless `upgrade: false` |
| Product for `forge install --product` | `apps[].product`: Jira, Confluence, Compass, Bitbucket |
| Variables in `manifest.yml` (`${MY_VAR}`) | come from the env file or the process environment, the file winning, like everything the build needs |
| Marketplace listing | `apps[].marketplace_key`: the app key (not the numeric listing id) |
| Build tag (`forge build --tag`) | `forge_build_tag: true`: forgecli builds under a tag and deploys exactly that build |
| Major version bump (new scopes, egress, …) | refused by Forge without approval; `deploy.approve: [MAJOR_VERSION_RULE]` approves it non-interactively |
| Your team's personal environments | not forgecli's business: keep deploying them the way you do |

A word on `MAJOR_VERSION_RULE`: a deploy that needs new permissions creates a new major version, which site admins
have to approve before their installation is upgraded. List the rule if your releases may do that; leave it out to
have such a release fail, so permission changes never ship by accident.

## Versions, tags and the Marketplace

Forge versions your app on its own. Every deploy to `production` creates a version; it is a new **major** version if
the deploy needs new permissions, a **minor** version otherwise. That is the version your customers see in the
Marketplace and in their site's app management, often with a generic "minor update" as its only description.

The Forge CLI reports only the major part: `forge deploy list` and `forge version list` show majors, and `forge deploy`
prints none. The full version is only known to the Marketplace. So forgecli tags in one of two ways:

**With a Marketplace account and the app's `marketplace_key`,** forgecli reads the app's latest version before the
production deploy, then asks the Marketplace API until a new one appears (up to `marketplace.wait`, 5 minutes by
default), and tags with it:

```text
jira/production/v4.12.0
│    │           └ the version Marketplace created for this deployment
│    └ environment
└ app
```

**Without one, or if no new version shows up in time,** the tag names what the Forge CLI reports:

```text
jira/production/v4-20261204-1
│    │          │  │        └ counter, unique per day
│    │          │  └ release date
│    │          └ Forge major version of this deployment
│    └ environment
└ app
```

Either way the tag is annotated with everything needed to trace a customer's report back to code:

```text
Bulk edit, fixed date formats in the issue panel

app:               jira (Jira)
environment:       production (Forge production)
upgraded site:     https://acme-prod.atlassian.net
marketplace:       4.12.0
forge major:       4
forge build tag:   20261204-101502-64102763
commit:            64102763d3fb3bbebcfe56f5c814339ed2245317
```

The Forge build tag also appears next to the deployment in `forge deploy list`, so the link works in both directions.

**Release notes on Marketplace are opt-in.** With `marketplace.release_notes: true`, forgecli writes the release notes
into the new Marketplace version as soon as it has found it: the first line becomes the release summary, the whole
text the release notes. Marketplace has already published the version and notified its watchers by then, so the
notification still says "Minor version update"; the version history on the listing shows your notes. If setting
them fails, forgecli warns and carries on: the app is deployed, and the notes are in the tag. Without the option,
forgecli only reads Marketplace, and the notes from the tag are yours to copy into the partner portal, your changelog
or a GitHub release.

## What happens during a release

Before anything is deployed, forgecli checks and refuses to continue:

- if the working tree has uncommitted changes (`--allow-dirty` allows them, but never when a tag would be created,
  as it would not match what was deployed)
- if an environment has `require_branch` and you are on another branch, or behind or ahead of its remote
- if an environment has `require_notes` and there are none
- if the Forge CLI is missing, or `forge whoami` rejects the account

Then, for each environment of the release, in order:

1. your build command runs with the process environment plus the environment's env file, if it has one, the file
   winning
2. for each app: `forge build --tag …` (with `forge_build_tag`), `forge deploy`, `forge install --upgrade`
3. for environments with `tag: true`: `forge deploy list --json` gives the major version of the deployment, found by
   its build tag, or else as the newest successful deployment since the deploy started
4. for production deployments of apps with a `marketplace_key`, given a Marketplace account: the new Marketplace
   version (its previous one is read before the deploy). A wrong Marketplace token is detected before anything is
   deployed; any Marketplace problem only costs the version in the tag, never the release
5. with `marketplace.release_notes`, and release notes given: the notes are set on that new Marketplace version

The first failing command stops the release. Afterwards, every app that reached a tagged environment gets its tag,
also if a later step failed: those versions are live, so they are recorded. forgecli then asks whether to push the
tags, or follows `--push`, `--no-push` or `tag.push`.

## Commands

| Command | Description |
|---|---|
| `forgecli release` | Pick a release and apps, enter release notes, confirm, release |
| `forgecli release -r prod --apps all --notes "…" -y` | The same without questions, for scripts and CI |
| `forgecli release --dry-run` | Print every command that would change something, change nothing |
| `forgecli auth login forge [--alias ci]` | Store the deploying account (email + scoped Forge token) in the OS keyring |
| `forgecli auth login marketplace` | Store the Marketplace account (email + classic token), optional: Marketplace versions in tags, release notes on Marketplace |
| `forgecli auth logout <forge\|marketplace> [--alias ci \| --all]` | Remove an account, or all of a kind |
| `forgecli auth status` | Show the accounts of both kinds, which ones are used, and whether they work |

Run `forgecli --help` or `forgecli <command> --help` for all flags.

## `forgecli.yml` reference

forgecli looks for `forgecli.yml` in the current directory and its parents; `--project` gives a path. Paths inside are
relative to the file. [`forgecli.yml.example`](forgecli.yml.example) is a complete file to copy. Two apps in one
repository, with every option:

```yaml
apps:                           # each an app root holding manifest.yml
  - name: jira
    path: jira
    product: Jira               # forge install --product
    marketplace_key: com.acme.jira   # app key of the Marketplace listing; optional
  - name: confluence
    path: confluence
    product: Confluence
    marketplace_key: com.acme.confluence

build:
  command: pnpm build           # sh -c in the project directory, once per environment; optional

environments:
  dev:
    env_file: .env.dev          # optional; KEY=VALUE for the build and every forge command, over the process environment
  prod:
    env_file: .env.prod
    forge_environment: production         # default: FORGE_ENVIRONMENT from the env file, else the process environment
    site: https://acme-prod.atlassian.net # default: FORGE_INSTANCE_URL from the env file, else the process
                                          # environment; not needed with upgrade: false
    upgrade: true               # forge install --upgrade after deploying; default true
    forge_build_tag: true       # deploy a tagged forge build, matched exactly afterwards
    tag: true                   # create git tags after deploying
    require_notes: true         # refuse a release without notes
    require_branch: main        # only release from main, level with its remote

releases:                       # what 'forgecli release' offers; environments deploy in this order
  - name: dev
    description: dev only
    environments: [dev]
  - name: prod
    environments: [dev, prod]

deploy:
  approve: [MAJOR_VERSION_RULE] # forge deploy --approve

tag:
  format: "{app}/{env}/v{major}-{date}-{n}"     # default
  forge_build_format: "{date}-{time}-{commit}"  # default
  marketplace_format: "{app}/{env}/v{version}"  # default; used when the Marketplace version is known
  push: ask                     # ask (default), always or never

git:
  remote: origin                # default; checked by require_branch, receives the tags

marketplace:
  wait: 5m                      # default; how long to wait for the Marketplace version of a production deployment
  release_notes: false          # default; true writes the release notes into the new Marketplace version
```

| Placeholder | Value |
|---|---|
| `{app}` | app name |
| `{env}` | environment name in `forgecli.yml` |
| `{forge_env}` | Forge environment, e.g. `production` |
| `{major}` | Forge major version of the deployment (git tags only: unknown before deploying) |
| `{version}` | Marketplace version of the deployment (`tag.marketplace_format` only) |
| `{date}` | release date, `YYYYMMDD` (UTC) |
| `{time}` | release time, `HHMMSS` (UTC) |
| `{n}` | smallest counter without an existing git tag of this release that day |
| `{commit}` | short commit |

`tag.format` must contain `{n}`, `tag.marketplace_format` must contain `{version}`, and both `{app}` when there are
several apps. Keep `{time}` in `forge_build_format`: `{n}`
only counts git tags, so a release retried after a failure would otherwise reuse a build tag.

Tip: turn `forge_build_tag` on for every environment, not only production. Then any problem with tagged builds shows
up in development, before production is touched.

## Credentials

Atlassian issues separate tokens for the two things forgecli does, so there are two kinds of account:

| Kind | For | Token | Variables (override, e.g. in CI) |
|---|---|---|---|
| `forge` | deploying, required | scoped, app *Forge* | `FORGE_EMAIL` / `FORGE_API_TOKEN` |
| `marketplace` | reading Marketplace versions and, with `marketplace.release_notes`, setting their notes; optional | classic, no scopes | `FORGECLI_MARKETPLACE_EMAIL` / `FORGECLI_MARKETPLACE_API_TOKEN` |

The Forge account is handed to every `forge` command as `FORGE_EMAIL` / `FORGE_API_TOKEN`, the Forge CLI's own
variables, so no `forge login` is needed. Each kind is looked up in this order:

1. its variables, if both are set
2. the OS keyring (`forgecli auth login <kind>`): `--alias`, else the only alias, else `default`, else forgecli asks
3. `<kind>.<alias>` in `~/.forgecli/config.yml`, which may point to a password manager

API tokens are personal. For CI and shared release machines, consider dedicated Atlassian accounts, so releases don't
depend on one person's token. See [README.configuration.md](README.configuration.md) for storage details and
machines without a keyring, and [README.pat-permissions.md](README.pat-permissions.md) for every call forgecli makes
with each token and the role or permission it needs.

## Releasing from CI

```yaml
- run: npm install -g @forge/cli
- run: forgecli release --release prod --apps all --notes "${{ inputs.notes }}" --yes --push
  env:
    FORGE_EMAIL: ${{ secrets.FORGE_EMAIL }}
    FORGE_API_TOKEN: ${{ secrets.FORGE_API_TOKEN }}
    FORGECLI_MARKETPLACE_EMAIL: ${{ secrets.MARKETPLACE_EMAIL }}         # optional
    FORGECLI_MARKETPLACE_API_TOKEN: ${{ secrets.MARKETPLACE_API_TOKEN }} # optional
```

Env files don't have to be in the checkout: an environment without `env_file` takes its variables from the job, and
`FORGE_ENVIRONMENT` / `FORGE_INSTANCE_URL` from there too. Where an env file exists, its values win over the job's.

The Marketplace account is what both the version in the tags and `marketplace.release_notes` need; without it the
release still runs, tags name the Forge major version, and the notes stay in the tags.

Check out with full history (`fetch-depth: 0`): forgecli reads existing tags for the counter and compares the branch
with its remote.

## Building forgecli

Go 1.27 is pinned in `mise.toml`: `mise install` provides it.

```sh
make build    # ./dist/forgecli for the current platform
make install  # build and copy to /usr/local/bin/forgecli (uses sudo)
make dist     # all release platforms + checksums.txt into ./dist
make test     # run the tests
```

`.github/workflows/build.yml` checks formatting, vet, tests and a cross-platform build on pushes and pull requests;
`.github/workflows/release.yml` publishes the binaries when a `v*` tag is pushed.

forgecli complements the Forge CLI the way [ghcli](https://github.com/EugenMayer/ghcli) complements `gh`, and uses
ghcli's keychain package for credentials.
