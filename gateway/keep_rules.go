package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"memdoor/gateway/infra"
	"memdoor/gateway/logs"
	"memdoor/pkg/decision"
	"memdoor/pkg/llm"
	"memdoor/pkg/notes"
	"memdoor/pkg/secrets"
	sharedctx "memdoor/pkg/shared/context"
)

// The person's corrections, kept by the harness (issue #507).
//
// "Code in this package does not panic, it returns an error" holds for later
// work, and reached AGENTS.md only when the coder chose to call notes with a
// rule. So the decision model is asked, beside the
// turn, whether the person's message states such a rule. When it does and the
// turn ends without the coder having kept it, the gateway writes it. Without
// a decision model nothing is asked and nothing is written.
//
// A kept rule the new one contradicts is replaced. Only the rules under
// notes.RulesHeading are; the person's own text is reported, never edited.
const (
	// settingKeepRules: on unless it reads off (the maintainer, 2026-12-26:
	// "it should be default if jev is on"); shadow asks and logs only.
	settingKeepRules = "decision_keep_rules"

	// 27 rules and 28 one-offs (2026-12-26): Jev's hosts gave rules 0.58 or
	// more and one-offs 0.40 or less. At 0.7 two hosts missed a correction.
	keepRuleThreshold = 0.5
	keepRuleTimeout   = 4 * time.Second
	rewordRuleTimeout = 30 * time.Second
	keepRuleMaxChars  = 300
	keepRuleQuestion  = "Does the person's message state a rule for how work in this project is done, one that holds for later tasks and not only for the change being discussed?"
	keepRuleTrue      = "A convention, a command to use, something never or always done here. It can be worded as a correction of what the agent just did."
	keepRuleFalse     = "A task, a question, an answer, feedback on this change alone, or a detail of the thing being built."

	ruleSame        = "same"
	ruleContradicts = "contradicts"
	ruleUnrelated   = "neither"
	elsewhereMin    = 0.8
	maxRuleSections = 24
	ruleSectionClip = 1500
)

type ruleKeeper struct {
	svc    decision.Service
	read   func(key string) string
	reword func(ctx context.Context, agent, message string) (string, error)
	book   notes.RuleBook

	mu   sync.Mutex
	open map[*watchedMessage]bool // the turns being watched
}

// SetRuleKeeper installs the keeper; nil keeps nothing.
func (ar *AgentRuntime) SetRuleKeeper(k *ruleKeeper) { ar.ruleKeeper = k }

// watchedMessage is one turn's message while it is being judged.
type watchedMessage struct {
	keeper *ruleKeeper
	agent  string
	dir    string
	before string      // the instructions file when the turn started, less what the gateway wrote since
	rule   chan string // the rule to keep, "" for none; one value
}

// watch asks beside the turn whether message states a lasting rule. Nil when
// there is nothing to do: the setting is off, no decision model, a turn that
// may not write, or a message no person of this gateway wrote.
func (k *ruleKeeper) watch(ctx context.Context, agent, message string, codebase bool) *watchedMessage {
	if k == nil || k.svc == nil || !codebase {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(k.read(settingKeepRules)))
	if !switchOn(mode) {
		return nil
	}
	fromPerson, _ := ctx.Value(sharedctx.FromPersonKey).(bool)
	dir, _ := ctx.Value(sharedctx.WorkdirKey).(string)
	message = personsWords(message)
	if !fromPerson || dir == "" || message == "" || strings.HasPrefix(message, "/") {
		return nil
	}
	if !canJudge(k.svc, agent) {
		return nil
	}
	w := &watchedMessage{keeper: k, agent: agent, dir: dir, before: readRulesFile(dir), rule: make(chan string, 1)}
	k.mu.Lock()
	if k.open == nil {
		k.open = map[*watchedMessage]bool{}
	}
	k.open[w] = true
	k.mu.Unlock()
	// Esc ends the turn, not the question: the message still states its rule.
	ctx = context.WithoutCancel(ctx)
	go func() {
		if !k.lasting(ctx, agent, message) || mode == "shadow" {
			w.rule <- ""
			return
		}
		w.rule <- k.worded(ctx, agent, message)
	}()
	return w
}

var leadingAgent = regexp.MustCompile(`^@[A-Za-z0-9_-]+\s+`)

// personsWords is the message without the agent it addresses and without anything shaped like a secret.
func personsWords(message string) string {
	message = leadingAgent.ReplaceAllString(strings.TrimSpace(message), "")
	return clipHead(secrets.RedactText(message), turnVerdictMaxRequest)
}

