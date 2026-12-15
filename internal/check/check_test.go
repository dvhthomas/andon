package check

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dvhthomas/andon/internal/config"
)

func cfg() config.Config {
	c := config.Defaults()
	c.Name = "x"
	c.Gate = []string{"true"}
	c.Implementation = []string{"*.go"}
	c.Tests = []string{"*_test.go"}
	return c
}

// A healthy repo: every rule passes. Each test below breaks exactly one thing.
func healthy() fstest.MapFS {
	return fstest.MapFS{
		"AGENTS.md":           {Data: []byte("# x\nSpec: `SPEC.md`. Nested: `web/AGENTS.md`.\n")},
		"web/AGENTS.md":       {Data: []byte("Handlers in `handler.go` stay pure.\n")},
		"web/handler.go":      {Data: []byte("package web\n")},
		"main.go":             {Data: []byte("package main\n")},
		"main_test.go":        {Data: []byte("// spec: B-RUN-01\n// spec: I-RATE-01\nfunc TestRuns(t *testing.T) {}\n")},
		"SPEC.md":             {Data: []byte("# x\n## Behaviours\n### B-RUN-01 Runs\n### B-OLD-01 Old thing\n## Invariants\n### I-RATE-01 Limited\n## Judged by a person\n### J-LOOK-01 Looks right\n")},
		"docs/knowledge/x.md": {Data: []byte("---\ntitle: X bites\nstatus: current\nupdated: 2026-12-13\napplies_to:\n  - web/*.go\nsymptoms:\n  - it bites\nverified_by: main_test.go TestRuns\n---\n**The lesson.** It bites.\n")},
	}
}

func problems(t *testing.T, fsys fstest.MapFS) []string {
	t.Helper()
	var out []string
	for _, p := range Run(fsys, cfg()) {
		out = append(out, p.String())
	}
	return out
}

func expectOne(t *testing.T, fsys fstest.MapFS, want string) {
	t.Helper()
	got := problems(t, fsys)
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Fatalf("want exactly one problem containing %q, got %v", want, got)
	}
}

// spec: B-CHECK-01
func TestHealthyRepoHasNoProblems(t *testing.T) {
	if got := problems(t, healthy()); len(got) != 0 {
		t.Fatalf("healthy repo reported %v", got)
	}
}

// spec: B-CHECK-02
func TestAgentsFileSizeIsTheRepos(t *testing.T) {
	fsys := healthy()
	fsys["AGENTS.md"] = &fstest.MapFile{Data: []byte("`SPEC.md` `web/AGENTS.md`" + strings.Repeat("x", 30000))}
	for i := range 6 {
		fsys[fmt.Sprintf("p%d/AGENTS.md", i)] = &fstest.MapFile{Data: []byte(strings.Repeat("y", 5000))}
		fsys["AGENTS.md"].Data = append(fsys["AGENTS.md"].Data, []byte(fmt.Sprintf(" p%d/AGENTS.md", i))...)
	}
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("with no limits set, size is the repo's own business: %v", got)
	}
	c := cfg()
	c.AgentsCapBytes, c.NestedAgentsCapBytes, c.NestedAgentsMax = 8000, 1500, 5
	var got []string
	for _, p := range Run(fsys, c) {
		got = append(got, p.String())
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{"AGENTS.md: 30", "cap is 8000", "7 nested AGENTS.md files, cap is 5", "cap is 1500"} {
		if !strings.Contains(all, want) {
			t.Errorf("a limit the repo sets is enforced: want %q in\n%s", want, all)
		}
	}
}

// spec: B-CHECK-02
func TestNestedAgentsFileMustBeListedInTheRoot(t *testing.T) {
	fsys := healthy()
	fsys["AGENTS.md"] = &fstest.MapFile{Data: []byte("# x\nSpec: `SPEC.md`.\n")}
	expectOne(t, fsys, "not listed in the root AGENTS.md index")
}

// spec: B-CHECK-01
func TestDocNamingAMissingFileFails(t *testing.T) {
	fsys := healthy()
	delete(fsys, "web/handler.go")
	fsys["web/handlers.go"] = &fstest.MapFile{Data: []byte("package web\n")}
	expectOne(t, fsys, "`handler.go` does not exist")
}

// spec: B-CHECK-01
func TestRoutesUrlsAndFencedCodeAreNotFileReferences(t *testing.T) {
	fsys := healthy()
	fsys["docs/ops/run.md"] = &fstest.MapFile{Data: []byte("Call `/api/convert` or `https://x.org/a.md`.\n```\n`not/here.go`\n```\n")}
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// spec: B-CHECK-03
func TestNoteWhoseAppliesToMatchesNothingIsStale(t *testing.T) {
	fsys := healthy()
	delete(fsys, "web/handler.go")
	delete(fsys, "web/AGENTS.md")
	fsys["AGENTS.md"] = &fstest.MapFile{Data: []byte("# x\nSpec: `SPEC.md`.\n")}
	expectOne(t, fsys, `applies_to "web/*.go" matches no file`)
}

// spec: B-CHECK-03
func TestNoteWithoutAReceiptFails(t *testing.T) {
	fsys := healthy()
	fsys["docs/knowledge/x.md"] = &fstest.MapFile{Data: []byte("---\ntitle: X\nstatus: current\nupdated: 2026-12-13\napplies_to:\n  - main.go\nsymptoms:\n  - s\n---\n**The lesson.** L.\n")}
	expectOne(t, fsys, "frontmatter needs verified_by")
}

// spec: B-CHECK-04
func TestUncitedItemsAreComputedNotDeclared(t *testing.T) {
	fsys := healthy()
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("an unproven item failed check: %v", got)
	}
	if got := Uncited(fsys, cfg()); len(got) != 1 || got[0] != "B-OLD-01" {
		t.Fatalf("uncited = %v, want [B-OLD-01]", got)
	}
}

