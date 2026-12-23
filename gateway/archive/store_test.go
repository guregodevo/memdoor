package archive

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"memdoor/gateway/logs"
)

func TestMain(m *testing.M) {
	_ = logs.InitGlobalLoggerDefault(false)
	os.Exit(m.Run())
}

func openTest(t *testing.T, opts Options) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "archive.sqlite"), opts)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// A record written to the archive is findable again, and a record holding a
// secret is stored without it (#475, the archive's two hard rules).
func TestAddRedactsAndSearchFinds(t *testing.T) {
	s := openTest(t, Options{})
	now := time.Now().Unix()
	_, err := s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleUser,
			Text: "how did we fix the flaky upload test"},
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleAssistant,
			Text: "The retry loop in upload_test.go: it slept before the assert. " +
				"Key used: sk-ant-abcdefghijklmnopqrstuvwx and https://x.test/?access=ghp_ABCDEFGHIJKLMNOPQRSTUVWX1234"},
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	hits, err := s.Search(Query{Text: "flaky upload retry", Project: "/proj/a"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits.Records) == 0 {
		t.Fatal("the archived turn must be findable")
	}
	for _, rec := range hits.Records {
		if contains(rec.Text, "sk-ant-abcdefghijklmnopqrstuvwx") ||
			contains(rec.Text, "ghp_ABCDEFGHIJKLMNOPQRSTUVWX1234") {
			t.Errorf("a secret was archived verbatim: %q", rec.Text)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// A tool call is one row carrying its command and, once its result lands, the
// exit status — what "which command deployed the gateway?" needs (#475).
func TestToolCallCarriesItsCommandAndExitStatus(t *testing.T) {
	s := openTest(t, Options{})
	now := time.Now().Unix()
	_, err := s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleTool, Tool: "bash",
			Command: "memdoor gateway status", ExitStatus: ExitUnknown, ToolUseID: "tu1"},
	})
	if err != nil {
		t.Fatalf("add tool: %v", err)
	}
	_, err = s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleToolResult,
			ExitStatus: 0, Text: "gateway: running on :18789", ToolUseID: "tu1"},
	})
	if err != nil {
		t.Fatalf("add result: %v", err)
	}

	hits, err := s.Search(Query{Text: "gateway", Project: "/proj/a", ToolsOnly: true})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits.Records) != 1 {
		t.Fatalf("one row per tool call, got %d records: %+v", len(hits.Records), hits.Records)
	}
	rec := hits.Records[0]
	if rec.Command != "memdoor gateway status" {
		t.Errorf("command = %q, want the call's command", rec.Command)
	}
	if rec.ExitStatus != 0 {
		t.Errorf("exit_status = %d, want the result's status", rec.ExitStatus)
	}
	if rec.Text == "" {
		t.Error("the result's output belongs on the same row")
	}
}

