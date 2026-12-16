package tracker

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dvhthomas/andon/internal/text"
)

const statusMarker = "<!-- andon-status -->"

// Status is an issue's state in plain words, for a person reading the issue
// rather than its record: who it waits on, what the state means, the last
// move and, when it waits on the person, the command for each choice.
func Status(is Issue, w Workflow) string {
	var b strings.Builder
	b.WriteString(statusMarker + "\n")
	who := w.Next(is.State)
	switch {
	case is.State == Done:
		b.WriteString("**Done. Nothing is needed from you.**\n")
	case who == "person":
		b.WriteString("**Waiting on you.**")
		writeMeaning(&b, is, w)
		writePersonChoices(&b, is, w)
	default:
		fmt.Fprintf(&b, "**Waiting on the %s agent.** Nothing is needed from you.", who)
		writeMeaning(&b, is, w)
	}
	if n := len(is.History); n > 0 {
		e := is.History[n-1]
		fmt.Fprintf(&b, "\nLast move: %s → %s by %s, %s.\n", e.From, e.To, e.Actor, e.At.UTC().Format("2006-01-02 15:04 UTC"))
		if e.Said != "" {
			fmt.Fprintf(&b, "\nRelayed by an agent, as the person's words:\n\n%s\n", text.Fence(e.Said))
		}
	}
	b.WriteString("\n_andon rewrites this description on every change. The issue's record is the andon comments below; change it only with `andon issue move`._\n")
	return b.String()
}

func writeMeaning(b *strings.Builder, is Issue, w Workflow) {
	fmt.Fprintf(b, "\n\nState `%s`", is.State)
	if means := w.States[is.State].Means; means != "" {
		b.WriteString(": " + means)
	}
	b.WriteString(".\n")
}

// writePersonChoices lists the moves the person can make from here, each as
// the command that makes it.
func writePersonChoices(b *strings.Builder, is Issue, w Workflow) {
	if is.State == NeedsPerson {
		if n := len(is.History); n > 0 && is.History[n-1].Evidence != "" {
			fmt.Fprintf(b, "\nIt needs your decision, because:\n\n%s\n", text.Fence(is.History[n-1].Evidence))
		}
		fmt.Fprintf(b, "\nDecide what happens next and tell your agent, or run `andon issue move %d STATE --as person --reason \"...\"` to put it in any state.\n", is.ID)
		return
	}
	b.WriteString("\nYour choices; tell your agent which, or run it in your terminal:\n")
	for _, e := range w.Moves {
		if e.From != is.State {
			continue
		}
		cmd := fmt.Sprintf("andon issue move %d %s --as person", is.ID, e.To)
		switch {
		case len(e.Accepts) == 0:
		case slices.Contains(e.Accepts, ReasonEv):
			cmd += ` --reason "..."`
		default:
			cmd += " --evidence FILE"
		}
		fmt.Fprintf(b, "- `%s`\n", cmd)
	}
}
