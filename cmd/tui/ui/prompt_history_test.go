package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func historyModel(t *testing.T) *Model {
	t.Helper()
	m := NewModel("http://x", "ws", "chan", "", func(agent, w, text string) error { return nil })
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(websocketConnectedMsg{})
	m = nm.(Model)
	return &m
}

// arrow presses the key, then lets a message that is not a key through, as a
// spinner tick or a status read does between two keypresses: it is there
// that a recalled slash command once opened the dropdown, which took the
// next arrow.
func arrow(m *Model, k tea.KeyType) string {
	nm, _ := m.Update(tea.KeyMsg{Type: k})
	nm, _ = nm.(Model).Update(statusTickMsg{})
	*m = nm.(Model)
	return m.input.Value()
}

// Up goes back through the prompts sent, newest first, and stops at the
// oldest; Down comes forward again and ends on what was being typed.
func TestUpAndDownRecallThePromptsSent(t *testing.T) {
	m := historyModel(t)
	turn(t, m, "add a login page")
	turn(t, m, "make it blue")
	m.showAutocomplete = false
	enter(t, m, "/help")
	m.showAutocomplete = false

	m.input.SetValue("half a thou")
	for i, want := range []string{"/help", "make it blue", "add a login page", "add a login page"} {
		if got := arrow(m, tea.KeyUp); got != want {
			t.Fatalf("Up %d: %q, want %q", i+1, got, want)
		}
	}
	for i, want := range []string{"make it blue", "/help", "half a thou"} {
		if got := arrow(m, tea.KeyDown); got != want {
			t.Fatalf("Down %d: %q, want %q", i+1, got, want)
		}
	}
	// Past the newest, Down is the transcript's again and the box is left alone.
	if got := arrow(m, tea.KeyDown); got != "half a thou" {
		t.Fatalf("Down past the draft: %q", got)
	}
}

// The same prompt sent twice in a row is one entry.
func TestAPromptSentTwiceIsRecalledOnce(t *testing.T) {
	m := historyModel(t)
	turn(t, m, "run the tests")
	turn(t, m, "run the tests")
	turn(t, m, "now fix them")
	if a, b, c := arrow(m, tea.KeyUp), arrow(m, tea.KeyUp), arrow(m, tea.KeyUp); a != "now fix them" || b != "run the tests" || c != "run the tests" {
		t.Fatalf("recalled %q, %q, %q", a, b, c)
	}
}

// With nothing sent, Up changes nothing in the box. In a prompt of several
// lines it moves the cursor until the first line, and only then recalls.
func TestUpLeavesTheBoxAloneWhenItShould(t *testing.T) {
	m := historyModel(t)
	m.input.SetValue("typing")
	if got := arrow(m, tea.KeyUp); got != "typing" || m.recallAt != notRecalling {
		t.Fatalf("Up with nothing sent: %q, recalling %d", got, m.recallAt)
	}

	turn(t, m, "an earlier prompt")
	m.input.SetValue("line one\nline two")
	m.input.CursorEnd()
	m.growInput()
	if got := arrow(m, tea.KeyUp); got != "line one\nline two" {
		t.Fatalf("Up on the second line recalled: %q", got)
	}
	if got := arrow(m, tea.KeyUp); got != "an earlier prompt" {
		t.Fatalf("Up on the first line: %q", got)
	}
	if got := arrow(m, tea.KeyDown); got != "line one\nline two" {
		t.Fatalf("Down back to the draft: %q", got)
	}
}

// The question picker keeps its arrows.
func TestThePickerKeepsItsArrows(t *testing.T) {
	m := historyModel(t)
	turn(t, m, "an earlier prompt")
	m.pendingQuestion = &pendingQuestion{id: "q", question: "Which?", options: []string{"A", "B"}}
	if got := arrow(m, tea.KeyUp); got != "" || m.pendingQuestion.index != 1 {
		t.Fatalf("Up in the picker: box %q, index %d", got, m.pendingQuestion.index)
	}
}

// A command run from the slash dropdown is remembered like one typed out.
func TestACommandFromTheDropdownIsRecalled(t *testing.T) {
	m := historyModel(t)
	for _, r := range "/hel" {
		nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		*m = nm.(Model)
	}
	if !m.showAutocomplete {
		t.Fatal("the dropdown did not open")
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	*m = nm.(Model)
	m.showAutocomplete = false
	if got := arrow(m, tea.KeyUp); got != "/help" {
		t.Fatalf("Up after a command from the dropdown: %q", got)
	}
}

// Typing ends a recall: the slash dropdown opens again on a recalled command
// that is being changed.
func TestTypingEndsARecall(t *testing.T) {
	m := historyModel(t)
	m.showAutocomplete = false
	enter(t, m, "/help")
	m.showAutocomplete = false
	if got := arrow(m, tea.KeyUp); got != "/help" || m.showAutocomplete {
		t.Fatalf("recalled %q, dropdown open %v", got, m.showAutocomplete)
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	*m = nm.(Model)
	if m.recallAt != notRecalling || !m.showAutocomplete {
		t.Fatalf("after a keystroke: recalling %d, dropdown open %v", m.recallAt, m.showAutocomplete)
	}
}
