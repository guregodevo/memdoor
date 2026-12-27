package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"memdoor/pkg/domain"
)

func TestConversationNamesOfOneSecondDifferAndAreValid(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		n := newConversationName("tui-coder")
		if seen[n] {
			t.Fatalf("%s was given twice", n)
		}
		seen[n] = true
		if err := (&domain.Channel{Name: n}).Validate(); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
}

// The gateway refuses a name that is taken, and the runner falls back to
// general: runs started together must not meet there.
func TestRunsStartedTogetherGetTheirOwnConversation(t *testing.T) {
	taken := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/channels" && r.Method == http.MethodPost:
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			if taken[body.Name] {
				http.Error(w, "Failed to create channel", http.StatusInternalServerError)
				return
			}
			taken[body.Name] = true
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "id-of-" + body.Name})
		case r.URL.Path == "/api/channels":
			_ = json.NewEncoder(w).Encode(map[string]any{"channels": []map[string]string{{"id": "the-shared-one", "name": "general"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	runner := &gatewayRunner{c: &Client{BaseURL: srv.URL, HTTPClient: http.DefaultClient}}
	for range 5 {
		id, err := runner.NewConversation(context.Background(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if id == "the-shared-one" {
			t.Fatal("a run started with others fell back to general")
		}
	}
}
