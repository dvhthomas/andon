package tracker

import (
	"sync"
	"testing"
)

// spec: I-CONC-01
func TestConcurrentCreatesGetDistinctIDs(t *testing.T) {
	s := Local{Dir: t.TempDir()}
	const n = 40
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			if _, err := s.Create(func(id int) Issue { return Issue{Title: "x", State: "proposed"} }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	all, _ := s.All()
	if len(all) != n || all[n-1].ID != n {
		t.Fatalf("%d issues, last ID %d; want %d and %d", len(all), all[len(all)-1].ID, n, n)
	}
}

// spec: I-CONC-01
func TestConcurrentUpdatesAreNotLost(t *testing.T) {
	s := Local{Dir: t.TempDir()}
	is, _ := s.Create(func(int) Issue { return Issue{State: "proposed"} })
	const n = 40
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			_, err := s.Update(is.ID, func(cur Issue) (Issue, error) {
				cur.History = append(cur.History, Event{Note: "x"})
				return cur, nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, _ := s.Get(is.ID)
	if len(got.History) != n || got.Version != n+1 {
		t.Fatalf("history %d version %d; want %d and %d", len(got.History), got.Version, n, n+1)
	}
}

// spec: I-CONC-01
func TestTwoAgentsMakingTheSameMoveSerialize(t *testing.T) {
	s := Local{Dir: t.TempDir()}
	is, _ := s.Create(func(int) Issue { return Issue{State: "proposed"} })
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, err := s.Update(is.ID, func(cur Issue) (Issue, error) {
				next, _, err := Move(cur, Default(), "specifying", "pm", Proof{}, now)
				return next, err
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	failed := 0
	for err := range errs {
		if err != nil {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("%d of 2 identical moves failed, want exactly 1 (the second sees the first's result)", failed)
	}
}
