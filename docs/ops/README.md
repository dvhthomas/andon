# ops

Build: `go build -o bin/andon ./cmd/andon`, and put `bin/` first on PATH: the git hooks run `andon` (or `$ANDON_BIN`), so a commit or push without it is refused. Release: `scripts/release.sh` (see release.md). A scratch tracker for trying things: `ANDON_TRACKER=$(mktemp -d)`.
