package gateway

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestStatusAnswersWithTheVersion(t *testing.T) {
	rec := httptest.NewRecorder()
	(&Server{}).handleStatus(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != "ok" {
		t.Fatalf("body %q", rec.Body.String())
	}
	if _, ok := body["version"]; !ok {
		t.Fatal("the version is part of the answer")
	}
	if _, ok := body["login_session_lost"].(bool); !ok {
		t.Fatal("whether the login session is lost is part of the answer")
	}
	if pid, _ := body["pid"].(float64); int(pid) != os.Getpid() {
		t.Fatalf("the pid tells a gateway Memdoor started from one run by hand: %v", body["pid"])
	}
}

// The route needs no token: only this machine is told what is running.
func TestStatusTellsOnlyThisMachineWhatIsRunning(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:5000": true, "192.168.1.10:5000": true, "192.168.1.20:5000": false} {
		req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.168.1.10"), Port: 18789}))
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		(&Server{}).handleStatus(rec, req)
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if _, got := body["active_turns"]; got != want {
			t.Errorf("%s: active_turns present = %v, want %v", addr, got, want)
		}
	}
}
