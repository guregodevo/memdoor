package ui

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// A CLICK ON A CALL EXPANDS IT. A frame in the transcript is a preview: two
// lines of the command, the last lines of what it printed, and a finished
// command is only counted ("Ran 3 shell commands"). A click on the frame
// draws that call whole, where it is; a second click folds it back. ctrl+o
// still does it for every frame at once.
//
// A frame already printed to the scrollback is frozen (scrollback.go): a click
// on one prints the call again, whole, under what is printed, once. A frame
// printed whole stays as it is.

// mouseEnv turns the mouse off for a window: MEMDOOR_MOUSE=off. The wheel
// then scrolls the terminal's own history and a click does nothing.
const mouseEnv = "MEMDOOR_MOUSE"

// MouseWanted reports whether the window captures the mouse at launch.
func MouseWanted() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(mouseEnv))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// callClickMsg is a click the App resolved (pages.go): a line of the live
// transcript, or the message a printed row belongs to; msg is noOwner for a
// click on nothing.
type callClickMsg struct {
	live bool
	line int
	msg  int
}

// mouseCommand is "/mouse": it turns the mouse off, or on again.
func (m *Model) mouseCommand() tea.Cmd {
	m.mouseOff = !m.mouseOff
	if m.mouseOff {
		m.note("mouse off: the wheel scrolls the terminal's history, a click expands nothing. /mouse turns it on")
		return tea.DisableMouse
	}
	m.note("mouse on: click a tool call to see all of it. /mouse turns it off")
	return tea.EnableMouseCellMotion
}

// clickCall handles a click: the call it is on expands, or folds back.
func (m *Model) clickCall(c callClickMsg) tea.Cmd {
	i := c.msg
	if c.live {
		_, owners := m.renderOwned(m.printedThrough, len(m.messages))
		if c.line < 0 || c.line >= len(owners) {
			return nil
		}
		i = owners[c.line]
	}
	if i < 0 || i >= len(m.messages) || m.messages[i].Role != "tool_call" {
		return nil
	}
	// The line of a run stands for every call it counts.
	calls := []int{i}
	if start, n := m.quietRun(i); n > 0 && !m.expandTools {
		calls = calls[:0]
		for j := start; j < start+n; j++ {
			calls = append(calls, j)
		}
	}
	if i < m.printedThrough {
		if m.messages[i].Expanded {
			return nil
		}
		for _, j := range calls {
			m.messages[j].Expanded = true
		}
		return m.reprintCalls(calls)
	}
	open := !m.messages[i].Expanded
	for _, j := range calls {
		m.messages[j].Expanded = open
	}
	m.viewport.SetContent(m.renderMessages())
	return nil
}

// reprintCalls prints printed calls again, whole.
func (m *Model) reprintCalls(calls []int) tea.Cmd {
	var blocks []string
	var owners []int
	for _, j := range calls {
		msg := m.messages[j]
		msg.Expanded = true
		block := m.renderMessage(msg)
		blocks = append(blocks, block)
		for range strings.Count(block, "\n") + 1 {
			owners = append(owners, noOwner)
		}
	}
	text := strings.Join(blocks, "\n")
	// The blank line the transcript puts between a call and what is not one.
	if n := m.printedThrough; n < len(m.messages) && m.messages[n].Role != "tool_call" {
		text += "\n"
	}
	m.screen.print(m.page, text, owners)
	return tea.Println(text)
}
