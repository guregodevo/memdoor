package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestEnvFileReadsWhatAProfileHolds(t *testing.T) {
	vars, bad := parseEnvFile("# keys\n; also a comment\n\nA=1\nexport B=\"two words\"\nC='x=y'\nD=\n E = padded \r\nF=\"open\nnot a pair\nTWO WORDS=1\n")
	want := map[string]string{"A": "1", "B": "two words", "C": "x=y", "D": "", "E": "padded", "F": "\"open"}
	if !reflect.DeepEqual(vars, want) {
		t.Errorf("vars %q, want %q", vars, want)
	}
	if !reflect.DeepEqual(bad, []int{10, 11}) {
		t.Errorf("bad lines %v, want [10 11]", bad)
	}
}

// The service manager starts the gateway again each time it stops: neither a
// missing file nor a bad line may stop it.
func TestAMissingEnvFileOrABadLineLoadsTheRest(t *testing.T) {
	loadEnvFile(filepath.Join(t.TempDir(), "none"))
	f := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(f, []byte("oops\nMEMDOOR_TEST_ENV_FILE=here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEMDOOR_TEST_ENV_FILE", "before")
	loadEnvFile(f)
	if got := os.Getenv("MEMDOOR_TEST_ENV_FILE"); got != "here" {
		t.Errorf("got %q, want the file's value", got)
	}
}

func TestShellOnlyKeysAreTheOnesTheServiceLoses(t *testing.T) {
	rows := []providerRow{
		{ID: "openai", KeySource: "env OPENAI_API_KEY", Connected: true},
		{ID: "groq", KeySource: "env GROQ_API_KEY", Connected: true},
		{ID: "gemini", KeySource: "env GEMINI_API_KEY"},
		{ID: "mine", KeySource: "providers.json", Connected: true},
	}
	got := shellOnlyKeys(rows, map[string]string{"GROQ_API_KEY": "k"})
	if want := []string{"openai (OPENAI_API_KEY)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A pid in an old file, or on the other end of a tunnel, is some other program
// here: the install stops a gateway and nothing else.
func TestOnlyAGatewayIsStopped(t *testing.T) {
	for line, want := range map[string]bool{
		"./memdoor gateway --port 18789":                        true,
		"/Users/ana/my tools/memdoor gateway":                   true,
		"/home/ana/.local/bin/memdoor gateway --host localhost": true,
		"memdoor gateway status":                                false,
		"memdoor --gateway box:18789 run hi":                    false,
		"memdoor resume":                                        false,
		"/usr/bin/vim memdoor.md":                               false,
		"other gateway --port 18789":                            false,
		"":                                                      false,
	} {
		if got := isGatewayCommand(line); got != want {
			t.Errorf("isGatewayCommand(%q) = %v, want %v", line, got, want)
		}
	}
	if isGatewayProcess(os.Getpid()) || isGatewayProcess(1) || isGatewayProcess(0) {
		t.Error("this process, init and no pid are never gateways to stop")
	}
}
