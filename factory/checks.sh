#!/usr/bin/env bash
# The repo's checks. Exit 0 only when the branch is fit to review.
# Mirrors .github/workflows/ci.yml, but uses `npm ci` and `go test -race`.
set -euo pipefail

command -v go >/dev/null || { echo "go is not on PATH (need Go 1.22+)" >&2; exit 1; }

echo "== api"
(cd api && go vet ./... && go test -race -count=1 ./...)

echo "== web"
(cd web && npm ci --no-audit --no-fund && npm run build)

echo "== python (compile only: the repo has no Python tests yet)"
python3 -m py_compile runner/*.py integrations/claude-code/*.py
