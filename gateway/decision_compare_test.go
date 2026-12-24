package gateway

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"memdoor/pkg/decision"
	"memdoor/pkg/decision/gemini"
	openaidecisions "memdoor/pkg/decision/openai"
	"memdoor/pkg/decision/systemone"
)

// The same decisions asked of every wired decision model (issue #484): how
// often each is right, how often it agrees with Jev, and how sure it is.
// Paid, a fraction of a cent a model, so it runs only when asked:
//
//	set -a; . ./.envrc; set +a
//	MEMDOOR_DECISION_COMPARE=1 go test ./gateway/ -run TestDecisionModelsCompared -v
//
// A model whose key is not in the environment is left out.

const compareTask = "Fix the bug where a refused API key makes the decision client retry on every call instead of standing down for ten minutes."

// compareHunks are judged for relevance to compareTask, as jgrep judges them.
var compareHunks = []struct {
	text string
	want bool
}{
	{"func (c *Client) refused(why string) {\n\tc.mu.Lock()\n\tc.refusedAt = time.Now()\n\tc.mu.Unlock()\n}", true},
	{"func (c *Client) Ready() bool {\n\treturn c.refusedAt.IsZero() || time.Since(c.refusedAt) > RefusalHold\n}", true},
	{"// RefusalHold is how long a client whose key was refused stays not-ready.\nRefusalHold = 10 * time.Minute", true},
	{"case code == http.StatusUnauthorized || code == http.StatusForbidden:\n\tc.refused(fmt.Sprintf(\"HTTP %d\", code))\n\treturn decision.Unavailable(decision.ReasonNotConfigured, detail), nil", true},
	{"if !p.Ready() {\n\treturn Unavailable(ReasonNotConfigured, fmt.Sprintf(\"provider %q is not ready\", p.ID()))\n}", true},
	{"func TestARefusedKeyStandsTheClientDown(t *testing.T) {\n\tc.refused(\"HTTP 403\")\n\tif c.Ready() {\n\t\tt.Fatal(\"still ready\")\n\t}\n}", true},
	{"func humanBytes(n int) string {\n\tif n < 1024 {\n\t\treturn fmt.Sprintf(\"%d B\", n)\n\t}\n\treturn fmt.Sprintf(\"%d KB\", n/1024)\n}", false},
	{"// The palette: colText for body text, colDim for secondary text, colRule for borders.\nvar colText = lipgloss.Color(\"252\")", false},
	{"func (s *Store) Search(q Query) (*Hits, error) {\n\tlimit := q.Limit\n\tif limit <= 0 {\n\t\tlimit = DefaultLimit\n\t}", false},
	{"cronCmd.Flags().String(\"schedule\", \"\", \"a cron expression, or every 20s\")", false},
	{"## Making a demo\nEvery demo on the site is a real session recorded from tmux, never a scripted animation.", false},
	{"func parseDaysDuration(s string) (time.Duration, bool) {\n\tif strings.HasSuffix(s, \"d\") {\n\t\treturn 0, false\n\t}\n\treturn time.ParseDuration(s)\n}", false},
}

// compareTurns are routed to a family of tools, as tool routing routes them.
var compareTurns = []struct{ text, want string }{
	{"what does RefusalHold do?", "answer"},
	{"rename the function refused to standDown everywhere and run the tests", "change"},
	{"how did we fix the flaky upload test last month?", "recall"},
	{"which command deployed the gateway last time?", "recall"},
	{"add a retry with backoff to the uploader and a test for it", "change"},
	{"thanks, that is all", "answer"},
}

var compareFamilies = []decision.Option{
	{Label: "answer", Description: "The turn can be answered by reading code or from what is already known. Nothing is changed."},
	{Label: "change", Description: "The turn asks for files to be edited, created, or commands run that change the project."},
	{Label: "recall", Description: "The turn asks about what was said or done in an earlier session."},
}

type comparedModel struct {
	name  string
	build func() (decision.Provider, error)
}

func comparedModels() []comparedModel {
	env := os.Getenv
	so := func(id, base, key, model string) func() (decision.Provider, error) {
		return func() (decision.Provider, error) {
			return systemone.New(systemone.Config{ProviderID: id, BaseURL: base, APIKey: key, Model: model})
		}
	}
	oa := func(id, base, key, model string) func() (decision.Provider, error) {
		return func() (decision.Provider, error) {
			return openaidecisions.New(openaidecisions.Config{ProviderID: id, BaseURL: base, APIKey: key, Model: model})
		}
	}
	orKey := env("OPEN_ROUTER_API_KEY")
	if orKey == "" {
		orKey = env("OPENROUTER_API_KEY")
	}
	all := []struct {
		name, key string
		build     func() (decision.Provider, error)
	}{
		{"Jev on OpenRouter", orKey, so("openrouter", "https://openrouter.ai/api/alpha/decisions", orKey, "~typesafe/jev-latest")},
		{"Jev on AI/ML API", env("AIMLAPI_API_KEY"), so("aimlapi", "https://api.aimlapi.com/v1/decisions", env("AIMLAPI_API_KEY"), "typesafe/jev")},
		{"Jev on LLM Gateway", env("LLMGATEWAY_API_KEY"), oa("llmgateway", "https://api.llmgateway.io/v1", env("LLMGATEWAY_API_KEY"), "typesafe/jev")},
		{"gpt-6-luna on OpenAI", env("OPENAI_API_KEY"), oa("openai", "https://api.openai.com/v1", env("OPENAI_API_KEY"), "gpt-6-luna")},
		{"gemini-decision-1", env("GEMINI_API_KEY"), func() (decision.Provider, error) { return gemini.New(gemini.Config{APIKey: env("GEMINI_API_KEY")}) }},
		{"clef-flash on EUrouter", env("EUROUTER_API_KEY"), so("eurouter", "https://api.eurouter.ai/api/v1/systemone", env("EUROUTER_API_KEY"), "clef-flash")},
		{"metis on EUrouter", env("EUROUTER_API_KEY"), so("eurouter", "https://api.eurouter.ai/api/v1/systemone", env("EUROUTER_API_KEY"), "metis")},
		{"elephant 9B on Baseten", env("BASETEN_API_KEY"), so("baseten", "https://inference.baseten.co/v1/systemone", env("BASETEN_API_KEY"), "decision-models/baseten-elephant-9b-latest")},
		{"joey 2B on Baseten", env("BASETEN_API_KEY"), so("baseten", "https://inference.baseten.co/v1/systemone", env("BASETEN_API_KEY"), "decision-models/baseten-joey-2b-latest")},
	}
	var out []comparedModel
	for _, m := range all {
		if m.key != "" {
			out = append(out, comparedModel{m.name, m.build})
		}
	}
	return out
}

