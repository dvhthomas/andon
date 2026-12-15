# Releasing andon

Releases are built by goreleaser from `.goreleaser.yaml` and published to
<https://github.com/dvhthomas/andon/releases>: one archive per OS and CPU
(macOS, Linux, Windows; amd64, arm64), a checksums file, and the version
stamped into the binary (`andon version`).

## Pick the version

Versions are vX.Y.Z. While andon is 0.x, a change that breaks a repo already
set up with andon (a renamed command, a setting that moves, a hook that must
change) raises Y and resets Z: v0.1.4 to v0.2.0. Anything else raises Z.
Say in `docs/setup.md` what a repo set up before a breaking release must
change.

## Publish

From a clean checkout of main, with the binary just built on PATH so the git
hooks find it:

```text
export PATH="$PWD/bin:$PATH"
scripts/release.sh v0.2.0
```

The script refuses a dirty tree, a branch other than main, or a tag that
already exists. It builds `andon`, runs the gate, tags HEAD, pushes main and
the tag, and runs goreleaser. The GitHub token comes from 1Password through
`.env.op`, which holds a reference, never the value. The token needs
permission to create releases on the repo (contents: write).

`.env.op` names the 1Password item by its ID, not its title. Two items with
the same title (an archived copy counts) make a title reference resolve to
either one; v0.2.0 tagged but failed to publish that way. If the token is
replaced, put the new item's ID in `.env.op` (`op item list --vault Private`
shows IDs and titles, never values).

## Check it

```text
gh release download vX.Y.Z -R dvhthomas/andon -p 'andon_X.Y.Z_darwin_arm64.tar.gz' -p checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing
tar xzf andon_X.Y.Z_darwin_arm64.tar.gz && ./andon version   # andon vX.Y.Z (<commit>); go install ...@vX.Y.Z prints andon vX.Y.Z
```

`go install github.com/dvhthomas/andon/cmd/andon@vX.Y.Z` works as soon as
the tag is pushed, whether or not the release page exists.

## When it stops partway

| Where it stopped | What is published | What to do |
|---|---|---|
| before the tag (gate, dirty tree, wrong branch) | nothing | fix it and run the script again |
| after pushing the tag, in goreleaser (token, network) | main and the tag; no release page | fix the cause, check out the tag (`git describe --exact-match HEAD` must print it, with a clean tree), then run only the last step: `op run --env-file=.env.op -- goreleaser release --clean`. Do not run the script again: it refuses the existing tag. Do not move or delete a pushed tag. |
| in goreleaser, after it created the release | a release with some files | delete that release on GitHub (not the tag), then run the last step as above |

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
./dist/andon_darwin_arm64_v8.0/andon version
```
