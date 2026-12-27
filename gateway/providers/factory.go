package providers

import (
	"context"
	"fmt"
)

// ClientFactory hands out the client for a turn. Every request goes through
// a provider (registry.go) — no exception (the maintainer, 2026-10-04: "all request for
// llm goes through provider"): a model pinned by id takes the provider that
// lists it, else the active engine's provider answers on the agent's rung,
// else the first connected provider.
type ClientFactory struct{}

func NewClientFactory() *ClientFactory {
	return &ClientFactory{}
}

// GetClientFor is the client for one agent's turn.
func (f *ClientFactory) GetClientFor(ctx context.Context, agent string) (LLMClient, error) {
	if p, model, ok := answering(ctx, agent); ok {
		return p.Client(ctx, model), nil
	}
	return nil, fmt.Errorf("no model is configured: set a provider key (OPENROUTER_API_KEY, ANTHROPIC_API_KEY, …) or run memdoor connect")
}

// PromptCacheFor is how the provider answering agent's turn caches the prompt.
func PromptCacheFor(ctx context.Context, agent string) CacheMode {
	p, model, ok := answering(ctx, agent)
	if !ok {
		return CacheUnknown
	}
	return readerFor(p).PromptCache(ctx, p, model)
}

// answering is the provider and the model that answer agent's turn: the pinned
// model, else the active engine's, else the first connected provider's.
func answering(ctx context.Context, agent string) (Provider, string, bool) {
	if m := ModelFromContext(ctx); m != "" {
		if p, model, ok := FindModel(ctx, m); ok {
			return p, model.ID, true
		}
	}
	if re := ActiveRemoteEngine(); re != nil {
		if p, ok := FindProvider(providerOfEngine(re)); ok && p.Connected() {
			return p, re.AnsweringModel(ctx, agent), true
		}
	}
	return connectedModel(ctx)
}

// ModelName is the label a request carries before a provider names its
// model: the engine replaces it, and it keys the fallback window in
// gateway/context/limits.go.
const ModelName = "default"

// connectedModel is the first connected chat provider and the first model it
// lists: what answers when no engine was chosen at start (memdoor connect keeps
// a provider in ~/.memdoor/providers.json and sets no engine). Without it a
// connect-only setup read "ready" and every turn failed (review, 2026-10-04).
func connectedModel(ctx context.Context) (Provider, string, bool) {
	for _, p := range Providers() {
		if !p.Connected() || p.API == APIDecisions {
			continue
		}
		if list, err := ModelsOf(ctx, p); err == nil && len(list) > 0 {
			return p, list[0].ID, true
		}
	}
	return Provider{}, "", false
}

// ConnectedModel is the model connectedModel names, "" when nothing is
// connected: a turn with no start engine is measured against ITS window and
// output cap, never the 32K placeholder.
func ConnectedModel(ctx context.Context) string {
	_, m, _ := connectedModel(ctx)
	return m
}
