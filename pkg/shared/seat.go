package shared

import (
	"os"
	"strings"
)

// The Memdoor seat is a provider like any other: an OpenAI-compatible
// endpoint on memdoor.ai (hyperscalr's pool) and an API key. It is off by
// default; MEMDOOR_SEAT=on lists it in /connect and among the providers.
const (
	SeatEnvVar      = "MEMDOOR_SEAT"
	SeatID          = "memdoor"
	SeatName        = "Memdoor seat"
	SeatKeyVar      = "MEMDOOR_SEAT_KEY"
	SeatBaseVar     = "MEMDOOR_SEAT_BASE_URL"
	SeatDefaultBase = "https://memdoor.ai/router/v1"
)

// SeatOn reports whether MEMDOOR_SEAT turns the seat provider on.
func SeatOn() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(SeatEnvVar))) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}
