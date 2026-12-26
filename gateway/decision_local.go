package gateway

import (
	"context"
	"sync/atomic"
	"time"

	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
	"memdoor/pkg/decision/systemone"
	"memdoor/pkg/shared"
)

// localProbeEvery is how often a local runtime that does not judge is asked
// again whether it does.
const localProbeEvery = 30 * time.Second

// localJudge is a connected local runtime as the decision model (the
// maintainer, 2026-12-26: "if the model is running local we should use local
// dev model"). Whether it serves one is not known from its address: memdoorllm
// does, Ollama does not, and either can be down. It is ready only after it
// answered a question, asked beside the turn, so a runtime without a decision
// model never costs a call or moves the judged tools in and out of the toolbox.
type localJudge struct {
	id    string
	cfg   systemone.Config
	up    atomic.Pointer[systemone.Client] // nil until it answered
	asked atomic.Int64                     // when it was last probed, unix nanoseconds
}

// localJudges is a judge for each connected local runtime, probed at once. The
// decision provider the person named is left out when it is the same host.
func localJudges(chosen decision.Provider) []decision.Provider {
	named := ""
	if e, ok := chosen.(interface{ Origin() string }); ok {
		named = e.Origin()
	}
	var out []decision.Provider
	for _, p := range providers.Providers() {
		if !p.Keyless || p.API != providers.APIChat || !shared.IsLoopbackURL(p.Base) {
			continue
		}
		cfg := systemone.Config{ProviderID: p.ID, BaseURL: decisionsBase(p.Base)}
		if c, err := systemone.New(cfg); err != nil || c.Origin() == named {
			continue
		}
		j := &localJudge{id: p.ID, cfg: cfg}
		j.Ready()
		out = append(out, j)
	}
	return out
}

func (j *localJudge) ID() string { return j.id }

// Ready is network-free: it starts the probe when one is due and does not wait.
func (j *localJudge) Ready() bool {
	if c := j.up.Load(); c != nil && c.Ready() {
		return true
	}
	last, now := j.asked.Load(), time.Now().UnixNano()
	if now-last > int64(localProbeEvery) && j.asked.CompareAndSwap(last, now) {
		go func() {
			c, _, err := probeDecisions(context.Background(), j.cfg)
			if err != nil {
				return
			}
			j.up.Store(c)
			dlog().Info("the local runtime judges decisions", "provider", j.id, "endpoint", c.Endpoint())
		}()
	}
	return false
}

func (j *localJudge) Evaluate(ctx context.Context, model string, req decision.Request) (decision.Result, error) {
	c := j.up.Load()
	if c == nil {
		return decision.Unavailable(decision.ReasonNotConfigured, "the local runtime has not answered a decision"), nil
	}
	return c.Evaluate(ctx, model, req)
}

// Parallel is the client's own answer for a local endpoint.
func (j *localJudge) Parallel() int { return systemone.LocalParallel }

func (j *localJudge) Endpoint() string {
	if c := j.up.Load(); c != nil {
		return c.Endpoint()
	}
	return j.cfg.BaseURL
}

func (j *localJudge) Model() string {
	if c := j.up.Load(); c != nil {
		return c.Model()
	}
	return ""
}
