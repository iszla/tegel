#!/usr/bin/env bash
# Runs the CI pipeline locally, exactly as .github/workflows/ci.yml does.
#   scripts/ci.sh                 # all modules (like a push to main)
#   scripts/ci.sh origin/main     # only modules affected since origin/main (like a PR)
#   scripts/ci.sh "" core         # a single module
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
"$root/scripts/bootstrap.sh"
if [ -n "${2:-}" ]; then
  exec "$root/.bin/task" -d "$root" ci:module MODULE="$2"
fi
exec "$root/.bin/task" -d "$root" ci BASE="${1:-}"
