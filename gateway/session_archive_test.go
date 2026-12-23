package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"memdoor/gateway/archive"
	"memdoor/pkg/llm"
)

func testArchive(t *testing.T) *archive.Store {
	t.Helper()
	s, err := archive.Open(filepath.Join(t.TempDir(), "archive.sqlite"), archive.Options{})
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	prev := SetSessionArchive(s)
	t.Cleanup(func() { SetSessionArchive(prev) })
	return s
}

// Every record a session's transcript writes is in the archive, including
// turns later trimmed from the transcript: a long session is trimmed, and its
// first turn is still found (#475 acceptance).
func TestArchivedBeforeTheTrimDropsIt(t *testing.T) {
	store := testArchive(t)
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "agent:archive-trim:main"
	recordSessionProject(sessionID, "/proj/trim")
	t.Cleanup(func() { archiveProjects.Delete(sessionID) })

	first := "the very first turn: how did we fix the flaky upload test"
	if err := sp.SaveMessages(sessionID, []llm.MessageParam{
		llm.NewUserMessage(llm.NewTextBlock(first)),
	}); err != nil {
		t.Fatal(err)
	}
	// Fill the transcript past the 1 MiB compaction trigger so the trim rule
	// drops the first turn from the file.
	big := strings.Repeat("x", 20000)
	for i := 0; i < 130; i++ {
		if err := sp.SaveMessages(sessionID, []llm.MessageParam{
			llm.NewAssistantMessage(llm.NewTextBlock(big)),
			llm.NewUserMessage(llm.NewTextBlock("turn " + itoaTest(i) + " " + big)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	storePath, err := sp.resolveSessionStorePath(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readAllRecordsFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), first) {
		t.Fatal("the test needs the transcript trimmed; the first turn is still in the file")
	}
	hits, err := store.Search(archive.Query{Text: "flaky upload test", Project: "/proj/trim"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Records) == 0 {
		t.Fatal("a trimmed turn must still be in the archive (#475)")
	}
	found := false
	for _, rec := range hits.Records {
		if strings.Contains(rec.Text, first) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the trimmed first turn was not archived: %+v", hits.Records)
	}
}

// A record holding a key in an environment variable and a token in a URL is
// archived without either (#475 acceptance).
func TestArchivedRecordHoldsNoSecret(t *testing.T) {
	store := testArchive(t)
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "agent:archive-secret:main"
	// Both shapes the issue names: a key in an ENV VAR assignment and a token
	// in a URL.
	line := "export OPENAI_API_KEY=sk-ant-abcdefghijklmnopqrstuvwx and " +
		"https://hooks.test/x?token=ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123"
	if err := sp.SaveMessages(sessionID, []llm.MessageParam{
		llm.NewUserMessage(llm.NewTextBlock(line)),
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := store.Search(archive.Query{Text: "hooks"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Records) == 0 {
		t.Fatal("the turn must be archived")
	}
	for _, rec := range hits.Records {
		for _, secret := range []string{"sk-ant-abcdefghijklmnopqrstuvwx", "ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123"} {
			if strings.Contains(rec.Text, secret) {
				t.Errorf("a secret reached the archive: %q", rec.Text)
			}
		}
	}
	// The env-var NAME stays (that is what makes the line searchable), the
	// value does not.
	if len(hits.Records) > 0 && !strings.Contains(hits.Records[0].Text, "OPENAI_API_KEY") {
		t.Errorf("the env var's name was dropped with its value: %q", hits.Records[0].Text)
	}
}

// One setting turns archiving off; nothing is written while it is off (#475
// acceptance).
func TestArchivingOffWritesNothing(t *testing.T) {
	store := testArchive(t)
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	sp.archiveOn = func() bool { return false }

	const sessionID = "agent:archive-off:main"
	if err := sp.SaveMessages(sessionID, []llm.MessageParam{
		llm.NewUserMessage(llm.NewTextBlock("this turn must not be archived anywhere")),
	}); err != nil {
		t.Fatal(err)
	}
	n, err := store.Count()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("archiving off still wrote %d records", n)
	}
}

// A tool call is archived with its command and exit status, so "which command
// deployed the gateway?" is answerable from the archive (#475).
func TestArchivedToolCallCarriesCommandAndStatus(t *testing.T) {
	store := testArchive(t)
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "agent:archive-tool:main"
	recordSessionProject(sessionID, "/proj/tool")
	t.Cleanup(func() { archiveProjects.Delete(sessionID) })

	if err := sp.SaveMessages(sessionID, []llm.MessageParam{
		llm.NewAssistantMessage(llm.NewToolUseBlock("call-1", `{"command":"make up"}`, "bash")),
		llm.NewUserMessage(llm.NewToolResultBlock("call-1", "gateway restarted on :18789", false)),
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := store.Search(archive.Query{Text: "make up", Project: "/proj/tool", ToolsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Records) != 1 {
		t.Fatalf("one archived tool row, got %d: %+v", len(hits.Records), hits.Records)
	}
	if hits.Records[0].Command != "make up" {
		t.Errorf("command = %q, want make up", hits.Records[0].Command)
	}
	if hits.Records[0].ExitStatus != 0 {
		t.Errorf("exit status = %d, want 0", hits.Records[0].ExitStatus)
	}
}

func itoaTest(n int) string {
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

// readAllRecordsFile is the transcript's bytes, for asserting the trim ran.
func readAllRecordsFile(path string) ([]byte, error) { return os.ReadFile(path) }
