package gateway

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"memdoor/gateway/broadcast"
	"memdoor/gateway/config"
	"memdoor/gateway/queue"
	"memdoor/pkg/repository/sqlite"
)

const cronTestSession = "workspace:hackernews:channel:c1"

// noteCatcher is a window attached to the conversation.
type noteCatcher struct{ got []string }

func (c *noteCatcher) Send(data []byte) error { c.got = append(c.got, string(data)); return nil }
func (c *noteCatcher) GetID() string          { return "window" }

// cronTestServer is a gateway whose workspace has a UUID for id and
// "hackernews" for slug, with a stored coder, and a window on the conversation.
func cronTestServer(t *testing.T) (*Server, *noteCatcher, chan *queue.AgentJob) {
	t.Helper()
	rf, err := sqlite.NewSQLiteFactory(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rf.Close() })
	db := rf.DB().(*sql.DB)
	const ws = "43029a71-ede2-4980-9cb7-816c8a68f81e"
	for _, stmt := range []string{
		`INSERT INTO workspaces (id, name, slug, owner_id, language, plan, status) VALUES ('` + ws + `', 'HN', 'hackernews', '', 'en', 'free', 'active')`,
		`INSERT INTO buddies (id, workspace_id, name, tools, skills, sandbox_scope, created_by) VALUES ('11111111-1111-1111-1111-111111111111', '` + ws + `', 'coder', '["bash","cron"]', '[]', 'workspace', 'system')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	jobs := make(chan *queue.AgentJob, 4)
	window := &noteCatcher{}
	s := &Server{repoFactory: rf, broadcaster: broadcast.NewSubscriptionManager(false)}
	s.broadcaster.AddSubscriber(window)
	s.broadcaster.SubscribeToSession(window.GetID(), cronTestSession)
	s.queueManager = queue.NewQueueManager(func(_ context.Context, job *queue.AgentJob) error {
		jobs <- job
		if job.ResponseWriter != nil {
			return job.ResponseWriter(&AgentResponse{Text: "CI is green"})
		}
		return nil
	}, false)
	s.queueManager.Start()
	t.Cleanup(s.queueManager.Stop)
	return s, window, jobs
}

func nextJob(t *testing.T, jobs chan *queue.AgentJob) *queue.AgentJob {
	t.Helper()
	select {
	case j := <-jobs:
		return j
	case <-time.After(5 * time.Second):
		t.Fatal("no turn was queued")
		return nil
	}
}

// The scheduler hands over "main" for a coder it does not know, and the
// session key names the workspace by its slug: the check still runs as the
// coder, with bash, and its answer wakes the coder's conversation.
func TestAScheduledCheckRunsAndWakesAsItsAgentWhenTheSlugIsNotTheID(t *testing.T) {
	s, window, jobs := cronTestServer(t)
	job := &config.CronJob{ID: "poll-1", AgentID: "coder", Message: "is CI green?", SessionKey: cronTestSession}
	if err := s.executeCronJob(context.Background(), job, "main", "agent:main:cron:poll-1"); err != nil {
		t.Fatal(err)
	}
	for _, turn := range []string{"the check", "the woken conversation"} {
		if j := nextJob(t, jobs); j.AgentID != "coder" || strings.Join(j.BuddyTools, ",") != "bash,cron" {
			t.Errorf("%s ran as %q with %v", turn, j.AgentID, j.BuddyTools)
		}
	}
	if len(window.got) != 1 || !strings.Contains(window.got[0], "Cron poll-1 — CI is green") {
		t.Errorf("the window shows the answer once: %v", window.got)
	}
}

// A check naming an agent the gateway does not have never runs as the default.
func TestAScheduledCheckWithNoSuchAgentIsRefusedInTheWindow(t *testing.T) {
	s, window, jobs := cronTestServer(t)
	job := &config.CronJob{ID: "poll-2", AgentID: "ghost", Message: "is CI green?", SessionKey: cronTestSession}
	if err := s.executeCronJob(context.Background(), job, "main", "agent:main:cron:poll-2"); err == nil {
		t.Fatal("want an error")
	}
	if len(jobs) != 0 {
		t.Fatal("it ran as another agent")
	}
	if len(window.got) != 1 || !strings.Contains(window.got[0], "Cron poll-2 — stopped") {
		t.Fatalf("the window says why, once: %v", window.got)
	}
}

// An agent of the config with no stored row runs as before.
func TestAScheduledCheckOfAConfigAgentStillRuns(t *testing.T) {
	s, _, _ := cronTestServer(t)
	for _, named := range []string{"main", ""} {
		got, tools, err := s.cronJobAgent(context.Background(), &config.CronJob{ID: "j", AgentID: named}, "main")
		if err != nil || got != "main" || len(tools) != 0 {
			t.Errorf("%q: %q %v %v", named, got, tools, err)
		}
	}
}

// An answer that wakes nobody because of an error says so in the window.
func TestAFailedWakeIsShownInTheWindow(t *testing.T) {
	s, window, _ := cronTestServer(t)
	s.postCronAnswer(context.Background(), &config.CronJob{ID: "poll-3", SessionKey: cronTestSession}, "ghost", "CI is green")
	if len(window.got) != 2 || !strings.Contains(window.got[1], "ghost was not woken") {
		t.Fatalf("got %v", window.got)
	}
}
