package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"memdoor/pkg/llm"
	"memdoor/pkg/shared"
)

func TestTheBoxIsNoProviderUntilTurnedOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(shared.BoxEnvVar, "")
	t.Setenv(shared.BoxKeyVar, "hs_test")
	if _, ok := FindProvider(shared.BoxID); ok {
		t.Fatal("the box is listed with MEMDOOR_BOX unset")
	}
}

func TestTheBoxIsAChatProviderOnMemdoorAIRouter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(shared.BoxEnvVar, "on")
	t.Setenv(shared.BoxBaseVar, "")
	t.Setenv(shared.BoxKeyVar, "")
	p, ok := FindProvider(shared.BoxID)
	if !ok {
		t.Fatal("MEMDOOR_BOX=on lists no box")
	}
	if p.API != APIChat || p.Base != "https://memdoor.ai/router/v1" || p.Connected() {
		t.Fatalf("box %+v: want chat, https://memdoor.ai/router/v1, not connected without a key", p)
	}
	t.Setenv(shared.BoxKeyVar, "hs_test")
	t.Setenv(shared.BoxBaseVar, "http://127.0.0.1:18900/v1/")
	if p, _ = FindProvider(shared.BoxID); !p.Connected() || p.Base != "http://127.0.0.1:18900/v1" {
		t.Fatalf("box %+v: want connected on the base MEMDOOR_BOX_BASE_URL names", p)
	}
}

func TestRunDoneTellsTheBoxTheRunIsOver(t *testing.T) {
	got := make(chan *http.Request, 1)
	pool := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r
	}))
	defer pool.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AI_GATEWAY_BASE_URL", "")
	t.Setenv(shared.BoxEnvVar, "on")
	t.Setenv(shared.BoxKeyVar, "hs_test")
	t.Setenv(shared.BoxBaseVar, pool.URL+"/router/v1")
	RunDone("session-1")
	select {
	case r := <-got:
		if r.URL.Path != "/router/v1/run/done" || r.URL.Query().Get("run") != "session-1" || r.Header.Get("Authorization") != "Bearer hs_test" {
			t.Fatalf("%s %s, Authorization %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no run done reached the box")
	}
}

// A setup from before the rename (MEMDOOR_SEAT, MEMDOOR_SEAT_KEY,
// MEMDOOR_SEAT_BASE_URL) still lists and connects the box; the new variables
// win when both are set.
func TestTheSeatVariablesStillWork(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, v := range []string{shared.BoxEnvVar, shared.BoxKeyVar, shared.BoxBaseVar} {
		t.Setenv(v, "")
	}
	t.Setenv("MEMDOOR_SEAT", "on")
	t.Setenv("MEMDOOR_SEAT_KEY", "hs_old")
	t.Setenv("MEMDOOR_SEAT_BASE_URL", "http://127.0.0.1:18900/v1/")
	p, ok := FindProvider(shared.BoxID)
	if !ok || !p.Connected() || p.Key != "hs_old" || p.Base != "http://127.0.0.1:18900/v1" || p.KeySource != "env MEMDOOR_SEAT_KEY" || p.Name != "Memdoor box" {
		t.Fatalf("box from the seat variables: %+v, listed %v", p, ok)
	}
	t.Setenv(shared.BoxKeyVar, "hs_new")
	t.Setenv(shared.BoxBaseVar, "https://memdoor.ai/router/v1")
	if p, _ = FindProvider(shared.BoxID); p.Key != "hs_new" || p.Base != "https://memdoor.ai/router/v1" || p.KeySource != "env MEMDOOR_BOX_KEY" {
		t.Fatalf("the box variables do not win: %+v", p)
	}
	t.Setenv(shared.BoxEnvVar, "off")
	if _, ok := FindProvider(shared.BoxID); ok {
		t.Fatal("MEMDOOR_BOX=off does not win over MEMDOOR_SEAT=on")
	}
}

// A CALL TO THE BOX NAMES ITS MODEL IN A HEADER, so that its gateway
// redirects it without parsing the prompt (gpudoor#67). The box it is
// redirected to gets the same body and neither the key nor the header, and
// another provider is never sent the header.
func TestACallToTheBoxNamesItsModelInAHeader(t *testing.T) {
	clearProviderEnv(t)
	type seen struct{ model, auth, body string }
	record := func(into *[]seen, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*into = append(*into, seen{r.Header.Get("X-Memdoor-Model"), r.Header.Get("Authorization"), string(b)})
	}
	var asked, served []seen
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(&served, r)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"choices":[{"index":0,"delta":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer box.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(&asked, r)
		// The box is on another host name than the gateway, as a GPU host is.
		http.Redirect(w, r, strings.Replace(box.URL, "127.0.0.1", "localhost", 1)+"/v1/chat/completions?grant=g", http.StatusTemporaryRedirect)
	}))
	defer gateway.Close()
	for _, tc := range []struct{ id, model string }{{shared.BoxID, "M"}, {"corp", ""}} {
		asked, served = nil, nil
		p := Provider{ID: tc.id, API: APIChat, Base: gateway.URL + "/v1", Key: "hs_test"}
		if _, err := p.Client(context.Background(), "M").Messages().New(context.Background(), llm.MessageNewParams{
			MaxTokens: 16,
			Messages:  []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hello"))},
		}); err != nil {
			t.Fatalf("%s: %v", tc.id, err)
		}
		if len(asked) != 1 || asked[0].model != tc.model || asked[0].auth != "Bearer hs_test" {
			t.Errorf("%s: the gateway saw %+v, want model header %q", tc.id, asked, tc.model)
		}
		if len(served) != 1 || served[0].model != "" || served[0].auth != "" || !strings.Contains(served[0].body, "hello") {
			t.Errorf("%s: the box saw %+v", tc.id, served)
		}
	}
}
