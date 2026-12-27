package cmd

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// newConversationName is a channel name no other launch has. The gateway
// refuses a name that is taken, and the caller then falls back to the shared
// "general" channel. When the name was the time alone, of two windows or two
// `memdoor run` started in the same second, one landed there, in the history
// of every launch that had before it (2026-12-27).
func newConversationName(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // never fails: crypto/rand ends the program instead
	return prefix + "-" + time.Now().Format("0102-150405") + "-" + hex.EncodeToString(b)
}
