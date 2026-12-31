package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// PROMPT HISTORY (#556): Up brings back the prompts sent from this
// directory, newest first, and Down goes forward again to the line that was
// being typed, as a shell does. Up acts when the cursor is on the box's
// first line and Down on its last, so both still move inside a prompt of
// several lines. With nothing to recall the keys scroll the transcript as
// before; PgUp, PgDown and the wheel always do.

// PromptHistory keeps the prompts a person sent, by project directory.
// cmd/cli hands in the one kept on disk; a page built without one keeps its
// own in memory.
type PromptHistory interface {
	Prompts(dir string) []string // oldest first
	Add(dir, prompt string)
}

// memoryHistory is a page's own history, gone with the window.
type memoryHistory struct{ byDir map[string][]string }

func newMemoryHistory() PromptHistory { return &memoryHistory{byDir: map[string][]string{}} }

func (h *memoryHistory) Prompts(dir string) []string { return h.byDir[dir] }

func (h *memoryHistory) Add(dir, prompt string) {
	h.byDir[dir] = append(h.byDir[dir], prompt)
}

// historyOf is the history a page uses: the one handed in, else its own.
func historyOf(h PromptHistory) PromptHistory {
	if h == nil {
		return newMemoryHistory()
	}
	return h
}

// notRecalling is recallAt while the box holds what the person is typing.
const notRecalling = -1

// rememberPrompt keeps a prompt that was sent. The same prompt twice in a
// row is kept once.
func (m *Model) rememberPrompt(prompt string) {
	m.recallAt = notRecalling
	dir := SessionDir()
	if sent := m.history.Prompts(dir); len(sent) > 0 && sent[len(sent)-1] == prompt {
		return
	}
	m.history.Add(dir, prompt)
}

// historyKey is Up and Down in the box. It reports whether it took the key.
func (m *Model) historyKey(k tea.KeyMsg) bool {
	if m.showAutocomplete || m.showFileMentions || m.pendingQuestion != nil || m.connect != nil ||
		m.filesPanel != nil || m.turnGraph != nil || m.mcpPanel != nil || m.workflowPanel != nil || m.routePicker != nil {
		return false
	}
	switch k.Type {
	case tea.KeyUp:
		if m.input.Line() != 0 {
			return false
		}
		if m.recallAt == notRecalling {
			// The list is read when recalling starts, so a prompt another
			// window sent from this directory is there too.
			m.recalled = m.history.Prompts(SessionDir())
			if len(m.recalled) == 0 {
				return false
			}
			m.recallDraft, m.recallAt = m.input.Value(), len(m.recalled)
		}
		if m.recallAt > 0 {
			m.recallAt--
			m.showRecalled(m.recalled[m.recallAt])
		}
		return true
	case tea.KeyDown:
		if m.recallAt == notRecalling || m.input.Line() != strings.Count(m.input.Value(), "\n") {
			return false
		}
		if m.recallAt++; m.recallAt >= len(m.recalled) {
			m.recallAt = notRecalling
			m.showRecalled(m.recallDraft)
			return true
		}
		m.showRecalled(m.recalled[m.recallAt])
		return true
	}
	return false
}

func (m *Model) showRecalled(prompt string) {
	m.input.SetValue(prompt)
	m.input.CursorEnd()
	m.growInput()
}
