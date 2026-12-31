package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A streaming bash tool renders a live tail while running, then collapses to the
// compact result, its time on the call's line, when it completes.
func TestBashLiveTailRendersThenCollapses(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", nil)
	step := func(msg tea.Msg) { nm, cmd := m.Update(msg); m = nm.(Model); runCmd(cmd) }
	step(tea.WindowSizeMsg{Width: 100, Height: 40})
	step(websocketConnectedMsg{})

	// Tool starts, then streams three lines.
	step(toolCallStartMsg{toolName: "bash", toolInput: `{"command":"tail -f log"}`})
	// Each update carries the output SO FAR (cumulative), matching the gateway.
	step(toolOutputDeltaMsg{toolName: "bash", chunk: "line 1\n"})
	step(toolOutputDeltaMsg{toolName: "bash", chunk: "line 1\nline 2\n"})
	step(toolOutputDeltaMsg{toolName: "bash", chunk: "line 1\nline 2\nline 3\n"})

	running := stripANSI(m.renderMessages())
	if !strings.Contains(running, "line 3") {
		t.Errorf("live tail did not show the newest line:\n%s", running)
	}
	if !strings.Contains(running, "⎿ (0s · 3 lines)") {
		t.Errorf("the running tally is missing:\n%s", running)
	}
	if strings.Contains(running, "Elapsed:") || strings.Contains(running, "live · ") {
		t.Errorf("the tally replaces the Elapsed line and the live header:\n%s", running)
	}

	// Completion leaves one line; ctrl+o shows the frame with its time.
	for i := range m.messages {
		if m.messages[i].Role == "tool_call" && m.messages[i].ToolName == "bash" {
			m.messages[i].Timestamp = time.Now().Add(-2 * time.Second)
		}
	}
	step(toolCallCompleteMsg{toolName: "bash", toolOutput: "line 1\nline 2\nline 3\n"})

	done := stripANSI(m.renderMessages())
	if !strings.Contains(done, "Ran 1 shell command") || strings.Contains(done, "line 3") || strings.Contains(done, "live · ") {
		t.Errorf("a finished command is one line, its output gone:\n%s", done)
	}
	m.expandTools = true
	done = stripANSI(m.renderMessages())
	if strings.Contains(done, "live · ") {
		t.Errorf("live pane should be gone after completion:\n%s", done)
	}
	if !strings.Contains(done, "Bash(tail -f log) · 2s") {
		t.Errorf("the time a finished call took belongs on its line:\n%s", done)
	}
	if strings.Contains(done, "Took:") || strings.Contains(done, "lines)") {
		t.Errorf("no Took line and no running tally after completion:\n%s", done)
	}
	if !strings.Contains(done, "line 3") {
		t.Errorf("final output missing:\n%s", done)
	}
}

