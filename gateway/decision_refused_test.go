package gateway

import (
	"context"
	"testing"
	"time"

	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
)

// refusable is a decision provider that can be standing down.
type refusable struct {
	id      string
	refused bool
}

func (r refusable) ID() string  { return r.id }
func (r refusable) Ready() bool { return !r.refused }
func (r refusable) Evaluate(context.Context, string, decision.Request) (decision.Result, error) {
	return decision.Result{Status: decision.StatusOK}, nil
}
func (r refusable) Refusal() (decision.Refusal, bool) {
	return decision.Refusal{Why: "HTTP 403: no credit", Until: time.Now().Add(time.Minute)}, r.refused
}

// With two decision providers and one refused, the other judges and the
// refused one is named with its reason (#484).
func TestARefusedProviderIsNamedAndTheNextJudges(t *testing.T) {
	vercel, aimlapi := refusable{id: "vercel", refused: true}, refusable{id: "aimlapi"}
	svc, err := decision.NewService(func(string) string {
		for _, p := range []decision.Provider{vercel, aimlapi} {
			if p.Ready() {
				return p.ID()
			}
		}
		return ""
	}, vercel, aimlapi)
	if err != nil {
		t.Fatal(err)
	}
	if j, ok := decisionJudgeOf(svc); !ok || j.Provider != "aimlapi" {
		t.Fatalf("the provider that is not refused judges: %+v %v", j, ok)
	}
	refs := decisionRefusalsOf(svc)
	if len(refs) != 1 || refs[0].Provider != "vercel" || refs[0].Why != "HTTP 403: no credit" {
		t.Fatalf("refusals: %+v", refs)
	}
	if got := firstRefusal(svc); got != "vercel: HTTP 403: no credit" {
		t.Fatalf("the window's line: %q", got)
	}
}

type modelSetter struct{ model string }

func (m *modelSetter) SetModel(s string) { m.model = s }

// The built-in decision model stays when the provider's list names it or
// marks none; a list without it switches to the first it names (#484).
func TestTheDecisionModelIsConfirmedAgainstTheList(t *testing.T) {
	t.Cleanup(func() { listDecisionModels = nil })
	for _, tc := range []struct {
		name string
		list []string
		want string
	}{
		{"listed", []string{"other", "built-in"}, ""},
		{"the list marks none", nil, ""},
		{"renamed", []string{"jev-2", "jev-2-mini"}, "jev-2"},
	} {
		listDecisionModels = func(context.Context, providers.Provider) ([]string, error) { return tc.list, nil }
		m := &modelSetter{}
		confirmDecisionModel(providers.Provider{ID: "aimlapi"}, "built-in", m)
		if m.model != tc.want {
			t.Errorf("%s: model set to %q, want %q", tc.name, m.model, tc.want)
		}
	}
}
