package gateway

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"memdoor/gateway/logs"
	"memdoor/pkg/shared"
)

// REWIND FROM THE WINDOW (#557). POST /api/sessions/rewind drops the last N
// turns of one agent's memory of a conversation, as /sessions/rewind does for
// an operator who knows the session key. It is /api/sessions/fresh's sibling:
// the same key, the same check that the conversation is the caller's, the
// agent's own transcript.
//
// A running turn is refused instead of cancelled. It saves when it ends, so a
// rewind under it would be undone by that save, and which turn "the last" is
// would change while the person reads the answer.
//
// The files those turns changed are put back too (#564, turn_checkpoint.go):
// the ones still as the turn left them. One edited since is left alone and
// named in the answer.

var (
	errRewindTurnRunning = errors.New("a turn is running: press Esc, then /rewind")
	errNothingToRewind   = errors.New("nothing to rewind: the agent has no turn in this conversation yet")
)

// rewindSteps are what a rewind does, injected so the refusal can be tested
// without a runtime.
type rewindSteps struct {
	running func(key string) bool // is a turn registered for the conversation
	rewind  func(transcript string, turns int) (int, error)
	forget  func(key string) // drop the in-memory session, so the next turn reloads the file
	// restore puts back the files of the turns that are no longer in the
	// transcript.
	restore func(transcript string) filesRestored
}

// rewindTurns drops the last turns of transcript and reports the entries
// dropped and the files put back.
func rewindTurns(steps rewindSteps, sessionKey, transcript string, turns int) (int, filesRestored, error) {
	if steps.running(sessionKey) {
		return 0, filesRestored{}, errRewindTurnRunning
	}
	dropped, err := steps.rewind(transcript, turns)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, filesRestored{}, errNothingToRewind
	}
	if err != nil {
		return 0, filesRestored{}, err
	}
	steps.forget(sessionKey)
	return dropped, steps.restore(transcript), nil
}

// handleSessionRewindTurns is POST /api/sessions/rewind {workspace, channel_id, agent, turns}.
func (s *Server) handleSessionRewindTurns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error": "POST"}`, http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Workspace string `json:"workspace"`
		ChannelID string `json:"channel_id"`
		Agent     string `json:"agent"`
		Turns     int    `json:"turns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, `{"error": "bad json"}`, http.StatusBadRequest)
		return
	}
	in.Agent = strings.ToLower(strings.TrimSpace(in.Agent))
	scope := strings.TrimSpace(in.Workspace)
	if scope == "" || in.ChannelID == "" || in.Agent == "" {
		http.Error(w, `{"error": "workspace, channel_id and agent are required"}`, http.StatusBadRequest)
		return
	}
	if in.Turns < 1 {
		in.Turns = 1
	}
	key := shared.NewChannelSessionID(scope, in.ChannelID)
	if !s.conversationAllowed(w, r, key) {
		return
	}
	dropped, files, err := rewindTurns(rewindSteps{
		running: s.runActive,
		rewind:  s.agent.RewindPersistedSession,
		forget:  s.freshSteps(key).forget,
		restore: func(transcript string) filesRestored {
			return restoreTurnFiles(turnFileStore(), transcript, s.agent.PersistedTurnCount(transcript))
		},
	}, key, transcriptKey(key, in.Agent), in.Turns)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errRewindTurnRunning) {
			status = http.StatusConflict
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	logs.New("Session").Info("rewind: the agent's last turns of this conversation were dropped",
		slog.String("session", key), slog.String("agent", in.Agent), slog.Int("turns", in.Turns), slog.Int("entries_dropped", dropped),
		slog.Int("files_restored", len(files.Restored)), slog.Int("files_skipped", len(files.Skipped)), slog.String("files_error", files.Error))
	_ = json.NewEncoder(w).Encode(struct {
		Turns   int `json:"turns"`
		Dropped int `json:"entries_dropped"`
		filesRestored
	}{in.Turns, dropped, files})
}
