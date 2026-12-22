package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/escapes"
	itemproof "github.com/dvhthomas/andon/internal/proof"
	"github.com/dvhthomas/andon/internal/red"
	"github.com/dvhthomas/andon/internal/text"
	"github.com/dvhthomas/andon/internal/trace"
	"github.com/dvhthomas/andon/internal/tracker"
)

var specIDOnly = regexp.MustCompile(`^[BI]-[A-Z0-9]+-\d{2}$`)

// answerNote is how an answer is written on its event: "answer: Q" or
// "answer to tester-2: Q".
var answerNote = regexp.MustCompile(`^answer(?: to ([A-Za-z0-9_-]+-\d+))?: (.*)$`)

// answers lists the person's answers recorded on the issue.
func answers(is tracker.Issue) []itemproof.Answer {
	var out []itemproof.Answer
	for _, e := range is.History {
		m := answerNote.FindStringSubmatch(e.Note)
		if m == nil || e.Actor != "andon" || e.Said == "" {
			continue
		}
		decision := e.Decision
		if decision == "" && !strings.HasPrefix(e.Said, "sha256:") {
			decision = e.Said // recorded before decisions were: the words stand in
		}
		out = append(out, itemproof.Answer{Question: m[2], Decision: decision, Point: m[1]})
	}
	return out
}

type answerOpts struct{ question, decision, point, said, comment string }

func (o *answerOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.question, "question", "", "Required. The `QUESTION` you asked the person, in one line, worded as you asked it in your conversation.")
	fs.StringVar(&o.decision, "decision", "", "Required. The `DECISION` the answer makes, in one line: the behaviour, the decision or the future state, in your own neutral words. Never name or quote the person; their words are kept only as a fingerprint.")
	fs.StringVar(&o.point, "point", "", "The challenger `POINT` this answer settles, e.g. tester-2, when a challenger marked that point (ask) for the person.")
	fs.StringVar(&o.said, "said", "", "The person's own `WORDS`, exactly as they answered you, or - to read them from standard input. Only with person_confirm: agent. Never answer for them.")
	fs.StringVar(&o.comment, "comment", "", "The person's `COMMENT` on this GitHub issue that answers the question, as its ID or URL. Only by andon.yaml's person_github.")
}

type answerReader interface {
	AnswerComment(issue int, id int64, person string) (tracker.Approval, string, error)
}

