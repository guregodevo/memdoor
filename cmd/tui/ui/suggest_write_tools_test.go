package ui

import (
	"strings"
	"testing"
)

// A turn that wrote a file with any of the write tools is followed by "commit
// the change": sinceLastAsk named three of them and missed the aliases the
// window itself draws as Edit/Write (viewFor's writeView).
func TestCommitHintAfterAnyWriteTool(t *testing.T) {
	for _, tool := range []string{"apply_patch", "write_file", "search_replace", "edit_file", "write", "create_file", "str_replace"} {
		text, _ := hintModel(hintAsk, Message{Role: "tool_call", ToolName: tool}, hintAnswer).hint()
		if !strings.Contains(text, "Commit the change") {
			t.Errorf("a write with %s: the hint is %q", tool, text)
		}
	}
	// A read is not a write.
	text, _ := hintModel(hintAsk, Message{Role: "tool_call", ToolName: "read_file"}, hintAnswer).hint()
	if strings.Contains(text, "Commit the change") {
		t.Errorf("a read_file: the hint is %q", text)
	}
}

// A git command whose flags take no value (--no-pager, --no-verify) still
// committed the change, so the commit hint is not offered again.
func TestNoCommitHintAfterAFlagWithoutAValue(t *testing.T) {
	for _, command := range []string{
		"git --no-pager commit -m 'fix'",
		"git --no-verify commit -a -m fix",
		"git --git-dir=.git push",
		"git -c user.email=a@b commit -m fix",
	} {
		text, _ := hintModel(hintAsk, hintPatch, ranShell(command), hintAnswer).hint()
		if strings.Contains(text, "Commit the change") {
			t.Errorf("after %q the hint is still %q", command, text)
		}
	}
	// A git command that did not commit leaves the hint.
	for _, command := range []string{"git status", "git log --oneline -5", "git add -A", "git diff --stat"} {
		text, _ := hintModel(hintAsk, hintPatch, ranShell(command), hintAnswer).hint()
		if !strings.Contains(text, "Commit the change") {
			t.Errorf("after %q the hint is %q", command, text)
		}
	}
}
