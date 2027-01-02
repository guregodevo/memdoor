package notes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A rule kept for later lands in the project's instructions file, under one
// heading, once — whatever else the file holds.
func TestRuleBookKeepsARuleOnceUnderItsHeading(t *testing.T) {
	book := NewMarkdownRuleBook()
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := book.Add(path, "Run tests with `go test -race ./...`."); err != nil {
		t.Fatal(err)
	}
	if err := book.Add(path, "Never add dependencies."); err != nil {
		t.Fatal(err)
	}
	if err := book.Add(path, "Never add dependencies."); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := RulesHeading + "\n\n- Run tests with `go test -race ./...`.\n- Never add dependencies.\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	// An existing file keeps its text; the section goes where it is.
	other := filepath.Join(dir, "CLAUDE.md")
	body := "# Project\n\nUse tabs.\n\n" + RulesHeading + "\n\n- Old rule.\n\n## Layout\n\ncmd/ holds the CLI.\n"
	if err := os.WriteFile(other, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := book.Add(other, "New rule."); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(other)
	want = "# Project\n\nUse tabs.\n\n" + RulesHeading + "\n\n- Old rule.\n- New rule.\n\n## Layout\n\ncmd/ holds the CLI.\n"
	if string(got) != want {
		t.Fatalf("the rule belongs in its section:\n%s", got)
	}
	if err := book.Add("", "x"); err == nil || !strings.Contains(err.Error(), "instructions file") {
		t.Fatal("no file, no rule")
	}
}

// Replace swaps kept rules in their place and changes nothing outside the
// section, whatever the person wrote there.
func TestRuleBookReplacesOnlyKeptRules(t *testing.T) {
	head := "# Project\n\n- Use tabs.\n\n" + RulesHeading + "\n\n"
	tail := "\n## Layout\n\n- Use tabs.\n"
	for name, c := range map[string]struct {
		section, rule, want string
		old                 []string
	}{
		"in place":               {"- Use tabs.\n- No deps.\n", "Use spaces.", "- Use spaces.\n- No deps.\n", []string{"Use tabs."}},
		"two become one":         {"- Use tabs.\n- No deps.\n- Tabs only.\n", "Use spaces.", "- Use spaces.\n- No deps.\n", []string{"Use tabs.", "Tabs only."}},
		"a rule over two lines":  {"- Use tabs,\n  always.\n- No deps.\n", "Use spaces.", "- Use spaces.\n- No deps.\n", []string{"Use tabs,\n  always."}},
		"the new one is there":   {"- Use tabs.\n- Use spaces.\n", "Use spaces.", "- Use spaces.\n", []string{"Use tabs."}},
		"nothing to replace":     {"- No deps.\n", "Use spaces.", "- No deps.\n- Use spaces.\n", nil},
		"an old one not in here": {"- No deps.\n", "Use spaces.", "- No deps.\n- Use spaces.\n", []string{"Gone."}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "AGENTS.md")
			if err := os.WriteFile(path, []byte(head+c.section+tail), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := NewMarkdownRuleBook().Replace(path, c.old, c.rule); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != head+c.want+tail {
				t.Errorf("got:\n%s\nwant:\n%s", got, head+c.want+tail)
			}
		})
	}
}

func TestRulesAreReadFromTheirSection(t *testing.T) {
	book := NewMarkdownRuleBook()
	path := filepath.Join(t.TempDir(), "AGENTS.md")
	if got, err := book.Rules(path); err != nil || len(got) != 0 {
		t.Fatalf("no file, no rules: %v %v", got, err)
	}
	text := "- Not kept by Memdoor.\n\n" + RulesHeading + "\n\n- One.\n\n- Two,\n  still two.\n\n## Next\n\n- Not this.\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := book.Rules(path)
	if err != nil || strings.Join(got, "|") != "One.|Two,\n  still two." {
		t.Fatalf("got %q %v", got, err)
	}
}

// The rules file of a project with no AGENTS.md is .memdoor/AGENTS.md, and the
// folder may not exist yet.
func TestRuleBookMakesTheFolderOfItsFile(t *testing.T) {
	book := NewMarkdownRuleBook()
	path := filepath.Join(t.TempDir(), ".memdoor", "AGENTS.md")
	if err := book.Add(path, "Run the tests with -race."); err != nil {
		t.Fatal(err)
	}
	if err := book.Replace(path, []string{"Run the tests with -race."}, "Run the tests with -race -count=1."); err != nil {
		t.Fatal(err)
	}
	if rules, _ := book.Rules(path); len(rules) != 1 || rules[0] != "Run the tests with -race -count=1." {
		t.Fatalf("rules = %q", rules)
	}
}
