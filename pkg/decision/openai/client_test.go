package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"memdoor/pkg/decision"
)

func mustReq(t *testing.T) decision.Request {
	t.Helper()
	b, _ := decision.Boolean("Needs a shell?", "", "")
	c, _ := decision.Choice("Which tool?", []decision.Option{{Label: "bash", Description: "Run a command."}, {Label: "read", Description: "Read a file."}})
	s, _ := decision.Score("How severe?", []string{"cosmetic", "blocked"})
	return decision.Request{State: "run the tests", Questions: map[string]decision.Question{"shell": b, "tool": c, "sev": s}}
}

func TestEvaluateSendsTheDocumentedRequestAndReadsTheAnswers(t *testing.T) {
	var gotAuth, gotPath string
	var got wireRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		// Answers in another order than the questions, and one with no name
		// (position then names it): the reply shape of the reference.
		_, _ = w.Write([]byte(`{"model":"gpt-6-luna","answers":[
			{"type":"score","name":"sev","score":2,"confidence":0.8,"probabilities":[{"label":"0","value":1,"probability":0.2},{"label":"1","value":2,"probability":0.8}]},
			{"type":"predicate","name":"shell","probability":0.97},
			{"type":"choice","name":"tool","choice":"bash","confidence":0.99,"probabilities":[{"value":"bash","probability":0.99},{"value":"read","probability":0.01}]}],
			"usage":{"input_tokens":10,"output_tokens":0,"total_tokens":10}}`))
	}))
	defer srv.Close()
	c, err := New(Config{ProviderID: "openai", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "gpt-6-luna"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Evaluate(context.Background(), "", mustReq(t))
	if err != nil || !res.OK() {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if gotAuth != "Bearer k" || gotPath != "/v1/decisions" || got.Model != "gpt-6-luna" || got.Input != "run the tests" {
		t.Fatalf("request: auth=%q path=%q %+v", gotAuth, gotPath, got)
	}
	types := map[string]string{}
	for _, q := range got.Questions {
		types[q.Name] = q.Type
		if q.Name == "tool" && (len(q.Choices) != 2 || q.Choices[0].Value != "bash") {
			t.Fatalf("choices: %+v", q.Choices)
		}
		if q.Name == "sev" && (len(q.Levels) != 2 || q.Levels[1].Label != "1" || q.Levels[1].Description != "blocked") {
			t.Fatalf("levels: %+v", q.Levels)
		}
	}
	if types["shell"] != "predicate" || types["tool"] != "choice" || types["sev"] != "score" {
		t.Fatalf("question types: %v", types)
	}
	a := res.Answers
	if a["shell"].ProbabilityTrue != 0.97 || a["shell"].Confidence != 0.97 {
		t.Fatalf("predicate: %+v", a["shell"])
	}
	if a["tool"].Choice != "bash" || a["tool"].Probabilities["read"] != 0.01 || a["tool"].Confidence != 0.99 {
		t.Fatalf("choice: %+v", a["tool"])
	}
	// Zero-based position from the distribution, whatever base the wire's
	// own score uses.
	if a["sev"].Score != 0.8 || a["sev"].ScoreProbabilities[1] != 0.8 {
		t.Fatalf("score: %+v", a["sev"])
	}
	if res.Provider != "openai" || res.Model != "gpt-6-luna" {
		t.Fatalf("provider/model: %q %q", res.Provider, res.Model)
	}
}

func TestEvaluateClassifiesFailures(t *testing.T) {
	for code, want := range map[int]decision.Reason{
		400: decision.ReasonUnsupportedInput,
		429: decision.ReasonOverloaded,
		403: decision.ReasonNotConfigured,
		500: decision.ReasonProviderError,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		c, _ := New(Config{ProviderID: "openai", BaseURL: srv.URL, APIKey: "k", Model: "m"})
		res, err := c.Evaluate(context.Background(), "", mustReq(t))
		srv.Close()
		if err != nil || res.OK() || res.Reason != want {
			t.Fatalf("HTTP %d: res=%+v err=%v, want %s", code, res, err, want)
		}
		if code == 403 && c.Ready() {
			t.Fatal("a refused key must stand the client down")
		}
	}
}

func TestARefusedQuestionIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"answers":[{"type":"refusal","name":"shell"}]}`))
	}))
	defer srv.Close()
	c, _ := New(Config{ProviderID: "openai", BaseURL: srv.URL, APIKey: "k", Model: "m"})
	b, _ := decision.Boolean("Needs a shell?", "", "")
	if _, err := c.Evaluate(context.Background(), "", decision.Request{State: "s", Questions: map[string]decision.Question{"shell": b}}); err == nil {
		t.Fatal("a refusal carries no answer: it must not read as one")
	}
}

func TestNewFailsFast(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no id":    {BaseURL: "https://x/v1", APIKey: "k", Model: "m"},
		"no key":   {ProviderID: "openai", BaseURL: "https://x/v1", Model: "m"},
		"no model": {ProviderID: "openai", BaseURL: "https://x/v1", APIKey: "k"},
		"no base":  {ProviderID: "openai", APIKey: "k", Model: "m"},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New must fail", name)
		}
	}
}

// A refused client says why, in the provider's words, and until when; the
// service lists it (#484).
func TestARefusedClientSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"Free tier users do not have access to this model."}}`))
	}))
	defer srv.Close()
	c, err := New(Config{ProviderID: "vercel", BaseURL: srv.URL, APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, refused := c.Refusal(); refused {
		t.Fatal("not refused before a call")
	}
	q, _ := decision.Boolean("ok?", "", "")
	_, _ = c.Evaluate(context.Background(), "", decision.Request{State: "s", Questions: map[string]decision.Question{"a": q}})
	ref, refused := c.Refusal()
	if !refused || ref.Why != "HTTP 403: Free tier users do not have access to this model." || time.Until(ref.Until) <= 0 {
		t.Fatalf("got %+v %v", ref, refused)
	}
	svc, err := decision.NewService(func(string) string { return "vercel" }, c)
	if err != nil {
		t.Fatal(err)
	}
	refs := svc.(decision.Refusals).Refusals()
	if len(refs) != 1 || refs[0].ID != "vercel" {
		t.Fatalf("the service lists the refusal: %+v", refs)
	}
}
