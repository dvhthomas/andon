// Package tracker is the workflow: issues move through a directed graph of
// states, one legal edge at a time, and each edge needs evidence.
//
// The graph is data (Edges). Rework edges send work back and are capped; the
// build passes are capped and must make progress; past a cap the issue goes
// to a person. Nothing here polls: a move is the event that starts the next
// role.
package tracker

import (
	"fmt"
	"github.com/dvhthomas/andon/internal/text"
	"slices"
	"strings"
	"time"
)

// Evidence kinds an edge can accept. An edge lists the kinds it accepts.
const (
	FileEv   = "file"   // a non-empty file: a spec, a plan, a test report
	GateEv   = "gate"   // a gate pass recorded for the repo's current tree
	ReasonEv = "reason" // a sentence of at least three words
	SpecEv   = "spec"   // a spec ID that exists in the repo's standing spec
)

// Edge is one legal move.
type Edge struct {
	From    string   `yaml:"from" json:"from"`
	To      string   `yaml:"to" json:"to"`
	Accepts []string `yaml:"evidence,omitempty,flow" json:"evidence,omitempty"` // evidence kinds, any one of which will do; empty: none needed
	Rework  bool     `yaml:"rework,omitempty" json:"rework,omitempty"`          // sends work back; counted and capped
	Checks  []string `yaml:"checks,omitempty,flow" json:"checks,omitempty"`     // checks andon runs before allowing the move
	Actor   string   `yaml:"-" json:"-"`                                        // the role whose turn it is in From
}

func ev(kinds ...string) []string { return kinds }

// Event is one move in an issue's history.
type Event struct {
	From, To, Actor string
	Evidence        string `json:",omitempty"` // name of the evidence file, the spec ID, or the reason
	EvidenceHash    string `json:",omitempty"` // sha256; the file is in the evidence store under this name
	Note            string `json:",omitempty"`
	ActedFor        string `json:",omitempty"` // set when an agent made a person move; the stated reason
	Said            string `json:",omitempty"` // a person move relayed by an agent: a fingerprint of the person's words (older records: the words)
	Decision        string `json:",omitempty"` // an answer's decision, in neutral words (B-SPECQ-02)
	Approved        string `json:",omitempty"` // a person move confirmed by their comment on GitHub: Approval.Record
	Prompted        string `json:",omitempty"` // a person move confirmed in the harness's permission prompt: how
	At              time.Time
}

// Issue is one unit of work.
type Issue struct {
	ID        int
	Title     string
	Type      string // feature | bug | task
	Repo      string
	Dir       string `json:",omitempty"` // the repo's main checkout
	Branch    string `json:",omitempty"` // set when building starts
	CreatedBy string `json:",omitempty"`
	State     string
	Parent    int   `json:",omitempty"`
	BlockedBy []int `json:",omitempty"`
	History   []Event
	Returns   map[string]int `json:",omitempty"` // per rework edge

	// Build passes since building was entered. Each pass is one gate run on
	// one committed tree.
	Passes       int    `json:",omitempty"`
	LastFailures int    `json:",omitempty"`
	LastPassTree string `json:",omitempty"`

	// Workflow is the fingerprint of the workflow this issue follows, a copy
	// of which is in the evidence store. Empty: the built-in workflow.
	Workflow string `json:",omitempty"`

	Version int // bumped on every write; see Local.Update
}

// Proof is evidence the caller has already gathered and verified.
type Proof struct {
	Kind     string
	Ref      string // file name, spec ID, or reason text
	Hash     string
	Tree     string // for a gate pass: the tree it proves
	ActedFor string // for a person move made by an agent: why
	Said     string // for a person move relayed by an agent: the person's words
	Approved string // for a person move confirmed by their GitHub comment: Approval.Record
	Prompted string // for a person move confirmed in the harness's permission prompt
}

// TotalReturns is how often the issue has been sent back.
func (is Issue) TotalReturns() int {
	n := 0
	for _, v := range is.Returns {
		n += v
	}
	return n
}

