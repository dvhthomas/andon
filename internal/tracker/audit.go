package tracker

import (
	"fmt"
	"strings"
)

// Audit replays an issue's history through the graph and reports every
// event andon could not have written: a move that skips a state, an
// edge that does not exist or belongs to another role, a move without the
// evidence its edge needs, time running backwards, or a state that the
// history does not end in. It is how anyone can check, after the fact, that
// the record was made by the rules and not edited around them.
//
// Evidence is checked for presence here; that the stored bytes still match
// their hash needs the evidence store, so the caller checks that.
func Audit(is Issue, w Workflow) []string {
	var out []string
	report := func(i int, format string, args ...any) {
		out = append(out, fmt.Sprintf("#%d event %d: ", is.ID, i+1)+fmt.Sprintf(format, args...))
	}
	state, err := w.StartOf(is.Type)
	if err != nil {
		return []string{fmt.Sprintf("#%d: %v", is.ID, err)}
	}
	uses := map[string]int{}
	passes := 0
	for i, e := range is.History {
		if i > 0 && e.At.Before(is.History[i-1].At) {
			report(i, "%s is earlier than the event before it", e.At.Format("2006-01-02T15:04:05Z"))
		}
		if i == 0 && e.From == "" {
			// Created with its first event, as a spin-off is.
			if e.To != state {
				report(i, "a new %s starts in %s, not %s", is.Type, state, e.To)
			}
			continue
		}
		if e.From != state {
			report(i, "%s → %s leaves %s, but the issue was in %s", e.From, e.To, e.From, state)
		}
		if e.From == e.To {
			switch {
			case e.Actor == "andon" && e.EvidenceHash != "":
			case e.Actor == w.Next(w.BuildState) && e.From == w.BuildState && e.EvidenceHash != "":
				passes++
				if passes > w.MaxPasses {
					report(i, "build pass %d is past the cap of %d", passes, w.MaxPasses)
				}
			default:
				report(i, "%s in %s records no move and is not a build pass or a andon check", e.Actor, e.From)
			}
			state = e.To
			continue
		}
		if msg := legal(w, e, uses); msg != "" {
			report(i, "%s", msg)
		}
		if e.To == w.BuildState {
			passes = 0
		}
		state = e.To
	}
	if state != is.State {
		out = append(out, fmt.Sprintf("#%d ends in %s but its history ends in %s", is.ID, is.State, state))
	}
	return out
}

// legal says what is wrong with one move, or "" if andon could have
// made it. uses counts rework edges as they are replayed.
func legal(w Workflow, e Event, uses map[string]int) string {
	switch {
	case e.To == NeedsPerson && e.Actor == "person":
		if len(strings.Fields(e.Evidence)) < 3 {
			return "the person pulled the issue without a reason of three words or more"
		}
		return ""
	case e.From == NeedsPerson:
		if e.Actor != "person" {
			return fmt.Sprintf("only a person moves an issue out of %s, not %s", NeedsPerson, e.Actor)
		}
		return ""
	case e.To == NeedsPerson && strings.HasPrefix(e.Note, "safety exit"):
		return ""
	}
	edge, err := w.Edge(e.From, e.To)
	if err != nil {
		return err.Error()
	}
	if e.Actor == MergedActor {
		if e.To != Done || len(edge.Accepts) > 0 || e.Evidence == "" {
			return fmt.Sprintf("a merge finishes an issue, naming its pull request, from a state whose move to done needs no evidence; %s → %s is not that", e.From, e.To)
		}
		return ""
	}
	if edge.Actor != e.Actor {
		return fmt.Sprintf("%s → %s is for %s, not %s", edge.From, edge.To, edge.Actor, e.Actor)
	}
	if !recordedEvidence(edge, e) {
		var want []string
		for _, k := range edge.Accepts {
			want = append(want, needs[k])
		}
		return fmt.Sprintf("%s → %s needs %s; the record has none", edge.From, edge.To, strings.Join(want, ", or "))
	}
	if edge.Rework {
		key := edge.From + ">" + edge.To
		if uses[key]++; uses[key] > w.MaxReturns {
			return fmt.Sprintf("%s used %d times; the cap is %d", key, uses[key], w.MaxReturns)
		}
	}
	return ""
}

// recordedEvidence is accepted() for what an event keeps: files and gate
// passes leave a hash, a spec ID leaves the ID and the spec's hash, a reason
// leaves its text.
func recordedEvidence(edge Edge, e Event) bool {
	if len(edge.Accepts) == 0 {
		return true
	}
	for _, k := range edge.Accepts {
		switch k {
		case FileEv, GateEv:
			if e.EvidenceHash != "" {
				return true
			}
		case SpecEv:
			if e.Evidence != "" && e.EvidenceHash != "" {
				return true
			}
		case ReasonEv:
			if e.EvidenceHash == "" && len(strings.Fields(e.Evidence)) >= 3 {
				return true
			}
		}
	}
	return false
}
