// Package andon holds the documents and role instructions built into the andon
// binary. The command itself is in cmd/andon.
package andon

import "embed"

// Guide is docs/process/guide.md, which `andon guide` prints after filling its
// placeholders.
//
//go:embed docs/process/guide.md
var Guide string

// BuiltinFlow is the drawing of the built-in workflow that the guide shows.
//
//go:embed docs/process/flow-builtin.txt
var BuiltinFlow string

// Roles is roles/, the built-in instructions for each role and the ones every
// role shares (common.md). `andon init` copies them into a repo.
//
//go:embed roles/*.md
var Roles embed.FS
