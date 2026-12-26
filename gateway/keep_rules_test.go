package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"memdoor/gateway/infra"
	"memdoor/gateway/providers"
	"memdoor/internal/testenv"
	"memdoor/pkg/decision"
	"memdoor/pkg/notes"
	sharedctx "memdoor/pkg/shared/context"
)

// ruleJudge answers the keeper's questions: whether the message is a rule,
// how the new rule stands to a kept one (by its text), and which sections
// contradict it.
type ruleJudge struct {
	mu       sync.Mutex
	lasting  float64
	stands   map[string]string
	against  string
	down     bool
	asked    []string // purposes
	lastSeen string   // the state of the last request
}

func (j *ruleJudge) Evaluate(_ context.Context, req decision.Request, opts decision.Options) decision.Result {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.asked = append(j.asked, opts.Purpose)
	j.lastSeen = req.State
	if j.down {
		return decision.Unavailable(decision.ReasonNotConfigured, "")
	}
	answers := map[string]decision.Answer{}
	for id, q := range req.Questions {
		a := decision.Answer{Kind: q.Kind, ProbabilityTrue: 0.05, Choice: ruleUnrelated}
		if id == "lasting" {
			a.ProbabilityTrue = j.lasting
		}
		if j.against != "" && strings.Contains(q.Instructions, j.against) {
			a.ProbabilityTrue = 0.95
		}
		for old, how := range j.stands {
			if strings.HasSuffix(q.Instructions, old) {
				a.Choice = how
			}
		}
		answers[id] = a
	}
	return decision.Result{Status: decision.StatusOK, Answers: answers}
}

const (
	correction = "@coder that is wrong, code in this package does not panic"
	reworded   = "Code in this package returns errors and does not panic."
)

type ruleTurn struct {
	setting string
	judge   *ruleJudge
	message string
	file    string // AGENTS.md before the turn
	during  func(path string)
	reword  func(context.Context, string, string) (string, error)
	ctx     func(context.Context) context.Context
}

// run plays one turn through the keeper: AGENTS.md after it, and the line shown.
func (r ruleTurn) run(t *testing.T) (file, line string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if r.file == "" {
		r.file = "# Project\n"
	}
	if err := os.WriteFile(path, []byte(r.file), 0o644); err != nil {
		t.Fatal(err)
	}
	if r.message == "" {
		r.message = correction
	}
	if r.reword == nil {
		r.reword = func(context.Context, string, string) (string, error) { return reworded, nil }
	}
	k := &ruleKeeper{svc: r.judge, reword: r.reword, book: notes.NewMarkdownRuleBook(), read: func(key string) string {
		if key == settingKeepRules {
			return r.setting
		}
		return ""
	}}
	ctx := context.WithValue(context.Background(), sharedctx.FromPersonKey, true)
	ctx = context.WithValue(ctx, sharedctx.WorkdirKey, dir)
	if r.ctx != nil {
		ctx = r.ctx(ctx)
	}
	w := k.watch(ctx, "coder", r.message, true)
	if r.during != nil {
		r.during(path)
	}
	line = w.keep(ctx)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), line
}

func TestARuleTheCoderDidNotKeepIsKept(t *testing.T) {
	file, line := ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.95}}.run(t)
	if !strings.Contains(file, notes.RulesHeading+"\n\n- "+reworded+"\n") {
		t.Errorf("the rule is not in AGENTS.md:\n%s", file)
	}
	if line != "Rule kept in AGENTS.md: "+reworded {
		t.Errorf("the window must show the rule and the file: %q", line)
	}
}

// With a decision model the keeper is on unless the workspace says off.
func TestRulesAreKeptByDefault(t *testing.T) {
	file, line := ruleTurn{judge: &ruleJudge{lasting: 0.95}}.run(t)
	if !strings.Contains(file, "- "+reworded) || line == "" {
		t.Errorf("an unset setting is on: %q\n%s", line, file)
	}
}

