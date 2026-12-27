package llm

import "testing"

// MarkCacheBreakpoints is the one rule every provider that needs explicit
// cache breakpoints (Anthropic, OpenRouter's per-block markers, Alibaba Qwen)
// reuses: the last system block, the last tool, and the last cacheable block
// of the last message carry an ephemeral marker; nothing else does, and the
// caller's params are left as they were.
func TestMarkCacheBreakpointsMarksThreeBlocksAndCopies(t *testing.T) {
	desc := "run a command"
	toolA := ToolParam{Name: "bash", Description: &desc}
	toolB := ToolParam{Name: "read_file", Description: &desc}
	params := MessageNewParams{
		System: []TextBlockParam{{Type: "text", Text: "one"}, {Type: "text", Text: "two"}},
		Tools:  []ToolUnionParam{{OfTool: &toolA}, {OfTool: &toolB}},
		Messages: []MessageParam{
			NewUserMessage(NewTextBlock("ls")),
			{Role: MessageParamRoleAssistant, Content: []ContentBlockParamUnion{
				{OfToolUse: &ToolUseBlockParam{Type: "tool_use", ID: "tu_1", Name: "bash", Input: []byte(`{}`)}},
			}},
			{Role: MessageParamRoleUser, Content: []ContentBlockParamUnion{
				NewToolResultBlock("tu_1", "a.go", false),
				NewTextBlock("go on"),
			}},
		},
	}
	got := MarkCacheBreakpoints(params)

	if got.System[0].CacheControl != nil || got.System[1].CacheControl == nil {
		t.Fatalf("only the last system block is marked: %+v", got.System)
	}
	if got.Tools[0].OfTool.CacheControl != nil || got.Tools[1].OfTool.CacheControl == nil {
		t.Fatalf("only the last tool is marked: %+v", got.Tools)
	}
	last := got.Messages[2].Content
	if last[1].OfText.CacheControl == nil {
		t.Fatal("the last block of the last message is marked")
	}
	for _, m := range got.Messages[:2] {
		for _, b := range m.Content {
			if b.OfText != nil && b.OfText.CacheControl != nil ||
				b.OfToolUse != nil && b.OfToolUse.CacheControl != nil ||
				b.OfToolResult != nil && b.OfToolResult.CacheControl != nil {
				t.Fatalf("an earlier block is marked: %+v", b)
			}
		}
	}
	if params.System[1].CacheControl != nil || params.Tools[1].OfTool.CacheControl != nil ||
		params.Messages[2].Content[1].OfText.CacheControl != nil {
		t.Fatal("the caller's params were changed")
	}
	if got := EphemeralCacheControl(); got.Type != "ephemeral" || got.TTL != "" {
		t.Fatalf("the breakpoint is ephemeral with the default ttl: %+v", got)
	}
}

// An empty text block is dropped on the wire, so a breakpoint on it caches
// nothing: the marker goes on the block before it instead.
func TestMarkCacheBreakpointsSkipsAnEmptyTextBlock(t *testing.T) {
	params := MessageNewParams{
		Messages: []MessageParam{
			NewUserMessage(NewTextBlock("the prompt")),
			NewUserMessage(ContentBlockParamUnion{OfText: &TextBlockParam{Type: "text", Text: ""}}),
		},
	}
	got := MarkCacheBreakpoints(params)
	if got.Messages[0].Content[0].OfText.CacheControl == nil {
		t.Fatal("the last non-empty block carries the marker")
	}
	if got.Messages[1].Content[0].OfText.CacheControl != nil {
		t.Fatal("the empty block carries none")
	}
}

// A tool entry with no OfTool (a union variant this package never builds)
// must not swallow the marker: it goes on the last real tool.
func TestMarkCacheBreakpointsSkipsANilTool(t *testing.T) {
	tool := ToolParam{Name: "bash"}
	params := MessageNewParams{Tools: []ToolUnionParam{{OfTool: &tool}, {}}}
	got := MarkCacheBreakpoints(params)
	if got.Tools[0].OfTool.CacheControl == nil {
		t.Fatal("the last real tool carries the marker")
	}
}
