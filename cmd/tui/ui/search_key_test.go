package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+r searches for what is in the box; an empty box gets the command to
// type a query after; a command in the box is left alone.
func TestCtrlRIsSearch(t *testing.T) {
	m := historyModel(t)
	var asked []string
	m.searchOp = func(query string) (string, error) {
		asked = append(asked, query)
		return "one hit", nil
	}
	// The key through Update, for what it does to the box; the search it
	// returns is run from searchKey itself, as Update batches it with the
	// window's other commands.
	press := func() {
		if m.input.Value() == "" || m.input.Value()[0] == '/' {
			nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
			*m = nm.(Model)
			return
		}
		if cmd := m.searchKey(); cmd != nil {
			cmd()
		}
	}

	press()
	if got := m.input.Value(); got != "/search " || len(asked) != 0 {
		t.Fatalf("an empty box: %q, asked %q", got, asked)
	}

	m.showAutocomplete = false
	m.input.SetValue("login page")
	press()
	if len(asked) != 1 || asked[0] != "login page" || m.input.Value() != "" {
		t.Fatalf("a query in the box: asked %q, box %q", asked, m.input.Value())
	}

	m.input.SetValue("/model")
	press()
	if len(asked) != 1 || m.input.Value() != "/model" {
		t.Fatalf("a command in the box: asked %q, box %q", asked, m.input.Value())
	}
}
