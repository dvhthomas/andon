package branch

import (
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/config"
)

func cfg() config.Config {
	c := config.Defaults()
	c.Name = "x"
	c.Gate = []string{"true"}
	return c
}

func commit(hash, role string, trailers map[string][]string, files ...string) Commit {
	if trailers == nil {
		trailers = map[string][]string{}
	}
	if role != "" {
		trailers["Role"] = []string{role}
	}
	return Commit{Hash: hash + "0000000", Subject: "s", Trailers: trailers, Files: files}
}

func msgs(cfg config.Config, cs []Commit, head []string) []string {
	var out []string
	for _, p := range Check(cfg, cs, head, SpecAtHead{}) {
		out = append(out, p.String())
	}
	return out
}

// The normal shape of a feature: PM edits the spec, developer writes code
// and tests, the change names the note it added.
func good() ([]Commit, []string) {
	commits := []Commit{
		commit("a", "pm", nil, "SPEC.md"),
		commit("b", "developer", nil, "main.go", "main_test.go"),
		commit("c", "developer", map[string][]string{"Learned": {"docs/knowledge/x.md"}}, "docs/knowledge/x.md"),
	}
	return commits, []string{"SPEC.md", "main.go", "main_test.go", "docs/knowledge/x.md"}
}

// spec: B-BRANCH-01
func TestAFeatureBuiltInTheRightOrderPasses(t *testing.T) {
	cs, head := good()
	if got := msgs(cfg(), cs, head); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// spec: B-LANE-01
func TestEachRoleStaysInItsLane(t *testing.T) {
	c := cfg()
	cases := []struct {
		role, path string
		want       bool
	}{
		{"pm", "SPEC.md", true},
		{"pm", "main.go", false},
		{"developer", "main.go", true},
		{"developer", "SPEC.md", false},
		{"developer", "specs/001-x/spec.md", false},
		{"developer", "specs/001-x/tasks.md", true},
		{"architect", "specs/001-x/plan.md", true},
		{"architect", "main.go", false},
		{"tester", "main_test.go", true},
		{"tester", "web/e2e/flow.spec.ts", true},
		{"tester", "SPEC.md", false},
		{"tester", "specs/001-x/spec.md", false},
		{"tester", ".specify/bugs/b/assessment.md", true},
		{"reviewer", "main.go", false},
		{"reviewer", "docs/knowledge/x.md", true},
		{"developer", "andon.json", false},
		{"developer", ".githooks/pre-push", false},
		{"person", "andon.json", true},
		{"developer", "andon.yaml", false},
		{"tester", "andon/roles/tester.md", false},
		{"person", "andon.yaml", true},
	}
	for _, tc := range cases {
		if got := MayWrite(c, tc.role, tc.path); got != tc.want {
			t.Errorf("MayWrite(%s, %s) = %v, want %v", tc.role, tc.path, got, tc.want)
		}
	}
}

// spec: B-LANE-01
func TestCommitOutsideItsLaneFails(t *testing.T) {
	cs, head := good()
	cs[0].Files = append(cs[0].Files, "main.go")
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "pm may not write main.go") {
		t.Fatalf("got %v", got)
	}
}

// spec: B-LANE-01
func TestCommitWithoutARoleFails(t *testing.T) {
	cs, head := good()
	delete(cs[1].Trailers, "Role")
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "no Role: trailer") {
		t.Fatalf("got %v", got)
	}
}

// spec: B-BRANCH-01
func TestCodeChangeWithoutASpecDecisionFails(t *testing.T) {
	cs, head := good()
	cs = cs[1:]
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "changes code but no spec") {
		t.Fatalf("got %v", got)
	}
	cs[0].Trailers["Spec"] = []string{"none — renames a private helper only"}
	if got := msgs(cfg(), cs, head); len(got) != 0 {
		t.Fatalf("a reasoned Spec: none should pass, got %v", got)
	}
}

// spec: B-BRANCH-02
func TestCodeChangeWithoutACompoundDeclarationFails(t *testing.T) {
	cs, head := good()
	cs = cs[:2]
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "no `Learned:` line") {
		t.Fatalf("got %v", got)
	}
}

// spec: B-BRANCH-02
func TestCompoundMustNameARecordThisBranchChanged(t *testing.T) {
	cs, head := good()
	cs[2].Files = nil
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "was not added or changed by this branch") {
		t.Fatalf("got %v", got)
	}
}

// spec: B-BRANCH-02
func TestCompoundNoneNeedsARealReason(t *testing.T) {
	cs, head := good()
	cs[2] = commit("c", "developer", map[string][]string{"Learned": {"none — n/a"}})
	got := msgs(cfg(), cs, head)
	if len(got) != 1 || !strings.Contains(got[0], "at least three words") {
		t.Fatalf("got %v", got)
	}
}

