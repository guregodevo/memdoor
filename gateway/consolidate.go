package gateway

import (
	"context"
	"log/slog"
	"time"

	"memdoor/gateway/logs"
	"memdoor/pkg/decision"
	sharedctx "memdoor/pkg/shared/context"
)

// Knowledge worth keeping, judged from the turn (issue #577).
//
// Kept rules (keep_rules.go) read the person's message, so what the agent
// works out by itself is lost when the conversation ends: the command that
// builds after two that failed, the cause that took ten reads to find. When a
// turn a person asked for has ended, the decision model is asked whether the
// turn worked out such knowledge. It runs after the turn: nothing waits for it.
//
// On unless the setting reads off, when a decision model is connected (the
// maintainer, 2027-01-02: "it should be default"). The answer is logged and
// nothing is written yet: on and shadow do the same until the write step
// lands (issue #577).
const (
	settingConsolidate          = "decision_consolidate"
	settingConsolidateThreshold = "decision_consolidate_threshold"
	// 6 turns that worked something out and 8 routine ones, written for the
	// measurement (2027-01-02): Jev gave 0.49 to 0.87 and 0.02 to 0.16.
	consolidateDefaultThreshold = 0.4
	consolidateTimeout          = 4 * time.Second

	consolidateQuestion = "Did the agent work out, in this turn, knowledge about this project that a later task would need and would otherwise have to find again?"
	consolidateTrue     = "It had to discover it: the command that builds, tests, runs or deploys here after others failed, a setup step, a cause that was hard to find, a convention it learned from the code or from a failure."
	consolidateFalse    = "A routine change or answer whose steps were obvious, a read with nothing learned, a failure left unsolved, or facts that matter only to this task."
)

type consolidation struct {
	svc  decision.Service
	read func(key string) string
}

// SetConsolidation installs the judge; nil judges nothing.
func (ar *AgentRuntime) SetConsolidation(c *consolidation) { ar.consolidation = c }

// consolidate judges a finished turn in the background.
func (ar *AgentRuntime) consolidate(ctx context.Context, agent, request string, response *AgentResponse) {
	c := ar.consolidation
	if !c.asks(ctx, agent, ar.agentWorksOnCodebase(ctx), len(response.ToolsExecuted)) {
		return
	}
	turn := turnState(request, response.Text, receiptsOf(response.ToolsExecuted))
	go c.worth(context.WithoutCancel(ctx), agent, turn)
}

// asks is false when there is nothing to judge: the setting is off, no
// decision model, a turn no person asked for, or a turn that ran no tool.
func (c *consolidation) asks(ctx context.Context, agent string, codebase bool, toolCalls int) bool {
	if c == nil || c.svc == nil || !codebase || toolCalls == 0 {
		return false
	}
	if !switchOn(c.read(settingConsolidate)) {
		return false
	}
	fromPerson, _ := ctx.Value(sharedctx.FromPersonKey).(bool)
	return fromPerson && canJudge(c.svc, agent)
}

// worth is the probability that the turn worked out knowledge to keep, and
// whether it clears the threshold. False when the decision model did not answer.
func (c *consolidation) worth(ctx context.Context, agent, turn string) (float64, bool) {
	log := logs.New("Decisions")
	q, err := decision.Boolean(consolidateQuestion, consolidateTrue, consolidateFalse)
	if err != nil {
		return 0, false
	}
	res := c.svc.Evaluate(ctx, decision.Request{State: turn, Questions: map[string]decision.Question{"keep": q}},
		decision.Options{AgentID: agent, Purpose: "consolidate", Timeout: consolidateTimeout})
	if !res.OK() {
		log.Info("Consolidation check skipped", slog.String("agent", agent), slog.String("reason", string(res.Reason)))
		return 0, false
	}
	p := res.Answers["keep"].ProbabilityTrue
	threshold := probabilitySetting(c.read, settingConsolidateThreshold, consolidateDefaultThreshold)
	log.Info("Consolidation check", slog.String("agent", agent), slog.String("provider", res.Provider),
		slog.Float64("p_keep", p), slog.Float64("threshold", threshold), slog.Bool("would_keep", p >= threshold))
	return p, p >= threshold
}
