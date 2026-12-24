package gateway

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"memdoor/gateway/archive"
	"memdoor/pkg/decision"
	"memdoor/tools"
)

// hitJudge answers each question by its text: a record that names the deploy
// command holds what was asked for, any other does not.
type hitJudge struct{ fail bool }

func (j hitJudge) Evaluate(_ context.Context, req decision.Request, _ decision.Options) decision.Result {
	if j.fail {
		return decision.Unavailable(decision.ReasonProviderError, "down")
	}
	out := decision.Result{Status: decision.StatusOK, Provider: "fake", Model: "m", Answers: map[string]decision.Answer{}}
	for id, q := range req.Questions {
		p := 0.05
		if strings.Contains(q.Instructions, "make deploy-gateway") {
			p = 0.95
		}
		out.Answers[id] = decision.Answer{Kind: decision.KindBoolean, ProbabilityTrue: p, Confidence: p}
	}
	return out
}

func deployArchive(t *testing.T) string {
	t.Helper()
	store := testArchive(t)
	project := filepath.Clean("/proj/judged")
	now := time.Now().Unix()
	if _, err := store.Add([]archive.TurnRecord{
		{Session: "s1", Project: project, Time: now - 300, Role: "user", ExitStatus: archive.ExitUnknown, Text: "we should deploy the gateway some day, after the docs"},
		{Session: "s1", Project: project, Time: now - 200, Role: "tool", Tool: "bash", Command: "make deploy-gateway", ExitStatus: 0, Text: "deploy of the gateway done"},
		{Session: "s2", Project: project, Time: now - 100, Role: "assistant", ExitStatus: archive.ExitUnknown, Text: "the gateway deploy notes are in the wiki"},
	}); err != nil {
		t.Fatal(err)
	}
	return project
}

// A search's hits go through the decision model as a file read does (#479):
// the record that holds the answer is kept, the ones that only share words
// with the query are not.
func TestSessionSearchHitsAreJudged(t *testing.T) {
	project := deployArchive(t)
	tools.SetDecisionService(hitJudge{})
	t.Cleanup(func() { tools.SetDecisionService(nil) })
	out, err := sessionSearch([]byte(`{"query":"deploy gateway"}`), project)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "kept 1 of 3 hits") || !strings.Contains(out, "make deploy-gateway") || !strings.Contains(out, "p=0.95") {
		t.Fatalf("the judged result should keep the deploy command only:\n%s", out)
	}
	if strings.Contains(out, "1. ") && strings.Contains(out, "2. ") {
		t.Fatalf("one hit was kept, two are listed:\n%s", out)
	}
}

// With no decision model the search is what it was. With one that fails, the
// hits come back as the archive ranked them and the failure is said in one
// line.
func TestSessionSearchHitsUnjudgedWithoutAJudge(t *testing.T) {
	project := deployArchive(t)
	tools.SetDecisionService(nil)
	out, err := sessionSearch([]byte(`{"query":"deploy gateway"}`), project)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "3 hit(s)") || strings.Contains(out, "unjudged (") || strings.Contains(out, "kept ") {
		t.Fatalf("no judge: all three hits, as before, and no note:\n%s", out)
	}
	tools.SetDecisionService(hitJudge{fail: true})
	t.Cleanup(func() { tools.SetDecisionService(nil) })
	if out, err = sessionSearch([]byte(`{"query":"deploy gateway"}`), project); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "3 hit(s)") || !strings.Contains(out, "unjudged (") {
		t.Fatalf("a failed judge: all three hits, and the reason:\n%s", out)
	}
}

// The person's own search (CLI, /search) is not judged: it shows what matched.
func TestThePersonsSearchIsNotJudged(t *testing.T) {
	project := deployArchive(t)
	tools.SetDecisionService(hitJudge{})
	t.Cleanup(func() { tools.SetDecisionService(nil) })
	hits, err := sessionArchive().Search(archive.Query{Text: "deploy gateway", Project: project})
	if err != nil {
		t.Fatal(err)
	}
	if out := renderHits(hits); !strings.Contains(out, "3 hit(s)") || strings.Contains(out, "kept") {
		t.Fatalf("got:\n%s", out)
	}
}
