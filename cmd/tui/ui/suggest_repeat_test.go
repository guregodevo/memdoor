package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func hintModel(msgs ...Message) Model {
	m := NewPage(PageConfig{GatewayAddr: "http://x", Workspace: "w", ChannelID: "c", Agent: "coder", Plan: "pro",
		Poster: func(agent, workspace, text, mode string) error { return nil }})
	m.messages = append(m.messages, msgs...)
	return m
}

var (
	hintAsk    = Message{Role: "user", Content: "fix the bug"}
	hintPatch  = Message{Role: "tool_call", ToolName: "apply_patch"}
	hintAnswer = Message{Role: "assistant", Content: "Fixed, and the tests pass."}
)

func ranShell(command string) Message {
	return Message{Role: "tool_call", ToolName: "bash", ToolDone: true, ToolOutput: "ok",
		ToolInput: `{"command":"` + command + `"}`}
}

// Tab puts the suggestion in the box and sends nothing (#471).
func TestTabPutsTheSuggestionInTheBox(t *testing.T) {
	m := hintModel(hintAsk, hintPatch, hintAnswer)
	before := len(m.messages)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	got := next.(Model)
	if v := got.input.Value(); !strings.HasPrefix(v, "Commit the change") {
		t.Fatalf("the box holds %q", v)
	}
	if len(got.messages) != before || got.turnRunning {
		t.Fatal("Tab sent the suggestion")
	}
}

// A turn that committed, pushed or opened a pull request after its edits is
// not followed by "commit the change".
func TestNoCommitSuggestionOnceTheTurnCommitted(t *testing.T) {
	for _, command := range []string{
		"git commit -m 'fix'", "git add -A && git commit -q -m fix", "git -C ../wt commit -m fix",
		"git push -u origin fix", "gh pr create --base main --title fix",
	} {
		text, _ := hintModel(hintAsk, hintPatch, ranShell(command), hintAnswer).hint()
		if strings.Contains(text, "Commit") {
			t.Errorf("after %q the hint is still %q", command, text)
		}
	}
	// A commit before the last edit leaves that edit uncommitted.
	if text, _ := hintModel(hintAsk, ranShell("git commit -m one"), hintPatch, hintAnswer).hint(); !strings.Contains(text, "Commit") {
		t.Errorf("an edit after the commit: %q", text)
	}
	// A command that only mentions the words is not a commit.
	if text, _ := hintModel(hintAsk, hintPatch, ranShell("git log --oneline"), hintAnswer).hint(); !strings.Contains(text, "Commit") {
		t.Errorf("git log is not a commit: %q", text)
	}
}

// A suggestion the person passed over is not made again in this window.
func TestASuggestionPassedOverIsNotRepeated(t *testing.T) {
	m := hintModel(hintAsk, hintPatch, hintAnswer)
	if text, _ := m.hint(); !strings.Contains(text, "Commit") {
		t.Fatalf("first: %q", text)
	}
	m.passOver("now add a test")
	m.messages = append(m.messages, Message{Role: "user", Content: "now add a test"}, hintPatch, hintAnswer)
	text, _ := m.hint()
	if strings.Contains(text, "Commit") {
		t.Fatalf("passed over, and offered again: %q", text)
	}
	// The next candidate takes its place once, then nothing.
	if !strings.Contains(text, "/usage") {
		t.Fatalf("the next hint: %q", text)
	}
	m.passOver("and another")
	m.messages = append(m.messages, Message{Role: "user", Content: "and another"}, hintPatch, hintAnswer)
	if text, _ := m.hint(); text != "" {
		t.Fatalf("both passed over, and a hint is shown: %q", text)
	}
}

// A suggestion that was taken may be made again after a later change.
func TestASuggestionTakenMayComeBack(t *testing.T) {
	m := hintModel(hintAsk, hintPatch, hintAnswer)
	_, send := m.hint()
	m.passOver(send)
	m.messages = append(m.messages, Message{Role: "user", Content: "more"}, hintPatch, hintAnswer)
	if text, _ := m.hint(); !strings.Contains(text, "Commit") {
		t.Fatalf("taken once, a later change suggests it again: %q", text)
	}
}
