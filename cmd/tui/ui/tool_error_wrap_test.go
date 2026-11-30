package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A tool's error stays inside the window. apply_patch refuses on several
// lines and the last is past 300 columns: written as it came, the terminal
// wrapped it and the next frame was drawn over the text (2026-11-30).
func TestAToolErrorIsWrappedToTheWindow(t *testing.T) {
	refusal := "apply_patch add tetris.go: patch would BREAK tetris.go — the result is no longer valid Go:\n" +
		"  line 26: missing ',' in composite literal — line reads: \"{[2]int{0,  to be continued...\"\n" +
		"The file was NOT modified. Fix the patch, or REWRITE the whole file with *** Add File: tetris.go and the full corrected content — that is the reliable way to delete code or repair structure"
	input := `{"input":"*** Add File: tetris.go\n+package main\n+\n+import (\n+    \"fmt\"\n+    \"math/rand\"\n+    \"time\"\n+)\n+\n+const (\n+    Width = 10\n+    Height = 20\n+)\n+\n+type Point struct {"}`
	for _, width := range []int{60, 100, 149} {
		m := Model{width: width, messages: []Message{{
			Role: "tool_call", ToolName: "apply_patch", ToolInput: input, ToolError: refusal,
		}}}
		screen := ansi.Strip(m.renderMessages())
		for _, line := range strings.Split(screen, "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Errorf("width %d: a line is %d columns: %q", width, w, line)
			}
		}
		flat := strings.Join(strings.Fields(screen), " ")
		for _, want := range []string{"Error: apply_patch add tetris.go", "*** Add File: tetris.go and the full corrected content", "repair structure", "Input: {"} {
			if !strings.Contains(flat, want) {
				t.Errorf("width %d: %q is missing:\n%s", width, want, screen)
			}
		}
	}
}
