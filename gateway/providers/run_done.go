package providers

import (
	"log/slog"
	"memdoor/pkg/shared"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// RunDone tells the company AI gateway a run is over: POST <base>/run/done
// ?run=<id>, the run also in X-Memdoor-Run as on each of its requests. A
// gateway that places runs on boxes (boostr's pool) frees the run's place;
// any other answer, a 404 included, changes nothing. A connected Memdoor
// seat (MEMDOOR_SEAT=on) is the same pool and is told too. Nothing is sent
// when neither is set, and the call never waits on either.
func RunDone(run string) {
	if run == "" {
		return
	}
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv("AI_GATEWAY_BASE_URL")), "/"); base != "" {
		sendRunDone(base, gatewayToken(), run)
	}
	if !shared.SeatOn() {
		return
	}
	if seat, ok := FindProvider(shared.SeatID); ok && seat.Connected() {
		sendRunDone(seat.Base, seat.Key, run)
	}
}

func sendRunDone(base, token, run string) {
	go func() {
		if err := postRunDone(base, token, run); err != nil {
			slog.Debug("run done not delivered", slog.String("run", run), slog.String("error", err.Error()))
		}
	}()
}

var runDoneClient = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func postRunDone(base, token, run string) error {
	req, err := http.NewRequest(http.MethodPost, base+"/run/done?run="+url.QueryEscape(run), nil)
	if err != nil {
		return err
	}
	SetAppHeaders(req)
	req.Header.Set(attributionHeaderNames()[AttrRun], run)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	setVendorHeaders(req.Header)
	resp, err := runDoneClient.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