func TestARuleIsKeptAsTypedWhenTheRewordingFails(t *testing.T) {
	typed := "that is wrong, code in this package does not panic"
	for name, reword := range map[string]func(context.Context, string, string) (string, error){
		"an error":       func(context.Context, string, string) (string, error) { return "", errors.New("down") },
		"several lines":  func(context.Context, string, string) (string, error) { return "Sure:\nNo panics.", nil },
		"far too long":   func(context.Context, string, string) (string, error) { return strings.Repeat("x", 400), nil },
		"nothing at all": func(context.Context, string, string) (string, error) { return " ", nil },
	} {
		t.Run(name, func(t *testing.T) {
			file, _ := ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.95}, reword: reword}.run(t)
			if !strings.Contains(file, "- "+typed+"\n") {
				t.Errorf("want the sentence as typed:\n%s", file)
			}
		})
	}
}

func TestARuleTheCoderKeptIsNotKeptTwice(t *testing.T) {
	book := notes.NewMarkdownRuleBook()
	file, line := ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.95},
		during: func(path string) { _ = book.Add(path, "Never panic here.") }}.run(t)
	if got := notes.RulesIn(file); len(got) != 1 || got[0] != "Never panic here." || line != "" {
		t.Errorf("one rule, the coder's: %q, line %q", got, line)
	}
	// The coder edited the file its own way.
	file, _ = ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.95},
		during: func(path string) { _ = os.WriteFile(path, []byte("# Project\n\nNo panics.\n"), 0o644) }}.run(t)
	if strings.Contains(file, reworded) {
		t.Errorf("the coder already wrote it:\n%s", file)
	}
	// It was kept in an earlier conversation.
	file, _ = ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.95, stands: map[string]string{"Never panic here.": ruleSame}},
		file: notes.RulesHeading + "\n\n- Never panic here.\n"}.run(t)
	if got := notes.RulesIn(file); len(got) != 1 {
		t.Errorf("the same rule twice: %q", got)
	}
}

func TestAContradictedRuleIsReplaced(t *testing.T) {
	before := "# Project\n\n## Style\n\nPanic on bad input.\n\n" + notes.RulesHeading + "\n\n- Panic on bad input.\n- No new deps.\n"
	want := strings.Replace(before, "- Panic on bad input.", "- "+reworded, 1)
	judge := func() *ruleJudge {
		return &ruleJudge{lasting: 0.95, stands: map[string]string{"Panic on bad input.": ruleContradicts}, against: "## Style"}
	}
	file, line := ruleTurn{setting: "on", judge: judge(), file: before}.run(t)
	if file != want {
		t.Errorf("got:\n%s\nwant:\n%s", file, want)
	}
	for _, s := range []string{reworded, "Replaced: Panic on bad input.", `AGENTS.md says otherwise under "Style"`} {
		if !strings.Contains(line, s) {
			t.Errorf("the window must show %q: %s", s, line)
		}
	}
	// The same when the coder kept the new rule beside the old one.
	file, line = ruleTurn{setting: "on", judge: judge(), file: before,
		during: func(path string) { _ = notes.NewMarkdownRuleBook().Add(path, reworded) }}.run(t)
	if got := notes.RulesIn(file); strings.Join(got, "|") != "No new deps.|"+reworded || !strings.Contains(line, "Replaced: Panic") {
		t.Errorf("rules %q, line %q", got, line)
	}
}

