#!/usr/bin/env bash
# Report the Docker inputs changed between two revisions, including deletions.
set -euo pipefail

if [[ -z "$1" || "$1" == 0000000000000000000000000000000000000000 ]]; then
  # Manual run or first push of main.
  web=true
  api=true
else
  web=false
  api=false
  paths=$(git diff --no-renames --name-only "$1" "$2" --)
  while IFS= read -r path; do
    case "$path" in
      frontend/src/*|frontend/public/*|frontend/Dockerfile|frontend/.dockerignore|frontend/index.html|frontend/nginx.conf|frontend/package.json|frontend/package-lock.json|frontend/vite.config.js)
        web=true ;;
      backend/*_test.go) ;;
      backend/*.go|backend/attached-install.sh|backend/shared-agent.py|backend/turso-schema.sql|backend/wireguard-import.applescript|Dockerfile|.dockerignore|go.mod|go.sum)
        api=true ;;
    esac
  done <<< "$paths"
fi
printf 'web=%s\napi=%s\n' "$web" "$api"