// spec: B-BRANCH-02
// spec: B-CODE-01
func TestAChangeToAnyCodeNeedsTheDecisionsWhateverItsLanguage(t *testing.T) {
	cs := []Commit{commit("a", "developer", nil, "Taskfile.yml", "web/src/App.svelte")}
	got := strings.Join(msgs(cfg(), cs, []string{"Taskfile.yml", "web/src/App.svelte"}), "\n")
	if !strings.Contains(got, "learned") || !strings.Contains(got, "spec") {
		t.Fatalf("a change to non-Go code should need the Spec and Learned decisions:\n%s", got)
	}
}

// spec: B-CODE-01
func TestASettingsOnlyCommitNeedsNoDecisions(t *testing.T) {
	cs := []Commit{commit("a", "person", map[string][]string{ConfirmedTrailer: {"at a terminal"}}, "andon.yaml", ".githooks/commit-msg", "andon/roles/pm.md", "AGENTS.md")}
	if got := msgs(cfg(), cs, []string{"andon.yaml"}); len(got) != 0 {
		t.Fatalf("adopting andon is not a code change: %v", got)
	}
}

func TestDocsOnlyBranchNeedsNoSpecOrCompound(t *testing.T) {
	cs := []Commit{commit("a", "reviewer", nil, "docs/ops/run.md")}
	if got := msgs(cfg(), cs, []string{"docs/ops/run.md"}); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// spec: I-SPEC-01
func TestAProofMayNotBeLostAndANewItemNeedsATest(t *testing.T) {
	c := cfg()
	code := []Commit{commit("a", "developer", nil, "SPEC.md", "main.go")}
	base := SpecAtHead{IDs: []string{"B-OLD-01", "B-WAS-01"}, Uncited: []string{"B-OLD-01"}}
	if got := SpecRatchet(c, code, base, SpecAtHead{Uncited: []string{"B-OLD-01"}}); len(got) != 0 {
		t.Fatalf("an item unproven since adoption failed: %v", got)
	}
	got := SpecRatchet(c, code, base, SpecAtHead{Uncited: []string{"B-OLD-01", "B-NEW-01", "B-WAS-01"}})
	if len(got) != 2 {
		t.Fatalf("want the new item and the lost proof reported, got %v", got)
	}
	if got := SpecRatchet(c, code, base, SpecAtHead{}); len(got) != 0 {
		t.Fatalf("proving an old item failed: %v", got)
	}
}

// spec: I-SPEC-01
func TestASpecOnlyBranchMayAddItemsBeforeTheirTests(t *testing.T) {
	c := cfg()
	plan := []Commit{commit("a", "pm", nil, "SPEC.md", "specs/233-x/spec.md")}
	base := SpecAtHead{IDs: []string{"B-WAS-01"}}
	if got := SpecRatchet(c, plan, base, SpecAtHead{Uncited: []string{"B-NEW-01"}}); len(got) != 0 {
		t.Fatalf("a spec-only branch was refused for an item whose test comes with the build: %v", got)
	}
	// A proof is still never lost, spec-only or not.
	if got := SpecRatchet(c, plan, base, SpecAtHead{Uncited: []string{"B-WAS-01"}}); len(got) != 1 {
		t.Fatalf("want the lost proof reported, got %v", got)
	}
}

// spec: B-BRANCH-03
func TestLearnedNoneOnlyIsTheBranchAsAWhole(t *testing.T) {
	none := Commit{Trailers: map[string][]string{"Learned": {"none — nothing here at all"}}}
	named := Commit{Trailers: map[string][]string{"Learned": {"docs/knowledge/x.md"}}}
	if !LearnedNoneOnly([]Commit{none}) || LearnedNoneOnly([]Commit{none, named}) || LearnedNoneOnly(nil) {
		t.Fatal("LearnedNoneOnly misread the branch")
	}
}

// spec: B-GRAPH-07
func TestTwoBranchesMayNotAddTheSameSpecID(t *testing.T) {
	mine := []string{"B-EVAL-06", "B-EVAL-07"}
	others := map[int][]string{3: {"B-EVAL-06", "B-EVAL-08"}, 4: {"B-API-03"}}
	got := SpecIDCollisions(mine, others)
	if len(got) != 1 || !strings.Contains(got[0].Msg, "B-EVAL-06") || !strings.Contains(got[0].Msg, "#3") {
		t.Fatalf("got %v", got)
	}
}

// spec: I-PERSON-02
func TestAPersonCommitToTheSettingsThatSkippedTheHookIsFound(t *testing.T) {
	cfg := config.Defaults()
	person := map[string][]string{"Role": {"person"}}
	confirmed := map[string][]string{"Role": {"person"}, ConfirmedTrailer: {"at a terminal"}}
	asked := Commit{Hash: "bbbbbbbb", Subject: "confirmed", Trailers: confirmed, Files: []string{"andon.yaml"}}
	code := Commit{Hash: "cccccccc", Subject: "code only", Trailers: person, Files: []string{"main.go"}}
	skipped := Commit{Hash: "dddddddd", Subject: "skipped", Trailers: person, Files: []string{"main.go", "andon/roles/tester.md"}}

	if p := Audit(cfg, []Commit{asked, code}); len(p) != 0 {
		t.Fatalf("a confirmed settings commit and a person's code commit are fine: %v", p)
	}
	// An amend with nothing new staged is never asked, so the very first
	// settings commit can lose its mark too; no earlier commit excuses it.
	for _, commits := range [][]Commit{{skipped}, {asked, code, skipped}} {
		p := Audit(cfg, commits)
		if len(p) != 1 || p[0].Path != "ddddddd" || !strings.Contains(p[0].Msg, "andon/roles/tester.md") || strings.Contains(p[0].Msg, "main.go") || !strings.Contains(p[0].Msg, "amend") {
			t.Fatalf("want one finding, for the unconfirmed commit's settings file, naming amend as a cause: %v", p)
		}
	}
}

// spec: B-RED-01
func TestTheTestsAreTheFirstCodeCommitAndTheTestersCommits(t *testing.T) {
	cs := []Commit{
		commit("a", "pm", nil, "SPEC.md"),
		commit("b", "developer", nil, "web/e2e/flow.spec.ts", "web/e2e/fixtures/doc.json", "docs/knowledge/x.md"),
		commit("c", "developer", nil, "web/src/flow.ts", "web/e2e/flow.spec.ts"),
		commit("d", "tester", nil, "cmd/x_test.go", "vendor/x.go"),
		commit("e", "developer", nil, "cmd/x.go"),
	}
	c := cfg()
	c.Ignore = []string{"vendor/**"}
	got := TestFiles(c, cs)
	want := []string{"cmd/x_test.go", "web/e2e/fixtures/doc.json", "web/e2e/flow.spec.ts"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v: the code files of the first code commit and of tester commits, once each, sorted", got, want)
	}
	if got := TestFiles(c, cs[:1]); len(got) != 0 {
		t.Errorf("a branch that changes no code has no tests: %v", got)
	}
}

// spec: B-BRANCH-07
func TestALessonThatIsARuleIsNamedAsAProvenSpecItem(t *testing.T) {
	code := commit("b", "developer", nil, "main.go", "main_test.go")
	specEdit := commit("a", "pm", nil, "SPEC.md")
	spec := SpecAtHead{IDs: []string{"B-RUN-01", "B-RUN-02"}, Uncited: []string{"B-RUN-02"}}
	named := func(id string) map[string][]string { return map[string][]string{"Learned": {id}} }
	head := []string{"SPEC.md", "main.go", "main_test.go"}
	for _, tc := range []struct {
		name    string
		commits []Commit
		want    string // "" when accepted
	}{
		{"a proven item the branch wrote", []Commit{specEdit, code, commit("c", "developer", named("B-RUN-01"))}, ""},
		{"an item no test proves", []Commit{specEdit, code, commit("c", "developer", named("B-RUN-02"))}, "B-RUN-02 is not proven"},
		{"an item that is not in the spec", []Commit{specEdit, code, commit("c", "developer", named("B-RUN-09"))}, "B-RUN-09 is not an item of SPEC.md"},
		{"a spec the branch did not change", []Commit{code, commit("c", "developer", named("B-RUN-01"))}, "did not change SPEC.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, p := range Check(cfg(), tc.commits, head, spec) {
				if p.Rule == "learned" {
					got = append(got, p.String())
				}
			}
			switch {
			case tc.want == "" && len(got) != 0:
				t.Fatalf("refused: %v", got)
			case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
				t.Fatalf("want one learned problem containing %q, got %v", tc.want, got)
			}
		})
	}
}

// spec: B-BRANCH-02
func TestTheLessonLineIsLearnedAndTheOldNameStillCounts(t *testing.T) {
	code := commit("a", "developer", map[string][]string{"Spec": {"none — renames a private helper only"}}, "main.go")
	head := []string{"main.go", "docs/knowledge/x.md"}
	for _, key := range []string{"Learned", "Compound"} {
		lesson := commit("b", "developer", map[string][]string{key: {"docs/knowledge/x.md"}}, "docs/knowledge/x.md")
		if got := msgs(cfg(), []Commit{code, lesson}, head); len(got) != 0 {
			t.Errorf("%s: a branch naming its lesson was refused: %v", key, got)
		}
	}
	got := strings.Join(msgs(cfg(), []Commit{code}, head), "\n")
	if !strings.Contains(got, "learned: branch: no `Learned:` line") {
		t.Errorf("a branch with no lesson line should be told to add `Learned:`, got:\n%s", got)
	}
	if !LearnedNoneOnly([]Commit{commit("c", "developer", map[string][]string{"Learned": {"none — x y z"}})}) {
		t.Error("`Learned: none` should count as declaring none")
	}
}