// comparedAnswers is one model's answer to every case, in case order: the
// answer as a label, and how sure it was.
type comparedAnswers struct {
	label []string
	sure  []float64
	ms    int64
	err   string
}

func askCompared(p decision.Provider) comparedAnswers {
	var out comparedAnswers
	hunks := decision.Request{State: "An agent is working on this task:\n" + compareTask, Questions: map[string]decision.Question{}}
	for i, h := range compareHunks {
		q, _ := decision.Boolean("Is this hunk of code relevant to the task?\n"+h.text, "It is code the fix must read or change.", "It is unrelated to the task.")
		hunks.Questions[fmt.Sprintf("h%02d", i)] = q
	}
	turns := decision.Request{State: "A person is talking to a coding agent. Each question is one thing they typed.", Questions: map[string]decision.Question{}}
	for i, tn := range compareTurns {
		q, _ := decision.Choice("Which kind of turn is this?\n"+tn.text, compareFamilies)
		turns.Questions[fmt.Sprintf("t%02d", i)] = q
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := time.Now()
	hr, err := p.Evaluate(ctx, "", hunks)
	if err == nil && !hr.OK() {
		err = fmt.Errorf("%s: %s", hr.Reason, hr.Detail)
	}
	var tr decision.Result
	if err == nil {
		if tr, err = p.Evaluate(ctx, "", turns); err == nil && !tr.OK() {
			err = fmt.Errorf("%s: %s", tr.Reason, tr.Detail)
		}
	}
	out.ms = time.Since(start).Milliseconds() / 2
	if err != nil {
		out.err = strings.Join(strings.Fields(err.Error()), " ")
		return out
	}
	for i := range compareHunks {
		p := hr.Answers[fmt.Sprintf("h%02d", i)].ProbabilityTrue
		out.label = append(out.label, fmt.Sprint(p >= 0.5))
		out.sure = append(out.sure, max(p, 1-p))
	}
	for i := range compareTurns {
		a := tr.Answers[fmt.Sprintf("t%02d", i)]
		out.label = append(out.label, a.Choice)
		out.sure = append(out.sure, a.Confidence)
	}
	return out
}

func TestDecisionModelsCompared(t *testing.T) {
	if os.Getenv("MEMDOOR_DECISION_COMPARE") == "" {
		t.Skip("paid: set MEMDOOR_DECISION_COMPARE=1 with the providers' keys in the environment")
	}
	var want []string
	for _, h := range compareHunks {
		want = append(want, fmt.Sprint(h.want))
	}
	for _, tn := range compareTurns {
		want = append(want, tn.want)
	}
	models := comparedModels()
	answers := map[string]comparedAnswers{}
	for _, m := range models {
		p, err := m.build()
		if err != nil {
			answers[m.name] = comparedAnswers{err: err.Error()}
			continue
		}
		answers[m.name] = askCompared(p)
	}
	var ref []string
	if len(models) > 0 {
		ref = answers[models[0].name].label
	}
	type row struct {
		name                    string
		right, agree, unsure, n int
		sure                    float64
		ms                      int64
		err                     string
	}
	var rows []row
	for _, m := range models {
		a := answers[m.name]
		r := row{name: m.name, ms: a.ms, err: a.err, n: len(want)}
		for i := range a.label {
			if a.label[i] == want[i] {
				r.right++
			}
			if i < len(ref) && a.label[i] == ref[i] {
				r.agree++
			}
			if a.sure[i] < 0.6 {
				r.unsure++
			}
			r.sure += a.sure[i]
		}
		if len(a.label) > 0 {
			r.sure /= float64(len(a.label))
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].right > rows[j].right })
	t.Logf("| Model | Right of %d | Agrees with %s | Mean confidence | Under 0.6 | ms a call |", len(want), models[0].name)
	t.Logf("|---|---|---|---|---|---|")
	for _, r := range rows {
		if r.err != "" {
			t.Logf("| %s | failed: %.120s | | | | |", r.name, r.err)
			continue
		}
		t.Logf("| %s | %d | %d | %.2f | %d | %d |", r.name, r.right, r.agree, r.sure, r.unsure, r.ms)
	}
}
