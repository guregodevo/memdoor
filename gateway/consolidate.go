package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"memdoor/gateway/logs"
	"memdoor/gateway/prompts"
	"memdoor/pkg/decision"
	"memdoor/pkg/notes"
	"memdoor/pkg/secrets"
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
// At the threshold the first rung of the agent's ladder writes what was
// worked out as one sentence, and the gateway keeps it with the project's
// rules (notes.RulesHeading), read at every later turn. It never replaces a
// rule: when a kept rule or the person's own text says the same or says
// otherwise, nothing is written.
//
// On unless the setting reads off, when a decision model is connected (the
// maintainer, 2027-01-02: "it should be default"). shadow asks and logs only.
const (
	settingConsolidate          = "decision_consolidate"
	settingConsolidateThreshold = "decision_consolidate_threshold"
	// 6 turns that worked something out and 8 routine ones, written for the
	// measurement (2027-01-02): Jev gave 0.49 to 0.87 and 0.02 to 0.16. The
	// 0.49 was a fix no later task needs; the other five were 0.76 or more.
	consolidateDefaultThreshold = 0.7
	consolidateTimeout          = 4 * time.Second
	consolidateWriteTimeout     = 30 * time.Second
	nothingLearned              = "NONE"

	consolidateQuestion = "Did the agent work out, in this turn, knowledge about this project that a later task would need and would otherwise have to find again?"
	consolidateTrue     = "It had to discover it: the command that builds, tests, runs or deploys here after others failed, a setup step, a cause that was hard to find, a convention it learned from the code or from a failure."
	consolidateFalse    = "A routine change or answer whose steps were obvious, a read with nothing learned, a failure left unsolved, or facts that matter only to this task."

	learnedSystem       = "You write down what a coding agent worked out about a project."
	learnedInstructions = "Above is a turn that ended. Write the one thing the agent worked out about this project that a later task needs and would otherwise have to find again, as one short sentence that reads without the conversation and that a later agent can follow: the command to use, the step to take or the cause to know, with its names and flags exactly. " +
		"Only what the receipts show worked. Add nothing the turn does not show. When there is nothing of the kind, write " + nothingLearned + ". No preamble, no quotes, no list marker."
)

type consolidation struct {
	svc   decision.Service
	read  func(key string) string
	write func(ctx context.Context, agent, turn string) (string, error) // nil: judged and logged, never written
	rules *ruleKeeper                                                   // the project's kept rules: compared with, added to
}

// SetConsolidation installs the judge; nil judges nothing.
func (ar *AgentRuntime) SetConsolidation(c *consolidation) { ar.consolidation = c }

// writeLearned is one call to the cheapest rung of the agent's ladder.
func (ar *AgentRuntime) writeLearned(ctx context.Context, agent, turn string) (string, error) {
	return ar.writeLine(ctx, agent, learnedSystem, "turn", turn, learnedInstructions)
}

// consolidate judges a finished turn in the background and keeps what it
// worked out. The window shows the line when it is written.
func (ar *AgentRuntime) consolidate(ctx context.Context, sessionID, agent, request string, response *AgentResponse) {
	c := ar.consolidation
	if !c.asks(ctx, agent, ar.agentWorksOnCodebase(ctx), len(response.ToolsExecuted)) {
		return
	}
	dir, _ := ctx.Value(sharedctx.WorkdirKey).(string)
	receipts := receiptsOf(response.ToolsExecuted)
	turn := turnState(request, response.Text, receipts)
	byCoder := keptByCoder(response.ToolsExecuted, receipts.changed)
	ctx = context.WithoutCancel(ctx)
	go func() {
		if line := c.keep(ctx, agent, dir, turn, byCoder); line != "" {
			ar.emitAfterTurn(sessionID, ruleKeptEvent, line)
		}
	}()
}

// keptByCoder is true when the turn's coder wrote to the project's rules
// itself: a notes call with a rule, or a change to an instructions file.
func keptByCoder(executed []ToolExecutionInfo, changed []string) bool {
	for _, t := range executed {
		var in struct {
			Rule string `json:"rule"`
		}
		if t.Name == "notes" && t.Error == "" && json.Unmarshal([]byte(t.Input), &in) == nil && strings.TrimSpace(in.Rule) != "" {
			return true
		}
	}
	for _, path := range changed {
		for _, name := range prompts.ProjectInstructionFiles {
			if filepath.ToSlash(path) == name || strings.HasSuffix(filepath.ToSlash(path), "/"+name) {
				return true
			}
		}
	}
	return false
}

// keep writes what the turn worked out to the project's rules and returns the
// line that says so, or "" when nothing is written.
func (c *consolidation) keep(ctx context.Context, agent, dir, turn string, byCoder bool) string {
	log := logs.New("Decisions")
	if _, yes := c.worth(ctx, agent, turn); !yes {
		return ""
	}
	shadow := strings.EqualFold(strings.TrimSpace(c.read(settingConsolidate)), "shadow")
	if shadow || c.write == nil || c.rules == nil || dir == "" {
		return ""
	}
	if byCoder {
		log.Info("Knowledge not kept", slog.String("agent", agent), slog.String("reason", "the coder kept a rule in this turn"))
		return ""
	}
	rule := c.learned(ctx, agent, turn)
	if rule == "" {
		return ""
	}
	text := readRulesFile(dir)
	same, replaced, elsewhere := c.rules.compare(ctx, agent, rule, notes.RulesIn(text), text)
	if same || len(replaced) > 0 || len(elsewhere) > 0 {
		// What the person said, or an earlier turn kept, stands.
		log.Info("Knowledge not kept", slog.String("agent", agent), slog.String("reason", "the project's rules cover or contradict it"),
			slog.Bool("same", same), slog.Int("contradicts", len(replaced)+len(elsewhere)))
		return ""
	}
	path := projectRulesFile(dir)
	if err := c.rules.book.Add(path, rule); err != nil {
		log.Warn("Knowledge not kept", slog.String("error", err.Error()))
		return ""
	}
	c.rules.wroteIn(dir, text, nil)
	log.Info("Knowledge kept", slog.String("agent", agent), slog.String("rule", rule))
	name, err := filepath.Rel(dir, path)
	if err != nil {
		name = path
	}
	return "Worked out in this turn, kept in " + name + ": " + rule
}

// learned is what the turn worked out as one sentence, or "".
func (c *consolidation) learned(ctx context.Context, agent, turn string) string {
	ctx, cancel := context.WithTimeout(ctx, consolidateWriteTimeout)
	defer cancel()
	written, err := c.write(ctx, agent, turn)
	if err != nil {
		logs.New("Decisions").Info("Knowledge not kept", slog.String("agent", agent), slog.String("reason", err.Error()))
		return ""
	}
	// Quotes around the whole line go; a backtick opens a command the rule names.
	rule := singleLine(strings.Trim(strings.TrimSpace(written), "\""), keepRuleMaxChars)
	if rule == "" || strings.EqualFold(strings.TrimRight(rule, "."), nothingLearned) || secrets.RedactText(rule) != rule {
		return ""
	}
	return rule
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
