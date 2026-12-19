package tracker

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// spec: B-TRACK-05
func TestEvidenceGoesThroughCommentsAndComesBackWhole(t *testing.T) {
	small := []byte("andon-gate tree=abc dir=/x\nok\n")
	bodies, err := encodeEvidence("aaaa", ".txt", small)
	if err != nil || len(bodies) != 1 || !strings.HasPrefix(bodies[0], evidenceMarker+"aaaa .txt 1/1") {
		t.Fatalf("got %d bodies, %v", len(bodies), err)
	}
	other, _ := encodeEvidence("bbbb", ".txt", []byte("other"))
	got, ok, err := decodeEvidence(append(other, bodies...), "aaaa", ".txt")
	if err != nil || !ok || !bytes.Equal(got, small) {
		t.Fatalf("got %q %v %v", got, ok, err)
	}

	// A file too big for one comment is split, and the parts may come back
	// in any order; a missing part means the file is not there.
	big := make([]byte, 200000)
	r := rand.New(rand.NewPCG(1, 2)) // noise does not compress
	for i := range big {
		big[i] = byte(r.Uint32())
	}
	parts, _ := encodeEvidence("cccc", "", big)
	if len(parts) < 2 {
		t.Fatalf("a big file went into %d comment(s)", len(parts))
	}
	for _, p := range parts {
		if len(p) > 65536 {
			t.Fatalf("a comment is %d characters, over GitHub's limit", len(p))
		}
	}
	reversed := []string{}
	for _, part := range slices.Backward(parts) {
		reversed = append(reversed, part)
	}
	if got, ok, err := decodeEvidence(reversed, "cccc", ""); err != nil || !ok || !bytes.Equal(got, big) {
		t.Fatalf("the parts did not come back whole: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := decodeEvidence(parts[1:], "cccc", ""); ok {
		t.Fatal("a file with a part missing was taken as whole")
	}
}
