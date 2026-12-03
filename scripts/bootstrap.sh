#!/usr/bin/env bash
# Builds the pinned tools (tools/task, tools/lint) into .bin/.
# CI and local runs both use these binaries, so versions always match.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$root/.bin"
build() { (cd "$root/tools/$1" && GOWORK=off go build -o "$root/.bin/" "$2"); }
build task github.com/go-task/task/v3/cmd/task
build lint github.com/golangci/golangci-lint/v2/cmd/golangci-lint
