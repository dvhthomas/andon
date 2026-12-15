# Releasing andon

Releases are built by goreleaser from `.goreleaser.yaml` and published to
<https://github.com/dvhthomas/andon/releases>: one archive per OS and CPU
(macOS, Linux, Windows; amd64, arm64), a checksums file, and the version
stamped into the binary (`andon version`).

## Publish

From a clean checkout of main:

```text
scripts/release.sh v0.1.0
```

The script refuses a dirty tree, a branch other than main, or a tag that
already exists. It builds `andon`, runs the gate, tags HEAD, pushes main and
the tag, and runs goreleaser. The GitHub token comes from 1Password through
`.env.op`, which holds a reference, never the value. The token needs
permission to create releases on the repo.

## Before a release

The gate must pass on the commit you tag (the script runs it):

```text
andon gate
```

It runs `gofmt`, `go vet`, `go fix -diff` (modernisation), `golangci-lint`
(config: `.golangci.yml`) and the tests. Contributors need `golangci-lint`
on PATH (`brew install golangci-lint`).

## Try a release locally

```text
goreleaser release --snapshot --clean     # builds into dist/, publishes nothing
./dist/adn_darwin_arm64_v8.0/andon version
```
