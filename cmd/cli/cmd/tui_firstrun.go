package cmd

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"memdoor/cmd/tui/ui"
	"memdoor/pkg/shared"
)

// THE FIRST COMMAND IS `memdoor tui` (the maintainer, 2026-10-08: "it should be 100%
// frictionless"). A stranger walk on a clean machine found three walls
// between the installer and a first answer, and the logs agreed: about
// twenty installs on 2026-10-07, not one TUI opened. The installer's PATH
// was not the shell's; `memdoor setup` asked a solo developer for an admin
// email and password; and a key exported after setup never reached the
// gateway setup had already started, so the TUI said "no model configured"
// to someone who had done exactly what it said. This file removes the last
// two: the TUI sets the machine up on its first run, and hands a key the
// shell holds to the gateway Memdoor started.

// gatewayPidFile holds the pid of the gateway Memdoor started itself
// (ensureGatewayRunning), the only one it may restart.
const gatewayPidFile = "gateway.pid"

// localGatewayPort is the port of the gateway the CLI talks to, and whether
// that gateway is on this machine.
func localGatewayPort() (string, bool) {
	if sshDoorUp != nil { // a tunnel's end is local; the gateway is not
		return "", false
	}
	u, err := url.Parse(gatewayAddr)
	if err != nil {
		return "", false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", false
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return port, true
}

// portTaken names what the CLI reads to go elsewhere: MEMDOOR_GATEWAY or
// --gateway, where the gateway it starts listens. It said MEMDOOR_PORT, which
// only the installer and the ssh door read (#123): run as told, the window
// went back to the same port.
func portTaken(port string) error {
	other := "18790"
	if n, err := strconv.Atoi(port); err == nil && n > 0 && n < 65535 {
		other = strconv.Itoa(n + 1)
	}
	return fmt.Errorf("port %s is taken by something that is not a Memdoor gateway: stop it, or start Memdoor on another port, e.g. MEMDOOR_GATEWAY=http://localhost:%s memdoor (or --gateway localhost:%s)", port, other, other)
}

// firstRunReady leaves a machine that has never run Memdoor with a running
// gateway, a workspace and a session, without a question: the local user is
// generated (~/.memdoor/local-login, the same file the Pro sign-in writes).
// A machine that HAS been set up keeps its own messages: a gateway whose
// first user exists is never taken over from here. Then a key this shell
// holds reaches the gateway Memdoor started without it, at EVERY door: a
// first keyless `memdoor run`, then `export KEY` and `memdoor run` again,
// said "no model yet" a second time while the window would have worked
// (found 2026-10-21, the negative-path pass on Show HN day).
func firstRunReady() error {
	if err := machineReady(); err != nil {
		return err
	}
	c := NewClient()
	handShellKeyToGateway(c)
	warnLostSession(c)
	return nil
}

func machineReady() error {
	if port, local := localGatewayPort(); local {
		// Something else on the port (a dev server, a stale process)
		// answers HTTP but not as a gateway: said at once, before a start
		// that cannot bind and a 15 s wait that ended in that program's
		// HTML error page.
		taken := portTaken(port)
		if !gatewayReachable() && portAnswers(port) {
			return taken
		}
		ensureGatewayRunning()
		if !gatewayReachable() && portAnswers(port) {
			return taken
		}
	}
	if sessionProblem() == nil && !sessionRefused() {
		return nil
	}
	renewal := renewLocalSession()
	if renewal == nil {
		return nil
	}
	if errors.Is(renewal, errHostKeyRefused) {
		return strangerGateway()
	}
	if sshDoorUp != nil && sshRenewSession() == nil {
		return nil
	}
	if _, err := loadCredentials(); err == nil {
		if p := sessionProblem(); p != nil {
			return withRefusedRenewal(p, renewal)
		}
		return fmt.Errorf("%s refused this host's session, and signing in again failed: %v", normalizeGateway(gatewayKey()), renewal)
	}
	var status struct {
		Initialized bool `json:"initialized"`
	}
	if err := NewClient().GetJSON("/api/setup/status", &status); err != nil || status.Initialized {
		return sessionProblem()
	}
	fmt.Fprintln(os.Stderr, "Setting up this machine (once)…")
	if ok, why := ensureLocalEngine(localUserEmail(), "Memdoor"); !ok {
		return fmt.Errorf("could not set this machine up: %s", why)
	}
	if slug, _, found := resolveWorkspaceSlug(); found {
		workspaceSlug = slug
	} else if only, single := soleWorkspace(); single {
		workspaceSlug = only
	}
	return nil
}

// sessionRefused reports whether the gateway on this host refuses the
// session saved for it. A session is refused before it runs out when the
// gateway on the port was started from another home: a test run's gateway
// held :18789, and the window told a person who never had a password to run
// `memdoor auth login-direct` (2026-11-13).
func sessionRefused() bool {
	if _, local := localGatewayPort(); !local {
		return false
	}
	if _, err := loadCredentials(); err != nil {
		return false
	}
	resp, err := NewClient().Get("/api/auth/whoami")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusUnauthorized
}

// strangerGateway is the message for a gateway on this host's port that
// refused this host's key: it was started from another home, and no
// password helps. Stopped, it gives the port back to Memdoor's own.
func strangerGateway() error {
	port, _ := localGatewayPort()
	held := "a gateway"
	var st struct {
		PID int `json:"pid"`
	}
	if NewClient().GetJSON("/api/status", &st) == nil && st.PID > 0 {
		held = fmt.Sprintf("a gateway (pid %d)", st.PID)
	}
	return fmt.Errorf("port %s is held by %s started from another home directory. It does not hold this host's key (~/.memdoor/%s), so it cannot sign you in. Stop it and run memdoor again: your own gateway starts by itself", port, held, hostKeyFile)
}

// withRefusedRenewal adds to a lapsed session's message that the generated
// login was tried. Without it the person read "your session expired: run
// login-direct" while ~/.memdoor/local-login sat there and the gateway had
// refused it (2026-11-06): the renewal looked as if it had never run.
func withRefusedRenewal(problem, renewal error) error {
	if problem == nil || renewal == nil || errors.Is(renewal, errNoGeneratedLogin) {
		return problem
	}
	if _, local := localGatewayPort(); !local {
		return problem
	}
	return fmt.Errorf("%w; %v", problem, renewal)
}

// localUserEmail names this machine's own user. Nobody signs in with it by
// hand: the password is generated and kept in ~/.memdoor/local-login.
func localUserEmail() string {
	name := "you"
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = strings.ToLower(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
				return r
			}
			return -1
		}, u.Username))
		if name == "" {
			name = "you"
		}
	}
	return name + "@localhost"
}

