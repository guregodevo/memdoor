package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A word that arrives in one read is text, also when a key has its name.
func TestAWordNamedLikeAKeyIsTyped(t *testing.T) {
	for _, word := range []string{"up", "down", "left", "right", "home", "end", "enter", "delete", "backspace", "tab", "esc"} {
		m := NewModel("http://x", "ws", "chan", "", nil)
		for _, k := range []tea.KeyMsg{
			{Type: tea.KeyRunes, Runes: []rune("go")},
			{Type: tea.KeySpace, Runes: []rune(" ")},
			{Type: tea.KeyRunes, Runes: []rune(word)},
			{Type: tea.KeySpace, Runes: []rune(" ")},
			{Type: tea.KeyRunes, Runes: []rune("to")},
		} {
			next, _ := m.Update(k)
			m = next.(Model)
		}
		if got, want := m.input.Value(), "go "+word+" to"; got != want {
			t.Errorf("typed %q, the input has %q", want, got)
		}
	}
}

// The keys themselves still work.
func TestAKeyIsStillAKey(t *testing.T) {
	m := NewModel("http://x", "ws", "chan", "", nil)
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("ab")}, {Type: tea.KeyLeft}, {Type: tea.KeyRunes, Runes: []rune("x")}} {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	if got := m.input.Value(); got != "axb" {
		t.Errorf("got %q", got)
	}
}
