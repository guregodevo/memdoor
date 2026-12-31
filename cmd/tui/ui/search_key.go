package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const searchCommand = "/search"

// searchKey is ctrl+r: /search with what is in the box as the query. An
// empty box gets "/search " to type the query after; a box that already
// holds a command is left as it is.
func (m *Model) searchKey() tea.Cmd {
	query := strings.TrimSpace(m.input.Value())
	switch {
	case query == "":
		m.input.SetValue(searchCommand + " ")
		m.input.CursorEnd()
		return nil
	case strings.HasPrefix(query, "/"):
		return nil
	}
	typed := searchCommand + " " + query
	m.messages = append(m.messages, Message{Role: "user", Content: typed, Timestamp: time.Now()})
	m.rememberPrompt(typed)
	m.input.Reset()
	m.growInput()
	cmd := m.runNetworkCmd(strings.Fields(typed))
	m.viewport.SetContent(m.renderMessages())
	m.gotoBottom()
	return cmd
}