// issueAnswer records one answer the person gave to the pm's question
// (B-SPECQ-02).
func issueAnswer(s tracker.Backend, args []string) error {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		return callErr("issue answer", "usage: andon issue answer N --question TEXT --decision TEXT (--said WORDS | --comment COMMENT): the number comes first")
	}
	id, err := issueNumber(args[0])
	if err != nil {
		return err
	}
	var o answerOpts
	fs, err := parseFlags("issue answer", o.define, args[1:])
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return callErr("issue answer", "unexpected %q; quote the question as one argument", fs.Args())
	}
	if o.question, err = text.Clean("--question", o.question, text.MaxTitle, true); err != nil {
		return callErr("issue answer", "--question is required: %v", err)
	}
	if o.decision, err = text.Clean("--decision", o.decision, text.MaxWords, true); err != nil {
		return callErr("issue answer", "--decision is required, one line saying what was decided: %v", err)
	}
	if (o.said == "") == (o.comment == "") {
		return callErr("issue answer", "give one of --said (the person's words, relayed) and --comment (their comment on the issue)")
	}
	if o.point != "" && !regexp.MustCompile(`^[a-z][a-z0-9_-]*-\d+$`).MatchString(o.point) {
		return callErr("issue answer", "--point %q is not a challenger point such as tester-2", o.point)
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	is, err := s.Get(id)
	if err != nil {
		return err
	}
	if is.State == tracker.Done {
		return fmt.Errorf("#%d is done; an answer now changes nothing", id)
	}
	var words, via string
	switch {
	case o.said != "":
		if cfg.Confirm() != "agent" {
			return fmt.Errorf("this repo's andon.yaml has person_confirm: %s, so relayed words (--said) cannot stand for the person's answer; they answer on the issue (--comment) instead", cfg.Confirm())
		}
		if words, err = freeText("--said", o.said); err != nil {
			return err
		}
		via = "relayed by an agent"
	default:
		if cfg.PersonGitHub == "" {
			return fmt.Errorf("this repo's andon.yaml names no person_github, so andon cannot tell the person's comment from anyone else's")
		}
		r, ok := s.(answerReader)
		if !ok {
			return fmt.Errorf("--comment reads the person's comment on a GitHub issue, and this tracker is not GitHub Issues")
		}
		cid, err := commentID(o.comment)
		if err != nil {
			return err
		}
		a, body, err := r.AnswerComment(id, cid, cfg.PersonGitHub)
		if err != nil {
			return err
		}
		words, via = body, a.Record()
	}
	said := text.Fingerprint(words)
	rec, _ := json.MarshalIndent(map[string]string{"question": o.question, "decision": o.decision, "point": o.point, "words": said, "via": via}, "", "  ")
	sum, err := evStore().PutBytes(rec, ".json")
	if err != nil {
		return err
	}
	note := "answer: " + o.question
	if o.point != "" {
		note = "answer to " + o.point + ": " + o.question
	}
	ev := tracker.Event{Actor: "andon", Evidence: "answer.json", EvidenceHash: sum, Note: note, Said: said, Decision: o.decision, At: time.Now().UTC()}
	if via != "relayed by an agent" {
		ev.Approved = via
	}
	is, err = s.Update(id, func(is tracker.Issue) (tracker.Issue, error) {
		ev.From, ev.To = is.State, is.State
		is.History = append(is.History, ev)
		return is, nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("recorded the person's answer on #%d (%d so far)\n", id, len(answers(is)))
	return nil
}

// questioned is the spec-questioned check (B-SPECQ-01): the spec handed over
// for review, read from the evidence store as the person will see it.
func questioned(cfg config.Config, is tracker.Issue, p tracker.Proof) error {
	if p.Hash == "" {
		return fmt.Errorf("the spec check reads the spec handed over with --evidence; give the spec file")
	}
	doc, err := evStore().Read(p.Hash, strings.ToLower(filepath.Ext(p.Ref)))
	if err != nil {
		return err
	}
	headFS, err := branch.OpenRev(".", "HEAD")
	if err != nil {
		return err
	}
	files, _ := headFS.Files()
	specFile := ""
	for _, f := range files {
		if path.Base(f) != p.Ref {
			continue
		}
		if b, err := gitShow("HEAD", f); err == nil && hashOf(b) == p.Hash {
			specFile = f
			break
		}
	}
	if specFile == "" {
		return fmt.Errorf("the spec handed over (%s) is not committed on this branch as it is; commit it (as pm) and hand over the committed file", p.Ref)
	}
	mb := branch.ForkPoint(".", "HEAD", cfg.Main)
	commits, err := branch.Read(".", mb)
	if err != nil {
		return err
	}
	in := itemproof.SpecInput{
		Doc: string(doc), Challenges: map[string]string{}, ByOwnRole: map[string]bool{},
		Challengers: cfg.ChallengerRoles(), Answers: answers(is), MinQuestions: cfg.Questions(), Person: cfg.PersonGitHub,
		Standing: map[string]bool{}, Cited: map[string]bool{},
	}
	for _, role := range in.Challengers {
		f := path.Join(path.Dir(specFile), "challenges", role+".md")
		body, err := gitOut(".", "show", "HEAD:"+f)
		if err != nil {
			continue
		}
		in.Challenges[role] = body
		in.ByOwnRole[role] = lastRole(commits, f) == role
	}
	tr, _ := check.TraceSpec(headFS, cfg, files)
	for _, id := range tr.IDs {
		in.Standing[id] = true
		in.Cited[id] = len(tr.CitedBy[id]) > 0
	}
	if probs := itemproof.Readiness(in); len(probs) > 0 {
		return fmt.Errorf("the spec is not ready for the person:\n  %s", strings.Join(probs, "\n  "))
	}
	return nil
}

// gitShow is a file's exact bytes at a revision.
func gitShow(rev, f string) ([]byte, error) {
	cmd := exec.Command("git", "show", rev+":"+f)
	return trace.Output(cmd)
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// lastRole is the role of the last commit that touched f.
func lastRole(commits []branch.Commit, f string) string {
	role := ""
	for _, c := range commits {
		if slices.Contains(c.Files, f) && len(c.Trailers["Role"]) > 0 {
			role = c.Trailers["Role"][0]
		}
	}
	return role
}

// testsKept is the tests-kept check (B-ACCEPT-02).
func testsKept(cfg config.Config) error {
	mb := branch.ForkPoint(".", "HEAD", cfg.Main)
	commits, err := branch.Read(".", mb)
	if err != nil {
		return err
	}
	if probs := branch.TestsKept(cfg, commits); len(probs) > 0 {
		for _, p := range probs {
			fmt.Println(p)
		}
		return fmt.Errorf("a role other than the tester changed the tester's tests")
	}
	return nil
}

// approvedItems are the items of the spec the person was looking at when
// they last approved, and whether they approved at all (B-PROOF-02).
func approvedItems(is tracker.Issue, w tracker.Workflow) ([]itemproof.Item, bool, error) {
	last := -1
	for i, e := range is.History {
		if e.Actor == "person" && slices.Contains(w.Approvals, e.From) && e.To != tracker.NeedsPerson && e.To != tracker.Done {
			last = i
		}
	}
	if last < 0 {
		return nil, false, nil
	}
	from := is.History[last].From
	for j := last - 1; j >= 0; j-- {
		e := is.History[j]
		if e.To != from || e.From == from {
			continue
		}
		if e.EvidenceHash == "" {
			return nil, true, nil
		}
		b, err := evStore().Read(e.EvidenceHash, strings.ToLower(filepath.Ext(e.Evidence)))
		if err != nil {
			return nil, true, fmt.Errorf("reading the spec the person approved (%s): %w", e.Evidence, err)
		}
		return itemproof.Items(string(b)), true, nil
	}
	return nil, true, nil
}

// proveBranch runs the per-item proof for the branch checked out here. With
// an issue, its items include the item a bug was cited to and the approved
// spec's items.
func proveBranch(cfg config.Config, is *tracker.Issue, w tracker.Workflow, after bool) (itemproof.Report, error) {
	mb := branch.ForkPoint(".", "HEAD", cfg.Main)
	if mb == "" {
		return itemproof.Report{}, fmt.Errorf("the proof needs where this branch left %s, and git finds no common commit", cfg.Main)
	}
	head, err := gitOut(".", "rev-parse", "HEAD")
	if err != nil {
		return itemproof.Report{}, err
	}
	commits, err := branch.Read(".", mb)
	if err != nil {
		return itemproof.Report{}, err
	}
	baseSpec, _ := gitOut(".", "show", mb+":"+cfg.Spec)
	headSpec, _ := gitOut(".", "show", "HEAD:"+cfg.Spec)
	headItems := itemproof.Items(headSpec)
	items := itemproof.Changed(itemproof.Items(baseSpec), headItems)
	in := itemproof.Input{Base: mb, Head: head, Rules: cfg.Prove}
	if is != nil {
		for _, e := range is.History {
			if !specIDOnly.MatchString(e.Evidence) || slices.ContainsFunc(items, func(it itemproof.Item) bool { return it.ID == e.Evidence }) {
				continue
			}
			if i := slices.IndexFunc(headItems, func(it itemproof.Item) bool { return it.ID == e.Evidence }); i >= 0 {
				items = append(items, headItems[i])
			}
		}
		if in.Approved, in.HaveApproval, err = approvedItems(*is, w); err != nil {
			return itemproof.Report{}, err
		}
	}
	headFS, err := branch.OpenRev(".", "HEAD")
	if err != nil {
		return itemproof.Report{}, err
	}
	files, _ := headFS.Files()
	tr, _ := check.TraceSpec(headFS, cfg, files)
	in.Items, in.CitedBy = items, tr.CitedBy
	in.FromTester = branch.TesterFiles(cfg, commits)
	in.Overlay = branch.TestFiles(cfg, commits)
	in.RunAt = func(rev string, overlay, cmds []string) (bool, string, error) {
		r, err := red.RunAt(".", rev, overlay, cmds)
		return r.Failed, r.Output, err
	}
	if len(cfg.Prove) == 0 && len(items)+len(in.Approved) > 0 {
		return itemproof.Report{}, fmt.Errorf("andon.yaml has no prove rules, so andon cannot run one item's tests on their own; the person adds them, e.g. prove: [{tests: [\"**/*_test.go\"], run: \"go test {dirs}\"}]")
	}
	return itemproof.Run(in, after)
}

type issueCommenter interface {
	Comment(issue int, body string) error
}

// proveIssue runs the proof a move asks for, and returns the event that
// records it and the table to show. after: the full proof (proven); without
// it, acceptance (accepted).
func proveIssue(cfg config.Config, is tracker.Issue, w tracker.Workflow, after bool) (tracker.Event, string, error) {
	r, err := proveBranch(cfg, &is, w, after)
	if err != nil {
		return tracker.Event{}, "", err
	}
	md := r.Markdown()
	fmt.Print(md)
	if probs := r.Problems(after); len(probs) > 0 {
		return tracker.Event{}, md, fmt.Errorf("the proof does not hold:\n  %s", strings.Join(probs, "\n  "))
	}
	sum, err := evStore().PutBytes([]byte(md), ".md")
	if err != nil {
		return tracker.Event{}, md, err
	}
	return tracker.Event{From: is.State, To: is.State, Actor: "andon", Evidence: "proof.md", EvidenceHash: sum, Note: r.Summary(), At: time.Now().UTC()}, md, nil
}

// postProof shows the proof where the person looks: on a GitHub issue, a
// comment. Best effort: the proof is already in the record.
func postProof(s tracker.Backend, id int, md string) {
	if c, ok := s.(issueCommenter); ok && md != "" {
		if err := c.Comment(id, "### andon proof\n\n"+md); err != nil {
			fmt.Fprintf(os.Stderr, "the proof is recorded, but posting it on #%d failed: %v\n", id, err)
		}
	}
}

type proofOpts struct{ issue string }

func (o *proofOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.issue, "issue", "", "The issue `N` this branch builds, to add the item a bug was cited to and compare the items with the spec the person approved.")
}

// cmdProof runs the per-item proof for this branch and prints its table,
// without moving anything (B-PROOF-03).
func cmdProof(args []string) error {
	var o proofOpts
	if _, err := parseFlags("proof", o.define, args); err != nil {
		return err
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	var is *tracker.Issue
	w := cfg.Flow()
	if o.issue != "" {
		id, err := issueNumber(o.issue)
		if err != nil {
			return err
		}
		s, err := store()
		if err != nil {
			return err
		}
		got, err := s.Get(id)
		if err != nil {
			return err
		}
		if w, err = workflowOf(got); err != nil {
			return err
		}
		is = &got
	}
	r, err := proveBranch(cfg, is, w, true)
	if err != nil {
		return err
	}
	fmt.Print(r.Markdown())
	if probs := r.Problems(true); len(probs) > 0 {
		return fmt.Errorf("%d of %d items proven", r.Proven(), len(r.Items)+len(r.Missing))
	}
	return nil
}

type escapesOpts struct {
	since  string
	window time.Duration
}

func (o *escapesOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.since, "since", "14d", "How far back to look: a `PERIOD` in days (14d) or a Go duration (72h), or a date (2026-12-01).")
	fs.DurationVar(&o.window, "window", 48*time.Hour, "How fresh a change must be for a rewrite of its lines to count, as a Go `DURATION`.")
}

// cmdEscapes reports rework of fresh code on the main branch (B-ESCAPE-01).
func cmdEscapes(args []string) error {
	var o escapesOpts
	if _, err := parseFlags("escapes", o.define, args); err != nil {
		return err
	}
	since, err := parseSince(o.since, time.Now().UTC())
	if err != nil {
		return callErr("escapes", "%v", err)
	}
	main := "main"
	if cfg, err := config.Load("."); err == nil {
		main = cfg.Main
	}
	r, err := escapes.Find(".", main, since, o.window)
	if err != nil {
		return err
	}
	fmt.Print(r.Text())
	return nil
}

func parseSince(v string, now time.Time) (time.Time, error) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err == nil && n > 0 {
			return now.Add(-time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: give days (14d), a duration (72h) or a date (2026-12-01)", v)
}

// maxPostedSpec is the most of a spec andon posts on an issue; GitHub
// refuses a comment much past 65,536 characters.
const maxPostedSpec = 60000

// postForApproval posts the file a move into an approval state hands over
// on the issue, so the person reads what they approve where they approve it
// (B-SPECQ-03). Best effort: the move is already recorded.
func postForApproval(s tracker.Backend, id int, to, branch string, p tracker.Proof, w tracker.Workflow) {
	c, ok := s.(issueCommenter)
	if !ok || p.Kind != tracker.FileEv || !slices.Contains(w.Approvals, to) {
		return
	}
	data, err := os.ReadFile(p.Ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "the move is recorded, but reading %s to post it on #%d failed: %v\n", p.Ref, id, err)
		return
	}
	if err := c.Comment(id, reviewComment(p.Ref, branch, string(data))); err != nil {
		fmt.Fprintf(os.Stderr, "the move is recorded, but posting %s on #%d failed: %v\n", p.Ref, id, err)
	}
}

// reviewComment is the comment that puts a spec in front of the person.
func reviewComment(file, branch, text string) string {
	var b strings.Builder
	b.WriteString("### Spec for review\n\n")
	fmt.Fprintf(&b, "`%s`", file)
	if branch != "" && branch != "HEAD" {
		fmt.Fprintf(&b, " on branch `%s`", branch)
	}
	b.WriteString(". Comment `/approve` to approve it, or `/revise <what to change>` to send it back.\n\n")
	if len(text) > maxPostedSpec {
		text = text[:maxPostedSpec]
		fmt.Fprintf(&b, "_The spec is cut at %d characters here; read the rest on the branch._\n\n", maxPostedSpec)
	}
	b.WriteString("<details open><summary>Spec</summary>\n\n")
	b.WriteString(text)
	b.WriteString("\n\n</details>\n")
	return b.String()
}

// prRunner is a tracker that can see a branch's pull request and its checks.
type prRunner interface {
	PRRun(branch string) (tracker.PRRun, error)
}

// prGreen runs the pr-green check (B-WORKFLOW-05): the branch's pull request
// passed every check on head. A tracker that cannot see pull requests skips
// it, and says so.
func prGreen(s tracker.Backend, branch, head string) error {
	r, ok := s.(prRunner)
	if !ok {
		fmt.Println("pr-green: skipped; only a GitHub tracker can see pull requests")
		return nil
	}
	run, err := r.PRRun(branch)
	if err != nil {
		return fmt.Errorf("pr-green: %w", err)
	}
	return tracker.PRGreen(run, head)
}
