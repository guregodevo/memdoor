package providers

import (
	"context"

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

// The routers say it model by model, in their own price lists. AI/ML API and
// EUrouter cache nothing on Claude without a breakpoint (live 2026-12-27).
func (euRouterReader) PromptCache(ctx context.Context, p Provider, model string) CacheMode {
	return markedByPrice(ctx, p, model, CacheUnknown)
}

func (aimlapiReader) PromptCache(ctx context.Context, p Provider, model string) CacheMode {
	return markedByPrice(ctx, p, model, CacheUnknown)
}

func (openRouterReader) PromptCache(ctx context.Context, p Provider, model string) CacheMode {
	return markedByPrice(ctx, p, model, CacheAutomatic)
}

// markedByPrice is marked for a model whose cache write its provider prices
// above the input: the caller pays to write, so the caller says where. Other is
// the answer for every other model. No model is named here. A model that also
// caches by itself (OpenAI's) costs the same with the breakpoints as without
// (live 2026-12-27). The list is the one ModelsOf holds, which a pinned model
// was just found in.
func markedByPrice(ctx context.Context, p Provider, model string, other CacheMode) CacheMode {
	list, err := ModelsOf(ctx, p)
	if err != nil {
		return other
	}
	for _, m := range list {
		if m.ID == model && m.CacheWritePerM > m.InPerM {
			return CacheMarked
		}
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
