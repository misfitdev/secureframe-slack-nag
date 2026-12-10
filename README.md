# secureframe-fixup

A Slack notification tool for Secureframe compliance, run nightly via GitLab CI.

| Resource (`--target`) | What it does |
|-----------------------|--------------|
| `users` | DM each person with incomplete Secureframe tasks (overdue, or due within 5 days); list them in the admin summary |
| `tests` | DM each owner of an `at_risk`/`fail` test; escalate failing/urgent tests to the compliance channel; list in the admin summary |

| Notification path (`--output`) | Goes to |
|--------------------------------|---------|
| `dm` | one combined DM per person for their personal tasks and tests they own |
| `channel` | the compliance channel (escalations) |
| `admin` | the admin channel (the daily digest and a link to the full GitLab report) |

`--dry-run` (default `true`) is the master safety gate: when set, the run reads
and previews each distinct Slack message once with its destinations. The nightly
runs `--dry-run=false`. A notification fires only when its path is selected
and `--dry-run=false`.

> Repository audit scope is **not** managed here — that's handled directly in
> Secureframe via framework scoping rules (which apply to new repos automatically).
> The legacy `in_audit_scope` API field this tool would have used is decoupled
> from the real per-framework scope, so a programmatic descoper was dropped.

## How urgency is determined

The Secureframe `/tests` resource has no `due_at`. A test's deadline is derived as:

1. `next_due_date`, when Secureframe provides one; otherwise
2. `first_failed_at` + the test's `tolerance_window_seconds`; otherwise
3. no deadline (urgency unknown).

| Condition | Owner DM section | Compliance channel |
|-----------|------------------|--------------------|
| `health_status: fail` | Failing | escalates |
| deadline passed | Overdue | escalates |
| deadline within 96h | At risk | escalates |
| deadline within 7d | At risk | — |
| no deadline (`at_risk`) | At risk | — |

Tests more than 7 days from their deadline are skipped entirely. Tests with no
resolvable owner name are skipped. **Background Screening** tests are excluded
server-side (their pace is set by the background-check vendor, so the owner
cannot act on a reminder) — as are the `user_secureframe_agent_installed` and
`user_completed_background_check` task types on the personnel side, for the
same reason.

### Policy signatures

The admin report shows confirmed unsigned policies and open
policy-acknowledgement tasks for active, in-scope Secureframe personnel.
Confirmed unsigned policies appear even without an open summary task.
Reminders still follow the normal due-date
window. The tool requests Secureframe evidence exports for failing or at-risk
policy acknowledgement tests, including on a dry run. It names policies
confirmed unsigned by that evidence and links to Personnel for people whose
policy names are unavailable. A dated signature, an out-of-scope record, or an
ambiguous name does not produce a named finding. Secureframe Personnel shows
every required policy, including policies without a matching acknowledgement
test.

## Configuration

All runtime settings live in `config.yaml`. The file is checked into the repo.

| Field | Description |
|-------|-------------|
| `help_channel` | Slack channel ID referenced in messages (renders as a clickable link) |
| `compliance_channel` | Slack channel ID for escalation posts (optional; skipped escalations become admin alerts) |
| `admin_channel` | Slack channel ID for the combined compliance summary + operational alerts |
| `admin_emails` | Email addresses for admin mentions. Each must match a Slack account when Secureframe account data is available. |
| `slack_workspace_url` | Slack workspace origin for person links in the HTML report |

Secureframe personnel reminders cover active users in audit scope.

### Slack ID resolution

Slack user IDs are resolved via the Secureframe API: the tool fetches Slack user
accounts from Secureframe (whose `third_party_id` is the Slack user ID) and maps
test owners through the owner relationship (falling back to full-name match) and
personnel through their user ID. Nothing is looked up against the Slack API, and
no Slack IDs live in config. A person who cannot be resolved is skipped and
reported in the admin alerts.

### Finding IDs

- **Slack channel ID**: right-click a channel → Copy link — the ID is the last path segment (starts with `C`)
- **Secureframe test ID**: the UUID in the test's URL, e.g. `app.secureframe.com/tests/<id>/remediation`

## Environment variables

| Variable | Description |
|----------|-------------|
| `SECUREFRAME_ACCESS_KEY` | Secureframe API access key |
| `SECUREFRAME_SECRET_KEY` | Secureframe API secret key |
| `SLACK_BOT_TOKEN` | Slack bot OAuth token (`xoxb-...`) |

Set the secrets in GitLab CI as protected and masked variables.

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--config` | `config.yaml` | Path to config file |
| `--dry-run` | `true` | Preview only: no notifications |
| `--verbose` | — | Log every record returned from Secureframe |
| `--target` | `all` | Resources to process: `all` \| `none` \| comma list of `users,tests` |
| `--output` | `all` | Notification paths: `all` \| `none` \| comma list of `dm,channel,admin` |
| `--html-report` | — | Path to write the executive overview and finding details |
| `--template-dir` | — | Directory with optional overrides for the output templates |

## Running locally

```bash
# Dry run, everything (safe — no messages sent)
go run .

