package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"memdoor/gateway/archive"
	"memdoor/pkg/llm"
	sharedctx "memdoor/pkg/shared/context"
	"memdoor/tools"
)

// `memdoor sessions search` decodes the payload into its own struct; the
// field is "text" (the same render the agent's session_search returns) and
// "count". A drift would print a blank line with no error anywhere.
func TestSessionSearchPayloadMatchesCLIContract(t *testing.T) {
	store := testArchive(t)
	now := recordingTime()
	if _, err := store.Add([]archive.TurnRecord{
		{Session: "agent:coder:main", Project: "/proj/a", Time: now, Role: archive.RoleUser,
			Text: "how did we fix the flaky upload test last month"},
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleSessionSearch(rec, httptest.NewRequest("GET",
		"/sessions/search?q=flaky+upload&project="+strings.ReplaceAll("/proj/a", "/", "%2F"), nil))
	if rec.Code != 200 {
		t.Fatalf("GET /sessions/search = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var cli struct {
		Text  string `json:"text"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cli); err != nil {
		t.Fatalf("CLI cannot decode the payload: %v\n%s", err, rec.Body.String())
	}
	if cli.Count != 1 {
		t.Fatalf("count=%d, want 1: %s", cli.Count, rec.Body.String())
	}
	if cli.Text == "" {
		t.Fatal("text is empty — the CLI would print nothing")
	}
}

// The tool's answer and the HTTP endpoint's text are THE SAME renderer: the
// issue asks that `memdoor sessions search` and `/search` print the same hits
// as the tool for the same query (#475 acceptance).
func TestSessionSearchToolAndEndpointAgree(t *testing.T) {
	store := testArchive(t)
	if _, err := store.Add([]archive.TurnRecord{
		{Session: "agent:coder:main", Project: "/proj/a", Time: recordingTime(), Role: archive.RoleTool,
			Tool: "bash", Command: "make up", ExitStatus: 0, Text: "gateway restarted"},
	}); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"query": "make up", "projects": "/proj/a"})
	toolOut, err := sessionSearch(in, "/proj/a")
	if err != nil {
		t.Fatalf("tool: %v", err)
	}
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleSessionSearch(rec, httptest.NewRequest("GET",
		"/sessions/search?q=make+up&project=%2Fproj%2Fa", nil))
	if rec.Code != 200 {
		t.Fatalf("endpoint: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Text != toolOut {
		t.Errorf("endpoint text differs from the tool's for the same query:\nendpoint:\n%s\ntool:\n%s",
			body.Text, toolOut)
	}
}

// By default the tool searches THIS turn's project only: a hit in another
// project never reaches the model unless it is asked for across projects
// (#475 acceptance).
func TestSessionSearchToolIsProjectScopedByDefault(t *testing.T) {
	store := testArchive(t)
	if _, err := store.Add([]archive.TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: recordingTime(), Role: archive.RoleUser,
			Text: "deploy the gateway with make up"},
		{Session: "s2", Project: "/proj/b", Time: recordingTime(), Role: archive.RoleUser,
			Text: "deploy the gateway with make up"},
	}); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"query": "deploy gateway"})
	out, err := sessionSearch(in, "/proj/a")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "s2") {
		t.Errorf("a hit from another project reached the model:\n%s", out)
	}
	if !strings.Contains(out, "/proj/a") {
		t.Errorf("the turn's own project is not in the answer:\n%s", out)
	}
	// "*" is a person asking across projects.
	inAll, _ := json.Marshal(map[string]any{"query": "deploy gateway", "project": "*"})
	all, err := sessionSearch(inAll, "/proj/a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(all, "s2") {
		t.Errorf("\"*\" must search every project:\n%s", all)
	}
}

// Unset, the tool follows the decision model: on with one, off without. The
// variable and the setting win either way (#479).
func TestSessionSearchToolIsOffUntilTurnedOn(t *testing.T) {
	testArchive(t)
	ar := &AgentRuntime{}
	ct := context.WithValue(context.Background(), sharedctx.BuddyToolsKey, []string{"session_search"})
	tools.SetDecisionService(nil)
	if def := ar.turnSessionSearchTool(ct); def != nil {
		t.Error("session_search is submitted with the setting unset and no decision model")
	}
	t.Setenv("MEMDOOR_SESSION_SEARCH", "on")
	if def := ar.turnSessionSearchTool(ct); def == nil {
		t.Error("session_search must be submitted when turned on")
	}
	// With a decision model it is on unless turned off (#479).
	t.Setenv("MEMDOOR_SESSION_SEARCH", "")
	tools.SetDecisionService(hitJudge{})
	t.Cleanup(func() { tools.SetDecisionService(nil) })
	if def := ar.turnSessionSearchTool(ct); def == nil {
		t.Error("session_search is on by default when a decision model is available")
	}
	t.Setenv("MEMDOOR_SESSION_SEARCH", "off")
	if def := ar.turnSessionSearchTool(ct); def != nil {
		t.Error("off turns it off with a decision model too")
	}
}

// recordingTime is a fixed recent instant for a record's timestamp.
func recordingTime() int64 { return 1_800_000_000 }

// A bare endpoint search is scoped to the caller's directory, the way the
// agent's session_search is scoped to its turn's project: without this
// `memdoor sessions search "deploy"` answered from every project on the
// machine while the tool would have answered from one (#475: "the same hits").
func TestSessionSearchEndpointIsScopedToTheCallersDirectory(t *testing.T) {
	store := testArchive(t)
	if _, err := store.Add([]archive.TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: recordingTime(), Role: archive.RoleUser,
			Text: "deploy the gateway with make up"},
		{Session: "s2", Project: "/proj/b", Time: recordingTime(), Role: archive.RoleUser,
			Text: "deploy the gateway with make up"},
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	// `dir` is the directory the CLI was run from; no `project` is named.
	rec := httptest.NewRecorder()
	s.handleSessionSearch(rec, httptest.NewRequest("GET",
		"/sessions/search?q=deploy+gateway&dir=%2Fproj%2Fa", nil))
	if rec.Code != 200 {
		t.Fatalf("endpoint: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Text  string `json:"text"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body.Text, "s2") {
		t.Errorf("a bare search reached another project's turns:\n%s", body.Text)
	}
	if body.Count != 1 {
		t.Errorf("count=%d, want only /proj/a's: %s", body.Count, body.Text)
	}
	// `all` (and `*`) is the person asking across projects.
	for _, all := range []string{"all", "*"} {
		recAll := httptest.NewRecorder()
		s.handleSessionSearch(recAll, httptest.NewRequest("GET",
			"/sessions/search?q=deploy+gateway&project="+all, nil))
		var across struct {
			Count int `json:"count"`
		}
		_ = json.Unmarshal(recAll.Body.Bytes(), &across)
		if across.Count != 2 {
			t.Errorf("project=%q: count=%d, want both projects", all, across.Count)
		}
	}
}

// A workspace setting saying session_archive=off stops the SAVE path, not
// just the tool: turns written while it is off are not archived (the setting
// the PR description names; session_archive.go archiveSettingOn).
func TestSessionArchiveSettingReachesTheSavePath(t *testing.T) {
	store := testArchive(t)
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	// The runtime wires its settings reader into the persistence it owns.
	ar := &AgentRuntime{persistence: sp}
	ar.SetWorkspaceSettingReader(func(key string) string {
		if key == settingSessionArchive {
			return "off"
		}
		return ""
	})
	if sp.ArchiveOn() {
		t.Fatal("session_archive=off still archives: the setting never reached the save path")
	}
	if err := sp.SaveMessages("agent:archive-setting:main", []llm.MessageParam{
		llm.NewUserMessage(llm.NewTextBlock("this must not be archived")),
	}); err != nil {
		t.Fatal(err)
	}
	n, err := store.Count()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("session_archive=off wrote %d records", n)
	}
	// Turned back on, the same save archives again.
	ar.SetWorkspaceSettingReader(func(key string) string {
		if key == settingSessionArchive {
			return "on"
		}
		return ""
	})
	if err := sp.SaveMessages("agent:archive-setting:main", []llm.MessageParam{
		llm.NewUserMessage(llm.NewTextBlock("this one is archived")),
	}); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.Count(); n == 0 {
		t.Fatal("session_archive=on wrote nothing")
	}
}

// Clipping cuts on rune boundaries: a tool result or a hit holds UTF-8, and
// a byte cut leaves a torn rune at each end — mojibake in the model's context.
func TestClipDoesNotTearRunes(t *testing.T) {
	// Three-byte runes, so any byte-wise cut at an even offset lands inside one.
	s := strings.Repeat("日本語", 400)
	for name, got := range map[string]string{
		"archive": clipForArchive(s),
		"search":  clipForSearch(s, 300),
	} {
		if !utf8.ValidString(got) {
			t.Errorf("%s clip produced invalid UTF-8: %q", name, got[:80])
		}
	}
	// utf8ClipTail is the tail of the same string, likewise whole.
	if tail := utf8ClipTail(s, 7); !utf8.ValidString(tail) {
		t.Errorf("utf8ClipTail produced invalid UTF-8: %q", tail)
	}
	if head := utf8ClipHead(s, 7); !utf8.ValidString(head) {
		t.Errorf("utf8ClipHead produced invalid UTF-8: %q", head)
	}
}

// The archive's two settings are read by the gateway, so the settings PUT
// must take them: unwritable, "one setting turns archiving off" was only the
// environment variable (found driving the window, 2026-12-24).
func TestSessionArchiveSettingsAreWritable(t *testing.T) {
	for _, k := range []string{settingSessionArchive, settingSessionSearch} {
		if !globalSettingKeys[k] {
			t.Errorf("%q is read by the gateway and cannot be written", k)
		}
	}
}

// An archive with no record says so once; a miss in an archive that holds
// records still offers other words (#479).
func TestSessionSearchSaysTheArchiveIsEmpty(t *testing.T) {
	store := testArchive(t)
	in, _ := json.Marshal(map[string]any{"query": "deploy gateway"})
	out, err := sessionSearch(in, "/proj/a")
	if err != nil {
		t.Fatal(err)
	}
	if out != sessionArchiveEmpty {
		t.Errorf("an empty archive: %q", out)
	}
	if _, err := store.Add([]archive.TurnRecord{{Session: "s1", Project: "/proj/a", Time: recordingTime(),
		Role: archive.RoleUser, Text: "rotate the signing key"}}); err != nil {
		t.Fatal(err)
	}
	out, err = sessionSearch(in, "/proj/a")
	if err != nil {
		t.Fatal(err)
	}
	if out == sessionArchiveEmpty || !strings.Contains(out, "No matching turns") {
		t.Errorf("a miss in an archive with records: %q", out)
	}
}
