package gateway

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A GATEWAY CAN OUTLIVE THE LOGIN SESSION IT WAS STARTED FROM (#500). On macOS
// user lookup, DNS, certificate checks and the keychain are services reached
// through that session. A gateway that lost it keeps answering, and every
// command its agents run fails to reach GitHub: ssh says "No user exists for
// uid 501", curl cannot resolve a host, gh cannot verify a certificate. The
// answers all point elsewhere, so the gateway says it about itself.
//
// The user lookup is the sign that is read. It needs no network, so a laptop
// that is offline is not reported.

// loginSessionCheckEvery bounds how often a poll of /api/status runs the
// check: the route needs no token.
const loginSessionCheckEvery = 10 * time.Second

var loginSession struct {
	sync.Mutex
	at   time.Time
	lost bool
}

// loginSessionLost reports whether this process can no longer look up its own
// user, on macOS. Elsewhere a uid without a name is ordinary (a container run
// with -u) and means nothing.
func loginSessionLost() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	loginSession.Lock()
	defer loginSession.Unlock()
	if !loginSession.at.IsZero() && time.Since(loginSession.at) < loginSessionCheckEvery {
		return loginSession.lost
	}
	// A child, not os/user: that package keeps the first answer for the life
	// of the process, and would go on naming a user the agents cannot find.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/id", "-un").Output()
	loginSession.lost = err == nil && uidHasNoName(string(out), os.Getuid())
	loginSession.at = time.Now()
	return loginSession.lost
}

// uidHasNoName reads `id -un`: it prints the number, and exits 0, when the
// user cannot be looked up.
func uidHasNoName(idOutput string, uid int) bool {
	return strings.TrimSpace(idOutput) == strconv.Itoa(uid)
}
