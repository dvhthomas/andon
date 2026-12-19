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

// Store is a directory of evidence named by hash, and optionally a remote
// copy that other machines share.
type Store struct {
	Dir    string
	Remote Remote
}

// Remote is a copy of the store other clones and machines can reach, such
// as comments on the GitHub tracker. Fetch reports false when it holds no
// such file.
type Remote interface {
	Share(sum, ext string, b []byte) error
	Fetch(sum, ext string) ([]byte, bool, error)
}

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
	_, statErr := os.Stat(dst)
	// Shared even when the folder has it already: it may predate sharing.
	// Share does nothing when the remote holds it.
	if s.Remote != nil {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		b, err := io.ReadAll(f)
		if err != nil {
			return "", err
		}
		if err := s.Remote.Share(sum, ext(file), b); err != nil {
			return "", fmt.Errorf("sharing evidence %.12s: %w", sum, err)
		}
	}
	if statErr == nil {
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
	return filepath.Join(s.Dir, sum+ext(original))
}

// ext is the extension a file is stored under.
func ext(original string) string { return strings.ToLower(filepath.Ext(original)) }

// fetch copies a file missing from the folder from the remote, when it has
// one whose bytes match the hash.
func (s Store) fetch(sum, original string) error {
	b, ok, err := s.Remote.Fetch(sum, ext(original))
	if err != nil {
		return fmt.Errorf("evidence %.12s is missing from %s, and fetching it failed: %w", sum, s.Dir, err)
	}
	if !ok {
		return fmt.Errorf("evidence %.12s is missing from %s and from the shared copy", sum, s.Dir)
	}
	h := sha256.Sum256(b)
	if got := hex.EncodeToString(h[:]); got != sum {
		return fmt.Errorf("evidence %.12s: the shared copy has changed (now %.12s)", sum, got)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.Path(sum, original), b, 0o644)
}

// Verify reports whether the stored bytes still match their name.
func (s Store) Verify(sum, original string) error {
	f, err := os.Open(s.Path(sum, original))
	if err != nil && s.Remote != nil {
		if ferr := s.fetch(sum, original); ferr != nil {
			return ferr
		}
		f, err = os.Open(s.Path(sum, original))
	}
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

// ShareAll shares every file in the folder, for files stored before the
// store had a remote, and reports how many it went through.
func (s Store) ShareAll() (int, error) {
	if s.Remote == nil {
		return 0, fmt.Errorf("%s has no shared copy to send its files to", s.Dir)
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := s.Put(filepath.Join(s.Dir, e.Name())); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
