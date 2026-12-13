package gateway

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"memdoor/gateway/logs"
	"memdoor/pkg/auth"
)

// A username nobody typed must never be the reason setup fails (onboarding
// walk, 2026-09-27: `--admin-email s@example.com` died on "username must be
// 3-30 characters"; a Mac's first run, 2026-10-20: first.last@localhost
// died on "username must be alphanumeric with hyphens or underscores").
// Setup derives it the way every sign-up does, through auth.UsernameFromEmail.
func TestSetupUsernameAlwaysValidates(t *testing.T) {
	for _, tc := range []struct{ email, want string }{
		{"first.last@localhost", "first-last"},
		{"Jane.Doe+dev@example.com", "jane-doe-dev"},
		{"stranger@example.com", "stranger"},
		{"s@example.com", "user-s"},
		{"a@b", "user-a"},
		{strings.Repeat("n", 40) + "@example.com", strings.Repeat("n", 30)},
	} {
		got := auth.UsernameFromEmail(tc.email)
		if got != tc.want {
			t.Errorf("UsernameFromEmail(%q) = %q, want %q", tc.email, got, tc.want)
		}
		if len(got) < 3 || len(got) > 30 {
			t.Errorf("UsernameFromEmail(%q) = %q, which validation refuses", tc.email, got)
		}
		for _, ch := range got {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
				t.Errorf("UsernameFromEmail(%q) = %q, which validation refuses", tc.email, got)
			}
		}
	}
}

// The first account is made on the gateway's machine alone: a request from
// the network, or one that came through a proxy, is refused before anything
// is read (the gateway listens on the network by default, 2026-10-23).
func TestSetupIsForTheGatewaysOwnMachineOnly(t *testing.T) {
	s := &Server{}
	for _, c := range []struct{ addr, real string }{{"10.0.0.5:4242", ""}, {"127.0.0.1:4242", "203.0.113.9"}} {
		req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(`{}`))
		req.RemoteAddr = c.addr
		if c.real != "" {
			req.Header.Set("X-Real-IP", c.real)
		}
		rec := httptest.NewRecorder()
		s.handleSetup(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "gateway's machine itself") {
			t.Fatalf("from %s (X-Real-IP %q): %d %s", c.addr, c.real, rec.Code, rec.Body.String())
		}
	}
	for _, addr := range []string{"127.0.0.1:4242", "[::1]:4242"} {
		req := httptest.NewRequest(http.MethodPost, "/api/setup", nil)
		req.RemoteAddr = addr
		if !fromThisMachine(req) {
			t.Fatalf("%s is this machine", addr)
		}
	}
}

// setupRegisterFake creates the account the way the auth service does: one row.
type setupRegisterFake struct {
	auth.Service
	db *sql.DB
}

func (f setupRegisterFake) Register(ctx context.Context, email, _, _, _, workspaceID string) (*auth.User, error) {
	_, err := f.db.ExecContext(ctx, `INSERT INTO users (id, email, workspace_id, role) VALUES ('human:1', ?, ?, 'member')`, email, workspaceID)
	return &auth.User{}, err
}

// A setup whose admin promote fails takes the account back: left behind, it
// made every retry answer "already initialized" on an install with no admin.
func TestSetupThatCannotPromoteLeavesNoFirstUser(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT, workspace_id TEXT, role TEXT)`,
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, slug TEXT, owner_id TEXT, language TEXT, plan TEXT, status TEXT, created_at TIMESTAMP, updated_at TIMESTAMP)`,
		`CREATE TRIGGER no_promote BEFORE UPDATE OF role ON users BEGIN SELECT RAISE(ABORT, 'no promote'); END`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{log: logs.New("test"), repoFactory: dbFactory{db: db}, authAdapter: NewAuthGatewayAdapter(setupRegisterFake{db: db})}

	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(`{"workspace_name":"Acme","email":"first@example.com","password":"long-enough"}`))
	req.RemoteAddr = "127.0.0.1:4242"
	rec := httptest.NewRecorder()
	s.handleSetup(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("a failed promote answered %d %s, want 500", rec.Code, rec.Body.String())
	}
	var users int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil || users != 0 {
		t.Fatalf("users after a failed setup = %d (%v), want 0: a retry would answer already initialized", users, err)
	}
}
