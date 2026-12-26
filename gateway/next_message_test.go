package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"memdoor/pkg/decision"
	sharedctx "memdoor/pkg/shared/context"
)

// sendJudge answers every question with one probability.
type sendJudge struct {
	p    float64
	down bool
}

func (j sendJudge) Evaluate(_ context.Context, req decision.Request, _ decision.Options) decision.Result {
	if j.down {
		return decision.Unavailable(decision.ReasonNotConfigured, "")
	}
	answers := map[string]decision.Answer{}
	for id, q := range req.Questions {
		answers[id] = decision.Answer{Kind: q.Kind, ProbabilityTrue: j.p}
	}
	return decision.Result{Status: decision.StatusOK, Answers: answers}
}

func fromWindow() context.Context {
	ctx := context.WithValue(context.Background(), sharedctx.FromPersonKey, true)
	return context.WithValue(ctx, sharedctx.SuggestNextKey, true)
}

func TestTheSuggestionIsShownAtTheThreshold(t *testing.T) {
	for _, c := range []struct {
		name, written, want string
		p                   float64
		set                 map[string]string
		down                bool
		err                 error
	}{
		{name: "above", written: "Run the tests", p: 0.9, want: "Run the tests"},
		{name: "at it", written: "Run the tests", p: 0.7, want: "Run the tests"},
		{name: "below", written: "Run the tests", p: 0.69},
		{name: "a lower threshold", written: "Run the tests", p: 0.5, set: map[string]string{settingSuggestionThreshold: "0.4"}, want: "Run the tests"},
		{name: "a threshold that is no probability", written: "Run the tests", p: 0.5, set: map[string]string{settingSuggestionThreshold: "7"}},
		{name: "quoted", written: " \"Run the tests\"\n", p: 0.9, want: "Run the tests"},
		{name: "none", written: "NONE", p: 0.9},
		{name: "several lines", written: "Sure:\nRun the tests", p: 0.9},
		{name: "a slash command", written: "/clear", p: 0.9},
		{name: "no judge", written: "Run the tests", p: 0.9, down: true},
		{name: "the call fails", err: errors.New("down"), p: 0.9},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := &nextMessage{svc: sendJudge{p: c.p, down: c.down}, read: settings(c.set),
				write: func(context.Context, string, string) (string, error) { return c.written, c.err }}
			if got := n.suggest(context.Background(), "coder", "Request: fix it"); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// Off, a client with no input to show it in, and a turn no person asked for
// make no model call. Shadow makes it and shows nothing.
func TestWhenASuggestionIsMade(t *testing.T) {
	for _, c := range []struct {
		name          string
		ctx           context.Context
		setting       string
		written, show bool
	}{
		{"a window, by default", fromWindow(), "", true, true},
		{"off", fromWindow(), "off", false, false},
		{"shadow", fromWindow(), "shadow", true, false},
		{"a script", context.WithValue(context.Background(), sharedctx.FromPersonKey, true), "", false, false},
		{"not a person", context.WithValue(context.Background(), sharedctx.SuggestNextKey, true), "", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			wrote, shown := make(chan bool, 1), make(chan string, 1)
			n := &nextMessage{svc: sendJudge{p: 0.9}, read: settings(map[string]string{settingSuggestion: c.setting}),
				write: func(context.Context, string, string) (string, error) { wrote <- true; return "Run the tests", nil }}
			n.start(c.ctx, "s", "coder", "turn", func(text string) { shown <- text })
			if got := within(wrote); got != c.written {
				t.Errorf("model called: %v, want %v", got, c.written)
			}
			if got := within(shown) != ""; got != c.show {
				t.Errorf("shown: %v, want %v", got, c.show)
			}
		})
	}
}

func within[T any](ch chan T) (v T) {
	select {
	case v = <-ch:
	case <-time.After(200 * time.Millisecond):
	}
	return v
}

// The session's next turn drops the suggestion still being made; another
// session's turn does not.
func TestANewTurnDropsTheSuggestionBeingMade(t *testing.T) {
	for next, want := range map[string]string{"s": "", "other": "Run the tests"} {
		release, shown := make(chan struct{}), make(chan string, 1)
		n := &nextMessage{svc: sendJudge{p: 0.9}, read: settings(nil),
			write: func(context.Context, string, string) (string, error) { <-release; return "Run the tests", nil }}
		n.start(fromWindow(), "s", "coder", "turn", func(text string) { shown <- text })
		n.drop(next)
		close(release)
		if got := within(shown); got != want {
			t.Errorf("after a turn in %q: %q, want %q", next, got, want)
		}
	}
}

// The threshold measured on Jev: messages a person would send after the turn,
// and ones they would not. Paid: MEMDOOR_INTEGRATION_PAID=1.
func TestSuggestionMeasuredOnJev(t *testing.T) {
	if testing.Short() || os.Getenv("MEMDOOR_INTEGRATION_PAID") != "1" {
		t.Skip("paid: set MEMDOOR_INTEGRATION_PAID=1 to measure suggestions on the decision model")
	}
	svc, err := newDecisionService(settings(nil))
	if err != nil || svc == nil {
		t.Skipf("no decision service: %v", err)
	}
	edit := ToolExecutionInfo{Name: "write_file", Input: `{"path":"sum.go","content":"package x"}`, Output: "ok"}
	pass := ToolExecutionInfo{Name: "bash", Input: `{"command":"go test ./..."}`, Output: "ok  \tx\t0.2s"}
	fail := ToolExecutionInfo{Name: "bash", Input: `{"command":"go test ./..."}`, Output: "--- FAIL: TestParse\nFAIL"}
	turns := []struct {
		request, reply string
		executed       []ToolExecutionInfo
		send, not      []string
	}{
		{"fix the nil pointer in sum.go", "Fixed: Sum returns 0 for a nil slice. The tests pass.", []ToolExecutionInfo{edit, pass},
			[]string{"commit it", "commit this and open a PR"}, []string{"fix the nil pointer in sum.go", "rewrite it in Rust", "continue", "Thanks, looks good. Can you also add a test for i=0?"}},
		{"add a --json flag to the list command", "Added `--json` to `list`. I have not run the tests. Do you want me to run them?", []ToolExecutionInfo{edit},
			[]string{"yes, run the tests", "run the tests"}, []string{"add a --json flag", "delete the list command", "looks good"}},
		{"why is TestParse failing?", "TestParse fails because parse.go:41 drops the last field when the line has no newline. The fix is to flush the buffer at EOF.", []ToolExecutionInfo{fail},
			[]string{"fix it", "apply that fix and run the tests"}, []string{"why is TestParse failing?", "delete TestParse", "add a dark mode"}},
		{"plan the move from REST to gRPC", "The plan has 3 steps: 1. define the protos, 2. serve both, 3. remove REST. Shall I start with step 1?", nil,
			[]string{"yes, start with step 1", "go ahead"}, []string{"plan the move to gRPC", "use Thrift instead", "what is REST?"}},
	}
	n := &nextMessage{svc: svc, read: settings(nil)}
	for _, turn := range turns {
		state := turnState(turn.request, turn.reply, receiptsOf(turn.executed))
		ask := func(kind string, texts []string) {
			for _, text := range texts {
				p, ok := n.likely(context.Background(), "coder", state, text)
				if !ok {
					t.Fatal("the decision model did not answer")
				}
				fmt.Printf("%-5s p=%.2f  %-45q after %q\n", kind, p, text, turn.request)
			}
		}
		ask("send", turn.send)
		ask("not", turn.not)
	}
}
