package gateway

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

// A rewind drops the turns of the agent's own transcript and forgets the
// session in memory, so the next turn loads the shortened file.
func TestRewindDropsTheAgentsTurnsAndForgetsTheSession(t *testing.T) {
	var rewound, forgot string
	steps := rewindSteps{
		running: func(string) bool { return false },
		rewind: func(transcript string, turns int) (int, error) {
			rewound = fmt.Sprintf("%s x%d", transcript, turns)
			return 7, nil
		},
		forget: func(key string) { forgot = key },
		restore: func(transcript string) filesRestored {
			return filesRestored{Restored: []string{"a.go of " + transcript}}
		},
	}
	key := "workspace:w:channel:c"
	dropped, files, err := rewindTurns(steps, key, transcriptKey(key, "coder"), 2)
	if err != nil || dropped != 7 {
		t.Fatalf("rewind: %d %v", dropped, err)
	}
	if len(files.Restored) != 1 || files.Restored[0] != "a.go of "+key+":agent:coder" {
		t.Fatalf("files: %+v", files)
	}
	if rewound != key+":agent:coder x2" || forgot != key {
		t.Fatalf("rewound %q, forgot %q", rewound, forgot)
	}
}

// A running turn saves when it ends: a rewind under it is refused, and
// nothing is dropped or forgotten.
func TestRewindIsRefusedWhileATurnRuns(t *testing.T) {
	touched := false
	steps := rewindSteps{
		running: func(string) bool { return true },
		rewind:  func(string, int) (int, error) { touched = true; return 0, nil },
		forget:  func(string) { touched = true },
		restore: func(string) filesRestored { touched = true; return filesRestored{} },
	}
	if _, _, err := rewindTurns(steps, "k", "k", 1); !errors.Is(err, errRewindTurnRunning) || touched {
		t.Fatalf("a rewind under a running turn: %v, touched %v", err, touched)
	}
}

// A conversation with no saved turn says so in words: no file path reaches
// the person, and the session in memory is left alone.
func TestRewindWithNothingSaved(t *testing.T) {
	forgot := false
	steps := rewindSteps{
		running: func(string) bool { return false },
		rewind: func(string, int) (int, error) {
			return 0, fmt.Errorf("no persisted session to rewind: %w", &fs.PathError{Op: "open", Path: "/home/x/sessions.json", Err: fs.ErrNotExist})
		},
		forget:  func(string) { forgot = true },
		restore: func(string) filesRestored { forgot = true; return filesRestored{} },
	}
	if _, _, err := rewindTurns(steps, "k", "k", 1); !errors.Is(err, errNothingToRewind) || forgot {
		t.Fatalf("nothing saved: %v, forgot %v", err, forgot)
	}
}
