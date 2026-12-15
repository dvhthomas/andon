#!/bin/sh
# Publish a release of andon to GitHub: scripts/release.sh v0.1.0
#
# Run it from a clean checkout of main. It checks the version looks like
# vX.Y.Z, runs the gate, tags HEAD, pushes main and the tag, then runs
# goreleaser with the GitHub token read from 1Password through .env.op.
# Nothing is published if any step before goreleaser fails.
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
op run --env-file=.env.op -- goreleaser release --clean