func (k *ruleKeeper) lasting(ctx context.Context, agent, message string) bool {
	log := logs.New("Decisions")
	q, err := decision.Boolean(keepRuleQuestion, keepRuleTrue, keepRuleFalse)
	if err != nil {
		return false
	}
	res := k.svc.Evaluate(ctx, decision.Request{State: "The person's message to a coding agent:\n" + message,
		Questions: map[string]decision.Question{"lasting": q}},
		decision.Options{AgentID: agent, Purpose: "keep-rule", Timeout: keepRuleTimeout})
	if !res.OK() {
		log.Info("Rule check skipped", slog.String("agent", agent), slog.String("reason", string(res.Reason)))
		return false
	}
	p := res.Answers["lasting"].ProbabilityTrue
	log.Info("Rule check", slog.String("agent", agent), slog.String("provider", res.Provider), slog.Float64("p_rule", p), slog.Bool("lasting", p >= keepRuleThreshold))
	return p >= keepRuleThreshold
}

// worded is the message as one rule that reads without the conversation, or
// the person's sentence when the call fails or does not answer with one line.
func (k *ruleKeeper) worded(ctx context.Context, agent, message string) string {
	typed := strings.Join(strings.Fields(message), " ")
	if k.reword == nil {
		return typed
	}
	ctx, cancel := context.WithTimeout(ctx, rewordRuleTimeout)
	defer cancel()
	rule, err := k.reword(ctx, agent, message)
	if err != nil {
		logs.New("Decisions").Warn("Rule kept as typed: the rewording failed", slog.String("error", err.Error()))
		return typed
	}
	if rule = singleLine(rule, keepRuleMaxChars); rule == "" {
		return typed
	}
	return secrets.RedactText(rule)
}

// singleLine is a model's reply that was asked for as one line, without a list
// marker; "" when it is empty, longer than max or more than one line.
func singleLine(reply string, max int) string {
	reply = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(reply), "- "))
	if strings.Contains(reply, "\n") || len(reply) > max {
		return ""
	}
	return reply
}

const (
	rewordRuleSystem       = "You turn a person's correction into one project rule."
	rewordRuleInstructions = "Write the rule the message above states for later work in this project, as one short sentence that reads without the conversation. " +
		"The message can also ask for a task now, or correct one change: leave that out. Keep the rule's commands, names and limits exactly. Add nothing the message does not say. No preamble, no quotes, no list marker."
)

func (ar *AgentRuntime) rewordRule(ctx context.Context, agent, message string) (string, error) {
	return ar.writeLine(ctx, agent, rewordRuleSystem, "rule", message, rewordRuleInstructions)
}

// writeLine is one call about text to the cheapest rung of the agent's
// ladder, at low effort: with none set GLM 5.3 Flash thinks at its maximum,
// up to 14 s for one sentence (2026-12-26).
func (ar *AgentRuntime) writeLine(ctx context.Context, agent, system, what, text, instructions string) (string, error) {
	ctx = context.WithValue(ctx, sharedctx.EffortKey, "low")
	return ar.writeAbout(ctx, agent, system, what,
		[]llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock(text))}, instructions)
}

// keep ends the watch: it writes the rule the coder did not, replaces the
// kept rules it contradicts, and returns the line that says so.
func (w *watchedMessage) keep(ctx context.Context) string {
	if w == nil {
		return ""
	}
	defer w.close()
	var rule string
	select {
	case rule = <-w.rule:
	case <-ctx.Done():
		return ""
	}
	if rule == "" {
		return ""
	}
	k := w.keeper
	log := logs.New("Decisions")
	text := readRulesFile(w.dir)
	before := w.startedFrom()
	kept := notes.RulesIn(text)
	byCoder := newRules(notes.RulesIn(before), kept)
	switch {
	case len(byCoder) == 1:
		rule = byCoder[0]
		kept = without(kept, rule)
	case text != before:
		return "" // the coder wrote it, in its own way
	}
	same, replaced, elsewhere := k.compare(ctx, w.agent, rule, kept, text)
	if len(byCoder) == 0 && same {
		return ""
	}
	if len(byCoder) == 1 && len(replaced) == 0 && len(elsewhere) == 0 {
		return ""
	}
	path := projectRulesFile(w.dir)
	if err := k.book.Replace(path, replaced, rule); err != nil {
		log.Warn("Rule not kept", slog.String("error", err.Error()))
		return "⚠ the rule was not kept: " + err.Error()
	}
	k.wrote(w, text)
	log.Info("Rule kept", slog.String("agent", w.agent), slog.Bool("by_coder", len(byCoder) == 1), slog.Int("replaced", len(replaced)))
	name, err := filepath.Rel(w.dir, path)
	if err != nil {
		name = path
	}
	return keptLine(name, rule, replaced, elsewhere)
}

func (w *watchedMessage) close() {
	w.keeper.mu.Lock()
	defer w.keeper.mu.Unlock()
	delete(w.keeper.open, w)
}

func (w *watchedMessage) startedFrom() string {
	w.keeper.mu.Lock()
	defer w.keeper.mu.Unlock()
	return w.before
}

