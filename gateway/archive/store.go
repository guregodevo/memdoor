// Package archive keeps every turn a session writes, so what was said and
// done can be found again (issue #475).
//
// The live transcript is bounded: past 1 MiB the trim rule keeps its last
// sessionKeepMessages records and the older ones are dropped from the file
// (gateway/session_persistence.go). This package is the other half — every
// record is appended here as it is written, indexed as it is written, and
// nothing here is ever trimmed except by the size cap or by a person asking
// (`memdoor sessions forget`).
//
// Local only: the database lives under ~/.memdoor and nothing in it leaves
// the machine. Every record is redacted (pkg/secrets) before it is stored,
// as the logs are.
package archive

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"memdoor/gateway/logs"
	"memdoor/pkg/secrets"
	_ "memdoor/pkg/sqlitedriver"
)

// Roles a record can hold: the person's request, the model's answer, a tool
// call, and a tool's result. A tool call carries its command; its result
// fills in the exit status on the same row.
const (
	RoleUser       = "user"
	RoleAssistant  = "assistant"
	RoleTool       = "tool"
	RoleToolResult = "tool_result"
)

// ExitUnknown is the exit status of a record that is not a command.
const ExitUnknown = -1

// Defaults. The cap is what the issue asks for: bounded, oldest first, and
// the window says so when it is reached.
const (
	DefaultCapBytes = 256 << 20 // 256 MiB
	DefaultLimit    = 8
	// HitTextMax bounds what one hit carries into a result. A tool result can
	// be 50 KB; a search that returned eight of those would cost more than the
	// turn it is meant to save.
	HitTextMax    = 1200
	WindowRecords = 2 // records on each side of a hit, same session
)

// TurnRecord is one archived record: a message, a tool call, or a tool result.
type TurnRecord struct {
	ID      int64  `json:"id,omitempty"`
	Session string `json:"session"`
	Project string `json:"project,omitempty"`
	Time    int64  `json:"time"`
	Role    string `json:"role"`
	Tool    string `json:"tool,omitempty"`
	Command string `json:"command,omitempty"`
	// ExitStatus is the tool's exit code; ExitUnknown for anything that is
	// not a command.
	ExitStatus int     `json:"exit_status"`
	Text       string  `json:"text"`
	Score      float64 `json:"score,omitempty"`
	// Window is the records around this one in its session, oldest first.
	Window []TurnRecord `json:"window,omitempty"`

	// ToolUseID links a tool call to its result. Not part of the result; it
	// is how Add finds the row a result fills in.
	ToolUseID string `json:"-"`
}

// Store is the archive: one SQLite file, one FTS5 table over it, and a LIKE
// fallback for a build whose SQLite has no FTS5 (as the memory store has).
type Store struct {
	db  *sql.DB
	log *logs.EventLogger
	// fts is false when SQLite was built without the FTS5 module. Archiving
	// still works; search falls back from BM25 ranking to LIKE.
	fts bool
	// capBytes is the size ceiling for the database: past it the oldest
	// records go first.
	capBytes int64
	// path is the database file, read by the size test to compare the cap
	// with what is on disk.
	path string
	mu   sync.Mutex

	// The write queue (queue.go): a save hands its records over and returns.
	qmu    sync.RWMutex
	queue  chan addJob
	done   chan struct{}
	closed bool
}

// Options configure a store. Zero values take the defaults.
type Options struct {
	CapBytes int64
}

// Open opens (creating if needed) the archive at dbPath.
func Open(dbPath string, opts Options) (*Store, error) {
	log := logs.New("Archive")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("create archive directory: %w", err)
	}
	db, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?_busy_timeout=5000", dbPath))
	if err != nil {
		return nil, fmt.Errorf("open archive: %w", err)
	}
	if _, err := db.Exec(`
		PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		PRAGMA temp_store = MEMORY;
	`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure archive: %w", err)
	}
	s := &Store{db: db, log: log, capBytes: opts.CapBytes, path: dbPath}
	if s.capBytes <= 0 {
		s.capBytes = DefaultCapBytes
	}
	if err := s.initSchema(); err != nil {
		db.Close()
		return nil, err
	}
	s.startQueue()
	return s, nil
}

