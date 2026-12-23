package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// A shell call that is done and succeeded is not worth its output on screen:
// the person watched it run, and what stays is that it ran. Consecutive ones
// are one line of the transcript ("Ran 3 shell commands"); ctrl+o draws each
// with its command and its output, in grey (issue #455). A call that failed
// keeps its frame.
//
// The newest call of a running turn keeps its frame too, until something
// follows it: a command that takes no time would otherwise never be on screen,
// only counted.

// quietShell reports whether msg is a shell call that finished and succeeded.
func quietShell(msg Message) bool {
	if msg.Role != "tool_call" {
		return false
	}
	_, shell := viewFor(msg.ToolName).(commandView)
	return shell && toolState(msg) == toolSucceeded
}

// shellHeld reports whether message i is the shell call a running turn has
// just finished: the last message, still shown with its command and output.
func (m Model) shellHeld(i int) bool {
	return i == len(m.messages)-1 && m.busy() && quietShell(m.messages[i])
}

// shellRun returns the run of quiet shell calls message i belongs to: where
// it starts and how many it holds. n is 0 when i is not one.
func (m Model) shellRun(i int) (start, n int) {
	if i < 0 || i >= len(m.messages) || !quietShell(m.messages[i]) || m.shellHeld(i) {
		return i, 0
	}
	// What is printed to scrollback is frozen: a run does not reach back
	// across that line, or the calls after it would be drawn by a head that
	// is no longer drawn (ctrl+o, a flush, ctrl+o again).
	floor := 0
	if i >= m.printedThrough {
		floor = m.printedThrough
	}
	start = i
	for start > floor && quietShell(m.messages[start-1]) {
		start--
	}
	end := i + 1
	for end < len(m.messages) && quietShell(m.messages[end]) && !m.shellHeld(end) {
		end++
	}
	return start, end - start
}

// shellRunOpen reports whether the run that starts at start and holds n calls
// can still grow: a shell call right after it is still running or still held,
// or the run ends the transcript while a turn runs. An open run is not printed to
// scrollback, where its count could not change.
func (m Model) shellRunOpen(start, n int) bool {
	end := start + n
	if end >= len(m.messages) {
		return m.busy()
	}
	next := m.messages[end]
	_, shell := viewFor(next.ToolName).(commandView)
	return next.Role == "tool_call" && shell && (!next.toolSettled() || m.shellHeld(end))
}

// shellRunLine is the one line a run of n quiet shell calls leaves.
func shellRunLine(n int) string {
	marker := lipgloss.NewStyle().Foreground(lipgloss.Color(colOK)).Render("⏺")
	text := "Ran 1 shell command"
	if n > 1 {
		text = fmt.Sprintf("Ran %d shell commands", n)
	}
	return marker + " " + lipgloss.NewStyle().Foreground(lipgloss.Color(colDim)).Render(text)
}

// dimLines draws each line of a finished command's output as secondary text.
func dimLines(text string) string {
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color(colDim))
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = dim.Render(l)
	}
	return strings.Join(lines, "\n")
}