func TestNothingIsKept(t *testing.T) {
	yes := func() *ruleJudge { return &ruleJudge{lasting: 0.95} }
	for name, c := range map[string]struct {
		turn  ruleTurn
		asked int
	}{
		"one-off instruction": {ruleTurn{setting: "on", judge: &ruleJudge{lasting: 0.2}, message: "no, rename it to Total"}, 1},
		"setting off":         {ruleTurn{setting: "off", judge: yes()}, 0},
		"shadow":              {ruleTurn{setting: "shadow", judge: yes()}, 1},
		"no decision model":   {ruleTurn{setting: "on", judge: &ruleJudge{down: true}}, 1},
		"a skill":             {ruleTurn{setting: "on", judge: yes(), message: "@coder /review main.go"}, 0},
		"not from a person": {ruleTurn{setting: "on", judge: yes(), ctx: func(ctx context.Context) context.Context {
			return context.WithValue(ctx, sharedctx.FromPersonKey, false)
		}}, 0},
		"plan mode": {ruleTurn{setting: "on", judge: yes(), ctx: func(ctx context.Context) context.Context {
			return context.WithValue(ctx, sharedctx.PermissionModeKey, permissionModePlan)
		}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			file, line := c.turn.run(t)
			if file != "# Project\n" || line != "" {
				t.Errorf("nothing may be written or shown: %q\n%s", line, file)
			}
			if len(c.turn.judge.asked) != c.asked {
				t.Errorf("asked %v, want %d", c.turn.judge.asked, c.asked)
			}
		})
	}
}

func TestASecretInTheMessageIsNotKept(t *testing.T) {
	const key = "sk-proj-abcdefghijklmnopqrstuvwxyz0123"
	judge := &ruleJudge{lasting: 0.95}
	file, line := ruleTurn{setting: "on", judge: judge, message: "always deploy with API_KEY=" + key,
		reword: func(_ context.Context, _, message string) (string, error) { return message, nil }}.run(t)
	if strings.Contains(file+line+judge.lastSeen, key) {
		t.Errorf("the key left the message: %q\n%s", line, file)
	}
}

