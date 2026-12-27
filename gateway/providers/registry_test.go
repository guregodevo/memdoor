package providers

import (
	"context"
	"encoding/json"
	"io"
	"memdoor/internal/testenv"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func clearProviderEnv(t *testing.T) {
	t.Helper()
	for _, v := range []string{"AI_GATEWAY_BASE_URL", "AI_GATEWAY_TOKEN", "AI_GATEWAY_API", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "OPENAI_API_KEY", "OPENAI_BASE_URL", "GEMINI_API_KEY", "GEMINI_BASE_URL", "XAI_API_KEY", "BASETEN_API_KEY", "GROQ_API_KEY", "DEEPSEEK_API_KEY", "EUROUTER_API_KEY", "LLMGATEWAY_API_KEY", "AIMLAPI_API_KEY", "PACKET_AI_API_KEY", "AI_GATEWAY_API_KEY", "VERCEL_API_KEY", "GROK_API_KEY", "OPEN_ROUTER_API_KEY", "OPENROUTER_API_KEY", "MEMDOOR_MODEL", "MEMDOOR_VENDOR_HEADERS", "MEMDOOR_BYOK"} {
		t.Setenv(v, "")
	}
	testenv.SetHome(t, t.TempDir())
	_ = ClearRemoteEngine()
	t.Cleanup(func() { _ = ClearRemoteEngine() })
	modelLists.mu.Lock()
	modelLists.at, modelLists.list = map[string]time.Time{}, map[string][]Model{}
	modelLists.failAt, modelLists.failed = map[string]time.Time{}, map[string]error{}
	modelLists.mu.Unlock()
	// No reference catalogue in these tests: the host is unreachable and
	// the cache empty, so a window the provider does not state is the default.
	modelsDevURL = "http://127.0.0.1:1/api.json"
	modelsDev.mu.Lock()
	modelsDev.doc, modelsDev.at = nil, time.Time{}
	modelsDev.mu.Unlock()
}

// Providers, each with its list (the maintainer, 2026-10-02): the built-in ones are
// listed whether or not a key is set — locked without one — and the file's
// come after them. A credential is a literal, an env var's NAME, or a
// command's stdout.
func TestProvidersAreBuiltInsThenTheFile(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant")
	t.Setenv("CORP_TOKEN", "pat-from-env")
	t.Setenv("AI_GATEWAY_BASE_URL", "https://ai-gateway.corp.example/ai")
	t.Setenv("AI_GATEWAY_TOKEN", "pat-1")
	t.Setenv("MEMDOOR_MODEL", "corp-slug")
	if err := SaveProvider(ProviderSpec{ID: "lab", Name: "Lab proxy", API: APIChat, Base: "https://lab.example/v1/", Key: "CORP_TOKEN"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProvider(ProviderSpec{ID: "shell", API: APIChat, Base: "https://sh.example/v1", Key: "!printf from-a-command"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProvider(ProviderSpec{ID: "literal", API: APIResponses, Base: "https://lit.example", Key: "sk-literal-123"}); err != nil {
		t.Fatal(err)
	}
	path, _ := providersPath()
	testenv.OwnerOnly(t, path) // providers.json is 0600
	byID := map[string]Provider{}
	var order []string
	for _, p := range Providers() {
		byID[p.ID] = p
		order = append(order, p.ID)
	}
	if order[0] != "gateway" || order[1] != "anthropic" || order[len(order)-3] != "lab" {
		t.Fatalf("order: %v", order)
	}
	if g := byID["gateway"]; !g.Connected() || g.API != APIResponses || g.Key != "pat-1" || len(g.Models) != 1 || g.Models[0].ID != "corp-slug" || !g.BuiltIn {
		t.Fatalf("gateway: %+v", g)
	}
	if a := byID["anthropic"]; !a.Connected() || a.KeySource != "env ANTHROPIC_API_KEY" {
		t.Fatalf("anthropic: %+v", a)
	}
	if o := byID["openai"]; o.Connected() || o.KeySource != "" {
		t.Fatalf("openai without a key is listed, locked: %+v", o)
	}
	if l := byID["lab"]; l.Key != "pat-from-env" || l.KeySource != "env CORP_TOKEN" || l.Base != "https://lab.example/v1" || l.Name != "Lab proxy" {
		t.Fatalf("an env var's NAME resolves: %+v", l)
	}
	if s := byID["shell"]; s.Key != "from-a-command" || s.KeySource != "command" {
		t.Fatalf("!command resolves to its stdout: %+v", s)
	}
	if l := byID["literal"]; l.Key != "sk-literal-123" || l.KeySource != "providers.json" {
		t.Fatalf("a literal stays: %+v", l)
	}
	if err := RemoveProvider("shell"); err != nil {
		t.Fatal(err)
	}
	if _, ok := FindProvider("shell"); ok {
		t.Fatal("removed")
	}
	if b, _ := os.ReadFile(path); !json.Valid(b) || string(b) == "" {
		t.Fatal("the file stays valid JSON")
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
}

// A list that timed out is not asked again for a while: a pin looked up
// across every provider waited 15 s per status read on one endpoint that
// never answered (2026-11-21). A list that fails fast is asked again on the
// next call, as before; so is one the caller's own deadline cut short; a
// forget asks again at once. Mutation check: drop the failure record in
// ModelsOf and the second read of the hanging list calls it again.
func TestAListThatTimedOutIsNotAskedAgainAtOnce(t *testing.T) {
	clearProviderEnv(t)
	old := listTimeout
	listTimeout = 100 * time.Millisecond
	t.Cleanup(func() { listTimeout = old })
	var mu sync.Mutex
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/hang/v1/models":
			<-r.Context().Done()
		case "/down/v1/models":
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = io.WriteString(w, `{"data":[{"id":"m-1","context_length":1000}]}`)
		}
	}))
	defer srv.Close()
	count := func(path string) int { mu.Lock(); defer mu.Unlock(); return calls[path] }
	ctx := context.Background()

	hang := Provider{ID: "hang", API: APIChat, Base: srv.URL + "/hang/v1", Key: "k"}
	if _, err := ModelsOf(ctx, hang); err == nil {
		t.Fatal("a list that timed out reads as a list")
	}
	if _, err := ModelsOf(ctx, hang); err == nil || count("/hang/v1/models") != 1 {
		t.Fatalf("the timed-out list was asked again at once: %d calls, err %v", count("/hang/v1/models"), err)
	}
	ForgetModels("hang")
	hang.Base = srv.URL + "/v1"
	if list, err := ModelsOf(ctx, hang); err != nil || len(list) != 1 {
		t.Fatalf("forgotten, the list is asked again: %+v %v", list, err)
	}

	down := Provider{ID: "down", API: APIChat, Base: srv.URL + "/down/v1", Key: "k"}
	ModelsOf(ctx, down)
	ModelsOf(ctx, down)
	if n := count("/down/v1/models"); n != 2 {
		t.Fatalf("a list that failed fast is asked again on the next call, as before: %d calls", n)
	}

	listTimeout = time.Minute
	probe := Provider{ID: "probe", API: APIChat, Base: srv.URL + "/hang/v1", Key: "k"}
	for i := 0; i < 2; i++ {
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		ModelsOf(short, probe)
		cancel()
	}
	if n := count("/hang/v1/models"); n != 3 {
		t.Fatalf("a caller's own deadline marks nothing: %d calls to the hanging list, want 3", n)
	}
}

// A provider's list comes from its own endpoint — OpenAI-shaped or
// Anthropic-shaped — declared models first, cached; a gateway whose list
// endpoint answers nothing keeps its declared models.
func TestModelsOfReadsEachProvidersList(t *testing.T) {
	clearProviderEnv(t)
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"|"+r.Header.Get("Authorization")+"|"+r.Header.Get("x-api-key"))
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"gpt-5","context_length":400000},{"id":"gpt-5-mini","max_model_len":128000}]}`)
		case "/anthropic/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"claude-sonnet-5","display_name":"Claude Sonnet 5"},{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	oai := Provider{ID: "openai", API: APIChat, Base: srv.URL + "/v1", Key: "sk-1", Context: 1}
	list, err := ModelsOf(ctx, oai)
	if err != nil || len(list) != 2 || list[0].ID != "gpt-5" || list[0].Context != 400000 || list[1].Context != 128000 || list[0].Provider != "openai" {
		t.Fatalf("openai list: %+v %v", list, err)
	}
	ant := Provider{ID: "anthropic", API: APIAnthropic, Base: srv.URL + "/anthropic", Key: "sk-ant", Context: 200000}
	list, err = ModelsOf(ctx, ant)
	if err != nil || len(list) != 2 || list[0].Name != "Claude Opus 5.5" || list[1].Context != 200000 {
		t.Fatalf("anthropic list: %+v %v", list, err)
	}
	// A declared model the list also names takes the list's figures.
	declared := Provider{ID: "declared", API: APIChat, Base: srv.URL + "/v1", Key: "sk-1", Models: []Model{{ID: "gpt-5", Name: "gpt-5"}}}
	list, err = ModelsOf(ctx, declared)
	if err != nil || list[0].ID != "gpt-5" || list[0].Context != 400000 || list[0].ContextSource != ContextFromProvider {
		t.Fatalf("declared, then listed: %+v %v", list, err)
	}
	gw := Provider{ID: "gateway", API: APIResponses, Base: srv.URL + "/nowhere", Key: "pat", Models: []Model{{ID: "corp-slug", Name: "corp-slug"}}}
	list, err = ModelsOf(ctx, gw)
	if err != nil || len(list) != 1 || list[0].ID != "corp-slug" {
		t.Fatalf("a gateway that returns none keeps its declared model: %+v %v", list, err)
	}
	if _, err := ModelsOf(ctx, Provider{ID: "locked", API: APIChat, Base: srv.URL}); err == nil {
		t.Fatal("a provider without a key has no list")
	}
	if len(paths) != 4 || paths[0] != "/v1/models|Bearer sk-1|" || paths[1] != "/anthropic/v1/models||sk-ant" || paths[2] != "/v1/models|Bearer sk-1|" {
		t.Fatalf("list calls: %v", paths)
	}
	ModelsOf(ctx, oai) // cached: no fifth call
	if len(paths) != 4 {
		t.Fatalf("the list is cached: %v", paths)
	}
	ForgetModels("openai")
	ModelsOf(ctx, oai)
	if len(paths) != 5 {
		t.Fatal("forgotten, read again")
	}
}

func TestSearchModelsAndFindModel(t *testing.T) {
	clearProviderEnv(t)
	list := []Model{{ID: "z-ai/glm-5.3", Name: "GLM 5.3"}, {ID: "openai/gpt-5", Name: "GPT-5"}, {ID: "glm-4", Name: "old"}}
	if got := SearchModels(list, "glm", 10); len(got) != 2 || got[0].ID != "glm-4" || got[1].ID != "z-ai/glm-5.3" {
		t.Fatalf("prefix first, then contains: %+v", got)
	}
	if got := SearchModels(list, "", 2); len(got) != 2 {
		t.Fatalf("limit: %+v", got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"shared-model"}]}`)
	}))
	defer srv.Close()
	t.Setenv("OPENAI_API_KEY", "sk")
	t.Setenv("OPENAI_BASE_URL", srv.URL+"/v1")
	if err := SaveProvider(ProviderSpec{ID: "corp", API: APIChat, Base: srv.URL + "/v1", Key: "pat"}); err != nil {
		t.Fatal(err)
	}
	p, m, ok := FindModel(context.Background(), "shared-model")
	if !ok || p.ID != "openai" || m.ID != "shared-model" {
		t.Fatalf("first connected provider that lists it: %+v %+v %v", p, m, ok)
	}
	// With corp active, corp wins the tie.
	corp, _ := FindProvider("corp")
	if err := SetRemoteEngine(corp.Engine("shared-model")); err != nil {
		t.Fatal(err)
	}
	if ActiveProviderID() != "corp" {
		t.Fatalf("active: %q", ActiveProviderID())
	}
	if p, _, _ := FindModel(context.Background(), "shared-model"); p.ID != "corp" {
		t.Fatalf("the active provider wins a tie: %+v", p)
	}
	if _, _, ok := FindModel(context.Background(), "nobody-has-it"); ok {
		t.Fatal("unknown")
	}
	// The explicit form names the provider; the model comes back bare.
	if p, m, ok := FindModel(context.Background(), "openai:shared-model"); !ok || p.ID != "openai" || m.ID != "shared-model" {
		t.Fatalf("provider:model pins that provider: %+v %+v %v", p, m, ok)
	}
	if _, _, ok := FindModel(context.Background(), "corp:nobody-has-it"); ok {
		t.Fatal("a provider that does not list it")
	}
	if prov, bare := SplitPin("z-ai/glm-5.3"); prov != "" || bare != "z-ai/glm-5.3" {
		t.Fatalf("no prefix: %q %q", prov, bare)
	}
	if _, isOAI := corp.Client(context.Background(), "shared-model").(*oaiClient); !isOAI {
		t.Fatal("a chat provider's client")
	}
}

