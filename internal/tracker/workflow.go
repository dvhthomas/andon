package tracker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Two states every workflow has, with fixed names: needs-person, where work
// goes when a rule cannot settle it, and done, the end.
const (
	NeedsPerson = "needs-person"
	Done        = "done"
)

// Checks andon runs before allowing a move, when the move lists them.
const (
	CheckSpecIDsUnique = "spec-ids-unique" // the spec's IDs are not used on another open branch
	CheckBuildFinished = "build-finished"  // the last gate pass in the build state had no failures and is for this code
	CheckRed           = "red"             // the branch's tests fail at its starting point
	CheckBranchRules   = "branch-rules"    // lanes kept, spec items still proven, learned line present
	CheckIncludesMain  = "includes-main"   // the branch includes the latest main
	CheckNoOverlap     = "no-overlap"      // no branch waiting to merge changes the same files
	CheckQuestioned    = "spec-questioned" // the spec was put to the person and the challengers, and says how each item is proven
	CheckAccepted      = "accepted"        // each item has a tester's test that fails without the change
	CheckTestsKept     = "tests-kept"      // no other role changed a test the tester wrote
	CheckProven        = "proven"          // each item's own tests fail before and pass after, and it is as the person approved
	CheckPRGreen       = "pr-green"        // the branch's pull request has passed every check on this commit
)

// CheckNames are the checks a move may list, with what each does.
var CheckNames = map[string]string{
	CheckSpecIDsUnique: "the spec's IDs are not already used on another open branch",
	CheckBuildFinished: "the last gate pass recorded in the build state had no failures and is for exactly this code",
	CheckRed:           "red check: the branch's tests fail on the code at the branch's starting point",
	CheckBranchRules:   "every commit kept to its role's files, spec items proven before are still proven, and the branch has a learned line",
	CheckIncludesMain:  "the branch includes the latest main",
	CheckNoOverlap:     "no other branch waiting to merge changes the same files",
	CheckQuestioned:    "the person answered the pm's questions, each challenger's points are answered, and every item has an example and says how it is proven",
	CheckAccepted:      "every item is cited by a test the tester wrote, and its own tests fail without the change",
	CheckTestsKept:     "no role but the tester changed a test the tester wrote",
	CheckProven:        "each item's own tests fail without the change and pass with it, and the items are the ones the person approved",
	CheckPRGreen:       "the branch's pull request has passed every check on the commit checked out",
}

// State is one state of a workflow: whose turn it is, and what it means.
type State struct {
	Role  string `yaml:"role" json:"role"`
	Means string `yaml:"means" json:"means"`
	// Agent, on a person state, is the role whose turn it is when the
	// state is not in the workflow's approvals. A person state with no
	// agent is always the person's.
	Agent string `yaml:"agent,omitempty" json:"agent,omitempty"`
}

// Workflow is the graph an issue moves through. A repo keeps its own in
// andon.yaml; Default is the built-in one.
type Workflow struct {
	// Start says where a new issue of each type begins. Its keys are the
	// issue types the repo uses.
	Start map[string]string `yaml:"start" json:"start"`
	// BuildState is where gate passes are recorded and counted.
	BuildState string `yaml:"build_state" json:"build_state"`
	// MaxReturns caps how often one backward move is used on one issue.
	MaxReturns int `yaml:"max_returns" json:"max_returns"`
	// MaxPasses caps the gate passes in the build state.
	MaxPasses int `yaml:"max_passes" json:"max_passes"`
	// States maps each state to whose turn it is. needs-person and done are
	// always there and are not listed.
	States map[string]State `yaml:"states" json:"states"`
	// Moves are the allowed moves. The role whose turn it is in a move's
	// from-state makes it.
	Moves []Edge `yaml:"moves" json:"moves"`
	// Approvals are the person states where the person approves. A person
	// state that names an agent and is not listed is the agent's turn.
	Approvals []string `yaml:"approvals,omitempty" json:"approvals,omitempty"`
}