// providerKeyInShell is the first provider key this shell holds, by the
// variable it is under, or "" when it holds none.
func providerKeyInShell() string {
	vars := []string{"OPEN_ROUTER_API_KEY", "OPENROUTER_API_KEY"}
	for _, k := range ui.ConnectKinds {
		if k.KeyVar != "" && k.API != "decisions" {
			vars = append(vars, k.KeyVar)
		}
	}
	for _, v := range vars {
		if strings.TrimSpace(os.Getenv(v)) != "" {
			return v
		}
	}
	return ""
}

// handShellKeyToGateway restarts the gateway Memdoor started when it has no
// model and this shell holds a provider key: the gateway reads keys from its
// environment when it starts, so a key exported after it started never
// arrived. A gateway with no model runs no turn, so nothing is cut short. A
// gateway a person started by hand, or one that does not report the pid
// Memdoor recorded, is never touched; the window then says what to do.
func handShellKeyToGateway(c *Client) {
	if readBrain(c).State != "none" {
		return
	}
	keyVar := providerKeyInShell()
	if keyVar == "" {
		return
	}
	port, local := localGatewayPort()
	if !local {
		return
	}
	b, err := os.ReadFile(shared.MemdoorHome(gatewayPidFile))
	if err != nil {
		if serviceInstalled() {
			// A service is not restarted to pick up a shell's key: the key
			// goes where the service reads it.
			fmt.Fprintf(os.Stderr, "  → %s is set in this shell, and the gateway runs as a service that cannot see it: memdoor connect <provider> keeps the key where it can\n", keyVar)
		}
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return
	}
	var st struct {
		PID int `json:"pid"`
	}
	if c.GetJSON("/api/status", &st) != nil || st.PID != pid {
		return
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if p.Signal(os.Interrupt) != nil {
		_ = p.Kill()
	}
	for i := 0; i < 40 && portAnswers(port); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if portAnswers(port) {
		return
	}
	ensureGatewayRunning()
	if readBrain(c).State != "none" {
		fmt.Fprintf(os.Stderr, "✓ The engine now runs on your %s.\n", keyVar)
	}
}

// portAnswers reports whether something listens on the local port.
func portAnswers(port string) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