// spec: B-CHECK-04
func TestCitationOfAnUnknownIDFails(t *testing.T) {
	fsys := healthy()
	fsys["main_test.go"] = &fstest.MapFile{Data: []byte("// spec: B-RUN-01\n// spec: I-RATE-01\n// spec: B-GONE-01\nfunc TestRuns(t *testing.T) {}\n")}
	expectOne(t, fsys, "cites B-GONE-01, which is not in SPEC.md")
}

// spec: B-CHECK-04
func TestSeveralUnknownCitationsAreReportedInTheSameOrderEveryRun(t *testing.T) {
	fsys := healthy()
	fsys["main_test.go"] = &fstest.MapFile{Data: []byte("// spec: B-RUN-01\n// spec: I-RATE-01\n// spec: B-ZED-01\n// spec: B-ABC-01\n// spec: B-MID-01\nfunc TestRuns(t *testing.T) {}\n")}
	for range 20 {
		got := problems(t, fsys)
		if len(got) != 3 || !strings.Contains(got[0], "B-ABC-01") || !strings.Contains(got[2], "B-ZED-01") {
			t.Fatalf("want the three unknown IDs in ID order, got %v", got)
		}
	}
}

// spec: B-CHECK-04
func TestASpecItemIDIsUsedOnlyOnce(t *testing.T) {
	fsys := healthy()
	fsys["SPEC.md"] = &fstest.MapFile{Data: []byte("# x\n## Behaviours\n### B-RUN-01 Runs\n### B-OLD-01 Old thing\n### B-RUN-01 Runs, said again\n## Invariants\n### I-RATE-01 Limited\n")}
	// One test citing the ID would seem to prove both items.
	expectOne(t, fsys, "B-RUN-01 heads 2 items")
}

// spec: B-CHECK-03
func TestANoteMayNotCiteATestThatDoesNotExist(t *testing.T) {
	fsys := healthy()
	fsys["main_test.go"] = &fstest.MapFile{Data: []byte("// spec: B-RUN-01\n// spec: I-RATE-01\nfunc TestRenamed(t *testing.T) {}\n")}
	expectOne(t, fsys, "verified_by names TestRuns, which no test file declares")
}

// spec: B-CHECK-04
func TestSpecLikeTextInsideTestDataIsNotACitation(t *testing.T) {
	fsys := healthy()
	fsys["main_test.go"] = &fstest.MapFile{Data: []byte("// spec: B-RUN-01\n// spec: I-RATE-01\nfunc TestRuns(t *testing.T) {}\nvar fixture = \"// spec: B-FIXTURE-01\"\n")}
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("a string literal was read as a citation: %v", got)
	}
}

// spec: B-CHECK-01
func TestOnlyTextThatNamesThisRepoIsAPathClaim(t *testing.T) {
	fsys := healthy()
	notPaths := "Uses `net/http`, `modernc.org/sqlite`, `github.com/x/y/v2`, `text/plain`, `linux/amd64`, `if/else`, `lib/editor/*.ts`, `_test.go`, `.go`, `*_test.go` and `handler.go`.\n"
	claims := "Moved: `web/gone.go`, `docs/missing.md`, `./scratch/x.go`, `vanished.go`, `.linter.yml`.\n"
	fsys["docs/ops/run.md"] = &fstest.MapFile{Data: []byte(notPaths + claims)}
	got := problems(t, fsys)
	want := []string{"web/gone.go", "docs/missing.md", "./scratch/x.go", "vanished.go", ".linter.yml"}
	if len(got) != len(want) {
		t.Fatalf("want exactly %d problems, for %v; got %d:\n%s", len(want), want, len(got), strings.Join(got, "\n"))
	}
	for i, w := range want {
		if !strings.Contains(got[i], "`"+w+"` does not exist") {
			t.Errorf("problem %d: want %s, got %s", i, w, got[i])
		}
	}
}

