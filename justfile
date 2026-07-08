# secureframe-slack-nag

# List all recipes
default:
    @just --list

# Install git hooks (quality gates + bd sync)
hooks:
    #!/usr/bin/env sh
    set -e
    lefthook install --force
    bd hooks install --beads --chain --force
    for h in pre-commit pre-push; do
        f=".beads/hooks/$h"
        sd '(?m)^(call_lefthook run "'"$h"'" "\$@")$' '$1 || exit 1' "$f"
        sd 'echo "Can.t find lefthook in PATH"' 'echo "lefthook not found; run: mise install" >&2; exit 1' "$f"
        grep -q "call_lefthook run \"$h\" \"\$@\" || exit 1" "$f" || { echo "just hooks: guard patch failed for $f (lefthook template changed?)" >&2; exit 1; }
        grep -q 'lefthook not found; run: mise install' "$f" || { echo "just hooks: fail-closed patch failed for $f (lefthook template changed?)" >&2; exit 1; }
    done
    rm -f .beads/hooks/*.old

# Run vet + tests
test:
    go vet ./...
    go test ./...

# Dry run (safe — reads Secureframe, resolves Slack, sends nothing)
dry-run *args:
    go run ./cmd/sf-nag {{args}}

# Live run — sends Slack notifications
run *args:
    go run ./cmd/sf-nag --dry-run=false {{args}}

# Build the binary (version stamped from git)
build:
    go build -ldflags "-X main.version=$(git describe --tags --always --dirty)" -o sf-nag ./cmd/sf-nag