// Default is the built-in workflow.
func Default() Workflow {
	return Workflow{
		Start:      map[string]string{"feature": "proposed", "task": "proposed", "bug": "reported"},
		BuildState: "building",
		MaxReturns: 2,
		MaxPasses:  5,
		States: map[string]State{
			"proposed":    {"pm", "a new feature or task, not yet specified", ""},
			"specifying":  {"pm", "the pm is writing the spec", ""},
			"spec-review": {"person", "the spec waits for the person's approval", "pm"},
			"reported":    {"tester", "a new bug, not yet reproduced", ""},
			"reproducing": {"tester", "the tester is writing a test that shows the bug", ""},
			"cited":       {"pm", "the bug is reproduced; the pm must say which spec item it breaks", ""},
			"approved":    {"architect", "the spec is agreed; the architect can plan", ""},
			"planning":    {"architect", "the architect is deciding how to build it", ""},
			"accepting":   {"tester", "the tester writes, from the spec alone, failing tests for each item", ""},
			"building":    {"developer", "the developer is writing the code and its tests", ""},
			"verifying":   {"tester", "the tester is checking the result against the spec", ""},
			"reviewing":   {"reviewer", "the reviewer is reading the whole change", ""},
			"merge-ready": {"person", "everything passed; it can be merged", "reviewer"},
		},
		// The person approves each spec; merging is the reviewer's unless
		// a repo adds merge-ready here.
		Approvals: []string{"spec-review"},
		Moves: []Edge{
			// Feature and task: spec first, approved by the person.
			{From: "proposed", To: "specifying"},
			{From: "specifying", To: "spec-review", Accepts: ev(FileEv), Checks: []string{CheckSpecIDsUnique, CheckQuestioned}},
			{From: "spec-review", To: "approved"},
			{From: "spec-review", To: "specifying", Accepts: ev(ReasonEv), Rework: true},
			// Bug: reproduced with a failing test, then tied to the spec item it breaks.
			{From: "reported", To: "reproducing"},
			{From: "reproducing", To: "cited", Accepts: ev(FileEv)},
			{From: "cited", To: "approved", Accepts: ev(SpecEv), Checks: []string{CheckSpecIDsUnique}},
			{From: "cited", To: NeedsPerson, Accepts: ev(ReasonEv)},
			// Build.
			{From: "approved", To: "planning"},
			{From: "planning", To: "accepting", Accepts: ev(FileEv, ReasonEv)},
			// The tester's failing tests, from the spec, come before any code.
			{From: "accepting", To: "building", Accepts: ev(FileEv), Checks: []string{CheckAccepted}},
			{From: "building", To: "verifying", Accepts: ev(GateEv), Checks: []string{CheckBuildFinished, CheckRed}},
			{From: "verifying", To: "reviewing", Accepts: ev(FileEv), Checks: []string{CheckTestsKept}},
			{From: "reviewing", To: "merge-ready", Accepts: ev(GateEv), Checks: []string{CheckRed, CheckBranchRules, CheckIncludesMain, CheckNoOverlap, CheckTestsKept, CheckProven, CheckPRGreen}},
			{From: "merge-ready", To: Done},
			// Rework: back with the failing output, or the reason.
			{From: "building", To: "accepting", Accepts: ev(ReasonEv), Rework: true},
			{From: "verifying", To: "building", Accepts: ev(FileEv), Rework: true},
			{From: "reviewing", To: "building", Accepts: ev(FileEv), Rework: true},
			{From: "verifying", To: "specifying", Accepts: ev(ReasonEv), Rework: true},
			{From: "reviewing", To: "specifying", Accepts: ev(ReasonEv), Rework: true},
		},
	}.WithActors()
}

// WithActors fills each move's Actor from its from-state's role.
func (w Workflow) WithActors() Workflow {
	moves := make([]Edge, len(w.Moves))
	for i, e := range w.Moves {
		e.Actor = w.Next(e.From)
		moves[i] = e
	}
	w.Moves = moves
	return w
}

// Ready returns the workflow with actors filled in, or why it cannot work.
// roles are the roles the repo has; "person" is always one.
func (w Workflow) Ready(roles []string) (Workflow, error) {
	var bad []string
	known := func(s string) bool { _, ok := w.States[s]; return ok }
	role := func(r string) bool { return r == "person" || slices.Contains(roles, r) }
	if len(w.Start) == 0 {
		bad = append(bad, "start: no issue types; give at least one, e.g. `feature: proposed`")
	}
	for _, typ := range sortedKeys(w.Start) {
		if !known(w.Start[typ]) {
			bad = append(bad, fmt.Sprintf("start: %s starts in %q, which is not a state", typ, w.Start[typ]))
		}
	}
	if !known(w.BuildState) {
		bad = append(bad, fmt.Sprintf("build_state: %q is not a state", w.BuildState))
	}
	if w.MaxReturns < 0 || w.MaxPasses < 1 {
		bad = append(bad, "max_returns must be 0 or more, and max_passes 1 or more")
	}
	for _, name := range sortedKeys(w.States) {
		if name == NeedsPerson || name == Done {
			bad = append(bad, fmt.Sprintf("states: %s is built in; do not list it", name))
		}
		st := w.States[name]
		if !role(st.Role) {
			bad = append(bad, fmt.Sprintf("states: %s belongs to %q, which is not a role in roles", name, st.Role))
		}
		if st.Agent != "" && (st.Role != "person" || st.Agent == "person" || !role(st.Agent)) {
			bad = append(bad, fmt.Sprintf("states: %s names agent %q; only a person state names one, and it must be an agent role in roles", name, st.Agent))
		}
	}
	for _, name := range w.Approvals {
		switch st, ok := w.States[name]; {
		case !ok:
			bad = append(bad, fmt.Sprintf("approvals: %q is not a state", name))
		case st.Role != "person":
			bad = append(bad, fmt.Sprintf("approvals: %s is the %s's state; the person approves only in a person state", name, st.Role))
		}
	}
	out := map[string]bool{}
	for i, e := range w.Moves {
		where := fmt.Sprintf("moves[%d] %s → %s", i, e.From, e.To)
		if !known(e.From) {
			bad = append(bad, where+": the from-state is not in states")
		}
		if !known(e.To) && e.To != Done && e.To != NeedsPerson {
			bad = append(bad, where+": the to-state is not in states, done or needs-person")
		}
		for _, k := range e.Accepts {
			if _, ok := needs[k]; !ok {
				bad = append(bad, fmt.Sprintf("%s: unknown evidence %q (one of file, gate, reason, spec)", where, k))
			}
		}
		for _, c := range e.Checks {
			if _, ok := CheckNames[c]; !ok {
				bad = append(bad, fmt.Sprintf("%s: unknown check %q (one of %s)", where, c, strings.Join(sortedKeys(CheckNames), ", ")))
			}
			if c == CheckBuildFinished && e.From != w.BuildState {
				bad = append(bad, fmt.Sprintf("%s: %s only applies to moves out of the build state %s", where, c, w.BuildState))
			}
		}
		out[e.From] = true
	}
	for _, name := range sortedKeys(w.States) {
		if !out[name] {
			bad = append(bad, fmt.Sprintf("states: no move leaves %s, so an issue there would be stuck", name))
		}
	}
	if len(bad) > 0 {
		return w, fmt.Errorf("the workflow cannot work:\n  %s", strings.Join(bad, "\n  "))
	}
	return w.WithActors(), nil
}

