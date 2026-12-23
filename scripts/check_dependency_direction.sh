#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

deps="$(go list -deps -test ./...)"
if printf '%s\n' "$deps" | grep -Eq '^jimu/tools(/|$)'; then
  echo "❌ root module must not import jimu/tools packages:" >&2
  printf '%s\n' "$deps" | grep -E '^jimu/tools(/|$)' >&2
  exit 1
fi
echo "✅ dependency direction: root module does not import jimu/tools"