// Move applies one edge. It returns the updated issue and a note when an exit
// fired instead of the requested move.
func Move(is Issue, w Workflow, to, actor string, p Proof, now time.Time) (Issue, string, error) {
	if to == is.State {
		return is, "", fmt.Errorf("#%d is already in %s", is.ID, to)
	}
	if actor == MergedActor {
		return moveByMerge(is, w, to, p, now)
	}
	if is.State == NeedsPerson {
		if actor != "person" {
			return is, "", fmt.Errorf("#%d needs a person; %s cannot move it", is.ID, actor)
		}
		if !w.Has(to) {
			return is, "", fmt.Errorf("unknown state %q", to)
		}
		if !accepted(ReasonEv, p) {
			return is, "", fmt.Errorf("taking #%d out of %s needs %s, so the history says why", is.ID, NeedsPerson, needs[ReasonEv])
		}
		return record(enter(is, w, to), to, actor, p, "", now), "", nil
	}
	if actor == "person" && to == NeedsPerson && is.State != Done {
		// The person can stop any open issue, from any state, and say why.
		if !accepted(ReasonEv, p) {
			return is, "", fmt.Errorf("pulling #%d to %s needs %s", is.ID, NeedsPerson, needs[ReasonEv])
		}
		return record(is, NeedsPerson, actor, p, "pulled by the person", now), "", nil
	}
	e, err := w.Edge(is.State, to)
	if err != nil {
		return is, "", err
	}
	if e.Actor != actor && (actor != "person" || w.States[e.From].Role != "person") {
		// The person may still make a move from a person state whose
		// approval the repo turned off.
		return is, "", fmt.Errorf("%s → %s is for %s, not %s", e.From, e.To, e.Actor, actor)
	}
	if err := satisfies(e, p); err != nil {
		return is, "", err
	}
	if slices.Contains(e.Checks, CheckBuildFinished) {
		if err := buildFinished(is, p); err != nil {
			return is, "", err
		}
	}
	if e.Rework {
		key := e.From + ">" + e.To
		if is.Returns[key] >= w.MaxReturns {
			note := fmt.Sprintf("safety exit: %s used %d times; a person decides", key, w.MaxReturns)
			return record(is, NeedsPerson, actor, p, note, now), note, nil
		}
		if is.Returns == nil {
			is.Returns = map[string]int{}
		}
		is.Returns[key]++
	}
	return record(enter(is, w, to), to, actor, p, "", now), "", nil
}

// enter resets the pass count on every way into the build state, so the
// move and the audit's replay agree.
func enter(is Issue, w Workflow, to string) Issue {
	if to == w.BuildState {
		is.Passes, is.LastFailures, is.LastPassTree = 0, 0, ""
	}
	return is
}

// buildFinished: building ends only on the developer's own last pass, which
// had no failures and is the tree the gate evidence proves.
func buildFinished(is Issue, p Proof) error {
	switch {
	case is.Passes == 0:
		return fmt.Errorf("#%d has no recorded build pass; run `andon gate --issue %d --as developer`", is.ID, is.ID)
	case is.LastFailures > 0:
		return fmt.Errorf("#%d's last pass had %d failures", is.ID, is.LastFailures)
	case p.Tree != is.LastPassTree:
		return fmt.Errorf("gate evidence is for tree %.10s, the last recorded pass was %.10s", p.Tree, is.LastPassTree)
	}
	return nil
}

// Pass records one build pass: a gate run on tree with this many failures.
// When the failures are counted case by case (counted), a pass must fail
// less than the one before; the first pass sets the starting count. Either
// way it exits to a person past the cap.
func Pass(is Issue, w Workflow, actor, tree string, failures int, counted bool, p Proof, now time.Time) (Issue, string, error) {
	if is.State != w.BuildState || actor != w.Next(w.BuildState) {
		return is, "", fmt.Errorf("a pass is a %s step in %s; #%d is %s", w.Next(w.BuildState), w.BuildState, is.ID, is.State)
	}
	var note string
	switch {
	case is.Passes > 0 && tree == is.LastPassTree:
		return is, "", fmt.Errorf("tree %.10s was already recorded as pass %d; commit a change first", tree, is.Passes)
	case counted && is.Passes > 0 && failures > 0 && failures >= is.LastFailures:
		note = fmt.Sprintf("safety exit: pass %d has %d failures, pass %d had %d; no progress", is.Passes+1, failures, is.Passes, is.LastFailures)
	case is.Passes+1 > w.MaxPasses:
		note = fmt.Sprintf("safety exit: %d passes without finishing", w.MaxPasses)
	}
	if note != "" {
		return record(is, NeedsPerson, actor, p, note, now), note, nil
	}
	is.Passes++
	is.LastFailures, is.LastPassTree = failures, tree
	msg := fmt.Sprintf("pass %d of %d: %d failures", is.Passes, w.MaxPasses, failures)
	is.History = append(is.History, Event{From: is.State, To: is.State, Actor: actor, Evidence: p.Ref, EvidenceHash: p.Hash, Note: msg, At: now})
	return is, "", nil
}

