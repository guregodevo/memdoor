// Package checkpoint keeps what a project's files were before a turn, so a
// rewind can put them back (#564).
//
// A snapshot is a git tree of the project's working tree, written to a
// repository of Memdoor's own under ~/.memdoor/checkpoints. The project's
// repository is read (its ignore rules, its objects) and never written: no
// commit, no ref, no stash, and its index is not touched. Everything a turn
// changes is caught, whatever changed it: a write tool, a patch, a command.
//
// A turn has two snapshots, before and after. What differs between them is
// what the turn changed. A restore puts back only those files, and only the
// ones still as the turn left them: a file edited since is left alone and
// named.
package checkpoint

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// ErrNoRepository: the directory is in no git repository, so nothing says
// which of its files are the project's.
var ErrNoRepository = errors.New("not in a git repository")

// Tree is a snapshot: the id of a git tree in the store.
type Tree string

// Store takes and restores snapshots of project directories.
type Store interface {
	// Root is the top of the repository dir is in: what a snapshot covers.
	Root(ctx context.Context, dir string) (string, error)
	// Snapshot records the files under root as they are now.
	Snapshot(ctx context.Context, root string) (Tree, error)
	// Restore puts back the files that differ between before and after,
	// to what they were at before. A file that is no longer as it was at
	// after is skipped.
	Restore(ctx context.Context, root string, before, after Tree) (Restored, error)
}

// Restored is what a restore did, paths relative to the root.
type Restored struct {
	Files   []string // put back, or removed when the turn had created them
	Skipped []string // changed since the turn: left alone
}

type gitStore struct {
	home string // where the stores live, one directory a project
}

// One git at a time on a store: an index has one writer.
var storeLock sync.Mutex

// NewStore keeps its snapshots under home.
func NewStore(home string) Store { return &gitStore{home: home} }

func (s *gitStore) Root(ctx context.Context, dir string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", ErrNoRepository
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil
}

func (s *gitStore) Snapshot(ctx context.Context, root string) (Tree, error) {
	storeLock.Lock()
	defer storeLock.Unlock()
	return s.snapshot(ctx, root)
}

func (s *gitStore) snapshot(ctx context.Context, root string) (Tree, error) {
	if err := s.open(ctx, root); err != nil {
		return "", err
	}
	if _, err := s.run(ctx, root, nil, "add", "--all"); err != nil {
		return "", err
	}
	out, err := s.run(ctx, root, nil, "write-tree")
	if err != nil {
		return "", err
	}
	return Tree(strings.TrimSpace(string(out))), nil
}

func (s *gitStore) Restore(ctx context.Context, root string, before, after Tree) (Restored, error) {
	storeLock.Lock()
	defer storeLock.Unlock()
	var done Restored
	turn, err := s.changed(ctx, root, before, after)
	if err != nil || len(turn) == 0 {
		return done, err
	}
	now, err := s.snapshot(ctx, root)
	if err != nil {
		return done, err
	}
	since, err := s.changed(ctx, root, after, now)
	if err != nil {
		return done, err
	}
	edited := map[string]bool{}
	for _, c := range since {
		edited[c.path] = true
	}
	var back []string
	for _, c := range turn {
		switch {
		case edited[c.path]:
			done.Skipped = append(done.Skipped, c.path)
		case c.added:
			// The turn created it: before, there was no such file.
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(c.path))); err != nil && !os.IsNotExist(err) {
				return done, err
			}
			done.Files = append(done.Files, c.path)
		default:
			back = append(back, c.path)
		}
	}
	for len(back) > 0 {
		n := min(len(back), checkoutPaths)
		args := append([]string{"checkout", string(before), "--"}, back[:n]...)
		if _, err := s.run(ctx, root, nil, args...); err != nil {
			return done, err
		}
		done.Files = append(done.Files, back[:n]...)
		back = back[n:]
	}
	return done, nil
}

// checkoutPaths is how many paths one git checkout is given: a command line
// has a length limit, and Windows' is the shortest.
const checkoutPaths = 50

type change struct {
	path  string // slash separated, relative to the root
	added bool   // in the second tree only
}

// changed lists the files that differ between two trees.
func (s *gitStore) changed(ctx context.Context, root string, a, b Tree) ([]change, error) {
	out, err := s.run(ctx, root, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-status", string(a), string(b))
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	var changes []change
	for i := 0; i+1 < len(fields); i += 2 {
		changes = append(changes, change{path: fields[i+1], added: fields[i] == "A"})
	}
	return changes, nil
}

func (s *gitStore) dir(root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(s.home, hex.EncodeToString(sum[:8]))
}

// storeAttributes turns off every conversion for the store, whatever the
// project's .gitattributes say: a snapshot holds the bytes on disk, so a
// restore writes them back as they were (line endings, LFS files).
const storeAttributes = "* -text -filter -ident -working-tree-encoding\n"

// open makes the project's store on first use.
func (s *gitStore) open(ctx context.Context, root string) error {
	dir := s.dir(root)
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := s.run(ctx, root, nil, "init", "--quiet"); err != nil {
		return err
	}
	// The project's own objects are read where they are, not copied: a file
	// that is committed there costs the store nothing.
	if out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); err == nil {
		objects := filepath.ToSlash(filepath.Join(strings.TrimSpace(string(out)), "objects"))
		_ = os.WriteFile(filepath.Join(dir, "objects", "info", "alternates"), []byte(objects+"\n"), 0o600)
	}
	return os.WriteFile(filepath.Join(dir, "info", "attributes"), []byte(storeAttributes), 0o600)
}

// run is git on the project's files with the store as its repository. The
// person's own git configuration is left out: a snapshot is the same bytes
// on every host.
func (s *gitStore) run(ctx context.Context, root string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		"-c", "core.autocrlf=false", "-c", "core.safecrlf=false", "-c", "core.fsmonitor=false",
		"-c", "gc.auto=0", "-c", "advice.addEmbeddedRepo=false", "-c", "core.longpaths=true",
	}, args...)...)
	cmd.Dir = root
	// A GIT_* variable of the gateway's own shell (an index file, a
	// directory) would point this git somewhere else.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env,
		"GIT_DIR="+s.dir(root), "GIT_WORK_TREE="+root, "GIT_LITERAL_PATHSPECS=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
