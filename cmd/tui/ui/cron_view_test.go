package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The header shows the schedule and the bound; the number travels as JSON
// number and must still show.
func TestCronViewShowsScheduleAndBound(t *testing.T) {
	v := viewFor("cron")
	got := v.Label(`{"action":"every","every":"30s","task":"check whether CI passed","times":5}`, 120)
	if got != "Cron(every 30s ×5: check whether CI passed)" {
		t.Fatalf("label = %q", got)
	}
	if got := v.Label(`{"action":"every","every":"2m","task":"watch the deploy"}`, 120); !strings.Contains(got, "×10:") {
		t.Fatalf("the default bound should show: %q", got)
	}
	if got := v.Label(`{"action":"stop","id":"poll-42"}`, 120); got != "Cron(stop poll-42)" {
		t.Fatalf("stop = %q", got)
	}
	if got := v.Label(`{"action":"list"}`, 120); got != "Cron(list)" {
		t.Fatalf("list = %q", got)
	}
}

// A long task is a sentence the person reads to its end: it wraps inside the
// window instead of being cut (2027-01-02, "long sentence is cut").
func TestCronViewWrapsALongTaskInsideTheWindow(t *testing.T) {
	task := "Check gh pr checks 575 --repo guregodevo/memdoor. If the Build, vet & test check passed, report that and stop the job. If it failed, report the failing step."
	for _, width := range []int{40, 80, 120} {
		got := viewFor("cron").Label(`{"action":"every","every":"1m","task":"`+task+`"}`, width)
		lines := strings.Split(got, "\n")
		if len(lines) < 2 {
			t.Fatalf("width %d: want a wrapped label, got %q", width, got)
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > width-2 {
				t.Errorf("width %d: line %d is %d wide: %q", width, i, w, l)
			}
			if i > 0 && !strings.HasPrefix(l, cronLabelIndent) {
				t.Errorf("width %d: line %d is not indented: %q", width, i, l)
			}
		}
		if whole := strings.Join(strings.Fields(got), " "); whole != "Cron(every 1m ×10: "+task+")" {
			t.Errorf("width %d: the task is not whole: %q", width, whole)
		}
	}
}

// The window draws the whole task of a scheduled check, at any width.
func TestTheWindowShowsACronTaskToItsEnd(t *testing.T) {
	m := NewModel("http://x", "ws", "chan", "", nil)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	m = nm.(Model)
	msg := Message{Role: "tool_call", ToolName: "cron", ToolOutput: "Scheduled pr-1",
		ToolInput: `{"action":"every","every":"1m","task":"Check the pull request checks and, when the build check has passed, report the last line"}`}
	screen := plainText(m.renderMessage(msg))
	if !strings.Contains(strings.Join(strings.Fields(screen), " "), "report the last line)") {
		t.Fatalf("the end of the task is not on screen:\n%s", screen)
	}
	for _, l := range strings.Split(screen, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a line is wider than the window: %q", l)
		}
	}
}

// A scheduled check's answer lands in the transcript as a note, not as a turn.
func TestACronAnswerIsNotedWithoutATurn(t *testing.T) {
	m := NewModel("http://x", "ws", "chan", "", nil)
	step := func(msg tea.Msg) { nm, _ := m.Update(msg); m = nm.(Model) }
	step(tea.WindowSizeMsg{Width: 100, Height: 40})
	step(cronAnswerMsg{jobID: "poll-1", text: "Cron poll-1 — CI is still running (run 2 of 10)"})
	step(cronAnswerMsg{jobID: "poll-2", text: "Cron poll-2 — still deploying"})
	n := len(m.messages)
	step(cronAnswerMsg{jobID: "poll-1", text: "Cron poll-1 — 6 of 7 passed"})
	if len(m.messages) != n || m.messages[n-2].Content != "Cron poll-1 — 6 of 7 passed" {
		t.Fatalf("a check's next answer takes its line's place: %+v", m.messages[n-2:])
	}
	if !strings.Contains(m.viewport.View(), "6 of 7 passed") || strings.Contains(m.viewport.View(), "run 2 of 10") {
		t.Fatalf("the screen shows the latest answer only:\n%s", m.viewport.View())
	}
	// After a turn, the answer it acted on stays, and the next is a new line.
	m.messages = append(m.messages, Message{Role: "assistant", Content: "Looking."})
	step(cronAnswerMsg{jobID: "poll-1", text: "Cron poll-1 — all passed"})
	if len(m.messages) != n+2 {
		t.Fatalf("want a new line after a turn, got %d messages", len(m.messages))
	}
	last := m.messages[len(m.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "poll-1") {
		t.Fatalf("want a system note with the answer, got %+v", last)
	}
	if m.turnRunning {
		t.Fatal("an answer must not start or mark a turn")
	}
}
