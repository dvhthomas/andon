// Package secrets finds credentials committed as plain text. It is built in,
// not configured: a repo cannot turn it off, only list data paths to ignore.
package secrets

import (
	"fmt"
	"regexp"
	"strings"
)

// Finding is one line that holds a credential. It names the kind, never the
// value, so the report itself does not leak it.
type Finding struct {
	Path string
	Line int
	Kind string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: looks like a %s; keep the value in the secret manager and commit a reference to it", f.Path, f.Line, f.Kind)
}

var patterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"AWS access key", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"GitHub token", regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b|\bgithub_pat_[A-Za-z0-9_]{60,}`)},
	{"Slack token", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
	{"Stripe live key", regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{20,}`)},
	{"Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{"Anthropic API key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{"OpenAI API key", regexp.MustCompile(`\bsk-(proj-)?[A-Za-z0-9]{32,}`)},
}

// Scan reports each line of content that holds a credential.
func Scan(path, content string) []Finding {
	var out []Finding
	for i, line := range strings.Split(content, "\n") {
		for _, p := range patterns {
			if p.re.MatchString(line) {
				out = append(out, Finding{Path: path, Line: i + 1, Kind: p.kind})
				break
			}
		}
	}
	return out
}
