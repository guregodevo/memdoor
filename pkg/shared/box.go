package shared

import (
	"os"
	"strings"
)

// The Memdoor box is a provider like any other: an OpenAI-compatible
// endpoint on memdoor.ai (gpudoor's gateway, which routes each run to a GPU
// box) and an API key. It is off by default; MEMDOOR_BOX=on lists it in
// /connect and among the providers.
//
// It was the Memdoor seat until 2026-12-17: MEMDOOR_SEAT, MEMDOOR_SEAT_KEY
// and MEMDOOR_SEAT_BASE_URL still work when the MEMDOOR_BOX ones are unset,
// and its keys keep their hs_ shape.
const (
	BoxEnvVar      = "MEMDOOR_BOX"
	BoxID          = "memdoor"
	BoxName        = "Memdoor box"
	BoxKeyVar      = "MEMDOOR_BOX_KEY"
	BoxBaseVar     = "MEMDOOR_BOX_BASE_URL"
	BoxDefaultBase = "https://memdoor.ai/router/v1"

	legacyBoxEnvVar  = "MEMDOOR_SEAT"
	legacyBoxKeyVar  = "MEMDOOR_SEAT_KEY"
	legacyBoxBaseVar = "MEMDOOR_SEAT_BASE_URL"
)

// boxEnv is the first of the variables that is set, and its name.
func boxEnv(names ...string) (string, string) {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v, n
		}
	}
	return "", ""
}

// BoxOn reports whether MEMDOOR_BOX (or the older MEMDOOR_SEAT) turns the
// box provider on.
func BoxOn() bool {
	v, _ := boxEnv(BoxEnvVar, legacyBoxEnvVar)
	switch strings.ToLower(v) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

// BoxKey is the box key and the variable it came from: MEMDOOR_BOX_KEY,
// else MEMDOOR_SEAT_KEY. With neither, the name is MEMDOOR_BOX_KEY.
func BoxKey() (key, from string) {
	if key, from = boxEnv(BoxKeyVar, legacyBoxKeyVar); from == "" {
		from = BoxKeyVar
	}
	return key, from
}

// BoxBase is the box's endpoint: MEMDOOR_BOX_BASE_URL, else
// MEMDOOR_SEAT_BASE_URL, else memdoor.ai's, with no trailing slash.
func BoxBase() string {
	v, _ := boxEnv(BoxBaseVar, legacyBoxBaseVar)
	if v == "" {
		v = BoxDefaultBase
	}
	return strings.TrimRight(v, "/")
}
