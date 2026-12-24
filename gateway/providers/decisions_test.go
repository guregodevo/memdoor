package providers

import (
	"encoding/json"
	"strings"
	"testing"
)

// Each provider says where it serves a decision model (#480).
func TestProviderDecisions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		p     Provider
		wire  string
		base  string
		model string
		ok    bool
	}{
		{"openai", Provider{ID: "openai", API: APIResponses, Base: openaiDefaultBase, Key: "k"}, DecisionWireOpenAI, openaiDefaultBase, "gpt-6-luna", true},
		{"llmgateway", Provider{ID: VendorLLMGateway, API: APIChat, Base: llmGatewayDefaultBase + "/", Key: "k"}, DecisionWireOpenAI, llmGatewayDefaultBase, "typesafe/jev", true},
		{"vercel", Provider{ID: VendorVercel, API: APIChat, Base: vercelDefaultBase, Key: "k"}, DecisionWireOpenAI, vercelDefaultBase, "typesafe-ai/jev", true},
		{"aimlapi", Provider{ID: VendorAIMLAPI, API: APIChat, Base: aimlapiDefaultBase, Key: "k"}, DecisionWireSystemOne, aimlapiDefaultBase + "/decisions", "typesafe/jev", true},
		{"eurouter", Provider{ID: VendorEURouter, API: APIChat, Base: euRouterDefaultBase, Key: "k"}, DecisionWireSystemOne, euRouterDefaultBase + "/systemone", "clef-flash", true},
		{"baseten", Provider{ID: "baseten", API: APIChat, Base: basetenDefaultBase, Key: "k"}, DecisionWireSystemOne, basetenDefaultBase + "/systemone", "decision-models/baseten-elephant-9b-latest", true},
		{"gemini", Provider{ID: "gemini", API: APIChat, Base: googleDefaultBase, Key: "k"}, DecisionWireGemini, "", "", true},
		{"openrouter", Provider{ID: OpenRouterID, API: APIOpenRouter, Base: OpenRouterBase, Key: "k"}, DecisionWireSystemOne, OpenRouterDecisionsURL, OpenRouterDecisionModel, true},
		{"typesafe", Provider{ID: TypeSafeID, API: APIDecisions, Base: "https://api.typesafe.ai", Key: "k"}, DecisionWireSystemOne, "https://api.typesafe.ai", "", true},
		{"a local decisions runtime, no key", Provider{ID: "local-decisions", API: APIDecisions, Base: "http://127.0.0.1:8080", Keyless: true}, DecisionWireSystemOne, "http://127.0.0.1:8080", "", true},
		{"not connected", Provider{ID: "openai", API: APIResponses, Base: openaiDefaultBase}, "", "", "", false},
		{"a company gateway in front", Provider{ID: "openai", API: APIResponses, Base: "https://gateway.example/v1", Key: "k"}, "", "", "", false},
		{"anthropic serves none", Provider{ID: "anthropic", API: APIAnthropic, Base: anthropicDefaultBase, Key: "k"}, "", "", "", false},
		{"deepseek serves none", Provider{ID: "deepseek", API: APIChat, Base: deepseekDefaultBase, Key: "k"}, "", "", "", false},
	} {
		got, ok := tc.p.Decisions()
		if ok != tc.ok || got.Wire != tc.wire || got.Base != tc.base || got.Model != tc.model {
			t.Errorf("%s: got %+v %v, want {%s %s %s} %v", tc.name, got, ok, tc.wire, tc.base, tc.model, tc.ok)
		}
	}
}

// Each provider's list marks its decision models its own way (#484).
func TestDecisionModelsReadFromTheList(t *testing.T) {
	for _, tc := range []struct{ id, body, want string }{
		{VendorVercel, `{"data":[{"id":"openai/gpt-6","type":"language"},{"id":"typesafe-ai/jev","type":"evaluation"}]}`, "typesafe-ai/jev"},
		{VendorAIMLAPI, `{"data":[{"id":"gpt-6","type":"openai/chat-completions"},{"id":"typesafe/jev","type":"internal/decisions"}]}`, "typesafe/jev"},
		{VendorEURouter, `{"data":[{"id":"glm-5","architecture":{"output_modalities":["text"]}},{"id":"clef-flash","architecture":{"output_modalities":["decisions"]}}]}`, "clef-flash"},
		{"baseten", `{"data":[{"id":"deepseek-ai/DeepSeek-V4"},{"id":"decision-models/baseten-elephant-9b-latest"}]}`, "decision-models/baseten-elephant-9b-latest"},
		{"openai", `{"data":[{"id":"gpt-6-luna","object":"model"}]}`, ""},
	} {
		var l decisionModelList
		if err := json.Unmarshal([]byte(tc.body), &l); err != nil {
			t.Fatal(err)
		}
		got := strings.Join(l.decisionModels(tc.id), ",")
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.id, got, tc.want)
		}
	}
}
