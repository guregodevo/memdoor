package ui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// A shell call that is done and succeeded is not worth its output on screen:
// the person watched it run, and what stays is that it ran. Consecutive ones
// are one line of the transcript ("Ran 3 shell commands"); ctrl+o draws each
// with its command and its output, in grey (issue #455). A call that failed
// keeps its frame.
//
// Reads and searches of the project are a run of their own, on the same
// terms: "Read 5 files, searched 2 patterns".
//
// The newest call of a running turn keeps its frame too, until something
// follows it: a command that takes no time would otherwise never be on screen,
// only counted.

// runKind is which run a quiet call joins; runNone for a call that keeps its
// frame.
type runKind int

const (
	runNone runKind = iota
	runShell
	runLook
)

// What a look call did, as its run's line counts it.
const (
	lookRead   = "read"
	lookList   = "list"
	lookSearch = "search"
)

// lookVerb is what a tool that looks at the project does; "" for any other
// tool. A fetch, a web search and a judged read keep their frames: what they
// brought back is what the person reads.
func lookVerb(tool string) string {
	switch strings.ToLower(tool) {
	case "read", "read_file":
		return lookRead
	case "ls":
		return lookList
	case "grep", "glob", "locate", "search":
		return lookSearch
	}
	return ""
}

// toolRunKind is the run a tool's calls join, whatever their state.
func toolRunKind(tool string) runKind {
	if _, shell := viewFor(tool).(commandView); shell {
		return runShell
	}
	if lookVerb(tool) != "" {
		return runLook
	}
	return runNone
}

// quietKind is the run msg joins: a call that finished and succeeded.
func quietKind(msg Message) runKind {
	if msg.Role != "tool_call" || msg.Expanded || toolState(msg) != toolSucceeded {
		return runNone
	}
	return toolRunKind(msg.ToolName)
}

// runHeld reports whether message i is the call a running turn has just
// finished: the last message, still shown with its frame.
func (m Model) runHeld(i int) bool {
	return i == len(m.messages)-1 && m.busy() && quietKind(m.messages[i]) != runNone
}

// quietRun returns the run of quiet calls of one kind message i belongs to:
// where it starts and how many it holds. n is 0 when i is not one.
func (m Model) quietRun(i int) (start, n int) {
	if i < 0 || i >= len(m.messages) || m.runHeld(i) {
		return i, 0
	}
	kind := quietKind(m.messages[i])
	if kind == runNone {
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
	for start > floor && quietKind(m.messages[start-1]) == kind {
		start--
	}
	end := i + 1
	for end < len(m.messages) && quietKind(m.messages[end]) == kind && !m.runHeld(end) {
		end++
	}
	return start, end - start
}

// quietRunOpen reports whether the run that starts at start and holds n calls
// can still grow: a call of its kind right after it is still running or still
// held, or the run ends the transcript while a turn runs. An open run is not
// printed to scrollback, where its count could not change.
func (m Model) quietRunOpen(start, n int) bool {
	end := start + n
	if end >= len(m.messages) {
		return m.busy()
	}
	next := m.messages[end]
	same := toolRunKind(next.ToolName) == toolRunKind(m.messages[start].ToolName)
	return next.Role == "tool_call" && same && (!next.toolSettled() || m.runHeld(end))
}

// runLine is the one line a run of quiet calls leaves.
func runLine(run []Message) string {
	marker := lipgloss.NewStyle().Foreground(lipgloss.Color(colOK)).Render("⏺")
	text := fmt.Sprintf("Ran %d shell command%s", len(run), plural(len(run)))
	if len(run) > 0 && toolRunKind(run[0].ToolName) == runLook {
		text = lookLine(run)
	}
	return marker + " " + lipgloss.NewStyle().Foreground(lipgloss.Color(colDim)).Render(text)
}

// lookLine counts what a run of reads and searches looked at: each file and
// each directory once, however many calls read it.
func lookLine(run []Message) string {
	seen := map[string]bool{}
	count := map[string]int{}
	for i, msg := range run {
		verb := lookVerb(msg.ToolName)
		what := strings.Join([]string{stringField(msg.ToolInput, "file_path"), stringField(msg.ToolInput, "path")}, "")
		if verb == lookSearch || what == "" {
			what = fmt.Sprint(i) // a search, or a call that names nothing, counts as itself
		}
		if key := verb + "\x00" + what; !seen[key] {
			seen[key] = true
			count[verb]++
		}
	}
	var parts []string
	for _, p := range []struct{ verb, one, many string }{
		{lookRead, "read %d file", "read %d files"},
		{lookList, "listed %d directory", "listed %d directories"},
		{lookSearch, "searched %d pattern", "searched %d patterns"},
	} {
		if n := count[p.verb]; n == 1 {
			parts = append(parts, fmt.Sprintf(p.one, n))
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf(p.many, n))
		}
	}
	line := []rune(strings.Join(parts, ", "))
	if len(line) > 0 {
		line[0] = unicode.ToUpper(line[0])
	}
	return string(line)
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
