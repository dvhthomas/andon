package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// spec: B-EV-01
func TestEvidenceIsStoredByContentAndCanBeChecked(t *testing.T) {
	src := filepath.Join(t.TempDir(), "run.mp4")
	_ = os.WriteFile(src, []byte("frames"), 0o644)
	s := Store{Dir: t.TempDir()}
	sum, err := s.Put(src)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.Put(src)
	if again != sum || !strings.HasSuffix(s.Path(sum, src), ".mp4") {
		t.Fatalf("not content-addressed: %s vs %s, path %s", sum, again, s.Path(sum, src))
	}
	if err := s.Verify(sum, src); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(s.Path(sum, src), []byte("edited"), 0o644)
	if err := s.Verify(sum, src); err == nil {
		t.Fatal("tampered evidence verified")
	}
}

// spec: B-WORKFLOW-02
func TestBytesComeBackOnlyWhileTheyMatchTheirHash(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	sum, err := s.PutBytes([]byte("workflow v1\n"), ".json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Read(sum, ".json")
	if err != nil || string(got) != "workflow v1\n" {
		t.Fatalf("read back %q, %v", got, err)
	}
	if err := os.WriteFile(s.Path(sum, ".json"), []byte("workflow v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(sum, ".json"); err == nil {
		t.Fatal("changed bytes were returned")
	}
}

// shelf is a remote copy of the store, as another machine sees it.
type shelf map[string][]byte

func (r shelf) Share(sum, ext string, b []byte) error {
	r[sum+ext] = append([]byte{}, b...)
	return nil
}

func (r shelf) Fetch(sum, ext string) ([]byte, bool, error) {
	b, ok := r[sum+ext]
	return b, ok, nil
}

// spec: B-TRACK-05
func TestEvidenceSavedOnOneMachineIsReadOnAnother(t *testing.T) {
	remote := shelf{}
	here := Store{Dir: t.TempDir(), Remote: remote}
	sum, err := here.PutBytes([]byte("workflow v1\n"), ".json")
	if err != nil {
		t.Fatal(err)
	}
	there := Store{Dir: t.TempDir(), Remote: remote}
	got, err := there.Read(sum, ".json")
	if err != nil || string(got) != "workflow v1\n" {
		t.Fatalf("another machine could not read it: %q %v", got, err)
	}
	if _, err := os.Stat(there.Path(sum, ".json")); err != nil {
		t.Fatal("the fetched file was not kept in the folder")
	}

	remote[sum+".json"] = []byte("workflow v2\n")
	elsewhere := Store{Dir: t.TempDir(), Remote: remote}
	if err := elsewhere.Verify(sum, ".json"); err == nil {
		t.Fatal("a remote copy whose bytes do not match the hash was accepted")
	}
}
