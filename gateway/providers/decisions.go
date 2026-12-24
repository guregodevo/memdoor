package providers

import "strings"

// A provider's decision model (issue #480). Each provider says where it
// serves one, so the gateway asks the connected providers instead of knowing
// three special cases. A provider with no entry serves none: its API answered
// 404 on the route (Anthropic, Groq, DeepSeek, EUrouter, 2026-12-24).

// The wire a decisions route speaks: which client the gateway builds for it.
const (
	// DecisionWireSystemOne is TypeSafe's System One (Jev), also what
	// OpenRouter and AI/ML API serve.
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
// decisions.
type decisionRoute struct {
	wire, host, model string
}

// decisionRoutes holds the routes that answered (2026-12-24): OpenAI and
// LLM Gateway with a 200 on the model named; Vercel validated the request and
// named both models but this account had no credit, so its answer is not
// seen; Gemini is #307. AI/ML API carries Jev on System One's own request
// shape and answered 200 on a predicate, a choice and a score. xAI (the key
// was denied) is left out until it answers.
var decisionRoutes = map[string]decisionRoute{
	"openai":         {DecisionWireOpenAI, openaiDefaultBase, "gpt-6-luna"},
	VendorLLMGateway: {DecisionWireOpenAI, llmGatewayDefaultBase, "typesafe/jev"},
	VendorVercel:     {DecisionWireOpenAI, vercelDefaultBase, "typesafe-ai/jev"},
	VendorAIMLAPI:    {DecisionWireSystemOne, aimlapiDefaultBase, "typesafe/jev"},
	"gemini":         {DecisionWireGemini, googleDefaultBase, ""},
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
		route.Base = r.host + "/decisions"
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
