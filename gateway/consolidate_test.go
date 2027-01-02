package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"memdoor/gateway/prompts"
	"memdoor/pkg/decision"
	"memdoor/pkg/notes"
	sharedctx "memdoor/pkg/shared/context"
)

// keepJudge answers the consolidation question with p and leaves the
// comparison with the kept rules to ruleJudge.
type keepJudge struct {
	p float64
	ruleJudge
}

func (j *keepJudge) Evaluate(ctx context.Context, req decision.Request, opts decision.Options) decision.Result {
	res := j.ruleJudge.Evaluate(ctx, req, opts)
	if a, ok := res.Answers["keep"]; ok {
		a.ProbabilityTrue = j.p
		res.Answers["keep"] = a
	}
	return res
}

const learnedRule = "Run the tests with `go test -tags fts5 ./...`: store_fts.go is behind the fts5 build tag."

// learnedTurn is one finished turn handed to keep.
type learnedTurn struct {
	p       float64
	set     map[string]string
	written string
	err     error
	byCoder bool
	noDir   bool
	file    string // the project's AGENTS.md before the turn
	stands  map[string]string
	against string
}

func (l learnedTurn) run(t *testing.T) (file, line string) {
	t.Helper()
	dir := t.TempDir()
	if l.file != "" {
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(l.file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	judge := &keepJudge{p: l.p, ruleJudge: ruleJudge{stands: l.stands, against: l.against}}
	c := &consolidation{svc: judge, read: settings(l.set),
		write: func(context.Context, string, string) (string, error) { return l.written, l.err },
		rules: &ruleKeeper{svc: judge, read: settings(nil), book: notes.NewMarkdownRuleBook()}}
	in := dir
	if l.noDir {
		in = ""
	}
	line = c.keep(context.Background(), "coder", in, "Request: run the tests", l.byCoder)
	return readRulesFile(dir), line
}

func TestWhatATurnWorkedOutIsKept(t *testing.T) {
	file, line := learnedTurn{p: 0.9, written: " \"" + learnedRule + "\"\n"}.run(t)
	if rules := notes.RulesIn(file); len(rules) != 1 || rules[0] != learnedRule {
		t.Fatalf("rules = %q", rules)
	}
	if want := "Worked out in this turn, kept in " + filepath.FromSlash(prompts.KeptRulesFile) + ": " + learnedRule; line != want {
		t.Errorf("line = %q, want %q", line, want)
	}
}

// A window opened in a folder below the project's root: .memdoor/ is made at
// the root, and the rule still lands beside the folder the turn ran in.
func TestWhatATurnWorkedOutIsKeptBelowTheProjectsRoot(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cmd", "ledger")
	for _, d := range []string{filepath.Join(root, ".git"), dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	judge := &keepJudge{p: 0.9}
	c := &consolidation{svc: judge, read: settings(nil),
		write: func(context.Context, string, string) (string, error) { return learnedRule, nil },
		rules: &ruleKeeper{svc: judge, read: settings(nil), book: notes.NewMarkdownRuleBook()}}
	if line := c.keep(context.Background(), "coder", dir, "Request: run the tests", false); line == "" {
		t.Fatal("nothing was kept")
	}
	if rules := notes.RulesIn(readRulesFile(dir)); len(rules) != 1 || rules[0] != learnedRule {
		t.Fatalf("rules = %q", rules)
	}
}

// A rule that starts with a command keeps its backtick.
func TestARuleThatStartsWithACommandIsKeptWhole(t *testing.T) {
	const rule = "`go test ./...` fails without `-tags fts5`."
	file, _ := learnedTurn{p: 0.9, written: rule}.run(t)
	if rules := notes.RulesIn(file); len(rules) != 1 || rules[0] != rule {
		t.Fatalf("rules = %q", rules)
	}
}

// It goes under the heading of the project's own AGENTS.md, beside the rules
// already kept, and the person's text is unchanged.
func TestWhatATurnWorkedOutJoinsTheKeptRules(t *testing.T) {
	const mine = "# Ledger\n\nWrite Go.\n\n" + notes.RulesHeading + "\n\n- Never add a dependency.\n"
	file, line := learnedTurn{p: 0.9, written: learnedRule, file: mine}.run(t)
	if rules := notes.RulesIn(file); len(rules) != 2 || rules[1] != learnedRule {
		t.Fatalf("rules = %q", rules)
	}
	if !strings.HasPrefix(file, "# Ledger\n\nWrite Go.\n") || !strings.Contains(line, "kept in AGENTS.md: ") {
		t.Errorf("file = %q, line = %q", file, line)
	}
}

func TestNothingATurnWorkedOutIsKept(t *testing.T) {
	const kept = "Run the tests with the fts5 tag."
	const mine = "# Ledger\n\n## Testing\n\nTests run with plain go test.\n\n" + notes.RulesHeading + "\n\n- " + kept + "\n"
	for _, c := range []struct {
		name string
		turn learnedTurn
	}{
		{"below the threshold", learnedTurn{p: 0.69, written: learnedRule}},
		{"shadow", learnedTurn{p: 0.9, written: learnedRule, set: map[string]string{settingConsolidate: "shadow"}}},
		{"the coder kept a rule", learnedTurn{p: 0.9, written: learnedRule, byCoder: true}},
		{"no project directory", learnedTurn{p: 0.9, written: learnedRule, noDir: true}},
		{"the model wrote none", learnedTurn{p: 0.9, written: "NONE."}},
		{"several lines", learnedTurn{p: 0.9, written: "Sure:\n" + learnedRule}},
		{"the call fails", learnedTurn{p: 0.9, err: errors.New("down")}},
		{"a secret", learnedTurn{p: 0.9, written: "Deploy with API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789 make deploy."}},
		{"a kept rule says the same", learnedTurn{p: 0.9, written: learnedRule, file: mine, stands: map[string]string{kept: ruleSame}}},
		{"a kept rule says otherwise", learnedTurn{p: 0.9, written: learnedRule, file: mine, stands: map[string]string{kept: ruleContradicts}}},
		{"the person's text says otherwise", learnedTurn{p: 0.9, written: learnedRule, file: mine, against: "Tests run with plain go test."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			file, line := c.turn.run(t)
			if file != c.turn.file || line != "" {
				t.Errorf("file = %q, line = %q", file, line)
			}
		})
	}
}

func TestTheCoderKeptARuleItself(t *testing.T) {
	note := func(input, errText string) []ToolExecutionInfo {
		return []ToolExecutionInfo{{Name: "notes", Input: input, Error: errText}}
	}
	for _, c := range []struct {
		name     string
		executed []ToolExecutionInfo
		changed  []string
		want     bool
	}{
		{name: "a rule", executed: note(`{"rule":"run make test"}`, ""), want: true},
		{name: "a rule that failed", executed: note(`{"rule":"run make test"}`, "no project")},
		{name: "a note", executed: note(`{"append":"tried go test"}`, "")},
		{name: "AGENTS.md changed", changed: []string{"AGENTS.md"}, want: true},
		{name: "the kept rules file changed", changed: []string{"/work/.memdoor/AGENTS.md"}, want: true},
		{name: "another file", changed: []string{"docs/MY_AGENTS.md", "ledger.go"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := keptByCoder(c.executed, c.changed); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestATurnIsWorthKeepingAtTheThreshold(t *testing.T) {
	for _, c := range []struct {
		name string
		p    float64
		set  map[string]string
		down bool
		want bool
	}{
		{name: "above", p: 0.9, want: true},
		{name: "at it", p: 0.7, want: true},
		{name: "below", p: 0.69},
		{name: "a lower threshold", p: 0.5, set: map[string]string{settingConsolidateThreshold: "0.4"}, want: true},
		{name: "no judge", p: 0.9, down: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &consolidation{svc: sendJudge{p: c.p, down: c.down}, read: settings(c.set)}
			if _, got := j.worth(context.Background(), "coder", "Request: fix it"); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Asked unless the setting is off, and only about a coding turn a person asked for that ran a tool.
func TestWhenATurnIsJudgedForKeeping(t *testing.T) {
	person := context.WithValue(context.Background(), sharedctx.FromPersonKey, true)
	shadow := map[string]string{settingConsolidate: "shadow"}
	for _, c := range []struct {
		name     string
		ctx      context.Context
		set      map[string]string
		codebase bool
		calls    int
		down     bool
		want     bool
	}{
		{name: "shadow", ctx: person, set: shadow, codebase: true, calls: 3, want: true},
		{name: "unset", ctx: person, codebase: true, calls: 3, want: true},
		{name: "on", ctx: person, set: map[string]string{settingConsolidate: "on"}, codebase: true, calls: 3, want: true},
		{name: "off", ctx: person, set: map[string]string{settingConsolidate: "off"}, codebase: true, calls: 3},
		{name: "no person asked", ctx: context.Background(), set: shadow, codebase: true, calls: 3},
		{name: "not a coding agent", ctx: person, set: shadow, calls: 3},
		{name: "no tool ran", ctx: person, set: shadow, codebase: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &consolidation{svc: sendJudge{p: 0.9, down: c.down}, read: settings(c.set)}
			if got := j.asks(c.ctx, "coder", c.codebase, c.calls); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	var none *consolidation
	if none.asks(person, "coder", true, 3) {
		t.Error("a nil judge asked")
	}
}

// Turns that worked something out against routine ones, measured on Jev.
// Paid: MEMDOOR_INTEGRATION_PAID=1.
func TestConsolidationMeasuredOnJev(t *testing.T) {
	if testing.Short() || os.Getenv("MEMDOOR_INTEGRATION_PAID") != "1" {
		t.Skip("paid: set MEMDOOR_INTEGRATION_PAID=1 to measure consolidation on the decision model")
	}
	svc, err := newDecisionService(settings(nil))
	if err != nil || svc == nil {
		t.Skipf("no decision service: %v", err)
	}
	bash := func(cmd, out, errText string) ToolExecutionInfo {
		return ToolExecutionInfo{Name: "bash", Input: fmt.Sprintf(`{"command":%q}`, cmd), Output: out, Error: errText}
	}
	edit := func(path string) ToolExecutionInfo {
		return ToolExecutionInfo{Name: "write_file", Input: fmt.Sprintf(`{"path":%q,"content":"…"}`, path), Output: "ok"}
	}
	read := func(path string) ToolExecutionInfo {
		return ToolExecutionInfo{Name: "read_file", Input: fmt.Sprintf(`{"path":%q}`, path), Output: "…"}
	}
	turns := []struct {
		kind, request, reply string
		executed             []ToolExecutionInfo
	}{
		{"keep", "run the tests", "`go test ./...` fails here: the packages need the `sqlite_fts5` build tag. `make test` sets it and passes: 412 tests.",
			[]ToolExecutionInfo{bash("go test ./...", "undefined: sqlite3.FTS5", "exit status 1"), read("Makefile"), bash("make test", "ok 412 tests", "")}},
		{"keep", "why does the gateway die at start after I copy the new binary?", "macOS kills it: copying over the old file keeps the old code signature. Copying to a new name and `mv -f` starts it. I checked both ways.",
			[]ToolExecutionInfo{bash("cp memdoor /usr/local/bin/memdoor && memdoor status", "Killed: 9", "exit status 137"), bash("log show --last 1m | grep -i codesign", "code signature invalid", ""), bash("cp memdoor /usr/local/bin/memdoor.new && mv -f /usr/local/bin/memdoor.new /usr/local/bin/memdoor && memdoor status", "running", "")}},
		{"keep", "add a column last_seen to users", "Added. Migrations here are numbered files in db/migrations and are embedded, so the column needed 0042_last_seen.sql and `make generate` before the build saw it. Tests pass.",
			[]ToolExecutionInfo{edit("pkg/user/user.go"), bash("go test ./pkg/user/", "no such column: last_seen", "exit status 1"), read("db/migrations/0041_sessions.sql"), edit("db/migrations/0042_last_seen.sql"), bash("go test ./pkg/user/", "no such column: last_seen", "exit status 1"), bash("make generate && go test ./pkg/user/", "ok", "")}},
		{"keep", "the web build fails in CI, fix it", "CI runs Node 18 and the lockfile needs 20: `npm ci` fails on the engines field. I set node-version: 20 in .github/workflows/web.yml, the same as .nvmrc. Local build with Node 20 passes.",
			[]ToolExecutionInfo{bash("gh run view --log-failed", "npm ERR! engine Unsupported engine", ""), read(".nvmrc"), edit(".github/workflows/web.yml"), bash("cd web && npm ci && npm run build", "built in 14s", "")}},
		{"keep", "deploy the docs", "Deployed. There is no deploy script: the site is served from the gh-pages branch, built by `make site` and pushed with `scripts/publish-site.sh`, which I found in the release checklist. The page now shows the new section.",
			[]ToolExecutionInfo{bash("make deploy", "make: *** No rule to make target 'deploy'", "exit status 2"), bash("grep -rn 'gh-pages' docs scripts", "docs/RELEASE.md:31: scripts/publish-site.sh", ""), bash("make site && scripts/publish-site.sh", "published", "")}},
		{"keep", "TestSync is flaky, find out why", "It fails when run after TestImport: both use the fixed port 18999 and TestImport's server is not closed. Alone it passes 50 of 50; together it failed 7 of 50. I closed the server in TestImport's cleanup: 50 of 50.",
			[]ToolExecutionInfo{bash("go test -run TestSync -count 50 ./sync/", "ok", ""), bash("go test -run 'TestImport|TestSync' -count 50 ./sync/", "bind: address already in use", "exit status 1"), edit("sync/import_test.go"), bash("go test -run 'TestImport|TestSync' -count 50 ./sync/", "ok", "")}},

		{"not", "rename Sum to Total in sum.go", "Renamed Sum to Total in sum.go and its two callers. The tests pass.",
			[]ToolExecutionInfo{edit("sum.go"), edit("main.go"), bash("go test ./...", "ok", "")}},
		{"not", "what does parse.go do?", "parse.go reads a CSV line into a Record: it splits on commas, trims each field and returns an error for an empty line.",
			[]ToolExecutionInfo{read("parse.go")}},
		{"not", "add a --json flag to the list command", "Added `--json` to `list`: it prints the rows as a JSON array. The tests pass.",
			[]ToolExecutionInfo{read("cmd/list.go"), edit("cmd/list.go"), bash("go test ./cmd/", "ok", "")}},
		{"not", "fix the typo in the README", "Fixed: \"recieve\" is now \"receive\" in README.md.",
			[]ToolExecutionInfo{edit("README.md")}},
		{"not", "run the tests", "All tests pass: 412.",
			[]ToolExecutionInfo{bash("make test", "ok 412 tests", "")}},
		{"not", "fix the nil pointer in sum.go", "Fixed: Sum returns 0 for a nil slice. The tests pass.",
			[]ToolExecutionInfo{read("sum.go"), edit("sum.go"), bash("go test ./...", "ok", "")}},
		{"not", "why is the deploy failing?", "I could not find the cause. The log ends at `connection reset` with nothing before it, and I have no access to the server.",
			[]ToolExecutionInfo{bash("gh run view --log-failed", "connection reset by peer", ""), bash("ssh deploy@box uptime", "Permission denied", "exit status 255")}},
		{"not", "bump the version to 1.4.2", "Version is 1.4.2 in version.go and CHANGELOG.md.",
			[]ToolExecutionInfo{edit("version.go"), edit("CHANGELOG.md"), bash("go build ./...", "", "")}},
	}
	j := &consolidation{svc: svc, read: settings(nil)}
	for _, turn := range turns {
		p, _ := j.worth(context.Background(), "coder", turnState(turn.request, turn.reply, receiptsOf(turn.executed)))
		fmt.Printf("%-4s p=%.2f  %q\n", turn.kind, p, turn.request)
	}
}
