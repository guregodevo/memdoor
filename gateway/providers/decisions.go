package providers

import "strings"

// A provider's decision model (issue #480). Each provider says where it
// serves one, so the gateway asks the connected providers instead of knowing
// three special cases. A provider with no entry documents none.

// The wire a decisions route speaks: which client the gateway builds for it.
const (
	// DecisionWireSystemOne is TypeSafe's System One (Jev), also what
	// OpenRouter, AI/ML API, EUrouter and Baseten serve.
	DecisionWireSystemOne = "systemone"
	// DecisionWireOpenAI is POST <base>/decisions with an array of named
	// questions: OpenAI, and the routers that copy it.
	DecisionWireOpenAI = "openai"
	// DecisionWireGemini is Google's /v1beta/decisions.
	DecisionWireGemini = "gemini"
)

// OpenRouter serves Jev on its own route, under its own model name.
const (
	OpenRouterDecisionsURL  = "https://openrouter.ai/api/alpha/decisions"
	OpenRouterDecisionModel = "~typesafe/jev-latest"
)

// DecisionRoute is where a provider serves a decision model.
type DecisionRoute struct {
	Wire string
	// Base is what the wire's client is given: an API base for the OpenAI
	// wire, a full URL for System One, empty for a client with its own.
	Base string
	// Model is the provider's decision model, empty when the route has one
	// model only.
	Model string
}

// decisionRoute is a built-in provider's route, valid on its own host only:
// a *_BASE_URL override names a company gateway that is not known to serve
// decisions. path is what the System One wire adds to the host.
type decisionRoute struct {
	wire, host, path, model string
}

// decisionRoutes holds the routes each provider documents, every one seen
// answering 200 on its own key (2026-12-24) but Vercel, whose test account
// had no credit. Read the provider's documentation before adding or ruling
// one out: a guessed <base>/decisions said 404 for EUrouter and Baseten,
// which serve System One's shape on /systemone, and 400 for AI/ML API, which
// takes that shape on /decisions. Anthropic, Groq and DeepSeek document no
// decision model. xAI documents none; its /decisions route denied the key.
var decisionRoutes = map[string]decisionRoute{
	"openai":         {DecisionWireOpenAI, openaiDefaultBase, "", "gpt-6-luna"},
	VendorLLMGateway: {DecisionWireOpenAI, llmGatewayDefaultBase, "", "typesafe/jev"},
	VendorVercel:     {DecisionWireOpenAI, vercelDefaultBase, "", "typesafe-ai/jev"},
	VendorAIMLAPI:    {DecisionWireSystemOne, aimlapiDefaultBase, "/decisions", "typesafe/jev"},
	VendorEURouter:   {DecisionWireSystemOne, euRouterDefaultBase, "/systemone", "clef-flash"},
	"baseten":        {DecisionWireSystemOne, basetenDefaultBase, "/systemone", "decision-models/baseten-elephant-9b-latest"},
	"gemini":         {DecisionWireGemini, googleDefaultBase, "", ""},
}

// Decisions is the provider's decision model lookup: its route, and false
// when it is not connected or serves none.
func (p Provider) Decisions() (DecisionRoute, bool) {
	if !p.Connected() {
		return DecisionRoute{}, false
	}
	switch {
	case p.API == APIDecisions:
		return DecisionRoute{Wire: DecisionWireSystemOne, Base: p.Base}, true
	case p.API == APIOpenRouter:
		return DecisionRoute{Wire: DecisionWireSystemOne, Base: OpenRouterDecisionsURL, Model: OpenRouterDecisionModel}, true
	}
	r, ok := decisionRoutes[p.ID]
	if !ok || strings.TrimRight(p.Base, "/") != r.host {
		return DecisionRoute{}, false
	}
	route := DecisionRoute{Wire: r.wire, Model: r.model}
	switch r.wire {
	case DecisionWireOpenAI:
		route.Base = r.host
	case DecisionWireSystemOne:
		route.Base = r.host + r.path
	}
	return route, true
}

// DecisionCapable lists the connected providers that serve a decision model:
// the engine's own first (the same key and host the chat already uses), then
// the registry's order.
func DecisionCapable() []Provider {
	engine := ""
	if re := ActiveRemoteEngine(); re != nil {
		engine = strings.TrimRight(re.Endpoint, "/")
	}
	var own, rest []Provider
	for _, p := range Providers() {
		if _, ok := p.Decisions(); !ok {
			continue
		}
		if engine != "" && strings.TrimRight(p.Base, "/") == engine {
			own = append(own, p)
			continue
		}
		rest = append(rest, p)
	}
	return append(own, rest...)
}