// baseSchema is everything needed to store and read a record, without the
// full-text index over it.
const baseSchema = `
CREATE TABLE IF NOT EXISTS session_turns (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session TEXT NOT NULL,
	project TEXT NOT NULL DEFAULT '',
	ts INTEGER NOT NULL,
	role TEXT NOT NULL,
	tool TEXT NOT NULL DEFAULT '',
	command TEXT NOT NULL DEFAULT '',
	exit_status INTEGER NOT NULL DEFAULT -1,
	text TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_session_turns_ts ON session_turns(ts DESC);
CREATE INDEX IF NOT EXISTS idx_session_turns_project ON session_turns(project, ts DESC);
CREATE INDEX IF NOT EXISTS idx_session_turns_session ON session_turns(session, id);
CREATE TABLE IF NOT EXISTS tool_calls (
	use_id TEXT PRIMARY KEY,
	row_id INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS archive_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`

// ftsSchema indexes text and command for BM25 ranking. A plain FTS5 table
// (not an external-content one) so a delete by rowid is a plain delete.
const ftsSchema = `
CREATE VIRTUAL TABLE IF NOT EXISTS session_turns_fts USING fts5(text, command);`

func (s *Store) initSchema() error {
	if _, err := s.db.Exec(baseSchema + ftsSchema); err != nil {
		if !isMissingFTS5(err) {
			return fmt.Errorf("create archive schema: %w", err)
		}
		// FTS5 IS OPTIONAL, exactly as for the memory store
		// (gateway/memory/bm25_store.go): losing the index must not lose the
		// archive. Ranking gets worse; finding still works.
		s.fts = false
		if _, err := s.db.Exec(baseSchema); err != nil {
			return fmt.Errorf("create archive schema: %w", err)
		}
		s.log.Warn("SQLite has no FTS5 — turns are archived, search falls back to LIKE")
		return nil
	}
	s.fts = true
	return nil
}

// isMissingFTS5 reports whether an error is SQLite refusing the fts5 module.
func isMissingFTS5(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "no such module: fts5")
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.stopQueue()
	return s.db.Close()
}

// Add archives recs. Nothing is stored when archiving is turned off (the
// caller does not call Add at all then); everything stored is redacted first.
func (s *Store) Add(recs []TurnRecord) (int, error) {
	if s == nil || len(recs) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	n := 0
	for _, rec := range recs {
		text, command := secrets.RedactText(rec.Text), secrets.RedactText(rec.Command)
		if strings.TrimSpace(text) == "" && strings.TrimSpace(command) == "" {
			continue
		}
		// A tool RESULT fills in the row its call opened: one row per tool
		// call, carrying the command and its exit status together — which is
		// what "which command deployed the gateway?" needs to answer.
		if rec.Role == RoleToolResult && rec.ToolUseID != "" {
			id, ok, err := rowForToolUse(tx, rec.ToolUseID)
			if err != nil {
				return 0, err
			}
			if ok {
				if _, err := tx.Exec(`UPDATE session_turns SET text = ?, exit_status = ? WHERE id = ?`,
					text, rec.ExitStatus, id); err != nil {
					return 0, err
				}
				if s.fts {
					if _, err := tx.Exec(`DELETE FROM session_turns_fts WHERE rowid = ?`, id); err != nil {
						return 0, err
					}
					// The call's command stays indexed: a search for the
					// command that ran must still find the row after its
					// result filled the text in.
					var command string
					if err := tx.QueryRow(`SELECT command FROM session_turns WHERE id = ?`, id).
						Scan(&command); err != nil {
						return 0, err
					}
					if _, err := tx.Exec(`INSERT INTO session_turns_fts(rowid, text, command) VALUES (?, ?, ?)`,
						id, text, command); err != nil {
						return 0, err
					}
				}
				n++
				continue
			}
		}
		res, err := tx.Exec(`
			INSERT INTO session_turns (session, project, ts, role, tool, command, exit_status, text)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.Session, rec.Project, rec.Time, rec.Role, rec.Tool, command, rec.ExitStatus, text)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		if s.fts {
			if _, err := tx.Exec(`INSERT INTO session_turns_fts(rowid, text, command) VALUES (?, ?, ?)`,
				id, text, command); err != nil {
				return 0, err
			}
		}
		if rec.ToolUseID != "" && rec.Role == RoleTool {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO tool_calls (use_id, row_id) VALUES (?, ?)`,
				rec.ToolUseID, id); err != nil {
				return 0, err
			}
		}
		n++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if err := s.enforceCapLocked(); err != nil {
		s.log.Warn("archive size cap: could not trim", slog.String("error", err.Error()))
	}
	return n, nil
}

