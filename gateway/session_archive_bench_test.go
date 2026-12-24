package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"memdoor/pkg/llm"
)

// benchSave times SaveMessages for one turn of a coding session: what the
// person typed, a reply, a tool call and its output (#479: a save with the
// archive on is within 5% of one with it off). A session is 50 turns, then a
// new one, so the transcript's own growth is the same in both arms. gap is
// the pause between saves, outside the timer.
func benchSave(b *testing.B, archiveOn bool, gap time.Duration) {
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("USERPROFILE", home)
	if archiveOn {
		testArchive(b)
	} else {
		b.Setenv(envSessionArchive, "off")
	}
	sp, err := NewSessionPersistence(nil, false)
	if err != nil {
		b.Fatal(err)
	}
	reply := strings.Repeat("The handler reads the body and returns early on a bad key. ", 30)
	output := strings.Repeat("ok  \tmemdoor/gateway\t0.412s\n", 60)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		session := fmt.Sprintf("agent:bench-%d:main", i/50)
		if err := sp.SaveMessages(session, []llm.MessageParam{
			llm.NewUserMessage(llm.NewTextBlock(fmt.Sprintf("turn %d: run the gateway tests and say what failed", i))),
			llm.NewAssistantMessage(llm.NewTextBlock(reply)),
			llm.NewUserMessage(llm.NewTextBlock(output)),
		}); err != nil {
			b.Fatal(err)
		}
		if gap > 0 {
			b.StopTimer()
			time.Sleep(gap)
			b.StartTimer()
		}
	}
}

// Back to back: the archive's writer runs while the next save does.
func BenchmarkSaveArchiveOff(b *testing.B) { benchSave(b, false, 0) }
func BenchmarkSaveArchiveOn(b *testing.B)  { benchSave(b, true, 0) }

// Spaced: the writer has caught up before the next save, as between the
// turns of a conversation.
func BenchmarkSaveSpacedArchiveOff(b *testing.B) { benchSave(b, false, 5*time.Millisecond) }
func BenchmarkSaveSpacedArchiveOn(b *testing.B)  { benchSave(b, true, 5*time.Millisecond) }
