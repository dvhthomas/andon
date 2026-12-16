# Releasing andon

Pushing a vX.Y.Z tag starts the Release workflow
(`.github/workflows/release.yml`), which runs goreleaser from
`.goreleaser.yaml`. It publishes:

- the release page <https://github.com/dvhthomas/andon/releases>: one archive
  per OS and CPU (macOS, Linux, Windows; amd64, arm64), a checksums file, and
  the version stamped into the binary (`andon version`);
- the Homebrew cask `Casks/andon.rb` in
  [dvhthomas/homebrew-tap](https://github.com/dvhthomas/homebrew-tap), so
  `brew install dvhthomas/tap/andon` and `brew upgrade` get it. A pre-release
  tag (v1.0.0-rc.1) skips the tap.

The workflow holds no logic of its own: all of it is in `.goreleaser.yaml`, and
the same release can be run by hand (see "When it stops partway").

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
already exists. It builds `andon`, runs the gate, tags HEAD, and pushes main
and the tag. The tag starts the Release workflow; the script prints the command
to watch it.

## The token

The workflow publishes the release page with the workflow's own token. The
cask lives in another repo, so it needs a personal access token: the
fine-grained token in 1Password (Private vault, item ID
`j3mt3km2yaonougi4naeaj34w4`), with Contents read and write on
dvhthomas/andon and dvhthomas/homebrew-tap. The workflow reads it from the
repo secret `HOMEBREW_TAP_GITHUB_TOKEN`; publishing by hand reads it through
`.env.op`, which holds a reference, never the value.

When the token is renewed or replaced, update both:

```text
op read 'op://Private/<item ID>/credential' | gh secret set HOMEBREW_TAP_GITHUB_TOKEN -R dvhthomas/andon
```

and put the item ID in `.env.op`. Name the item by its ID, not its title: two
items with the same title (an archived copy counts) make a title reference
resolve to either one; v0.2.0 tagged but failed to publish that way.
`op item list --vault Private` shows IDs and titles, never values.

## Check it

```text
gh run watch -R dvhthomas/andon <run id>        # gh run list -R dvhthomas/andon -w Release
gh release download vX.Y.Z -R dvhthomas/andon -p 'andon_X.Y.Z_darwin_arm64.tar.gz' -p checksums.txt
shasum -a 256 -c checksums.txt --ignore-missing
tar xzf andon_X.Y.Z_darwin_arm64.tar.gz && ./andon version   # andon vX.Y.Z (<commit>); go install ...@vX.Y.Z prints andon vX.Y.Z
```

```text
brew update && brew upgrade dvhthomas/tap/andon && andon version
```

`go install github.com/dvhthomas/andon/cmd/andon@vX.Y.Z` works as soon as
the tag is pushed, whether or not the release page exists.

## When it stops partway

| Where it stopped | What is published | What to do |
|---|---|---|
| before the tag (gate, dirty tree, wrong branch) | nothing | fix it and run the script again |
| the Release workflow failed before publishing (token, network) | main and the tag; no release page | fix the cause, then rerun the workflow: `gh run rerun <run id> -R dvhthomas/andon`. Or publish by hand: check out the tag (`git describe --exact-match HEAD` must print it, with a clean tree) and run `op run --env-file=.env.op -- goreleaser release --clean`. Do not run the script again: it refuses the existing tag. Do not move or delete a pushed tag. |
| the workflow created the release, then failed (often the cask: token lacks the tap) | a release page, no cask | fix the token, delete that release on GitHub (not the tag), then rerun as above |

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
