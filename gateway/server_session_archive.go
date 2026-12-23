package gateway

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"memdoor/gateway/archive"
)

// handleSessionSearch is GET /sessions/search?q=…&project=…&dir=…&since=…&role=…&tools=1&limit=N
//
// `dir` is the directory the caller is asking from — the CLI's cwd, the
// window's curDir. It is what an absent `project` scopes to, so a bare
// `memdoor sessions search "flaky upload"` searches this project like the
// agent's session_search does, not every project on the machine.
//
// The same hits session_search returns to the model (renderHits), so a
// person's `memdoor sessions search` and `/search` print what the agent would
// have seen for the same query (issue #475).
func (s *Server) handleSessionSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" {
		http.Error(w, `{"error":"q parameter required"}`, http.StatusBadRequest)
		return
	}
	store := sessionArchive()
	if store == nil {
		http.Error(w, `{"error":"the session archive is not available"}`, http.StatusServiceUnavailable)
		return
	}
	search := archive.Query{
		Text:      text,
		Project:   endpointProject(q.Get("project"), q.Get("dir")),
		Session:   strings.TrimSpace(q.Get("session")),
		Role:      strings.TrimSpace(q.Get("role")),
		ToolsOnly: q.Get("tools") == "1" || q.Get("tools") == "true",
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		search.Limit = n
	}
	if s := strings.TrimSpace(q.Get("since")); s != "" {
		since, err := parseSinceTime(s)
		if err != nil {
			http.Error(w, jsonError(err.Error()), http.StatusBadRequest)
			return
		}
		search.Since = since
	}
	hits, err := store.Search(search)
	if err != nil {
		http.Error(w, jsonError(err.Error()), http.StatusInternalServerError)
		return
	}
	// Rendered for the window and the CLI exactly as the tool renders it: the
	// issue asks for the same hits, and one renderer is how that is true.
	out := struct {
		Text    string               `json:"text"`
		Count   int                  `json:"count"`
		Project string               `json:"project,omitempty"`
		FTS5    bool                 `json:"fts5"`
		Trimmed int64                `json:"trimmed_before,omitempty"`
		Records []archive.TurnRecord `json:"records"`
	}{
		Text: renderHits(hits), Count: len(hits.Records), Project: hits.Project,
		FTS5: hits.FTS5, Trimmed: hits.TrimmedBefore, Records: hits.Records,
	}
	json.NewEncoder(w).Encode(out)
}

// handleSessionForget is POST /sessions/forget {"session"|"project"|"since"|"until"}.
//
// Deletes from the archive a session, a project or a time range, and a later
// search finds none of it (issue #475). It does NOT clear the live transcript
// — `sessions clear` does that, and clears the archive too.
func (s *Server) handleSessionForget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var body struct {
		Session string `json:"session"`
		Project string `json:"project"`
		Since   string `json:"since"`
		Until   string `json:"until"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, jsonError("invalid body: "+err.Error()), http.StatusBadRequest)
		return
	}
	q := archive.Query{Session: body.Session, Project: body.Project}
	if s := strings.TrimSpace(body.Since); s != "" {
		since, err := parseSinceTime(s)
		if err != nil {
			http.Error(w, jsonError(err.Error()), http.StatusBadRequest)
			return
		}
		q.Since = since
	}
	if u := strings.TrimSpace(body.Until); u != "" {
		until, err := parseSinceTime(u)
		if err != nil {
			http.Error(w, jsonError(err.Error()), http.StatusBadRequest)
			return
		}
		q.Until = until
	}
	store := sessionArchive()
	if store == nil {
		http.Error(w, `{"error":"the session archive is not available"}`, http.StatusServiceUnavailable)
		return
	}
	n, err := store.Forget(q)
	if err != nil {
		http.Error(w, jsonError(err.Error()), http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"forgotten": n})
}

// handleSessionArchivePurge is POST /sessions/archive/purge — `sessions clear`
// clears the archive along with the live conversation.
func (s *Server) handleSessionArchivePurge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	store := sessionArchive()
	if store == nil {
		json.NewEncoder(w).Encode(map[string]any{"purged": 0})
		return
	}
	n, err := store.Purge()
	if err != nil {
		http.Error(w, jsonError(err.Error()), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"purged": n})
}

// jsonError renders one error message as the JSON body every handler returns.
func jsonError(msg string) string {
	b, err := json.Marshal(map[string]string{"error": msg})
	if err != nil {
		return `{"error":"internal"}`
	}
	return string(b)
}

// endpointProject decides which project a search over the endpoint covers,
// with the same rules the agent's tool uses (searchProject,
// session_search_tool.go): "*" or "all" is every project, a named directory
// is that one, and ABSENT is the caller's own project — never every project.
//
// The gateway is a daemon and cannot know the person's directory, so the
// caller says it: the CLI sends its cwd, the window sends curDir. With
// neither a project nor a directory the search covers every project.
func endpointProject(asked, callerDir string) string {
	switch strings.TrimSpace(asked) {
	case "*", "all":
		return ""
	case "":
		// The caller did not name one; keep it to the project it reported
		// rather than widening the search to every project on the machine.
		return strings.TrimSpace(callerDir)
	default:
		return strings.TrimSpace(asked)
	}
}
