package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"memdoor/internal/testenv"
)

// A conversation recorded in a workspace that is no longer the account's:
// the window used to open on a socket the gateway refused, with advice about
// a -w nobody typed. One the account can still read opens in its own
// workspace; one the gateway no longer has is an error naming both.
func TestResumeWorkspace(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv(envWorkspaceVar, "")
	gone := true
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth/whoami":
			_, _ = w.Write([]byte(`{"user":{"email":"a@b","workspace_id":"uuid-1"},"workspace_slug":"mine"}`))
		case strings.HasPrefix(r.URL.Path, "/api/channels/") && !gone:
			_, _ = w.Write([]byte(`{"messages":[]}`))
		default:
			http.Error(w, `{"error":"channel not found"}`, http.StatusNotFound)
		}
	}))
	defer gw.Close()
	saved := gatewayAddr
	t.Cleanup(func() { gatewayAddr = saved })
	gatewayAddr = gw.URL

	for _, ws := range []string{"mine", "uuid-1"} {
		if got, err := resumeWorkspace(NewClient(), ws, "1615f2c0-aaaa"); err != nil || got != ws {
			t.Fatalf("%q is the account's: got %q, %v", ws, got, err)
		}
	}

	_, err := resumeWorkspace(NewClient(), "removed", "1615f2c0-aaaa")
	if err == nil {
		t.Fatal("a conversation the gateway no longer has resumed")
	}
	for _, want := range []string{"1615f2c0", `"removed"`, `"mine"`, "no longer has it"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not say %s", err, want)
		}
	}

	gone = false
	if got, err := resumeWorkspace(NewClient(), "removed", "1615f2c0-aaaa"); err != nil || got != "mine" {
		t.Fatalf("a readable conversation: got %q, %v; want the account's workspace", got, err)
	}
}
