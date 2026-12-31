package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The title is the only thing a multiplexer's tab, a dock icon and a window
// list can all read, so it carries the one fact they need: is this running?
// Both paths, because a title stuck on "running" is worse than none (the maintainer,
// 2026-09-27: "is running state for cmux terminal so that the tab show it is
// running", "test positive and negative paths").
func TestTheTitleSaysWhetherATurnIsRunning(t *testing.T) {
	// A conversation that has not been asked anything yet says "memdoor".
	idle := Model{}
	if got := idle.windowTitle(); got != "memdoor" {
		t.Errorf("a fresh window's title is memdoor, got %q", got)
	}

	// A session the first turn has named carries that name in the tab, the
	// same name the header shows (setTitle).
	named := Model{title: "fix the login bug"}
	if got := named.windowTitle(); got != "fix the login bug" {
		t.Errorf("an idle title is the session's title, got %q", got)
	}
	named.turnRunning = true
	if got := named.windowTitle(); got != "◐ fix the login bug" {
		t.Errorf("a running turn must be visible in the tab, got %q", got)
	}

	running := Model{turnRunning: true}
	if got := running.windowTitle(); got != "◐ memdoor" {
		t.Errorf("a running turn must be visible in the tab, got %q", got)
	}
	// Every way a turn is busy counts, or the tab lies during the gaps.
	for name, m := range map[string]Model{
		"thinking":  {isThinking: true},
		"tool":      {activeTools: map[string]time.Time{"bash": time.Now()}},
		"half call": {pendingCall: "apply_patch"},
	} {
		if got := m.windowTitle(); got != "◐ memdoor" {
			t.Errorf("%s must read as running, got %q", name, got)
		}
	}

	// The circle turns while the turn runs, on its own clock, and the clock
	// stops with the turn (the maintainer: "it should be a spinning circle").
	spinning := Model{turnRunning: true}
	if (&spinning).spin(nil) == nil {
		t.Fatal("a running turn must start the title's clock")
	}
	if (&spinning).spin(nil) != nil {
		t.Error("one clock at a time")
	}
	(&spinning).spin(titleSpinMsg{})
	if got := spinning.windowTitle(); got != "◓ memdoor" {
		t.Errorf("a tick must turn the circle, got %q", got)
	}
	spinning.turnRunning = false
	if (&spinning).spin(titleSpinMsg{}) != nil {
		t.Error("the clock must stop when the turn ends")
	}

	asking := Model{turnRunning: true, pendingQuestion: &pendingQuestion{}}
	if got := asking.windowTitle(); got != "? memdoor" {
		t.Errorf("a turn waiting on an answer is not the same as working, got %q", got)
	}

	// NEGATIVE: the title is written only when it changes, so a tick that
	// changes nothing does not make a terminal blink.
	m := Model{turnRunning: true}
	if cmd := (&m).titleCmd(); cmd == nil {
		t.Fatal("the first title must be set")
	}
	if cmd := (&m).titleCmd(); cmd != nil {
		t.Error("an unchanged title must not be rewritten")
	}
	m.turnRunning = false
	if cmd := (&m).titleCmd(); cmd == nil {
		t.Error("the turn ending must clear the running mark")
	}
}

// THE END OF A TURN IS A SIGNAL (the maintainer, 2026-09-27: "signal the end of a turn
// from tab"). A ✓ stays in the title until the person is back; the terminal is
// rung only when it told us the window is out of focus. Both directions, since
// a window that beeps at the person looking at it is worse than one that is
// silent.
func TestTheEndOfATurnIsSignalledUntilSeen(t *testing.T) {
	t.Setenv("CMUX_WORKSPACE_ID", "") // the plain-terminal path; cmux_test.go has the other
	dir := filepath.Join(t.TempDir(), "myapp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	page := func(blurred bool) Model {
		m := NewPage(PageConfig{GatewayAddr: "http://x", Workspace: "w", ChannelID: "c", Agent: "coder"})
		m.turnRunning, m.blurred, m.focusReported = true, blurred, true
		return m
	}
	finish := func(m Model) (Model, bool) {
		next, _ := m.Update(runCompleteMsg{model: "z-ai/glm-5.3-flash"})
		nm := next.(Model)
		return nm, nm.doneUnseen
	}

	// Looking at it: the ✓, and no ring.
	m, done := finish(page(false))
	if !done || m.windowTitle() != "✓ memdoor" {
		t.Fatalf("a finished turn must mark the tab, got %q", m.windowTitle())
	}
	if (&m).turnEnded() != nil {
		t.Error("the window in focus must not ring")
	}

	// Away from it: the ✓ AND a ring.
	away := page(true)
	if (&away).turnEnded() == nil {
		t.Error("a turn that ends while the window is out of focus must ring")
	}

	// A terminal that has never reported focus (tmux with focus-events off):
	// nothing says the person is looking, so the end rings. Its first report
	// settles it.
	unknown := page(false)
	unknown.focusReported = false
	if (&unknown).turnEnded() == nil {
		t.Error("a turn that ends with focus never reported must ring")
	}
	reported, _ := unknown.Update(tea.FocusMsg{})
	if focused := reported.(Model); (&focused).turnEnded() != nil {
		t.Error("after a focus report the window in focus must not ring")
	}

	// The ✓ clears when the person is back: a key...
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if got := next.(Model).windowTitle(); got != "memdoor" {
		t.Errorf("a key press means the person is back, title %q", got)
	}
	// ...or the window regaining focus.
	m2, _ := finish(page(true))
	next, _ = m2.Update(tea.FocusMsg{})
	if got := next.(Model).windowTitle(); got != "memdoor" {
		t.Errorf("focus coming back means the person saw it, title %q", got)
	}

	// A turn that stops to ask a question is not finished: its own "?" says so.
	asking := page(false)
	asking.pendingQuestion = &pendingQuestion{}
	next, _ = asking.Update(runCompleteMsg{})
	if next.(Model).doneUnseen {
		t.Error("a question waiting for an answer is not a finished turn")
	}

	// Idle to idle is not the end of anything.
	idle := NewPage(PageConfig{GatewayAddr: "http://x", Workspace: "w", ChannelID: "c", Agent: "coder"})
	next, _ = idle.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if next.(Model).doneUnseen {
		t.Error("nothing ran, so nothing finished")
	}
}
