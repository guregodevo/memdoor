package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"memdoor/pkg/sandbox"
)

// The file lock (file_lock.go) is keyed on filepath.Abs of the path it is GIVEN.
// That only serialises writers when every writer is given the same key for the
// same file. Two of the writers are not:
//
//  1. WriteFileWithContext locks params.Path (the VIRTUAL sandbox path) but
//     writes realPath (the RESOLVED path). Two different strings, two mutexes.
//  2. apply_patch locks hunks[i].path but writes a Move's destination, which is
//     never added to its target list.
//
// Both are shown below as a held lock the writer walks straight through.

// TestWriteFileWithContextLocksThePathItWrites holds the lock on the file the
// sandbox writer actually writes and shows the call returning anyway.
func TestWriteFileWithContextLocksThePathItWrites(t *testing.T) {
	ctx := sandbox.SandboxContext{
		WorkspaceID:      "w",
		ChannelID:        uuid.New(),
		InitiatingUserID: uuid.New(),
		CurrentAgentID:   "a",
		AgentScope:       sandbox.ScopeUser,
	}
	virtual := "/user/" + ctx.InitiatingUserID.String() + "/lock-probe.txt"
	real, err := ctx.ResolvePath(virtual)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Remove the probe file AND the sandbox dir it was written into: every run
	// makes a fresh uuid directory under ~/.memdoor/sandbox/user/ otherwise.
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(real)) })

	in, _ := json.Marshal(map[string]string{"path": virtual, "content": "after"})

	unlock := LockFiles(real) // the lock a writer of the SAME FILE holds

	done := make(chan error, 1)
	go func() {
		_, werr := WriteFileWithContext(in, ctx)
		done <- werr
	}()
	select {
	case werr := <-done:
		unlock()
		t.Fatalf("WriteFileWithContext wrote %s while that file was locked (err=%v) — it locks the virtual path %q, not the path it writes",
			real, werr, virtual)
	case <-time.After(200 * time.Millisecond):
		// Blocked, as a shared key requires.
	}
	// Release and WAIT for the writer to finish before the test returns: its
	// cleanup removes the sandbox directory, and a goroutine still writing into
	// it fails that cleanup.
	unlock()
	if werr := <-done; werr != nil {
		t.Fatalf("WriteFileWithContext after the release: %v", werr)
	}
}

