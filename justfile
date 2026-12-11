# secureframe-fixup recipes

# List all recipes
default:
    @just --list

# Run the same formatting, vet, test, and vulnerability checks as CI
check:
    test -f config.yaml
    test -z "$(grep -n 'secureframe-fixup'"/" .gitlab-ci.yml README.md || true)"
    test -z "$(gofmt -l .)" || (gofmt -l . && exit 1)
    go vet ./...
    go test ./...
    govulncheck ./...

# Dry run (safe — reads, logs intended writes/notifications, does neither)
dry-run *args:
    go run . {{args}}

# Live run — sends notifications (what the weekday schedule runs)
run *args:
    go run . --dry-run=false {{args}}
