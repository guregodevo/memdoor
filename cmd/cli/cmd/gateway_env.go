package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"memdoor/pkg/shared"
)

// envFileFlag is how the launchd service names ~/.memdoor/env.
const envFileFlag = "env-file"

// parseEnvFile reads KEY=value lines as systemd's EnvironmentFile does for the
// cases a key needs: blank lines and # or ; comments are skipped, one pair of
// quotes around the value is dropped, nothing is expanded. A leading `export`
// is accepted, because these lines are copied from a shell's profile. bad holds
// the numbers of the lines it could not read, not the lines: they can hold a key.
func parseEnvFile(text string) (vars map[string]string, bad []int) {
	vars = map[string]string{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		name, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, " \t") {
			bad = append(bad, i+1)
			continue
		}
		value = strings.TrimSpace(value)
		if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
			value = value[1 : n-1]
		}
		vars[name] = value
	}
	return vars, bad
}

// readEnvFile is the file's variables; a file that is not there has none. What
// it cannot read is said and skipped: the service manager starts the gateway
// again each time it stops, so a typo here must not stop it.
func readEnvFile(path string) map[string]string {
	raw, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "  ⚠ %v\n", err)
		}
		return nil
	}
	vars, bad := parseEnvFile(string(raw))
	for _, n := range bad {
		fmt.Fprintf(os.Stderr, "  ⚠ %s: line %d is not NAME=value, skipped\n", path, n)
	}
	return vars
}

func loadEnvFile(path string) {
	for name, value := range readEnvFile(path) {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintf(os.Stderr, "  ⚠ %s: %s: %v\n", path, name, err)
		}
	}
}

// shellOnlyKeys are the connected providers whose key the running gateway has
// from its environment and the service would not: "openai (OPENAI_API_KEY)".
func shellOnlyKeys(rows []providerRow, service map[string]string) []string {
	var out []string
	for _, p := range rows {
		name, fromEnv := strings.CutPrefix(p.KeySource, "env ")
		if p.Connected && fromEnv && service[name] == "" {
			out = append(out, fmt.Sprintf("%s (%s)", p.ID, name))
		}
	}
	return out
}

// warnShellOnlyKeys names the providers the install is about to disconnect.
// It reads the gateway the service replaces, so only when that is the one the
// CLI talks to.
func warnShellOnlyKeys(port int) {
	if p, local := localGatewayPort(); !local || p != strconv.Itoa(port) {
		return
	}
	file := shared.MemdoorHome(serviceEnvFile)
	lost := shellOnlyKeys(listProviders(), readEnvFile(file))
	if len(lost) == 0 {
		return
	}
	fmt.Println("  ⚠ these providers have their key from a shell only, and the service will not see it:")
	for _, l := range lost {
		fmt.Println("      " + l)
	}
	fmt.Printf("    keep each with `memdoor connect <provider>`, or put NAME=value lines in %s (chmod 600) and run the install again\n", file)
}

// lostSessionLine says what is wrong with a gateway that lost its login
// session, and what brings it back. A restart in place would not: the process
// keeps the session it has.
func lostSessionLine(pid int) string {
	restart := fmt.Sprintf("kill %d, then start memdoor from a new terminal window", pid)
	if _, local := localGatewayPort(); !local {
		restart = "on that machine, " + restart
	} else if serviceState() == "running" {
		restart = fmt.Sprintf("launchctl kickstart -k %s/%s", launchdTarget(), launchdLabel)
	}
	return "the gateway lost the login session it was started from: ssh, DNS, gh and the keychain fail for every agent on it. Restart it once its runs are done: " + restart
}

// warnLostSession says it at the doors, before the turn that would fail.
func warnLostSession(c *Client) {
	var st struct {
		PID  int  `json:"pid"`
		Lost bool `json:"login_session_lost"`
	}
	if c.GetJSON("/api/status", &st) == nil && st.Lost {
		fmt.Fprintln(os.Stderr, "⚠ "+lostSessionLine(st.PID))
	}
}
