# forgecli credentials

Back to the [README](README.md). Which call needs which role or permission: [README.pat-permissions.md](README.pat-permissions.md).

forgecli works with two kinds of Atlassian account, because Atlassian issues separate tokens for them. Both are an
email address plus an API token from <https://id.atlassian.com/manage-profile/security/api-tokens>
(`forgecli auth login <kind> --web` opens that page).

## `forge`: the account that deploys (required)

forgecli runs every `forge` command with it, in `FORGE_EMAIL` / `FORGE_API_TOKEN`, the Forge CLI's
[variables for non-interactive logins](https://developer.atlassian.com/platform/forge/getting-started/). It needs:

- **Email:** the email address of the Atlassian account
- **API token:** a scoped token for Forge: *Create API token with scopes*, select the app *Forge*, and keep the
  recommended scopes
- **Access:** the account owns the apps or is a contributor allowed to deploy them (managed in the
  [developer console](https://developer.atlassian.com/console/myapps/)), and is an admin of the sites whose
  installations a release upgrades with `forge install --upgrade`

The Forge docs use the app owner's credentials for CI. If releases run under a contributor's account, check in the
developer console that the contributor's role may deploy.

## `marketplace`: the account for Marketplace versions and release notes (optional)

With it, forgecli tags production releases with the version Marketplace created, e.g. `jira/prod/v3.14.0`, for every
app with a `marketplace_key` in `forgecli.yml`, and with `marketplace.release_notes: true` writes the release notes
into that version. Without it, tags name the Forge major version only and Marketplace keeps "Minor version update".
It needs:

- **Email:** the email address of the Atlassian account
- **API token:** a classic token: *Create API token*, without scopes. Atlassian offers no Marketplace scope for scoped
  tokens yet: the Marketplace is not among the apps they can be created for, so a classic token is the only kind
  the Marketplace API accepts. See [README.pat-permissions.md](README.pat-permissions.md#why-a-classic-token) for what
  that means
- **Access:** the account belongs to the Marketplace partner (vendor) account listing the apps, with access to their
  versions, private ones included. With `marketplace.release_notes` it also needs to be allowed to edit the apps'
  versions, as it would in the partner portal

`marketplace_key` is the app key of the listing, not the numeric id in its URL and not the Forge app id: an app
listed before it moved to Forge keeps its old key, e.g. `com.acme.jira`. `forgecli auth status` and
`forgecli auth login marketplace`, run inside the repository, read the latest version of every app with a key, which
shows whether key and account fit. Whether the account may also edit versions only shows on the first release with
`marketplace.release_notes`; a failure there is a warning, the release itself is not affected.

## Token expiry

Both kinds of token expire at the date chosen when creating them, and forgecli does not warn beforehand. Renew the
token and run `forgecli auth login <kind>` again before that date. An expired Forge token stops releases before
anything is deployed (`forge whoami` fails); an expired Marketplace token only costs the version in the tags and, with
`marketplace.release_notes`, the notes on Marketplace.

## Storing accounts in the OS keyring (recommended)

```sh
forgecli auth login forge                                    # alias "default"
forgecli auth login forge --alias ci --email ci@example.com
forgecli auth login marketplace
pass show atlassian/forge | forgecli auth login forge --email me@example.com --with-token
forgecli auth status
```

```
keyring: GNOME Keyring (Secret Service)

Forge:
› default      me@example.com, token ATAT…1A2B, from OS keyring (alias default)
  ci           ci@example.com, token ATAT…9F8E, from OS keyring (alias ci)
  used: me@example.com from OS keyring (alias default) (the default alias)
✔ forge whoami: Logged in as Jane Doe (me@example.com)

Marketplace:
› default      me@example.com, token ATAT…7C3D, from OS keyring (alias default)
  used: me@example.com from OS keyring (alias default) (the only alias)
✔ jira (com.acme.jira): latest Marketplace version 3.14.0 (public)
```

The account of alias `<alias>` is kept under the services `forgecli.<kind>.<alias>.email` and
`forgecli.<kind>.<alias>.api_token` (account `forgecli`), e.g. `forgecli.forge.default.api_token`, in:

- **Linux:** the Secret Service, i.e. GNOME Keyring, KWallet (KDE Frameworks 5.97+) or KeePassXC with Secret Service
  integration enabled
- **macOS:** the login Keychain
- **Windows:** the Credential Manager

Keyrings can't list their entries, so forgecli also keeps the list of aliases under `forgecli.<kind>.aliases` (no
secret in it). To replace an account, run `forgecli auth login <kind> --alias <alias>` again;
`forgecli auth logout <kind> --alias <alias>` removes one, `--all` removes all of a kind.

### Which account is used

For each kind separately:

1. its variables, if both are set (only one of them is an error):
   `FORGE_EMAIL` / `FORGE_API_TOKEN`, resp. `FORGECLI_MARKETPLACE_EMAIL` / `FORGECLI_MARKETPLACE_API_TOKEN`
2. `--alias <name>`, if given
3. the only stored alias
4. `default`, if it exists
5. otherwise forgecli asks, or fails with a hint to pass `--alias` when not running in a terminal

## Without a keyring: `~/.forgecli/config.yml`

SSH sessions, servers and WSL usually have no Secret Service. Put the accounts into `~/.forgecli/config.yml` (or the
file given with `--config`) instead. The values may be references, so the tokens can stay in a password manager:

```yaml
forge:
  default:
    email: me@example.com
    api_token: cmd:pass show atlassian/forge     # output of a command
  ci:
    email: ci@example.com
    api_token: env:CI_FORGE_TOKEN                # an environment variable
marketplace:
  default:
    email: me@example.com
    api_token: cmd:pass show atlassian/marketplace
```

`keychain:<path>` reads another forgecli keyring entry, `literal:<value>` is taken as is, and anything else is the
value itself. A token in plain text works, but forgecli then reminds you on every run to move it to the OS keyring;
protect the file with `chmod 600 ~/.forgecli/config.yml`.

`FORGECLI_MARKETPLACE_URL` replaces `https://api.atlassian.com/marketplace` (the Marketplace REST API v3), e.g. for a proxy.

## Troubleshooting

| Error | Cause |
|---|---|
| `no Atlassian credentials found for Forge` | Nothing stored: run `forgecli auth login forge`, or set `FORGE_EMAIL` and `FORGE_API_TOKEN` |
| `only one of … and … is set` | Set both variables of the kind, or unset both to use a stored alias |
| `several aliases exist (…) and none is "default"` | Pass `--alias`, or run in a terminal to choose |
| `the Forge CLI does not accept the account …` | Wrong, expired or revoked Forge token, or the account may not deploy the app: check `forgecli auth status` |
| `Marketplace API refused the account (401 …)` | Not a classic token, expired, or the account is not a member of the partner account |
| `Marketplace app "…" not found` | Wrong `marketplace_key` (it is the listing's app key, not the listing id or the Forge app id), or the account can't see the app |
| `Marketplace app "…": the app has no Marketplace version yet` | The app has no cloud version listed yet |
| `the release notes could not be set on Marketplace version …` | With `marketplace.release_notes`: the account may read but not edit the app's versions, or the Marketplace API refused the update (its answer follows). The release itself succeeded; edit the notes in the partner portal |
| `no new Marketplace version of "…" within 5m0s` | Marketplace was slower than `marketplace.wait`; the tag names the major version, raise `marketplace.wait` if it happens often |
| `OS keyring unavailable: …dbus…` | No Secret Service running: use the variables or `~/.forgecli/config.yml` |
