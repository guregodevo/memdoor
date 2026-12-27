package gateway

import (
	"testing"

	"memdoor/gateway/providers"
	"memdoor/internal/testenv"
	"memdoor/pkg/decision"
)

// decisionKeys starts from a host with no provider key, then sets the ones
// given. The engine is whatever endpoint the test names.
func decisionKeys(t *testing.T, engineEndpoint string, keys ...string) {
	t.Helper()
	testenv.SetHome(t, t.TempDir())
	for _, v := range []string{
		"OPENAI_API_KEY", "OPENAI_BASE_URL", "GEMINI_API_KEY", "GEMINI_BASE_URL",
		"LLMGATEWAY_API_KEY", "LLMGATEWAY_BASE_URL", "AIMLAPI_API_KEY", "PACKET_AI_API_KEY", "AIMLAPI_BASE_URL", "EUROUTER_API_KEY", "EUROUTER_BASE_URL", "BASETEN_API_KEY", "BASETEN_BASE_URL", "VERCEL_API_KEY", "AI_GATEWAY_API_KEY", "VERCEL_BASE_URL",
		"ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "OPEN_ROUTER_API_KEY", "TYPESAFE_API_KEY", "MEMDOOR_SYSTEMONE_API_KEY",
	} {
		t.Setenv(v, "")
	}
	for _, k := range keys {
		t.Setenv(k, "k")
	}
	t.Cleanup(func() { _ = providers.ClearRemoteEngine() })
	if engineEndpoint == "" {
		_ = providers.ClearRemoteEngine()
		return
	}
	if err := providers.SetRemoteEngine(providers.RemoteEngine{Name: providers.VendorEngineName, Vendor: providers.VendorGateway, Endpoint: engineEndpoint, APIKey: "k", Model: "m"}); err != nil {
		t.Fatal(err)
	}
}

func ids(ps []decision.Provider) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID())
	}
	return out
}

func sameIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Every connected provider that serves a decision model is asked, the
// engine's own first (#480).
func TestConnectedProvidersJudgeTheEnginesOwnFirst(t *testing.T) {
	decisionKeys(t, "https://generativelanguage.googleapis.com/v1beta/openai", "OPENAI_API_KEY", "GEMINI_API_KEY")
	if got := ids(connectedDecisionProviders()); !sameIDs(got, "gemini", "openai") {
		t.Fatalf("Gemini is the engine: got %v, want gemini then openai", got)
	}
	decisionKeys(t, "https://api.openai.com/v1", "OPENAI_API_KEY", "GEMINI_API_KEY")
	if got := ids(connectedDecisionProviders()); !sameIDs(got, "openai", "gemini") {
		t.Fatalf("OpenAI is the engine: got %v, want openai then gemini", got)
	}
}

// A provider that is connected but not the engine judges: an Anthropic key
// serves no decision model, so the connected Gemini key does.
func TestAConnectedProviderJudgesForAnEngineThatServesNone(t *testing.T) {
	decisionKeys(t, "https://api.anthropic.com", "ANTHROPIC_API_KEY", "GEMINI_API_KEY")
	if got := ids(connectedDecisionProviders()); !sameIDs(got, "gemini") {
		t.Fatalf("got %v, want gemini", got)
	}
}

func TestConnectedProvidersLeaveEveryOtherSetupAlone(t *testing.T) {
	decisionKeys(t, "https://api.openai.com/v1", "OPENAI_API_KEY", "GEMINI_API_KEY", "TYPESAFE_API_KEY")
	// Behind a decision provider that judges they are registered too: the
	// ones a failed call is handed to (#495). The resolver still names the
	// decision provider first (TestTheJudgeIsNamedByItsRegistryID).
	if got := ids(connectedDecisionProviders()); !sameIDs(got, "openai", "gemini") {
		t.Fatalf("the connected providers stand behind a decision key: got %v", got)
	}
	t.Setenv("GEMINI_BASE_URL", "https://gateway.example/v1")
	t.Setenv("OPENAI_BASE_URL", "https://gateway.example/v1")
	if got := connectedDecisionProviders(); len(got) != 0 {
		t.Fatalf("a company gateway is not known to serve /decisions: got %v", ids(got))
	}
	decisionKeys(t, "https://api.anthropic.com", "ANTHROPIC_API_KEY")
	if got := connectedDecisionProviders(); len(got) != 0 {
		t.Fatalf("no connected provider serves a decision model: got %v", ids(got))
	}
}

