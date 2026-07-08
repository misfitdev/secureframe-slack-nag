# Project Instructions for AI Agents

This file provides instructions and context for AI coding agents working on this project.

<!-- BEGIN BEADS INTEGRATION v:1 profile:minimal hash:7510c1e2 -->
## Beads Issue Tracker

This project uses **bd (beads)** for issue tracking. Run `bd prime` to see full workflow context and commands.

### Quick Reference

```bash
bd ready              # Find available work
bd show <id>          # View issue details
bd update <id> --claim  # Claim work
bd close <id>         # Complete work
```

### Rules

- Use `bd` for ALL task tracking — do NOT use TodoWrite, TaskCreate, or markdown TODO lists
- Run `bd prime` for detailed command reference and session close protocol
- Use `bd remember` for persistent knowledge — do NOT use MEMORY.md files

**Architecture in one line:** issues live in a local Dolt DB; sync uses `refs/dolt/data` on your git remote; `.beads/issues.jsonl` is a passive export. See https://github.com/gastownhall/beads/blob/main/docs/SYNC_CONCEPTS.md for details and anti-patterns.

## Session Completion

**When ending a work session**, you MUST complete ALL steps below. Work is NOT complete until `git push` succeeds.

**MANDATORY WORKFLOW:**

1. **File issues for remaining work** - Create issues for anything that needs follow-up
2. **Run quality gates** (if code changed) - Tests, linters, builds
3. **Update issue status** - Close finished work, update in-progress items
4. **PUSH TO REMOTE** - This is MANDATORY:
   ```bash
   git pull --rebase
   git push
   git status  # MUST show "up to date with origin"
   ```
5. **Clean up** - Clear stashes, prune remote branches
6. **Verify** - All changes committed AND pushed
7. **Hand off** - Provide context for next session

**CRITICAL RULES:**
- Work is NOT complete until `git push` succeeds
- NEVER stop before pushing - that leaves work stranded locally
- NEVER say "ready to push when you are" - YOU must push
- If push fails, resolve and retry until it succeeds
<!-- END BEADS INTEGRATION -->


## Build & Test

Toolchain is pinned via `mise` (`.mise.toml`); run `just` to list recipes.

```bash
just test          # go vet ./... && go test ./...
just build         # compile ./cmd/sf-nag to ./sf-nag (version-stamped)
just dry-run       # run against live Secureframe/Slack, send nothing
just hooks         # (re)install git hooks — lefthook gates + bd sync
```

Git hooks live in `.beads/hooks/` (bd sets `core.hooksPath` there; committed so they
travel with the repo). lefthook gates run first, then bd's sync block. `just hooks`
applies two verified patches to lefthook's generated call, which `bd --chain` leaves
as-is: a `|| exit 1` guard (so a failing gate aborts instead of bd swallowing its exit)
and a fail-closed "lefthook not found" branch (so a broken setup blocks rather than
silently skips gates). CI (`test.yml`) is the authoritative backstop — local hooks are
bypassable with `--no-verify`.

## Architecture Overview

Single-binary CLI that reads Secureframe compliance state and nags owners over Slack.

```
cmd/sf-nag/   entrypoint: flags, env, wiring only
internal/
  config/       config.yaml load + validate
  secureframe/  API client (Client) + User/Test models
  notify/       Slack Notifier + person→ID Resolver
  nag/          the job: Run(Options), orchestration, message templates
```

Dependency direction: `cmd` → `nag` → {`config`, `secureframe`, `notify`}. The leaf
packages have no cross-dependencies. `--dry-run` defaults to true.

## Conventions & Patterns

- Domain packages under `internal/` (compiler-enforced privacy); no `pkg/`.
- Each `foo.go` pairs with `foo_test.go` in the same package.
- API/Slack clients are structs (`secureframe.Client`, `notify.Notifier`); tests
  inject an `http.RoundTripper` (secureframe) or implement `notify.Resolver`.
