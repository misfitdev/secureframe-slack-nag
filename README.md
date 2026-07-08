# secureframe-slack-nag

[![test](https://github.com/misfitdev/secureframe-slack-nag/actions/workflows/test.yml/badge.svg)](https://github.com/misfitdev/secureframe-slack-nag/actions/workflows/test.yml)
[![SLSA 3](https://slsa.dev/images/gh-badge-level3.svg)](https://slsa.dev/spec/v1.0/levels)

A small Go CLI that nags people on Slack about their outstanding [Secureframe](https://secureframe.com) compliance work. It reads at-risk state from the Secureframe API and posts to three audiences:

- **Individuals** — DMs anyone with incomplete personnel tasks, and DMs each at-risk test's owner a summary of their tests.
- **A compliance channel** — escalates overdue/urgent tests.
- **Admins** — a run summary in a channel plus DMs, and operational alerts (e.g. a person who couldn't be matched in Slack).

It is **read-only against Secureframe** — it never mutates compliance data. Its only writes are Slack messages.

## How it works

1. Fetch active, in-scope users (filtered by `employee_types`) and at-risk/failing tests from Secureframe.
2. Flag users whose `personnel_status` is not `all_tasks_completed`.
3. Match each at-risk test to its owner and resolve them to a Slack user — by email (`users.lookupByEmail`), falling back to the workspace directory by name. The name fallback catches people whose Slack profile email differs from their Secureframe email.
4. Tier tests into overdue / urgent / at-risk and send the notifications enabled by `--output`.

## Requirements

- Go — installed by `mise install`; the exact version is pinned in `go.mod`
- A Secureframe API key pair and a Slack bot token — see [Secrets](#secrets)

## Setup

```sh
git clone https://github.com/misfitdev/secureframe-slack-nag
cd secureframe-slack-nag

cp config.example.yaml config.yaml            # channel / admin IDs (not secrets)
cp .mise.local.toml.example .mise.local.toml  # then fill in the three secrets

mise install    # Go + tooling (lefthook, sd, slsa-verifier)
just hooks      # install git hooks (quality gates + bd sync)
```

[mise](https://mise.jdx.dev) auto-loads the `[env]` block from `.mise.local.toml` (gitignored) whenever you enter the directory, so the secrets are available to `just dry-run` / `just run` — no `source` step and no `.env` file.

## Secrets

Three secrets are required. Locally they live in `.mise.local.toml` (gitignored) under `[env]`, which mise loads automatically. In CI they are repository secrets of the same names (**Settings → Secrets and variables → Actions**).

| Variable | Value |
|----------|-------|
| `SECUREFRAME_ACCESS_KEY` | Secureframe API access key |
| `SECUREFRAME_SECRET_KEY` | Secureframe API secret key |
| `SLACK_BOT_TOKEN` | Slack bot token (`xoxb-…`) |

### Slack bot token

Create a Slack app at [api.slack.com/apps](https://api.slack.com/apps) → **OAuth & Permissions** → add the **Bot Token Scopes** `users:read`, `users:read.email`, and `chat:write` → **Install to Workspace**, then copy the **Bot User OAuth Token** (`xoxb-…`). Invite the bot to every channel it posts to (`/invite @bot-name`).

### Secureframe API keys

As a Super Admin, open **Company Settings → API Keys → Create API Key**, assign an owner, and generate. The **secret is shown only once** — copy it immediately (regenerate if lost). Keys inherit the owner's role, so that user must be able to read **Users** and **Tests**. Secureframe authenticates with the two values space-separated (`Authorization: <access-key> <secret-key>`) against `api.secureframe.com`.

## Usage

```sh
just dry-run          # safe: reads everything, logs intended notifications, sends nothing
just run              # live: sends Slack notifications
go run ./cmd/sf-nag --help   # all flags
```

`--dry-run` defaults to **true**, so a bare `just dry-run` never sends anything. Pass `--dry-run=false` (or use `just run`) to actually notify. Secrets are read from the environment (see [Secrets](#secrets)).

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--config` | `config.yaml` | Path to the config file |
| `--dry-run` | `true` | Preview only; send nothing |
| `--target` | `all` | Resources to process: `all` \| `none` \| comma list of `users`,`tests` |
| `--output` | `all` | Notification paths: `all` \| `none` \| comma list of `dm`,`channel`,`admin` |
| `--verbose` | `false` | Log every record returned from Secureframe |
| `--version` | `false` | Print version and exit |

## Configuration

See `config.example.yaml`. `config.yaml` is gitignored because it is deployment-specific; it holds Slack channel/user **IDs** (not secrets), so committing it in your own fork or supplying it in CI is fine.

| Key | Required | Description |
|-----|----------|-------------|
| `company` | yes | Workspace name (validation only) |
| `employee_types` | yes | Secureframe `employee_type` values to include (e.g. `employee`, `contractor`) |
| `help_channel` | yes | Channel ID referenced in messages |
| `admin_channel` | yes | Channel that receives the summary + alerts |
| `admin_slack_ids` | yes | User IDs that receive the summary as a DM |
| `compliance_channel` | no | Channel for urgent/breached escalations; omit to disable |
| `ignored_tests` | no | Secureframe test IDs to skip entirely |

Channel keys take Slack **channel IDs** (`C…`/`G…`) and `admin_slack_ids` take **user IDs** (`U…`/`W…`) — not names. The app validates these at startup and exits with a clear error if any are malformed.

## Scheduling (GitHub Actions)

`.github/workflows/nag.yml` runs on a weekday cron and via manual dispatch (manual defaults to a dry run). To enable it:

1. Add the three repository secrets (see [Secrets](#secrets)).
2. Provide a `config.yaml` the workflow can read — commit it (IDs are not secrets; `git add -f config.yaml` since it's gitignored) or generate it in the job.
3. Adjust the `cron` schedule to taste.

## Releases & supply chain (SLSA Level 3)

Pushing a `vX.Y.Z` tag triggers [`release.yml`](.github/workflows/release.yml), which builds the `sf-nag` binary (linux/amd64) on the [SLSA L3 Go builder](https://github.com/slsa-framework/slsa-github-generator) and publishes it to the GitHub Release alongside signed provenance (`sf-nag.intoto.jsonl`) and `SHA256SUMS`. The build runs in an isolated, trusted reusable workflow rather than in-repo steps, so the provenance is non-falsifiable — Level 3, which plain `actions/*` workflows cannot reach. Release notes are generated automatically and categorized by PR label (see [`.github/release.yml`](.github/release.yml)); the Releases page is the changelog.

Verify a downloaded binary before running it (`slsa-verifier` is installed by `mise install`):

```sh
slsa-verifier verify-artifact sf-nag \
  --provenance-path sf-nag.intoto.jsonl \
  --source-uri github.com/misfitdev/secureframe-slack-nag \
  --source-tag vX.Y.Z
```

## License

MIT — see [LICENSE](./LICENSE).
