package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"memdoor/pkg/shared"
)

// memdoorllmReleaseURL is where memdoorllm's latest release keeps its files: the
// installer, each build, and each build's sha256.
const memdoorllmReleaseURL = "https://github.com/guregodevo/memdoorllm/releases/latest/download/"

// memdoorllmRecordFile keeps the checksum of the memdoorllm build memdoor last
// installed. A Mac build is a tarball, so the binary's own checksum says
// nothing about the release; the record does.
const memdoorllmRecordFile = "memdoorllm-release.sha256"

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// memdoorllmAsset is the release file memdoorllm's installer fetches on goos/goarch,
// "" where memdoorllm has no build.
func memdoorllmAsset(goos, goarch string) string {
	switch {
	case goos == "linux" && (goarch == "amd64" || goarch == "arm64"):
		return "memdoorllm-linux-" + goarch
	case goos == "darwin" && goarch == "arm64":
		return "memdoorllm-darwin-arm64.tar.gz"
	}
	return ""
}

// memdoorllmRelease compares the memdoorllm about to be started with the latest
// release. A zero value checks nothing.
type memdoorllmRelease struct {
	home      string                   // where memdoorllm's installer puts the binary
	installed func(path string) string // the release checksum of the memdoorllm at path, "" when unknown
	latest    func() string            // the latest release's checksum, "" when unreachable
	record    func(sum string)         // keeps the checksum of what the installer put in place
	say       func(string)
}

// memdoorllmVerdict is what to do with the memdoorllm found on PATH.
type memdoorllmVerdict int

const (
	memdoorllmKeep  memdoorllmVerdict = iota // current, or nothing to compare it with
	memdoorllmRenew                          // older, and where the installer puts it: run the installer
	memdoorllmTell                           // older, put there some other way: say how to update
)

// memdoorllmAge decides from the checksum of the memdoorllm at path (have) and of the
// latest release (latest), either "" when unknown, and whether path is where
// the installer puts memdoorllm. The line is what to tell the person, "" for nothing.
func memdoorllmAge(path, have, latest string, ours bool) (memdoorllmVerdict, string) {
	switch {
	case latest == "":
		return memdoorllmKeep, "· memdoorllm's latest release could not be read; keeping " + path + "\n"
	case have == "":
		return memdoorllmKeep, "· cannot tell which memdoorllm release " + path + " is; the latest installs with: " + memdoorllmInstall + "\n"
	case have == latest:
		return memdoorllmKeep, ""
	case ours:
		return memdoorllmRenew, "· a newer memdoorllm is out; updating " + path + "\n"
	}
	return memdoorllmTell, "· a newer memdoorllm is out; " + path + " was not put there by its installer, so it stays. Update it the way it was installed, or: " + memdoorllmInstall + "\n"
}

func (r memdoorllmRelease) checks() bool { return r.latest != nil }

func (r memdoorllmRelease) tell(line string) {
	if line != "" && r.say != nil {
		r.say(line)
	}
}

// keep records the latest release's checksum once its installer has run.
func (r memdoorllmRelease) keep(latest string) {
	if latest == "" && r.checks() {
		latest = r.latest()
	}
	if latest != "" && r.record != nil {
		r.record(latest)
	}
}

// renew updates the memdoorllm at path when it is older than the latest release
// and the installer put it there. A failed check or update keeps it: the
// connect goes on with the memdoorllm there is.
func (r memdoorllmRelease) renew(run runShell, path string) {
	if !r.checks() {
		return
	}
	latest := r.latest()
	have := ""
	if latest != "" {
		have = r.installed(path)
	}
	verdict, line := memdoorllmAge(path, have, latest, filepath.Clean(path) == filepath.Clean(r.home))
	r.tell(line)
	if verdict != memdoorllmRenew {
		return
	}
	if err := run(memdoorllmInstall, nil); err != nil {
		r.tell("✗ the memdoorllm update did not finish (" + err.Error() + "); keeping " + path + "\n")
		return
	}
	r.keep(latest)
}

// thisMemdoorllmRelease checks against the release built for this machine.
func thisMemdoorllmRelease(say func(string)) memdoorllmRelease {
	asset := memdoorllmAsset(runtime.GOOS, runtime.GOARCH)
	if asset == "" {
		return memdoorllmRelease{}
	}
	home, _ := os.UserHomeDir()
	ours := filepath.Join(home, ".local", "bin", "memdoorllm")
	record := shared.MemdoorHome(memdoorllmRecordFile)
	return memdoorllmRelease{
		home: ours,
		installed: func(path string) string {
			if !strings.HasSuffix(asset, ".tar.gz") {
				return fileSHA256(path)
			}
			if filepath.Clean(path) != ours {
				return ""
			}
			b, _ := os.ReadFile(record)
			return checksumIn(string(b))
		},
		latest: func() string { return releaseSHA256(memdoorllmReleaseURL + asset + ".sha256") },
		record: func(sum string) {
			_ = os.MkdirAll(filepath.Dir(record), 0o755)
			_ = os.WriteFile(record, []byte(sum+"\n"), 0o644)
		},
		say: say,
	}
}

// checksumIn is the first field of a sha256 line ("<hex>  <file>"), "" when
// it is not one.
func checksumIn(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 || !sha256Hex.MatchString(f[0]) {
		return ""
	}
	return f[0]
}

func fileSHA256(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func releaseSHA256(url string) string {
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(url)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return checksumIn(string(b))
}
