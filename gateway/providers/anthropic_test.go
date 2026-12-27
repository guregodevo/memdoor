package providers

import (
	"context"
	"encoding/json"
	"io"
	"memdoor/internal/testenv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"memdoor/pkg/llm"
)

// anthropicSSE writes the Messages API's event stream for one reply.
func anthropicSSE(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range events {
		var probe struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(ev), &probe)
		_, _ = io.WriteString(w, "event: "+probe.Type+"\ndata: "+ev+"\n\n")
	}
}

func anthropicTestClient(t *testing.T, handler http.HandlerFunc) (LLMClient, func()) {
	t.Helper()
	testenv.Logger(t)
	testenv.SetHome(t, t.TempDir()) // every answered call writes the meter ledger under $HOME
	old := oaiRetryAfter
	oaiRetryAfter = []time.Duration{0, 0}
	srv := httptest.NewServer(handler)
	return newAnthropicClient("sk-ant-company", srv.URL, "claude-sonnet-5"), func() { srv.Close(); oaiRetryAfter = old }
}

// The request is Anthropic's Messages API as pkg/llm already shapes it: the
// key and version headers, the system blocks, the tools, a tool_result turn,
// a picture under "source", the company's attribution headers — and the
// client's model over the caller's.
func TestAnthropicRequestIsTheMessagesAPI(t *testing.T) {
	t.Setenv("MEMDOOR_VENDOR_HEADERS", "X-Team: data-eng; X-Email: me@corp.example")
	var got map[string]any
	var hdr http.Header
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"msg_1","model":"claude-sonnet-5","usage":{"input_tokens":12}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"do"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ne"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
			`{"type":"message_stop"}`)
	})
	defer done()
	desc := "Run a command"
	tool := llm.ToolParam{Name: "bash", Description: &desc, InputSchema: llm.ToolInputSchemaParam{Properties: map[string]any{"command": map[string]any{"type": "string"}}}}
	params := llm.MessageNewParams{
		Model: "ignored-by-the-client", MaxTokens: 256, Temperature: 0.2, Agent: "coder",
		System: []llm.TextBlockParam{{Type: "text", Text: "You are the coder."}},
		Tools:  []llm.ToolUnionParam{{OfTool: &tool}},
		Messages: []llm.MessageParam{
			llm.NewUserMessage(llm.NewTextBlock("ls"), llm.ContentBlockParamUnion{OfImage: &llm.ImageBlockParam{Type: "image", MediaType: "image/png", Data: "AAAA"}}),
			{Role: llm.MessageParamRoleAssistant, Content: []llm.ContentBlockParamUnion{{OfToolUse: &llm.ToolUseBlockParam{Type: "tool_use", ID: "tu_1", Name: "bash", Input: json.RawMessage(`{"command":"ls"}`)}}}},
			{Role: llm.MessageParamRoleUser, Content: []llm.ContentBlockParamUnion{{OfToolResult: &llm.ToolResultBlockParam{Type: "tool_result", ToolUseID: "tu_1", Content: []llm.ToolResultBlockParamContentUnion{{OfText: &llm.TextBlockParam{Type: "text", Text: "a.go"}}}}}}},
		},
	}
	var deltas []string
	ctx := llm.WithStreamCallback(context.Background(), func(d string) { deltas = append(deltas, d) })
	msg, err := c.Messages().New(ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(deltas, "|") != "do|ne" {
		t.Fatalf("text deltas reach the window as written: %v", deltas)
	}
	if got["stream"] != true {
		t.Fatal("the request asks for a stream")
	}
	if hdr.Get("x-api-key") != "sk-ant-company" || hdr.Get("anthropic-version") != anthropicVersion || hdr.Get("X-Team") != "data-eng" || hdr.Get("X-Email") != "me@corp.example" {
		t.Fatalf("headers: %v", hdr)
	}
	if hdr.Get("Authorization") != "" || hdr.Get("HTTP-Referer") != "" {
		t.Fatalf("nothing of OpenRouter's travels to a vendor: %v", hdr)
	}
	if got["model"] != "claude-sonnet-5" || got["max_tokens"] != float64(256) || got["temperature"] != 0.2 {
		t.Fatalf("model/max_tokens/temperature: %v %v %v", got["model"], got["max_tokens"], got["temperature"])
	}
	if sys := got["system"].([]any); len(sys) != 1 || sys[0].(map[string]any)["text"] != "You are the coder." {
		t.Fatalf("system: %v", got["system"])
	}
	if tools := got["tools"].([]any); len(tools) != 1 || tools[0].(map[string]any)["name"] != "bash" || tools[0].(map[string]any)["input_schema"].(map[string]any)["type"] != "object" {
		t.Fatalf("tools, every input_schema typed object: %v", got["tools"])
	}
	msgs := got["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages: %d", len(msgs))
	}
	first := msgs[0].(map[string]any)["content"].([]any)
	if pic := first[1].(map[string]any); pic["type"] != "image" || pic["source"].(map[string]any)["media_type"] != "image/png" || pic["source"].(map[string]any)["data"] != "AAAA" {
		t.Fatalf("a picture takes the source form: %v", pic)
	}
	if use := msgs[1].(map[string]any)["content"].([]any)[0].(map[string]any); use["type"] != "tool_use" || use["id"] != "tu_1" {
		t.Fatalf("tool_use: %v", use)
	}
	if res := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any); res["type"] != "tool_result" || res["tool_use_id"] != "tu_1" {
		t.Fatalf("tool_result: %v", res)
	}
	if len(msg.Content) != 1 || msg.Content[0].Text != "done" || msg.StopReason != llm.StopReasonEndTurn || msg.Usage.InputTokens != 12 || msg.Usage.OutputTokens != 3 {
		t.Fatalf("reply: %+v", msg)
	}
}