// wrote tells the other turns watched in w's project that the gateway changed
// the instructions file, which read `was` before: an interrupted turn's rule is
// written while the next turn runs, and is not that turn's coder's work.
func (k *ruleKeeper) wrote(w *watchedMessage, was string) { k.wroteIn(w.dir, was, w) }

// wroteIn is wrote for a write no watched turn made (consolidate.go); except
// is the turn that made it, or nil.
func (k *ruleKeeper) wroteIn(dir, was string, except *watchedMessage) {
	now := readRulesFile(dir)
	k.mu.Lock()
	defer k.mu.Unlock()
	for other := range k.open {
		if other != except && other.dir == dir && other.before == was {
			other.before = now
		}
	}
}

// ruleKeptEvent carries the line of a rule kept after its turn ended, in
// "state". The window writes it as a note: the next turn may be running.
const ruleKeptEvent = "rule_kept"

// keepAfterStop keeps the rule of a turn that was interrupted or failed,
// without holding the turn's end up.
func (ar *AgentRuntime) keepAfterStop(ctx context.Context, w *watchedMessage, sessionID string) {
	if w == nil {
		return
	}
	go func() {
		line := w.keep(context.WithoutCancel(ctx))
		if line == "" {
			return
		}
		ar.emitAfterTurn(sessionID, ruleKeptEvent, line)
	}()
}

// emitAfterTurn sends the window something made after its turn ended, in a
// run of its own: the screen drops what follows a run's end.
func (ar *AgentRuntime) emitAfterTurn(sessionID, event, state string) {
	runID := generateID("after")
	ar.events.EmitEvent(runID, infra.EventStreamTool, sessionID, map[string]interface{}{"event": event, "state": state})
	ar.events.ClearRun(runID)
}

func keptLine(file, rule string, replaced, elsewhere []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Rule kept in %s: %s", file, rule)
	for _, old := range replaced {
		fmt.Fprintf(&b, "\n\nReplaced: %s", old)
	}
	for _, heading := range elsewhere {
		fmt.Fprintf(&b, "\n\n%s says otherwise under %q. That text is unchanged.", file, heading)
	}
	return b.String()
}

// compare asks, in one request, how rule stands to each kept rule and whether
// a section of the person's own text contradicts it. Without an answer the
// rule stands beside the others.
func (k *ruleKeeper) compare(ctx context.Context, agent, rule string, kept []string, text string) (same bool, replaced, elsewhere []string) {
	_, all := splitHeadings(text)
	var sections []string
	for _, s := range all {
		if !strings.HasPrefix(s, notes.RulesHeading) && len(sections) < maxRuleSections {
			sections = append(sections, s)
		}
	}
	questions := map[string]decision.Question{}
	for i, old := range kept {
		q, err := decision.Choice("How does the new rule stand to this kept rule?\n"+old, []decision.Option{
			{Label: ruleSame, Description: "They ask for the same thing."},
			{Label: ruleContradicts, Description: "Both cannot be followed: the new rule changes or reverses this one."},
			{Label: ruleUnrelated, Description: "Both can be followed."},
		})
		if err != nil {
			return false, nil, nil
		}
		questions[fmt.Sprintf("r%d", i)] = q
	}
	for i, s := range sections {
		q, err := decision.Boolean("Does this section of the project's instructions contradict the new rule, so that both cannot be followed?\n"+clipHead(s, ruleSectionClip), "", "")
		if err != nil {
			return false, nil, nil
		}
		questions[fmt.Sprintf("s%d", i)] = q
	}
	if len(questions) == 0 {
		return false, nil, nil
	}
	res := k.svc.Evaluate(ctx, decision.Request{State: "A new rule for the project:\n" + rule, Questions: questions},
		decision.Options{AgentID: agent, Purpose: "keep-rule-compare", Timeout: keepRuleTimeout})
	if !res.OK() {
		logs.New("Decisions").Info("Rule comparison skipped", slog.String("reason", string(res.Reason)))
		return false, nil, nil
	}
	for i, old := range kept {
		switch res.Answers[fmt.Sprintf("r%d", i)].Choice {
		case ruleSame:
			same = true
		case ruleContradicts:
			replaced = append(replaced, old)
		}
	}
	for i, s := range sections {
		if res.Answers[fmt.Sprintf("s%d", i)].ProbabilityTrue >= elsewhereMin {
			elsewhere = append(elsewhere, headingOf(s))
		}
	}
	return same, replaced, elsewhere
}

func readRulesFile(dir string) string {
	path := existingRulesFile(dir)
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

// newRules are the rules in after that before does not hold.
func newRules(before, after []string) []string {
	had := map[string]bool{}
	for _, r := range before {
		had[r] = true
	}
	var added []string
	for _, r := range after {
		if !had[r] {
			added = append(added, r)
		}
	}
	return added
}

func without(rules []string, rule string) []string {
	var out []string
	for _, r := range rules {
		if r != rule {
			out = append(out, r)
		}
	}
	return out
}
