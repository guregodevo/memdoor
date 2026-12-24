package gateway

import (
	"strings"

	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
	"memdoor/pkg/decision/systemone"
)

// judgeAgent is the agent whose decision model is reported: the coder's.
const judgeAgent = "coder"

// decisionJudge is who answers decisions now, for `memdoor providers` (#480).
type decisionJudge struct {
	// Provider is the registry's id, empty when the judge is a decision key
	// from the environment that no listed provider holds.
	Provider string `json:"provider,omitempty"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	// Off says nothing judges. The field is always sent, so a client can
	// tell "off" from a gateway that predates it.
	Off bool `json:"off,omitempty"`
}

// decisionJudgeOf reads it from the service: the provider the coder's next
// decision would reach, false when nothing judges.
func decisionJudgeOf(svc decision.Service) (decisionJudge, bool) {
	j, ok := svc.(decision.Judging)
	if !ok {
		return decisionJudge{}, false
	}
	p, model, ok := j.Judge(judgeAgent)
	if !ok {
		return decisionJudge{}, false
	}
	out := decisionJudge{Model: model}
	if c, ok := p.(interface {
		Endpoint() string
		Model() string
	}); ok {
		out.Endpoint = c.Endpoint()
		if out.Model == "" {
			out.Model = c.Model()
		}
	}
	out.Provider = judgeProviderID(p.ID(), out.Endpoint)
	return out, true
}

// judgeProviderID is the registry provider behind a decision provider. A
// connected provider judges under its own id; System One is OpenRouter's
// route or the decisions provider whose base the endpoint starts with.
func judgeProviderID(id, endpoint string) string {
	if id != systemone.ProviderID {
		return id
	}
	if endpoint == providers.OpenRouterDecisionsURL {
		return providers.OpenRouterID
	}
	for _, p := range providers.Providers() {
		base := strings.TrimRight(p.Base, "/")
		if p.API == providers.APIDecisions && p.Connected() && base != "" && strings.HasPrefix(endpoint, base) {
			return p.ID
		}
	}
	return ""
}
