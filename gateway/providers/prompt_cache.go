package providers

import (
	"context"
	"strings"

	"memdoor/pkg/llm"
)

// CacheMode is how a provider caches the prompt a conversation resends on
// every call.
type CacheMode string

const (
	// CacheUnknown: the provider's docs and a live call have not settled it.
	// Nothing is sent.
	CacheUnknown CacheMode = "unknown"
	// CacheAutomatic: the host caches a repeated prefix by itself. Nothing is
	// sent.
	CacheAutomatic CacheMode = "automatic"
	// CacheMarked: only a prefix that ends at a cache_control breakpoint is
	// cached, or is cached at the full discount.
	CacheMarked CacheMode = "marked"
)

// PromptCacher is the cache section of a provider. ModelReader embeds it, so
// a provider does not compile until it says how it caches.
type PromptCacher interface {
	// PromptCache is how p caches the prompt of one of its models.
	PromptCache(ctx context.Context, p Provider, model string) CacheMode
}

func (anthropicReader) PromptCache(context.Context, Provider, string) CacheMode { return CacheMarked }

// Automatic by the docs, not tried live; Gemini and Groq on some models only.
func (chatgptReader) PromptCache(context.Context, Provider, string) CacheMode  { return CacheAutomatic }
func (deepseekReader) PromptCache(context.Context, Provider, string) CacheMode { return CacheAutomatic }
func (geminiReader) PromptCache(context.Context, Provider, string) CacheMode   { return CacheAutomatic }
func (groqReader) PromptCache(context.Context, Provider, string) CacheMode     { return CacheAutomatic }
func (xaiReader) PromptCache(context.Context, Provider, string) CacheMode      { return CacheAutomatic }

// Automatic, seen live 2026-12-27: packet.ai on DeepSeek; LLM Gateway on
// Claude, which it marks itself.
func (packetReader) PromptCache(context.Context, Provider, string) CacheMode { return CacheAutomatic }
func (llmGatewayReader) PromptCache(context.Context, Provider, string) CacheMode {
	return CacheAutomatic
}

// Not settled: no live call was made to Baseten, and Vercel's free tier
// refuses Claude.
func (basetenReader) PromptCache(context.Context, Provider, string) CacheMode { return CacheUnknown }
func (vercelReader) PromptCache(context.Context, Provider, string) CacheMode  { return CacheUnknown }

// openAIShapeReader is OpenAI itself, which caches by itself, and every
// endpoint added by hand, which may refuse a field it does not know.
func (openAIShapeReader) PromptCache(_ context.Context, p Provider, _ string) CacheMode {
	if p.ID == "openai" {
		return CacheAutomatic
	}
	return CacheUnknown
}

// EUrouter and AI/ML API pass Claude's breakpoints on and cache nothing
// without them (live 2026-12-27).
func (euRouterReader) PromptCache(_ context.Context, _ Provider, model string) CacheMode {
	return claudeMarked(model, CacheUnknown)
}

func (aimlapiReader) PromptCache(_ context.Context, _ Provider, model string) CacheMode {
	return claudeMarked(model, CacheUnknown)
}

// OpenRouter needs breakpoints for Claude and for the Qwen models Alibaba
// serves: those are the ones its catalogue gives a cache-write price. Some of
// them also cache by themselves, at a smaller discount. OpenAI's models have a
// cache-write price too, and need no breakpoint.
//
// The Qwen answer reads the catalogue already held in memory: this runs on the
// turn's start path, so it never fetches. A catalogue not held yet leaves the
// Qwen model on the automatic answer.
func (r openRouterReader) PromptCache(_ context.Context, _ Provider, model string) CacheMode {
	if strings.HasPrefix(model, "qwen/") {
		if m, ok := cachedOpenRouterModel(model); ok && m.CacheWritePerM > 0 {
			return CacheMarked
		}
		return CacheAutomatic
	}
	return claudeMarked(model, CacheAutomatic)
}

// cachedOpenRouterModel is the catalogue entry already held in memory, if any.
func cachedOpenRouterModel(id string) (Model, bool) {
	if OpenRouterCatalog == nil {
		return Model{}, false
	}
	list, ok := OpenRouterCatalog()
	if !ok {
		return Model{}, false
	}
	for _, m := range list {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// claudeMarked is a router's answer when Claude is the family that needs
// breakpoints there; other is its answer for every other model.
func claudeMarked(model string, other CacheMode) CacheMode {
	if strings.Contains(strings.ToLower(model), "claude") {
		return CacheMarked
	}
	return other
}

// withPromptCache gives a client its provider's cache mode. The Responses
// clients take none: that API has no breakpoint.
func withPromptCache(c LLMClient, mode CacheMode) LLMClient {
	switch c := c.(type) {
	case *anthropicClient:
		c.cache = mode
	case *oaiClient:
		c.cache = mode
	}
	return c
}

// markChatCache puts the breakpoints on the chat shape: the system prompt,
// which covers the tool schemas the host places before it, and the last
// message that has text. A conversation with no system prompt is marked on
// its last message alone.
func markChatCache(messages []chatMessage) {
	if len(messages) > 0 && messages[0].Role == "system" {
		messages[0].Cache = llm.EphemeralCacheControl()
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Content != "" {
			messages[i].Cache = llm.EphemeralCacheControl()
			return
		}
	}
}
