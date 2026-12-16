#!/bin/sh
# Release andon: scripts/release.sh v0.1.0
#
# Run it from a clean checkout of main. It checks the version looks like
# vX.Y.Z, runs the gate, tags HEAD and pushes main and the tag. The tag starts
# .github/workflows/release.yml, which runs goreleaser: the GitHub release page
# and the Homebrew cask. Nothing is pushed if any check fails.
set -eu

version="${1:-}"
case "$version" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "usage: scripts/release.sh vX.Y.Z  (e.g. v0.1.0)" >&2; exit 2 ;;
esac

cd "$(git rev-parse --show-toplevel)"

if [ "$(git branch --show-current)" != "main" ]; then
  echo "release: check out main first" >&2; exit 1
fi
if [ -n "$(git status --porcelain)" ]; then
  echo "release: the working tree has uncommitted changes; commit or stash them" >&2; exit 1
fi
if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  echo "release: tag $version already exists" >&2; exit 1
fi

go build -o bin/andon ./cmd/andon
# The git hooks run andon too; use the one just built.
PATH="$PWD/bin:$PATH"
export PATH
andon gate

git tag -a "$version" -m "andon $version"
git push origin main "$version"
echo "release: pushed $version; the Release workflow publishes it. Watch with:"
echo "  gh run watch -R dvhthomas/andon \$(gh run list -R dvhthomas/andon -w Release -L 1 --json databaseId -q '.[0].databaseId')"
