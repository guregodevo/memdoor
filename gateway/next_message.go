package gateway

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"memdoor/gateway/logs"
	"memdoor/pkg/decision"
	"memdoor/pkg/secrets"
	sharedctx "memdoor/pkg/shared/context"
)

// The next message, suggested in the window's empty input (issue #512).
//
// When a turn a window asked for has ended, the first rung of the agent's
// ladder writes the message the person would likely send next, and the
// decision model says how likely they are to send it. At the threshold or
// above it goes to the window, which shows it in grey (cmd/tui/ui/suggest.go).
// It runs after the turn: nothing waits for it. The conversation does not
// hold it unless the person sends it.
const (
	settingSuggestion          = "decision_suggestion"
	settingSuggestionThreshold = "decision_suggestion_threshold"
	suggestionDefaultThreshold = 0.7
	suggestionTimeout          = 4 * time.Second
	suggestionWriteTimeout     = 30 * time.Second
	suggestionMaxChars         = 120
	noSuggestion               = "NONE"

	suggestionQuestion = "Would the person send the suggested message next, as it is written?"
	suggestionTrue     = "It is the obvious next step after this turn: it follows from the request and from what the agent's final message reports, offers or asks."
	suggestionFalse    = "It asks for what this turn did, is vague, guesses at work nothing here points to, or takes a decision only the person can take."

	suggestionSystem       = "You predict the next message a person sends to their coding agent."
	suggestionInstructions = "Above is the turn that ended. Write the message the person is most likely to send next, in their words and their language: one short line, an instruction or an answer to the agent, at most 12 words. " +
		"Do not ask for what is done. Do not thank, praise or invent new work: the turn must point to it. When the next message is not obvious, write " + noSuggestion + ". No quotes, no preamble."

	// suggestionEvent carries the text in "state".
	suggestionEvent = "suggestion"
)

type nextMessage struct {
	svc   decision.Service
	read  func(key string) string
	write func(ctx context.Context, agent, turn string) (string, error)

	mu      sync.Mutex
	pending map[string]*pendingSuggestion // by session
}

type pendingSuggestion struct{ cancel context.CancelFunc }

// SetNextMessage installs the suggester; nil suggests nothing.
func (ar *AgentRuntime) SetNextMessage(n *nextMessage) { ar.nextMessage = n }

// drop ends the suggestion being made for a session: a new turn started.
func (n *nextMessage) drop(sessionID string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if p := n.pending[sessionID]; p != nil {
		p.cancel()
		delete(n.pending, sessionID)
	}
}

// start makes a suggestion in the background and hands it to show, unless
// the session's next turn starts first. It does nothing for a turn no window
// asked for, with the setting off or without a decision model.
func (n *nextMessage) start(ctx context.Context, sessionID, agent, turn string, show func(text string)) {
	if n == nil || n.svc == nil {
		return
	}
	asked, _ := ctx.Value(sharedctx.SuggestNextKey).(bool)
	fromPerson, _ := ctx.Value(sharedctx.FromPersonKey).(bool)
	mode := strings.ToLower(strings.TrimSpace(n.read(settingSuggestion)))
	if !asked || !fromPerson || !switchOn(mode) || !canJudge(n.svc, agent) {
		return
	}
	n.drop(sessionID)
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p := &pendingSuggestion{cancel: cancel}
	n.mu.Lock()
	if n.pending == nil {
		n.pending = map[string]*pendingSuggestion{}
	}
	n.pending[sessionID] = p
	n.mu.Unlock()
	go func() {
		defer cancel()
		text := n.suggest(ctx, agent, turn)
		// Under the lock, so a turn that starts now drops it or comes after it.
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.pending[sessionID] != p {
			return
		}
		delete(n.pending, sessionID)
		if text != "" && mode != "shadow" {
			show(text)
		}
	}()
}

// suggest is the candidate the decision model accepts, or "".
func (n *nextMessage) suggest(ctx context.Context, agent, turn string) string {
	log := logs.New("Decisions")
	start := time.Now()
	wctx, cancel := context.WithTimeout(ctx, suggestionWriteTimeout)
	defer cancel()
	written, err := n.write(wctx, agent, turn)
	if err != nil {
		if ctx.Err() == nil {
			log.Info("Suggestion skipped", slog.String("agent", agent), slog.String("reason", err.Error()))
		}
		return ""
	}
	text := candidate(written)
	if text == "" {
		log.Info("Suggestion skipped", slog.String("agent", agent), slog.String("reason", "the model wrote none"))
		return ""
	}
	p, ok := n.likely(ctx, agent, turn, text)
	if !ok {
		return ""
	}
	threshold := probabilitySetting(n.read, settingSuggestionThreshold, suggestionDefaultThreshold)
	log.Info("Suggestion judged", slog.String("agent", agent), slog.Float64("p_send", p), slog.Float64("threshold", threshold),
		slog.String("suggestion", text), slog.Int64("ms", time.Since(start).Milliseconds()))
	if p < threshold {
		return ""
	}
	return text
}

// likely is the probability that the person sends text after the turn.
func (n *nextMessage) likely(ctx context.Context, agent, turn, text string) (float64, bool) {
	q, err := decision.Boolean(suggestionQuestion, suggestionTrue, suggestionFalse)
	if err != nil {
		return 0, false
	}
	res := n.svc.Evaluate(ctx, decision.Request{State: turn + "\n\nSuggested next message from the person:\n" + text,
		Questions: map[string]decision.Question{"send": q}},
		decision.Options{AgentID: agent, Purpose: "suggestion", Timeout: suggestionTimeout})
	if !res.OK() {
		if ctx.Err() == nil {
			logs.New("Decisions").Info("Suggestion skipped", slog.String("agent", agent), slog.String("reason", string(res.Reason)))
		}
		return 0, false
	}
	return res.Answers["send"].ProbabilityTrue, true
}

// candidate is the model's reply as a message the window can offer, or "".
// A slash command acts on the window and is never offered from a model.
func candidate(written string) string {
	text := singleLine(strings.Trim(strings.TrimSpace(written), "\"`"), suggestionMaxChars)
	if strings.EqualFold(strings.TrimRight(text, "."), noSuggestion) || strings.HasPrefix(text, "/") || secrets.RedactText(text) != text {
		return ""
	}
	return text
}

// writeNextMessage is one call to the cheapest rung of the agent's ladder.
func (ar *AgentRuntime) writeNextMessage(ctx context.Context, agent, turn string) (string, error) {
	return ar.writeLine(ctx, agent, suggestionSystem, "suggestion", turn, suggestionInstructions)
}

// suggestNext makes the suggestion that follows a finished turn.
func (ar *AgentRuntime) suggestNext(ctx context.Context, sessionID, agent, request string, response *AgentResponse) {
	turn := turnState(request, response.Text, receiptsOf(response.ToolsExecuted))
	ar.nextMessage.start(ctx, sessionID, agent, turn, func(text string) {
		ar.emitAfterTurn(sessionID, suggestionEvent, text)
	})
}
