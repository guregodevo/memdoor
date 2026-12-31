package ui

import (
	"strings"
	"testing"
)

// A shell call that says what it does is drawn as that line, with the
// command under it.
func TestADescribedCommandIsItsDescriptionThenTheCommand(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{{
		Role:      "tool_call",
		ToolName:  "bash",
		ToolInput: `{"command":"go test ./...","description":"Run the unit tests (all packages)"}`,
	}}
	got := stripANSI(m.renderMessages())
	lines := strings.Split(got, "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "Run the unit tests (all packages)") || strings.Contains(lines[0], "Bash(") {
		t.Fatalf("the first line is the description:\n%s", got)
	}
	if !strings.Contains(lines[1], "⎿ $ go test ./...") {
		t.Fatalf("the command is under it:\n%s", got)
	}
}

// With no description the frame is as before.
func TestACommandWithNoDescriptionIsUnchanged(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{{Role: "tool_call", ToolName: "bash", ToolInput: `{"command":"go test ./..."}`}}
	got := stripANSI(m.renderMessages())
	if !strings.Contains(got, "Bash(go test ./...)") || strings.Contains(got, "⎿ $") {
		t.Fatalf("no description, so the call line is the command:\n%s", got)
	}
}

func TestALongCommandUnderADescriptionIsCutToOneRow(t *testing.T) {
	long := strings.Repeat("x", 400)
	collapsed := stripANSI(commandLine(`{"command":"`+long+`","description":"d"}`, 100, false, ""))
	if n := len([]rune(collapsed)); n > 100 {
		t.Fatalf("the command row is %d wide in a 100-column window", n)
	}
	expanded := stripANSI(commandLine(`{"command":"`+long+`","description":"d"}`, 100, true, ""))
	if !strings.Contains(expanded, long) {
		t.Fatal("ctrl+o shows the whole command")
	}
}

// A described command that failed still shows why.
func TestADescribedCommandThatFailedShowsItsError(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{{
		Role:      "tool_call",
		ToolName:  "bash",
		ToolInput: `{"command":"false","description":"Fail on purpose"}`,
		ToolError: "Command FAILED (exit status 1): `false`",
		ToolDone:  true,
	}}
	got := stripANSI(m.renderMessages())
	for _, want := range []string{"Fail on purpose", "⎿ $ false", "Command FAILED (exit status 1)"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing:\n%s", want, got)
		}
	}
}
