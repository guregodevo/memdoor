package gateway

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"memdoor/gateway/archive"
	"memdoor/gateway/logs"
	"memdoor/pkg/llm"
	"memdoor/pkg/shared"
)

// Archiving: every record a transcript writes is also appended to the
// archive, BEFORE the trim rule can drop it (issue #475). The live transcript
// keeps its bound; the archive keeps the history.
//
// Local only, redacted at the write (gateway/archive), and off with one
// setting: MEMDOOR_SESSION_ARCHIVE=off, or the workspace setting
// session_archive. `memdoor sessions forget` deletes from it.
const (
	// settingSessionArchive turns archiving off when it reads "off" (or 0,
	// false, no — the same spellings tool routing takes).
	settingSessionArchive = "session_archive"

	// envSessionArchive turns it off for a machine or a run, which is what a
	// test and a shared box need.
	envSessionArchive = "MEMDOOR_SESSION_ARCHIVE"

	// archiveToolResultMax bounds the output stored for one tool result: the
	// archive is a place to look things up, not a second copy of every byte a
	// build printed. The live transcript's own bound is larger.
	archiveToolResultMax = 2000
)

// archiveDefaultCap is the store's size ceiling when nothing is configured.
const archiveDefaultCap = archive.DefaultCapBytes

// archiveSettingOn reads the archiving switch. EMPTY MEANS ON: a fresh
// workspace has no settings row, and the archive is the feature.
func archiveSettingOn(read func(key string) string) bool {
	if v := os.Getenv(envSessionArchive); v != "" {
		return switchOn(v)
	}
	if read == nil {
		return true
	}
	return switchOn(read(settingSessionArchive))
}

// switchOn is off for the spellings the rest of the gateway takes for off
// (tool_routing.go toolRoutingOn).
func switchOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// archivePath is where the archive lives: under the person's own memdoor
// directory, beside the logs and the memory stores.
func archivePath() string { return shared.MemdoorHome("data", "sessions-archive.sqlite") }

// archiveStore is the process's archive, opened once and shared: one SQLite
// handle for every session's saves.
//
// A sync.Once, not a hand-rolled memo: saves run concurrently (a channel's
// agent and a cron job's turn write the same archive), so the open has to
// happen once under a lock rather than racing on the two variables.
var archiveShared struct {
	once  sync.Once
	store *archive.Store
	err   error
}

// sharedArchive is the process-wide store, opened on first use. NOT called
// while archiveMu is held.
func sharedArchive() *archive.Store {
	archiveShared.once.Do(func() {
		archiveShared.store, archiveShared.err =
			archive.Open(archivePath(), archive.Options{CapBytes: archiveDefaultCap})
	})
	if archiveShared.err != nil {
		logs.New("Archive").Warn("session archive is unavailable; turns are not archived",
			slog.String("error", archiveShared.err.Error()))
		return nil
	}
	return archiveShared.store
}

// archiveMu guards archiveOverride alone: a test (or the gateway) swaps the
// store while a save may be reading it.
var archiveMu sync.RWMutex

// archiveOverride, when set, replaces the shared store: a test's archive in a
// temp file rather than the person's ~/.memdoor.
var archiveOverride *archive.Store

// SetSessionArchive installs an archive store (a test's own, or one the
// gateway opened) and returns the previous one. nil turns archiving off.
func SetSessionArchive(s *archive.Store) *archive.Store {
	archiveMu.Lock()
	defer archiveMu.Unlock()
	prev := archiveOverride
	archiveOverride = s
	return prev
}

// sessionArchive is the store a save writes to, nil when there is none.
func sessionArchive() *archive.Store {
	archiveMu.RLock()
	override := archiveOverride
	archiveMu.RUnlock()
	if override != nil {
		return override
	}
	return sharedArchive()
}

// ArchiveOn reports whether this process archives turns: the switch, and a
// store to write to. A save consults it so that turning it off writes
// nothing at all.
func (sp *SessionPersistence) ArchiveOn() bool {
	if sp != nil && sp.archiveOn != nil {
		return sp.archiveOn()
	}
	return archiveSettingOn(nil)
}