// A tool call comes back as tool_use with its input intact; a thinking block
// is kept for display and not as content; stop_reason is the API's own word.
func TestAnthropicReplyWithAToolCallAndThinking(t *testing.T) {
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"msg_2","model":"claude-sonnet-5","usage":{"input_tokens":40}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"I should list the files."}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Listing."}}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_9","name":"bash","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"ls -la\"}"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
			`{"type":"message_stop"}`)
	})
	defer done()
	msg, err := ask(c)
	if err != nil {
		t.Fatal(err)
	}
	if msg.StopReason != llm.StopReasonToolUse || len(msg.Content) != 2 {
		t.Fatalf("reply: %+v", msg)
	}
	if use := msg.Content[1]; use.Type != "tool_use" || use.ID != "toolu_9" || use.Name != "bash" || string(use.Input) != `{"command":"ls -la"}` {
		t.Fatalf("tool_use: %+v", use)
	}
	if msg.Thinking != "I should list the files." {
		t.Fatalf("thinking kept for display: %q", msg.Thinking)
	}
}

// 529 (overloaded) and 429 are asked again; a 401 is the vendor's answer, in
// its own words, at once.
func TestAnthropicRetriesOverloadAndSurfacesAuthErrors(t *testing.T) {
	calls := 0
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(529)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
			return
		}
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`)
	})
	if msg, err := ask(c); err != nil || msg.Content[0].Text != "ok" || calls != 2 {
		t.Fatalf("overloaded then ok: err=%v calls=%d", err, calls)
	}
	done()

	c, done = anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	})
	defer done()
	_, err := ask(c)
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Fatalf("auth error in the vendor's words: %v", err)
	}
}

// A stream that fails mid-way says so in the vendor's words; the prose
// breaker stops a reply that runs on with no tool call.
func TestAnthropicStreamErrorsAndGuard(t *testing.T) {
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}`,
			`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	})
	if _, err := ask(c); err == nil || !strings.Contains(err.Error(), "overloaded_error") {
		t.Fatalf("a stream error in words: %v", err)
	}
	done()
	c, done = anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"a long reply that keeps going"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" and going"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}`)
	})
	defer done()
	ctx := llm.WithStreamGuard(context.Background(), func(n int, tool bool) bool { return n > 10 && !tool })
	msg, err := c.Messages().New(ctx, llm.MessageNewParams{MaxTokens: 64, Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}})
	if err != nil || msg.StopReason != llm.StopReasonStreamGuard {
		t.Fatalf("the guard stops the read and marks it: %+v %v", msg, err)
	}
}