// With no System One, the service judges on a connected provider.
func TestTheDecisionServiceIsAvailableOnAConnectedProvider(t *testing.T) {
	decisionKeys(t, "https://api.openai.com/v1", "OPENAI_API_KEY")
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if av, ok := svc.(decision.Availability); !ok || !av.Available("coder") {
		t.Fatal("an OpenAI key serves a decision model: the service must be available")
	}
	decisionKeys(t, "https://api.anthropic.com", "ANTHROPIC_API_KEY")
	if svc, err = newDecisionService(func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if av, ok := svc.(decision.Availability); ok && av.Available("coder") {
		t.Fatal("an Anthropic key alone serves none: decisions stay off")
	}
}

// An OpenRouter key next to a company gateway does not judge ahead of the
// connected providers.
func TestAVendorKeyWithAnOpenRouterKeyJudgesOnAConnectedProvider(t *testing.T) {
	decisionKeys(t, "https://api.openai.com/v1", "OPENAI_API_KEY")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if av, ok := svc.(decision.Availability); !ok || !av.Available("coder") {
		t.Fatal("the OpenAI key serves a decision model: the service must be available")
	}
}

// AI/ML API carries Jev on the System One wire: it judges under its own id,
// and stands aside behind a base URL override.
func TestAIMLAPIJudgesOnTheSystemOneWire(t *testing.T) {
	decisionKeys(t, "https://api.aimlapi.com/v1", "AIMLAPI_API_KEY")
	ps := connectedDecisionProviders()
	if got := ids(ps); !sameIDs(got, providers.VendorAIMLAPI) {
		t.Fatalf("got %v, want aimlapi", got)
	}
	if e, ok := ps[0].(interface{ Endpoint() string }); !ok || e.Endpoint() != "https://api.aimlapi.com/v1/decisions" {
		t.Fatalf("endpoint: %v", ps[0])
	}
	t.Setenv("AIMLAPI_BASE_URL", "https://gateway.example/v1")
	if got := ids(connectedDecisionProviders()); len(got) != 0 {
		t.Fatalf("behind an override: got %v, want none", got)
	}
}

// `memdoor providers` names the provider that judges (#480).
func TestTheJudgeIsNamedByItsRegistryID(t *testing.T) {
	decisionKeys(t, "https://api.deepseek.com/v1", "AIMLAPI_API_KEY")
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	j, ok := decisionJudgeOf(svc)
	if !ok || j.Provider != providers.VendorAIMLAPI || j.Model != "typesafe/jev" || j.Endpoint != "https://api.aimlapi.com/v1/decisions" {
		t.Fatalf("got %+v %v", j, ok)
	}
	decisionKeys(t, "")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	if svc, err = newDecisionService(func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if j, ok = decisionJudgeOf(svc); !ok || j.Provider != providers.OpenRouterID {
		t.Fatalf("OpenRouter key: got %+v %v", j, ok)
	}
	decisionKeys(t, "https://api.anthropic.com", "ANTHROPIC_API_KEY")
	if svc, err = newDecisionService(func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if j, ok = decisionJudgeOf(svc); ok {
		t.Fatalf("Anthropic serves none: got %+v", j)
	}
}

// OpenRouter serves Jev: its key next to a vendor key that serves no
// decision model judges, after any other connected provider.
func TestAnOpenRouterKeyJudgesForAVendorThatServesNone(t *testing.T) {
	decisionKeys(t, "https://api.anthropic.com", "ANTHROPIC_API_KEY")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if j, ok := decisionJudgeOf(svc); !ok || j.Provider != providers.OpenRouterID {
		t.Fatalf("got %+v %v, want openrouter", j, ok)
	}
	t.Setenv("GEMINI_API_KEY", "k")
	if svc, err = newDecisionService(func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if j, ok := decisionJudgeOf(svc); !ok || j.Provider != "gemini" {
		t.Fatalf("with a Gemini key: got %+v %v, want gemini first", j, ok)
	}
}

// chatgptEngine is a person's ChatGPT sign-in: a vendor engine whose host
// serves no decision model.
func chatgptEngine(t *testing.T) {
	t.Helper()
	if err := providers.SetRemoteEngine(providers.RemoteEngine{Name: providers.VendorEngineName, Vendor: providers.VendorChatGPT, Endpoint: "https://chatgpt.com/backend-api/codex", APIKey: "k", Model: "m"}); err != nil {
		t.Fatal(err)
	}
}

func judgeOf(t *testing.T) (decision.Service, string) {
	t.Helper()
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	p, _, ok := svc.(decision.Judging).Judge("coder")
	if !ok {
		return svc, ""
	}
	return svc, p.ID()
}

// Every decision goes to the first connected provider that serves Jev, ahead
// of an engine that serves another decision model.
func TestAConnectedProviderThatServesJevJudgesFirst(t *testing.T) {
	decisionKeys(t, "", "OPENAI_API_KEY", "GEMINI_API_KEY", "LLMGATEWAY_API_KEY", "AIMLAPI_API_KEY")
	if err := providers.SetRemoteEngine(providers.RemoteEngine{Name: providers.VendorEngineName, Vendor: providers.VendorOpenAI, Endpoint: "https://api.openai.com/v1", APIKey: "k", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, got := judgeOf(t); got != providers.VendorLLMGateway {
		t.Fatalf("judged by %q, want the first with Jev", got)
	}
	if got := ids(connectedDecisionProviders()); !sameIDs(got, "llmgateway", "aimlapi", "openai", "gemini") {
		t.Fatalf("Jev first, then the others, the engine's own ahead: got %v", got)
	}
}

// An OpenRouter key serves Jev too: ahead of a provider that does not.
func TestTheOpenRouterKeyJudgesAheadOfAnotherModel(t *testing.T) {
	decisionKeys(t, "", "OPENAI_API_KEY")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	chatgptEngine(t)
	if svc, got := judgeOf(t); got != "openrouter" {
		t.Fatalf("judged by %q (of %v), want OpenRouter's Jev", got, ids(svc.(decision.Providers).Providers()))
	}
}

// A company's own gateway keeps the order it had.
func TestACompanyGatewayKeepsItsOrder(t *testing.T) {
	decisionKeys(t, "https://gateway.example/v1", "OPENAI_API_KEY", "LLMGATEWAY_API_KEY")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	svc, got := judgeOf(t)
	if all := ids(svc.(decision.Providers).Providers()); got != "openai" || all[len(all)-1] != "openrouter" {
		t.Fatalf("judged by %q, order %v", got, all)
	}
}

// A local runtime that is down does not hide the keys that serve Jev.
func TestALocalDecisionRuntimeDoesNotHideTypeSafeAndOpenRouter(t *testing.T) {
	decisionKeys(t, "", "OPENAI_API_KEY", "TYPESAFE_API_KEY")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	chatgptEngine(t)
	if err := providers.SaveProvider(providers.ProviderSpec{ID: "local-decisions", Name: "Local", API: providers.APIDecisions, Base: "http://localhost:1", Keyless: true}); err != nil {
		t.Fatal(err)
	}
	svc, got := judgeOf(t)
	all := ids(svc.(decision.Providers).Providers())
	if got != "systemone" || !sameIDs(all, "systemone", "openrouter", "typesafe", "openai") {
		t.Fatalf("judged by %q, order %v", got, all)
	}
}
