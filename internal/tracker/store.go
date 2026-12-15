package tracker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Local is one JSON file per issue in a directory. Many agents may use it at
// once: every write happens under a lock file, re-reads the issue first, and
// replaces the file atomically, so concurrent moves serialize instead of one
// silently overwriting the other. GitHub (github.go) is the other backend.
type Local struct{ Dir string }

func (l Local) path(id int) string { return filepath.Join(l.Dir, fmt.Sprintf("%04d.json", id)) }

// All reads every issue, by ID.
func (l Local) All() ([]Issue, error) {
	entries, err := os.ReadDir(l.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Issue
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var is Issue
		raw, err := os.ReadFile(filepath.Join(l.Dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &is); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		all = append(all, is)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	return all, nil
}

// Get reads one issue.
func (l Local) Get(id int) (Issue, error) {
	raw, err := os.ReadFile(l.path(id))
	if err != nil {
		return Issue{}, fmt.Errorf("issue #%d: %w", id, err)
	}
	var is Issue
	return is, json.Unmarshal(raw, &is)
}

// Create assigns the next ID and writes the issue fn builds, under the lock.
func (l Local) Create(fn func(id int) Issue) (Issue, error) {
	var out Issue
	err := l.locked(func() error {
		all, err := l.All()
		if err != nil {
			return err
		}
		id := 1
		if len(all) > 0 {
			id = all[len(all)-1].ID + 1
		}
		out = fn(id)
		out.ID, out.Version = id, 1
		return l.write(out)
	})
	return out, err
}

// Update re-reads issue id under the lock, applies fn, and writes the result
// if fn succeeds.
func (l Local) Update(id int, fn func(Issue) (Issue, error)) (Issue, error) {
	var out Issue
	err := l.locked(func() error {
		is, err := l.Get(id)
		if err != nil {
			return err
		}
		next, err := fn(is)
		if err != nil {
			return err
		}
		next.Version = is.Version + 1
		out = next
		return l.write(next)
	})
	return out, err
}

func (l Local) write(is Issue) error {
	raw, err := json.MarshalIndent(is, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(l.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name()) // the issue file itself is untouched
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), l.path(is.ID))
}

// lockWait bounds how long a writer waits; a lock older than lockStale was
// left by a crashed process and is taken over.
const (
	lockWait  = 10 * time.Second
	lockStale = 30 * time.Second
)

func (l Local) locked(fn func() error) (err error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	lock := filepath.Join(l.Dir, ".lock")
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_ = f.Close() // the file's existence is the lock; it holds no data
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > lockStale {
			if rmErr := os.Remove(lock); rmErr != nil && !os.IsNotExist(rmErr) {
				return fmt.Errorf("taking over a stale tracker lock: %w", rmErr)
			}
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("tracker is locked (%s); another writer has held it for %s", lock, lockWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer func() {
		// A lock left behind makes every later writer wait for it to go
		// stale, so failing to release it is an error.
		if rmErr := os.Remove(lock); rmErr != nil && err == nil {
			err = fmt.Errorf("releasing the tracker lock %s: %w", lock, rmErr)
		}
	}()
	return fn()
}
