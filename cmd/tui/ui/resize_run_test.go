package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A flush never cuts a run of quiet calls in two: the head printed with the
// whole run's count, then the calls left behind drawn as a run of their own
// ("Ran 5 shell commands", then "Ran 4 shell commands" for the same calls).
func TestAFlushDoesNotCutARun(t *testing.T) {
	m := scrollbackModel(t)
	for i := 0; i < 10; i++ {
		m.messages = append(m.messages, say("filler"))
	}
	for i := 0; i < 5; i++ {
		m.messages = append(m.messages, ranTool("bash", "out"))
	}
	m.messages = append(m.messages, say(strings.Repeat("a long answer\n\n", 30)))

	var printed strings.Builder
	for {
		chunk, through := m.nextFlush()
		if through <= m.printedThrough {
			break
		}
		printed.WriteString(chunk)
		m.printedThrough = through
	}
	all := stripANSI(printed.String() + "\n" + m.renderMessages())
	if n := strings.Count(all, "shell command"); n != 1 || !strings.Contains(all, "Ran 5 shell commands") {
		t.Fatalf("one run is one line, printed or live; got %d:\n%s", n, all)
	}
}

// A resize draws the live transcript again at the new width: every word is
// still on screen, wrapped, not cut at the right edge.
func TestAResizeRewrapsTheLiveTranscript(t *testing.T) {
	m := scrollbackModel(t)
	var words []string
	for i := 0; i < 40; i++ {
		words = append(words, marker(i))
	}
	m.messages = []Message{say(strings.Join(words, " "))}
	m.viewport.SetContent(m.renderMessages())

	next, _ := m.Update(tea.WindowSizeMsg{Width: 50, Height: 40})
	m = next.(Model)
	got := stripANSI(m.View())
	for _, w := range words {
		if !strings.Contains(got, w) {
			t.Fatalf("%s is cut off after the window shrank to 50 columns:\n%s", w, got)
		}
	}
}
