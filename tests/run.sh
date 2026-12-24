#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

# Skip gitignored inspires/ directory (contains non-Go fixtures).
pkgs=(. ./internal/... ./tests/...)

echo "==> gofmt check"
unformatted="$(gofmt -l main.go internal tests)"
if [[ -n "$unformatted" ]]; then
  echo "unformatted Go files:"
  echo "$unformatted"
  exit 1
fi

echo "==> go vet"
go vet "${pkgs[@]}"

echo "==> go test -race"
go test -race "${pkgs[@]}"

echo "==> all checks passed"
