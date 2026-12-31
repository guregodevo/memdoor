package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"memdoor/gateway/checkpoint"
	"memdoor/gateway/logs"
	"memdoor/pkg/shared"
)

// A TURN'S FILES (#564). A coding turn in a git repository is bracketed by
// two snapshots of the project (gateway/checkpoint): before and after. The
// pair is kept beside the conversation, with how many turns the transcript
// held when the turn began. /rewind drops turns down to a count and puts
// back the files of every pair at or past it, newest first.
//
// MEMDOOR_CHECKPOINTS=off takes no snapshot: /rewind then drops the turns
// and leaves the files, as it did before.

// checkpointLimit bounds one snapshot or restore. It is git reading the
// project, not a model at work: a first snapshot of this repository takes
// under two seconds, the next ones a few hundredths.
const checkpointLimit = 2 * time.Minute

// turnCheckpoint is one turn's pair.
type turnCheckpoint struct {
	TurnsBefore int             `json:"turns_before"` // the transcript's turns when this one began
	Root        string          `json:"root"`
	Before      checkpoint.Tree `json:"before"`
	After       checkpoint.Tree `json:"after"`
	At          time.Time       `json:"at"`
}

func checkpointsOff() bool { return os.Getenv("MEMDOOR_CHECKPOINTS") == "off" }

func turnFileStore() checkpoint.Store {
	return checkpoint.NewStore(shared.MemdoorHome("checkpoints", "trees"))
}

// turnCheckpointsPath is where a conversation's pairs are kept.
func turnCheckpointsPath(transcript string) string {
	sum := sha256.Sum256([]byte(transcript))
	return shared.MemdoorHome("checkpoints", "turns", hex.EncodeToString(sum[:12])+".jsonl")
}

func readTurnCheckpoints(transcript string) []turnCheckpoint {
	b, err := os.ReadFile(turnCheckpointsPath(transcript))
	if err != nil {
		return nil
	}
	var pairs []turnCheckpoint
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		var c turnCheckpoint
		if json.Unmarshal(sc.Bytes(), &c) == nil && c.Before != "" {
			pairs = append(pairs, c)
		}
	}
	return pairs
}

func writeTurnCheckpoints(transcript string, pairs []turnCheckpoint) error {
	path := turnCheckpointsPath(transcript)
	if len(pairs) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	var b bytes.Buffer
	for _, c := range pairs {
		line, err := json.Marshal(c)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o600)
}

// splitTurnCheckpoints parts the pairs of turns that began below a count
// from those at or past it.
func splitTurnCheckpoints(pairs []turnCheckpoint, turns int) (below, from []turnCheckpoint) {
	for _, c := range pairs {
		if c.TurnsBefore < turns {
			below = append(below, c)
		} else {
			from = append(from, c)
		}
	}
	return below, from
}

// checkpointTurn snapshots the project as a turn begins; the function it
// returns snapshots it again and keeps the pair. It does nothing for an
// agent that does not work on a codebase or a directory in no repository.
func (ar *AgentRuntime) checkpointTurn(ctx context.Context, session *Session) func() {
	nothing := func() {}
	if checkpointsOff() || ar.persistence == nil || !ar.agentWorksOnCodebase(ctx) {
		return nothing
	}
	log := logs.New("Checkpoint").WithSession(session.ID)
	// The transcript's key as buildConversation derives it: the session of a
	// turn that has not loaded yet carries no agent of its own.
	transcript := transcriptKeyOf(session)
	if agent, _ := ctx.Value("buddy_agent_name").(string); agent != "" {
		transcript = transcriptKey(session.ID, agent)
	}
	store := turnFileStore()
	started := time.Now()
	sctx, cancel := context.WithTimeout(ctx, checkpointLimit)
	defer cancel()
	root, err := store.Root(sctx, turnWorkdir(ctx))
	if err != nil {
		return nothing
	}
	before, err := store.Snapshot(sctx, root)
	if err != nil {
		log.Warn("no snapshot before the turn: /rewind will not restore its files", slog.String("root", root), slog.Any("error", err))
		return nothing
	}
	turns := ar.persistence.TurnCount(transcript)
	log.Debug("snapshot before the turn", slog.String("root", root), slog.String("transcript", transcript), slog.Int("turns_before", turns), slog.Duration("took", time.Since(started)))
	return func() {
		// The turn's own context may be cancelled (Esc): its files still
		// changed, so the second snapshot is taken on one that is not.
		ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointLimit)
		defer cancel()
		after, err := store.Snapshot(ectx, root)
		if err != nil {
			log.Warn("no snapshot after the turn: /rewind will not restore its files", slog.String("root", root), slog.Any("error", err))
			return
		}
		// A pair at or past this turn's count is of a conversation that was
		// cleared or rewound since: this turn takes its place.
		pairs, _ := splitTurnCheckpoints(readTurnCheckpoints(transcript), turns)
		if after != before {
			pairs = append(pairs, turnCheckpoint{TurnsBefore: turns, Root: root, Before: before, After: after, At: started})
		}
		if err := writeTurnCheckpoints(transcript, pairs); err != nil {
			log.Warn("the turn's snapshots were not kept", slog.Any("error", err))
		}
	}
}

// filesRestored is what a rewind did to the project's files.
type filesRestored struct {
	Restored []string `json:"files_restored"`
	Skipped  []string `json:"files_skipped"` // changed since the turn: left alone
	Error    string   `json:"files_error,omitempty"`
}

// restoreTurnFiles puts back the files of every turn that began at or past
// turns, newest first, and forgets their pairs.
func restoreTurnFiles(store checkpoint.Store, transcript string, turns int) filesRestored {
	done := filesRestored{Restored: []string{}, Skipped: []string{}}
	kept, dropped := splitTurnCheckpoints(readTurnCheckpoints(transcript), turns)
	if len(dropped) == 0 {
		return done
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkpointLimit)
	defer cancel()
	seen := map[string]bool{}
	add := func(to *[]string, root string, paths []string) {
		for _, p := range paths {
			if full := filepath.Join(root, filepath.FromSlash(p)); !seen[full] {
				seen[full] = true
				*to = append(*to, p)
			}
		}
	}
	for i := len(dropped) - 1; i >= 0; i-- {
		c := dropped[i]
		r, err := store.Restore(ctx, c.Root, c.Before, c.After)
		// A file an earlier turn's restore skipped stays skipped: the
		// turn before it left a version the person has since changed.
		add(&done.Skipped, c.Root, r.Skipped)
		add(&done.Restored, c.Root, r.Files)
		if err != nil {
			done.Error = err.Error()
			break
		}
	}
	if err := writeTurnCheckpoints(transcript, kept); err != nil && done.Error == "" {
		done.Error = err.Error()
	}
	return done
}