// TestApplyPatchMoveLocksTheDestination holds the lock on a Move's destination
// and shows the move landing anyway.
func TestApplyPatchMoveLocksTheDestination(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.go")
	dst := filepath.Join(dir, "b.go")
	if err := os.WriteFile(src, []byte("package m\n\nvar A = 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("package m\n\nvar B = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The "***" markers are spelled with unicode escapes so this file's own
	// text does not look like a patch to apply_patch.
	patch := "\u002a\u002a\u002a Begin Patch\n" +
		"\u002a\u002a\u002a Update File: a.go\n" +
		"\u002a\u002a\u002a Move to: b.go\n" +
		"@@\n-var A = 100\n+var A = 1000\n" +
		"\u002a\u002a\u002a End Patch"
	in, _ := json.Marshal(map[string]string{"input": patch, "cwd": dir})

	unlock := LockFiles(dst) // the lock a concurrent writer of the destination holds

	done := make(chan error, 1)
	go func() {
		_, perr := ApplyPatch(in)
		done <- perr
	}()
	select {
	case perr := <-done:
		unlock()
		t.Fatalf("apply_patch moved onto %s while it was locked (err=%v) — a Move's destination is not in the patch's target list", dst, perr)
	case <-time.After(200 * time.Millisecond):
		// Blocked, as a shared key requires.
	}
	// Release and WAIT for the writer to finish before the test returns:
	// t.TempDir's cleanup removes the tree, and a goroutine still writing into
	// it fails the cleanup ("directory not empty").
	unlock()
	if perr := <-done; perr != nil {
		t.Fatalf("apply_patch move after the release: %v", perr)
	}
}

// TestConcurrentApplyPatchAndEditFileSerialize is the CONTROL: the two writers
// that DO share a key (apply_patch resolves its target against cwd; the gateway
// hands edit_file an absolute path under the same cwd) lose nothing.
func TestConcurrentApplyPatchAndEditFileSerialize(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.go")
	const base = "package m\n\nvar A = 100\nvar B = 2\nvar C = 3\n"
	if err := os.WriteFile(file, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}

	patchIn, _ := json.Marshal(map[string]string{
		"input": "\u002a\u002a\u002a Begin Patch\n\u002a\u002a\u002a Update File: a.go\n@@\n-var A = 100\n+var A = 1000\n\u002a\u002a\u002a End Patch",
		"cwd":   dir,
	})
	editIn, _ := json.Marshal(map[string]string{
		"file_path":  file,
		"old_string": "var C = 3",
		"new_string": "var C = 30",
	})

	var wg sync.WaitGroup
	wg.Add(2)
	var patchErr, editErr error
	go func() { defer wg.Done(); _, patchErr = ApplyPatch(patchIn) }()
	go func() { defer wg.Done(); _, editErr = EditFile(editIn) }()
	wg.Wait()

	if patchErr != nil {
		t.Fatalf("apply_patch: %v", patchErr)
	}
	if editErr != nil {
		t.Fatalf("edit_file: %v", editErr)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "var A = 1000") {
		t.Fatalf("apply_patch's edit was lost:\n%s", got)
	}
	if !strings.Contains(string(got), "var C = 30") {
		t.Fatalf("edit_file's edit was lost:\n%s", got)
	}
}

// TestSandboxWriteAndEditFileNeverBlend is the consequence test.
//
// A sandbox write and an edit_file on the same real file interleave when they
// hold different lock keys. Neither serial order can leave "var B = 22" (the
// edit) beside "var A = 100" (the sandbox write lost): sandbox-last gives A=99,
// edit-last-after-sandbox gives both. A state holding the edit while missing the
// sandbox's change is only reachable by interleaving — the lost update.
func TestSandboxWriteAndEditFileNeverBlend(t *testing.T) {
	ctx := sandbox.SandboxContext{
		WorkspaceID:      "w",
		ChannelID:        uuid.New(),
		InitiatingUserID: uuid.New(),
		CurrentAgentID:   "a",
		AgentScope:       sandbox.ScopeUser,
	}
	virtual := "/user/" + ctx.InitiatingUserID.String() + "/blend-probe.go"
	real, err := ctx.ResolvePath(virtual)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(real)) })

	const base = "package m\n\nvar A = 100\nvar B = 2\n"
	sbIn, _ := json.Marshal(map[string]string{
		"path":    virtual,
		"content": "package m\n\nvar A = 99\nvar B = 2\n",
	})
	edIn, _ := json.Marshal(map[string]string{
		"file_path":  real,
		"old_string": "var B = 2",
		"new_string": "var B = 22",
	})

	blended := 0
	for i := 0; i < 60; i++ {
		if err := os.WriteFile(real, []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = WriteFileWithContext(sbIn, ctx) }()
		go func() { defer wg.Done(); _, _ = EditFile(edIn) }()
		wg.Wait()

		got, err := os.ReadFile(real)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(got), "var B = 22") && !strings.Contains(string(got), "var A = 99") {
			blended++
		}
	}
	if blended > 0 {
		t.Fatalf("%d/60 runs reached a state no serial order produces (the edit kept, the sandbox write lost) — the two writers locked different keys for %s", blended, real)
	}
}

// TestSearchReplaceLocksTheAbsolutePath: search_replace locks each file on the
// path its walk yields, and its walk root is the path it is given — "." by
// default. Resolved against the process cwd instead of the workdir, that key
// differed from apply_patch's filepath.Join(workdir, name) and the two writers
// interleaved.
//
// Proof: hold the absolute-path lock apply_patch takes for the file and require
// search_replace (cwd = workdir, path = ".") to block.
func TestSearchReplaceLocksTheAbsolutePath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.go")
	// The search text is a value that exists ONLY in the temp file. With the fix
	// reverted a "." root resolves against the process cwd — the repo — and a
	// literal like "var A = 100" is then found in this very test file, so running
	// the test rewrote its own source. A random marker cannot collide.
	marker := "memdoorLockProbe" + uuid.NewString()
	if err := os.WriteFile(file, []byte("package m\n\nvar "+marker+" = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The key apply_patch would hold: the workdir-joined ABSOLUTE path. The
	// gateway injects cwd=workdir, and the path is "." by default — which is the
	// shape that used to key off the gateway's own cwd.
	unlock := LockFiles(file)

	in, _ := json.Marshal(map[string]string{
		"path":    ".",
		"cwd":     dir,
		"search":  "var " + marker + " = 1",
		"replace": "var " + marker + " = 2",
	})
	done := make(chan error, 1)
	go func() {
		_, serr := SearchReplace(in)
		done <- serr
	}()
	select {
	case serr := <-done:
		unlock()
		t.Fatalf("search_replace rewrote %s while its lock was held (err=%v) — the walk key came from the process cwd, not the workdir", file, serr)
	case <-time.After(200 * time.Millisecond):
		// Blocked, as a shared key requires.
	}
	unlock()
	if serr := <-done; serr != nil {
		t.Fatalf("search_replace after the release: %v", serr)
	}
}