// The tail is bounded to liveTailLines: a burst of many lines shows only the
// newest N, so the frame never blows up the transcript.
func TestBashLiveTailIsBounded(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", nil)
	step := func(msg tea.Msg) { nm, cmd := m.Update(msg); m = nm.(Model); runCmd(cmd) }
	step(tea.WindowSizeMsg{Width: 100, Height: 40})
	step(websocketConnectedMsg{})
	step(toolCallStartMsg{toolName: "bash", toolInput: `{"command":"seq 100"}`})

	// Stream 100 lines, each update carrying the cumulative buffer.
	var buf strings.Builder
	for i := 1; i <= 100; i++ {
		buf.WriteString("row " + itoaTest(i) + "\n")
		step(toolOutputDeltaMsg{toolName: "bash", chunk: buf.String()})
	}

	out := stripANSI(m.renderMessages())
	if !strings.Contains(out, "row 100") {
		t.Errorf("newest line missing:\n%s", out)
	}
	if strings.Contains(out, "row 1\n") && !strings.Contains(out, "row 100") {
		t.Error("should not show the oldest lines once past the window")
	}
	if !strings.Contains(out, "· 100 lines)") {
		t.Errorf("total-line count header wrong:\n%s", out)
	}
	// only ~liveTailLines rows should be drawn in the pane
	drawn := strings.Count(out, "row ")
	if drawn > liveTailLines+1 {
		t.Errorf("pane drew %d rows, expected at most %d", drawn, liveTailLines)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

// The live tail, the tally and the time are gated on the generic Streamed flag (set
// when deltas arrive), NOT on the tool being "bash" — so ANY tool registered as
// a streamingExecutor renders the same way. Drive a non-bash tool name and
// assert the same UI appears.
func TestLiveTailWorksForAnyStreamingTool(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", nil)
	step := func(msg tea.Msg) { nm, cmd := m.Update(msg); m = nm.(Model); runCmd(cmd) }
	step(tea.WindowSizeMsg{Width: 100, Height: 40})
	step(websocketConnectedMsg{})

	step(toolCallStartMsg{toolName: "web_search", toolInput: `{"query":"go"}`})
	step(toolOutputDeltaMsg{toolName: "web_search", chunk: "result a\n"})
	step(toolOutputDeltaMsg{toolName: "web_search", chunk: "result a\nresult b\n"})

	running := stripANSI(m.renderMessages())
	if !strings.Contains(running, "result b") || !strings.Contains(running, "⎿ (0s · 2 lines)") {
		t.Errorf("non-bash streaming tool did not render a live tail:\n%s", running)
	}

	for i := range m.messages {
		if m.messages[i].Role == "tool_call" {
			m.messages[i].Timestamp = time.Now().Add(-3 * time.Second)
		}
	}
	step(toolCallCompleteMsg{toolName: "web_search", toolOutput: "result a\nresult b\n"})
	done := stripANSI(m.renderMessages())
	if !strings.Contains(done, "web_search(go) · 3s") {
		t.Errorf("the time is missing for a non-bash streaming tool:\n%s", done)
	}
}

// A completed command's frame must keep the TAIL, not the head: counting 1..10
// with an 8-line cap used to show 1-8 and hide 9 and 10 — the newest lines, and
// exactly the ones the user watched stream past.
func TestCompletedOutputKeepsTheTail(t *testing.T) {
	var lines []string
	for i := 1; i <= 10; i++ {
		lines = append(lines, itoaTest(i))
	}
	out := stripANSI(resultBlock(strings.Join(lines, "\n"), 8, false))

	if !strings.Contains(out, "\n     9") || !strings.Contains(out, "\n     10") {
		t.Errorf("the newest lines (9, 10) must survive the cap:\n%s", out)
	}
	if !strings.Contains(out, "earlier lines") {
		t.Errorf("expected an elision note for the hidden head:\n%s", out)
	}
	// Expanded shows everything, including the head.
	full := stripANSI(resultBlock(strings.Join(lines, "\n"), 8, true))
	if !strings.Contains(full, "\n     1\n") && !strings.HasPrefix(strings.TrimSpace(full), "⎿ 1") {
		t.Errorf("ctrl+o expand should show the first line too:\n%s", full)
	}
}

// A running command that describes itself reads as the description and its
// clock, then the first two lines of the command and what it has to show.
func TestARunningCommandShowsItsPreviewAndTally(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", nil)
	step := func(msg tea.Msg) { nm, cmd := m.Update(msg); m = nm.(Model); runCmd(cmd) }
	step(tea.WindowSizeMsg{Width: 100, Height: 40})
	step(websocketConnectedMsg{})

	input := `{"description":"Polling the new box","command":"K=$(cat key)\nfor i in $(seq 1 16); do\n  curl -s host\ndone"}`
	step(toolCallStartMsg{toolName: "bash", toolInput: input})
	for i := range m.messages {
		if m.messages[i].Role == "tool_call" {
			m.messages[i].Timestamp = time.Now().Add(-549 * time.Second)
		}
	}
	step(toolOutputDeltaMsg{toolName: "bash", chunk: "a\nb\n"})

	running := stripANSI(m.renderMessages())
	for _, want := range []string{
		"Polling the new box · 9m 9s",
		"  ⎿ $ K=$(cat key)\n      for i in $(seq 1 16); do… (9m 9s · 2 lines)",
	} {
		if !strings.Contains(running, want) {
			t.Errorf("missing %q in:\n%s", want, running)
		}
	}
	if strings.Contains(running, "curl -s host") {
		t.Errorf("a collapsed command shows its first two lines only:\n%s", running)
	}

	m.expandTools = true
	if whole := stripANSI(m.renderMessages()); !strings.Contains(whole, "      done (9m 9s · 2 lines)") {
		t.Errorf("expanded, the command is whole:\n%s", whole)
	}
}

// A click on the line that counts finished commands draws each of them whole;
// a click on one of those folds it back. The App turns the click's screen row
// into the transcript line.
func TestAClickExpandsTheCallItIsOn(t *testing.T) {
	first := NewPage(PageConfig{Agent: "coder", Paged: true})
	var model tea.Model = NewApp(first, func(string, int) (Model, error) { return Model{}, nil })
	step := func(msg tea.Msg) {
		next, cmd := model.Update(msg)
		model = next
		runCmd(cmd)
	}
	page := func() Model { return model.(App).Current() }
	step(tea.WindowSizeMsg{Width: 100, Height: 12})
	step(websocketConnectedMsg{})

	long := strings.Repeat("row\n", 30)
	input := `{"description":"List them","command":"one\ntwo\nthree"}`
	step(toolCallStartMsg{toolName: "bash", toolInput: input})
	step(toolCallCompleteMsg{toolName: "bash", toolOutput: long})
	if got := stripANSI(page().renderMessages()); !strings.Contains(got, "Ran 1 shell command") {
		t.Fatalf("a finished command is one line:\n%s", got)
	}

	// The block is drawn, and reaches the last row: its rows are known.
	view := model.View()
	app := model.(App)
	top := app.screen.top
	if !app.screen.known {
		t.Fatalf("a block that fills the terminal has a known top:\n%s", view)
	}
	row := -1
	for i, line := range strings.Split(stripANSI(view), "\n") {
		if strings.Contains(line, "Ran 1 shell command") {
			row = top + i
		}
	}
	if row < 0 {
		t.Fatalf("the run's line is not in the block:\n%s", view)
	}
	click := tea.MouseMsg{X: 4, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
	step(click)
	open := stripANSI(page().renderRange(0, len(page().messages)))
	for _, want := range []string{"List them", "      three"} {
		if !strings.Contains(open, want) {
			t.Errorf("the clicked call is not whole, missing %q:\n%s", want, open)
		}
	}
	if n := strings.Count(open, "row"); n != 30 {
		t.Errorf("the clicked call shows %d of its 30 lines:\n%s", n, open)
	}

	// A second click, on the open frame, folds it back.
	step(click)
	if got := stripANSI(page().renderRange(0, len(page().messages))); !strings.Contains(got, "Ran 1 shell command") {
		t.Errorf("a second click folds the call back:\n%s", got)
	}
}

// A frame printed to the scrollback cannot be redrawn: a click prints the
// call again, whole, and only once.
func TestAClickOnAPrintedCallPrintsItWholeOnce(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", nil)
	m.messages = []Message{
		{Role: "tool_call", ToolName: "bash", ToolInput: `{"command":"seq 30"}`, ToolOutput: strings.Repeat("row\n", 30), ToolDone: true},
		{Role: "assistant", Content: "done"},
	}
	m.printedThrough = 1

	if cmd := m.clickCall(callClickMsg{msg: 0}); cmd == nil {
		t.Fatal("a click on a printed call prints it again")
	}
	if !m.messages[0].Expanded {
		t.Error("the call is now printed whole")
	}
	if cmd := m.clickCall(callClickMsg{msg: 0}); cmd != nil {
		t.Error("a second click prints nothing more")
	}
	if cmd := m.clickCall(callClickMsg{msg: 1}); cmd != nil {
		t.Error("a click on prose prints nothing")
	}
}
