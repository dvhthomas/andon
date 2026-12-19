package tracker

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// evidenceLabel marks the one closed issue whose comments hold the shared
// copy of the evidence store (B-TRACK-05).
const evidenceLabel = "andon-evidence"

// evidenceMarker starts every evidence comment, followed by the file's
// hash, extension and part.
const evidenceMarker = "<!-- andon-evidence "

// evidencePart is how much encoded text one comment holds, under GitHub's
// 65,536-character limit.
const evidencePart = 60000

// GitHubEvidence shares evidence files through comments on the repo's
// evidence issue, so other clones and machines read them.
type GitHubEvidence struct{ G GitHub }

// encodeEvidence is the comment bodies that hold b: gzipped, base64, in
// parts of at most evidencePart characters.
func encodeEvidence(sum, ext string, b []byte) ([]string, error) {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	text := base64.StdEncoding.EncodeToString(z.Bytes())
	n := max(1, (len(text)+evidencePart-1)/evidencePart)
	var out []string
	for i := range n {
		part := text[i*evidencePart : min(len(text), (i+1)*evidencePart)]
		out = append(out, fmt.Sprintf("%s%s %s %d/%d -->\nandon evidence %.12s%s, part %d of %d. Written by `andon`; do not edit, readers check its hash.\n\n```text\n%s\n```\n",
			evidenceMarker, sum, extOrNone(ext), i+1, n, sum, ext, i+1, n, part))
	}
	return out, nil
}

// extOrNone keeps the marker's fields apart when a file has no extension.
func extOrNone(ext string) string {
	if ext == "" {
		return "-"
	}
	return ext
}

// decodeEvidence puts a file back together from the comments that hold
// it, in any order, ignoring comments about other files. It reports false
// when no comment holds it or a part is missing.
func decodeEvidence(bodies []string, sum, ext string) ([]byte, bool, error) {
	prefix := evidenceMarker + sum + " " + extOrNone(ext) + " "
	parts := map[int]string{}
	total := 0
	for _, b := range bodies {
		rest, ok := strings.CutPrefix(b, prefix)
		if !ok {
			continue
		}
		head, _, _ := strings.Cut(rest, " ")
		i, n, err := partOf(head)
		if err != nil {
			return nil, false, fmt.Errorf("evidence %.12s: %w", sum, err)
		}
		_, body, _ := strings.Cut(rest, "```text\n")
		text, _, _ := strings.Cut(body, "\n```")
		parts[i], total = text, n
	}
	if total == 0 || len(parts) != total {
		return nil, false, nil
	}
	keys := make([]int, 0, total)
	for k := range parts {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var text strings.Builder
	for _, k := range keys {
		text.WriteString(parts[k])
	}
	z, err := base64.StdEncoding.DecodeString(text.String())
	if err != nil {
		return nil, false, fmt.Errorf("evidence %.12s: %w", sum, err)
	}
	r, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return nil, false, fmt.Errorf("evidence %.12s: %w", sum, err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, false, fmt.Errorf("evidence %.12s: %w", sum, err)
	}
	return b, true, nil
}

// partOf reads "i/n".
func partOf(s string) (int, int, error) {
	a, b, ok := strings.Cut(s, "/")
	i, err1 := strconv.Atoi(a)
	n, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || i < 1 || i > n {
		return 0, 0, fmt.Errorf("bad part %q", s)
	}
	return i, n, nil
}

// issue is the evidence issue's number, opening it, closed, when create
// is set and there is none.
func (e GitHubEvidence) issue(create bool) (int, bool, error) {
	g := e.G
	out, err := g.api("GET", fmt.Sprintf("repos/%s/issues?labels=%s&state=all&per_page=1", g.Repo, evidenceLabel), nil, ".[0].number // empty")
	if err != nil {
		return 0, false, err
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		n, err := strconv.Atoi(s)
		return n, err == nil, err
	}
	if !create {
		return 0, false, nil
	}
	if err := g.ensureLabel(evidenceLabel); err != nil {
		return 0, false, err
	}
	out, err = g.api("POST", fmt.Sprintf("repos/%s/issues", g.Repo), map[string]any{
		"title":  "andon evidence",
		"body":   "Written by `andon`. Its comments hold the evidence files andon records on issues (gate passes, saved workflows), so every clone and machine can read them. Leave it closed and do not edit it.",
		"labels": []string{evidenceLabel},
	}, ".number")
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, false, err
	}
	_, err = g.api("PATCH", fmt.Sprintf("repos/%s/issues/%d", g.Repo, n), map[string]string{"state": "closed"}, "")
	return n, err == nil, err
}

// bodies lists the evidence comments for one file.
func (e GitHubEvidence) bodies(n int, sum string) ([]string, error) {
	out, err := e.G.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d/comments?per_page=100", e.G.Repo, n), "--paginate",
		"--jq", fmt.Sprintf(".[] | select(.body | startswith(%q)) | .body | @json", evidenceMarker+sum+" "))
	if err != nil {
		return nil, err
	}
	var bodies []string
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var b string
		if err := dec.Decode(&b); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("evidence comments: %w", err)
		}
		bodies = append(bodies, b)
	}
	return bodies, nil
}

// Share posts the file, unless the evidence issue already holds it.
func (e GitHubEvidence) Share(sum, ext string, b []byte) error {
	n, _, err := e.issue(true)
	if err != nil {
		return err
	}
	have, err := e.bodies(n, sum)
	if err != nil {
		return err
	}
	if _, ok, _ := decodeEvidence(have, sum, ext); ok {
		return nil
	}
	parts, err := encodeEvidence(sum, ext, b)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := e.G.api("POST", fmt.Sprintf("repos/%s/issues/%d/comments", e.G.Repo, n), map[string]string{"body": p}, ""); err != nil {
			return err
		}
	}
	return nil
}

// Fetch reads the file back from the evidence issue.
func (e GitHubEvidence) Fetch(sum, ext string) ([]byte, bool, error) {
	n, ok, err := e.issue(false)
	if err != nil || !ok {
		return nil, false, err
	}
	have, err := e.bodies(n, sum)
	if err != nil {
		return nil, false, err
	}
	return decodeEvidence(have, sum, ext)
}