func record(is Issue, to, actor string, p Proof, note string, now time.Time) Issue {
	is.History = append(is.History, Event{From: is.State, To: to, Actor: actor, Evidence: p.Ref, EvidenceHash: p.Hash, Note: note, ActedFor: p.ActedFor, Said: fingerprint(p.Said), Approved: p.Approved, Prompted: p.Prompted, At: now})
	is.State = to
	return is
}

var needs = map[string]string{
	FileEv:   "a non-empty evidence file (--evidence FILE)",
	GateEv:   "a gate pass for the current tree (--evidence FILE from `andon gate --out FILE`)",
	ReasonEv: "a reason of at least three words (--reason TEXT)",
	SpecEv:   "a spec ID present in the repo's standing spec (--spec ID)",
}

// Describe says in words what an evidence kind is and how to supply it.
func Describe(kind string) string { return needs[kind] }

func satisfies(e Edge, p Proof) error {
	if len(e.Accepts) == 0 {
		return nil
	}
	var want []string
	for _, kind := range e.Accepts {
		if accepted(kind, p) {
			return nil
		}
		want = append(want, needs[kind])
	}
	return fmt.Errorf("%s → %s needs %s", e.From, e.To, strings.Join(want, ", or "))
}

func accepted(kind string, p Proof) bool {
	switch kind {
	case ReasonEv:
		return p.Kind == ReasonEv && len(strings.Fields(p.Ref)) >= 3
	case FileEv:
		return (p.Kind == FileEv || p.Kind == GateEv) && p.Hash != ""
	case GateEv:
		return p.Kind == GateEv && p.Hash != "" && p.Tree != ""
	case SpecEv:
		return p.Kind == SpecEv && p.Ref != "" && p.Hash != ""
	}
	return false
}

// LearnedNoneRefused refuses `Learned: none` on an issue that was sent
// back: the return taught something, so the branch must say what.
func LearnedNoneRefused(is Issue, declaredNoneOnly bool) error {
	if declaredNoneOnly && is.TotalReturns() > 0 {
		return fmt.Errorf("#%d was sent back %d time(s); a return is a miss someone can learn from, so `Learned: none` is not accepted. Record what the return taught and name it in a `Learned:` trailer: if it is a rule the product must follow, a spec item proven by a test (Learned: <ID>); otherwise a note, decision or runbook (docs/knowledge, docs/adr or docs/ops)", is.ID, is.TotalReturns())
	}
	return nil
}

// Ready lists open issues whose blockers are all done, by who acts next.
func Ready(all []Issue, workflowOf func(Issue) Workflow) map[string][]Issue {
	done := map[int]bool{}
	for _, is := range all {
		done[is.ID] = is.State == Done
	}
	out := map[string][]Issue{}
	for _, is := range all {
		if is.State == Done {
			continue
		}
		blocked := false
		for _, b := range is.BlockedBy {
			if !done[b] {
				blocked = true
			}
		}
		if !blocked {
			actor := workflowOf(is).Next(is.State)
			out[actor] = append(out[actor], is)
		}
	}
	return out
}

// Overlaps compares the files this issue's branch changes with the files
// other open issues' branches change. Overlap with work waiting for a merge
// blocks: merge that first and rebase. Overlap with work still in progress
// is a warning: two branches are editing the same files.
func Overlaps(self Issue, mine []string, others []Issue, theirs map[int][]string, waitsForMerge func(Issue) bool) (blocking, warnings []string) {
	set := map[string]bool{}
	for _, f := range mine {
		set[f] = true
	}
	for _, o := range others {
		if o.ID == self.ID || o.Repo != self.Repo || o.State == Done {
			continue
		}
		var shared []string
		for _, f := range theirs[o.ID] {
			if set[f] {
				shared = append(shared, f)
			}
		}
		if len(shared) == 0 {
			continue
		}
		msg := fmt.Sprintf("#%d (%s, branch %s) also changes %s", o.ID, o.State, o.Branch, strings.Join(shared, ", "))
		if waitsForMerge(o) {
			blocking = append(blocking, msg+"; it merges first, then rebase on it")
		} else {
			warnings = append(warnings, msg)
		}
	}
	return blocking, warnings
}

// fingerprint keeps relayed words off the record (I-PERSON-06).
func fingerprint(said string) string {
	if said == "" {
		return ""
	}
	return text.Fingerprint(said)
}
