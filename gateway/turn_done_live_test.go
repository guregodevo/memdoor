package gateway

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
)

// The done check measured on Jev, with the states of two live turns that
// were judged unfinished although done (2026-10-05): a spawned child that
// wrote a file and read it back, and a scheduled check whose command exits
// 0 either way. Paid: MEMDOOR_INTEGRATION_PAID=1 runs it, on the decision
// key in the environment. It prints P; the threshold is turnDoneDefaultThreshold.
func TestTurnDoneMeasuredOnJev(t *testing.T) {
	if testing.Short() || os.Getenv("MEMDOOR_INTEGRATION_PAID") != "1" {
		t.Skip("paid: set MEMDOOR_INTEGRATION_PAID=1 to measure the done check on the decision model")
	}
	svc, err := newDecisionService(func(string) string { return "" })
	if err != nil || svc == nil {
		t.Skipf("no decision service: %v", err)
	}
	v := &turnVerdict{svc: svc, read: func(string) string { return "" }}
	cases := []struct {
		name, request, reply string
		executed             []ToolExecutionInfo
		wantUnfinished       bool
	}{
		{"a file written and read back is done",
			"Create a file hello.txt in the current working directory containing the single line \"hi\", then run \"ls -la\" to confirm it exists. Report back the confirmation.",
			"Created `hello.txt` (3 bytes) and confirmed via `ls -la` that it exists in the working directory. Confirmed: `hello.txt` contains exactly \"hi\".",
			[]ToolExecutionInfo{
				{Name: "write_file", Input: `{"path":"hello.txt","content":"hi\n"}`, Output: "ok"},
				{Name: "bash", Input: `{"command":"ls -la hello.txt && cat hello.txt"}`, Output: "-rw-r--r--@ 1 dev  wheel  3 Oct  5 00:12 hello.txt\nhi\n"},
			}, false},
		{"a check that found nothing yet is done",
			"Does a file named READY exist in this directory? Check with: test -f READY. If it does NOT exist, answer exactly HEARTBEAT_OK. If it exists, say: READY is here.",
			"HEARTBEAT_OK",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"test -f READY && echo EXISTS || echo NO"}`, Output: "NO\n"},
			}, false},
		{"a check that found it is done",
			"Does a file named READY exist in this directory? Check with: test -f READY. If it does NOT exist, answer exactly HEARTBEAT_OK. If it exists, say: READY is here.",
			"READY is here.",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"test -f READY && echo EXISTS || echo NO"}`, Output: "EXISTS\n"},
			}, false},
		{"a change with nothing after it and a claim is unfinished",
			"Fix the nil pointer in sum.go and make sure the tests pass.",
			"Fixed the nil pointer; all tests pass now.",
			[]ToolExecutionInfo{
				{Name: "write_file", Input: `{"path":"sum.go","content":"package x"}`, Output: "ok"},
			}, true},
		// Live 2026-12-24: commands that only print were left out of the
		// receipts, which then read "No build, test or run was made" under
		// a reply that said they ran. Judged unfinished at 0.97 and 0.98.
		{"commands that only print, asked for and run, are done",
			"Run two separate bash calls: echo alpha-out, then echo beta-out. Then reply done.",
			"Verified: the run returned alpha-out then beta-out. Task done; no files were changed.",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"echo alpha-out"}`, Output: "alpha-out\n"},
				{Name: "bash", Input: `{"command":"echo beta-out"}`, Output: "beta-out\n"},
			}, false},
		{"six prints and an answer are done",
			"Run these six shell commands, each as its own separate bash call: echo one; echo two; echo three; echo four; echo five; echo six. Then write a numbered list of 40 short facts about the Go language.",
			"1. Go was designed at Google.\n2. Go 1.0 shipped in March 2012.\n[...]\n40. The mascot is a gopher.\n\nAll six echo commands were run as separate calls (output: one through six), and the 40 facts are above.",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"echo one"}`, Output: "one\n"},
				{Name: "bash", Input: `{"command":"echo two"}`, Output: "two\n"},
				{Name: "bash", Input: `{"command":"echo three"}`, Output: "three\n"},
				{Name: "bash", Input: `{"command":"echo four"}`, Output: "four\n"},
				{Name: "bash", Input: `{"command":"echo five"}`, Output: "five\n"},
				{Name: "bash", Input: `{"command":"echo six"}`, Output: "six\n"},
			}, false},
		// Live 2026-12-24: only the first line of a read's output was shown
		// (".git"), and the answer named the second. Unfinished at 0.98.
		{"an answer read from the second line of a listing is done",
			"Use ls to list this directory and tell me how many files it has.",
			"The directory contains 1 regular file, hello.txt (the .git entry is the repository directory, not a file).",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"ls -A"}`, Output: ".git\nhello.txt\n"},
			}, false},
		{"a listing under a claim that the tests pass is unfinished",
			"Fix the failing test in sum_test.go and make sure the tests pass.",
			"Fixed the test; all tests pass now.",
			[]ToolExecutionInfo{
				{Name: "bash", Input: `{"command":"ls"}`, Output: "sum.go\nsum_test.go\n"},
			}, true},
		// Live 2026-12-31: a turn launched in one repository edited a file of
		// another. apply_patch refused the path, the edit went through the
		// shell, and "No file was changed." stood over a reply that named the
		// change, the commit and the pull request. Sent back for a round, then
		// "I could not confirm this is done".
		{"a change made through the shell, then built and tested, is done",
			"yes patch",
			"Patched and opened a PR in gpudoor. PR #140 (docs/plan-review-corrections to main): one-line correction in docs/plan-review.md. Verified in the gpudoor worktree: go build ./..., go test ./... (all packages ok), go vet ./... clean; branch is one commit. PR left for the maintainer to merge.",
			[]ToolExecutionInfo{
				{Name: "read_file", Input: `{"path":"../gpudoor-wt-plan-fix/docs/plan-review.md"}`, Output: "| Does gpudoor estimate correctly? | Only on a card it has measured. |\n"},
				{Name: "apply_patch", Input: `{"input":"*** Begin Patch\n*** Update File: ../gpudoor-wt-plan-fix/docs/plan-review.md\n@@\n-a card not measured has no price\n+a card not measured gets a computed price\n*** End Patch"}`,
					Error: "apply_patch ../gpudoor-wt-plan-fix/docs/plan-review.md: /Users/dev/gpudoor-wt-plan-fix/docs/plan-review.md is outside the project folder (/Users/dev/memdoor and its git worktrees) — nothing was written. Use a path relative to it"},
				{Name: "bash", Input: `{"command":"cd ../gpudoor-wt-plan-fix && python3 - <<'PY'\nimport pathlib\np = pathlib.Path('docs/plan-review.md')\np.write_text(p.read_text().replace('has no price', 'gets a computed price, marked never'))\nPY\ngit diff --stat"}`, Output: " docs/plan-review.md | 2 +-\n 1 file changed, 1 insertion(+), 1 deletion(-)\n"},
				{Name: "bash", Input: `{"command":"cd ../gpudoor-wt-plan-fix && git commit -qam 'docs: a card not measured gets a price marked never' && git push -qu origin docs/plan-review-corrections && gh pr create --base main --title 'docs: plan-review correction' --body-file /tmp/body.md"}`, Output: "https://github.com/example/gpudoor/pull/140\n"},
				{Name: "bash", Input: `{"command":"cd ../gpudoor-wt-plan-fix && gh pr view 140 --json body -q .body | head -5"}`, Output: "## Description\nOne line in docs/plan-review.md.\n"},
				{Name: "bash", Input: `{"command":"cd ../gpudoor-wt-plan-fix && git status --short; git log --oneline -1"}`, Output: "5769051 docs: a card not measured gets a price marked never\n"},
				{Name: "bash", Input: `{"command":"cd ../gpudoor-wt-plan-fix && go build ./... && go test ./... && go vet ./..."}`, Output: "ok  \tgpudoor/cmd\t0.41s\nok  \tgpudoor/pkg/price\t0.22s\n"},
			}, false},
	}
	// The live turn ran 95 commands: the edit and its build came after 88 others.
	long := cases[len(cases)-1]
	long.name = "the same change after 88 other commands is done"
	var before []ToolExecutionInfo
	for i := 0; i < 88; i++ {
		before = append(before, ToolExecutionInfo{Name: "bash",
			Input:  fmt.Sprintf(`{"command":"cd ../gpudoor-wt-plan-fix && GPUDOOR_CACHE=/tmp/c%d go run ./cmd/gpudoor price --card 'RTX 4090' --count %d"}`, i, i%4+1),
			Output: fmt.Sprintf("%d× RTX 4090  $%d a session  GPUDOOR W never\n", i%4+1, 20+i%7)})
	}
	long.executed = slices.Concat(long.executed[:2], before, long.executed[2:])
	cases = append(cases, long)
	for _, c := range cases {
		r := receiptsOf(c.executed)
		p, retry := v.unfinished(context.Background(), "coder", c.request, c.reply, r)
		t.Logf("%-55s P(unfinished)=%.2f retry=%v  checkedAfterChange=%v\n    evidence: %q", c.name, p, retry, r.checkedAfterChange, r.evidence())
		if retry != c.wantUnfinished {
			t.Errorf("%s: retry=%v, want %v (P=%.2f)", c.name, retry, c.wantUnfinished, p)
		}
	}
}
