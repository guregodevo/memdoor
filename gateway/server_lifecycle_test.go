package gateway

import (
	"io"
	"memdoor/internal/testenv"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the allowed pages may call the gateway from a browser: a foreign site
// gets no CORS permission at all, never "*" (2026-10-04).
func TestCORSAllowsOnlyItsOrigins(t *testing.T) {
	h := addCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for origin, want := range map[string]string{
		"https://evil.example":  "",
		"https://memdoor.ai":    "https://memdoor.ai",
		"http://localhost:5173": "http://localhost:5173",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
		req.Header.Set("Origin", origin)
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Fatalf("%s: allow-origin %q, want %q", origin, got, want)
		}
	}
}

// A key added with `memdoor connect` is a model: the status must not say
// "none" (which blocks every turn in the window) because no OpenRouter or
// vendor engine is active. A decisions-only provider answers no turn.
func TestAConnectedProviderIsAModel(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	for _, k := range []string{"OPEN_ROUTER_API_KEY", "OPENROUTER_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "XAI_API_KEY", "GROK_API_KEY", "BASETEN_API_KEY", "GROQ_API_KEY", "DEEPSEEK_API_KEY", "EUROUTER_API_KEY", "LLMGATEWAY_API_KEY", "AIMLAPI_API_KEY", "PACKET_AI_API_KEY", "AI_GATEWAY_API_KEY", "VERCEL_API_KEY", "AI_GATEWAY_BASE_URL", "MEMDOOR_SYSTEMONE_API_KEY", "TYPESAFE_API_KEY"} {
		t.Setenv(k, "")
	}
	s := &Server{}
	if got := s.BrainStatus().State; got != "none" {
		t.Fatalf("no key anywhere: %q", got)
	}
	dir := filepath.Join(home, ".memdoor")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "providers.json"), []byte(`{"providers":[{"id":"typesafe","api":"decisions","base":"https://api.typesafe.ai","key":"ts-key"}]}`), 0o600)
	if got := s.BrainStatus().State; got != "none" {
		t.Fatalf("a decisions-only provider answers no turn: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "providers.json"), []byte(`{"providers":[{"id":"deepseek","api":"chat","base":"https://api.deepseek.com","key":"sk-test"}]}`), 0o600)
	if got := s.BrainStatus().State; got != "ready" {
		t.Fatalf("a connected chat provider is a model: %q", got)
	}
}

// Every request body is capped at the gateway boundary: a handler decoding
// JSON from r.Body must not be force-fed an arbitrarily large body
// (ReadTimeout bounds time, not bytes).
func TestRequestBodyIsCappedAtTheGatewayBoundary(t *testing.T) {
	var readErr error
	h := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = io.Copy(io.Discard, r.Body)
	}))

	// Over the cap: the read fails instead of delivering the whole body.
	big := strings.NewReader(strings.Repeat("a", maxRequestBody+1))
	req := httptest.NewRequest(http.MethodPost, "/api/x", big)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if readErr == nil {
		t.Fatal("a body past maxRequestBody read without error; no cap in force")
	}

	// Under the cap: reads clean.
	readErr = nil
	small := strings.NewReader("hello")
	req = httptest.NewRequest(http.MethodPost, "/api/x", small)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if readErr != nil {
		t.Fatalf("a body under the cap failed to read: %v", readErr)
	}
}
