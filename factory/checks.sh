#!/usr/bin/env bash
# The repo's checks. Exit 0 only when the branch is fit to review.
# Runs the same commands as .github/workflows/ci.yml.
set -euo pipefail

command -v go >/dev/null || { echo "go is not on PATH (need Go 1.22+)" >&2; exit 1; }

echo "== api"
(cd api && go vet ./... && go test -race -count=1 ./...)

echo "== web"
(cd web && npm ci --no-audit --no-fund && npm run build && npm test)

echo "== python"
python3 -m py_compile runner/*.py integrations/claude-code/*.py
python3 -m unittest discover -s integrations/claude-code -p 'test_*.py'
python3 -m unittest discover -s runner -p 'test_*.py'