// The Anthropic wire asks for the prompt cache explicitly: without a
// cache_control breakpoint the API caches nothing, and the whole prefix
// (system prompt, tool schemas, conversation) is read at full price on every
// tool round. The breakpoints go on the last system block, the last tool,
// and the last block of the last message — and the caller's params are not
// changed, so the other wire shapes see none.
func TestAnthropicAsksThePromptCacheWithBreakpoints(t *testing.T) {
	var got map[string]any
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		anthropicSSE(w, anthropicOK...)
	})
	defer done()
	desc := "Run a command"
	toolA := llm.ToolParam{Name: "bash", Description: &desc, InputSchema: llm.ToolInputSchemaParam{Properties: map[string]any{"command": map[string]any{"type": "string"}}}}
	toolB := llm.ToolParam{Name: "read_file", Description: &desc, InputSchema: llm.ToolInputSchemaParam{Properties: map[string]any{"path": map[string]any{"type": "string"}}}}
	params := llm.MessageNewParams{
		Model: "claude-sonnet-5", MaxTokens: 64,
		System: []llm.TextBlockParam{{Type: "text", Text: "You are the coder."}},
		Tools:  []llm.ToolUnionParam{{OfTool: &toolA}, {OfTool: &toolB}},
		Messages: []llm.MessageParam{
			llm.NewUserMessage(llm.NewTextBlock("ls")),
			{Role: llm.MessageParamRoleAssistant, Content: []llm.ContentBlockParamUnion{{OfToolUse: &llm.ToolUseBlockParam{Type: "tool_use", ID: "tu_1", Name: "bash", Input: json.RawMessage(`{"command":"ls"}`)}}}},
			{Role: llm.MessageParamRoleUser, Content: []llm.ContentBlockParamUnion{
				{OfToolResult: &llm.ToolResultBlockParam{Type: "tool_result", ToolUseID: "tu_1", Content: []llm.ToolResultBlockParamContentUnion{{OfText: &llm.TextBlockParam{Type: "text", Text: "a.go"}}}}},
				llm.NewTextBlock("go on"),
			}},
		},
	}
	if _, err := c.Messages().New(context.Background(), params); err != nil {
		t.Fatal(err)
	}
	ephemeral := func(v any) bool {
		m, ok := v.(map[string]any)
		return ok && m["type"] == "ephemeral"
	}
	if sys := got["system"].([]any); len(sys) != 1 || !ephemeral(sys[0].(map[string]any)["cache_control"]) {
		t.Fatalf("the system prompt carries the breakpoint: %v", got["system"])
	}
	tools := got["tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["cache_control"] != nil || !ephemeral(tools[1].(map[string]any)["cache_control"]) {
		t.Fatalf("the last tool carries the breakpoint, not the first: %v", tools)
	}
	msgs := got["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)["content"].([]any)
	if !ephemeral(last[len(last)-1].(map[string]any)["cache_control"]) {
		t.Fatalf("the last block of the last message carries the breakpoint: %v", last)
	}
	for _, m := range msgs[:len(msgs)-1] {
		for _, b := range m.(map[string]any)["content"].([]any) {
			if b.(map[string]any)["cache_control"] != nil {
				t.Fatalf("only the last block is marked: %v", b)
			}
		}
	}
	if params.System[0].CacheControl != nil || params.Tools[1].OfTool.CacheControl != nil ||
		params.Messages[2].Content[1].OfText.CacheControl != nil {
		t.Fatal("the caller's params were changed")
	}
}

// Anthropic's input_tokens leaves out the cached part of the prompt. The
// runtime sizes the context and spends the turn budget from this figure, so
// it must be the whole prompt, streamed or not (live 2026-12-27: an 11,839
// token prompt came back as 2).
func TestAnthropicCountsTheCachedPromptAsInput(t *testing.T) {
	const usage = `"usage":{"input_tokens":2,"cache_creation_input_tokens":452,"cache_read_input_tokens":11385,"output_tokens":7}`
	for name, reply := range map[string]http.HandlerFunc{
		"stream": func(w http.ResponseWriter, _ *http.Request) {
			anthropicSSE(w,
				`{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5",`+usage+`}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
				`{"type":"message_stop"}`)
		},
		"one object": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-5","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],`+usage+`}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, done := anthropicTestClient(t, reply)
			defer done()
			msg, err := c.Messages().New(context.Background(), llm.MessageNewParams{MaxTokens: 64, Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}})
			if err != nil {
				t.Fatal(err)
			}
			if msg.Usage.InputTokens != 11839 || msg.Usage.OutputTokens != 7 {
				t.Fatalf("usage = %+v, want the whole prompt (11839) in and 7 out", msg.Usage)
			}
		})
	}
}

// Anthropic's input_tokens is only what came after the last cache breakpoint:
// the prompt's real size is input + cache read + cache write, so the fit
// ladder and the token calibration must see the sum — and the same call writes
// the meter ledger row, so `memdoor meter` shows Anthropic's cache hit rate.
func TestAnthropicCountsTheWholePromptAndWritesTheMeter(t *testing.T) {
	c, done := anthropicTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		anthropicSSE(w,
			`{"type":"message_start","message":{"id":"msg_c","model":"claude-sonnet-5","usage":{"input_tokens":50,"cache_read_input_tokens":4000,"cache_creation_input_tokens":950}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`)
	})
	defer done()
	msg, err := ask(c)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Usage.InputTokens != 5000 || msg.Usage.OutputTokens != 7 {
		t.Fatalf("prompt size is input+cache read+cache write: %+v", msg.Usage)
	}
	entries, err := ReadMeter()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the call is in the meter: %d rows", len(entries))
	}
	e := entries[0]
	if e.InputTokens != 5000 || e.CachedTokens != 4000 || e.OutputTokens != 7 || e.Model != "claude-sonnet-5" {
		t.Fatalf("meter row: %+v", e)
	}
}
