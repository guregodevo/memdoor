package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"memdoor/internal/testenv"
	"memdoor/pkg/llm"
)

// holdList puts a provider's model list in memory, as a pin lookup leaves it.
func holdList(t *testing.T, id string, list ...Model) {
	t.Helper()
	modelLists.mu.Lock()
	modelLists.at[id], modelLists.list[id] = time.Now(), list
	modelLists.mu.Unlock()
	t.Cleanup(func() { ForgetModels(id) })
}

func TestEveryProviderSaysHowItCaches(t *testing.T) {
	holdList(t, OpenRouterID,
		Model{ID: "anthropic/claude-haiku-5.5", InPerM: 0.1, CacheWritePerM: 0.125},
		Model{ID: "qwen/qwen3.6-plus", InPerM: 0.325, CacheWritePerM: 0.40625},
		Model{ID: "qwen/qwen3.8-27b", InPerM: 0.6},
		Model{ID: "google/gemini-3.8-flash", InPerM: 1.5, CacheWritePerM: 0.083},
		Model{ID: "nobody/knows-this-one", InPerM: 1, CacheWritePerM: 1.25})
	holdList(t, VendorEURouter, Model{ID: "claude-haiku-5-5", InPerM: 0.11, CacheWritePerM: 0.1375}, Model{ID: "mistral-large", InPerM: 2})
	holdList(t, VendorAIMLAPI, Model{ID: "anthropic/claude-haiku-5.5", InPerM: 0.1, CacheWritePerM: 0.125})
	for _, tc := range []struct {
		id, api, model string
		want           CacheMode
	}{
		{"anthropic", APIAnthropic, "claude-haiku-5-5", CacheMarked},
		{"company", APIAnthropic, "claude-haiku-5-5", CacheMarked},
		{OpenRouterID, APIOpenRouter, "anthropic/claude-haiku-5.5", CacheMarked},
		{OpenRouterID, APIOpenRouter, "qwen/qwen3.6-plus", CacheMarked},
		{OpenRouterID, APIOpenRouter, "qwen/qwen3.8-27b", CacheAutomatic},
		{OpenRouterID, APIOpenRouter, "google/gemini-3.8-flash", CacheAutomatic},
		{OpenRouterID, APIOpenRouter, "nobody/knows-this-one", CacheMarked},
		{OpenRouterID, APIOpenRouter, "not/listed", CacheAutomatic},
		{VendorEURouter, APIChat, "claude-haiku-5-5", CacheMarked},
		{VendorEURouter, APIChat, "mistral-large", CacheUnknown},
		{VendorAIMLAPI, APIChat, "anthropic/claude-haiku-5.5", CacheMarked},
		{VendorLLMGateway, APIChat, "claude-haiku-5-5", CacheAutomatic},
		{VendorPacket, APIChat, "deepseek", CacheAutomatic},
		{VendorVercel, APIChat, "anthropic/claude-haiku-5.5", CacheUnknown},
		{"openai", APIResponses, "gpt-6-sol", CacheAutomatic},
		{"custom", APIChat, "claude-haiku-5-5", CacheUnknown},
	} {
		p := Provider{ID: tc.id, API: tc.api, Key: "k"}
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
	holdList(t, VendorEURouter, Model{ID: "claude-haiku-5-5", InPerM: 0.11, CacheWritePerM: 0.1375})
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

// A request with no system prompt still gets its breakpoint: the last message
// with text, index 0 included.
func TestAMessageWithoutASystemPromptIsStillMarked(t *testing.T) {
	m := []chatMessage{{Role: "user", Content: "hello"}}
	markChatCache(m)
	if m[0].Cache == nil {
		t.Fatal("the only message carries the breakpoint")
	}
}

// The mode is read from the list the pin was found in: a second read of the
// catalogue, which ages on its own clock, would block the turn's start.
func TestTheCacheModeOfAPinReadsTheListItWasFoundIn(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "k")
	reads := 0
	old := OpenRouterModels
	OpenRouterModels = func(string) ([]Model, error) {
		reads++
		return []Model{{ID: "qwen/qwen3.6-plus", Context: 1000, InPerM: 0.325, OutPerM: 1.95, MaxOutput: 10, CacheWritePerM: 0.40625}}, nil
	}
	defer func() { OpenRouterModels = old }()
	for turn := 1; turn <= 2; turn++ {
		p, m, ok := FindModel(context.Background(), "qwen/qwen3.6-plus")
		if !ok {
			t.Fatal("the pin is listed")
		}
		if got := readerFor(p).PromptCache(context.Background(), p, m.ID); got != CacheMarked {
			t.Errorf("turn %d: %s, want marked", turn, got)
		}
	}
	if reads != 1 {
		t.Errorf("the catalogue was read %d times, want once", reads)
	}
}

// A model declared by hand takes the prices its provider lists, the cache
// write's among them.
func TestADeclaredModelTakesTheCacheWritePrice(t *testing.T) {
	old := OpenRouterModels
	OpenRouterModels = func(string) ([]Model, error) {
		return []Model{{ID: "qwen/qwen3.6-plus", Context: 1000, InPerM: 0.325, OutPerM: 1.95, MaxOutput: 10, CacheWritePerM: 0.40625}}, nil
	}
	defer func() { OpenRouterModels = old }()
	ForgetModels(OpenRouterID)
	t.Cleanup(func() { ForgetModels(OpenRouterID) })
	p := Provider{ID: OpenRouterID, API: APIOpenRouter, Key: "k", Models: []Model{{ID: "qwen/qwen3.6-plus"}}}
	if got := readerFor(p).PromptCache(context.Background(), p, "qwen/qwen3.6-plus"); got != CacheMarked {
		t.Fatalf("got %s, want marked", got)
	}
}