// spec: B-CHECK-01
func TestPlaceholdersInAngleBracketsAreNotReferences(t *testing.T) {
	fsys := healthy()
	fsys["docs/ops/how.md"] = &fstest.MapFile{Data: []byte("Write `docs/adr/<date>-<slug>.md` and `specs/<feature>/plan.md`.\n")}
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// spec: B-CHECK-05
func TestIgnoredPathsAreNotPartOfTheRepoDescription(t *testing.T) {
	fsys := healthy()
	fsys["tmpl/AGENTS.md"] = &fstest.MapFile{Data: []byte("names `nothing/here.go`\n")}
	c := cfg()
	c.Ignore = []string{"tmpl/**"}
	if got := Run(fsys, c); len(got) != 0 {
		t.Fatalf("ignored template was checked: %v", got)
	}
}

// spec: B-CHECK-05
func TestAFileInAnIgnoredFolderStillExists(t *testing.T) {
	fsys := healthy()
	fsys["docs/plans/2026-01-01-plan.md"] = &fstest.MapFile{Data: []byte("names `gone/old.go`, which was true then\n")}
	fsys["docs/ops/run.md"] = &fstest.MapFile{Data: []byte("The plan is `docs/plans/2026-01-01-plan.md`; `docs/plans/missing.md` is not.\n")}
	c := cfg()
	c.Ignore = []string{"docs/plans/**"}
	got := Run(fsys, c)
	if len(got) != 1 || !strings.Contains(got[0].String(), "docs/plans/missing.md") {
		t.Fatalf("ignoring a folder skips checking its docs, not the files in it: want one problem, for the missing plan, got %v", got)
	}
}

// spec: B-CHECK-06
func TestALessonsValuesAreCheckedNotJustPresent(t *testing.T) {
	note := "---\ntitle: X bites\nstatus: %s\nupdated: %s\napplies_to:\n  - web/*.go\nsymptoms:\n  - it bites\nverified_by: main_test.go TestRuns\n---\n%s\n"
	for _, tc := range []struct{ status, updated, body, want string }{
		{"maybe", "2026-12-13", "**The lesson.** L.", "status is maybe; use current or retired"},
		{"current", "last week", "**The lesson.** L.", `updated is "last week"; use YYYY-MM-DD`},
		{"current", "2026-13-01", "**The lesson.** L.", `updated is "2026-13-01"; use YYYY-MM-DD`},
		{"current", "2026-12-13", "Some thoughts.", "no paragraph starting **The lesson.**"},
	} {
		fsys := healthy()
		fsys["docs/knowledge/x.md"] = &fstest.MapFile{Data: []byte(fmt.Sprintf(note, tc.status, tc.updated, tc.body))}
		expectOne(t, fsys, tc.want)
	}
}

// spec: B-CHECK-07
func TestDecisionsAreDatedAndNameWhatReplacedThem(t *testing.T) {
	adr := func(status, extra string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("---\nstatus: " + status + "\n" + extra + "---\n# D\n")}
	}
	fsys := healthy()
	fsys["docs/adr/README.md"] = &fstest.MapFile{Data: []byte("# adr\n")}
	fsys["docs/adr/2026-12-01-old.md"] = adr("superseded", "superseded_by: 2026-12-10-new.md\n")
	fsys["docs/adr/2026-12-10-new.md"] = adr("accepted", "")
	if got := problems(t, fsys); len(got) != 0 {
		t.Fatalf("well-formed decisions reported %v", got)
	}
	for _, tc := range []struct {
		name, file string
		data       *fstest.MapFile
		want       string
	}{
		{"undated", "docs/adr/new-thing.md", adr("accepted", ""), "name it YYYY-MM-DD-<slug>.md"},
		{"no status", "docs/adr/2026-12-11-x.md", &fstest.MapFile{Data: []byte("# D\n")}, "status is missing; use accepted or superseded"},
		{"no replacement named", "docs/adr/2026-12-11-x.md", adr("superseded", ""), "superseded, so superseded_by must name its replacement"},
		{"replacement missing", "docs/adr/2026-12-11-x.md", adr("superseded", "superseded_by: 2026-12-12-gone.md\n"), `superseded_by "2026-12-12-gone.md" is not in docs/adr`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := healthy()
			fsys[tc.file] = tc.data
			expectOne(t, fsys, tc.want)
		})
	}
}

// spec: B-CHECK-01
func TestAPathTheRepoIgnoresIsMadeNotMissing(t *testing.T) {
	fsys := healthy()
	fsys["docs/ops/run.md"] = &fstest.MapFile{Data: []byte("Build to `web/build/`; data lives in `./data/app.db`; `web/gone.go` moved.\n")}
	var asked []string
	ignoredByGit := func(paths []string) map[string]bool {
		asked = append(asked, paths...)
		out := map[string]bool{}
		for _, p := range paths {
			if strings.HasPrefix(p, "web/build/") || strings.HasPrefix(p, "data/") {
				out[p] = true
			}
		}
		return out
	}
	got := RunWith(fsys, cfg(), ignoredByGit)
	if len(got) != 1 || !strings.Contains(got[0].String(), "`web/gone.go` does not exist") {
		t.Fatalf("want one problem, for the moved source file; got %v", got)
	}
	for _, p := range asked {
		if strings.HasPrefix(p, "SPEC") || strings.HasPrefix(p, "web/handler") {
			t.Errorf("asked about %s, which exists; only missing paths should be asked about", p)
		}
	}
}
