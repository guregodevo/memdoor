package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A running tool is named by what it does and to what.
func TestToolActivity(t *testing.T) {
	dir := SessionDir()
	for _, c := range []struct{ tool, input, want string }{
		{"read_file", `{"path":"` + filepath.ToSlash(filepath.Join(dir, "cmd", "model.go")) + `"}`, "Reading cmd/model.go"},
		{"read_file", `{"path":"/etc/hosts"}`, "Reading /etc/hosts"},
		{"read_file", `{}`, "Reading a file"},
		{"write_file", `{"path":"notes.txt","content":"x"}`, "Writing notes.txt"},
		{"edit_file", `{"file_path":"a.go","old_string":"x","new_string":"y"}`, "Editing a.go"},
		{"apply_patch", `{"patch":"*** Begin Patch\n*** Update File: a.go\n@@\n-x\n+y\n*** Update File: b.go\n@@\n-x\n+y\n*** Add File: c.go\n+z\n*** End Patch"}`, "Editing a.go, b.go and 1 more"},
		{"bash", `{"command":"go test ./...\necho done"}`, "Running go test ./... echo done"},
		{"bash", `{"command":"go test ./...","description":"Run the tests"}`, "Run the tests"},
		{"grep", `{"pattern":"turnStarts"}`, "Searching for turnStarts"},
		{"glob", `{"pattern":"**/*.go"}`, "Finding files **/*.go"},
		{"web_search", `{"query":"bubbletea focus"}`, "Searching the web for bubbletea focus"},
		{"web_fetch", `{"url":"https://pkg.go.dev/os/exec#Cmd"}`, "Fetching pkg.go.dev"},
		{"todo_write", `{"todos":[]}`, "Updating the plan"},
		{"github:list_issues", `{}`, "Running github:list_issues"},
	} {
		if got := toolActivity(c.tool, c.input); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.tool, c.input, got, c.want)
		}
	}
	long := toolActivity("bash", `{"command":"`+strings.Repeat("x", 300)+`"}`)
	if n := len([]rune(long)); n > len("Running ")+activityRoom {
		t.Errorf("a long command is not cut: %d characters", n)
	}
}

// The spinner and the tab say the same line; the model thinking is one word.
func TestTheSpinnerSaysWhatRuns(t *testing.T) {
	m := historyModel(t)
	nm, _ := m.Update(toolCallStartMsg{toolID: "1", toolName: "read_file", toolInput: `{"path":"go.mod"}`})
	*m = nm.(Model)
	if bar := m.renderThinkingBar(); !strings.Contains(bar, "Reading go.mod…") {
		t.Fatalf("the spinner: %q", bar)
	}
	if got := m.activityLabel(); got != "Reading go.mod" {
		t.Fatalf("the tab: %q", got)
	}
	nm, _ = m.Update(toolCallStartMsg{toolID: "2", toolName: "bash", toolInput: `{"command":"ls"}`})
	*m = nm.(Model)
	if bar := m.renderThinkingBar(); !strings.Contains(bar, "Running 2 tools…") {
		t.Fatalf("two tools: %q", bar)
	}

	m.activeTools, m.isThinking, m.thinkingStartTime = nil, true, time.Now().Add(-10*time.Second)
	if bar := m.renderThinkingBar(); !strings.Contains(bar, "Thinking…") {
		t.Fatalf("thinking: %q", bar)
	}
}

// The spinner adds up what the turn's model calls wrote, beside the size of
// the context, and starts again from zero on the next turn.
func TestTheSpinnerCountsTheTurnsOutputTokens(t *testing.T) {
	m := historyModel(t)
	turn(t, m, "first")
	m.isThinking, m.thinkingStartTime, m.contextTokens = true, time.Now(), 8900
	if bar := m.renderThinkingBar(); strings.Contains(bar, "↓") || !strings.Contains(bar, "8.9k context") {
		t.Fatalf("before any call ended: %q", bar)
	}
	for _, n := range []int{320, 900} {
		nm, _ := m.Update(outputTokensMsg{tokens: n})
		*m = nm.(Model)
	}
	if bar := m.renderThinkingBar(); !strings.Contains(bar, "↓ 1.2k tokens · 8.9k context") {
		t.Fatalf("after two calls: %q", bar)
	}

	nm, _ := m.Update(runCompleteMsg{})
	*m = nm.(Model)
	turn(t, m, "second")
	if m.turnOutputTokens != 0 {
		t.Fatalf("the next turn starts at %d", m.turnOutputTokens)
	}
}
