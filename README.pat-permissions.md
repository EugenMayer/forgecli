# forgecli: tokens and permissions

Back to the [README](README.md). How to create and store the accounts: [README.configuration.md](README.configuration.md#credentials).

forgecli uses two Atlassian API tokens, each belonging to an Atlassian account, and your own git access. This page
lists every call forgecli makes with them and what each call needs. Where Atlassian documents nothing more precise,
that is said in the table: the rule of thumb is to grant the least role that works and check with
`forgecli release --dry-run` and `forgecli auth status`.

## Overview

| Credential | Token | Needed for | Required |
|---|---|---|---|
| `forge` account | API token **with scopes**, app *Forge* | every `forge` command | yes |
| `marketplace` account | **classic** API token, no scopes | Marketplace version in tags; release notes on Marketplace | no |
| git remote access | whatever your remote uses (SSH key, GitHub token, …) | pushing the release tags | only to push tags |

## `forge` account

Handed to every `forge` command as `FORGE_EMAIL` / `FORGE_API_TOKEN`
([Forge getting started](https://developer.atlassian.com/platform/forge/getting-started/)).

**Token:** on [API tokens](https://id.atlassian.com/manage-profile/security/api-tokens) choose *Create API token with
scopes*, select the app *Forge* and keep the recommended scopes. Atlassian does not document which of these scopes
each Forge CLI command uses, so removing any of them is untested.

**Roles:** what the account may do with an app comes from its role in the
[developer console](https://developer.atlassian.com/console/myapps/)
([contributor roles](https://developer.atlassian.com/platform/forge/contributors/)): the app owner has all of them;
contributors are *Admin*, *Deployer*, *Developer* or *Viewer*.

| Call | When | Needs |
|---|---|---|
| `forge --version` | before every release | nothing (checks the Forge CLI is installed) |
| `forge whoami` | before every release, `auth login forge`, `auth status` | a valid token |
| `forge build --tag <build tag> --non-interactive` | per app and environment with `forge_build_tag` | a valid token and access to the app; Atlassian names no role for it, the deploy that follows needs one anyway |
| `forge deploy --environment <env> --non-interactive [--tag …] [--approve …]` | per app and environment | **development / staging / custom:** role *Developer*, *Deployer* or *Admin* (or owner) — **production:** role *Deployer* or *Admin* (or owner) |
| `forge install --upgrade --site <site> --product <product> --environment <env> --confirm-scopes --non-interactive` | per app and environment, unless `upgrade: false` | **site admin** of the site: "Install apps onto sites where they're site admins of" is allowed to every contributor, whatever their role |
| `forge deploy list --json --non-interactive` | per app, in environments with `tag: true` | read access to the app (any contributor role) |

A release that includes production therefore needs an account that is *Deployer* or *Admin* on every app (or their
owner), and site admin of every site the release upgrades.

## `marketplace` account

Used for the [Marketplace REST API v3](https://developer.atlassian.com/platform/marketplace/rest/v4/intro/)
(`https://api.atlassian.com/marketplace`) with basic auth: account email and token.

**Token:** on [API tokens](https://id.atlassian.com/manage-profile/security/api-tokens) choose *Create API token*,
without scopes.

### Why a classic token

forgecli would rather use a scoped token here too, like for Forge, but Atlassian offers no Marketplace scope yet:
*Create API token with scopes* lists apps such as Jira, Confluence and Forge, and the Marketplace is not among them.
The Marketplace API therefore only accepts a classic token for now.

A classic token has no scopes of its own: it can do whatever its account may do, in every Atlassian product, not
only in the Marketplace. Limit that through the account instead: a dedicated account that is a partner contact with
only the permissions below, and no admin rights elsewhere. Once Atlassian adds a Marketplace scope, a scoped token
limited to it is the better choice, and forgecli will support it.

**Permissions:** the account must be a contact of the Marketplace partner (vendor) account that lists the apps.
Partner administrators grant contacts individual permissions in the partner portal
([managing permissions](https://developer.atlassian.com/platform/marketplace/managing-permissions-on-your-vendor-account/)),
which "apply to all partner-related functionality, both on the site and through the Marketplace's API". Atlassian
does not say which of them each API call needs; *Managing Marketplace app details* is the one that matches editing
versions.

| Call | When | Needs |
|---|---|---|
| `GET /rest/3/app-software/app-key/{appKey}?hosting=cloud` | resolving each app's `marketplace_key` (once per run; also `forgecli notes`) | read access to the app; a 404 means a wrong key or an app the account can't see |
| `GET /rest/3/app-software/{appSoftwareId}/versions?limit=50` (and following pages) | before a production deploy, then polling for the new version; `auth status`, `auth login marketplace`; `forgecli notes`, to offer versions and find one by number | read access to the app's versions, private ones included |
| `GET /rest/3/app-software/{appSoftwareId}/versions/{buildNumber}` | with `marketplace.release_notes` and `forgecli notes`: reading the version before changing it | as above |
| `PUT /rest/3/app-software/{appSoftwareId}/versions/{buildNumber}` | with `marketplace.release_notes`: writing the release notes into the new version; `forgecli notes` | **edit** access to the app's versions, presumably *Managing Marketplace app details*; a 401/403 here only costs the notes on Marketplace |

Reading and writing have been verified with a classic token of a partner contact, and Marketplace renders the HTML
release details forgecli sends. Whether a contact without *Managing Marketplace app details* may still write is not
documented; `forgecli notes` shows it, and during a release a failure is only a warning.

## git

forgecli runs git in the repository; only pushing reaches the remote.

| Call | When | Needs |
|---|---|---|
| `git rev-parse`, `git status`, `git tag --list` | before every release | a checkout with history and tags (`fetch-depth: 0` in CI) |
| `git fetch <remote>` | environments with `require_branch` | read access to the remote |
| `git tag --annotate … --file -` | after deploying to environments with `tag: true` | nothing beyond the checkout |
| `git push <remote> <tags>` | `--push`, `tag.push: always`, or confirmed | write access for tags: on GitHub Actions `permissions: contents: write` |

## Choosing accounts

API tokens are personal, so a release is done "as" the person whose token it is, and stops working when that token
expires or the person leaves. For CI and shared release machines, use dedicated Atlassian accounts:

- a **release account** with role *Deployer* on every app and site admin on the sites to upgrade — not *Admin*,
  which can also manage contributors
- a **Marketplace account** that is a partner contact with read access, plus *Managing Marketplace app details* only
  if `marketplace.release_notes` or `forgecli notes` is used