# Live run, everything (what the nightly does)
go run . --dry-run=false

# Just preview the test-owner DMs
go run . --target tests --output dm

# Generate the executive report without sending to Slack
go run . --output none --html-report=compliance-report.html

# Live, but only post the admin summary (no individual DMs, no escalations)
go run . --output admin --dry-run=false
```

## Editing the output

The [default templates](internal/templates/files) are embedded in the binary.
Slack uses Go's `text/template`. The dashboard uses `html/template`.

| File | Output |
|------|--------|
| `personal-reminder.slack.tmpl` | The combined daily DM |
| `compliance-alert.slack.tmpl` | Compliance channel escalations |
| `daily-digest.slack.tmpl` | The admin channel digest |
| `digest-continuation.slack.tmpl` | Heading for additional Slack digest posts |
| `report.html.tmpl` | The standalone HTML dashboard |

To preview changes with an existing binary, copy the files you want to edit to
a directory and preserve their filenames. The tool reads overrides each run and
uses the embedded defaults for any files the directory omits.

```bash
./secureframe-fixup --dry-run --template-dir ./local-templates
```

The root entry point delegates to `internal/app`. Secureframe, Slack delivery,
and report rendering each have their own packages under `internal/`.

## CI

Every change to this directory runs the quality gate (`gofmt`, `go vet`,
`go test`); the scheduled send job will not start unless the gate passes in the
same pipeline.

The nightly runs via a GitLab scheduled pipeline. To configure or adjust:

1. Go to **Settings → CI/CD → Schedules** in this repo
2. Create a schedule with cron `0 16 * * *` (9 AM Pacific / 16:00 UTC during DST)
3. Set variable `SCHEDULED_JOB = secureframe-fixup`
4. Set the required Secureframe and Slack CI/CD variables listed above.

Open the report link printed in the `secureframe-fixup` job log, or select
**Browse** under job artifacts and open `secureframe-fixup/compliance-report.html`.
The report groups executive Secureframe compliance scores and breaks down test
results by control domain.
Person names and account emails link to Slack profiles using the same member
IDs the bot already reads from Secureframe. With a Slack bot token that has
`users:read` and `users:read.email`, the report also looks up missing addresses
in the Slack directory, including deactivated accounts.
Green means exactly 100%, yellow means at least 80% and below 100%, red means
below 80%, and gray means there is no score. Each percentage has its own
denominator, and colors use the unrounded rates. Secureframe test rates use
evaluated, enabled tests. Secureframe personnel rates use
in-scope people with a recorded task status. The notification findings below
retain their action and timing filters. The dashboard omits 100% scores and
shows an all-clear illustration when every scored check is complete and there
are no outstanding findings or missing executive scores.
Developer and higher project roles can access it. The artifact has a seven-day
expiration. GitLab can keep artifacts from the latest successful pipeline past
that date while **Keep artifacts from most recent successful jobs** is enabled
in the project's CI/CD settings.

The tool is stateless: retrying the CI job re-sends every notification from that
run. Prefer waiting for the next nightly over retrying a partially failed job.

## Operations summary

| Condition | Action |
|-----------|--------|
| User has an incomplete task, overdue or due within 5 days | DM the user; include in admin summary |
| Test `at_risk`/`fail`, within 7 days of its derived deadline (or no deadline) | DM the test owner; include in admin summary |
| Test failing, past deadline, or within 96h of it | Also escalate to compliance channel |
| Secureframe collection fails | Report available findings, include an admin alert, and exit nonzero |
| Slack cannot deliver a personal reminder or escalation | Admin alert and nonzero job status |
| Owner/user cannot be resolved in Slack | Admin alert |
| `compliance_channel` not set when escalation needed | Admin alert |
| An `admin_emails` entry is absent from the returned Slack accounts | Run fails before any sends |

Individual DMs go to the person (`dm`). Escalations go to the compliance channel
(`channel`). The summary and alerts go to the admin channel
(`admin`). All are subject to `--dry-run` and `--output`. Slack sends are paced
(~1/sec) and retried on rate limiting.

Each personal DM includes only the sections that have work for that recipient.
Secureframe tasks include due dates and named policies to sign when available.
Owned tests and escalation posts show the status, deadline, and a link to
remediation. The daily Slack digest starts with delivery problems, then
summarizes Secureframe actions. When GitLab
produces the full HTML artifact, the digest links to it and trims longer lists.
Local runs without an artifact link keep the full findings in Slack previews.
