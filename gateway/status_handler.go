package gateway

import (
	"encoding/json"
	"net"
	"net/http"
	"os"

	"memdoor/gateway/telemetry"
)

// handleStatus answers /api/status: the gateway is up, and which version. It
// is what `make up`, the installer's restart check, the CI installers
// workflow and the TUI skill poll for readiness. Until 2026-10-06 the path had
// no handler and the catch-all served the home page with 200, so the polls
// passed by accident; the 404 for unknown paths made them honest, and this
// makes them true. The pid lets the CLI tell the gateway it started itself
// (~/.memdoor/gateway.pid) from one a person runs by hand, before it ever
// restarts one (tui_firstrun.go).
// RestartInPlace says this gateway restarts on its own binary with its own
// environment when signalled (cmd/cli/cmd/gateway_restart_unix.go). The
// installer reads it from /api/status: a gateway that has it is not stopped
// and started again from the installer's shell, which dropped every key that
// lived only in the gateway's environment (2026-11-11).
var RestartInPlace bool

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	body := map[string]any{"status": "ok", "version": telemetry.GatewayVersion, "pid": os.Getpid(), "hosted": !hostedOff(), "restart_in_place": RestartInPlace, "login_session_lost": loginSessionLost()}
	// What a stop would cut off, for `memdoor gateway install`. The route needs
	// no token and the gateway listens on the network: this machine only.
	if statusAskedHere(r) {
		body["active_turns"], body["active_workflows"] = s.workInFlight()
	}
	_ = json.NewEncoder(w).Encode(body)
}

// statusAskedHere is a request over loopback, or one to a gateway bound to a
// single network address, which this machine calls from that same address. It
// is wider than fromThisMachine, which guards accounts: use it for nothing else.
func statusAskedHere(r *http.Request) bool {
	if wsUnproxiedLoopback(r) {
		return true
	}
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
		return false
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return ok && err == nil && local.IP.Equal(net.ParseIP(host))
}
