package llm

// Prompt caching on the Anthropic wire — and on OpenRouter's per-block
// breakpoints, and Alibaba Qwen's explicit caching — is explicit: the API
// caches nothing unless a block carries a cache_control breakpoint (the
// OpenAI-shaped hosts cache the prefix on their own). MarkCacheBreakpoints
// puts the three breakpoints a conversation needs — the system prompt, the
// tool schemas, and the last cacheable block of the last message — so each
// tool round pays full price only for what it added (the shape pi and
// OpenClaw send; Anthropic allows four).

// EphemeralCacheControl is the 5-minute cache breakpoint: the default
// lifetime, refreshed on every hit.
func EphemeralCacheControl() *CacheControl { return &CacheControl{Type: "ephemeral"} }

// MarkCacheBreakpoints returns params with the three breakpoints set. The
// caller's params are copied, never changed, so the other wire shapes see
// no marker.
func MarkCacheBreakpoints(params MessageNewParams) MessageNewParams {
	params.System = markLastSystem(params.System)
	params.Tools = markLastTool(params.Tools)
	params.Messages = markLastMessage(params.Messages)
	return params
}

// markLast returns a copy of in with set applied to the last element that
// passes can, and whether it found one. The caller's slice is never changed.
func markLast[T any](in []T, can func(T) bool, set func(*T)) ([]T, bool) {
	for i := len(in) - 1; i >= 0; i-- {
		if !can(in[i]) {
			continue
		}
		out := append([]T(nil), in...)
		set(&out[i])
		return out, true
	}
	return in, false
}

// markLastSystem marks the last system block so the system prompt is cached.
func markLastSystem(in []TextBlockParam) []TextBlockParam {
	out, _ := markLast(in, func(TextBlockParam) bool { return true }, func(b *TextBlockParam) {
		b.CacheControl = EphemeralCacheControl()
	})
	return out
}

// markLastTool marks the last tool so the schemas are cached apart from the
// conversation.
func markLastTool(in []ToolUnionParam) []ToolUnionParam {
	out, _ := markLast(in, func(t ToolUnionParam) bool { return t.OfTool != nil }, func(t *ToolUnionParam) {
		tool := *t.OfTool
		tool.CacheControl = EphemeralCacheControl()
		t.OfTool = &tool
	})
	return out
}

// markLastMessage marks the last block of the last message that can carry
// the breakpoint.
func markLastMessage(in []MessageParam) []MessageParam {
	for i := len(in) - 1; i >= 0; i-- {
		if blocks, ok := markLast(in[i].Content, ContentBlockParamUnion.canCache, func(b *ContentBlockParamUnion) {
			*b = b.withCache(EphemeralCacheControl())
		}); ok {
			out := append([]MessageParam(nil), in...)
			out[i].Content = blocks
			return out
		}
	}
	return in
}

// canCache says b can carry a breakpoint: an empty text block is dropped on
// the wire, so a marker on it would cache nothing.
func (b ContentBlockParamUnion) canCache() bool {
	switch {
	case b.OfText != nil:
		return b.OfText.Text != ""
	case b.OfToolUse != nil, b.OfToolResult != nil, b.OfImage != nil:
		return true
	}
	return false
}

// withCache is b with the breakpoint on a copy of its block.
func (b ContentBlockParamUnion) withCache(c *CacheControl) ContentBlockParamUnion {
	switch {
	case b.OfText != nil:
		t := *b.OfText
		t.CacheControl = c
		return ContentBlockParamUnion{OfText: &t}
	case b.OfToolUse != nil:
		t := *b.OfToolUse
		t.CacheControl = c
		return ContentBlockParamUnion{OfToolUse: &t}
	case b.OfToolResult != nil:
		t := *b.OfToolResult
		t.CacheControl = c
		return ContentBlockParamUnion{OfToolResult: &t}
	case b.OfImage != nil:
		t := *b.OfImage
		t.CacheControl = c
		return ContentBlockParamUnion{OfImage: &t}
	}
	return b
}