// The whole turn: the coder answers without a tool call, and the rule is in
// AGENTS.md and in the reply the window shows.
func TestATurnKeepsTheRule(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	ar, err := NewAgentRuntime("", false)
	if err != nil {
		t.Skipf("runtime unavailable here: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		say := "Fixed."
		if strings.Contains(string(body), rewordRuleSystem) {
			say = reworded
			if !strings.Contains(string(body), `"effort":"low"`) {
				t.Errorf("one sentence is worded at low effort: %s", body)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": say}, "finish_reason": "stop"}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
	}))
	defer srv.Close()
	t.Setenv("OPEN_ROUTER_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	if err := providers.SaveProvider(providers.ProviderSpec{ID: "openrouter", API: providers.APIOpenRouter, Base: srv.URL, Key: "sk-test"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providers.ClearRemoteEngine() })
	if err := providers.SetRemoteEngine(providers.RemoteEngine{Name: providers.ByokEngineName, Endpoint: srv.URL + "/chat/completions",
		Model: "z-ai/glm-5.3-flash", APIKey: "sk-test", Byok: true, CtxLen: 262_144}); err != nil {
		t.Fatal(err)
	}
	ar.SetRuleKeeper(&ruleKeeper{svc: &ruleJudge{lasting: 0.95}, reword: ar.rewordRule, book: notes.NewMarkdownRuleBook(),
		read: func(string) string { return "on" }})
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte("# Project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), sharedctx.BuddyToolsKey, []string{"read_file"})
	ctx = context.WithValue(ctx, sharedctx.WorkdirKey, dir)
	ctx = context.WithValue(ctx, sharedctx.FromPersonKey, true)
	ctx = context.WithValue(ctx, "buddy_agent_name", "coder") //nolint:staticcheck // the key the agent runtime reads
	resp, err := ar.ProcessMessage(ctx, correction, &Session{ID: "workspace:w:channel:c", Metadata: map[string]interface{}{}}, "run-rule", "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "- "+reworded) {
		t.Errorf("the rule is not in AGENTS.md:\n%s", raw)
	}
	if !strings.Contains(resp.Text, "Rule kept in AGENTS.md: "+reworded) {
		t.Errorf("the window does not show it:\n%s", resp.Text)
	}
}

// watchTwo is a keeper with two turns watched in one project.
func watchTwo(t *testing.T, during func(path string)) (rules []string, first, second string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte("# Project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	k := &ruleKeeper{svc: &ruleJudge{lasting: 0.95}, book: notes.NewMarkdownRuleBook(), read: func(string) string { return "" }}
	ctx := context.WithValue(context.Background(), sharedctx.FromPersonKey, true)
	ctx = context.WithValue(ctx, sharedctx.WorkdirKey, dir)
	stopped, cancel := context.WithCancel(ctx)
	one := k.watch(stopped, "coder", "Never panic.", true)
	cancel()
	two := k.watch(ctx, "coder", "Tests are table driven.", true)
	first = one.keep(context.WithoutCancel(stopped))
	if during != nil {
		during(path)
	}
	second = two.keep(ctx)
	if len(k.open) != 0 {
		t.Errorf("a turn that ended is still watched: %d", len(k.open))
	}
	raw, _ := os.ReadFile(path)
	return notes.RulesIn(string(raw)), first, second
}

// An interrupted turn's rule is written while the next turn runs: it is
// neither lost nor taken for the next turn's own.
func TestAnInterruptedTurnsRuleDoesNotHideTheNextOne(t *testing.T) {
	rules, first, second := watchTwo(t, nil)
	if strings.Join(rules, "|") != "Never panic.|Tests are table driven." || first == "" || second == "" {
		t.Errorf("both rules are kept and shown: %q, %q, %q", rules, first, second)
	}
	// The next turn's coder keeps its rule itself.
	rules, _, second = watchTwo(t, func(path string) { _ = notes.NewMarkdownRuleBook().Add(path, "Table-driven tests.") })
	if strings.Join(rules, "|") != "Never panic.|Table-driven tests." || second != "" {
		t.Errorf("the coder's own rule is kept once: %q, %q", rules, second)
	}
}

// The whole turn, cancelled as Esc does: the rule is kept, and the window is
// told in an event of a run that has not ended.
func TestAnInterruptedTurnKeepsTheRule(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	ar, err := NewAgentRuntime("", false)
	if err != nil {
		t.Skipf("runtime unavailable here: %v", err)
	}
	ctx, esc := context.WithCancel(context.Background())
	defer esc()
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		esc() // while the model answers
		<-r.Context().Done()
	}))
	defer srv.Close()
	t.Setenv("OPEN_ROUTER_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	if err := providers.SaveProvider(providers.ProviderSpec{ID: "openrouter", API: providers.APIOpenRouter, Base: srv.URL, Key: "sk-test"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providers.ClearRemoteEngine() })
	if err := providers.SetRemoteEngine(providers.RemoteEngine{Name: providers.ByokEngineName, Endpoint: srv.URL + "/chat/completions",
		Model: "z-ai/glm-5.3-flash", APIKey: "sk-test", Byok: true, CtxLen: 262_144}); err != nil {
		t.Fatal(err)
	}
	shown := make(chan infra.AgentEvent, 1)
	ar.events.OnEvent(func(e infra.AgentEvent) {
		if e.Data["event"] == ruleKeptEvent {
			shown <- e
		}
	})
	ar.SetRuleKeeper(&ruleKeeper{svc: &ruleJudge{lasting: 0.95}, book: notes.NewMarkdownRuleBook(), read: func(string) string { return "" },
		reword: func(ctx context.Context, _, _ string) (string, error) { return reworded, ctx.Err() }})
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte("# Project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, sharedctx.BuddyToolsKey, []string{"read_file"})
	ctx = context.WithValue(ctx, sharedctx.WorkdirKey, dir)
	ctx = context.WithValue(ctx, sharedctx.FromPersonKey, true)
	ctx = context.WithValue(ctx, "buddy_agent_name", "coder") //nolint:staticcheck // the key the agent runtime reads
	if _, err := ar.ProcessMessage(ctx, correction, &Session{ID: "workspace:w:channel:c", Metadata: map[string]interface{}{}}, "run-esc", ""); err == nil {
		t.Fatal("premise: the turn was interrupted")
	}
	select {
	case e := <-shown:
		if e.RunID == "run-esc" || e.SessionID != "workspace:w:channel:c" || e.Data["state"] != "Rule kept in AGENTS.md: "+reworded {
			t.Errorf("the window's event: %+v", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the window was never told")
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "- "+reworded) {
		t.Errorf("the rule is not in AGENTS.md:\n%s", raw)
	}
}
