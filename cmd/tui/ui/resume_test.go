package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// resumeModel is a window whose conversation index holds list.
func resumeModel(t *testing.T, list []Conversation, namedErr error) *Model {
	t.Helper()
	m := NewModel("http://x", "ws", "chan", "", func(agent, w, text string) error { return nil })
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(websocketConnectedMsg{})
	m = nm.(Model)
	m.conversations = func() ([]Conversation, error) { return list, nil }
	m.conversation = func(arg string) (Conversation, error) {
		if namedErr != nil {
			return Conversation{}, namedErr
		}
		return Conversation{ID: "id-" + arg, Label: "1h ago · " + arg + " · " + arg}, nil
	}
	return &m
}

// resumeTyped types the command and hands the index's answer back to the
// model. It reports whether the window was told to quit.
func resumeTyped(t *testing.T, m *Model, typed string) bool {
	t.Helper()
	m.showAutocomplete = false
	return resumeSettle(t, m, enter(t, m, typed))
}

// resumeSettle runs cmd, opening batches and sequences (runAll, cmux_test.go), and
// feeds a conversationsMsg back. It reports whether a quit was asked for.
func resumeSettle(t *testing.T, m *Model, cmd tea.Cmd) bool {
	t.Helper()
	if cmd == nil {
		return false
	}
	msg := cmd()
	switch r := msg.(type) {
	case tea.QuitMsg:
		return true
	case conversationsMsg:
		nm, next := m.Update(r)
		*m = nm.(Model)
		return resumeSettle(t, m, next)
	}
	quit := false
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
		for i := 0; i < v.Len(); i++ {
			quit = resumeSettle(t, m, v.Index(i).Interface().(tea.Cmd)) || quit
		}
	}
	return quit
}

func resumeKey(t *testing.T, m *Model, k tea.KeyMsg) bool {
	t.Helper()
	nm, cmd := m.Update(k)
	*m = nm.(Model)
	return resumeSettle(t, m, cmd)
}

var twoConversations = []Conversation{
	{ID: "aaaa", Label: "2h ago · fix the login bug · aaaa"},
	{ID: "bbbb", Label: "3d ago · add a dark theme · bbbb"},
}

// /resume opens the picker on the list; Down and Enter choose the second
// row, and the window quits to be reopened on it.
func TestResumePickerChoosesAConversation(t *testing.T) {
	m := resumeModel(t, twoConversations, nil)
	if resumeTyped(t, m, "/resume") {
		t.Fatal("the window quit before a choice")
	}
	q := m.pendingQuestion
	if q == nil || len(q.options) != 2 || q.options[0] != twoConversations[0].Label {
		t.Fatalf("the picker: %+v", q)
	}
	resumeKey(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if !resumeKey(t, m, tea.KeyMsg{Type: tea.KeyEnter}) {
		t.Fatal("a choice did not quit the window")
	}
	if m.resumeInto != "bbbb" || m.pendingQuestion != nil {
		t.Fatalf("resume into %q, picker %v", m.resumeInto, m.pendingQuestion)
	}
}

// Esc closes the picker and the window stays on its conversation.
func TestResumePickerEscChangesNothing(t *testing.T) {
	m := resumeModel(t, twoConversations, nil)
	resumeTyped(t, m, "/resume")
	if resumeKey(t, m, tea.KeyMsg{Type: tea.KeyEsc}) || m.resumeInto != "" || m.pendingQuestion != nil {
		t.Fatalf("after esc: resume into %q, picker %v", m.resumeInto, m.pendingQuestion)
	}
}

// /resume <n or id> goes straight there.
func TestResumeNamed(t *testing.T) {
	m := resumeModel(t, twoConversations, nil)
	if !resumeTyped(t, m, "/resume 8488c86b") || m.resumeInto != "id-8488c86b" {
		t.Fatalf("resume into %q", m.resumeInto)
	}
}

// Nothing to pick, an id nobody has, a running turn: each says why, and the
// window stays where it is.
func TestResumeRefusals(t *testing.T) {
	m := resumeModel(t, nil, nil)
	if resumeTyped(t, m, "/resume") || m.pendingQuestion != nil || !strings.Contains(lastSystem(m), "No other conversation") {
		t.Fatalf("an empty list: %q", lastSystem(m))
	}

	m = resumeModel(t, twoConversations, errors.New("no conversation with id zzzz"))
	if resumeTyped(t, m, "/resume zzzz") || m.resumeInto != "" || !strings.Contains(lastSystem(m), "Not resumed: no conversation with id zzzz") {
		t.Fatalf("an unknown id: %q", lastSystem(m))
	}

	m = resumeModel(t, twoConversations, nil)
	enter(t, m, "a task that runs")
	if resumeTyped(t, m, "/resume") || m.pendingQuestion != nil || !strings.Contains(lastSystem(m), "press Esc") {
		t.Fatalf("under a running turn: %q", lastSystem(m))
	}
}

func lastSystem(m *Model) string {
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Role == "system" {
			return m.messages[i].Content
		}
	}
	return ""
}
