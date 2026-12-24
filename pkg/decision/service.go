package decision

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Service is the one entry point consumers call. It resolves the configured
// model, picks the provider, bounds the wait, and never substitutes a chat
// completion when the provider is missing.
type Service interface {
	Evaluate(ctx context.Context, req Request, opts Options) Result
}

// ModelResolver returns the decision model reference in force for an agent
// ("" when nothing is configured). Duck-typed so the package owns no
// repository import.
type ModelResolver func(agentID string) string

// Providers lists what a Service can route to, for status displays.
type Providers interface {
	Providers() []Provider
}

type service struct {
	resolve   ModelResolver
	providers map[string]Provider
	order     []Provider
	slots     map[string]chan struct{} // provider id -> its requests in flight, for one that serves few (parallel.go)
}

// NewService builds a Service over the given providers. Fail-fast: a nil
// resolver or a duplicate provider id is a wiring bug, not a runtime state.
func NewService(resolve ModelResolver, providers ...Provider) (Service, error) {
	if resolve == nil {
		return nil, errors.New("decision: nil model resolver")
	}
	s := &service{resolve: resolve, providers: map[string]Provider{}, slots: map[string]chan struct{}{}}
	for _, p := range providers {
		if p == nil || p.ID() == "" {
			return nil, errors.New("decision: provider without an id")
		}
		if _, dup := s.providers[p.ID()]; dup {
			return nil, fmt.Errorf("decision: duplicate provider %q", p.ID())
		}
		s.providers[p.ID()] = p
		s.order = append(s.order, p)
		if n := fewSlots(p); n > 0 {
			s.slots[p.ID()] = make(chan struct{}, n)
		}
	}
	return s, nil
}

func (s *service) Providers() []Provider { return append([]Provider(nil), s.order...) }

// Availability reports, without a network call, whether an Evaluate for
// agentID would reach a ready provider.
type Availability interface {
	Available(agentID string) bool
}

func (s *service) Available(agentID string) bool {
	ref, disabled, err := ParseModelRef(s.resolve(agentID))
	if err != nil || disabled || ref.Provider == "" {
		return false
	}
	p, ok := s.providers[ref.Provider]
	return ok && p.Ready()
}

// Judging names, without a network call, the provider an Evaluate for
// agentID would reach and the model asked of it ("" is the provider's own).
type Judging interface {
	Judge(agentID string) (Provider, string, bool)
}

func (s *service) Judge(agentID string) (Provider, string, bool) {
	ref, disabled, err := ParseModelRef(s.resolve(agentID))
	if err != nil || disabled || ref.Provider == "" {
		return nil, "", false
	}
	p, ok := s.providers[ref.Provider]
	if !ok || !p.Ready() {
		return nil, "", false
	}
	return p, ref.Model, true
}

func (s *service) Evaluate(ctx context.Context, req Request, opts Options) Result {
	if err := req.Validate(); err != nil {
		return Unavailable(ReasonUnsupportedInput, err.Error())
	}
	// A PROVIDER THAT FAILS THE CALL HANDS IT ON (the maintainer, 2026-12-24:
	// "it should be gracefully switching to a working decision model"). A
	// key with no credit answers 402 or 403, a local runtime is not
	// running, an upstream is down or slow: the call goes to the next
	// provider that is ready, the resolver's choice first, then the others
	// in the order they were registered. Until then the call that met the
	// failure came back unanswered, and only a refusal moved the next call.
	// Each provider is asked once. A request no provider can take
	// (unsupported input) and a caller whose own time is up stop here.
	ref, p, unavailable := s.pick(opts.AgentID)
	if unavailable != nil {
		return *unavailable
	}
	model := ref.Model
	asked := map[string]bool{}
	var first *Result
	for {
		asked[p.ID()] = true
		res := s.ask(ctx, p, model, req, opts)
		if res.OK() || !handsOn(res.Reason) || ctx.Err() != nil {
			return res
		}
		if first == nil {
			first = &res
		}
		if p, model = s.next(opts.AgentID, asked); p == nil {
			return *first
		}
	}
}

