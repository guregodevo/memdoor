package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"memdoor/cmd/tui/ui"
	"memdoor/pkg/shared"
)

// The prompts a person sent, kept for Up and Down in the window (#556):
// ~/.memdoor/prompts.jsonl, one line a prompt with the directory it was sent
// from. It is local, like the conversation index (resume.go): the window
// reads it, the gateway never does. A failure to read or write it is silent,
// as losing it must never break a turn.

// promptHistoryKeep is how many prompts the file holds, all directories
// together; the oldest go when it has twice that.
const promptHistoryKeep = 1000

type promptLine struct {
	Dir    string    `json:"dir"`
	Prompt string    `json:"prompt"`
	At     time.Time `json:"at"`
}

type filePromptHistory struct{ path string }

// newPromptHistory is the history kept in the Memdoor home.
func newPromptHistory() ui.PromptHistory {
	return filePromptHistory{path: shared.MemdoorHome("prompts.jsonl")}
}

func (h filePromptHistory) read() []promptLine {
	b, err := os.ReadFile(h.path)
	if err != nil {
		return nil
	}
	var lines []promptLine
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var l promptLine
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Prompt != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func (h filePromptHistory) Prompts(dir string) []string {
	var prompts []string
	for _, l := range h.read() {
		if l.Dir == dir {
			prompts = append(prompts, l.Prompt)
		}
	}
	return prompts
}

func (h filePromptHistory) Add(dir, prompt string) {
	line, err := json.Marshal(promptLine{Dir: dir, Prompt: prompt, At: time.Now()})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(h.path), 0o755)
	if kept := h.read(); len(kept) >= 2*promptHistoryKeep {
		var b bytes.Buffer
		for _, l := range kept[len(kept)-promptHistoryKeep:] {
			if j, err := json.Marshal(l); err == nil {
				b.Write(j)
				b.WriteByte('\n')
			}
		}
		_ = os.WriteFile(h.path, b.Bytes(), 0o600)
	}
	f, err := os.OpenFile(h.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}
