package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"memdoor/gateway/providers"
	"memdoor/pkg/decision"
)

// decisionsServer answers every decision yes, or 404 when it does not judge.
func decisionsServer(t *testing.T, judges bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !judges || r.URL.Path != "/v1/systemone" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"model":"m","answers":{"q":{"type":"noul","noul":0.9,"confidence":0.9}}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// startLocalRuntime connects a runtime on this host; judges says whether it serves the
// decisions route.
func startLocalRuntime(t *testing.T, judges bool) *httptest.Server {
	t.Helper()
	srv := decisionsServer(t, judges)
	if err := providers.SaveProvider(providers.ProviderSpec{ID: "local", Name: "Local", API: providers.APIChat, Base: srv.URL + "/v1", Keyless: true}); err != nil {
		t.Fatal(err)
	}
	return srv
}

func judgeBecomes(svc decision.Service, want string) string {
	got := ""
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if p, _, ok := svc.(decision.Judging).Judge("coder"); ok {
			if got = p.ID(); got == want {
				break
			}
		}
	}
	return got
}

// A local runtime that judges goes ahead of a TypeSafe key, with no entry of
// its own; when it stops, the call it misses is answered by the next.
func TestALocalRuntimeThatJudgesGoesFirst(t *testing.T) {
	decisionKeys(t, "", "TYPESAFE_API_KEY")
	// api.typesafe.ai refuses the test's key, and a refused judge stands down.
	t.Setenv(envSystemOneURL, decisionsServer(t, true).URL)
	srv := startLocalRuntime(t, true)
	svc, _ := judgeOf(t)
	if got := judgeBecomes(svc, "local"); got != "local" {
		t.Fatalf("judged by %q, want the local runtime", got)
	}
	if j, ok := decisionJudgeOf(svc); !ok || j.Provider != "local" || !strings.HasPrefix(j.Endpoint, srv.URL) {
		t.Fatalf("`memdoor providers` names it: %+v %v", j, ok)
	}
	srv.Close()
	q, _ := decision.Boolean("?", "", "")
	out := svc.Evaluate(t.Context(), decision.Request{State: "s", Questions: map[string]decision.Question{"q": q}}, decision.Options{Timeout: 5 * time.Second})
	if !out.OK() {
		t.Fatalf("the next provider did not answer: %+v", out)
	}
	if p, _, ok := svc.(decision.Judging).Judge("coder"); !ok || p.ID() == "local" {
		t.Fatalf("the runtime is down: %v %v", p, ok)
	}
}

// Ollama serves no decision model: never ready, so the judged tools do not
// come and go, and nothing is reported as refused.
func TestALocalRuntimeWithoutADecisionModelNeverJudges(t *testing.T) {
	decisionKeys(t, "")
	startLocalRuntime(t, false)
	svc, _ := judgeOf(t)
	time.Sleep(100 * time.Millisecond)
	if _, _, ok := svc.(decision.Judging).Judge("coder"); ok {
		t.Fatal("a runtime with no decisions route judges")
	}
	if refs := decisionRefusalsOf(svc); len(refs) != 0 {
		t.Fatalf("nothing was refused: %+v", refs)
	}
}

// The decision provider kept by an earlier version is the same runtime: once.
func TestTheSavedLocalDecisionsEntryIsNotDoubled(t *testing.T) {
	decisionKeys(t, "")
	srv := startLocalRuntime(t, true)
	if err := providers.SaveProvider(providers.ProviderSpec{ID: "local-decisions", Name: "Local", API: providers.APIDecisions, Base: srv.URL, Keyless: true}); err != nil {
		t.Fatal(err)
	}
	svc, _ := judgeOf(t)
	if got := ids(svc.(decision.Providers).Providers()); !sameIDs(got, "systemone") {
		t.Fatalf("got %v", got)
	}
}