// handsOn reports whether a failure is the provider's, so that another
// provider may answer the same request.
func handsOn(r Reason) bool {
	switch r {
	case ReasonNotConfigured, ReasonOverloaded, ReasonDeadline, ReasonProviderError:
		return true
	}
	return false
}

// next is the provider to ask after a failure: the resolver's choice when it
// moved on (a refused client stands down), else the first ready provider not
// asked yet, on its own default model.
func (s *service) next(agentID string, asked map[string]bool) (Provider, string) {
	if ref, p, unavailable := s.pick(agentID); unavailable == nil && !asked[p.ID()] {
		return p, ref.Model
	}
	for _, p := range s.order {
		if !asked[p.ID()] && p.Ready() {
			return p, ""
		}
	}
	return nil, ""
}

// pick resolves the provider that answers now, or says why none does.
func (s *service) pick(agentID string) (ModelRef, Provider, *Result) {
	no := func(reason Reason, detail string) (ModelRef, Provider, *Result) {
		r := Unavailable(reason, detail)
		return ModelRef{}, nil, &r
	}
	ref, disabled, err := ParseModelRef(s.resolve(agentID))
	switch {
	case err != nil:
		return no(ReasonNotConfigured, err.Error())
	case disabled:
		return no(ReasonDisabled, "decisions are off")
	case ref.Provider == "":
		return no(ReasonNotConfigured, "no decision model: it runs on an OpenRouter key (OPENROUTER_API_KEY) or a decision key (MEMDOOR_SYSTEMONE_API_KEY)")
	}
	p, ok := s.providers[ref.Provider]
	if !ok {
		return no(ReasonNotConfigured, fmt.Sprintf("decision provider %q is not known", ref))
	}
	if !p.Ready() {
		return no(ReasonNotConfigured, fmt.Sprintf("provider %q is not ready", p.ID()))
	}
	return ref, p, nil
}

// ask puts one request to one provider, within the caller's timeout.
func (s *service) ask(ctx context.Context, p Provider, model string, req Request, opts Options) Result {
	timeout := opts.Timeout
	if timeout <= 0 || timeout > DefaultTimeout {
		timeout = DefaultTimeout
	}
	release, admitted := s.admit(ctx, p.ID(), timeout)
	if !admitted {
		return Unavailable(ReasonDeadline, fmt.Sprintf("provider %q is busy: no turn within %s", p.ID(), timeout))
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline := time.Now().Add(timeout)
	wait := overloadRetryWait
	for attempt := 1; ; attempt++ {
		res, err := p.Evaluate(ctx, model, req)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				return Unavailable(ReasonDeadline, err.Error())
			}
			return Unavailable(ReasonProviderError, err.Error())
		}
		if res.Provider == "" {
			res.Provider = p.ID()
		}
		if !res.OK() {
			// Overloaded is capacity (429 / 503 / 529), not a verdict: back
			// off and ask again, a few times at most and only while the
			// caller's budget fits the wait. Live 2026-09-28: one 503 upstream
			// reset turned a whole turn's judged tool output unjudged. A
			// lasting overload still answers within ~1s instead of hammering
			// a rate-limited upstream until the deadline. Every other reason
			// answers the same on a retry and stands.
			if res.Reason != ReasonOverloaded || attempt >= overloadMaxAttempts || !time.Now().Add(wait).Before(deadline) {
				return res
			}
			select {
			case <-ctx.Done():
				return res
			case <-time.After(wait):
			}
			wait *= 2
			continue
		}
		for id := range req.Questions {
			if _, has := res.Answers[id]; !has {
				return Unavailable(ReasonProviderError, fmt.Sprintf("provider %q returned no answer for %q", p.ID(), id))
			}
		}
		return res
	}
}

// overloadRetryWait is the first wait after an overloaded answer; each
// further wait doubles, for at most overloadMaxAttempts asks in all. Short
// enough that a single upstream reset is invisible to the consumer, and
// bounded by whatever timeout the caller set.
const (
	overloadRetryWait   = 400 * time.Millisecond
	overloadMaxAttempts = 3
)
