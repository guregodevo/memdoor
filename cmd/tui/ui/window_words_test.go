package ui

import (
	"strings"
	"testing"

	"memdoor/tools"
)

// A failed command's frame says what failed, not what the model should do.
func TestAFailedCommandDoesNotShowTheAdviceToTheModel(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{{
		Role: "tool_call", ToolName: "bash", ToolDone: true,
		ToolInput: `{"command":"false"}`,
		ToolOutput: tools.CommandFailedPrefix + "exit status 1): `false`\nOutput: boom\n" +
			"The command line above is exactly what ran — fix IT (wrong subcommand, missing flag, wrong path) and retry; do not repeat it unchanged.",
	}}
	got := stripANSI(m.renderMessages())
	if !strings.Contains(got, "Command FAILED (exit status 1)") || !strings.Contains(got, "boom") {
		t.Fatalf("the failure and its output are drawn:\n%s", got)
	}
	if strings.Contains(got, "fix IT") {
		t.Fatalf("the advice to the model is drawn:\n%s", got)
	}
}

// A refused patch shows the error and its diff, not the call's raw JSON.
func TestARefusedPatchDoesNotShowItsRawInput(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{{
		Role: "tool_call", ToolName: "apply_patch", ToolDone: true,
		ToolInput: `{"input":"*** Begin Patch\n*** Add File: a.go\n+package a\n*** End Patch"}`,
		ToolError: "apply_patch add a.go: content is not valid Go",
	}}
	got := stripANSI(m.renderMessages())
	if !strings.Contains(got, "content is not valid Go") {
		t.Fatalf("the error is drawn:\n%s", got)
	}
	if strings.Contains(got, "Input:") {
		t.Fatalf("the raw input is drawn under a frame that shows the patch:\n%s", got)
	}

	// A tool whose frame shows nothing of its input keeps the line.
	m.messages = []Message{{
		Role: "tool_call", ToolName: "some_tool", ToolDone: true,
		ToolInput: `{"x":"y"}`, ToolError: "refused",
	}}
	if got := stripANSI(m.renderMessages()); !strings.Contains(got, "Input:") {
		t.Fatalf("a frame with no body keeps the input line:\n%s", got)
	}
}
