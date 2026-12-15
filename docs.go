// Package andon holds the documents built into the adn binary. The command
// itself is in cmd/adn.
package andon

import _ "embed" // the go:embed lines below need it

// Guide is docs/process/guide.md, which `adn guide` prints after filling its
// placeholders.
//
//go:embed docs/process/guide.md
var Guide string

// BuiltinFlow is the drawing of the built-in workflow that the guide shows.
//
//go:embed docs/process/flow-builtin.txt
var BuiltinFlow string
