package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"memdoor/gateway/infra"
)

// The gateway's event reaches the empty box, ahead of the fixed line, and Tab
// takes it without sending it.
func TestTheGatewaysSuggestionIsInTheBox(t *testing.T) {
	spy := &sinkSpy{}
	a := NewTUIEventAdapter(nil)
	a.SetSink(spy)
	a.OnAgentEvent(infra.AgentEvent{RunID: "after-1", Seq: 1, Stream: infra.EventStreamTool, SessionID: "s",
		Data: map[string]interface{}{"event": "suggestion", "state": "run the tests"}})
	if len(spy.got) != 1 {
		t.Fatalf("want 1 message, got %#v", spy.got)
	}
	next, _ := hintModel(hintAsk, hintPatch, hintAnswer).Update(spy.got[0])
	m := next.(Model)
	if text, send := m.hint(); text != "run the tests" || send != text {
		t.Fatalf("the hint is %q, Tab gives %q", text, send)
	}
	before := len(m.messages)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m = next.(Model); m.input.Value() != "run the tests" || len(m.messages) != before {
		t.Errorf("the box holds %q, %d messages, want %d", m.input.Value(), len(m.messages), before)
	}
}

func TestASuggestionIsForOneMessage(t *testing.T) {
	suggest := func(m Model) Model {
		next, _ := m.Update(suggestionMsg{text: "run the tests"})
		return next.(Model)
	}
	running := hintModel(hintAsk, hintPatch, hintAnswer)
	running.turnRunning = true
	running = suggest(running)
	running.turnRunning = false
	if text, _ := running.hint(); text == "run the tests" {
		t.Error("a late suggestion is shown after the next turn")
	}

	m := suggest(hintModel(hintAsk, hintPatch, hintAnswer))
	next, _ := m.Update(assistantThinkingMsg{})
	if m = next.(Model); m.suggested != "" {
		t.Error("a new turn keeps the last one's suggestion")
	}

	// Passed over: gone, and the fixed line it stood before is not.
	m = suggest(hintModel(hintAsk, hintPatch, hintAnswer))
	m.passOver("do something else")
	if text, _ := m.hint(); !strings.Contains(text, "Commit") {
		t.Errorf("the hint is %q", text)
	}
	if text, _ := suggest(m).hint(); text == "run the tests" {
		t.Error("a suggestion passed over is offered again")
	}
}
