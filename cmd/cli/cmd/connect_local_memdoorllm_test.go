package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sumOld = "1111111111111111111111111111111111111111111111111111111111111111"
	sumNew = "2222222222222222222222222222222222222222222222222222222222222222"
)

func TestMemdoorllmAgeDecidesUpdateTellOrKeep(t *testing.T) {
	cases := []struct {
		name        string
		have, latst string
		ours        bool
		want        memdoorllmVerdict
		says        string
	}{
		{"current", sumNew, sumNew, true, memdoorllmKeep, ""},
		{"older, the installer's", sumOld, sumNew, true, memdoorllmRenew, "updating /h/.local/bin/memdoorllm"},
		{"older, put there another way", sumOld, sumNew, false, memdoorllmTell, "so it stays"},
		{"the release unreachable", sumOld, "", true, memdoorllmKeep, "could not be read; keeping"},
		{"this memdoorllm unknown", "", sumNew, true, memdoorllmKeep, "cannot tell which memdoorllm release"},
	}
	for _, c := range cases {
		v, line := memdoorllmAge("/h/.local/bin/memdoorllm", c.have, c.latst, c.ours)
		if v != c.want || (c.says == "") != (line == "") || !strings.Contains(line, c.says) {
			t.Errorf("%s: got %v %q, want %v saying %q", c.name, v, line, c.want, c.says)
		}
		if v == memdoorllmTell && !strings.Contains(line, memdoorllmInstall) {
			t.Errorf("%s: the line names the update command: %q", c.name, line)
		}
	}
}

// fakeRelease is a release check with no network: what is installed, the
// latest checksum, and what got recorded.
func fakeRelease(home, have, latest string, said *strings.Builder, recorded *string) memdoorllmRelease {
	return memdoorllmRelease{
		home:      home,
		installed: func(string) string { return have },
		latest:    func() string { return latest },
		record:    func(s string) { *recorded = s },
		say:       func(s string) { said.WriteString(s) },
	}
}

func TestInstallMemdoorllmUpdatesAnOldMemdoorllmOnlyWhereTheInstallerPutsIt(t *testing.T) {
	ours := "/h/.local/bin/memdoorllm"
	var ran []string
	run := func(script string, tee io.Writer) error { ran = append(ran, script); return nil }

	var said strings.Builder
	var recorded string
	if err := installMemdoorllm(run, ours, fakeRelease(ours, sumOld, sumNew, &said, &recorded)); err != nil {
		t.Fatal(err)
	}
	if want := []string{memdoorllmInstall, shellWord(ours) + " pull", shellWord(ours) + " serve --detach"}; fmt.Sprint(ran) != fmt.Sprint(want) {
		t.Fatalf("an old memdoorllm of the installer's is updated, then pulls and serves:\n got %q\nwant %q", ran, want)
	}
	if recorded != sumNew {
		t.Fatalf("the update records the release it installed: %q", recorded)
	}

	for _, c := range []struct{ path, have, latest string }{
		{ours, sumNew, sumNew},                           // current
		{"/opt/homebrew/bin/memdoorllm", sumOld, sumNew}, // older, not the installer's
		{ours, sumOld, ""},                               // release unreachable
		{ours, "", sumNew},                               // cannot tell
	} {
		ran, recorded = nil, ""
		said.Reset()
		if err := installMemdoorllm(run, c.path, fakeRelease(ours, c.have, c.latest, &said, &recorded)); err != nil {
			t.Fatal(err)
		}
		if len(ran) != 2 || ran[0] != shellWord(c.path)+" pull" || recorded != "" {
			t.Fatalf("%+v: no installer, the memdoorllm there pulls and serves: %q (recorded %q)", c, ran, recorded)
		}
	}
}

func TestAFailedMemdoorllmUpdateKeepsTheMemdoorllmThere(t *testing.T) {
	ours := "/h/.local/bin/memdoorllm"
	var ran []string
	run := func(script string, tee io.Writer) error {
		ran = append(ran, script)
		if script == memdoorllmInstall {
			return errors.New("exit status 22")
		}
		return nil
	}
	var said strings.Builder
	var recorded string
	if err := installMemdoorllm(run, ours, fakeRelease(ours, sumOld, sumNew, &said, &recorded)); err != nil {
		t.Fatalf("a failed update never fails the connect: %v", err)
	}
	if len(ran) != 3 || ran[1] != shellWord(ours)+" pull" || recorded != "" {
		t.Fatalf("after a failed update the old memdoorllm pulls and serves, nothing recorded: %q %q", ran, recorded)
	}
	if !strings.Contains(said.String(), "keeping "+ours) {
		t.Fatalf("the failure is said: %q", said.String())
	}
}

func TestAFreshInstallRecordsTheRelease(t *testing.T) {
	run := func(string, io.Writer) error { return nil }
	var said strings.Builder
	var recorded string
	if err := installMemdoorllm(run, "", fakeRelease("/h/.local/bin/memdoorllm", "", sumNew, &said, &recorded)); err != nil {
		t.Fatal(err)
	}
	if recorded != sumNew || said.Len() != 0 {
		t.Fatalf("a fresh install records the release, quietly: %q %q", recorded, said.String())
	}
}

func TestMemdoorllmAssetIsTheInstallersFile(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"linux", "amd64"}:   "memdoorllm-linux-amd64",
		{"linux", "arm64"}:   "memdoorllm-linux-arm64",
		{"darwin", "arm64"}:  "memdoorllm-darwin-arm64.tar.gz",
		{"darwin", "amd64"}:  "",
		{"windows", "amd64"}: "",
	} {
		if got := memdoorllmAsset(in[0], in[1]); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
}

func TestReleaseChecksumIsReadFromTheSha256File(t *testing.T) {
	body, status := sumNew+"  memdoorllm-linux-amd64\n", http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	if got := releaseSHA256(srv.URL); got != sumNew {
		t.Fatalf("the first field of the sha256 file: %q", got)
	}
	status = http.StatusNotFound
	if got := releaseSHA256(srv.URL); got != "" {
		t.Fatalf("a missing file is unknown: %q", got)
	}
	status, body = http.StatusOK, "<html>"
	if got := releaseSHA256(srv.URL); got != "" {
		t.Fatalf("a page that is not a checksum is unknown: %q", got)
	}

	f := filepath.Join(t.TempDir(), "memdoorllm")
	if err := os.WriteFile(f, []byte("memdoorllm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := fileSHA256(f); !sha256Hex.MatchString(got) || fileSHA256(f+"x") != "" {
		t.Fatalf("a file's checksum, \"\" for a missing one: %q", got)
	}
}
