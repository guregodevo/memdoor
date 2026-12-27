package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"memdoor/internal/testenv"
	"memdoor/pkg/llm"
	sharedctx "memdoor/pkg/shared/context"
)

func qwenCatalogue(t *testing.T) {
	t.Helper()
	old := OpenRouterModels
	OpenRouterModels = func(string) ([]Model, error) {
		return []Model{{ID: "qwen/qwen3.6-plus", CacheWritePerM: 0.40625}, {ID: "qwen/qwen3.8-27b"}, {ID: "openai/gpt-6.2-sol", CacheWritePerM: 2.5}}, nil
	}
	t.Cleanup(func() { OpenRouterModels = old })
}

func TestEveryProviderSaysHowItCaches(t *testing.T) {
	qwenCatalogue(t)
	for _, tc := range []struct {
		id, api, model string
		want           CacheMode
	}{
		{"anthropic", APIAnthropic, "claude-haiku-5-5", CacheMarked},
		{"company", APIAnthropic, "claude-haiku-5-5", CacheMarked},
		{OpenRouterID, APIOpenRouter, "anthropic/claude-haiku-5.5", CacheMarked},
		{OpenRouterID, APIOpenRouter, "qwen/qwen3.6-plus", CacheMarked},
		{OpenRouterID, APIOpenRouter, "qwen/qwen3.8-27b", CacheAutomatic},
		{OpenRouterID, APIOpenRouter, "openai/gpt-6.2-sol", CacheAutomatic},
		{VendorEURouter, APIChat, "claude-haiku-5-5", CacheMarked},
		{VendorEURouter, APIChat, "mistral-large", CacheUnknown},
		{VendorAIMLAPI, APIChat, "anthropic/claude-haiku-5.5", CacheMarked},
		{VendorLLMGateway, APIChat, "claude-haiku-5-5", CacheAutomatic},
		{VendorPacket, APIChat, "deepseek", CacheAutomatic},
		{VendorVercel, APIChat, "anthropic/claude-haiku-5.5", CacheUnknown},
		{"openai", APIResponses, "gpt-6-sol", CacheAutomatic},
		{"custom", APIChat, "claude-haiku-5-5", CacheUnknown},
	} {
		p := Provider{ID: tc.id, API: tc.api}
		if got := readerFor(p).PromptCache(context.Background(), p, tc.model); got != tc.want {
			t.Errorf("%s %s = %s, want %s", tc.id, tc.model, got, tc.want)
		}
	}
}

// askAs sends a tool round through a provider's own client and returns the
// body that went out.
func askAs(t *testing.T, p Provider, model string) string {
	t.Helper()
	testenv.Logger(t)
	testenv.SetHome(t, t.TempDir())
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
		}
		sse(w, chatOK...)
	}))
	defer srv.Close()
	p.Base, p.Key = srv.URL, "k"
	if _, err := p.Client(context.Background(), model).Messages().New(context.Background(), llm.MessageNewParams{
		System: []llm.TextBlockParam{{Text: "rules"}},
		Messages: []llm.MessageParam{
			llm.NewUserMessage(llm.NewTextBlock("read it")),
			llm.NewAssistantMessage(llm.NewToolUseBlock("t1", "{}", "read")),
			llm.NewUserMessage(llm.NewToolResultBlock("t1", "contents", false)),
		},
	}); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestTheChatShapeMarksTheSystemPromptAndTheLastMessage(t *testing.T) {
	body := askAs(t, Provider{ID: VendorEURouter, API: APIChat}, "claude-haiku-5-5")
	var sent struct {
		Messages []struct {
			Role       string          `json:"role"`
			ToolCallID string          `json:"tool_call_id"`
			Content    json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Messages) != 4 || strings.Count(body, "cache_control") != 2 {
		t.Fatalf("two breakpoints on four messages: %s", body)
	}
	for i, want := range map[int]string{
		0: `[{"cache_control":{"type":"ephemeral"},"text":"rules","type":"text"}]`,
		1: `"read it"`,
		3: `[{"cache_control":{"type":"ephemeral"},"text":"contents","type":"text"}]`,
	} {
		if got := string(sent.Messages[i].Content); got != want {
			t.Errorf("message %d content = %s, want %s", i, got, want)
		}
	}
	if last := sent.Messages[3]; last.Role != "tool" || last.ToolCallID != "t1" {
		t.Errorf("the marked tool result keeps its role and call id: %+v", last)
	}
}

func TestAProviderThatNeedsNoBreakpointIsSentNone(t *testing.T) {
	for _, id := range []string{VendorLLMGateway, VendorVercel, "custom"} {
		if body := askAs(t, Provider{ID: id, API: APIChat}, "claude-haiku-5-5"); body == "" || strings.Contains(body, "cache_control") {
			t.Errorf("%s: %s", id, body)
		}
	}
}

func TestABreakpointSitsOnTheTextOfAMessageWithAPicture(t *testing.T) {
	m := []chatMessage{{Role: "system", Content: "rules"}, {Role: "user", Content: "look", Images: []chatImage{{"image/png", "AA"}}}}
	markChatCache(m)
	b, err := json.Marshal(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Count(s, "cache_control") != 1 || !strings.Contains(s, `{"cache_control":{"type":"ephemeral"},"text":"look","type":"text"}`) || !strings.Contains(s, "image_url") {
		t.Fatalf("%s", s)
	}
}

// The question is about the model that answers the turn: a pin changes it.
func TestPromptCacheForFollowsThePin(t *testing.T) {
	clearProviderEnv(t)
	if got := PromptCacheFor(context.Background(), "coder"); got != CacheUnknown {
		t.Fatalf("no provider: %s", got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-x"},{"id":"other"}]}`)
	}))
	defer srv.Close()
	if err := SaveProvider(ProviderSpec{ID: "corp", API: APIAnthropic, Base: srv.URL, Key: "k", Models: []Model{{ID: "claude-x"}}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProvider(ProviderSpec{ID: "house", API: APIChat, Base: srv.URL, Key: "k", Models: []Model{{ID: "other"}}}); err != nil {
		t.Fatal(err)
	}
	if got := PromptCacheFor(context.Background(), "coder"); got != CacheMarked {
		t.Errorf("the first connected provider answers: %s", got)
	}
	pinned := context.WithValue(context.Background(), sharedctx.ModelKey, "house:other")
	if got := PromptCacheFor(pinned, "coder"); got != CacheUnknown {
		t.Errorf("the pin answers: %s", got)
	}
}
