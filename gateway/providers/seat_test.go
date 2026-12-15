package providers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"memdoor/pkg/shared"
)

func TestTheSeatIsNoProviderUntilTurnedOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(shared.SeatEnvVar, "")
	t.Setenv(shared.SeatKeyVar, "hs_test")
	if _, ok := FindProvider(shared.SeatID); ok {
		t.Fatal("the seat is listed with MEMDOOR_SEAT unset")
	}
}

func TestTheSeatIsAChatProviderOnMemdoorAIRouter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(shared.SeatEnvVar, "on")
	t.Setenv(shared.SeatBaseVar, "")
	t.Setenv(shared.SeatKeyVar, "")
	p, ok := FindProvider(shared.SeatID)
	if !ok {
		t.Fatal("MEMDOOR_SEAT=on lists no seat")
	}
	if p.API != APIChat || p.Base != "https://memdoor.ai/router/v1" || p.Connected() {
		t.Fatalf("seat %+v: want chat, https://memdoor.ai/router/v1, not connected without a key", p)
	}
	t.Setenv(shared.SeatKeyVar, "hs_test")
	t.Setenv(shared.SeatBaseVar, "http://127.0.0.1:18900/v1/")
	if p, _ = FindProvider(shared.SeatID); !p.Connected() || p.Base != "http://127.0.0.1:18900/v1" {
		t.Fatalf("seat %+v: want connected on the base MEMDOOR_SEAT_BASE_URL names", p)
	}
}

func TestRunDoneTellsTheSeatTheRunIsOver(t *testing.T) {
	got := make(chan *http.Request, 1)
	pool := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r
	}))
	defer pool.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AI_GATEWAY_BASE_URL", "")
	t.Setenv(shared.SeatEnvVar, "on")
	t.Setenv(shared.SeatKeyVar, "hs_test")
	t.Setenv(shared.SeatBaseVar, pool.URL+"/router/v1")
	RunDone("session-1")
	select {
	case r := <-got:
		if r.URL.Path != "/router/v1/run/done" || r.URL.Query().Get("run") != "session-1" || r.Header.Get("Authorization") != "Bearer hs_test" {
			t.Fatalf("%s %s, Authorization %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no run done reached the seat")
	}
}
