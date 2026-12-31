package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// /rewind (#557): a turn that went wrong is dropped from what the agent
// remembers, and its prompt comes back into the box to be changed and sent
// again. The gateway drops the turns (POST /api/sessions/rewind); the screen
// keeps what happened and says where the agent's memory now ends. The files
// the dropped turns changed are put back by the gateway (#564), and the note
// names them.

// markTurn marks the newest user message as one sent to the agent.
func (m *Model) markTurn() {
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Role == "user" {
			m.messages[i].Turn = true
			return
		}
	}
}

// turnPrompt is the prompt of the nth turn back that this window sent, ""
// when it sent fewer (a resumed conversation's earlier turns are not marked).
func (m *Model) turnPrompt(n int) string {
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Turn {
			if n--; n == 0 {
				return m.messages[i].Content
			}
		}
	}
	return ""
}

func (m *Model) rewindCommand(args []string) tea.Cmd {
	if m.rewind == nil {
		m.note("Rewind isn't available in this build.")
		return nil
	}
	turns := 1
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 || len(args) > 1 {
			m.note("/rewind drops the last turn from what the agent remembers; /rewind N drops the last N.")
			return nil
		}
		turns = n
	}
	if m.busy() || len(m.queued) > 0 {
		m.note("A turn is running: press Esc, then /rewind.")
		return nil
	}
	op, agent, prompt := m.rewind, m.codeAgent, m.turnPrompt(turns)
	return func() tea.Msg {
		files, err := op(agent, turns)
		return rewoundMsg{turns: turns, prompt: prompt, files: files, err: err}
	}
}

// rewound shows the gateway's answer and puts the dropped prompt back.
func (m *Model) rewound(msg rewoundMsg) {
	if msg.err != nil {
		m.note("Not rewound: " + msg.err.Error())
		return
	}
	what := "the last turn"
	if msg.turns > 1 {
		what = fmt.Sprintf("the last %d turns", msg.turns)
	}
	m.note("Rewound: the agent no longer remembers " + what + ". " + msg.files.sentence())
	for n := msg.turns; n > 0; n-- {
		m.unmarkLastTurn()
	}
	if msg.prompt != "" && m.input.Value() == "" {
		m.input.SetValue(msg.prompt)
		m.input.CursorEnd()
		m.growInput()
	}
}

// rewoundFilesNamed is how many file names a note lists before "and N more".
const rewoundFilesNamed = 8

func namedFiles(files []string) string {
	if len(files) <= rewoundFilesNamed {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(files[:rewoundFilesNamed], ", "), len(files)-rewoundFilesNamed)
}

// sentence says what happened to the files.
func (f RewoundFiles) sentence() string {
	var parts []string
	if n := len(f.Restored); n > 0 {
		parts = append(parts, fmt.Sprintf("Put back %d file%s: %s.", n, plural(n), namedFiles(f.Restored)))
	}
	if n := len(f.Skipped); n > 0 {
		parts = append(parts, fmt.Sprintf("Left alone, changed since: %s.", namedFiles(f.Skipped)))
	}
	if f.Error != "" {
		parts = append(parts, "Files not all put back: "+f.Error+".")
	}
	if len(parts) == 0 {
		return "No file was put back: those turns have no snapshot of the project, or changed nothing."
	}
	return strings.Join(parts, " ")
}

// unmarkLastTurn takes the newest sent turn out of the count: it is dropped,
// so a second /rewind counts back from the turn before it.
func (m *Model) unmarkLastTurn() {
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Turn {
			m.messages[i].Turn = false
			return
		}
	}
}
