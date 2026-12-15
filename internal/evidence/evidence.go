// Package evidence keeps evidence files out of the repo in a content-
// addressed store: each file is saved under its sha256, and the tracker
// records the hash. The same record works whatever holds the bytes: a local
// directory in the lab; a PR attachment, CI artifact or object store when
// hosted. A recording (a 90-second video) is evidence like any other.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Store is a directory of evidence named by hash.
type Store struct{ Dir string }

// Put copies file into the store and returns its hash. Putting the same
// bytes twice is a no-op.
func (s Store) Put(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	dst := s.Path(sum, file)
	if _, err := os.Stat(dst); err == nil {
		return sum, nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, f); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return sum, os.Rename(tmp.Name(), dst)
}

// Path is where a hash is stored. The original extension is kept so a
// viewer knows a video from a log.
func (s Store) Path(sum, original string) string {
	return filepath.Join(s.Dir, sum+strings.ToLower(filepath.Ext(original)))
}

// Verify reports whether the stored bytes still match their name.
func (s Store) Verify(sum, original string) error {
	f, err := os.Open(s.Path(sum, original))
	if err != nil {
		return fmt.Errorf("evidence %.12s is missing from %s", sum, s.Dir)
	}
	defer func() { _ = f.Close() }() // read-only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("evidence %.12s has changed (now %.12s)", sum, got)
	}
	return nil
}

// PutBytes stores b under its hash, with ext as its extension.
func (s Store) PutBytes(b []byte, ext string) (string, error) {
	tmp, err := os.CreateTemp("", "evidence-*"+ext)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // the store keeps its own copy
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", werr
	}
	return s.Put(tmp.Name())
}

// Read returns the stored bytes for a hash, after checking they still
// match it.
func (s Store) Read(sum, ext string) ([]byte, error) {
	if err := s.Verify(sum, ext); err != nil {
		return nil, err
	}
	return os.ReadFile(s.Path(sum, ext))
}