func rowForToolUse(tx *sql.Tx, useID string) (int64, bool, error) {
	var id int64
	err := tx.QueryRow(`SELECT row_id FROM tool_calls WHERE use_id = ?`, useID).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// Query is a search over the archive.
type Query struct {
	Text string
	// Project limits the search to one working directory. Empty = any (a
	// person asking across projects); the caller decides which.
	Project string
	Session string
	Role    string
	// ToolsOnly keeps only tool calls.
	ToolsOnly bool
	Since     time.Time
	Until     time.Time
	Limit     int
}

// Hits is what one search found, with what the window needs to say.
type Hits struct {
	Query   string       `json:"query"`
	Project string       `json:"project,omitempty"`
	Records []TurnRecord `json:"records"`
	// TrimmedBefore, when non-zero, is the time before which records were
	// evicted at the size cap. The window says so instead of pretending the
	// archive is complete.
	TrimmedBefore int64 `json:"trimmed_before,omitempty"`
	// FTS5 is false when the search ran on the LIKE fallback (worse ranking,
	// same records).
	FTS5 bool `json:"fts5"`
}

// Search finds records matching q, best first, each with a short window of
// its session around it.
func (s *Store) Search(q Query) (*Hits, error) {
	if s == nil {
		return nil, fmt.Errorf("no archive")
	}
	s.Flush()
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > 50 {
		limit = 50
	}
	// ONE lock for the whole read: the search's rows, the trim point and each
	// hit's window are one snapshot. Taking the lock per query released it
	// before the rows were scanned, so a concurrent Add could evict or write
	// under a result the caller was still reading, and the trim point could
	// change between the search and the record it was printed beside.
	s.mu.Lock()
	defer s.mu.Unlock()

	hits := &Hits{Query: q.Text, Project: q.Project, FTS5: s.fts, Records: []TurnRecord{}}
	hits.TrimmedBefore = s.trimmedBeforeLocked()

	var rows *sql.Rows
	var err error
	if s.fts {
		rows, err = s.searchFTS(q, limit, hits.TrimmedBefore)
	} else {
		rows, err = s.searchLike(q, limit, hits.TrimmedBefore)
	}
	if err != nil {
		return nil, err
	}
	recs, err := scanRecords(rows)
	if err != nil {
		return nil, err
	}
	for i := range recs {
		recs[i].Window = s.windowAroundLocked(recs[i])
	}
	hits.Records = recs
	return hits, nil
}

// searchFTS ranks by BM25. A query of only stop words ranks nothing, so it
// falls through to the newest records, the way an empty query does.
func (s *Store) searchFTS(q Query, limit int, trimmedBefore int64) (*sql.Rows, error) {
	match := ftsQuery(q.Text)
	if match == "" {
		return s.searchLike(q, limit, trimmedBefore)
	}
	args := []any{match}
	where := []string{"session_turns_fts MATCH ?"}
	where, args = filterClause(q, trimmedBefore, where, args)
	args = append(args, limit)
	return s.db.Query(`
		SELECT t.id, t.session, t.project, t.ts, t.role, t.tool, t.command, t.exit_status, t.text,
		       -bm25(session_turns_fts) AS score
		FROM session_turns_fts f
		JOIN session_turns t ON t.id = f.rowid
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY bm25(session_turns_fts)
		LIMIT ?`, args...)
}

// searchLike is the fallback when there is no FTS5 (and the newest-first
// listing when the query is empty): substring match, newest first, score 0.
func (s *Store) searchLike(q Query, limit int, trimmedBefore int64) (*sql.Rows, error) {
	var where []string
	var args []any
	if text := strings.TrimSpace(q.Text); text != "" {
		where = append(where, "(text LIKE ? OR command LIKE ?)")
		args = append(args, "%"+text+"%", "%"+text+"%")
	}
	where, args = filterClause(q, trimmedBefore, where, args)
	sqlWhere := ""
	if len(where) > 0 {
		sqlWhere = " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, limit)
	return s.db.Query(`
		SELECT id, session, project, ts, role, tool, command, exit_status, text, 0 AS score
		FROM session_turns`+sqlWhere+`
		ORDER BY ts DESC, id DESC
		LIMIT ?`, args...)
}

// filterClause is the shared narrowing: project, session, role, tool calls
// only, the time range, and nothing before what the size cap evicted.
func filterClause(q Query, trimmedBefore int64, where []string, args []any) ([]string, []any) {
	if q.Project != "" {
		where = append(where, "project = ?")
		args = append(args, q.Project)
	}
	if q.Session != "" {
		where = append(where, "session = ?")
		args = append(args, q.Session)
	}
	if q.Role != "" {
		where = append(where, "role = ?")
		args = append(args, q.Role)
	}
	if q.ToolsOnly {
		where = append(where, "role IN ('tool','tool_result')")
	}
	if !q.Since.IsZero() {
		where = append(where, "ts >= ?")
		args = append(args, q.Since.Unix())
	}
	if !q.Until.IsZero() {
		where = append(where, "ts <= ?")
		args = append(args, q.Until.Unix())
	}
	if trimmedBefore > 0 {
		where = append(where, "ts >= ?")
		args = append(args, trimmedBefore)
	}
	return where, args
}

func scanRecords(rows *sql.Rows) ([]TurnRecord, error) {
	defer rows.Close()
	var out []TurnRecord
	for rows.Next() {
		var r TurnRecord
		if err := rows.Scan(&r.ID, &r.Session, &r.Project, &r.Time, &r.Role,
			&r.Tool, &r.Command, &r.ExitStatus, &r.Text, &r.Score); err != nil {
			return nil, fmt.Errorf("scan archived record: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// windowAroundLocked is the short stretch of the same session around a hit: a
// record either side, so a hit reads as the work it was part of. The window is
// read in the same snapshot as the search that found the hit. MUST be called
// with s.mu held (Search holds it for the whole read).
func (s *Store) windowAroundLocked(hit TurnRecord) []TurnRecord {
	rows, err := s.db.Query(`
		SELECT id, session, project, ts, role, tool, command, exit_status, text, 0
		FROM session_turns
		WHERE session = ? AND id BETWEEN ? AND ? AND id != ?
		ORDER BY id
		LIMIT ?`, hit.Session, hit.ID-WindowRecords, hit.ID+WindowRecords, hit.ID, WindowRecords*2)
	if err != nil {
		return nil
	}
	recs, err := scanRecords(rows)
	if err != nil {
		return nil
	}
	return recs
}

// Forget deletes records from the archive. Empty fields mean "not this
// filter"; a call with every field empty deletes nothing (use Purge for that,
// which is what `sessions clear` calls).
func (s *Store) Forget(q Query) (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("no archive")
	}
	s.Flush()
	var where []string
	var args []any
	if q.Session != "" {
		where = append(where, "session = ?")
		args = append(args, q.Session)
	}
	if q.Project != "" {
		where = append(where, "project = ?")
		args = append(args, q.Project)
	}
	if !q.Since.IsZero() {
		where = append(where, "ts >= ?")
		args = append(args, q.Since.Unix())
	}
	if !q.Until.IsZero() {
		where = append(where, "ts <= ?")
		args = append(args, q.Until.Unix())
	}
	if len(where) == 0 {
		return 0, fmt.Errorf("sessions forget needs a session, a project or a time range")
	}
	return s.deleteWhere(strings.Join(where, " AND "), args...)
}

// Purge empties the archive (`sessions clear`).
func (s *Store) Purge() (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("no archive")
	}
	s.Flush()
	return s.deleteWhere("1 = 1")
}

func (s *Store) deleteWhere(where string, args ...any) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if s.fts {
		if _, err := tx.Exec(`DELETE FROM session_turns_fts WHERE rowid IN
			(SELECT id FROM session_turns WHERE `+where+`)`, args...); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM tool_calls WHERE row_id IN
		(SELECT id FROM session_turns WHERE `+where+`)`, args...); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`DELETE FROM session_turns WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

// Count is how many records the archive holds.
func (s *Store) Count() (int64, error) {
	if s == nil {
		return 0, nil
	}
	s.Flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	return n, s.db.QueryRow(`SELECT COUNT(*) FROM session_turns`).Scan(&n)
}

// sizeBytes is the space the records actually take: the database's live
// pages, which is what a cap on the archive's contents means.
//
// Not the file's size on disk, for two reasons. The journal is WAL (Open),
// so the file lags behind what was written — a record just added lives in
// the -wal until a checkpoint. And deleting rows does not shrink the file:
// the freed pages stay in the file's freelist for reuse, so a file-size
// measure stays high after a trim, the next save sees it over the cap again,
// and the archive evicts every record it has and never gets back under
// (measured: 400 records trimmed to 0 left a 135 KB file at a 128 KB cap).
// page_count minus freelist_count is the data kept, and it falls when rows
// go — so the cap settles and the archive keeps what fits.
func (s *Store) sizeBytes() int64 {
	var pages, free, pageSize int64
	if err := s.db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		return 0
	}
	if err := s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
		return 0
	}
	if err := s.db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
		return 0
	}
	if pages <= free {
		return 0
	}
	return (pages - free) * pageSize
}

// enforceCapLocked drops the oldest records until the database is back under
// its ceiling, and remembers the moment it cut to so a search can say so.
func (s *Store) enforceCapLocked() error {
	if s.sizeBytes() <= s.capBytes {
		return nil
	}
	// Drop a tenth at a time: one eviction per record written would otherwise
	// delete in a loop as the archive hovered at the cap. sizeBytes falls as
	// the rows go (freelist_count rises with them), so this settles.
	for s.sizeBytes() > s.capBytes {
		var victim int64
		var cut int64
		err := s.db.QueryRow(`SELECT id, ts FROM session_turns ORDER BY id ASC LIMIT 1`).Scan(&victim, &cut)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		var n int64
		s.db.QueryRow(`SELECT COUNT(*) FROM session_turns`).Scan(&n)
		chunk := n / 10
		if chunk < 1 {
			chunk = 1
		}
		var lastID, lastTS int64
		if err := s.db.QueryRow(`SELECT id, ts FROM session_turns ORDER BY id ASC LIMIT 1 OFFSET ?`, chunk-1).
			Scan(&lastID, &lastTS); err != nil {
			lastID, lastTS = victim, cut
		}
		// The evicted rows' tool_calls mappings go with them, as they do in
		// deleteWhere: a mapping left behind outlives its row, so a late tool
		// result updates nothing while still reporting that it wrote, and the
		// table grows without bound under the cap.
		if err := s.deleteUpTo(lastID); err != nil {
			return err
		}
		if err := s.setTrimmedBefore(lastTS); err != nil {
			return err
		}
		// No VACUUM here: it rewrites the whole database, and this runs on
		// the save path with the store's lock held. The freed pages are
		// reused by later writes, and sizeBytes already discounts them.
	}
	return nil
}

// deleteUpTo removes every record up to and including id, with its index
// entry and its tool_calls mapping, in one transaction.
func (s *Store) deleteUpTo(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.fts {
		if _, err := tx.Exec(`DELETE FROM session_turns_fts WHERE rowid IN
			(SELECT id FROM session_turns WHERE id <= ?)`, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM tool_calls WHERE row_id IN
		(SELECT id FROM session_turns WHERE id <= ?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_turns WHERE id <= ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// setTrimmedBefore records the moment the size cap cut the archive to.
func (s *Store) setTrimmedBefore(ts int64) error {
	prev := s.trimmedBeforeLocked()
	if ts < prev {
		ts = prev
	}
	_, err := s.db.Exec(`INSERT INTO archive_meta (key, value) VALUES ('trimmed_before', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(ts, 10))
	return err
}

func (s *Store) trimmedBeforeLocked() int64 {
	var v string
	if err := s.db.QueryRow(`SELECT value FROM archive_meta WHERE key = 'trimmed_before'`).Scan(&v); err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// stopWords is what FTS5 would rank on nothing: an English stop list, and the
// words a question about past work is made of ("how did we fix...").
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "is": true, "are": true, "was": true,
	"were": true, "be": true, "been": true, "being": true, "have": true,
	"has": true, "had": true, "do": true, "does": true, "did": true, "will": true,
	"would": true, "could": true, "should": true, "may": true, "might": true,
	"shall": true, "can": true, "to": true, "of": true, "in": true, "for": true,
	"on": true, "with": true, "at": true, "by": true, "from": true, "as": true,
	"into": true, "about": true, "like": true, "through": true, "and": true,
	"or": true, "but": true, "not": true, "no": true, "if": true, "then": true,
	"so": true, "than": true, "i": true, "me": true, "my": true, "you": true,
	"your": true, "we": true, "our": true, "it": true, "its": true, "he": true,
	"she": true, "they": true, "them": true, "their": true, "this": true,
	"that": true, "these": true, "those": true, "what": true, "which": true,
	"who": true, "whom": true, "how": true, "tell": true, "give": true,
	"show": true, "get": true, "when": true, "where": true, "why": true,
}

// ftsQuery turns a question into an FTS5 OR query, the way the memory store
// does: "how did we fix the flaky upload test" →
// `"fix" OR "flaky" OR "upload" OR "test"`. Terms are quoted so FTS5 syntax
// in the person's words cannot break the query.
func ftsQuery(q string) string {
	var terms []string
	for _, w := range strings.Fields(q) {
		clean := strings.ToLower(strings.Trim(w, ".,?!;:\"'()[]{}<>"))
		clean = strings.ReplaceAll(clean, `"`, "")
		if len(clean) < 2 || stopWords[clean] {
			continue
		}
		terms = append(terms, `"`+clean+`"`)
	}
	if len(terms) == 0 {
		return ""
	}
	sort.Strings(terms)
	return strings.Join(terms, " OR ")
}