// archiveRecords appends recs to the archive, redacted, in order. A failure
// is logged and swallowed: the transcript is the conversation and must still
// be written — the archive is a second copy, never a dependency of the first.
func (sp *SessionPersistence) archiveRecords(sessionID string, recs []MessageRecord) {
	if len(recs) == 0 || !sp.ArchiveOn() {
		return
	}
	store := sessionArchive()
	if store == nil {
		return
	}
	project := sp.archiveProject(sessionID)
	out := make([]archive.TurnRecord, 0, len(recs))
	for _, rec := range recs {
		out = append(out, archiveRecordsOf(sessionID, project, rec)...)
	}
	if len(out) == 0 {
		return
	}
	if _, err := store.Add(out); err != nil {
		sp.log.Warn("could not archive turns; the transcript is unaffected",
			slog.String("session", sessionID), slog.String("error", err.Error()))
	}
}

// archiveProject is the working directory a session's records belong to: the
// project the turn ran in. A session that never named one archives under "" —
// findable when a search names no project, invisible to a project's own
// search, which is the safe direction.
func (sp *SessionPersistence) archiveProject(sessionID string) string {
	if sp.projectOf != nil {
		if p := sp.projectOf(sessionID); p != "" {
			return p
		}
	}
	return sessionProject(sessionID)
}

// archiveRecordsOf turns one transcript record into the archive rows it
// stands for: a person's request, the model's answer, a tool CALL (with its
// command), or a tool RESULT (with its exit status). A carried copy is a
// copy: it is already archived as the message it repeats, so it adds
// nothing.
func archiveRecordsOf(sessionID, project string, rec MessageRecord) []archive.TurnRecord {
	if rec.Carried {
		return nil
	}
	ts := rec.Timestamp
	msg := rec.Message
	switch msg.Role {
	case llm.MessageParamRoleUser:
		var out []archive.TurnRecord
		for _, block := range msg.Content {
			switch {
			case block.OfText != nil:
				if strings.TrimSpace(block.OfText.Text) == "" {
					continue
				}
				out = append(out, archive.TurnRecord{
					Session: sessionID, Project: project, Time: ts,
					Role: archive.RoleUser, Text: block.OfText.Text, ExitStatus: archive.ExitUnknown,
				})
			case block.OfToolResult != nil:
				text, exit := toolResultSummary(block.OfToolResult)
				out = append(out, archive.TurnRecord{
					Session: sessionID, Project: project, Time: ts,
					Role: archive.RoleToolResult, Text: text, ExitStatus: exit,
					ToolUseID: block.OfToolResult.ToolUseID,
				})
			}
		}
		return out
	case llm.MessageParamRoleAssistant:
		var out []archive.TurnRecord
		for _, block := range msg.Content {
			switch {
			case block.OfText != nil:
				if strings.TrimSpace(block.OfText.Text) == "" {
					continue
				}
				out = append(out, archive.TurnRecord{
					Session: sessionID, Project: project, Time: ts,
					Role: archive.RoleAssistant, Text: block.OfText.Text, ExitStatus: archive.ExitUnknown,
				})
			case block.OfToolUse != nil:
				out = append(out, archive.TurnRecord{
					Session: sessionID, Project: project, Time: ts,
					Role: archive.RoleTool, Tool: block.OfToolUse.Name,
					Command: toolCommand(block.OfToolUse), ExitStatus: archive.ExitUnknown,
					ToolUseID: block.OfToolUse.ID,
				})
			}
		}
		return out
	}
	return nil
}

// toolCommand is the command of a tool call as the archive keeps it: the
// shell command for bash, the tool's own arguments for everything else. It
// is what "which command deployed the gateway?" is answered from.
func toolCommand(tu *llm.ToolUseBlockParam) string {
	if tu == nil {
		return ""
	}
	raw := strings.TrimSpace(string(tu.Input))
	if raw == "" {
		return ""
	}
	if tu.Name == "bash" {
		if cmd := jsonStringField(raw, "command"); cmd != "" {
			return cmd
		}
	}
	if cmd := jsonStringField(raw, "command"); cmd != "" {
		return cmd
	}
	return raw
}