// One project at a time by default: a hit from another project never appears
// when a project is named (#475 acceptance).
func TestSearchIsProjectScoped(t *testing.T) {
	s := openTest(t, Options{})
	now := time.Now().Unix()
	if _, err := s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleUser, Text: "deploy the gateway with make up"},
		{Session: "s2", Project: "/proj/b", Time: now, Role: RoleUser, Text: "deploy the gateway with make up"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	hits, err := s.Search(Query{Text: "deploy gateway", Project: "/proj/a"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits.Records) != 1 || hits.Records[0].Project != "/proj/a" {
		t.Fatalf("got %d records, want only /proj/a's: %+v", len(hits.Records), hits.Records)
	}
	// No project names any project (a person searching across them).
	all, err := s.Search(Query{Text: "deploy gateway"})
	if err != nil {
		t.Fatalf("search all: %v", err)
	}
	if len(all.Records) != 2 {
		t.Fatalf("across projects: got %d, want both", len(all.Records))
	}
}

// sessions forget removes a session, a project or a time range, and a later
// search finds none of it (#475 acceptance).
func TestForgetRemovesAndSearchFindsNothing(t *testing.T) {
	s := openTest(t, Options{})
	now := time.Now().Unix()
	if _, err := s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: now, Role: RoleUser, Text: "flaky upload test fix one"},
		{Session: "s2", Project: "/proj/a", Time: now, Role: RoleUser, Text: "flaky upload test fix two"},
		{Session: "s3", Project: "/proj/b", Time: now, Role: RoleUser, Text: "flaky upload test fix three"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	n, err := s.Forget(Query{Session: "s1"})
	if err != nil || n != 1 {
		t.Fatalf("forget session: removed %d, err %v", n, err)
	}
	hits, err := s.Search(Query{Text: "flaky upload"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, rec := range hits.Records {
		if rec.Session == "s1" {
			t.Error("a forgotten session is still searchable")
		}
	}
	if _, err := s.Forget(Query{Project: "/proj/a"}); err != nil {
		t.Fatalf("forget project: %v", err)
	}
	hits, _ = s.Search(Query{Text: "flaky upload"})
	if len(hits.Records) != 1 || hits.Records[0].Session != "s3" {
		t.Fatalf("forget project left %d records: %+v", len(hits.Records), hits.Records)
	}
	// A forget with nothing to go on deletes nothing rather than everything.
	if _, err := s.Forget(Query{}); err == nil {
		t.Error("an empty forget must refuse rather than wipe the archive")
	}
}

// The window says when the size cap evicted the oldest records, instead of
// pretending the archive is complete (#475 acceptance).
func TestSizeCapEvictsOldestFirstAndSaysSo(t *testing.T) {
	s := openTest(t, Options{CapBytes: 64 << 10})
	base := time.Now().Add(-2 * time.Hour).Unix()
	for i := 0; i < 400; i++ {
		if _, err := s.Add([]TurnRecord{{
			Session: "s1", Project: "/proj/a", Time: base + int64(i*10),
			Role: RoleUser, Text: "record number " + itoa(i) + " with enough text to take space in the file",
		}}); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	n, err := s.Count()
	if err != nil {
		t.Fatal(err)
	}
	var oldest, newest int64
	if err := s.db.QueryRow(`SELECT MIN(ts), MAX(ts) FROM session_turns`).Scan(&oldest, &newest); err != nil {
		t.Fatal(err)
	}
	if n >= 400 || oldest == base {
		t.Fatalf("the cap did not evict: %d records, oldest ts %d (first was %d)", n, oldest, base)
	}
	if newest != base+int64(399*10) {
		t.Errorf("the newest record was evicted before the oldest")
	}
	hits, err := s.Search(Query{Text: "record"})
	if err != nil {
		t.Fatal(err)
	}
	if hits.TrimmedBefore == 0 {
		t.Error("the window must say records were evicted")
	}
	if hits.TrimmedBefore > hits.Records[0].Time {
		t.Errorf("a hit is older than the trim point: trim %d, hit %d", hits.TrimmedBefore, hits.Records[0].Time)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// The archive works where SQLite has no FTS5, by the LIKE fallback, as the
// memory store does (#475 acceptance).
func TestSearchWorksOnTheLikeFallback(t *testing.T) {
	s := openTest(t, Options{})
	if _, err := s.Add([]TurnRecord{
		{Session: "s1", Project: "/proj/a", Time: time.Now().Unix(), Role: RoleUser,
			Text: "the gateway deploy command is make up"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	// Stand in for a build without the module: the fallback path is the same
	// query shape the store takes when initSchema finds no FTS5.
	s.fts = false
	hits, err := s.Search(Query{Text: "deploy", Project: "/proj/a"})
	if err != nil {
		t.Fatalf("fallback search: %v", err)
	}
	if len(hits.Records) != 1 {
		t.Fatalf("the fallback must still find the record, got %d", len(hits.Records))
	}
	if hits.FTS5 {
		t.Error("the result must say the ranking came from the fallback")
	}
}

// A search and the saves that archive turns run AT THE SAME TIME: a channel's
// agent and a cron job's turn write the same archive while a person's
// `sessions search` reads it. Under -race this is the test that finds a
// search releasing its lock before its rows are read, or a trim point read
// outside the snapshot it was printed beside.
func TestSearchAndSaveRunConcurrently(t *testing.T) {
	s := openTest(t, Options{})
	var writers, readers sync.WaitGroup
	stop := make(chan struct{})

	for w := 0; w < 4; w++ {
		writers.Add(1)
		go func(w int) {
			defer writers.Done()
			for i := 0; i < 25; i++ {
				if _, err := s.Add([]TurnRecord{{
					Session: "s" + itoa(w), Project: "/proj/a", Time: time.Now().Unix(),
					Role: RoleUser, Text: "concurrent turn deploy gateway " + itoa(i),
				}}); err != nil {
					t.Errorf("add: %v", err)
					return
				}
			}
		}(w)
	}
	for r := 0; r < 4; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					// Yield between reads: a tight loop on s.mu starves the
					// writers and makes the test a scheduler exercise.
					runtime.Gosched()
					if _, err := s.Search(Query{Text: "deploy gateway", Project: "/proj/a"}); err != nil {
						t.Errorf("search: %v", err)
						return
					}
				}
			}
		}()
	}

	writers.Wait()
	close(stop)
	readers.Wait()
}
