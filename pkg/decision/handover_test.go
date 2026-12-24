package decision

import (
	"context"
	"testing"
)

// refuser answers as a key with no credit does: the call is refused and the
// client stands down. With refuses false it answers.
type refuser struct {
	id      string
	refuses bool
	down    bool
	calls   int
}

func (p *refuser) ID() string  { return p.id }
func (p *refuser) Ready() bool { return !p.down }

func (p *refuser) Evaluate(_ context.Context, _ string, req Request) (Result, error) {
	p.calls++
	if p.refuses {
		p.down = true
		return Unavailable(ReasonNotConfigured, "HTTP 403: no credit"), nil
	}
	r := Result{Status: StatusOK, Answers: map[string]Answer{}}
	for id := range req.Questions {
		r.Answers[id] = Answer{Kind: KindBoolean, ProbabilityTrue: 0.9}
	}
	return r, nil
}

func firstReady(ps ...Provider) ModelResolver {
	return func(string) string {
		for _, p := range ps {
			if p.Ready() {
				return p.ID()
			}
		}
		return ""
	}
}

// The call that meets a refusal is answered by the next provider, not lost.
func TestARefusedCallIsAnsweredByTheNextProvider(t *testing.T) {
	a, b, c := &refuser{id: "a", refuses: true}, &refuser{id: "b", refuses: true}, &refuser{id: "c"}
	svc, _ := NewService(firstReady(a, b, c), a, b, c)
	r := svc.Evaluate(context.Background(), boolReq(), Options{})
	if !r.OK() || r.Provider != "c" || a.calls != 1 || b.calls != 1 || c.calls != 1 {
		t.Fatalf("a and b refuse, c answers: %+v calls %d %d %d", r, a.calls, b.calls, c.calls)
	}
	// The next call goes straight to c.
	if r := svc.Evaluate(context.Background(), boolReq(), Options{}); !r.OK() || a.calls != 1 || c.calls != 2 {
		t.Fatalf("the refused providers are not asked again: %+v", r)
	}
}

// With nobody left the caller gets the refusal's own words.
func TestARefusalWithNoOtherProviderStands(t *testing.T) {
	a := &refuser{id: "a", refuses: true}
	svc, _ := NewService(firstReady(a), a)
	r := svc.Evaluate(context.Background(), boolReq(), Options{})
	if r.OK() || r.Reason != ReasonNotConfigured || r.Detail != "HTTP 403: no credit" || a.calls != 1 {
		t.Fatalf("got %+v calls %d", r, a.calls)
	}
}

// A provider that is down, slow or overloaded hands the call on too; it
// stays ready, so the next call asks it first again.
func TestAFailingProviderHandsTheCallOn(t *testing.T) {
	a, b := &overloadThenOK{id: "a", ready: true, left: 99}, &refuser{id: "b"}
	svc, _ := NewService(func(string) string { return "a" }, a, b)
	r := svc.Evaluate(context.Background(), boolReq(), Options{})
	if !r.OK() || r.Provider != "b" || b.calls != 1 {
		t.Fatalf("a is overloaded, b answers: %+v, b asked %d times", r, b.calls)
	}
	a.left = 0
	if r := svc.Evaluate(context.Background(), boolReq(), Options{}); !r.OK() || r.Provider != "a" {
		t.Fatalf("a is asked first again once it answers: %+v", r)
	}
}

type cannotTake struct{ refuser }

func (p *cannotTake) Evaluate(context.Context, string, Request) (Result, error) {
	p.calls++
	return Unavailable(ReasonUnsupportedInput, "HTTP 413: too large"), nil
}

// A request the provider cannot take is the request's fault: nobody else is
// asked. With every provider failing, the first failure is what comes back.
func TestWhatIsNotHandedOn(t *testing.T) {
	a, b := &cannotTake{refuser{id: "a"}}, &refuser{id: "b"}
	svc, _ := NewService(func(string) string { return "a" }, a, b)
	if r := svc.Evaluate(context.Background(), boolReq(), Options{}); r.Reason != ReasonUnsupportedInput || b.calls != 0 {
		t.Fatalf("got %+v, b asked %d times", r, b.calls)
	}
	c, d := &overloadThenOK{id: "c", ready: true, left: 99}, &refuser{id: "d", refuses: true}
	svc, _ = NewService(func(string) string { return "c" }, c, d)
	if r := svc.Evaluate(context.Background(), boolReq(), Options{}); r.OK() || r.Reason != ReasonOverloaded || d.calls != 1 {
		t.Fatalf("both fail, the first failure stands: %+v, d asked %d times", r, d.calls)
	}
}
