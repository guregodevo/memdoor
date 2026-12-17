package providers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