// Next is whose turn it is in a state: "person" in needs-person, nobody in
// done.
func (w Workflow) Next(state string) string {
	switch state {
	case NeedsPerson:
		return "person"
	case Done:
		return ""
	}
	st := w.States[state]
	if st.Role == "person" && st.Agent != "" && !slices.Contains(w.Approvals, state) {
		return st.Agent
	}
	return st.Role
}

// Has reports whether state is one of the workflow's states.
func (w Workflow) Has(state string) bool {
	_, ok := w.States[state]
	return ok || state == NeedsPerson || state == Done
}

// StartOf is where a new issue of type typ begins.
func (w Workflow) StartOf(typ string) (string, error) {
	s, ok := w.Start[typ]
	if !ok {
		return "", fmt.Errorf("unknown issue type %q; this repo's types are %s", typ, strings.Join(sortedKeys(w.Start), ", "))
	}
	return s, nil
}

// Edge returns the move from → to, or an error naming the moves there are.
func (w Workflow) Edge(from, to string) (Edge, error) {
	var legal []string
	for _, e := range w.Moves {
		if e.From == from {
			if e.To == to {
				return e, nil
			}
			legal = append(legal, e.To)
		}
	}
	return Edge{}, fmt.Errorf("no move %s → %s; from %s the moves are %s", from, to, from, strings.Join(legal, ", "))
}

// WaitsForMerge reports whether an issue in state is finished and waiting
// for the person to merge it: a move from state goes to done.
func (w Workflow) WaitsForMerge(state string) bool {
	for _, e := range w.Moves {
		if e.From == state && e.To == Done {
			return true
		}
	}
	return false
}

// StateOrder lists the states path by path: from each start, following the
// forward moves, then any state no forward move reaches, then needs-person
// and done. It is the order the guide and init's andon.yaml use.
func (w Workflow) StateOrder() []string {
	var out []string
	var walk func(s string)
	walk = func(s string) {
		if s == NeedsPerson || s == Done || slices.Contains(out, s) {
			return
		}
		out = append(out, s)
		for _, e := range w.Moves {
			if e.From == s && !e.Rework {
				walk(e.To)
			}
		}
	}
	// Starts in the order their first move is listed, so each path reads
	// top to bottom before the next begins.
	starts := slices.Compact(slices.Sorted(maps.Values(w.Start)))
	first := func(s string) int {
		for i, e := range w.Moves {
			if e.From == s {
				return i
			}
		}
		return len(w.Moves)
	}
	slices.SortStableFunc(starts, func(a, b string) int { return first(a) - first(b) })
	for _, s := range starts {
		walk(s)
	}
	for _, s := range sortedKeys(w.States) { // states no forward move reaches
		walk(s)
	}
	return append(out, NeedsPerson, Done)
}

// Canonical is the workflow as stable bytes: the same workflow always gives
// the same bytes, so their hash identifies it.
func (w Workflow) Canonical() []byte {
	raw, _ := json.MarshalIndent(w, "", "  ") // maps are sorted; nothing here fails to marshal
	return append(raw, '\n')
}

// Hash is the workflow's fingerprint.
func (w Workflow) Hash() string {
	sum := sha256.Sum256(w.Canonical())
	return hex.EncodeToString(sum[:])
}

// Equal reports whether two workflows are the same.
func (w Workflow) Equal(o Workflow) bool { return w.Hash() == o.Hash() }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
