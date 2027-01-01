#!/usr/bin/env bash
set -euo pipefail

base_sha="${BASE_SHA:-}"
head_sha="${HEAD_SHA:-}"

all=false
go=false
rust=false
semantic=false
performance=false
frontend=false
e2e=false
shell=false
dependencies=false

# Missing history, initial push, or an invalid range must fail open and run
# the full suite rather than silently skipping checks.
if [[ ! "$base_sha" =~ ^[0-9a-f]{40}$ || ! "$head_sha" =~ ^[0-9a-f]{40}$ ]] ||
   [[ "$base_sha" =~ ^0+$ ]] ||
   ! git cat-file -e "$base_sha^{commit}" 2>/dev/null ||
   ! git cat-file -e "$head_sha^{commit}" 2>/dev/null; then
  all=true
else
  changed_files="$(git diff --name-only "$base_sha" "$head_sha")"
  while IFS= read -r file; do
    [[ -z "$file" ]] && continue

    case "$file" in
      .github/workflows/ci.yml|scripts/ci-changes.sh)
        all=true
        ;;

      backend/*)
        go=true
        e2e=true
        case "$file" in
          backend/internal/semantic/*|backend/internal/database/*|backend/internal/httpapi/recommendations*.go|backend/internal/httpapi/capture_suggestions*.go|backend/internal/httpapi/settings.go)
            semantic=true
            ;;
        esac
        case "$file" in
          backend/internal/database/*|backend/internal/semantic/*|backend/internal/httpapi/search*.go|backend/internal/httpapi/hybrid_search*.go|backend/internal/httpapi/semantic_candidates*.go|backend/internal/httpapi/recommendations*.go|backend/internal/httpapi/capture_suggestions*.go)
            performance=true
            ;;
        esac
        case "$file" in
          backend/go.mod|backend/go.sum)
            dependencies=true
            ;;
        esac
        ;;

      embedding-worker/*)
        rust=true
        dependencies=true
        ;;

      frontend/e2e/*|frontend/playwright.config.ts)
        e2e=true
        ;;

      frontend/*)
        frontend=true
        e2e=true
        case "$file" in
          frontend/package.json|frontend/package-lock.json|frontend/.npmrc|frontend/.nvmrc)
            dependencies=true
            ;;
        esac
        ;;

      run.sh|scripts/*.sh)
        shell=true
        case "$file" in
          scripts/e2e-server.sh) e2e=true ;;
        esac
        case "$file" in
          run.sh) dependencies=true ;;
        esac
        ;;

      scripts/check-dependency-policy.mjs|docs/DEPENDENCY-POLICY.md)
        dependencies=true
        ;;

      Dockerfile|Makefile)
        dependencies=true
        ;;

      .dockerignore|.github/workflows/docker-publish.yml)
        # These affect only the Docker workflow, not the application checks.
        ;;

      *)
        ;;
    esac
  done <<< "$changed_files"
fi

if [[ "$all" == true ]]; then
  go=true
  rust=true
  semantic=true
  performance=true
  frontend=true
  e2e=true
  shell=true
  dependencies=true
fi

for name in all go rust semantic performance frontend e2e shell dependencies; do
  printf '%s=%s
' "$name" "${!name}" >> "$GITHUB_OUTPUT"
done
