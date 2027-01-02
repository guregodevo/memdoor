package gateway

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"memdoor/pkg/authorization"
	"memdoor/pkg/repository/sqlite"
)

func TestDeleteWorkspaceRemovesDependentDataWithoutForeignKeys(t *testing.T) {
	rf, err := sqlite.NewSQLiteFactory(filepath.Join(t.TempDir(), "workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rf.Close() })
	db := rf.DB().(*sql.DB)
	var foreignKeys int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil || foreignKeys != 0 {
		t.Fatalf("expected production database with foreign keys disabled: %d, %v", foreignKeys, err)
	}

	for _, row := range []struct{ ws, slug, channel, buddy, unique string }{
		{"ws-a", "delete-me", "channel-a", "buddy-a", "unique-a"},
		{"ws-b", "keep-me", "channel-b", "buddy-b", "unique-b"},
	} {
		for _, stmt := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO workspaces (id, name, slug) VALUES (?, ?, ?)`, []any{row.ws, row.slug, row.slug}},
			{`INSERT INTO channels (id, workspace_id, name) VALUES (?, ?, 'general')`, []any{row.channel, row.ws}},
			{`INSERT INTO buddies (id, workspace_id, name, created_by) VALUES (?, ?, 'chief', 'system')`, []any{row.buddy, row.ws}},
			{`INSERT INTO buddies (id, workspace_id, name, created_by) VALUES (?, ?, ?, 'system')`, []any{row.unique, row.ws, "name-" + row.unique}},
			{`INSERT INTO messages (channel_id, author_id, content_text) VALUES (?, 'system', 'text')`, []any{row.channel}},
			{`INSERT INTO files (id, channel_id, uploader_id, filename, size_bytes, storage_path) VALUES (?, ?, 'system', 'file', 1, 'file')`, []any{row.channel, row.channel}},
			{`INSERT INTO file_data (id, data) VALUES (?, x'01')`, []any{row.channel}},
			{`INSERT INTO agent_turns (turn_id, channel_id, agent_id, state, dispatched_at) VALUES (?, ?, 'chief', 'done', 1)`, []any{row.channel, row.channel}},
			{`INSERT INTO agent_secrets (id, agent_id, name, value, created_by) VALUES (?, ?, 'key', 'secret', 'system')`, []any{row.buddy, row.buddy}},
			{`INSERT INTO agent_memories (id, agent_id, content, created_at, updated_at) VALUES (?, ?, 'private', 1, 1)`, []any{row.buddy, row.buddy}},
			{`INSERT INTO agent_memories (id, agent_id, content, created_at, updated_at) VALUES (?, ?, 'private', 1, 1)`, []any{"legacy-" + row.unique, "name-" + row.unique}},
		} {
			if _, err := db.Exec(stmt.query, stmt.args...); err != nil {
				t.Fatalf("seed %s: %v", stmt.query, err)
			}
		}
	}
	// Legacy name-keyed memory is shared by both workspaces and cannot be
	// attributed to the deleted one without deleting the survivor's data.
	if _, err := db.Exec(`INSERT INTO agent_memories (id, agent_id, content, created_at, updated_at) VALUES ('shared', 'chief', 'shared', 1, 1)`); err != nil {
		t.Fatal(err)
	}

	s := &Server{repoFactory: rf}
	req := httptest.NewRequest(http.MethodDelete, "/api/workspaces/delete-me", nil)
	req = req.WithContext(authorization.WithActorID(req.Context(), "system:internal"))
	w := httptest.NewRecorder()
	s.handleDeleteWorkspace(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("delete returned %d: %s", w.Code, w.Body.String())
	}

	for _, table := range []string{"workspaces", "channels", "messages", "files", "file_data", "agent_turns", "agent_secrets", "agent_memories", "buddies"} {
		column := "id"
		if table == "messages" || table == "agent_turns" {
			column = "channel_id"
		}
		removed, kept := "channel-a", "channel-b"
		switch table {
		case "workspaces":
			removed, kept = "ws-a", "ws-b"
		case "buddies", "agent_secrets", "agent_memories":
			removed, kept = "buddy-a", "buddy-b"
		}
		for _, check := range []struct {
			id   string
			want int
		}{{removed, 0}, {kept, 1}} {
			var got int
			if err := db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE `+column+` = ?`, check.id).Scan(&got); err != nil || got != check.want {
				t.Errorf("%s %s: got %d, want %d (error %v)", table, check.id, got, check.want, err)
			}
		}
	}
	for _, check := range []struct {
		id   string
		want int
	}{{"legacy-unique-a", 0}, {"legacy-unique-b", 1}, {"shared", 1}} {
		var got int
		if err := db.QueryRow(`SELECT COUNT(*) FROM agent_memories WHERE id = ?`, check.id).Scan(&got); err != nil || got != check.want {
			t.Errorf("agent memory %s: got %d, want %d (error %v)", check.id, got, check.want, err)
		}
	}
}
