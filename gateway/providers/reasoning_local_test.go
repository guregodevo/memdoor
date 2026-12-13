package providers

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"memdoor/pkg/llm"
	sharedctx "memdoor/pkg/shared/context"
)

// reasoningEffortServer is oaiClient's transport: it keeps the request's body
// and answers with one streamed token.
type reasoningEffortServer struct{ body string }

func (s *reasoningEffortServer) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	s.body = string(b)
	stream := "data: " + `{"choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(stream)), Request: r}, nil
}

// effortAsk is the context a turn carries: the effort, and whether the person
// or the step named it rather than the turn picking it.
func effortAsk(effort string, named bool) context.Context {
	ctx := context.WithValue(context.Background(), sharedctx.EffortKey, effort)
	return context.WithValue(ctx, sharedctx.EffortNamedKey, named)
}

// The effort a person or a step named reaches a local runtime, and one the
// turn picked for itself does not: a model with no thinking mode refuses an
// effort it is sent, and the runtime's default then answers (memdoor#412).
func TestANamedEffortReachesALocalRuntime(t *testing.T) {
	cases := []struct {
		effort string
		named  bool
		want   string
	}{
		{"off", true, `"reasoning_effort":"none"`},
		{"off", false, `"reasoning_effort":"none"`}, // off is never the turn's own pick
		{"low", true, `"reasoning_effort":"low"`},
		{"high", true, `"reasoning_effort":"high"`},
		{"minimal", true, `"reasoning_effort":"minimal"`},
		{"high", false, ""},
		{"medium", false, ""},
		{"", false, ""},
	}
	for _, c := range cases {
		srv := &reasoningEffortServer{}
		client := &oaiClient{
			baseURL:      "http://runtime.invalid/v1",
			httpClient:   &http.Client{Transport: srv},
			model:        "Inkling-2-Mini-4bit",
			keyless:      true,
			effortToHost: true,
		}
		if _, err := client.Messages().New(effortAsk(c.effort, c.named),
			llm.MessageNewParams{MaxTokens: 8, Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}}); err != nil {
			t.Fatalf("%s named=%v: %v", c.effort, c.named, err)
		}
		if c.want == "" {
			if strings.Contains(srv.body, "reasoning_effort") {
				t.Errorf("effort %q named=%v is not the person's or the step's, and none may go: %s", c.effort, c.named, srv.body)
			}
			continue
		}
		if !strings.Contains(srv.body, c.want) {
			t.Errorf("effort %q named=%v did not send %s: %s", c.effort, c.named, c.want, srv.body)
		}
	}
}

// The company gateway on the chat shape stands in front of a runtime that
// reads the field: the same effort goes to it (memdoor#412).
func TestANamedEffortReachesTheCompanyGatewayOnTheChatShape(t *testing.T) {
	re := RemoteEngine{Name: VendorEngineName, Vendor: VendorGatewayChat, Endpoint: "http://gateway.invalid/v1", APIKey: "unused", Model: "Inkling-2-Mini-4bit"}
	c, isChat := newVendorClient(context.Background(), &re, re.Model).(*oaiClient)
	if !isChat || !c.effortToHost {
		t.Fatalf("the gateway on the chat shape reads reasoning_effort: %+v %v", c, isChat)
	}
	// A hosted vendor's own host does not: nothing but the shape it knows.
	re.Vendor = VendorEURouter
	if c, _ := newVendorClient(context.Background(), &re, re.Model).(*oaiClient); c.effortToHost {
		t.Fatalf("EUrouter is not told an effort: %+v", c)
	}
}

// refusingThinkingServer is a local runtime whose model has no thinking mode:
// it refuses reasoning_effort the way Ollama does and records each body.
type refusingThinkingServer struct{ bodies []string }

func (s *refusingThinkingServer) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	s.bodies = append(s.bodies, string(b))
	if strings.Contains(string(b), "reasoning_effort") {
		return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"\"m\" does not support thinking"}}`)), Request: r}, nil
	}
	stream := "data: " + `{"choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(stream)), Request: r}, nil
}

// A named effort sent to a model with no thinking mode is refused once; the
// request is asked again without it, and that model is sent no effort after.
func TestANamedEffortIsDroppedForAModelWithNoThinkingMode(t *testing.T) {
	srv := &refusingThinkingServer{}
	client := &oaiClient{
		baseURL:      "http://runtime-no-think.invalid/v1",
		httpClient:   &http.Client{Transport: srv},
		model:        "no-think-model",
		keyless:      true,
		effortToHost: true,
	}
	params := llm.MessageNewParams{MaxTokens: 8, Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}}
	t.Cleanup(func() { noThinkingModels.Delete(thinkingModelKey{client.baseURL, client.model}) })
	for i := 0; i < 2; i++ {
		if _, err := client.Messages().New(effortAsk("high", true), params); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if len(srv.bodies) != 3 {
		t.Fatalf("want 3 requests (refused, asked again, then no effort sent), got %d: %v", len(srv.bodies), srv.bodies)
	}
	if !strings.Contains(srv.bodies[0], `"reasoning_effort":"high"`) {
		t.Errorf("the first request did not name the effort: %s", srv.bodies[0])
	}
	for _, b := range srv.bodies[1:] {
		if strings.Contains(b, "reasoning_effort") {
			t.Errorf("a model with no thinking mode was sent an effort after it refused one: %s", b)
		}
	}
}

// A remembered refusal expires: runtimes get updated and models pulled, so
// a model that later gains a thinking mode is tried with an effort again
// instead of never.
func TestANoThinkingMarkExpires(t *testing.T) {
	const base, model = "http://runtime-expiry.invalid/v1", "m"
	key := thinkingModelKey{base, model}
	t.Cleanup(func() { noThinkingModels.Delete(key) })

	markNoThinking(base, model)
	if !noThinking(base, model) {
		t.Fatal("a just-marked model does not read as no-thinking")
	}
	noThinkingModels.Store(key, time.Now().Add(-time.Minute))
	if noThinking(base, model) {
		t.Fatal("an expired no-thinking mark still suppresses the effort")
	}
}

func TestRefusesThinkingChecksTheErrorMessage(t *testing.T) {
	for body, want := range map[string]bool{
		`{"error":{"message":"m2 does not support thinking"}}`:        true,
		`{"error":"m2 does not support thinking."}`:                   true,
		`{"error":"bad request","input":"does not support thinking"}`: false,
	} {
		if got := refusesThinking([]byte(body)); got != want {
			t.Errorf("refusesThinking(%s) = %v, want %v", body, got, want)
		}
	}
}