// jsonStringField reads one string field out of a JSON object without
// failing on the rest of it (a mangled tool argument still has a command in
// it somewhere, or has none).
func jsonStringField(raw, field string) string {
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return ""
	}
	s, _ := obj[field].(string)
	return s
}

// toolResultSummary is a tool result's archived text and exit status. The
// status travels in the result TEXT (tools.CommandFailedPrefix opens it), not
// in IsError: a build that fails is work in progress, not a broken tool.
func toolResultSummary(tr *llm.ToolResultBlockParam) (string, int) {
	var b strings.Builder
	for _, c := range tr.Content {
		if c.OfText != nil {
			b.WriteString(c.OfText.Text)
		}
	}
	text := b.String()
	exit := archive.ExitUnknown
	if strings.HasPrefix(text, commandFailedPrefix) {
		exit = 1
		if n, ok := exitStatusIn(text); ok {
			exit = n
		}
	} else if tr.IsError {
		exit = 1
	} else {
		exit = 0
	}
	return clipForArchive(text), exit
}

// commandFailedPrefix mirrors tools.CommandFailedPrefix (not imported: the
// gateway's own copy keeps this file free of a tools import for a constant).
const commandFailedPrefix = "Command FAILED ("

// exitStatusIn reads "exit status N" out of a failed command's result.
func exitStatusIn(text string) (int, bool) {
	i := strings.Index(text, "exit status ")
	if i < 0 {
		return 0, false
	}
	rest := text[i+len("exit status "):]
	n := 0
	digits := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	return n, true
}

// clipForArchive keeps a tool result's head and tail: the error is at one end
// and the command's own line at the other.
func clipForArchive(s string) string {
	if len(s) <= archiveToolResultMax {
		return s
	}
	half := archiveToolResultMax / 2
	// Cut on rune boundaries: a tool result holds UTF-8 (a passed test's
	// output, a commit message), and a byte cut tears a rune in half.
	head, tail := utf8ClipHead(s, half), utf8ClipTail(s, half)
	return head + fmt.Sprintf("\n… (%d bytes cut) …\n", len(s)-len(head)-len(tail)) + tail
}

// utf8ClipHead is the first n bytes of s, stopping at a rune boundary so the
// last rune is not left half-written.
func utf8ClipHead(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// utf8ClipTail is the last n bytes of s, starting at a rune boundary so the
// first rune is not left half-written.
func utf8ClipTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	start := len(s) - n
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

// sessionWorkdirKey is the session metadata key holding the directory a
// session's turns ran in (the project a search scopes to).
const sessionWorkdirKey = "workdir"

// archiveProjects is each session's project (the working directory its turns
// run in), recorded as the turn starts. The archive scopes a search to it by
// default: one project at a time, across projects only when asked.
var archiveProjects sync.Map // sessionID -> cleaned workdir

// recordSessionProject notes the directory a session's turns run in, for the
// archive. Empty leaves whatever was recorded (a turn with no workdir is not
// a different project).
func recordSessionProject(sessionID, dir string) {
	if sessionID == "" || dir == "" {
		return
	}
	archiveProjects.Store(sessionID, filepath.Clean(dir))
}

// sessionProject is the directory a session's records belong to, "" when none
// was recorded.
//
// A channel session is known by two keys: its own ("workspace:X:channel:Y")
// and the transcript's ("workspace:X:channel:Y:agent:<name>"), and the turn
// and the archive do not always name the same one. Looking up both keeps a
// project recorded under either — recorded under only one of them, every
// archived row carried an empty project (339 of them in the live archive)
// and a project's own search found nothing.
func sessionProject(sessionID string) string {
	if v, ok := archiveProjects.Load(sessionID); ok {
		if s, _ := v.(string); s != "" {
			return s
		}
	}
	if base, _, ok := strings.Cut(sessionID, ":agent:"); ok {
		if v, ok := archiveProjects.Load(base); ok {
			if s, _ := v.(string); s != "" {
				return s
			}
		}
	}
	return ""
}