// A built-in connected through /connect is kept in the file under its own
// id and is there at the next start, even with nothing in the environment;
// the environment wins when it has one.
func TestAConnectedBuiltInSurvivesARestart(t *testing.T) {
	clearProviderEnv(t)
	if err := SaveProvider(ProviderSpec{ID: "anthropic", API: APIAnthropic, Base: "https://api.anthropic.com", Key: "sk-ant-typed"}); err != nil {
		t.Fatal(err)
	}
	p, ok := FindProvider("anthropic")
	if !ok || !p.Connected() || p.Key != "sk-ant-typed" || p.KeySource != "providers.json" || !p.BuiltIn || p.Name != "Anthropic" {
		t.Fatalf("the built-in, connected from the file: %+v", p)
	}
	n := 0
	for _, q := range Providers() {
		if q.ID == "anthropic" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("listed once: %d", n)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-env")
	if p, _ := FindProvider("anthropic"); p.Key != "sk-ant-env" || p.KeySource != "env ANTHROPIC_API_KEY" {
		t.Fatalf("the environment first: %+v", p)
	}
}

// A model pulled into a local runtime after memdoor connect local is found
// on the next pin: the cached list is re-read once on a miss (2026-11-01,
// the first team-solve run after an `ollama pull` answered on the list's
// first, retired, model for the hour the list is kept).
func TestAModelPulledAfterConnectIsFoundOnTheNextPin(t *testing.T) {
	clearProviderEnv(t)
	var pulled atomic.Bool
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if pulled.Load() {
			_, _ = io.WriteString(w, `{"data":[{"id":"qwen3:8b"},{"id":"kimi-k2.5:cloud"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"kimi-k2.5:cloud"}]}`)
	}))
	defer srv.Close()
	if err := SaveProvider(ProviderSpec{ID: "local", API: APIChat, Base: srv.URL + "/v1", Keyless: true}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, _, ok := FindModel(ctx, "local:qwen3:8b"); ok {
		t.Fatal("not pulled yet")
	}
	pulled.Store(true)
	p, m, ok := FindModel(ctx, "local:qwen3:8b")
	if !ok || p.ID != "local" || m.ID != "qwen3:8b" {
		t.Fatalf("the pulled model is found on the next pin: %+v %+v %v", p, m, ok)
	}
	if p, m, ok := FindModel(ctx, "qwen3:8b"); !ok || p.ID != "local" || m.ID != "qwen3:8b" {
		t.Fatalf("and by its bare id: %+v %+v %v", p, m, ok)
	}
	n := reads.Load()
	if _, _, ok := FindModel(ctx, "local:nobody-has-it"); ok {
		t.Fatal("unknown")
	}
	if reads.Load()-n != 1 {
		t.Fatalf("a miss re-reads the list once, not more: %d reads", reads.Load()-n)
	}
}
